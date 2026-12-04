package policy

import (
	"os"
	"path/filepath"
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
	profilesYAML  = "profiles:\n  - {id: p, routes: [a], access: read-only, network: inference, hosts: [desktop]}\n"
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
	dir := writeFiles(t, map[string]string{"routes.yaml": routesYAML, "profiles.yaml": profilesYAML, "placement.yaml": placementYAML})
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
		{"no placement file", map[string]string{"routes.yaml": routesYAML, "profiles.yaml": profilesYAML}, "placement.yaml"},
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
