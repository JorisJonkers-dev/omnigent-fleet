package policy

import (
	"fmt"
	"path"
	"slices"
	"strings"
)

// Finding is one rule a declaration breaks.
type Finding struct {
	Where string
	Rule  string
}

func (f Finding) String() string {
	return f.Where + ": " + f.Rule
}

// vocabulary is the set of values each enumerated field may take.
type vocabulary struct {
	pricings, statuses, scopes, claims, accesses, networks, roles, harnesses []string
	// costlessPrefixes are the gateway prefixes that never bill: the free pool and the private
	// local server.
	costlessPrefixes []string
}

func vocab() vocabulary {
	return vocabulary{
		pricings:         []string{"subscription", "metered", "free", "included"},
		statuses:         []string{"enabled", "unverified", "disabled"},
		scopes:           []string{"any", "public"},
		claims:           []string{"free", "included", "metered", "unknown"},
		accesses:         []string{"read-only", "write-assigned"},
		networks:         []string{"inference", "web", "packages"},
		roles:            []string{"desktop", "laptop", "managed"},
		harnesses:        []string{"claude-native", "pi", "opencode-native"},
		costlessPrefixes: []string{"free/", "local/"},
	}
}

// sandboxFor is the sandbox Omnigent uses on a connected host's operating system.
func sandboxFor(os string) string {
	switch os {
	case "linux":
		return "linux_bwrap"
	case "darwin":
		return "darwin_seatbelt"
	}
	return ""
}

// costless reports whether a pricing must never bill beyond what is already paid for.
func costless(pricing string) bool {
	return pricing == "free" || pricing == "included"
}

// Validate checks the policy, and the inventory when one is given, and returns every finding.
func Validate(p Policy, inv *Inventory) []Finding {
	var out []Finding
	add := func(where, format string, args ...any) {
		out = append(out, Finding{Where: where, Rule: fmt.Sprintf(format, args...)})
	}
	routeIDs := map[string]bool{}
	for _, r := range p.Routes.Routes {
		checkRoute(p, r, routeIDs, add)
	}
	profileIDs := map[string]bool{}
	for _, pr := range p.Profiles.Profiles {
		checkProfile(p, pr, profileIDs, add)
	}
	for name, kind := range p.Placement.JobKinds {
		for _, role := range slices.Concat(kind.Prefer, kind.Fallback) {
			if !slices.Contains(vocab().roles, role) {
				add("placement/"+name, "unknown host role %q", role)
			}
		}
	}
	if inv != nil {
		checkInventory(p, *inv, add)
	}
	return out
}

type adder func(where, format string, args ...any)

func checkRoute(p Policy, r Route, seen map[string]bool, add adder) {
	where := "route/" + r.ID
	if seen[r.ID] {
		add(where, "duplicate route id")
	}
	seen[r.ID] = true
	if !slices.Contains(vocab().harnesses, r.Harness) && !strings.HasPrefix(r.Harness, "acp:") {
		add(where, "unknown harness %q", r.Harness)
	}
	if !slices.Contains(vocab().pricings, r.Pricing) {
		add(where, "unknown pricing %q", r.Pricing)
	}
	if !slices.Contains(vocab().statuses, r.Status) {
		add(where, "unknown status %q", r.Status)
	}
	if !slices.Contains(vocab().scopes, r.DataScope) {
		add(where, "unknown data_scope %q", r.DataScope)
	}
	if r.Entitlement == "" {
		add(where, "names no entitlement")
	}
	if r.Status == "enabled" && len(r.Models) == 0 {
		add(where, "is enabled with no models")
	}
	if r.DefaultModel != "" && !slices.Contains(r.Models, r.DefaultModel) {
		add(where, "default_model %q is not one of its models", r.DefaultModel)
	}
	for _, c := range r.Candidates {
		if !slices.Contains(vocab().claims, c.Claim) {
			add(where, "candidate %q has unknown claim %q", c.ID, c.Claim)
		}
	}
	switch r.Path {
	case "native":
		checkNative(p, r, where, add)
	case "gateway":
		checkGateway(p, r, where, add)
	default:
		add(where, "unknown path %q", r.Path)
	}
}

func checkNative(p Policy, r Route, where string, add adder) {
	if r.Native == nil || r.Gateway != nil {
		add(where, "a native route has a native block and no gateway block")
		return
	}
	if _, ok := p.Routes.Endpoints[r.Native.Endpoint]; !ok {
		add(where, "endpoint %q is not declared", r.Native.Endpoint)
	}
	// Claude Code and Vibe start signed in to one account; the launcher is what picks it.
	if (r.Harness == "claude-native" || strings.HasPrefix(r.Harness, "acp:")) && r.Native.Launcher == "" {
		add(where, "names no launcher, so nothing picks its account")
	}
	// A Zen free model is named free by OpenCode itself: Zen bills every other id.
	if r.Native.Provider == "opencode" {
		for _, m := range r.Models {
			if !strings.HasSuffix(m, "-free") {
				add(where, "Zen model %q is not a -free id", m)
			}
		}
	}
}

func checkGateway(p Policy, r Route, where string, add adder) {
	g := r.Gateway
	if g == nil || r.Native != nil {
		add(where, "a gateway route has a gateway block and no native block")
		return
	}
	if _, ok := p.Routes.Endpoints["gateway"]; !ok || p.Routes.GatewayCredential == "" {
		add(where, "the gateway endpoint or gateway_credential is not declared")
	}
	if g.ModelPrefix == "" {
		add(where, "names no model prefix")
	}
	// A costless route reaches only a prefix that never bills, so nothing billable is a fallback.
	if costless(r.Pricing) && !slices.Contains(vocab().costlessPrefixes, g.ModelPrefix) {
		add(where, "a %s route uses prefix %q, which can bill", r.Pricing, g.ModelPrefix)
	}
	if r.DataScope == "any" && g.ModelPrefix == "free/" {
		add(where, "the free pool is public-only and this route serves private work")
	}
}

func checkProfile(p Policy, pr Profile, seen map[string]bool, add adder) {
	where := "profile/" + pr.ID
	if seen[pr.ID] {
		add(where, "duplicate profile id")
	}
	seen[pr.ID] = true
	if !slices.Contains(vocab().accesses, pr.Access) {
		add(where, "unknown access %q", pr.Access)
	}
	if !slices.Contains(vocab().networks, pr.Network) {
		add(where, "unknown network %q", pr.Network)
	}
	for _, h := range pr.Hosts {
		if !slices.Contains(vocab().roles, h) {
			add(where, "unknown host role %q", h)
		}
	}
	if len(pr.Routes) == 0 {
		add(where, "names no route")
		return
	}
	first := checkProfileRoutes(p, pr, where, add)
	if costless(first.Pricing) && pr.Limits.MaxUSD != 0 {
		add(where, "a %s profile carries a spend limit, so something in it could bill", first.Pricing)
	}
	if pr.Integration != (first.Harness == "claude-native") {
		add(where, "only the coordinator's claude-native profile integrates, and it always does")
	}
}

// checkProfileRoutes checks that every route of a profile shares the first one's pricing, data
// scope and harness, and returns the first route.
func checkProfileRoutes(p Policy, pr Profile, where string, add adder) Route {
	var first Route
	for i, id := range pr.Routes {
		r, ok := p.Route(id)
		if !ok {
			add(where, "unknown route %q", id)
			continue
		}
		if i == 0 {
			first = r
		}
		// Moving down a profile's routes never changes who pays or what data may be sent.
		if r.Pricing != first.Pricing || r.DataScope != first.DataScope || r.Harness != first.Harness {
			add(where, "route %q differs from %q in pricing, data scope or harness", id, first.ID)
		}
	}
	return first
}

func checkInventory(p Policy, inv Inventory, add adder) {
	seen := map[string]bool{}
	for _, h := range inv.Hosts {
		where := "inventory/" + h.Role
		if seen[h.Role] {
			add(where, "duplicate host role")
		}
		seen[h.Role] = true
		checkHost(p, h, where, add)
	}
}

func checkHost(p Policy, h Host, where string, add adder) {
	if !slices.Contains(vocab().roles, h.Role) {
		add(where, "unknown host role")
	}
	if h.Slots < 1 {
		add(where, "has no slots")
	}
	for _, id := range h.Profiles {
		if _, ok := p.Profile(id); !ok {
			add(where, "unknown profile %q", id)
		}
	}
	if h.Role == "managed" {
		if h.Sandbox != "pod" {
			add(where, "a managed host runs in a pod")
		}
		return
	}
	if want := sandboxFor(h.OS); want == "" || h.Sandbox != want {
		add(where, "os %q needs sandbox %q, not %q", h.OS, want, h.Sandbox)
	}
	if !path.IsAbs(h.WorkspaceRoot) {
		add(where, "workspace_root %q is not absolute", h.WorkspaceRoot)
	}
}
