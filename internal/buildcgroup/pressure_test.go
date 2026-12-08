package buildcgroup

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestParsePressureReadsTheTenSecondAverages(t *testing.T) {
	for _, tc := range []struct {
		name, file string
		want       Pressure
		wantErr    string
	}{
		{"cgroup", "some avg10=12.50 avg60=3.00 avg300=1.00 total=99\nfull avg10=4.25 avg60=1.00 avg300=0.00 total=9\n", Pressure{Some: 12.5, Full: 4.25}, ""},
		{"system-wide, some only, blank line", "\nsome avg10=1.00 avg60=0.00 avg300=0.00 total=1\n", Pressure{Some: 1}, ""},
		{"unknown kind ignored", "some avg10=2.00\nother avg10=9.00\n", Pressure{Some: 2}, ""},
		{"no some line", "full avg10=1.00\n", Pressure{}, "no some line"},
		{"avg10 not a number", "some avg10=x\n", Pressure{}, "some avg10"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParsePressure([]byte(tc.file))
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err %v, want %q", err, tc.wantErr)
				}
				return
			}
			if err != nil || got != tc.want {
				t.Fatalf("ParsePressure = %+v, %v; want %+v", got, err, tc.want)
			}
		})
	}
}

func TestOOMKillsCountsTheKernelsKills(t *testing.T) {
	for _, tc := range []struct {
		name, file string
		want       uint64
	}{
		{"counted", "low 0\nhigh 7\nmax 2\noom 2\noom_kill 3\noom_group_kill 0\n", 3},
		{"absent", "low 0\nhigh 7\n", 0},
		{"not a number", "oom_kill x\n", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := OOMKills([]byte(tc.file)); got != tc.want {
				t.Fatalf("OOMKills = %d, want %d", got, tc.want)
			}
		})
	}
}

// pressureFile is a memory.pressure body with the given some and full avg10.
func pressureFile(some, full string) string {
	return "some avg10=" + some + " avg60=0.00 avg300=0.00 total=0\nfull avg10=" + full + " avg60=0.00 avg300=0.00 total=0\n"
}

func TestAWatcherReportsEachChangeOnceAndNeverAStateThatStays(t *testing.T) {
	tr := newTree(t, nil).withBuilds()
	mainP := filepath.Join(tr.group.Main, "memory.pressure")
	buildsP := filepath.Join(tr.group.Builds, "memory.pressure")
	events := filepath.Join(tr.group.Builds, "memory.events")
	var got []string
	w := NewWatcher(tr.group, Thresholds{MainFull: 5, BuildsSome: 50}, func(s string) { got = append(got, s) })

	// Each step sets the files (an empty body removes the file), checks once and lists the
	// reports that check must make, by a fragment of each.
	for _, step := range []struct {
		name               string
		main, builds, evts string
		want               []string
	}{
		{"baseline", pressureFile("0", "0"), pressureFile("0", "0"), "oom_kill 2\n", nil},
		{"overload", pressureFile("0", "7.31"), pressureFile("60", "0"), "oom_kill 3\n", []string{
			"in main: full avg10 7.31 >= 5", "in builds: some avg10 60.00 >= 50", "killed 1 build process(es) at memory.max in builds (3 in all)",
		}},
		{"still overloaded", pressureFile("0", "9"), pressureFile("70", "0"), "oom_kill 3\n", nil},
		{"recovered", pressureFile("0", "1"), pressureFile("10", "0"), "oom_kill 3\n", []string{
			"main back down: full avg10 1.00 < 5", "builds back down: some avg10 10.00 < 50",
		}},
		{"files gone", "", "", "", []string{"main/memory.pressure", "builds/memory.pressure", "builds/memory.events"}},
		{"still gone", "", "", "", nil},
		{"back", pressureFile("0", "0"), pressureFile("0", "0"), "oom_kill 3\n", nil},
		{"unparsable", "garbage\n", pressureFile("0", "0"), "oom_kill 3\n", []string{"main/memory.pressure: memory.pressure: no some line"}},
		{"still unparsable", "garbage\n", pressureFile("0", "0"), "oom_kill 3\n", nil},
		{"counter reset by a new cgroup", pressureFile("0", "0"), pressureFile("0", "0"), "oom_kill 0\n", nil},
		{"a kill after the reset", pressureFile("0", "0"), pressureFile("0", "0"), "oom_kill 1\n", []string{"killed 1 build process(es) at memory.max in builds (1 in all)"}},
	} {
		t.Run(step.name, func(t *testing.T) {
			for name, body := range map[string]string{mainP: step.main, buildsP: step.builds, events: step.evts} {
				if body == "" {
					_ = os.Remove(name)
				} else {
					tr.put(name, body)
				}
			}
			got = nil
			w.Check()
			if len(got) != len(step.want) {
				t.Fatalf("reports %q, want %d matching %q", got, len(step.want), step.want)
			}
			for _, frag := range step.want {
				if !slices.ContainsFunc(got, func(s string) bool { return strings.Contains(s, frag) }) {
					t.Errorf("reports %q lack %q", got, frag)
				}
			}
		})
	}
}

func TestWatchChecksUntilTheContextEndsAndIsOffWithoutAnInterval(t *testing.T) {
	for _, tc := range []struct {
		name     string
		interval time.Duration
		reports  bool
	}{
		{"on", 5 * time.Millisecond, true},
		{"off", 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tr := newTree(t, nil) // no pressure files: a running watch reports that once
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
			defer cancel()
			var got []string
			Watch(ctx, tr.group, Thresholds{MainFull: 5, BuildsSome: 50}, tc.interval, func(s string) { got = append(got, s) })
			if (len(got) > 0) != tc.reports {
				t.Fatalf("reports %q, want any: %v", got, tc.reports)
			}
		})
	}
}
