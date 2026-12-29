// Package buildcgroup keeps a host's compilers and linkers in a cgroup of their own, with a
// memory ceiling, so a burst of builds slows or fails a build and never stalls the host service.
//
// On NixOS the host service runs with cgroup delegation (Delegate=yes, DelegateSubgroup=main):
// systemd puts the service's process tree in <service>/main and hands the service's cgroup to the
// worker account. Worker sandboxes see no /sys, so a build cannot move itself; this package runs
// beside the host, outside every sandbox, creates <service>/builds with its limits, and moves each
// build process it finds in <service>/main there. A process started by a moved one (rustc under
// cargo, the linker under rustc) starts in builds already. The host and its sessions stay in main,
// which has no limit of its own.
package buildcgroup

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// ErrNotDelegated means the process does not run in a delegated "main" subgroup, so there is no
// cgroup it may divide: a macOS host, or a service without delegation. The caller does nothing.
var ErrNotDelegated = errors.New("not in a delegated cgroup subgroup named main")

// IsBuild reports whether a process name (as /proc/PID/comm gives it, at most 15 bytes) is one that
// is moved: Cargo and rustc, Cargo's build scripts, the C compilers and linkers they call, and
// sccache.
func IsBuild(comm string) bool {
	switch comm {
	case "cargo", "rustc", "rustdoc", "sccache",
		"rust-lld", "ld", "ld.lld", "lld", "ld.bfd", "ld.gold", "ld.mold", "mold",
		"cc", "c++", "gcc", "g++", "cc1", "cc1plus", "collect2", "clang", "clang++":
		return true
	}
	return strings.HasPrefix(comm, buildScriptPrefix)
}

// buildScriptPrefix names Cargo's build scripts (build-script-build and its variants).
const buildScriptPrefix = "build-script-"

// Limits are the builds cgroup's settings, in the cgroup v2 file syntax ("12G", "max", "50").
// An empty value leaves that file as it is.
type Limits struct {
	MemoryHigh string
	MemoryMax  string
	CPUWeight  string
}

// Cgroup is the divided service cgroup: Main holds the host and its sessions, Builds the builds.
type Cgroup struct {
	Main   string
	Builds string
}

// Locate finds the cgroup of the process whose /proc/PID/cgroup is given, under the cgroup v2
// mount root, and returns its main and builds paths. The process must be in a subgroup named main.
func Locate(cgroupFile []byte, root string) (Cgroup, error) {
	sc := bufio.NewScanner(bytes.NewReader(cgroupFile))
	for sc.Scan() {
		rel, ok := strings.CutPrefix(sc.Text(), "0::")
		if !ok {
			continue
		}
		if path.Base(rel) != "main" || path.Dir(rel) == "/" {
			return Cgroup{}, fmt.Errorf("%w: in %s", ErrNotDelegated, rel)
		}
		parent := filepath.Join(root, filepath.FromSlash(path.Dir(rel)))
		return Cgroup{Main: filepath.Join(parent, "main"), Builds: filepath.Join(parent, "builds")}, nil
	}
	return Cgroup{}, fmt.Errorf("%w: no cgroup v2 entry", ErrNotDelegated)
}

// readable is the builds cgroup's mode: only the worker account changes it, and every account
// may read its limits, pressure and processes, as it can for every other cgroup on the host. The
// kernel guards the files of a cgroup, and reading them is how its state is checked.
const readable fs.FileMode = 0o755

// Setup creates the builds cgroup, turns on the memory and cpu controllers for the service's
// subgroups, and writes the limits. It is safe to run again on a cgroup it has set up before.
func Setup(c Cgroup, l Limits) error {
	//nolint:gosec // a cgroup is world-readable on purpose, see readable
	if err := os.Mkdir(c.Builds, readable); err != nil && !errors.Is(err, fs.ErrExist) {
		return fmt.Errorf("create %s: %w", c.Builds, err)
	}
	// Mkdir leaves a builds cgroup from an earlier start, or one made under a stricter umask, as
	// it was; set the mode every time.
	//nolint:gosec // a cgroup is world-readable on purpose, see readable
	if err := os.Chmod(c.Builds, readable); err != nil {
		return fmt.Errorf("open up %s: %w", c.Builds, err)
	}
	if err := write(filepath.Join(filepath.Dir(c.Builds), "cgroup.subtree_control"), "+memory +cpu"); err != nil {
		return err
	}
	for _, f := range []struct{ name, value string }{
		{"memory.high", l.MemoryHigh},
		{"memory.max", l.MemoryMax},
		{"cpu.weight", l.CPUWeight},
	} {
		if f.value == "" {
			continue
		}
		if err := write(filepath.Join(c.Builds, f.name), f.value); err != nil {
			return err
		}
	}
	return nil
}

// Sweep moves every build process in main to builds and returns how many it moved. A process that
// ends between the listing and the move is skipped; any other failure to move one is returned
// after the rest have been tried.
func Sweep(c Cgroup, proc string) (int, error) { return sweep(c, proc, moveTo) }

// sweep is Sweep with the move step given, so tests can see a process end mid-move.
func sweep(c Cgroup, proc string, move func(builds, pid string) error) (int, error) {
	listing, err := os.ReadFile(filepath.Join(c.Main, "cgroup.procs"))
	if err != nil {
		return 0, &listError{fmt.Errorf("list %s: %w", c.Main, err)}
	}
	moved := 0
	var errs []error
	for pid := range strings.FieldsSeq(string(listing)) {
		if _, err := strconv.Atoi(pid); err != nil {
			continue
		}
		comm, err := os.ReadFile(filepath.Join(proc, pid, "comm")) //nolint:gosec // procfs, by a numeric pid
		if err != nil || !IsBuild(strings.TrimSpace(string(comm))) {
			continue // ended already, or not a build
		}
		err = move(c.Builds, pid)
		if err == nil {
			moved++
		} else if !Gone(err) {
			errs = append(errs, err)
		}
	}
	return moved, errors.Join(errs...)
}

// Run sweeps every interval until the context ends. A sweep that fails to list main ends it; a
// process that could not be moved is reported through report and tried again next time.
func Run(ctx context.Context, c Cgroup, proc string, interval time.Duration, report func(error)) error {
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		_, err := Sweep(c, proc)
		var listErr *listError
		switch {
		case errors.As(err, &listErr):
			return err
		case err != nil:
			report(err)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
		}
	}
}

// moveTo puts one process in the builds cgroup.
func moveTo(builds, pid string) error { return write(filepath.Join(builds, "cgroup.procs"), pid) }

// Gone reports whether a failed move failed only because the process had ended: the kernel
// answers ESRCH for a process that exited after it was listed.
func Gone(err error) bool { return errors.Is(err, syscall.ESRCH) }

// listError marks a failure to read main's process list, which ends Run.
type listError struct{ err error }

func (e *listError) Error() string { return e.err.Error() }
func (e *listError) Unwrap() error { return e.err }

// write writes one value to a cgroup file, which the kernel takes as a single write.
func write(name, value string) error {
	f, err := os.OpenFile(name, os.O_WRONLY|os.O_APPEND, 0) //nolint:gosec // a file of the service's own cgroup
	if err != nil {
		return fmt.Errorf("open %s: %w", name, err)
	}
	_, werr := f.WriteString(value)
	cerr := f.Close()
	if err := errors.Join(werr, cerr); err != nil {
		return fmt.Errorf("write %q to %s: %w", value, name, err)
	}
	return nil
}
