// Package placement chooses where one job runs. Omnigent places explicitly, on one host or in
// a managed sandbox, and neither schedules by capacity nor moves a running session; this package
// is that missing rule, and nothing more: it reads what the server says is online and what this
// tool knows it has started, and it names every fallback it takes.
package placement

import (
	"errors"
	"fmt"
	"slices"

	"github.com/JorisJonkers-dev/omnigent-fleet/internal/policy"
)

// ErrNoHost is returned when no host may take the job.
var ErrNoHost = errors.New("no host may take this job")

// State is what is known about the hosts right now.
type State struct {
	// Online holds the Omnigent host ids the server reports connected.
	Online map[string]bool
	// Used counts, per host role, the sessions this tool started there that have not been seen
	// to end. A host that went offline keeps its count: lost connection is not proof a job stopped.
	Used map[string]int
}

// Request is one job to place.
type Request struct {
	Kind       string
	Profile    string
	Private    bool
	NoFallback bool
}

// Decision is where the job goes, and why.
type Decision struct {
	Host     policy.Host
	Fallback bool
	Reasons  []string
}

// Decide places a job, or says why it cannot be placed.
func Decide(p policy.Policy, inv policy.Inventory, s State, req Request) (Decision, error) {
	kind, ok := p.Placement.JobKinds[req.Kind]
	if !ok {
		return Decision{}, fmt.Errorf("unknown job kind %q", req.Kind)
	}
	pr, ok := p.Profile(req.Profile)
	if !ok {
		return Decision{}, fmt.Errorf("unknown profile %q", req.Profile)
	}
	if err := privacy(p, pr, req.Private); err != nil {
		return Decision{}, err
	}
	var reasons []string
	order := slices.Concat(kind.Prefer, kind.Fallback)
	for i, role := range order {
		h, why := eligible(inv, s, pr, role)
		if why != "" {
			reasons = append(reasons, role+": "+why)
			continue
		}
		fallback := i >= len(kind.Prefer)
		if fallback && req.NoFallback {
			reasons = append(reasons, role+": a fallback, and --no-fallback was given")
			break
		}
		if fallback {
			reasons = append(reasons, role+": taken as the fallback")
		}
		return Decision{Host: h, Fallback: fallback, Reasons: reasons}, nil
	}
	return Decision{Reasons: reasons}, ErrNoHost
}

// privacy refuses a public-only profile for a private repository.
func privacy(p policy.Policy, pr policy.Profile, private bool) error {
	if !private {
		return nil
	}
	for _, id := range pr.Routes {
		if r, _ := p.Route(id); r.DataScope == "public" {
			return fmt.Errorf("profile %s sends prompts to public-only route %s; a private repository never gets it", pr.ID, id)
		}
	}
	return nil
}

// eligible returns the host of a role, or why it cannot take the job.
func eligible(inv policy.Inventory, s State, pr policy.Profile, role string) (policy.Host, string) {
	if !slices.Contains(pr.Hosts, role) {
		return policy.Host{}, "profile " + pr.ID + " does not run here"
	}
	i := slices.IndexFunc(inv.Hosts, func(h policy.Host) bool { return h.Role == role })
	if i < 0 {
		return policy.Host{}, "not in the inventory"
	}
	h := inv.Hosts[i]
	switch {
	case !h.IsEnabled():
		return h, "disabled in the inventory"
	case !slices.Contains(h.Profiles, pr.ID):
		return h, "the inventory does not install profile " + pr.ID + " here"
	case h.HostID == "":
		return h, "not registered with the server yet"
	case !s.Online[h.HostID]:
		return h, "offline"
	case s.Used[role] >= h.Slots:
		return h, fmt.Sprintf("all %d slots in use", h.Slots)
	}
	return h, ""
}
