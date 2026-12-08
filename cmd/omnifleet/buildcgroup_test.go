package main

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// cgroupHost lays out a fake cgroup mount and procfs under the harness directory: this process
// in the main subgroup of a delegated service, and one rustc in the same subgroup.
func cgroupHost(h *harness, self string) (root, proc string) {
	root = filepath.Join(h.dir, "cgroup")
	proc = filepath.Join(h.dir, "proc")
	h.write("cgroup/system.slice/x.service/main/cgroup.procs", "42\n")
	h.write("cgroup/system.slice/x.service/cgroup.subtree_control", "")
	for _, f := range []string{"cgroup.procs", "memory.high", "memory.max", "cpu.weight"} {
		h.write(filepath.Join("cgroup/system.slice/x.service/builds", f), "")
	}
	h.write("proc/42/comm", "rustc\n")
	h.write("proc/self/cgroup", self)
	return root, proc
}

func TestBuildCgroupOnceMovesBuildsUnderTheLimitsFromTheEnvironment(t *testing.T) {
	h := newHarness(t)
	root, proc := cgroupHost(h, "0::/system.slice/x.service/main\n")
	h.vars["OMNIFLEET_BUILD_MEMORY_MAX"] = "18G"
	h.expect(0, "build-cgroup", "--cgroup-root", root, "--proc", proc, "--once", "--memory-high", "14G")
	builds := filepath.Join(root, "system.slice", "x.service", "builds")
	for name, want := range map[string]string{"memory.high": "14G", "memory.max": "18G", "cgroup.procs": "42"} {
		if got, _ := os.ReadFile(filepath.Join(builds, name)); string(got) != want { //nolint:gosec // the test's own tree
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	if !strings.Contains(h.out.String(), "moved 1 build") || !strings.Contains(h.errOut.String(), "cpu.weight unchanged") {
		t.Fatalf("stdout %q, stderr %q", h.out.String(), h.errOut.String())
	}
}

func TestBuildCgroupEndsQuietlyWhereThereIsNoCgroupToDivide(t *testing.T) {
	for _, tc := range []struct {
		name, self, want string
	}{
		{"no procfs", "", "no cgroups here"},
		{"undelegated service", "0::/system.slice/x.service\n", "not in a delegated"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			root, proc := cgroupHost(h, tc.self)
			if tc.self == "" {
				_ = os.Remove(filepath.Join(proc, "self", "cgroup"))
			}
			h.expect(0, "build-cgroup", "--cgroup-root", root, "--proc", proc)
			if !strings.Contains(h.errOut.String(), tc.want) {
				t.Fatalf("stderr %q lacks %q", h.errOut.String(), tc.want)
			}
		})
	}
}

func TestBuildCgroupFailsOnABadFlagASetupItCannotWriteOrAMainItCannotList(t *testing.T) {
	for _, tc := range []struct {
		name   string
		args   []string
		remove string
		want   string
	}{
		{"bad flag", []string{"--nope"}, "", "not defined"},
		{"limit it cannot write", []string{"--cpu-weight", "50"}, "builds/cpu.weight", "cpu.weight"},
		{"main it cannot list once", []string{"--once"}, "main/cgroup.procs", "list"},
		{"main it cannot list while running", nil, "main/cgroup.procs", "list"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			root, proc := cgroupHost(h, "0::/system.slice/x.service/main\n")
			if tc.remove != "" {
				_ = os.Remove(filepath.Join(root, "system.slice", "x.service", tc.remove))
			}
			h.expectErr(tc.want, append([]string{"build-cgroup", "--cgroup-root", root, "--proc", proc}, tc.args...)...)
		})
	}
}

func TestBuildCgroupReportsAMoveItCannotMakeAndRunsUntilTheContextEnds(t *testing.T) {
	h := newHarness(t)
	root, proc := cgroupHost(h, "0::/system.slice/x.service/main\n")
	_ = os.Remove(filepath.Join(root, "system.slice", "x.service", "builds", "cgroup.procs"))
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	var errOut bytes.Buffer
	err := cmdBuildCgroup(ctx, []string{"--cgroup-root", root, "--proc", proc, "--interval", "10ms"}, env{
		getenv: func(string) string { return "" },
		stdout: io.Discard,
		stderr: &errOut,
	})
	if err != nil || !strings.Contains(errOut.String(), "builds/cgroup.procs") {
		t.Fatalf("err %v, stderr %q", err, errOut.String())
	}
}

func TestBuildCgroupRefusesAPressureThresholdThatIsNotANumber(t *testing.T) {
	for _, name := range []string{"OMNIFLEET_MAIN_PRESSURE_FULL", "OMNIFLEET_BUILD_PRESSURE_SOME"} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			root, proc := cgroupHost(h, "0::/system.slice/x.service/main\n")
			h.vars[name] = "lots"
			h.expectErr(name, "build-cgroup", "--cgroup-root", root, "--proc", proc)
		})
	}
}

func TestBuildCgroupReportsMemoryPressureUnlessTurnedOff(t *testing.T) {
	for _, tc := range []struct {
		name    string
		every   string
		reports bool
	}{
		{"on", "10ms", true},
		{"off", "0", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			root, proc := cgroupHost(h, "0::/system.slice/x.service/main\n")
			ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
			defer cancel()
			var errOut bytes.Buffer
			err := cmdBuildCgroup(ctx, []string{"--cgroup-root", root, "--proc", proc, "--interval", "10ms", "--pressure-interval", tc.every, "--main-pressure", "7"}, env{
				getenv: func(name string) string {
					if name == "OMNIFLEET_BUILD_PRESSURE_SOME" {
						return "40"
					}
					return ""
				},
				stdout: io.Discard,
				stderr: &errOut,
			})
			// The fake cgroup has no memory.pressure, so a running watch says it cannot read it.
			out := errOut.String()
			got := strings.Contains(out, "main full >= 7, builds some >= 40") && strings.Contains(out, "cannot watch")
			if err != nil || got != tc.reports {
				t.Fatalf("err %v, stderr %q", err, errOut.String())
			}
		})
	}
}
