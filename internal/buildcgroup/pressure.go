package buildcgroup

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Pressure is a cgroup's memory pressure over the last ten seconds (avg10 in memory.pressure), in
// percent: Some is the share of time in which at least one of its tasks stalled on memory, Full the
// share in which all of them did.
type Pressure struct{ Some, Full float64 }

// ParsePressure reads a memory.pressure file: a "some" line and, for a cgroup, a "full" line, each
// with avg10, avg60, avg300 and total. A file without a "some" line, or with an avg10 that is not a
// number, is an error.
func ParsePressure(b []byte) (Pressure, error) {
	var p Pressure
	some := false
	for line := range strings.Lines(string(b)) {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		for _, f := range fields[1:] {
			v, ok := strings.CutPrefix(f, "avg10=")
			if !ok {
				continue
			}
			n, err := strconv.ParseFloat(v, 64)
			if err != nil {
				return Pressure{}, fmt.Errorf("memory.pressure: %s avg10: %w", fields[0], err)
			}
			switch fields[0] {
			case "some":
				p.Some, some = n, true
			case "full":
				p.Full = n
			}
		}
	}
	if !some {
		return Pressure{}, errors.New("memory.pressure: no some line")
	}
	return p, nil
}

// OOMKills is the oom_kill count in a memory.events file: how many processes the kernel has killed
// in the cgroup because it reached memory.max. A file without it counts none.
func OOMKills(b []byte) uint64 {
	for line := range strings.Lines(string(b)) {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), "oom_kill "); ok {
			n, _ := strconv.ParseUint(v, 10, 64) // the kernel writes a number; anything else counts none
			return n
		}
	}
	return 0
}

// Thresholds are the pressures at which the watch reports, in percent of avg10: MainFull for main,
// where the host and its sessions run and any full stall shows, and BuildsSome for builds, which
// are expected to press on their own ceiling now and then.
type Thresholds struct{ MainFull, BuildsSome float64 }

// Watcher reports memory trouble in the divided service cgroup: main's full pressure and the
// builds' some pressure crossing their thresholds, either way, and each process the kernel killed in
// builds. It reports a change, never a state that stays, so the journal shows when an overload began
// and ended and the alerting that reads it needs no rate limit.
type Watcher struct {
	c      Cgroup
	th     Thresholds
	report func(string)

	mainHigh, buildsHigh bool
	oomKills             uint64
	counted              bool
	// failing holds the files that could not be read or parsed at the last check, so each failure
	// is reported once, not every tick.
	failing map[string]bool
}

// NewWatcher returns a watcher of c that reports through report.
func NewWatcher(c Cgroup, th Thresholds, report func(string)) *Watcher {
	return &Watcher{c: c, th: th, report: report, failing: map[string]bool{}}
}

// Check reads the pressure and event files once and reports what changed since the last check. The
// first check only records how many kills builds has seen.
func (w *Watcher) Check() {
	if p, ok := w.pressure(w.c.Main); ok {
		w.mainHigh = w.cross("main", "full", p.Full, w.th.MainFull, w.mainHigh)
	}
	if p, ok := w.pressure(w.c.Builds); ok {
		w.buildsHigh = w.cross("builds", "some", p.Some, w.th.BuildsSome, w.buildsHigh)
	}
	b, ok := w.read(filepath.Join(w.c.Builds, "memory.events"))
	if !ok {
		return
	}
	kills := OOMKills(b)
	if w.counted && kills > w.oomKills {
		w.report(fmt.Sprintf("the kernel killed %d build process(es) at memory.max in builds (%d in all)", kills-w.oomKills, kills))
	}
	w.oomKills, w.counted = kills, true
}

// cross reports when a pressure rises to its threshold or falls back below it, and returns whether
// it is now at or above it.
func (w *Watcher) cross(group, kind string, value, threshold float64, high bool) bool {
	switch {
	case !high && value >= threshold:
		w.report(fmt.Sprintf("memory pressure in %s: %s avg10 %.2f >= %g", group, kind, value, threshold))
		return true
	case high && value < threshold:
		w.report(fmt.Sprintf("memory pressure in %s back down: %s avg10 %.2f < %g", group, kind, value, threshold))
		return false
	}
	return high
}

// pressure reads and parses one cgroup's memory.pressure.
func (w *Watcher) pressure(dir string) (Pressure, bool) {
	name := filepath.Join(dir, "memory.pressure")
	b, err := os.ReadFile(name) //nolint:gosec // a file of the service's own cgroup
	var p Pressure
	if err == nil {
		p, err = ParsePressure(b)
	}
	return p, w.ok(name, err)
}

// read reads one cgroup file.
func (w *Watcher) read(name string) ([]byte, bool) {
	b, err := os.ReadFile(name) //nolint:gosec // a file of the service's own cgroup
	return b, w.ok(name, err)
}

// ok reports a file's failure once, until the file can be read and parsed again, and returns
// whether it could.
func (w *Watcher) ok(name string, err error) bool {
	if err == nil {
		delete(w.failing, name)
		return true
	}
	if !w.failing[name] {
		w.report(fmt.Sprintf("cannot watch %s: %v", name, err))
	}
	w.failing[name] = true
	return false
}

// Watch checks every interval until the context ends. An interval of zero or less turns it off.
func Watch(ctx context.Context, c Cgroup, th Thresholds, interval time.Duration, report func(string)) {
	if interval <= 0 {
		return
	}
	w := NewWatcher(c, th, report)
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		w.Check()
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
