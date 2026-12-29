package render

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/JorisJonkers-dev/omnigent-fleet/internal/policy"
)

// fixtureDir is the fixture policy: synthetic routes, so no test depends on the real policy.
const (
	fixtureRoot = "../../testdata"
	fixtureDir  = fixtureRoot + "/policy"
)

func fixturePolicy(t *testing.T) policy.Policy {
	t.Helper()
	p, err := policy.Load(fixtureDir)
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

// coordinatorConfig reports whether a path is a coordinator's own config.yaml: the only ones that run
// unconfined. The workers under a coordinator's agents/ are workers.
func coordinatorConfig(path string) bool {
	return path == "bundles/supervisor/config.yaml" || path == "bundles/supervisor-acp/config.yaml"
}

func TestTheSupervisorBundleShipsTheCoordinatorSkill(t *testing.T) {
	files, err := Bundles(fixturePolicy(t), fixtureRoot)
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile(fixtureRoot + "/skills/fleet-routing/SKILL.md")
	if err != nil {
		t.Fatal(err)
	}
	got := find(files, "bundles/supervisor/skills/fleet-routing/SKILL.md")
	if string(got) != string(want) {
		t.Error("the shipped skill differs from the fixture skill")
	}
}

func TestEachWorkerBundleShipsItsRolesSkillsAndNoSubAgentShipsAny(t *testing.T) {
	files, err := Bundles(fixturePolicy(t), fixtureRoot)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		bundle string
		want   []string
	}{
		{"pi-implement", []string{"rust-build-hygiene", "rust-memory-efficient"}},
		{"vibe-critique", []string{"rust-memory-efficient"}},
		{"pi-scout", nil},
		{"supervisor", []string{"fleet-routing", "rust-build-hygiene", "rust-memory-efficient"}},
	} {
		t.Run(tc.bundle, func(t *testing.T) {
			var got []string
			for _, f := range files {
				if rest, ok := strings.CutPrefix(f.Path, "bundles/"+tc.bundle+"/skills/"); ok {
					got = append(got, strings.TrimSuffix(rest, "/SKILL.md"))
				}
			}
			if !slices.Equal(got, tc.want) {
				t.Fatalf("%s ships %v, want %v", tc.bundle, got, tc.want)
			}
		})
	}
	for _, f := range files {
		if strings.HasPrefix(f.Path, "bundles/supervisor/agents/") && strings.Contains(f.Path, "/skills/") {
			t.Errorf("a sub-agent ships a skill, which Claude Code would load as a subagent: %s", f.Path)
		}
	}
}

func TestBundlesFailWhenTheCoordinatorSkillIsMissing(t *testing.T) {
	if _, err := Bundles(fixturePolicy(t), t.TempDir()); err == nil {
		t.Error("no error for a missing skill")
	}
}

func TestAReadOnlyProfileGetsNoWritablePath(t *testing.T) {
	files, _ := Bundles(fixturePolicy(t), fixtureRoot)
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
	p := fixturePolicy(t)
	files, _ := Bundles(p, fixtureRoot)
	for _, f := range files {
		if !strings.HasSuffix(f.Path, "config.yaml") || coordinatorConfig(f.Path) {
			continue
		}
		cfg := string(f.Body)
		if !strings.Contains(cfg, "allow_network: true") || strings.Contains(cfg, "egress_rules") {
			t.Errorf("%s:\n%s", f.Path, cfg)
		}
	}
}

func TestEveryWorkerCanStartTheNpmClients(t *testing.T) {
	files, _ := Bundles(fixturePolicy(t), fixtureRoot)
	for _, f := range files {
		if !strings.HasSuffix(f.Path, "config.yaml") || coordinatorConfig(f.Path) {
			continue
		}
		if cfg := string(f.Body); !strings.Contains(cfg, "cwd_allow_hidden:\n            - .venv\n            - .bin\n            - .mise\n") {
			t.Errorf("%s does not keep node_modules/.bin readable:\n%s", f.Path, cfg)
		}
	}
}

func TestEveryWorkerSeesItsRepositorysGitAndCI(t *testing.T) {
	files, _ := Bundles(fixturePolicy(t), fixtureRoot)
	for _, f := range files {
		if !strings.HasSuffix(f.Path, "config.yaml") || coordinatorConfig(f.Path) {
			continue
		}
		cfg := string(f.Body)
		for _, name := range []string{".git", ".github", ".cargo", ".gitignore", ".gitattributes"} {
			if !strings.Contains(cfg, "            - "+name+"\n") {
				t.Errorf("%s hides %s, so git or the repository's CI is out of reach:\n%s", f.Path, name, cfg)
			}
		}
	}
}

func TestNoWorkerSeesACredentialFile(t *testing.T) {
	for _, name := range AllowHidden() {
		for _, secret := range []string{".env", ".netrc", ".npmrc", ".pypirc", ".ssh", ".aws", ".docker", ".claude", ".codex", ".omnigent", ".gnupg", ".kube"} {
			if name == secret {
				t.Errorf("AllowHidden keeps %s readable: it can hold a credential", name)
			}
		}
	}
}

func TestEveryWorkerSandboxKeepsNixLd(t *testing.T) {
	files, _ := Bundles(fixturePolicy(t), fixtureRoot)
	for _, f := range files {
		if !strings.HasSuffix(f.Path, "config.yaml") || coordinatorConfig(f.Path) {
			continue
		}
		if cfg := string(f.Body); !strings.Contains(cfg, "env_passthrough:\n            - NIX_LD\n            - NIX_LD_LIBRARY_PATH\n") {
			t.Errorf("%s does not keep nix-ld's variables in its sandbox:\n%s", f.Path, cfg)
		}
	}
}

func TestEveryWorkerSandboxKeepsTheHostsCargoLimits(t *testing.T) {
	files, _ := Bundles(fixturePolicy(t), fixtureRoot)
	for _, f := range files {
		if !strings.HasSuffix(f.Path, "config.yaml") || coordinatorConfig(f.Path) {
			continue
		}
		if cfg := string(f.Body); !strings.Contains(cfg, "            - CARGO_BUILD_JOBS\n            - CARGO_PROFILE_DEV_DEBUG\n            - CARGO_PROFILE_TEST_DEBUG\n") {
			t.Errorf("%s does not keep the host's Cargo limits in its sandbox:\n%s", f.Path, cfg)
		}
	}
}

func TestAVibeWorkerRunsWithoutAskingAndOthersKeepTheirDefault(t *testing.T) {
	files, _ := Bundles(fixturePolicy(t), fixtureRoot)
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
	files, _ := Bundles(fixturePolicy(t), fixtureRoot)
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
	p := fixturePolicy(t)
	p.Profiles.Profiles = []policy.Profile{{
		ID: "public-implement", Description: "d", Access: "write-assigned", Network: "packages", Role: "implement", Routes: []string{"native-free"},
	}}
	files, err := Bundles(p, fixtureRoot)
	if err != nil {
		t.Fatal(err)
	}
	agents := find(files, "bundles/public-implement/AGENTS.md")
	if !strings.Contains(agents, "public repositories only") {
		t.Errorf("instructions:\n%s", agents)
	}
}

func TestTheVibeProfileRunsVibeOnItsGatewayProvider(t *testing.T) {
	files, _ := Bundles(fixturePolicy(t), fixtureRoot)
	cfg := find(files, "bundles/vibe-implement/config.yaml")
	for _, want := range []string{"harness: acp:vibe", "allow_network: true"} {
		if !strings.Contains(cfg, want) {
			t.Errorf("config lacks %q:\n%s", want, cfg)
		}
	}
}

func TestNoWorkerBundlePinsAModel(t *testing.T) {
	files, err := Bundles(fixturePolicy(t), fixtureRoot)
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
		p := fixturePolicy(t)
		i := slices.IndexFunc(p.Profiles.Profiles, func(pr policy.Profile) bool { return pr.Integration == integration })
		p.Profiles.Profiles[i].Routes = []string{"gone"}
		if _, err := Bundles(p, fixtureRoot); err == nil {
			t.Errorf("no error for an unknown route of %s", p.Profiles.Profiles[i].ID)
		}
	}
}

func TestAHostConfigGrantsEveryWorkerTheToolchainsReadOnly(t *testing.T) {
	half := string(HostConfig(fixturePolicy(t), policy.Host{Role: "desktop", Name: "d"}, HostOptions{Launchers: "/l"}))
	if strings.Contains(half, "sandbox_grants") {
		t.Fatal("a host without tools_root got sandbox grants")
	}
	cfg := string(HostConfig(fixturePolicy(t), policy.Host{Role: "desktop", Name: "d", ToolsRoot: "/tools"}, HostOptions{Launchers: "/l"}))
	for _, want := range []string{"sandbox_grants:", "read_paths:", "- /tools", "Workers read the toolchains and uv's Pythons"} {
		if !strings.Contains(cfg, want) {
			t.Errorf("host config lacks %q:\n%s", want, cfg)
		}
	}
	if strings.Contains(cfg, "write_paths") {
		t.Errorf("the host config grants a writable path:\n%s", cfg)
	}
}

func TestAWorkerHomeSharesTheRustBuildStateWithEverySandbox(t *testing.T) {
	for _, c := range []struct{ os, home, shim string }{
		{"linux", "/home/w", "/home/w/.local/share/mbx"},
		{"darwin", "/Users/w", "/Users/w/Library/Application Support/mbx"},
	} {
		cfg := string(HostConfig(fixturePolicy(t), policy.Host{Role: "desktop", Name: "d", OS: c.os, ToolsRoot: c.home + "/.local/share/mise"}, HostOptions{Launchers: "/l", Home: c.home}))
		for _, want := range []string{"- " + c.home + "/.rustup", "- " + c.shim, "write_paths:\n            - " + c.home + "/.cache/mbx\n"} {
			if !strings.Contains(cfg, want) {
				t.Errorf("%s host config lacks %q:\n%s", c.os, want, cfg)
			}
		}
	}
	for _, name := range []string{"MBX_CACHE_DIR", "MBX_SCHEDULER_MEMORY", "MBX_SCHEDULER_TESTS", "MBX_SHARE_WORKSPACE_ROOT", "MBX_GC_MAX_TOTAL_SIZE"} {
		if !slices.Contains(EnvPassthrough(), name) {
			t.Errorf("sandboxes do not get %s", name)
		}
	}
}

func TestAWorkerHomeSharesZwordsStoreAndImportRootWithEverySandbox(t *testing.T) {
	cfg := string(HostConfig(fixturePolicy(t), policy.Host{Role: "desktop", Name: "d", OS: "linux", ToolsRoot: "/home/w/.local/share/mise"}, HostOptions{Launchers: "/l", Home: "/home/w"}))
	for _, want := range []string{"- /home/w/.local/share/zword-samples\n", "            - /home/w/.cache/mbx\n            - /home/w/.cache/zword-store\n"} {
		if !strings.Contains(cfg, want) {
			t.Errorf("host config lacks %q:\n%s", want, cfg)
		}
	}
	if strings.Contains(strings.SplitN(cfg, "write_paths:", 2)[1], "zword-samples") {
		t.Errorf("the import root is writable:\n%s", cfg)
	}
}

func TestSandboxesKeepTheCrateReleaseAge(t *testing.T) {
	if !slices.Contains(EnvPassthrough(), "CARGO_REGISTRY_GLOBAL_MIN_PUBLISH_AGE") {
		t.Error("sandboxes do not get CARGO_REGISTRY_GLOBAL_MIN_PUBLISH_AGE")
	}
}

func TestSandboxesGetTheCABundleVariables(t *testing.T) {
	for _, name := range []string{"SSL_CERT_FILE", "NIX_SSL_CERT_FILE", "GIT_SSL_CAINFO", "CURL_CA_BUNDLE", "CARGO_HTTP_CAINFO", "REQUESTS_CA_BUNDLE"} {
		if !slices.Contains(EnvPassthrough(), name) {
			t.Errorf("sandboxes do not get %s", name)
		}
	}
}

func TestAHostConfigGrantsUVsPythonsBesideTheToolchains(t *testing.T) {
	cfg := string(HostConfig(fixturePolicy(t), policy.Host{Role: "laptop", Name: "m", ToolsRoot: "/Users/w/.local/share/mise"}, HostOptions{Launchers: "/l"}))
	if !strings.Contains(cfg, "- /Users/w/.local/share/mise\n            - /Users/w/.local/share/uv\n") {
		t.Fatalf("uv's Pythons are not readable:\n%s", cfg)
	}
}

func TestANixOSHostConfigGrantsTheStore(t *testing.T) {
	h := policy.Host{Role: "desktop", Name: "d", ToolsRoot: "/home/w/.local/share/mise"}
	if cfg := string(HostConfig(fixturePolicy(t), h, HostOptions{Launchers: "/l"})); strings.Contains(cfg, "/nix/store") {
		t.Fatalf("a host without NixStore grants the store:\n%s", cfg)
	}
	cfg := string(HostConfig(fixturePolicy(t), h, HostOptions{Launchers: "/l", NixStore: true}))
	if !strings.Contains(cfg, "- /home/w/.local/share/uv\n            - /nix/store\n") {
		t.Fatalf("the store is not readable:\n%s", cfg)
	}
}

func TestAHostConfigWithoutPathsGrantsNothing(t *testing.T) {
	cfg := string(HostConfig(fixturePolicy(t), policy.Host{Role: "desktop", Name: "d"}, HostOptions{Launchers: "/l"}))
	if strings.Contains(cfg, "sandbox_grants") || strings.Contains(cfg, "Workers read the toolchains") {
		t.Errorf("a host with no paths grants nothing:\n%s", cfg)
	}
}

func TestAWriteAssignedWorkerIsToldItsBuildCachesArePrivate(t *testing.T) {
	files, _ := Bundles(fixturePolicy(t), fixtureRoot)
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
	files, _ := Bundles(fixturePolicy(t), fixtureRoot)
	agents := find(files, "bundles/opencode-critique/AGENTS.md")
	for _, want := range []string{"Language servers (gopls, rust-analyzer, pyright, ruby-lsp, typescript-language-server) are on PATH"} {
		if !strings.Contains(agents, want) {
			t.Errorf("instructions lack %q:\n%s", want, agents)
		}
	}
}

func TestAnACPClientStartsFromItsOwnHome(t *testing.T) {
	cfg := string(HostConfig(fixturePolicy(t), policy.Host{Role: "desktop", Name: "d"}, HostOptions{Launchers: "/l", ACPHomes: "/h"}))
	if !strings.Contains(cfg, "command: /h/vibe/acp-launch") || !strings.Contains(cfg, "command: /l/coord-launch") {
		t.Fatalf("Vibe does not start from its own home:\n%s", cfg)
	}
}

func TestAHostConfigHasOneGatewayProviderWithOneCredential(t *testing.T) {
	p := fixturePolicy(t)
	cfg := string(HostConfig(p, policy.Host{Role: "desktop", Name: "d"}, HostOptions{Launchers: "/l"}))
	for _, want := range []string{"command: /l/coord-launch", "command: /l/acp-launch", "gateway:", "agent-kit-secret get " + p.Routes.GatewayCredential} {
		if !strings.Contains(cfg, want) {
			t.Errorf("host config lacks %q:\n%s", want, cfg)
		}
	}
	if n := strings.Count(cfg, "kind: gateway"); n != 1 {
		t.Errorf("%d gateway providers, want 1:\n%s", n, cfg)
	}
}

func hostConfigFor(p policy.Policy, ids ...string) string {
	return string(HostConfig(p, policy.Host{Role: "desktop", Name: "d"}, HostOptions{Launchers: "/l", GatewayIDs: ids}))
}

func TestAHostConfigBindsPiToTheGatewaysModelsUnderEachPiRoutePrefix(t *testing.T) {
	cfg := hostConfigFor(fixturePolicy(t), "free/a-flash", "free/b-flash", "sub/not-a-pi-model", "other/x")
	want := "inference:\n    harnesses:\n        pi:\n            model_allowlist:\n                - free/a-flash\n                - free/b-flash\n"
	if !strings.Contains(cfg, want) {
		t.Fatalf("Pi is not bound to the gateway's models:\n%s", cfg)
	}
	for _, not := range []string{"sub/not-a-pi-model", "other/x"} {
		if strings.Contains(cfg, not) {
			t.Errorf("Pi may be started on %s, which no Pi route serves:\n%s", not, cfg)
		}
	}
}

func TestAHostConfigListsTheModelsAPiRouteDeclaresBesideTheLiveOnesEachOnce(t *testing.T) {
	p := fixturePolicy(t)
	pool, _ := p.Route("pool-pi")
	pool.Models = []string{"declared", "both"}
	for i := range p.Routes.Routes {
		if p.Routes.Routes[i].ID == "pool-pi" {
			p.Routes.Routes[i] = pool
		}
	}
	// A second Pi route on the same prefix names a model the first does too.
	twin := pool
	twin.ID, twin.Models = "pool-pi-twin", []string{"both"}
	p.Routes.Routes = append(p.Routes.Routes, twin)
	p.Profiles.Profiles[0].Routes = append(p.Profiles.Profiles[0].Routes, twin.ID)
	cfg := hostConfigFor(p, "free/both", "free/live")
	for _, id := range []string{"declared", "live"} {
		if n := strings.Count(cfg, "- free/"+id+"\n"); n != 1 {
			t.Errorf("free/%s listed %d times:\n%s", id, n, cfg)
		}
	}
	if n := strings.Count(cfg, "- free/both\n"); n != 1 {
		t.Errorf("a model two routes name is listed %d times:\n%s", n, cfg)
	}
	// Offline, a route's declared models still bind Pi.
	if offline := hostConfigFor(p); !strings.Contains(offline, "- free/declared\n") || strings.Contains(offline, "free/live") {
		t.Errorf("declared models are lost without a listing:\n%s", offline)
	}
}

func TestAHostConfigLeavesPiUnrestrictedWhenNoRouteHasAModelToName(t *testing.T) {
	cfg := hostConfigFor(fixturePolicy(t))
	if strings.Contains(cfg, "model_allowlist") || strings.Contains(cfg, "default_model") {
		t.Fatalf("an allowlist or default without any model:\n%s", cfg)
	}
	if !strings.Contains(cfg, "provider: gateway") {
		t.Fatalf("Pi is not bound to the gateway:\n%s", cfg)
	}
}

func TestAHostConfigNamesTheFirstPiRoutesDefaultModelWhenItHasOne(t *testing.T) {
	p := fixturePolicy(t)
	for i := range p.Routes.Routes {
		if p.Routes.Routes[i].ID == "pool-pi" {
			p.Routes.Routes[i].DefaultModel = "pick"
		}
	}
	cfg := hostConfigFor(p)
	for _, want := range []string{"default: free/pick", "default_model: free/pick"} {
		if !strings.Contains(cfg, want) {
			t.Errorf("host config lacks %q:\n%s", want, cfg)
		}
	}
}

func TestAHostWithOnlyOpenCodeRoutesGetsAnEmptyConfig(t *testing.T) {
	p := fixturePolicy(t)
	p.Profiles.Profiles = slices.DeleteFunc(p.Profiles.Profiles, func(pr policy.Profile) bool {
		return !strings.HasPrefix(pr.ID, "opencode-")
	})
	body := HostConfig(p, policy.Host{Role: "laptop"}, HostOptions{})
	if strings.Contains(string(body), "providers") || strings.Contains(string(body), "acp") || strings.Contains(string(body), "harness") {
		t.Fatalf("config:\n%s", body)
	}
}

func TestTheCoordinatorSpawnsWorkersAndKeepsItsOwnClaudeHome(t *testing.T) {
	files, _ := Bundles(fixturePolicy(t), fixtureRoot)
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

func TestACoordinatorOnAnACPClientIsTheCoordinatorOnAnotherHarness(t *testing.T) {
	files, _ := Bundles(fixturePolicy(t), fixtureRoot)
	cfg := find(files, "bundles/supervisor-acp/config.yaml")
	for _, want := range []string{"harness: acp:vibe", "spawn: true", "type: none", "        - vibe-critique\n"} {
		if !strings.Contains(cfg, want) {
			t.Errorf("config lacks %q:\n%s", want, cfg)
		}
	}
	// It is unconfined, so the person in its session answers for each tool.
	if strings.Contains(cfg, "permission_mode") {
		t.Errorf("an unconfined coordinator runs tools without asking:\n%s", cfg)
	}
	for _, path := range []string{"skills/fleet-routing/SKILL.md", "agents/vibe-critique/config.yaml", "agents/pi-implement/" + SubAgentInstructions} {
		if find(files, "bundles/supervisor-acp/"+path) != find(files, "bundles/supervisor/"+path) {
			t.Errorf("%s differs from the other coordinator's", path)
		}
	}
}

func TestAHostConfigListsAcpAgentsInNameOrder(t *testing.T) {
	p := fixturePolicy(t)
	vibe, _ := p.Route("acp-plan")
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
	p := fixturePolicy(t)
	p.Profiles.Profiles = append(p.Profiles.Profiles, policy.Profile{ID: "both", Routes: []string{"vibe-api", "local"}})
	cfg := string(HostConfig(p, policy.Host{Role: "desktop", Name: "d"}, HostOptions{Launchers: "/l"}))
	if n := strings.Count(cfg, "kind: gateway"); n != 1 {
		t.Errorf("%d gateway providers, want 1:\n%s", n, cfg)
	}
}

func TestTheCoordinatorDeclaresEveryWorkerAsAnOmnigentSubAgent(t *testing.T) {
	p := fixturePolicy(t)
	files, err := Bundles(p, fixtureRoot)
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
	files, _ := Bundles(fixturePolicy(t), fixtureRoot)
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
	p := fixturePolicy(t)
	for i := range p.Profiles.Profiles {
		if p.Profiles.Profiles[i].Integration {
			p.Profiles.Profiles[i].Routes = []string{"ghost"}
		}
	}
	if _, err := Bundles(p, fixtureRoot); err == nil || !strings.Contains(err.Error(), "unknown route ghost") {
		t.Fatalf("err = %v", err)
	}
}

func TestAWorkerAccountsHostConfigReadsItsSecretFileAndUsesTheFleetsLaunchers(t *testing.T) {
	p := fixturePolicy(t)
	host := policy.Host{Role: "laptop", Name: "lap", ToolsRoot: "/Users/omnigent/.local/share/mise"}
	cfg := string(HostConfig(p, host, HostOptions{Launchers: "/l", SecretsDir: "/s"}))
	if !strings.Contains(cfg, "auth_command: cat /s/"+p.Routes.GatewayCredential) {
		t.Errorf("the gateway key is not read from the secret file:\n%s", cfg)
	}
	if strings.Contains(cfg, "agent-kit-secret") || !strings.Contains(cfg, "command: /l/acp-launch") {
		t.Errorf("a worker account's config needs agent-kit or lacks the Vibe launcher:\n%s", cfg)
	}
	if !strings.Contains(cfg, "command: /l/coord-launch") {
		t.Errorf("the coordinator's launcher is missing:\n%s", cfg)
	}
}

func TestAnOpenCodeGatewayRouteNamesItsModelUnderItsProvider(t *testing.T) {
	r := policy.Route{DefaultModel: "m", Gateway: &policy.Gateway{ModelPrefix: "opencode-go/", Provider: "litellm-opencode-go"}}
	if got := Model(r); got != "litellm-opencode-go/m" {
		t.Fatal(got)
	}
}
