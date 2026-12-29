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

func TestAWorkersVibeConfigHasOneProviderPerAccountInTheOrderTheyAreSpent(t *testing.T) {
	cfg := string(VibeConfig(fixturePolicy(t)))
	last := -1
	for _, want := range []string{
		`active_model = "acme-cli/alpha-pro"`,
		"name = \"one\"\napi_base = \"https://plan.example/v1\"\napi_key_env_var = \"ONE_KEY\"\napi_style = \"openai\"\nbackend = \"mistral\"\n",
		"name = \"two\"\napi_base = \"https://plan.example/v1\"\napi_key_env_var = \"TWO_KEY\"\napi_style = \"openai\"\nbackend = \"mistral\"\n",
		"name = \"api\"\napi_base = \"https://gateway.example/v1\"\napi_key_env_var = \"ACP_KEY\"\napi_style = \"openai\"\nbackend = \"generic\"\n",
	} {
		at := strings.Index(cfg, want)
		if at <= last {
			t.Errorf("vibe config lacks %q, or has it out of order:\n%s", want, cfg)
		}
		last = at
	}
}

func TestAWorkersVibeConfigNamesNoFolderOutsideTheSession(t *testing.T) {
	cfg := string(VibeConfig(fixturePolicy(t)))
	// A worker's sandbox denies the account's own folders, and Vibe fails a session on a denied
	// skill path instead of skipping it: the config names none. The launcher links the account's
	// skills into the session's Vibe home for a coordinator, which has no sandbox.
	if strings.Contains(cfg, "skill_paths") || strings.Contains(cfg, "~") {
		t.Errorf("vibe config names a folder outside the session's sandbox:\n%s", cfg)
	}
}

func TestEveryAccountOfAVibeConfigHasEachModelUnderItsOwnName(t *testing.T) {
	cfg := string(VibeConfig(fixturePolicy(t)))
	for _, want := range []string{
		"name = \"gamma-mid\"\nprovider = \"one\"\nalias = \"one/gamma-mid\"\n",
		"name = \"gamma-code-0711\"\nprovider = \"two\"\nalias = \"two/gamma-code\"\n",
		"name = \"api/gamma-code\"\nprovider = \"api\"\nalias = \"api/gamma-code\"\n",
	} {
		if !strings.Contains(cfg, want) {
			t.Errorf("vibe config lacks %q:\n%s", want, cfg)
		}
	}
	if n := strings.Count(cfg, "[[models]]"); n != 12 {
		t.Errorf("%d models, want the 4 of the route for each of its 3 accounts:\n%s", n, cfg)
	}
}

func TestAModelThinksAsHardAsItsRouteSaysOnEveryAccount(t *testing.T) {
	cfg := string(VibeConfig(fixturePolicy(t)))
	for _, account := range []string{"one", "two", "api"} {
		if want := "alias = \"" + account + "/gamma-code\"\nthinking = \"max\"\n"; !strings.Contains(cfg, want) {
			t.Errorf("vibe config lacks %q:\n%s", want, cfg)
		}
	}
	if n := strings.Count(cfg, "thinking = "); n != 3 {
		t.Errorf("%d models with a thinking level, want the route's one for each of its 3 accounts:\n%s", n, cfg)
	}
}

func TestARouteWithoutADefaultNamesNoActiveModel(t *testing.T) {
	p := fixturePolicy(t)
	vibe, _ := p.Route("acp-plan")
	vibe.DefaultModel = ""
	p.Routes.Routes = []policy.Route{vibe}
	if cfg := string(VibeConfig(p)); strings.Contains(cfg, "active_model") {
		t.Errorf("a route without a default names an active model:\n%s", cfg)
	}
}

func TestOnlyEnabledRoutesReachAWorkersHarnessConfigs(t *testing.T) {
	p := fixturePolicy(t)
	gogo, _ := p.Route("sub-oc")
	vibe, _ := p.Route("acp-plan")
	offGo := gogo
	offGo.Status, offGo.Gateway = "disabled", &policy.Gateway{ModelPrefix: "x/", Provider: "litellm-off", Credential: "C"}
	noNative, offVibe := vibe, vibe
	noNative.Native = nil
	offVibe.Status, offVibe.DefaultModel = "disabled", "off/m"
	p.Routes.Routes = []policy.Route{offGo, noNative, offVibe, vibe}
	if strings.Contains(string(OpenCodeConfig(p, nil, "/s")), "litellm-off") {
		t.Error("a disabled route got an OpenCode provider")
	}
	cfg := string(VibeConfig(p))
	if strings.Count(cfg, "active_model") != 1 || strings.Contains(cfg, "off/m") || strings.Count(cfg, "[[providers]]") != 3 {
		t.Errorf("vibe config:\n%s", cfg)
	}
}
