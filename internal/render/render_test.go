package render

import (
	"os"
	"slices"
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
	files, err := Bundles(repoPolicy(t), "../..")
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

func TestTheSupervisorBundleShipsTheCoordinatorSkill(t *testing.T) {
	files, err := Bundles(repoPolicy(t), "../..")
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile("../../skills/fleet-routing/SKILL.md")
	if err != nil {
		t.Fatal(err)
	}
	got := find(files, "bundles/supervisor/skills/fleet-routing/SKILL.md")
	if string(got) != string(want) {
		t.Error("the shipped skill differs from skills/fleet-routing/SKILL.md")
	}
}

func TestBundlesFailWhenTheCoordinatorSkillIsMissing(t *testing.T) {
	if _, err := Bundles(repoPolicy(t), t.TempDir()); err == nil {
		t.Error("no error for a missing skill")
	}
}

func TestAReadOnlyProfileGetsNoWritablePath(t *testing.T) {
	files, _ := Bundles(repoPolicy(t), "../..")
	cfg := find(files, "bundles/pi-scout/config.yaml")
	for _, want := range []string{"type: auto", "write_paths: []", "name: fleet-pi-scout"} {
		if !strings.Contains(cfg, want) {
			t.Errorf("config lacks %q:\n%s", want, cfg)
		}
	}
	if agents := find(files, "bundles/pi-scout/AGENTS.md"); !strings.Contains(agents, "You change nothing") {
		t.Errorf("instructions do not say read only:\n%s", agents)
	}
}

// Pi, OpenCode and ACP refuse a sandbox that names egress rules, and every worker needs the
// network for its model: no worker names them, whatever its network class.
func TestEveryWorkerHasOpenNetworkAndNoEgressRules(t *testing.T) {
	p := repoPolicy(t)
	files, _ := Bundles(p, "../..")
	for _, f := range files {
		if !strings.HasSuffix(f.Path, "config.yaml") || strings.HasPrefix(f.Path, "bundles/supervisor/config.yaml") {
			continue
		}
		cfg := string(f.Body)
		if !strings.Contains(cfg, "allow_network: true") || strings.Contains(cfg, "egress_rules") {
			t.Errorf("%s:\n%s", f.Path, cfg)
		}
	}
}

func TestEveryWorkerCanStartTheNpmClients(t *testing.T) {
	files, _ := Bundles(repoPolicy(t), "../..")
	for _, f := range files {
		if !strings.HasSuffix(f.Path, "config.yaml") || strings.HasPrefix(f.Path, "bundles/supervisor/config.yaml") {
			continue
		}
		if cfg := string(f.Body); !strings.Contains(cfg, "cwd_allow_hidden:\n            - .venv\n            - .bin\n            - .mise\n") {
			t.Errorf("%s does not keep node_modules/.bin readable:\n%s", f.Path, cfg)
		}
	}
}

func TestAVibeWorkerRunsWithoutAskingAndOthersKeepTheirDefault(t *testing.T) {
	files, _ := Bundles(repoPolicy(t), "../..")
	if cfg := find(files, "bundles/vibe-scout/config.yaml"); !strings.Contains(cfg, "permission_mode: bypassPermissions") {
		t.Errorf("vibe-scout asks before tools:\n%s", cfg)
	}
	for _, path := range []string{"bundles/pi-scout/config.yaml", "bundles/supervisor/config.yaml"} {
		if cfg := find(files, path); strings.Contains(cfg, "permission_mode") {
			t.Errorf("%s sets a permission mode:\n%s", path, cfg)
		}
	}
}

func TestAWritingProfileWritesItsWorkspace(t *testing.T) {
	files, _ := Bundles(repoPolicy(t), "../..")
	cfg := find(files, "bundles/opencode-implement/config.yaml")
	for _, want := range []string{"write_paths:\n            - .", "allow_network: true"} {
		if !strings.Contains(cfg, want) {
			t.Errorf("config lacks %q:\n%s", want, cfg)
		}
	}
	agents := find(files, "bundles/opencode-implement/AGENTS.md")
	if !strings.Contains(agents, "Do not commit") {
		t.Errorf("instructions:\n%s", agents)
	}
	// The profile mixes a public and a private-capable route, so it cannot claim public-only
	// work up front: the model chosen per dispatch decides.
	if strings.Contains(agents, "public repositories only") {
		t.Errorf("a mixed-scope profile claims public-only work:\n%s", agents)
	}
}

func TestAProfileWhoseEveryRouteIsPublicIsToldToWorkOnPublicRepositories(t *testing.T) {
	p := repoPolicy(t)
	p.Profiles.Profiles = []policy.Profile{{
		ID: "zen-implement", Description: "d", Access: "write-assigned", Network: "packages", Role: "implement", Routes: []string{"opencode-zen"},
	}}
	files, err := Bundles(p, "../..")
	if err != nil {
		t.Fatal(err)
	}
	agents := find(files, "bundles/zen-implement/AGENTS.md")
	if !strings.Contains(agents, "public repositories only") {
		t.Errorf("instructions:\n%s", agents)
	}
}

func TestTheVibeProfileRunsVibeOnItsGatewayProvider(t *testing.T) {
	files, _ := Bundles(repoPolicy(t), "../..")
	cfg := find(files, "bundles/vibe-implement/config.yaml")
	for _, want := range []string{"harness: acp:vibe", "allow_network: true"} {
		if !strings.Contains(cfg, want) {
			t.Errorf("config lacks %q:\n%s", want, cfg)
		}
	}
}

func TestNoWorkerBundlePinsAModel(t *testing.T) {
	files, err := Bundles(repoPolicy(t), "../..")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatal("no files rendered")
	}
	for _, f := range files {
		if !strings.HasSuffix(f.Path, "config.yaml") {
			continue
		}
		if strings.Contains(string(f.Body), "model:") {
			t.Errorf("%s pins a model:\n%s", f.Path, f.Body)
		}
	}
}

func TestModelNamesTheDefaultUnderTheGatewayPrefixOrAlone(t *testing.T) {
	cases := []struct {
		name  string
		route policy.Route
		want  string
	}{
		{"on the gateway", policy.Route{DefaultModel: "m", Gateway: &policy.Gateway{ModelPrefix: "p/"}}, "p/m"},
		{"on a native route", policy.Route{DefaultModel: "m"}, "m"},
		{"no default", policy.Route{Gateway: &policy.Gateway{ModelPrefix: "p/"}}, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := Model(tc.route); got != tc.want {
				t.Fatalf("Model = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestBundlesFailOnAnUnknownRoute(t *testing.T) {
	for _, integration := range []bool{false, true} {
		p := repoPolicy(t)
		i := slices.IndexFunc(p.Profiles.Profiles, func(pr policy.Profile) bool { return pr.Integration == integration })
		p.Profiles.Profiles[i].Routes = []string{"gone"}
		if _, err := Bundles(p, "../.."); err == nil {
			t.Errorf("no error for an unknown route of %s", p.Profiles.Profiles[i].ID)
		}
	}
}

func TestAHostConfigGrantsEveryWorkerTheToolchainsReadOnly(t *testing.T) {
	half := string(HostConfig(repoPolicy(t), policy.Host{Role: "desktop", Name: "d"}, HostOptions{Launchers: "/l"}))
	if strings.Contains(half, "sandbox_grants") {
		t.Fatal("a host without tools_root got sandbox grants")
	}
	cfg := string(HostConfig(repoPolicy(t), policy.Host{Role: "desktop", Name: "d", ToolsRoot: "/tools"}, HostOptions{Launchers: "/l"}))
	for _, want := range []string{"sandbox_grants:", "read_paths:", "- /tools", "Workers read the toolchains and uv's Pythons and write only their workspace"} {
		if !strings.Contains(cfg, want) {
			t.Errorf("host config lacks %q:\n%s", want, cfg)
		}
	}
	if strings.Contains(cfg, "write_paths") {
		t.Errorf("the host config grants a writable path:\n%s", cfg)
	}
}

func TestAHostConfigGrantsUVsPythonsBesideTheToolchains(t *testing.T) {
	cfg := string(HostConfig(repoPolicy(t), policy.Host{Role: "laptop", Name: "m", ToolsRoot: "/Users/w/.local/share/mise"}, HostOptions{Launchers: "/l"}))
	if !strings.Contains(cfg, "- /Users/w/.local/share/mise\n            - /Users/w/.local/share/uv\n") {
		t.Fatalf("uv's Pythons are not readable:\n%s", cfg)
	}
}

func TestANixOSHostConfigGrantsTheStore(t *testing.T) {
	h := policy.Host{Role: "desktop", Name: "d", ToolsRoot: "/home/w/.local/share/mise"}
	if cfg := string(HostConfig(repoPolicy(t), h, HostOptions{Launchers: "/l"})); strings.Contains(cfg, "/nix/store") {
		t.Fatalf("a host without NixStore grants the store:\n%s", cfg)
	}
	cfg := string(HostConfig(repoPolicy(t), h, HostOptions{Launchers: "/l", NixStore: true}))
	if !strings.Contains(cfg, "- /home/w/.local/share/uv\n            - /nix/store\n") {
		t.Fatalf("the store is not readable:\n%s", cfg)
	}
}

func TestAHostConfigWithoutPathsGrantsNothing(t *testing.T) {
	cfg := string(HostConfig(repoPolicy(t), policy.Host{Role: "desktop", Name: "d"}, HostOptions{Launchers: "/l"}))
	if strings.Contains(cfg, "sandbox_grants") || strings.Contains(cfg, "Workers read the toolchains") {
		t.Errorf("a host with no paths grants nothing:\n%s", cfg)
	}
}

func TestAWriteAssignedWorkerIsToldItsBuildCachesArePrivate(t *testing.T) {
	files, _ := Bundles(repoPolicy(t), "../..")
	agents := find(files, "bundles/pi-implement/AGENTS.md")
	for _, want := range []string{
		"Toolchains for Go, Rust, Python, Ruby, Kotlin and TypeScript are on PATH",
		"Build caches live in your session's own home and start empty",
	} {
		if !strings.Contains(agents, want) {
			t.Errorf("instructions lack %q:\n%s", want, agents)
		}
	}
	if strings.Contains(agents, "shared between workers") {
		t.Errorf("instructions still call the build caches shared:\n%s", agents)
	}
}

func TestACritiqueIsToldAboutTheLanguageServers(t *testing.T) {
	files, _ := Bundles(repoPolicy(t), "../..")
	agents := find(files, "bundles/opencode-critique/AGENTS.md")
	for _, want := range []string{"Language servers (gopls, rust-analyzer, pyright, ruby-lsp, typescript-language-server) are on PATH"} {
		if !strings.Contains(agents, want) {
			t.Errorf("instructions lack %q:\n%s", want, agents)
		}
	}
}

func TestAnACPClientStartsFromItsOwnHome(t *testing.T) {
	cfg := string(HostConfig(repoPolicy(t), policy.Host{Role: "desktop", Name: "d"}, HostOptions{Launchers: "/l", ACPHomes: "/h"}))
	if !strings.Contains(cfg, "command: /h/vibe/vibe-acp") || !strings.Contains(cfg, "command: /l/claude") {
		t.Fatalf("Vibe does not start from its own home:\n%s", cfg)
	}
}

func TestAHostConfigHasOneGatewayProviderWithOneCredential(t *testing.T) {
	p := repoPolicy(t)
	cfg := string(HostConfig(p, policy.Host{Role: "desktop", Name: "d"}, HostOptions{Launchers: "/l"}))
	for _, want := range []string{"command: /l/claude", "command: /l/vibe-acp", "gateway:", "agent-kit-secret get LITELLM_OMNIGENT_KEY", "default: free/glm-5.3-flash"} {
		if !strings.Contains(cfg, want) {
			t.Errorf("host config lacks %q:\n%s", want, cfg)
		}
	}
	if n := strings.Count(cfg, "kind: gateway"); n != 1 {
		t.Errorf("%d gateway providers, want 1:\n%s", n, cfg)
	}
}

func TestAHostConfigBindsPiToEveryModelOfItsRoutes(t *testing.T) {
	p := repoPolicy(t)
	cfg := string(HostConfig(p, policy.Host{Role: "desktop", Name: "d"}, HostOptions{Launchers: "/l"}))
	free, _ := p.Route("free-pi")
	want := "inference:\n    harnesses:\n        pi:\n            default_model: free/" + free.DefaultModel + "\n            model_allowlist:\n"
	if !strings.Contains(cfg, want) {
		t.Fatalf("Pi is not bound to the gateway's models:\n%s", cfg)
	}
	for _, m := range free.Models {
		if !strings.Contains(cfg, "                - free/"+m+"\n") {
			t.Errorf("Pi may not be started on free/%s:\n%s", m, cfg)
		}
	}
	// A model two Pi routes name is listed once.
	p.Routes.Routes = append(p.Routes.Routes, free)
	p.Routes.Routes[len(p.Routes.Routes)-1].ID = "free-pi-again"
	p.Profiles.Profiles[0].Routes = append(p.Profiles.Profiles[0].Routes, "free-pi-again")
	twice := string(HostConfig(p, policy.Host{Role: "desktop", Name: "d"}, HostOptions{Launchers: "/l"}))
	if n := strings.Count(twice, "- free/"+free.DefaultModel+"\n"); n != 1 {
		t.Errorf("free/%s listed %d times:\n%s", free.DefaultModel, n, twice)
	}
}

func TestAHostConfigOmitsTheDefaultModelWhenTheFirstGatewayRouteNamesNone(t *testing.T) {
	p := repoPolicy(t)
	for i := range p.Routes.Routes {
		if p.Routes.Routes[i].ID == "free-pi" { // the Pi route the host config reads
			p.Routes.Routes[i].DefaultModel = ""
		}
	}
	cfg := string(HostConfig(p, policy.Host{Role: "desktop", Name: "d"}, HostOptions{Launchers: "/l"}))
	if strings.Contains(cfg, "default: free/") || strings.Contains(cfg, "default_model") || strings.Contains(cfg, "    models:") {
		t.Fatalf("the provider names a default model where the route names none:\n%s", cfg)
	}
	if !strings.Contains(cfg, "wire_api: chat") {
		t.Fatalf("the gateway provider is missing:\n%s", cfg)
	}
}

func TestAHostWithOnlyOpenCodeRoutesGetsAnEmptyConfig(t *testing.T) {
	p := repoPolicy(t)
	p.Profiles.Profiles = slices.DeleteFunc(p.Profiles.Profiles, func(pr policy.Profile) bool {
		return !strings.HasPrefix(pr.ID, "opencode-")
	})
	body := HostConfig(p, policy.Host{Role: "laptop"}, HostOptions{})
	if strings.Contains(string(body), "providers") || strings.Contains(string(body), "acp") || strings.Contains(string(body), "harness") {
		t.Fatalf("config:\n%s", body)
	}
}

func TestTheCoordinatorSpawnsWorkersAndKeepsItsOwnClaudeHome(t *testing.T) {
	files, _ := Bundles(repoPolicy(t), "../..")
	cfg := find(files, "bundles/supervisor/config.yaml")
	for _, want := range []string{"spawn: true", "type: none", "harness: claude-native"} {
		if !strings.Contains(cfg, want) {
			t.Errorf("config lacks %q:\n%s", want, cfg)
		}
	}
	if worker := find(files, "bundles/pi-implement/config.yaml"); strings.Contains(worker, "spawn") || strings.Contains(worker, "type: none") {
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
	body := HostConfig(p, policy.Host{}, HostOptions{Launchers: "/l"})
	cfg := string(body)
	if strings.Index(cfg, "name: aaa") > strings.Index(cfg, "name: vibe") {
		t.Fatalf("acp agents not in name order:\n%s", cfg)
	}
}

func TestTwoGatewayRoutesShareTheHostsOneGatewayProvider(t *testing.T) {
	p := repoPolicy(t)
	p.Profiles.Profiles = append(p.Profiles.Profiles, policy.Profile{ID: "both", Routes: []string{"vibe-api", "local"}})
	cfg := string(HostConfig(p, policy.Host{Role: "desktop", Name: "d"}, HostOptions{Launchers: "/l"}))
	if n := strings.Count(cfg, "kind: gateway"); n != 1 {
		t.Errorf("%d gateway providers, want 1:\n%s", n, cfg)
	}
}

func TestTheCoordinatorDeclaresEveryWorkerAsAnOmnigentSubAgent(t *testing.T) {
	p := repoPolicy(t)
	files, err := Bundles(p, "../..")
	if err != nil {
		t.Fatal(err)
	}
	cfg := find(files, "bundles/supervisor/config.yaml")
	if !strings.Contains(cfg, "tools:\n    agents:\n") {
		t.Fatalf("the coordinator declares no sub-agents:\n%s", cfg)
	}
	for _, pr := range p.Profiles.Profiles {
		if pr.Integration {
			continue
		}
		if !strings.Contains(cfg, "        - "+pr.ID+"\n") {
			t.Errorf("tools.agents lacks %s", pr.ID)
		}
		dir := "bundles/supervisor/agents/" + pr.ID + "/"
		sub, own := find(files, dir+"config.yaml"), find(files, "bundles/"+pr.ID+"/config.yaml")
		// The sub-agent is the registered worker under its profile's name, and nothing else differs.
		want := strings.Replace(own, "name: "+BundlePrefix+pr.ID+"\n", "name: "+pr.ID+"\n", 1) + "instructions: " + SubAgentInstructions + "\n"
		if sub != want {
			t.Errorf("%sconfig.yaml is not the worker named %s:\n%s", dir, pr.ID, sub)
		}
		// The worker's instructions, in a file Claude Code does not take for a Claude subagent.
		if find(files, dir+SubAgentInstructions) != find(files, "bundles/"+pr.ID+"/AGENTS.md") {
			t.Errorf("%s%s differs from the worker's AGENTS.md", dir, SubAgentInstructions)
		}
		for _, f := range files {
			if strings.HasPrefix(f.Path, "bundles/supervisor/agents/") && strings.HasSuffix(f.Path, ".md") {
				t.Errorf("%s is a Markdown file Claude Code would run as a Claude subagent", f.Path)
			}
		}
	}
	if worker := find(files, "bundles/pi-implement/config.yaml"); strings.Contains(worker, "agents:") {
		t.Errorf("a worker declares sub-agents:\n%s", worker)
	}
}

func TestTheCoordinatorIsToldToDelegateThroughOmnigentNotToActAsAWorker(t *testing.T) {
	files, _ := Bundles(repoPolicy(t), "../..")
	md := find(files, "bundles/supervisor/AGENTS.md")
	for _, want := range []string{"sys_session_send", "fleet-routing", "no trailer"} {
		if !strings.Contains(md, want) {
			t.Errorf("the coordinator's AGENTS.md lacks %q:\n%s", want, md)
		}
	}
	if strings.Contains(md, "You are one worker") {
		t.Errorf("the coordinator gets a worker's instructions:\n%s", md)
	}
}

func TestBundlesFailWhenTheCoordinatorNamesAnUnknownRoute(t *testing.T) {
	p := repoPolicy(t)
	for i := range p.Profiles.Profiles {
		if p.Profiles.Profiles[i].Integration {
			p.Profiles.Profiles[i].Routes = []string{"ghost"}
		}
	}
	if _, err := Bundles(p, "../.."); err == nil || !strings.Contains(err.Error(), "unknown route ghost") {
		t.Fatalf("err = %v", err)
	}
}

func TestAWorkerAccountsHostConfigReadsItsSecretFileAndUsesTheFleetsLaunchers(t *testing.T) {
	p := repoPolicy(t)
	host := policy.Host{Role: "laptop", Name: "lap", ToolsRoot: "/Users/omnigent/.local/share/mise"}
	cfg := string(HostConfig(p, host, HostOptions{Launchers: "/l", SecretsDir: "/s"}))
	if !strings.Contains(cfg, "auth_command: cat /s/"+p.Routes.GatewayCredential) {
		t.Errorf("the gateway key is not read from the secret file:\n%s", cfg)
	}
	if strings.Contains(cfg, "agent-kit-secret") || !strings.Contains(cfg, "command: /l/vibe-acp") {
		t.Errorf("a worker account's config needs agent-kit or lacks the Vibe launcher:\n%s", cfg)
	}
	if !strings.Contains(cfg, "command: /l/claude") {
		t.Errorf("the coordinator's launcher is missing:\n%s", cfg)
	}
}

func TestAnOpenCodeGatewayRouteNamesItsModelUnderItsProvider(t *testing.T) {
	r := policy.Route{DefaultModel: "m", Gateway: &policy.Gateway{ModelPrefix: "opencode-go/", Provider: "litellm-opencode-go"}}
	if got := Model(r); got != "litellm-opencode-go/m" {
		t.Fatal(got)
	}
}
