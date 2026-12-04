package render

import (
	"os"
	"strings"
	"testing"

	"github.com/JorisJonkers-dev/omnigent-fleet/internal/policy"
)

func repoPolicy(t *testing.T) policy.Policy {
	t.Helper()
	p, err := policy.Load("../../policy")
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func find(files []File, path string) string {
	for _, f := range files {
		if f.Path == path {
			return string(f.Body)
		}
	}
	return ""
}

func TestTheCommittedBundlesMatchThePolicy(t *testing.T) {
	files, err := Bundles(repoPolicy(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		got, err := os.ReadFile("../../" + f.Path)
		if err != nil || string(got) != string(f.Body) {
			t.Errorf("%s is stale; run `omnifleet render`", f.Path)
		}
	}
}

func TestAReadOnlyProfileGetsNoWritablePathAndOnlyItsInferenceHost(t *testing.T) {
	files, _ := Bundles(repoPolicy(t))
	cfg := find(files, "bundles/pi-read-only/config.yaml")
	for _, want := range []string{"write_paths: []", "allow_network: false", "'* litellm.jorisjonkers.dev/**'", "model: vibe-api/mistral-medium", "name: fleet-pi-read-only"} {
		if !strings.Contains(cfg, want) {
			t.Errorf("config lacks %q:\n%s", want, cfg)
		}
	}
	if strings.Contains(cfg, "packages.jorisjonkers.dev") {
		t.Error("a read-only scout reaches the package proxy")
	}
	if agents := find(files, "bundles/pi-read-only/AGENTS.md"); !strings.Contains(agents, "You change nothing") {
		t.Errorf("instructions do not say read only:\n%s", agents)
	}
}

func TestAWebProfileHasOpenNetworkAndNoEgressRules(t *testing.T) {
	files, _ := Bundles(repoPolicy(t))
	cfg := find(files, "bundles/pi-read-web/config.yaml")
	if !strings.Contains(cfg, "allow_network: true") || strings.Contains(cfg, "egress_rules") {
		t.Fatalf("web profile:\n%s", cfg)
	}
}

func TestAFreeWritingProfileReachesPackagesAndSaysPublicOnly(t *testing.T) {
	files, _ := Bundles(repoPolicy(t))
	cfg := find(files, "bundles/opencode-zen-free/config.yaml")
	for _, want := range []string{"'* opencode.ai/**'", "'* packages.jorisjonkers.dev/**'", "- .", "model: deepseek-v4.1-flash-free"} {
		if !strings.Contains(cfg, want) {
			t.Errorf("config lacks %q:\n%s", want, cfg)
		}
	}
	agents := find(files, "bundles/opencode-zen-free/AGENTS.md")
	if !strings.Contains(agents, "public repositories only") || !strings.Contains(agents, "Do not commit") {
		t.Errorf("instructions:\n%s", agents)
	}
}

func TestTheVibeProfileRunsVibeOnItsGatewayProvider(t *testing.T) {
	files, _ := Bundles(repoPolicy(t))
	cfg := find(files, "bundles/vibe/config.yaml")
	for _, want := range []string{"harness: acp:vibe", "model: litellm-vibe-cli/mistral-vibe-cli-with-tools", "'* litellm.jorisjonkers.dev/**'"} {
		if !strings.Contains(cfg, want) {
			t.Errorf("config lacks %q:\n%s", want, cfg)
		}
	}
}

func TestBundlesFailOnAnUnknownRouteOrAnEndpointWithoutAHost(t *testing.T) {
	p := repoPolicy(t)
	p.Profiles.Profiles[0].Routes = []string{"gone"}
	if _, err := Bundles(p); err == nil {
		t.Error("no error for an unknown route")
	}
	for _, endpoint := range []string{"not a url", "%zz"} {
		p = repoPolicy(t)
		p.Routes.Endpoints["gateway"] = endpoint
		if _, err := Bundles(p); err == nil || !strings.Contains(err.Error(), "has no host") {
			t.Errorf("endpoint %q: err = %v", endpoint, err)
		}
	}
}

func TestAHostConfigHasOneGatewayProviderWithOneCredential(t *testing.T) {
	p := repoPolicy(t)
	h := policy.Host{Role: "desktop", Name: "d", Profiles: []string{"supervisor", "pi-read-only", "pi-paid-implement", "pi-free", "vibe", "opencode-zen-free"}}
	body, err := HostConfig(p, h, HostOptions{Launchers: "/l"})
	if err != nil {
		t.Fatal(err)
	}
	cfg := string(body)
	for _, want := range []string{"command: /l/claude-personal", "command: /l/vibe-acp", "gateway:", "agent-kit-secret get OMNIGENT_GATEWAY_KEY", "default: vibe-api/mistral-medium"} {
		if !strings.Contains(cfg, want) {
			t.Errorf("host config lacks %q:\n%s", want, cfg)
		}
	}
	if n := strings.Count(cfg, "kind: gateway"); n != 1 {
		t.Errorf("%d gateway providers, want 1:\n%s", n, cfg)
	}
}

func TestAHostWithOnlyOpenCodeRoutesGetsAnEmptyConfig(t *testing.T) {
	body, err := HostConfig(repoPolicy(t), policy.Host{Role: "laptop", Profiles: []string{"opencode-zen-free", "opencode-go"}}, HostOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(body), "providers") || strings.Contains(string(body), "acp") || strings.Contains(string(body), "harness") {
		t.Fatalf("config:\n%s", body)
	}
}

func TestAHostConfigRefusesAnUnknownProfile(t *testing.T) {
	if _, err := HostConfig(repoPolicy(t), policy.Host{Role: "x", Profiles: []string{"ghost"}}, HostOptions{}); err == nil {
		t.Fatal("no error for an unknown profile")
	}
}

func TestTheCoordinatorSpawnsWorkersAndKeepsItsOwnClaudeHome(t *testing.T) {
	files, _ := Bundles(repoPolicy(t))
	cfg := find(files, "bundles/supervisor/config.yaml")
	for _, want := range []string{"spawn: true", "type: none", "harness: claude-native"} {
		if !strings.Contains(cfg, want) {
			t.Errorf("config lacks %q:\n%s", want, cfg)
		}
	}
	if worker := find(files, "bundles/pi-free/config.yaml"); strings.Contains(worker, "spawn") || strings.Contains(worker, "type: none") {
		t.Errorf("a worker spawns or runs unconfined:\n%s", worker)
	}
}

func TestAHostConfigListsAcpAgentsInNameOrder(t *testing.T) {
	p := repoPolicy(t)
	vibe, _ := p.Route("vibe")
	other := vibe
	other.ID, other.Harness = "aaa", "acp:aaa"
	p.Routes.Routes = append(p.Routes.Routes, other)
	p.Profiles.Profiles = append(p.Profiles.Profiles, policy.Profile{ID: "aaa", Routes: []string{"aaa"}})
	body, _ := HostConfig(p, policy.Host{Profiles: []string{"vibe", "aaa"}}, HostOptions{Launchers: "/l"})
	cfg := string(body)
	if strings.Index(cfg, "name: aaa") > strings.Index(cfg, "name: vibe") {
		t.Fatalf("acp agents not in name order:\n%s", cfg)
	}
}
