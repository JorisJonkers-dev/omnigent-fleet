package policy

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func writeFiles(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

const (
	routesYAML    = "endpoints: {gateway: https://l.example/v1}\ngateway_credential: K\nroutes:\n  - {id: a, harness: pi, entitlement: e, pricing: metered, path: gateway, data_scope: any, status: enabled, models: [m], gateway: {model_prefix: a/}}\n"
	profilesYAML  = "profiles:\n  - {id: p, routes: [a], access: read-only, network: inference}\n"
	chainsYAML    = "families:\n  f: {vendor: v, match: [\"f-*\"]}\nchains:\n  look: [{route: a, family: f, effort: high}]\n"
	placementYAML = "job_kinds:\n  heavy: {prefer: [desktop], fallback: [managed]}\nrules:\n  - {id: r, rule: text}\n"
)

func TestTheRepositoryPolicyLoadsAndHasNoFindings(t *testing.T) {
	p, err := Load("../../policy")
	if err != nil {
		t.Fatal(err)
	}
	inv, err := LoadInventory("../../policy/inventory.example.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if findings := Validate(p, &inv); len(findings) != 0 {
		t.Fatalf("findings: %v", findings)
	}
}

func TestLoadReadsEachPolicyFile(t *testing.T) {
	dir := writeFiles(t, map[string]string{"routes.yaml": routesYAML, "profiles.yaml": profilesYAML, "chains.yaml": chainsYAML, "placement.yaml": placementYAML})
	p, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := p.Route("a"); !ok {
		t.Fatal("route a not loaded")
	}
	if _, ok := p.Profile("p"); !ok {
		t.Fatal("profile p not loaded")
	}
	if _, ok := p.Route("missing"); ok {
		t.Fatal("found a route that is not declared")
	}
	if _, ok := p.Profile("missing"); ok {
		t.Fatal("found a profile that is not declared")
	}
	if p.Chains.Families["f"].Vendor != "v" || p.Chains.Chains["look"][0].Effort != "high" {
		t.Fatalf("chains = %+v", p.Chains)
	}
	if p.Placement.JobKinds["heavy"].Prefer[0] != "desktop" {
		t.Fatalf("placement = %+v", p.Placement)
	}
}

func TestLoadFailsOnTheFirstMissingOrMalformedFile(t *testing.T) {
	cases := []struct {
		name  string
		files map[string]string
		want  string
	}{
		{"no routes file", map[string]string{}, "routes.yaml"},
		{"no profiles file", map[string]string{"routes.yaml": routesYAML}, "profiles.yaml"},
		{"no chains file", map[string]string{"routes.yaml": routesYAML, "profiles.yaml": profilesYAML}, "chains.yaml"},
		{"no placement file", map[string]string{"routes.yaml": routesYAML, "profiles.yaml": profilesYAML, "chains.yaml": chainsYAML}, "placement.yaml"},
		{"an unknown field", map[string]string{"routes.yaml": "routez: []\n"}, "routez"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Load(writeFiles(t, tc.files))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want it to name %q", err, tc.want)
			}
		})
	}
}

func TestLoadInventoryFailsOnAMissingFile(t *testing.T) {
	if _, err := LoadInventory(filepath.Join(t.TempDir(), "none.yaml")); err == nil {
		t.Fatal("no error for a missing inventory")
	}
}

func TestAHostIsEnabledUnlessItSaysNot(t *testing.T) {
	off := false
	on := true
	cases := []struct {
		name    string
		enabled *bool
		want    bool
	}{
		{"unset", nil, true},
		{"true", &on, true},
		{"false", &off, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := (Host{Enabled: tc.enabled}).IsEnabled(); got != tc.want {
				t.Fatalf("IsEnabled = %t, want %t", got, tc.want)
			}
		})
	}
}

func TestExpandMakesARoleProfileOnEachWorkerHarness(t *testing.T) {
	p := Policy{
		Routes: Routes{Routes: []Route{
			{ID: "first", Harness: "pi", Status: "unverified"},
			{ID: "second", Harness: "pi", Status: "disabled"},
			{ID: "third", Harness: "pi", Status: "enabled"},
		}},
		Profiles: Profiles{
			WorkerHarnesses: []WorkerHarness{{ID: "pi", Harness: "pi"}, {ID: "ghost", Harness: "codex"}},
			Roles:           []Role{{ID: "look", Description: "Looks.", Access: "read-only", Network: "web"}, {ID: "do", Access: "write-assigned"}},
		},
	}
	p.Expand()
	got := p.Profiles.Profiles
	// The disabled route is left out, the harness with no route renders none, and no profile
	// carries a model.
	if len(got) != 2 || got[0].ID != "pi-look" || got[0].Network != "web" || got[1].ID != "pi-do" {
		t.Fatalf("profiles = %+v", got)
	}
	if got[0].Description != "Looks. On harness pi." || got[0].Role != "look" {
		t.Fatalf("profile = %+v", got[0])
	}
	if !slices.Equal(got[0].Routes, []string{"first", "third"}) || !slices.Equal(got[1].Routes, []string{"first", "third"}) {
		t.Fatalf("routes = %+v", got)
	}
}
