package render

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/JorisJonkers-dev/omnigent-fleet/internal/policy"
)

func TestAWorkersOpenCodeRunsWithoutAsking(t *testing.T) {
	if body := string(OpenCodeConfig(fixturePolicy(t), nil, "/s")); !strings.Contains(body, `"permission": "allow"`) {
		t.Fatalf("OpenCode asks before tools:\n%s", body)
	}
}

func TestAWorkersOpenCodeConfigDeclaresEachGatewayRouteWithItsKeyFile(t *testing.T) {
	p := fixturePolicy(t)
	body := OpenCodeConfig(p, []string{"sub/new-flash", "free/x", "metered/y"}, "/s")
	var cfg struct {
		Provider map[string]struct {
			Options map[string]string            `json:"options"`
			Models  map[string]map[string]string `json:"models"`
		} `json:"provider"`
	}
	if err := json.Unmarshal(body, &cfg); err != nil {
		t.Fatal(err)
	}
	// A route with declared models gets them and the live ids under its prefix.
	sub := cfg.Provider["litellm-sub"]
	if sub.Options["apiKey"] != "{file:/s/SUB_KEY}" || sub.Models["new-flash"]["id"] != "sub/new-flash" || sub.Models["beta-7b"]["id"] != "sub/beta-7b" {
		t.Fatalf("sub provider:\n%s", body)
	}
	// A route with none gets only the live ids under its prefix.
	pool := cfg.Provider["litellm-pool"]
	if pool.Options["apiKey"] != "{file:/s/POOL_KEY}" || pool.Models["x"]["id"] != "free/x" || len(pool.Models) != 1 {
		t.Fatalf("pool provider:\n%s", body)
	}
	if len(cfg.Provider) != 2 || strings.Contains(string(body), "metered") {
		t.Fatalf("only the enabled OpenCode gateway routes get a provider:\n%s", body)
	}
}

func TestAWorkersVibeHomeNamesTheGatewayAndTheKeyVariable(t *testing.T) {
	p := fixturePolicy(t)
	cfg := string(VibeConfig(p))
	for _, want := range []string{
		`active_model = "acme-cli/alpha-pro"`,
		`api_key_env_var = "ACP_KEY"`,
		`name = "vibe/gamma-code"`,
		`alias = "acme-cli/gamma-code"`,
	} {
		if !strings.Contains(cfg, want) {
			t.Errorf("vibe config lacks %q:\n%s", want, cfg)
		}
	}
	if n := strings.Count(cfg, "[[providers]]"); n != 1 {
		t.Errorf("%d providers, want 1:\n%s", n, cfg)
	}
	vibe, _ := p.Route("acp-plan")
	vibe.DefaultModel = ""
	p.Routes.Routes = []policy.Route{vibe}
	if strings.Contains(string(VibeConfig(p)), "active_model") {
		t.Error("a route without a default names no active model")
	}
}

func TestOnlyEnabledGatewayRoutesReachAWorkersHarnessConfigs(t *testing.T) {
	p := fixturePolicy(t)
	gogo, _ := p.Route("sub-oc")
	vibe, _ := p.Route("acp-plan")
	offGo := gogo
	offGo.Status, offGo.Gateway = "disabled", &policy.Gateway{ModelPrefix: "x/", Provider: "litellm-off", Credential: "C"}
	noNative, ownSignIn, offVibe, second := vibe, vibe, vibe, vibe
	noNative.Native = nil
	ownSignIn.Native = &policy.Native{Endpoint: "mistral", Launcher: "l"}
	offVibe.Status = "disabled"
	offVibe.Models = []string{"off-provider/m"}
	second.Models, second.DefaultModel = []string{"other/m"}, "other/m"
	p.Routes.Routes = []policy.Route{offGo, noNative, ownSignIn, offVibe, vibe, second}
	if strings.Contains(string(OpenCodeConfig(p, nil, "/s")), "litellm-off") {
		t.Error("a disabled route got an OpenCode provider")
	}
	cfg := string(VibeConfig(p))
	if strings.Count(cfg, "active_model") != 1 || strings.Contains(cfg, "off-provider") || strings.Count(cfg, "[[providers]]") != 2 {
		t.Errorf("vibe config:\n%s", cfg)
	}
}
