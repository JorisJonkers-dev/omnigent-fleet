package buildcgroup

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// tree is a fake cgroup v2 mount and procfs: a delegated service at system.slice/x.service with
// its main subgroup, and the processes named by pid.
type tree struct {
	t     *testing.T
	root  string
	proc  string
	group Cgroup
}

func newTree(t *testing.T, procs map[string]string) *tree {
	t.Helper()
	dir := t.TempDir()
	tr := &tree{t: t, root: filepath.Join(dir, "cgroup"), proc: filepath.Join(dir, "proc")}
	service := filepath.Join(tr.root, "system.slice", "x.service")
	tr.group = Cgroup{Main: filepath.Join(service, "main"), Builds: filepath.Join(service, "builds")}
	var listing []string
	for pid, comm := range procs {
		listing = append(listing, pid)
		if comm != "" {
			tr.put(filepath.Join(tr.proc, pid, "comm"), comm+"\n")
		}
	}
	tr.put(filepath.Join(tr.group.Main, "cgroup.procs"), strings.Join(listing, "\n")+"\n")
	tr.put(filepath.Join(service, "cgroup.subtree_control"), "")
	return tr
}

// withBuilds adds the builds subgroup's files, as the kernel would on mkdir.
func (tr *tree) withBuilds() *tree {
	for _, f := range []string{"cgroup.procs", "memory.high", "memory.max", "cpu.weight"} {
		tr.put(filepath.Join(tr.group.Builds, f), "")
	}
	return tr
}

func (tr *tree) put(name, body string) {
	tr.t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0o750); err != nil {
		tr.t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(body), 0o600); err != nil {
		tr.t.Fatal(err)
	}
}

func (tr *tree) read(name string) string {
	tr.t.Helper()
	b, err := os.ReadFile(name) //nolint:gosec // a file of the test's own tree
	if err != nil {
		tr.t.Fatal(err)
	}
	return string(b)
}

func TestIsBuildNamesCompilersLinkersAndBuildScripts(t *testing.T) {
	for _, tc := range []struct {
		comm string
		want bool
	}{
		{"cargo", true},
		{"rustc", true},
		{"rustdoc", true},
		{"sccache", true},
		{"rust-lld", true},
		{"ld", true},
		{"ld.lld", true},
		{"lld", true},
		{"ld.bfd", true},
		{"ld.gold", true},
		{"ld.mold", true},
		{"mold", true},
		{"cc", true},
		{"c++", true},
		{"gcc", true},
		{"g++", true},
		{"cc1", true},
		{"cc1plus", true},
		{"collect2", true},
		{"clang", true},
		{"clang++", true},
		{"build-script-bu", true},
		{"node", false},
		{"python3", false},
	} {
		t.Run(tc.comm, func(t *testing.T) {
			if got := IsBuild(tc.comm); got != tc.want {
				t.Fatalf("IsBuild(%q) = %v, want %v", tc.comm, got, tc.want)
			}
		})
	}
}

func TestLocateFindsTheServiceOnlyFromADelegatedMainSubgroup(t *testing.T) {
	for _, tc := range []struct {
		name, file, wantMain string
		delegated            bool
	}{
		{"delegated service", "1:name=systemd:/x\n0::/system.slice/x.service/main\n", "/r/system.slice/x.service/main", true},
		{"undelegated service", "0::/system.slice/x.service\n", "", false},
		{"main at the root", "0::/main\n", "", false},
		{"cgroup v1 only", "1:memory:/x\n", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, err := Locate([]byte(tc.file), "/r")
			if !tc.delegated {
				if !errors.Is(err, ErrNotDelegated) {
					t.Fatalf("err = %v, want ErrNotDelegated", err)
				}
				return
			}
			if err != nil || c.Main != filepath.FromSlash(tc.wantMain) || c.Builds != filepath.Join(filepath.Dir(c.Main), "builds") {
				t.Fatalf("Locate = %+v, %v", c, err)
			}
		})
	}
}

func TestSetupCreatesBuildsTurnsOnControllersAndWritesTheGivenLimits(t *testing.T) {
	tr := newTree(t, nil).withBuilds()
	if err := Setup(tr.group, Limits{MemoryHigh: "14G", MemoryMax: "18G"}); err != nil {
		t.Fatal(err)
	}
	parent := filepath.Dir(tr.group.Builds)
	if got := tr.read(filepath.Join(parent, "cgroup.subtree_control")); got != "+memory +cpu" {
		t.Fatalf("subtree_control = %q", got)
	}
	for name, want := range map[string]string{"memory.high": "14G", "memory.max": "18G", "cpu.weight": ""} {
		if got := tr.read(filepath.Join(tr.group.Builds, name)); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
}

func TestSetupMakesTheBuildsDirectoryWhenItIsMissing(t *testing.T) {
	tr := newTree(t, nil)
	if err := Setup(tr.group, Limits{}); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(tr.group.Builds); err != nil || !fi.IsDir() || fi.Mode().Perm() != 0o755 {
		t.Fatalf("builds: %v, mode %v", err, fi.Mode())
	}
}

func TestSetupOpensUpABuildsCgroupAnEarlierStartLeftClosed(t *testing.T) {
	tr := newTree(t, nil).withBuilds()
	if err := os.Chmod(tr.group.Builds, 0o700); err != nil { //nolint:gosec // a directory of the test's own tree, closed on purpose
		t.Fatal(err)
	}
	if err := Setup(tr.group, Limits{}); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(tr.group.Builds); err != nil || fi.Mode().Perm() != 0o755 {
		t.Fatalf("builds: %v, mode %v", err, fi.Mode())
	}
}

func TestSetupReportsWhatItCannotWrite(t *testing.T) {
	for _, tc := range []struct {
		name  string
		spoil func(tr *tree)
		l     Limits
		want  string
	}{
		{"no service cgroup", func(tr *tree) { tr.group.Builds = filepath.Join(tr.root, "gone", "builds") }, Limits{}, "create"},
		{"builds a dangling link", func(tr *tree) {
			_ = os.RemoveAll(tr.group.Builds)
			_ = os.Symlink(filepath.Join(tr.root, "gone"), tr.group.Builds)
		}, Limits{}, "open up"},
		{"no subtree_control", func(tr *tree) { _ = os.Remove(filepath.Join(filepath.Dir(tr.group.Builds), "cgroup.subtree_control")) }, Limits{}, "cgroup.subtree_control"},
		{"no memory.max", func(tr *tree) { _ = os.Remove(filepath.Join(tr.group.Builds, "memory.max")) }, Limits{MemoryMax: "1G"}, "memory.max"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tr := newTree(t, nil).withBuilds()
			tc.spoil(tr)
			if err := Setup(tr.group, tc.l); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want one naming %s", err, tc.want)
			}
		})
	}
}

func TestSweepMovesOnlyBuildProcessesThatStillRun(t *testing.T) {
	tr := newTree(t, map[string]string{"10": "rustc", "11": "node", "12": "", "13": "cargo"}).withBuilds()
	tr.put(filepath.Join(tr.group.Main, "cgroup.procs"), "10\n11\n12\n13\nnot-a-pid\n")
	n, err := Sweep(tr.group, tr.proc)
	if err != nil || n != 2 {
		t.Fatalf("Sweep = %d, %v", n, err)
	}
	if got := tr.read(filepath.Join(tr.group.Builds, "cgroup.procs")); got != "1013" {
		t.Fatalf("builds got %q, want the pids 10 and 13, one write each", got)
	}
}

func TestSweepSkipsAProcessThatEndsDuringTheMoveAndReportsOtherFailures(t *testing.T) {
	move := func(_, pid string) error {
		if pid == "10" {
			return fmt.Errorf("write: %w", syscall.ESRCH)
		}
		return errors.New("refused " + pid)
	}
	tr := newTree(t, map[string]string{"10": "rustc", "11": "rustc"})
	tr.put(filepath.Join(tr.group.Main, "cgroup.procs"), "10\n11\n")
	n, err := sweep(tr.group, tr.proc, move)
	if n != 0 || err == nil || strings.Contains(err.Error(), "refused 10") || !strings.Contains(err.Error(), "refused 11") {
		t.Fatalf("Sweep = %d, %v", n, err)
	}
}

func TestSweepFailsWhenMainCannotBeListed(t *testing.T) {
	tr := newTree(t, nil)
	_ = os.Remove(filepath.Join(tr.group.Main, "cgroup.procs"))
	if _, err := Sweep(tr.group, tr.proc); err == nil {
		t.Fatal("no error")
	}
}

func TestRunReportsFailedMovesAndEndsWithTheContext(t *testing.T) {
	tr := newTree(t, map[string]string{"10": "rustc"}) // no builds cgroup: every move fails
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	reports := 0
	err := Run(ctx, tr.group, tr.proc, 10*time.Millisecond, func(error) {
		reports++
		if reports == 2 {
			cancel()
		}
	})
	if err != nil || reports != 2 {
		t.Fatalf("Run = %v after %d reports", err, reports)
	}
}

func TestRunKeepsSweepingOnceMovesSucceedUntilTheContextEnds(t *testing.T) {
	tr := newTree(t, map[string]string{"10": "rustc"}) // the first move fails: no builds cgroup yet
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	reports := 0
	err := Run(ctx, tr.group, tr.proc, 5*time.Millisecond, func(error) {
		reports++
		tr.withBuilds()
	})
	if err != nil || reports != 1 || !strings.Contains(tr.read(filepath.Join(tr.group.Builds, "cgroup.procs")), "10") {
		t.Fatalf("Run = %v after %d reports", err, reports)
	}
}

func TestRunEndsWhenMainCannotBeListed(t *testing.T) {
	tr := newTree(t, nil)
	_ = os.Remove(filepath.Join(tr.group.Main, "cgroup.procs"))
	err := Run(context.Background(), tr.group, tr.proc, time.Hour, func(error) { t.Fatal("reported") })
	var le *listError
	if !errors.As(err, &le) || errors.Unwrap(le) == nil || !strings.Contains(le.Error(), "list ") {
		t.Fatalf("Run = %v", err)
	}
}

func TestWriteReportsAFullDevice(t *testing.T) {
	if _, err := os.Stat("/dev/full"); err != nil {
		t.Skip("no /dev/full")
	}
	if err := write("/dev/full", "1"); err == nil {
		t.Fatal("no error")
	}
}
