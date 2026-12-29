package policy

import (
	"strings"
	"testing"
)

// base is a small policy with no findings: one paid Pi route, one free LiteLLM route, one free
// native route and the coordinator, a profile on each, and an inventory of every role.
func base() (Policy, Inventory) {
	p := Policy{
		Routes: Routes{
			Endpoints:         map[string]string{"gateway": "https://l.example/v1", "oc": "https://oc.example", "claude": "https://c.example"},
			GatewayCredential: "K",
			Routes: []Route{
				{
					ID: "paid", Harness: "pi", Entitlement: "e1", Pricing: "metered", Path: "gateway", DataScope: "any", Status: "enabled",
					Models: []string{"m"}, DefaultModel: "m", Candidates: []Candidate{{ID: "c", Claim: "unknown"}},
					Gateway: &Gateway{ModelPrefix: "paid/"},
				},
				{
					ID: "paid2", Harness: "pi", Entitlement: "e2", Pricing: "metered", Path: "gateway", DataScope: "any", Status: "unverified",
					Gateway: &Gateway{ModelPrefix: "paid2/"},
				},
				{
					ID: "free", Harness: "acp:vibe", Entitlement: "e3", Pricing: "free", Path: "gateway", DataScope: "public", Status: "disabled",
					Gateway: &Gateway{ModelPrefix: "free/"},
				},
				{
					ID: "zen", Harness: "opencode-native", Entitlement: "e4", Pricing: "free", Path: "native", DataScope: "public", Status: "unverified",
					Models: []string{"x-free"}, Native: &Native{Endpoint: "oc", Provider: "opencode"},
				},
				{
					ID: "coord", Harness: "claude-native", Entitlement: "e5", Pricing: "subscription", Path: "native", DataScope: "any", Status: "unverified",
					Native: &Native{Endpoint: "claude", Launcher: "claude"},
				},
			},
		},
		Profiles: Profiles{Profiles: []Profile{
			{ID: "scout", Routes: []string{"paid", "paid2"}, Access: "read-only", Network: "inference"},
			{ID: "cheap", Routes: []string{"free"}, Access: "write-assigned", Network: "packages"},
			{ID: "sup", Routes: []string{"coord"}, Access: "write-assigned", Network: "web", Integration: true},
		}, Roles: []Role{{ID: "look", Access: "read-only", Network: "inference"}}, WorkerHarnesses: []WorkerHarness{{ID: "pi", Harness: "pi"}}},
		Chains: Chains{
			Families: map[string]Family{"f": {Vendor: "v", Match: []string{"f-*"}}},
			Chains:   map[string][]Rung{"look": {{Route: "paid", Family: "f", Effort: "high"}}},
		},
	}
	inv := Inventory{Hosts: []Host{
		{Role: "desktop", OS: "linux", Sandbox: "linux_bwrap", WorkspaceRoot: "/w", ToolsRoot: "/w/tools"},
		{Role: "laptop", OS: "darwin", Sandbox: "darwin_seatbelt", WorkspaceRoot: "/u", ToolsRoot: "/u/tools"},
		{Role: "managed", Sandbox: "pod"},
	}}
	return p, inv
}

func TestTheBasePolicyHasNoFindings(t *testing.T) {
	p, inv := base()
	if f := Validate(p, &inv); len(f) != 0 {
		t.Fatalf("findings: %v", f)
	}
	if f := Validate(p, nil); len(f) != 0 {
		t.Fatalf("findings without an inventory: %v", f)
	}
}

func TestAProfileMayCarryRoutesOfDifferentPricingAndDataScope(t *testing.T) {
	p, inv := base()
	p.Routes.Routes[1].DataScope = "public"
	if f := Validate(p, &inv); len(f) != 0 {
		t.Fatalf("findings: %v", f)
	}
}

func TestACoordinatorMayRunOnAnACPClient(t *testing.T) {
	p, inv := base()
	p.Profiles.Profiles[1].Integration = true
	if f := Validate(p, &inv); len(f) != 0 {
		t.Fatalf("findings: %v", f)
	}
}

func TestAGatewayRouteNeedsNoModelsBecauseTheGatewayListsThem(t *testing.T) {
	p, inv := base()
	p.Routes.Routes[0].Status, p.Routes.Routes[0].Models = "enabled", nil
	if f := Validate(p, &inv); len(f) != 0 {
		t.Fatalf("an enabled gateway route without models: %v", f)
	}
	// A default model it names cannot be held to a list it does not have.
	p.Routes.Routes[0].DefaultModel = "anything"
	if f := Validate(p, &inv); len(f) != 0 {
		t.Fatalf("a default model without a model list: %v", f)
	}
}

func TestEachBrokenRuleIsReported(t *testing.T) {
	cases := []struct {
		name    string
		breakIt func(*Policy, *Inventory)
		want    string
	}{
		{"a duplicate route", func(p *Policy, _ *Inventory) { p.Routes.Routes = append(p.Routes.Routes, p.Routes.Routes[3]) }, "duplicate route id"},
		{"an unknown harness", func(p *Policy, _ *Inventory) { p.Routes.Routes[0].Harness = "codex" }, "unknown harness"},
		{"an unknown pricing", func(p *Policy, _ *Inventory) { p.Routes.Routes[0].Pricing = "cheap" }, "unknown pricing"},
		{"an unknown status", func(p *Policy, _ *Inventory) { p.Routes.Routes[0].Status = "on" }, "unknown status"},
		{"an unknown data scope", func(p *Policy, _ *Inventory) { p.Routes.Routes[0].DataScope = "team" }, "unknown data_scope"},
		{"no entitlement", func(p *Policy, _ *Inventory) { p.Routes.Routes[0].Entitlement = "" }, "names no entitlement"},
		{"an enabled native route with no models", func(p *Policy, _ *Inventory) { p.Routes.Routes[3].Models, p.Routes.Routes[3].Status = nil, "enabled" }, "enabled with no models"},
		{"a default model outside the models", func(p *Policy, _ *Inventory) { p.Routes.Routes[0].DefaultModel = "z" }, "default_model"},
		{"a candidate with an unknown claim", func(p *Policy, _ *Inventory) { p.Routes.Routes[0].Candidates[0].Claim = "maybe" }, "unknown claim"},
		{"an unknown path", func(p *Policy, _ *Inventory) { p.Routes.Routes[0].Path = "direct" }, "unknown path"},
		{"a native route without its block", func(p *Policy, _ *Inventory) { p.Routes.Routes[3].Native = nil }, "a native route has"},
		{"a native route with a gateway block", func(p *Policy, _ *Inventory) { p.Routes.Routes[3].Gateway = &Gateway{} }, "a native route has"},
		{"a native route on an undeclared endpoint", func(p *Policy, _ *Inventory) { p.Routes.Routes[3].Native.Endpoint = "nope" }, "is not declared"},
		{"a native Pi route", func(p *Policy, _ *Inventory) { p.Routes.Routes[3].Harness = "pi" }, "a Pi route goes through the gateway"},
		{"a coordinator without a launcher", func(p *Policy, _ *Inventory) { p.Routes.Routes[4].Native.Launcher = "" }, "names no launcher"},
		{"a Vibe route without a launcher", func(p *Policy, _ *Inventory) {
			p.Routes.Routes[4].Harness, p.Routes.Routes[4].Native.Launcher = "acp:vibe", ""
		}, "names no launcher"},
		{"a plan behind the gateway", func(p *Policy, _ *Inventory) { p.Routes.Routes[4].Native.Endpoint = "gateway" }, "billed as API use"},
		{"a Vibe route without an account", func(p *Policy, _ *Inventory) { p.Routes.Routes[4].Harness = "acp:vibe" }, "names no account"},
		{"an account without an id", func(p *Policy, _ *Inventory) {
			p.Routes.Routes[4].Native.Accounts = []Account{{Endpoint: "claude", Credential: "C"}}
		}, "names no id"},
		{"an account without a credential", func(p *Policy, _ *Inventory) {
			p.Routes.Routes[4].Native.Accounts = []Account{{ID: "a", Endpoint: "claude"}}
		}, "or no credential"},
		{"an account on an undeclared endpoint", func(p *Policy, _ *Inventory) {
			p.Routes.Routes[4].Native.Accounts = []Account{{ID: "a", Endpoint: "nope", Credential: "C"}}
		}, `endpoint "nope" is not declared`},
		{"a gateway account without a model prefix", func(p *Policy, _ *Inventory) {
			p.Routes.Routes[4].Native.Accounts = []Account{{ID: "a", Endpoint: "gateway", Credential: "C"}}
		}, "has a model prefix"},
		{"a plan's account with a model prefix", func(p *Policy, _ *Inventory) {
			p.Routes.Routes[4].Native.Accounts = []Account{{ID: "a", Endpoint: "claude", Credential: "C", ModelPrefix: "x/"}}
		}, "has a model prefix"},
		{"a model id for a model the route lacks", func(p *Policy, _ *Inventory) {
			p.Routes.Routes[4].Models, p.Routes.Routes[4].Native.ModelIDs = []string{"c/m"}, map[string]string{"m": "m-1", "z": "z-1"}
		}, `model_ids names "z"`},
		{"a thinking level for a model the route lacks", func(p *Policy, _ *Inventory) {
			p.Routes.Routes[4].Models, p.Routes.Routes[4].Native.Thinking = []string{"c/m"}, map[string]string{"m": "max", "z": "max"}
		}, `thinking names "z"`},
		{"a thinking level Vibe does not know", func(p *Policy, _ *Inventory) {
			p.Routes.Routes[4].Models, p.Routes.Routes[4].Native.Thinking = []string{"c/m"}, map[string]string{"m": "maximal"}
		}, `thinking "maximal" of m`},
		{"a Zen model not named free", func(p *Policy, _ *Inventory) { p.Routes.Routes[3].Models = []string{"x"} }, "is not a -free id"},
		{"a gateway route without its block", func(p *Policy, _ *Inventory) { p.Routes.Routes[0].Gateway = nil }, "a gateway route has"},
		{"a gateway route with a native block", func(p *Policy, _ *Inventory) { p.Routes.Routes[0].Native = &Native{} }, "a gateway route has"},
		{"an endpoint that is not a URL", func(p *Policy, _ *Inventory) { p.Routes.Endpoints["gateway"] = "%zz" }, "has no host"},
		{"an endpoint without a host", func(p *Policy, _ *Inventory) { p.Routes.Endpoints["gateway"] = "not a url" }, "has no host"},
		{"no gateway endpoint", func(p *Policy, _ *Inventory) { delete(p.Routes.Endpoints, "gateway") }, "gateway_credential is not declared"},
		{"no gateway credential", func(p *Policy, _ *Inventory) { p.Routes.GatewayCredential = "" }, "gateway_credential is not declared"},
		{"no model prefix", func(p *Policy, _ *Inventory) { p.Routes.Routes[1].Gateway.ModelPrefix = "" }, "names no model prefix"},
		{"an OpenCode gateway route without its provider", func(p *Policy, _ *Inventory) { p.Routes.Routes[1].Harness = "opencode-native" }, "names a litellm-* provider"},
		{"a Pi gateway route with a provider", func(p *Policy, _ *Inventory) { p.Routes.Routes[1].Gateway.Provider = "litellm-x" }, "names no provider"},
		{"a Pi gateway route with a credential", func(p *Policy, _ *Inventory) { p.Routes.Routes[1].Gateway.Credential = "C" }, "names no provider"},
		{"an OpenCode gateway route without its credential", func(p *Policy, _ *Inventory) {
			p.Routes.Routes[1].Harness, p.Routes.Routes[1].Gateway.Provider = "opencode-native", "litellm-x"
		}, "names a litellm-* provider"},
		{"a free route on a prefix that bills", func(p *Policy, _ *Inventory) { p.Routes.Routes[2].Gateway.ModelPrefix = "paid/" }, `prefix "paid/"`},
		{"an included route on a prefix that bills", func(p *Policy, _ *Inventory) {
			p.Routes.Routes[2].Pricing = "included"
			p.Routes.Routes[2].Gateway.ModelPrefix = "paid/"
		}, `prefix "paid/"`},
		{"a private route on the free pool", func(p *Policy, _ *Inventory) { p.Routes.Routes[0].Gateway.ModelPrefix = "free/" }, "public-only"},
		{"a duplicate profile", func(p *Policy, _ *Inventory) {
			p.Profiles.Profiles = append(p.Profiles.Profiles, p.Profiles.Profiles[1])
		}, "duplicate profile id"},
		{"an unknown access", func(p *Policy, _ *Inventory) { p.Profiles.Profiles[0].Access = "rw" }, "unknown access"},
		{"an unknown network", func(p *Policy, _ *Inventory) { p.Profiles.Profiles[0].Network = "lan" }, "unknown network"},
		{"a profile with no routes", func(p *Policy, _ *Inventory) { p.Profiles.Profiles[0].Routes = nil }, "names no route"},
		{"a profile on an unknown route", func(p *Policy, _ *Inventory) { p.Profiles.Profiles[0].Routes = []string{"paid", "gone"} }, "unknown route"},
		{"a profile mixing harness", func(p *Policy, _ *Inventory) { p.Routes.Routes[1].Harness = "acp:x" }, "is on harness"},
		{"a worker that writes with the open web", func(p *Policy, _ *Inventory) { p.Profiles.Profiles[1].Network = "web" }, "write access with the open web"},
		{"an integrating worker", func(p *Policy, _ *Inventory) { p.Profiles.Profiles[0].Integration = true }, "only a coordinator integrates"},
		{"a coordinator that does not integrate", func(p *Policy, _ *Inventory) { p.Profiles.Profiles[2].Integration = false }, "is a coordinator"},
		{"a duplicate inventory role", func(_ *Policy, inv *Inventory) { inv.Hosts = append(inv.Hosts, inv.Hosts[0]) }, "duplicate host role"},
		{"an unknown inventory role", func(_ *Policy, inv *Inventory) { inv.Hosts[0].Role = "server" }, "unknown host role"},
		{"a managed host outside a pod", func(_ *Policy, inv *Inventory) { inv.Hosts[2].Sandbox = "linux_bwrap" }, "runs in a pod"},
		{"an unknown host os", func(_ *Policy, inv *Inventory) { inv.Hosts[0].OS = "windows" }, `os "windows"`},
		{"a host os on the wrong sandbox", func(_ *Policy, inv *Inventory) { inv.Hosts[1].Sandbox = "linux_bwrap" }, `os "darwin"`},
		{"a relative workspace root", func(_ *Policy, inv *Inventory) { inv.Hosts[0].WorkspaceRoot = "w" }, "is not absolute"},
		{"a relative tools root", func(_ *Policy, inv *Inventory) { inv.Hosts[0].ToolsRoot = "t" }, "tools_root"},
		{"a duplicate role", func(p *Policy, _ *Inventory) { p.Profiles.Roles = append(p.Profiles.Roles, p.Profiles.Roles[0]) }, "duplicate role id"},
		{"a duplicate worker harness id", func(p *Policy, _ *Inventory) {
			p.Profiles.WorkerHarnesses = append(p.Profiles.WorkerHarnesses, p.Profiles.WorkerHarnesses[0])
		}, "duplicate worker harness id"},
		{"a worker harness no route uses", func(p *Policy, _ *Inventory) {
			p.Profiles.WorkerHarnesses = append(p.Profiles.WorkerHarnesses, WorkerHarness{ID: "ghost", Harness: "acp:ghost"})
		}, "no route uses harness"},
		{"a worker harness whose only route is disabled", func(p *Policy, _ *Inventory) {
			p.Routes.Routes[0].Status, p.Routes.Routes[1].Status = "disabled", "disabled"
		}, "no route uses harness"},
		{"a chain for an unknown role", func(p *Policy, _ *Inventory) {
			p.Chains.Chains["ghost"] = []Rung{{Route: "paid", Family: "f"}}
		}, "a chain for an unknown role"},
		{"a rung on an unknown route", func(p *Policy, _ *Inventory) {
			p.Chains.Chains["look"] = append(p.Chains.Chains["look"], Rung{Route: "gone", Family: "f"})
		}, `a rung on unknown route "gone"`},
		{"a rung naming an unknown family", func(p *Policy, _ *Inventory) {
			p.Chains.Chains["look"] = append(p.Chains.Chains["look"], Rung{Route: "paid", Family: "gone"})
		}, `a rung names unknown family "gone"`},
		{"a family with no match", func(p *Policy, _ *Inventory) { p.Chains.Families["f"] = Family{Vendor: "v"} }, "names no match"},
		{"a family with no vendor", func(p *Policy, _ *Inventory) { p.Chains.Families["f"] = Family{Match: []string{"f-*"}} }, "names no vendor"},
		{"a family whose match is not a glob", func(p *Policy, _ *Inventory) {
			p.Chains.Families["f"] = Family{Vendor: "v", Match: []string{"["}}
		}, "is not a glob"},
		{"an unknown effort", func(p *Policy, _ *Inventory) { p.Chains.Chains["look"][0].Effort = "extreme" }, `unknown effort "extreme"`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p, inv := base()
			tc.breakIt(&p, &inv)
			findings := Validate(p, &inv)
			for _, f := range findings {
				if strings.Contains(f.String(), tc.want) {
					return
				}
			}
			t.Fatalf("no finding contains %q; findings: %v", tc.want, findings)
		})
	}
}
