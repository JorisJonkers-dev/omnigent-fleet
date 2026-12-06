package render

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/JorisJonkers-dev/omnigent-fleet/internal/policy"
)

func TestAWorkersOpenCodeConfigDeclaresEachGatewayRouteWithItsKeyFile(t *testing.T) {
	p := repoPolicy(t)
	body := OpenCodeConfig(p, []string{"opencode-go/new-flash", "free/x", "vibe-api/y"}, "/s")
	var cfg struct {
		Provider map[string]struct {
			Options map[string]string            `json:"options"`
			Models  map[string]map[string]string `json:"models"`
		} `json:"provider"`
	}
	if err := json.Unmarshal(body, &cfg); err != nil {
		t.Fatal(err)
	}
	gogo := cfg.Provider["litellm-opencode-go"]
	if gogo.Options["apiKey"] != "{file:/s/LITELLM_OMNIGENT_OPENCODE_KEY}" || gogo.Models["new-flash"]["id"] != "opencode-go/new-flash" || gogo.Models["glm-5.3-flash"]["id"] != "opencode-go/glm-5.3-flash" {
		t.Fatalf("opencode-go provider:\n%s", body)
	}
	if cfg.Provider["litellm-free"].Options["apiKey"] != "{file:/s/LITELLM_OMNIGENT_FREE_KEY}" || cfg.Provider["litellm-free"].Models["x"]["id"] != "free/x" {
		t.Fatalf("free provider:\n%s", body)
	}
	if len(cfg.Provider) != 2 || strings.Contains(string(body), "vibe-api") {
		t.Fatalf("only the enabled OpenCode gateway routes get a provider:\n%s", body)
	}
}

func TestAWorkersVibeHomeNamesTheGatewayAndTheKeyVariable(t *testing.T) {
	p := repoPolicy(t)
	cfg := string(VibeConfig(p))
	for _, want := range []string{
		`active_model = "litellm-vibe-cli/mistral-vibe-cli-with-tools"`,
		`api_key_env_var = "LITELLM_OMNIGENT_VIBE_KEY"`,
		`name = "vibe/codestral"`,
		`alias = "litellm-vibe-cli/codestral"`,
	} {
		if !strings.Contains(cfg, want) {
			t.Errorf("vibe config lacks %q:\n%s", want, cfg)
		}
	}
	if n := strings.Count(cfg, "[[providers]]"); n != 1 {
		t.Errorf("%d providers, want 1:\n%s", n, cfg)
	}
	vibe, _ := p.Route("vibe")
	vibe.DefaultModel = ""
	p.Routes.Routes = []policy.Route{vibe}
	if strings.Contains(string(VibeConfig(p)), "active_model") {
		t.Error("a route without a default names no active model")
	}
}
