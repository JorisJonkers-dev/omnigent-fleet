package policy

import (
	"fmt"
	"maps"
	"net/url"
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
	pricings, statuses, scopes, claims, accesses, networks, roles, harnesses, efforts, thinking []string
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
		efforts:          []string{"none", "minimal", "low", "medium", "high", "xhigh", "max"},
		thinking:         []string{"off", "low", "medium", "high", "xhigh", "max"},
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
	checkEndpoints(p, add)
	checkRoles(p, add)
	checkChains(p, add)
	if inv != nil {
		checkInventory(*inv, add)
	}
	return out
}

type adder func(where, format string, args ...any)

// checkEndpoints refuses an endpoint that names no host: the host config and the workers' model
// traffic go there.
func checkEndpoints(p Policy, add adder) {
	for _, name := range slices.Sorted(maps.Keys(p.Routes.Endpoints)) {
		if u, err := url.Parse(p.Routes.Endpoints[name]); err != nil || u.Hostname() == "" {
			add("endpoint/"+name, "%q has no host", p.Routes.Endpoints[name])
		}
	}
}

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
	// A gateway route may leave its models out: the gateway's own listing, under the route's
	// prefix, is then its model list. Any other route has no listing to ask and must declare them.
	if r.Status == "enabled" && len(r.Models) == 0 && r.Path != "gateway" {
		add(where, "is enabled with no models")
	}
	if r.DefaultModel != "" && len(r.Models) > 0 && !slices.Contains(r.Models, r.DefaultModel) {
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
	// Pi has no sign-in of its own: the host's one gateway provider is its only way to a model.
	if r.Harness == "pi" {
		add(where, "a Pi route goes through the gateway")
	}
	// Claude Code and Vibe start signed in to one account; the launcher is what picks it.
	if (r.Harness == "claude-native" || strings.HasPrefix(r.Harness, "acp:")) && r.Native.Launcher == "" {
		add(where, "names no launcher, so nothing picks its account")
	}
	checkAccounts(p, r, where, add)
	// A Zen free model is named free by OpenCode itself: Zen bills every other id.
	if r.Native.Provider == "opencode" {
		for _, m := range r.Models {
			if !strings.HasSuffix(m, "-free") {
				add(where, "Zen model %q is not a -free id", m)
			}
		}
	}
}

// checkAccounts checks the accounts a native client's launcher spends. A plan's key works as the
// plan only from the plan's own client: Mistral bills a Vibe key that comes through the gateway as
// API use. So the route itself never runs on the gateway; only an account with a model prefix, an
// API allowance, does.
func checkAccounts(p Policy, r Route, where string, add adder) {
	if r.Native.Endpoint == "gateway" {
		add(where, "a native route runs on its client's own endpoint: through the gateway its plan is billed as API use")
	}
	if strings.HasPrefix(r.Harness, "acp:") && len(r.Native.Accounts) == 0 {
		add(where, "names no account, so its launcher has no key to start on")
	}
	for _, a := range r.Native.Accounts {
		if a.ID == "" || a.Credential == "" {
			add(where, "account %q names no id or no credential", a.ID)
		}
		if _, ok := p.Routes.Endpoints[a.Endpoint]; !ok {
			add(where, "account %q: endpoint %q is not declared", a.ID, a.Endpoint)
		}
		if (a.Endpoint == "gateway") != (a.ModelPrefix != "") {
			add(where, "account %q: an account on the gateway, and no other, has a model prefix", a.ID)
		}
	}
	checkModelSettings(r, where, add)
}

// checkModelSettings checks what a native route says about single models: each is one of its own,
// and its thinking level is one Vibe knows.
func checkModelSettings(r Route, where string, add adder) {
	unknown := func(id string) bool {
		return !slices.ContainsFunc(r.Models, func(m string) bool { return m[strings.LastIndex(m, "/")+1:] == id })
	}
	for _, id := range slices.Sorted(maps.Keys(r.Native.ModelIDs)) {
		if unknown(id) {
			add(where, "model_ids names %q, which is not one of its models", id)
		}
	}
	for _, id := range slices.Sorted(maps.Keys(r.Native.Thinking)) {
		if unknown(id) {
			add(where, "thinking names %q, which is not one of its models", id)
		}
		if level := r.Native.Thinking[id]; !slices.Contains(vocab().thinking, level) {
			add(where, "thinking %q of %s is no level Vibe knows", level, id)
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
	// OpenCode reaches the gateway through a provider of its own, with a key of its own: a key
	// cannot tell which client calls it.
	if r.Harness == "opencode-native" && (!strings.HasPrefix(g.Provider, "litellm-") || g.Credential == "") {
		add(where, "an OpenCode gateway route names a litellm-* provider and its credential")
	}
	if r.Harness == "pi" && (g.Provider != "" || g.Credential != "") {
		add(where, "a Pi gateway route uses the host's gateway_credential and names no provider")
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
	if len(pr.Routes) == 0 {
		add(where, "names no route")
		return
	}
	if pr.Access == "write-assigned" && pr.Network == "web" && !pr.Integration {
		add(where, "write access with the open web: a worker that can write and reach any host can be steered by one page")
	}
	first := checkProfileRoutes(p, pr, where, add)
	// A coordinator runs on Claude Code, or on an ACP client, which gets Omnigent's session tools too.
	// Claude Code runs nothing else in the fleet; an ACP client also runs workers.
	claude := first.Harness == "claude-native"
	if claude && !pr.Integration {
		add(where, "a claude-native profile is a coordinator, so it integrates")
	}
	if pr.Integration && !claude && !strings.HasPrefix(first.Harness, "acp:") {
		add(where, "only a coordinator integrates, and it runs on claude-native or an ACP client")
	}
}

// checkProfileRoutes checks that every route of a profile exists and shares the first one's
// harness, and returns the first route. Pricing and data scope may differ: the profile carries
// routes of mixed scope, and the model chosen per delegation decides what may be sent.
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
			continue
		}
		// A profile is one executor shape, so its routes all run on the same harness.
		if r.Harness != first.Harness {
			add(where, "route %q is on harness %q, but %q is on %q", id, r.Harness, first.ID, first.Harness)
		}
	}
	return first
}

func checkInventory(inv Inventory, add adder) {
	seen := map[string]bool{}
	for _, h := range inv.Hosts {
		where := "inventory/" + h.Role
		if seen[h.Role] {
			add(where, "duplicate host role")
		}
		seen[h.Role] = true
		checkHost(h, where, add)
	}
}

func checkHost(h Host, where string, add adder) {
	if !slices.Contains(vocab().roles, h.Role) {
		add(where, "unknown host role")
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
	if !path.IsAbs(h.ToolsRoot) {
		add(where, "tools_root %q is not absolute", h.ToolsRoot)
	}
}

// checkRoles holds the worker roles and the worker harnesses to each other: role ids and worker
// harness ids are unique, and every worker harness has at least one route that is not disabled.
func checkRoles(p Policy, add adder) {
	roles := map[string]bool{}
	for _, role := range p.Profiles.Roles {
		if roles[role.ID] {
			add("roles/"+role.ID, "duplicate role id")
		}
		roles[role.ID] = true
	}
	checkWorkerHarnesses(p, add)
}

// checkWorkerHarnesses reports a duplicate worker harness id, and a worker harness that no
// enabled-or-unverified route runs on.
func checkWorkerHarnesses(p Policy, add adder) {
	seen := map[string]bool{}
	for _, wh := range p.Profiles.WorkerHarnesses {
		where := "worker_harnesses/" + wh.ID
		if seen[wh.ID] {
			add(where, "duplicate worker harness id")
		}
		seen[wh.ID] = true
		if !p.harnessHasRoute(wh.Harness) {
			add(where, "no route uses harness %q", wh.Harness)
		}
	}
}

// checkChains holds each family and each role's chain to the rest of the policy: a chain names a
// declared role, and every rung names a route and a family the policy declares.
func checkChains(p Policy, add adder) {
	for _, name := range slices.Sorted(maps.Keys(p.Chains.Families)) {
		checkFamily(name, p.Chains.Families[name], add)
	}
	for _, role := range slices.Sorted(maps.Keys(p.Chains.Chains)) {
		checkChain(p, role, p.Chains.Chains[role], add)
	}
}

// checkFamily reports a family that could never match a model, or could never be matched: a
// pattern that is not a glob matches nothing, and an empty vendor names no catalog.
func checkFamily(name string, f Family, add adder) {
	where := "family/" + name
	if f.Vendor == "" {
		add(where, "names no vendor")
	}
	if len(f.Match) == 0 {
		add(where, "names no match")
	}
	for _, pattern := range f.Match {
		if _, err := path.Match(pattern, "probe"); err != nil {
			add(where, "match %q is not a glob", pattern)
		}
	}
}

// checkChain reports a chain without a role to run it, and a rung on a route, a family or an
// effort the policy does not declare.
func checkChain(p Policy, role string, rungs []Rung, add adder) {
	where := "chain/" + role
	if !slices.ContainsFunc(p.Profiles.Roles, func(r Role) bool { return r.ID == role }) {
		add(where, "a chain for an unknown role")
	}
	for _, rung := range rungs {
		if _, ok := p.Route(rung.Route); !ok {
			add(where, "a rung on unknown route %q", rung.Route)
		}
		if _, ok := p.Chains.Families[rung.Family]; !ok {
			add(where, "a rung names unknown family %q", rung.Family)
		}
		if rung.Effort != "" && !slices.Contains(vocab().efforts, rung.Effort) {
			add(where, "unknown effort %q", rung.Effort)
		}
	}
}

// harnessHasRoute reports whether at least one route that is not disabled runs on the harness.
func (p Policy) harnessHasRoute(harness string) bool {
	for _, r := range p.Routes.Routes {
		if r.Harness == harness && r.Status != "disabled" {
			return true
		}
	}
	return false
}
