package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/JorisJonkers-dev/omnigent-fleet/internal/buildcgroup"
)

// cmdBuildCgroup keeps the host's builds in a cgroup of their own (internal/buildcgroup). The
// host wrapper starts it beside the host service; where the service has no delegated cgroup it
// says so and ends without error, so the wrapper can start it on every host.
func cmdBuildCgroup(ctx context.Context, args []string, e env) error {
	fs := flag.NewFlagSet("build-cgroup", flag.ContinueOnError)
	fs.SetOutput(e.stderr)
	var l buildcgroup.Limits
	fs.StringVar(&l.MemoryHigh, "memory-high", e.getenv("OMNIFLEET_BUILD_MEMORY_HIGH"), "where the kernel starts slowing builds down")
	fs.StringVar(&l.MemoryMax, "memory-max", e.getenv("OMNIFLEET_BUILD_MEMORY_MAX"), "the builds' hard ceiling; past it the kernel kills a build process")
	fs.StringVar(&l.CPUWeight, "cpu-weight", e.getenv("OMNIFLEET_BUILD_CPU_WEIGHT"), "the builds' CPU weight against the host's sessions (100)")
	root := fs.String("cgroup-root", "/sys/fs/cgroup", "the cgroup v2 mount")
	proc := fs.String("proc", "/proc", "the proc mount")
	interval := fs.Duration("interval", 250*time.Millisecond, "how often to look for new build processes")
	once := fs.Bool("once", false, "move the build processes there are now, then end")
	if err := fs.Parse(args); err != nil {
		return err
	}
	self, err := os.ReadFile(filepath.Join(*proc, "self", "cgroup"))
	if err != nil {
		_, _ = fmt.Fprintln(e.stderr, "omnifleet build-cgroup: no cgroups here; builds share the host's limits:", err)
		return nil
	}
	c, err := buildcgroup.Locate(self, *root)
	if errors.Is(err, buildcgroup.ErrNotDelegated) {
		_, _ = fmt.Fprintln(e.stderr, "omnifleet build-cgroup: builds share the host's limits;", err)
		return nil
	}
	if err := buildcgroup.Setup(c, l); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(e.stderr, "omnifleet build-cgroup: builds go to %s (memory.high %s, memory.max %s, cpu.weight %s)\n",
		c.Builds, or(l.MemoryHigh, "unchanged"), or(l.MemoryMax, "unchanged"), or(l.CPUWeight, "unchanged"))
	if *once {
		n, err := buildcgroup.Sweep(c, *proc)
		_, _ = fmt.Fprintf(e.stdout, "moved %d build process(es)\n", n)
		return err
	}
	return buildcgroup.Run(ctx, c, *proc, *interval, func(err error) {
		_, _ = fmt.Fprintln(e.stderr, "omnifleet build-cgroup:", err)
	})
}
