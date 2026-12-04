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
					Native: &Native{Endpoint: "claude", Launcher: "claude-personal"},
				},
			},
		},
		Profiles: Profiles{Profiles: []Profile{
			{ID: "scout", Routes: []string{"paid", "paid2"}, Access: "read-only", Network: "inference", Hosts: []string{"desktop", "managed"}, Limits: Limits{MaxUSD: 1}},
			{ID: "cheap", Routes: []string{"free"}, Access: "write-assigned", Network: "packages", Hosts: []string{"laptop"}},
			{ID: "sup", Routes: []string{"coord"}, Access: "write-assigned", Network: "web", Hosts: []string{"laptop"}, Integration: true},
		}},
		Placement: Placement{JobKinds: map[string]JobKind{"heavy": {Prefer: []string{"desktop"}, Fallback: []string{"managed"}}}},
	}
	inv := Inventory{Hosts: []Host{
		{Role: "desktop", OS: "linux", Sandbox: "linux_bwrap", WorkspaceRoot: "/w", Slots: 2, Profiles: []string{"scout"}},
		{Role: "laptop", OS: "darwin", Sandbox: "darwin_seatbelt", WorkspaceRoot: "/u", Slots: 1, Profiles: []string{"cheap", "sup"}},
		{Role: "managed", Sandbox: "pod", Slots: 1, Profiles: []string{"scout"}},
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
		{"an enabled route with no models", func(p *Policy, _ *Inventory) { p.Routes.Routes[0].Models = nil }, "enabled with no models"},
		{"a default model outside the models", func(p *Policy, _ *Inventory) { p.Routes.Routes[0].DefaultModel = "z" }, "default_model"},
		{"a candidate with an unknown claim", func(p *Policy, _ *Inventory) { p.Routes.Routes[0].Candidates[0].Claim = "maybe" }, "unknown claim"},
		{"an unknown path", func(p *Policy, _ *Inventory) { p.Routes.Routes[0].Path = "direct" }, "unknown path"},
		{"a native route without its block", func(p *Policy, _ *Inventory) { p.Routes.Routes[3].Native = nil }, "a native route has"},
		{"a native route with a gateway block", func(p *Policy, _ *Inventory) { p.Routes.Routes[3].Gateway = &Gateway{} }, "a native route has"},
		{"a native route on an undeclared endpoint", func(p *Policy, _ *Inventory) { p.Routes.Routes[3].Native.Endpoint = "nope" }, "is not declared"},
		{"a coordinator without a launcher", func(p *Policy, _ *Inventory) { p.Routes.Routes[4].Native.Launcher = "" }, "names no launcher"},
		{"a Vibe route without a launcher", func(p *Policy, _ *Inventory) {
			p.Routes.Routes[4].Harness, p.Routes.Routes[4].Native.Launcher = "acp:vibe", ""
		}, "names no launcher"},
		{"a Zen model not named free", func(p *Policy, _ *Inventory) { p.Routes.Routes[3].Models = []string{"x"} }, "is not a -free id"},
		{"a gateway route without its block", func(p *Policy, _ *Inventory) { p.Routes.Routes[0].Gateway = nil }, "a gateway route has"},
		{"a gateway route with a native block", func(p *Policy, _ *Inventory) { p.Routes.Routes[0].Native = &Native{} }, "a gateway route has"},
		{"no gateway endpoint", func(p *Policy, _ *Inventory) { delete(p.Routes.Endpoints, "gateway") }, "gateway_credential is not declared"},
		{"no gateway credential", func(p *Policy, _ *Inventory) { p.Routes.GatewayCredential = "" }, "gateway_credential is not declared"},
		{"no model prefix", func(p *Policy, _ *Inventory) { p.Routes.Routes[1].Gateway.ModelPrefix = "" }, "names no model prefix"},
		{"a free route on a prefix that bills", func(p *Policy, _ *Inventory) { p.Routes.Routes[2].Gateway.ModelPrefix = "paid/" }, `prefix "paid/"`},
		{"a private route on the free pool", func(p *Policy, _ *Inventory) { p.Routes.Routes[0].Gateway.ModelPrefix = "free/" }, "public-only"},
		{"a duplicate profile", func(p *Policy, _ *Inventory) {
			p.Profiles.Profiles = append(p.Profiles.Profiles, p.Profiles.Profiles[1])
		}, "duplicate profile id"},
		{"an unknown access", func(p *Policy, _ *Inventory) { p.Profiles.Profiles[0].Access = "rw" }, "unknown access"},
		{"an unknown network", func(p *Policy, _ *Inventory) { p.Profiles.Profiles[0].Network = "lan" }, "unknown network"},
		{"an unknown profile host role", func(p *Policy, _ *Inventory) { p.Profiles.Profiles[0].Hosts = []string{"phone"} }, "unknown host role"},
		{"a profile with no routes", func(p *Policy, _ *Inventory) { p.Profiles.Profiles[0].Routes = nil }, "names no route"},
		{"a profile on an unknown route", func(p *Policy, _ *Inventory) { p.Profiles.Profiles[0].Routes = []string{"paid", "gone"} }, "unknown route"},
		{"a profile mixing pricing", func(p *Policy, _ *Inventory) { p.Profiles.Profiles[0].Routes = []string{"paid", "zen"} }, "differs from"},
		{"a profile mixing data scope", func(p *Policy, _ *Inventory) {
			p.Routes.Routes[1].DataScope = "public"
		}, "differs from"},
		{"a profile mixing harness", func(p *Policy, _ *Inventory) { p.Routes.Routes[1].Harness = "acp:x" }, "differs from"},
		{"a free profile with a spend limit", func(p *Policy, _ *Inventory) { p.Profiles.Profiles[1].Limits.MaxUSD = 1 }, "carries a spend limit"},
		{"an integrating worker", func(p *Policy, _ *Inventory) { p.Profiles.Profiles[0].Integration = true }, "only the coordinator"},
		{"a coordinator that does not integrate", func(p *Policy, _ *Inventory) { p.Profiles.Profiles[2].Integration = false }, "only the coordinator"},
		{"an unknown placement role", func(p *Policy, _ *Inventory) {
			p.Placement.JobKinds["heavy"] = JobKind{Prefer: []string{"desktop"}, Fallback: []string{"cloud"}}
		}, "unknown host role"},
		{"a duplicate inventory role", func(_ *Policy, inv *Inventory) { inv.Hosts = append(inv.Hosts, inv.Hosts[0]) }, "duplicate host role"},
		{"an unknown inventory role", func(_ *Policy, inv *Inventory) { inv.Hosts[0].Role = "server" }, "unknown host role"},
		{"a host with no slots", func(_ *Policy, inv *Inventory) { inv.Hosts[0].Slots = 0 }, "has no slots"},
		{"a host with an unknown profile", func(_ *Policy, inv *Inventory) { inv.Hosts[0].Profiles = []string{"ghost"} }, "unknown profile"},
		{"a managed host outside a pod", func(_ *Policy, inv *Inventory) { inv.Hosts[2].Sandbox = "linux_bwrap" }, "runs in a pod"},
		{"an unknown host os", func(_ *Policy, inv *Inventory) { inv.Hosts[0].OS = "windows" }, `os "windows"`},
		{"a host os on the wrong sandbox", func(_ *Policy, inv *Inventory) { inv.Hosts[1].Sandbox = "linux_bwrap" }, `os "darwin"`},
		{"a relative workspace root", func(_ *Policy, inv *Inventory) { inv.Hosts[0].WorkspaceRoot = "w" }, "is not absolute"},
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
