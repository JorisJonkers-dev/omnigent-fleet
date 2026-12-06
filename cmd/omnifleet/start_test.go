package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/JorisJonkers-dev/omnigent-fleet/internal/policy"
)

const sha = "0123456789abcdef0123456789abcdef01234567"

// server is a fake Omnigent: answers keyed by "METHOD path", and every request body it saw.
type server struct {
	answers map[string]string
	seen    []string
	auth    []string
}

func (s *server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	key := r.Method + " " + r.URL.Path
	s.seen = append(s.seen, key+" "+string(body))
	s.auth = append(s.auth, r.Header.Get("Authorization"))
	answer, ok := s.answers[key]
	if !ok {
		http.Error(w, "nope", http.StatusNotFound)
		return
	}
	_, _ = io.WriteString(w, answer)
}

const hostsAnswer = `{"hosts":[{"host_id":"d1","name":"desk"},{"host_id":"l1","name":"lap","online":true},{"host_id":"m1","name":"k3s","online":false}]}`

type harness struct {
	t      *testing.T
	srv    *server
	url    string
	dir    string
	inv    string
	vars   map[string]string
	out    bytes.Buffer
	errOut bytes.Buffer
	cmdErr error
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	h := &harness{t: t, srv: &server{answers: map[string]string{
		"GET /v1/hosts":               hostsAnswer,
		"GET /v1/agents":              `{"data":[{"id":"a-ro","name":"fleet-pi-scout"},{"id":"a-impl","name":"fleet-pi-implement"}]}`,
		"POST /v1/sessions":           `{"id":"s1"}`,
		"POST /v1/sessions/s1/events": ``,
	}}, dir: t.TempDir(), vars: map[string]string{}}
	ts := httptest.NewServer(h.srv)
	t.Cleanup(ts.Close)
	h.url = ts.URL
	h.inv = h.write("inventory.yaml", `server: `+ts.URL+`
hosts:
  - {role: desktop, name: desk, host_id: d1, os: linux, sandbox: linux_bwrap, workspace_root: /w, tools_root: /w/tools}
  - {role: laptop, name: lap, host_id: l1, os: darwin, sandbox: darwin_seatbelt, workspace_root: /u, tools_root: /u/tools}
  - {role: managed, name: k3s, host_id: m1, sandbox: pod}
`)
	return h
}

func (h *harness) write(name, body string) string {
	h.t.Helper()
	path := filepath.Join(h.dir, name)
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		h.t.Fatal(err)
	}
	return path
}

func (h *harness) run(args ...string) int {
	h.out.Reset()
	h.errOut.Reset()
	return start(context.Background(), args, env{
		getenv: func(k string) string { return h.vars[k] },
		stdout: &h.out,
		stderr: &h.errOut,
		http:   http.DefaultClient,
		command: func(_ context.Context, line string) ([]byte, error) {
			if h.cmdErr != nil {
				return nil, h.cmdErr
			}
			return []byte(" token-from-" + line + "\n"), nil
		},
	})
}

func (h *harness) expect(code int, args ...string) {
	h.t.Helper()
	if got := h.run(args...); got != code {
		h.t.Fatalf("%v exited %d, want %d\nstdout: %s\nstderr: %s", args, got, code, h.out.String(), h.errOut.String())
	}
}

func (h *harness) expectErr(want string, args ...string) {
	h.t.Helper()
	h.expect(1, args...)
	if !strings.Contains(h.errOut.String(), want) {
		h.t.Fatalf("%v: stderr %q lacks %q", args, h.errOut.String(), want)
	}
}

const policyDir = "../../policy"

func TestWithoutACommandOrWithAnUnknownOneTheUsageIsPrintedAndTheExitIsTwo(t *testing.T) {
	h := newHarness(t)
	h.expect(2)
	h.expect(2, "frobnicate")
	if !strings.Contains(h.errOut.String(), "unknown command") {
		t.Fatal(h.errOut.String())
	}
}

func TestABadFlagFailsEachCommand(t *testing.T) {
	h := newHarness(t)
	for _, cmd := range []string{"validate", "render", "host-config", "hosts", "plan", "dispatch", "drift", "resolve"} {
		t.Run(cmd, func(_ *testing.T) {
			h.expect(1, cmd, "--nope")
		})
	}
}

func TestValidateReportsAValidPolicyFindingsAndLoadErrors(t *testing.T) {
	h := newHarness(t)
	h.expect(0, "validate", "--policy", policyDir, "--inventory", h.inv)
	if !strings.Contains(h.out.String(), "policy valid") {
		t.Fatal(h.out.String())
	}
	bad := h.write("bad.yaml", "hosts:\n  - {role: desktop, os: linux, sandbox: linux_bwrap, workspace_root: rel}\n")
	h.expectErr("2 findings", "validate", "--policy", policyDir, "--inventory", bad)
	if !strings.Contains(h.out.String(), "is not absolute") {
		t.Fatal(h.out.String())
	}
	h.expect(1, "validate", "--policy", h.dir)
	h.expect(1, "validate", "--policy", policyDir, "--inventory", filepath.Join(h.dir, "none.yaml"))
}

// copyPolicy copies the repository policy to a temporary directory, replacing text in routes.yaml.
func copyPolicy(t *testing.T, old, replacement string) string {
	t.Helper()
	dir := t.TempDir()
	for _, name := range []string{"routes.yaml", "profiles.yaml", "chains.yaml", "placement.yaml"} {
		data, err := os.ReadFile(filepath.Join(policyDir, name)) // #nosec G304 -- a fixed policy file name
		if err != nil {
			t.Fatal(err)
		}
		if name == "routes.yaml" {
			data = []byte(strings.Replace(string(data), old, replacement, 1))
		}
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil { // #nosec G703 -- a test temp dir
			t.Fatal(err)
		}
	}
	return dir
}

func TestRenderWritesBundlesAndCheckHoldsThemToThePolicy(t *testing.T) {
	h := newHarness(t)
	out := t.TempDir()
	h.expect(0, "render", "--policy", policyDir, "--out", out)
	h.expect(0, "render", "--policy", policyDir, "--out", out, "--check")
	if !strings.Contains(h.out.String(), "0 changed") {
		t.Fatal(h.out.String())
	}
	cfg := filepath.Join(out, "bundles", "pi-implement", "config.yaml")
	if err := os.WriteFile(cfg, []byte("edited"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.expectErr("bundles/pi-implement/config.yaml", "render", "--policy", policyDir, "--out", out, "--check")
	if got, _ := os.ReadFile(cfg); /* #nosec G304 -- a test temp file */ string(got) != "edited" {
		t.Fatal("--check wrote a file")
	}
}

func TestRenderReportsAndRemovesBundlesNoProfileDeclares(t *testing.T) {
	h := newHarness(t)
	out := t.TempDir()
	h.expect(0, "render", "--policy", policyDir, "--out", out)
	retired := filepath.Join(out, "bundles", "retired")
	if err := os.MkdirAll(retired, 0o750); err != nil {
		t.Fatal(err)
	}
	h.expectErr("bundles/retired", "render", "--policy", policyDir, "--out", out, "--check")
	if _, err := os.Stat(retired); err != nil {
		t.Fatal("--check removed a directory")
	}
	h.expect(0, "render", "--policy", policyDir, "--out", out)
	if _, err := os.Stat(retired); !os.IsNotExist(err) {
		t.Fatalf("the retired bundle is still there: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(retired, "inner"), 0o750); err != nil {
		t.Fatal(err)
	}
	bundles := filepath.Join(out, "bundles")
	if err := os.Chmod(bundles, 0o500); err != nil { // #nosec G302 -- a test temp dir, made unwritable
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(bundles, 0o750) }) // #nosec G302 -- restore so the temp dir is removed
	h.expect(1, "render", "--policy", policyDir, "--out", out)
}

func TestRenderFailsOnAnInvalidPolicyAnUnrenderableOneAndUnwritableOutput(t *testing.T) {
	h := newHarness(t)
	h.expectErr("findings", "render", "--policy", copyPolicy(t, "status: unverified", "status: maybe"))
	h.expectErr("has no host", "render", "--policy", copyPolicy(t, "gateway: https://litellm.jorisjonkers.dev/v1", "gateway: \"%zz\""))
	fileOut := h.write("a-file", "")
	h.expect(1, "render", "--policy", policyDir, "--out", fileOut)
	dirOut := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dirOut, "bundles", "pi-implement", "config.yaml"), 0o750); err != nil {
		t.Fatal(err)
	}
	h.expect(1, "render", "--policy", policyDir, "--out", dirOut)
}

func TestHostConfigPrintsARoleAndRefusesWhatItCannotRender(t *testing.T) {
	h := newHarness(t)
	h.expect(0, "host-config", "--policy", policyDir, "--inventory", h.inv, "--role", "laptop", "--launchers", "/l")
	if !strings.Contains(h.out.String(), "command: /l/claude-personal") {
		t.Fatal(h.out.String())
	}
	h.expectErr("needs --inventory", "host-config", "--policy", policyDir, "--role", "laptop")
	h.expectErr(`no host with role "tablet"`, "host-config", "--policy", policyDir, "--inventory", h.inv, "--role", "tablet")
	h.expect(1, "host-config", "--policy", h.dir, "--inventory", h.inv)
}

func TestHostsListsEachHostWithItsState(t *testing.T) {
	h := newHarness(t)
	h.vars["OMNIFLEET_TOKEN"] = "t"
	h.expect(0, "hosts", "--policy", policyDir, "--inventory", h.inv)
	for _, want := range []string{"d1\tdesk\tunknown", "l1\tlap\tonline", "m1\tk3s\toffline"} {
		if !strings.Contains(h.out.String(), want) {
			t.Fatalf("stdout %q lacks %q", h.out.String(), want)
		}
	}
}

func TestTheServerAndTokenComeFromFlagsEnvironmentOrInventory(t *testing.T) {
	h := newHarness(t)
	h.expectErr("no server", "hosts", "--policy", policyDir)
	h.vars["OMNIFLEET_SERVER"] = h.url
	h.vars["OMNIFLEET_TOKEN_COMMAND"] = "tok"
	h.expect(0, "hosts", "--policy", policyDir)
	h.cmdErr = errors.New("locked")
	h.expectErr("token command: locked", "hosts", "--policy", policyDir)
	h.expect(1, "hosts", "--policy", h.dir, "--inventory", h.inv)
	h.cmdErr = nil
	h.expectErr("127.0.0.1:1", "hosts", "--server", "http://127.0.0.1:1", "--policy", policyDir)
}

func TestPlanPrintsThePlacementAndItsReasons(t *testing.T) {
	h := newHarness(t)
	h.expect(0, "plan", "--policy", policyDir, "--inventory", h.inv, "--kind", "heavy", "--profile", "pi-implement", "--visibility", "private")
	if !strings.HasPrefix(h.out.String(), "desktop\tdesk\td1\tfallback=false") {
		t.Fatal(h.out.String())
	}
	h.expectErr("no host may take", "plan", "--policy", policyDir, "--inventory", h.inv, "--kind", "portable", "--profile", "pi-implement", "--visibility", "public", "--no-fallback")
	h.expectErr("needs --inventory", "plan", "--policy", policyDir, "--kind", "heavy", "--profile", "pi-implement", "--visibility", "public")
	h.expect(1, "plan", "--policy", h.dir, "--inventory", h.inv, "--visibility", "public")
	noServer := h.write("noserver.yaml", "hosts: []\n")
	h.expectErr("no server", "plan", "--policy", policyDir, "--inventory", noServer, "--kind", "heavy", "--profile", "pi-implement", "--visibility", "public")
	delete(h.srv.answers, "GET /v1/hosts")
	h.expectErr("404", "plan", "--policy", policyDir, "--inventory", h.inv, "--kind", "heavy", "--profile", "pi-implement", "--visibility", "public")
}

func TestPlanRefusesAJobWhoseVisibilityIsMissingOrNotOneOfTheThree(t *testing.T) {
	h := newHarness(t)
	base := []string{"plan", "--policy", policyDir, "--inventory", h.inv, "--kind", "heavy", "--profile", "pi-implement"}
	h.expectErr("plan needs --visibility public, private or unknown", base...)
	h.expectErr(`not "gated"`, append(base, "--visibility", "gated")...)
	h.expect(0, append(base, "--visibility", "unknown")...)
}

func envelope(h *harness, readOnly bool) string {
	ro := "false"
	if readOnly {
		ro = "true"
	}
	return h.write("env-"+ro+".json", `{"id":"t1","repository":"o/r","base_commit":"`+sha+`","goal":"g","paths":["src"],"checks":["task test"],"read_only":`+ro+`,"max_turns":3,"max_minutes":4}`)
}

func TestDispatchPlacesAJobStartsItsSessionAndSendsTheEnvelope(t *testing.T) {
	h := newHarness(t)
	h.expect(0, "dispatch", "--policy", policyDir, "--inventory", h.inv, "--kind", "heavy", "--profile", "pi-implement", "--visibility", "private", "--model", "vibe-api/mistral-medium", "--envelope", envelope(h, false))
	if !strings.Contains(h.out.String(), "session s1 on desktop") || !strings.Contains(h.out.String(), `"workspace": "/w/t1-`) {
		t.Fatal(h.out.String())
	}
	created := strings.Join(h.srv.seen, "\n")
	for _, want := range []string{`"agent_id":"a-impl"`, `"host_id":"d1"`, "Base commit: " + sha} {
		if !strings.Contains(created, want) {
			t.Fatalf("requests lack %q:\n%s", want, created)
		}
	}
}

func TestDispatchDryRunPrintsTheRequestAndCreatesNothing(t *testing.T) {
	h := newHarness(t)
	h.expect(0, "dispatch", "--dry-run", "--policy", policyDir, "--inventory", h.inv, "--kind", "short", "--profile", "pi-scout", "--visibility", "public", "--model", "vibe-api/mistral-medium", "--envelope", envelope(h, true))
	if !strings.Contains(h.out.String(), `"host_id": "l1"`) {
		t.Fatal(h.out.String())
	}
	for _, s := range h.srv.seen {
		if strings.HasPrefix(s, "POST") {
			t.Fatalf("dry run sent %s", s)
		}
	}
}

func TestDispatchToAManagedSandboxClonesTheRepository(t *testing.T) {
	h := newHarness(t)
	h.srv.answers["GET /v1/hosts"] = `{"hosts":[{"host_id":"m1","name":"k3s"}]}`
	args := []string{"dispatch", "--dry-run", "--policy", policyDir, "--inventory", h.inv, "--kind", "portable", "--profile", "pi-implement", "--visibility", "public", "--model", "vibe-api/mistral-medium", "--envelope", envelope(h, false)}
	h.expectErr("pass --repo-url", args...)
	h.expect(0, append(args, "--repo-url", "https://github.com/o/r.git")...)
	if !strings.Contains(h.out.String(), `"host_type": "managed"`) || !strings.Contains(h.out.String(), `"workspace": "https://github.com/o/r.git"`) {
		t.Fatal(h.out.String())
	}
}

func TestDispatchRefusesWhatItCannotStartSafely(t *testing.T) {
	h := newHarness(t)
	base := []string{"--policy", policyDir, "--inventory", h.inv, "--kind", "heavy", "--visibility", "public", "--model", "vibe-api/mistral-medium"}
	run := func(want string, extra ...string) {
		t.Helper()
		h.expectErr(want, append(append([]string{"dispatch"}, base...), extra...)...)
	}
	run("no such file", "--profile", "pi-implement", "--envelope", filepath.Join(h.dir, "none.json"))
	run("unexpected end of JSON input", "--profile", "pi-implement", "--envelope", h.write("junk.json", "{"))
	run("not a full commit id", "--profile", "pi-implement", "--envelope", h.write("short.json", `{"id":"t","repository":"r","goal":"g","base_commit":"abc","read_only":true}`))
	run("the envelope's read_only is false", "--profile", "pi-scout", "--envelope", envelope(h, false))
	run("the envelope's read_only is true", "--profile", "pi-implement", "--envelope", envelope(h, true))
	run("unknown profile", "--profile", "ghost", "--envelope", envelope(h, false))
	h.srv.answers["GET /v1/agents"] = `{"data":[]}`
	run("is not registered", "--profile", "pi-implement", "--envelope", envelope(h, false))
	delete(h.srv.answers, "GET /v1/agents")
	run("GET /v1/agents?scope=user&limit=100: 404", "--profile", "pi-implement", "--envelope", envelope(h, false))
}

func TestDispatchReportsASessionWhoseFirstMessageFailed(t *testing.T) {
	h := newHarness(t)
	args := []string{"dispatch", "--policy", policyDir, "--inventory", h.inv, "--kind", "heavy", "--profile", "pi-implement", "--visibility", "public", "--model", "vibe-api/mistral-medium", "--envelope", envelope(h, false)}
	delete(h.srv.answers, "POST /v1/sessions/s1/events")
	h.expectErr("session s1 created, first message not sent", args...)
	delete(h.srv.answers, "POST /v1/sessions")
	h.expectErr("POST /v1/sessions: 404", args...)
}

func TestDriftComparesRegisteredAgentsWithTheBundles(t *testing.T) {
	h := newHarness(t)
	agents := `{"data":[{"id":"other","name":"someone-else"},{"id":"extra","name":"fleet-retired"}`
	configs := map[string]string{}
	for _, pr := range repoProfiles(t) {
		agents += `,{"id":"` + pr.ID + `","name":"fleet-` + pr.ID + `"}`
		// A bundle pins no model, so the drift check does not compare on one either.
		configs[pr.ID] = `{"harness":"pi"}`
	}
	h.srv.answers["GET /v1/agents"] = agents + "]}"
	for id, cfg := range configs {
		h.srv.answers["GET /v1/agents/"+id+"/config"] = cfg
	}
	h.expectErr("agents drift", "drift", "--policy", policyDir, "--inventory", h.inv)
	out := h.out.String()
	for _, want := range []string{"fleet-retired: registered, but no profile declares it", `fleet-vibe-implement: the server's config does not name "acp:vibe"`} {
		if !strings.Contains(out, want) {
			t.Fatalf("stdout lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "fleet-pi-scout") || strings.Contains(out, "someone-else") {
		t.Fatalf("drift names a matching or foreign agent:\n%s", out)
	}
	delete(h.srv.answers, "GET /v1/agents/vibe-implement/config")
	h.expectErr("404", "drift", "--policy", policyDir, "--inventory", h.inv)
}

func TestDriftIsCleanWhenEveryBundleIsRegisteredAsDeclared(t *testing.T) {
	h := newHarness(t)
	agents := `{"data":[`
	p := repoPolicy(t)
	for i, pr := range p.Profiles.Profiles {
		if i > 0 {
			agents += ","
		}
		r, _ := p.Route(pr.Routes[0])
		agents += `{"id":"` + pr.ID + `","name":"fleet-` + pr.ID + `"}`
		h.srv.answers["GET /v1/agents/"+pr.ID+"/config"] = fmt.Sprintf(`{"harness":%q}`, r.Harness)
	}
	h.srv.answers["GET /v1/agents"] = agents + "]}"
	h.expect(0, "drift", "--policy", policyDir, "--inventory", h.inv)
	h.srv.answers["GET /v1/agents"] = `{"data":[]}`
	h.expectErr(fmt.Sprintf("%d agents drift", len(p.Profiles.Profiles)), "drift", "--policy", policyDir, "--inventory", h.inv)
	delete(h.srv.answers, "GET /v1/agents")
	h.expect(1, "drift", "--policy", policyDir, "--inventory", h.inv)
	h.expect(1, "drift", "--policy", policyDir)
	h.expect(1, "drift", "--policy", h.dir)
}

func TestTheShellCommandRunsALine(t *testing.T) {
	out, err := shellCommand(t.Context(), "printf ok")
	if err != nil || string(out) != "ok" {
		t.Fatalf("out = %q, err = %v", out, err)
	}
}

func repoPolicy(t *testing.T) policy.Policy {
	t.Helper()
	p, err := policy.Load(policyDir)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func repoProfiles(t *testing.T) []policy.Profile {
	t.Helper()
	return repoPolicy(t).Profiles.Profiles
}

func TestModelsChecksThePolicyAgainstTheCatalogs(t *testing.T) {
	h := newHarness(t)
	p := repoPolicy(t)
	catalogFor := func(providers ...string) string {
		var models []string
		for _, id := range []string{"opencode-zen", "opencode-go"} {
			r, _ := p.Route(id)
			for _, m := range r.Models {
				models = append(models, fmt.Sprintf("%q:{\"tool_call\":true}", m))
			}
		}
		var parts []string
		for _, pv := range providers {
			parts = append(parts, fmt.Sprintf("%q:{\"models\":{%s}}", pv, strings.Join(models, ",")))
		}
		return "{" + strings.Join(parts, ",") + "}"
	}
	both := h.write("both.json", catalogFor("opencode", "opencode-go"))
	zenOnly := h.write("zen.json", catalogFor("opencode"))
	h.expect(0, "models", "--policy", policyDir, "--catalog", both)
	if !strings.Contains(h.out.String(), "every checked model is listed") || !strings.Contains(h.errOut.String(), "route vibe-api not checked") {
		t.Fatalf("stdout %q stderr %q", h.out.String(), h.errOut.String())
	}
	h.expectErr("model ids not vouched for", "models", "--policy", policyDir, "--catalog", zenOnly)
	gw := h.write("gw.json", `{"data":[]}`)
	h.expectErr("model ids not vouched for", "models", "--policy", policyDir, "--catalog", both, "--gateway-models", gw)
	if !strings.Contains(h.out.String(), "vibe-api/") {
		t.Fatal(h.out.String())
	}
	h.expectErr("needs --catalog", "models", "--policy", policyDir)
	h.expect(1, "models", "--policy", h.dir, "--catalog", both)
	h.expect(1, "models", "--policy", policyDir, "--catalog", filepath.Join(h.dir, "missing.json"))
	h.expect(1, "models", "--policy", policyDir, "--catalog", both, "--gateway-models", filepath.Join(h.dir, "missing.json"))
	h.expectErr("models.dev catalog", "models", "--policy", policyDir, "--catalog", h.write("bad.json", "nope"))
	h.expect(1, "models", "--bogus")
}

// liveCatalogs writes a models.dev answer and a gateway list that cover some of the repository
// policy's routes: the native OpenCode routes read models.dev, the gateway routes the list.
func liveCatalogs(h *harness) (dev, gateway string) {
	h.t.Helper()
	dev = h.write("dev.json", `{"opencode-go":{"models":{"glm-5.3-flash":{"tool_call":true},"qwen3.8-flash":{"tool_call":true},"deepseek-v4.1-flash":{"tool_call":true},"glm-9-flash":{"tool_call":true,"status":"deprecated"}}},"opencode":{"models":{"deepseek-v4.1-flash-free":{"tool_call":true}}}}`)
	gateway = h.write("gw.json", `{"data":[{"id":"vibe-api/mistral-medium-9"},{"id":"free/hy3-flash"}]}`)
	return dev, gateway
}

func TestResolvePrintsTheModelItsChainChooses(t *testing.T) {
	h := newHarness(t)
	dev, gateway := liveCatalogs(h)
	h.expect(0, "resolve", "--policy", policyDir, "--role", "scout", "--visibility", "public", "--catalog", dev, "--gateway-models", gateway)
	for _, want := range []string{`"route": "opencode-go"`, `"harness": "opencode"`, `"profile": "opencode-scout"`, `"model": "opencode-go/qwen3.8-flash"`, `"vendor": "qwen"`} {
		if !strings.Contains(h.out.String(), want) {
			t.Fatalf("stdout lacks %q:\n%s", want, h.out.String())
		}
	}
	h.expect(0, "resolve", "--policy", policyDir, "--role", "research", "--visibility", "public", "--catalog", dev, "--gateway-models", gateway)
	if !strings.Contains(h.out.String(), `"model": "vibe-api/mistral-medium-9"`) || !strings.Contains(h.out.String(), "opencode-go: no model of family minimax-flash") {
		t.Fatalf("a skipped rung is not reported:\n%s", h.out.String())
	}
	h.expect(0, "resolve", "--policy", policyDir, "--role", "implement", "--visibility", "private", "--catalog", dev, "--gateway-models", gateway)
	if !strings.Contains(h.out.String(), `"effort": "high"`) {
		t.Fatalf("stdout lacks the effort:\n%s", h.out.String())
	}
	h.expect(0, "resolve", "--policy", policyDir, "--role", "critique", "--visibility", "unknown", "--catalog", dev, "--writer-vendor", "glm")
	if !strings.Contains(h.out.String(), `"model": "opencode-go/deepseek-v4.1-flash"`) {
		t.Fatalf("stdout lacks the reviewer's model:\n%s", h.out.String())
	}
	h.expect(0, "resolve", "--policy", policyDir, "--role", "implement", "--visibility", "public", "--catalog", dev, "--writer-vendor", "none")
	if !strings.Contains(h.out.String(), `"model": "opencode-go/glm-5.3-flash"`) {
		t.Fatalf("none as the writer's vendor changed the choice:\n%s", h.out.String())
	}
}

func TestResolveRefusesWhatItCannotChoose(t *testing.T) {
	h := newHarness(t)
	dev, gateway := liveCatalogs(h)
	h.expectErr("resolve needs --role", "resolve", "--policy", policyDir)
	h.expectErr("resolve needs --visibility public, private or unknown", "resolve", "--policy", policyDir, "--role", "scout")
	h.expectErr("resolve needs --catalog", "resolve", "--policy", policyDir, "--role", "scout", "--visibility", "public")
	h.expectErr("critique needs the writer's vendor", "resolve", "--policy", policyDir, "--role", "critique", "--visibility", "public", "--catalog", dev)
	h.expectErr(`--writer-vendor "openai" is not one of none, anthropic`, "resolve", "--policy", policyDir, "--role", "scout", "--visibility", "public", "--catalog", dev, "--writer-vendor", "openai")
	h.expectErr(`no chain for role "ghost"`, "resolve", "--policy", policyDir, "--role", "ghost", "--visibility", "public", "--catalog", dev, "--gateway-models", gateway)
	h.expect(1, "resolve", "--policy", h.dir, "--role", "scout", "--visibility", "public", "--catalog", dev)
	h.expect(1, "resolve", "--policy", policyDir, "--role", "scout", "--visibility", "public", "--catalog", filepath.Join(h.dir, "none.json"))
	h.expect(1, "resolve", "--policy", policyDir, "--role", "scout", "--visibility", "public", "--catalog", dev, "--gateway-models", filepath.Join(h.dir, "none.json"))
	h.expectErr("models.dev catalog", "resolve", "--policy", policyDir, "--role", "scout", "--visibility", "public", "--catalog", h.write("bad.json", "nope"))
	empty := h.write("empty.json", `{"opencode-go":{"models":{}}}`)
	freeOnly := h.write("gw-free.json", `{"data":[{"id":"free/glm-5.3-flash"}]}`)
	h.expectErr("public route for a private repository", "resolve", "--policy", policyDir, "--role", "scout", "--visibility", "private", "--catalog", empty, "--gateway-models", freeOnly)
	h.expectErr("visibility unknown", "resolve", "--policy", policyDir, "--role", "scout", "--visibility", "unknown", "--catalog", empty, "--gateway-models", freeOnly)
}

func TestDispatchSendsTheChosenModelAndEffort(t *testing.T) {
	h := newHarness(t)
	args := []string{"dispatch", "--dry-run", "--policy", policyDir, "--inventory", h.inv, "--kind", "heavy", "--profile", "pi-scout", "--visibility", "public", "--envelope", envelope(h, true), "--model", "vibe-api/mistral-medium", "--effort", "high"}
	h.expect(0, args...)
	for _, want := range []string{`"model_override": "vibe-api/mistral-medium"`, `"reasoning_effort": "high"`} {
		if !strings.Contains(h.out.String(), want) {
			t.Fatalf("the request lacks %q:\n%s", want, h.out.String())
		}
	}
	h.expect(0, "dispatch", "--dry-run", "--policy", policyDir, "--inventory", h.inv, "--kind", "heavy", "--profile", "pi-scout", "--visibility", "private", "--envelope", envelope(h, true), "--model", "vibe-api/mistral-medium")
	h.expect(0, "dispatch", "--policy", policyDir, "--inventory", h.inv, "--kind", "heavy", "--profile", "pi-implement", "--visibility", "public", "--envelope", envelope(h, false), "--model", "vibe-api/mistral-medium-9", "--effort", "medium")
	if !strings.Contains(strings.Join(h.srv.seen, "\n"), `"model_override":"vibe-api/mistral-medium-9"`) {
		t.Fatalf("the session request lacks the model:\n%s", strings.Join(h.srv.seen, "\n"))
	}
	if !strings.Contains(strings.Join(h.srv.seen, "\n"), `"reasoning_effort":"medium"`) {
		t.Fatalf("the session request lacks the effort:\n%s", strings.Join(h.srv.seen, "\n"))
	}
	h.expect(0, "dispatch", "--dry-run", "--policy", policyDir, "--inventory", h.inv, "--kind", "heavy", "--profile", "opencode-scout", "--visibility", "public", "--envelope", envelope(h, true), "--model", "opencode-go/qwen3.8-flash")
	if !strings.Contains(h.out.String(), `"model_override": "opencode-go/qwen3.8-flash"`) {
		t.Fatalf("a native route's model is not sent:\n%s", h.out.String())
	}
}

func TestDispatchRefusesAModelItsProfileCannotServe(t *testing.T) {
	h := newHarness(t)
	base := []string{"dispatch", "--policy", policyDir, "--inventory", h.inv, "--kind", "heavy", "--envelope", envelope(h, true)}
	h.expectErr(`no route of profile pi-scout serves model "nope/x"`, append(base, "--profile", "pi-scout", "--visibility", "public", "--model", "nope/x")...)
	h.expectErr("public route", append(base, "--profile", "opencode-scout", "--visibility", "private", "--model", "opencode/hy4-flash-free")...)
	h.expectErr("the repository's visibility is unknown", append(base, "--profile", "opencode-scout", "--visibility", "unknown", "--model", "opencode/hy4-flash-free")...)
}

func TestDispatchRefusesAWorkerJobWithoutAModel(t *testing.T) {
	h := newHarness(t)
	base := []string{"dispatch", "--policy", policyDir, "--inventory", h.inv, "--kind", "heavy", "--visibility", "public"}
	cases := []struct {
		name string
		args []string
	}{
		{"an implementer's job", []string{"--profile", "opencode-implement", "--envelope", envelope(h, false)}},
		{"a scout's dry run", []string{"--profile", "opencode-scout", "--envelope", envelope(h, true), "--dry-run"}},
		{"a Vibe critique, whose vendor must be known", []string{"--profile", "vibe-critique", "--envelope", envelope(h, true), "--writer-vendor", "glm", "--dry-run"}},
	}
	for _, tc := range cases {
		t.Run(tc.name+" without a model is refused", func(_ *testing.T) {
			h.expectErr("needs --model", append(base, tc.args...)...)
		})
	}
	// Vibe over ACP chooses its own model, on a route that may serve any repository.
	h.expect(0, append(base, "--profile", "vibe-implement", "--envelope", envelope(h, false), "--dry-run")...)
	// The coordinator integrates, so its bundle carries the model its own configuration names.
	h.expect(0, append(base, "--profile", "supervisor", "--envelope", envelope(h, false), "--dry-run")...)
	if !strings.Contains(h.out.String(), `"agent_id": "fleet-supervisor"`) {
		t.Fatalf("the coordinator's job is not placed:\n%s", h.out.String())
	}
}

func TestDispatchRefusesACritiqueWithoutAnIndependentWriterVendor(t *testing.T) {
	h := newHarness(t)
	base := []string{"dispatch", "--policy", policyDir, "--inventory", h.inv, "--kind", "heavy", "--visibility", "public", "--envelope", envelope(h, true), "--profile", "pi-critique"}
	h.expectErr("needs --writer-vendor", append(base, "--model", "vibe-api/mistral-medium")...)
	h.expect(0, append(base, "--model", "vibe-api/mistral-medium", "--writer-vendor", "none", "--dry-run")...)
	h.expect(0, append(base, "--model", "vibe-api/mistral-medium", "--writer-vendor", "anthropic", "--dry-run")...)
	h.expectErr("needs --model", append(base, "--writer-vendor", "glm")...)
	h.expectErr("is a mistral model, and the writer's vendor is mistral", append(base, "--model", "vibe-api/mistral-medium-9", "--writer-vendor", "mistral")...)
	h.expectErr("unknown vendor", append(base, "--model", "vibe-api/magistral-medium", "--writer-vendor", "glm")...)
	h.expectErr(`--writer-vendor "openai"`, append(base, "--model", "vibe-api/mistral-medium", "--writer-vendor", "openai")...)
	h.expect(0, append(base, "--model", "vibe-api/mistral-medium-9", "--writer-vendor", "GLM", "--dry-run")...)
	if !strings.Contains(h.out.String(), `"model_override": "vibe-api/mistral-medium-9"`) {
		t.Fatalf("the reviewer's model is not sent:\n%s", h.out.String())
	}
}

func TestDispatchLetsAWorkerThatIsNotACritiqueRunTheWritersVendor(t *testing.T) {
	h := newHarness(t)
	h.expect(0, "dispatch", "--dry-run", "--policy", policyDir, "--inventory", h.inv, "--kind", "heavy", "--profile", "pi-implement", "--visibility", "public", "--envelope", envelope(h, false), "--model", "vibe-api/mistral-medium", "--writer-vendor", "mistral")
	if !strings.Contains(h.out.String(), `"model_override": "vibe-api/mistral-medium"`) {
		t.Fatalf("the implementer's model is not sent:\n%s", h.out.String())
	}
}

func TestDispatchRefusesAFreeOfferingItsRouteDoesNotRun(t *testing.T) {
	h := newHarness(t)
	base := []string{"dispatch", "--dry-run", "--policy", policyDir, "--inventory", h.inv, "--kind", "heavy", "--profile", "opencode-scout", "--visibility", "public", "--envelope", envelope(h, true)}
	h.expectErr("is a free offering, and route opencode-go does not run free offerings", append(base, "--model", "opencode-go/hy4-flash-free")...)
	h.expectErr("route opencode-zen runs only free offerings", append(base, "--model", "opencode/glm-5.3-flash")...)
	h.expect(0, append(base, "--model", "opencode/deepseek-v4.1-flash-free")...)
}

func TestModelAfterPrefixIsTheModelTheRoutesCatalogNames(t *testing.T) {
	gateway := policy.Route{ID: "api", Gateway: &policy.Gateway{ModelPrefix: "api/"}}
	native := policy.Route{ID: "go", Native: &policy.Native{Provider: "opencode-go"}}
	launcher := policy.Route{ID: "vibe", Native: &policy.Native{Launcher: "vibe-acp"}}
	bare := policy.Route{ID: "bare"}
	cases := []struct {
		name  string
		route policy.Route
		model string
		want  string
	}{
		{"a gateway route strips its prefix", gateway, "api/mistral-medium", "mistral-medium"},
		{"a native route strips its provider", native, "opencode-go/qwen3.8-flash", "qwen3.8-flash"},
		{"a native route without a provider names the model as it is", launcher, "mistral-medium", "mistral-medium"},
		{"a route with neither block names the model as it is", bare, "mistral-medium", "mistral-medium"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := modelAfterPrefix(tc.route, tc.model); got != tc.want {
				t.Fatalf("modelAfterPrefix(%q) = %q, want %q", tc.model, got, tc.want)
			}
		})
	}
}

func TestRouteForModelNamesTheRouteOfAModelID(t *testing.T) {
	p := policy.Policy{Routes: policy.Routes{Routes: []policy.Route{
		{ID: "api", Gateway: &policy.Gateway{ModelPrefix: "api/"}},
		{ID: "go", Native: &policy.Native{Provider: "opencode-go"}},
		{ID: "vibe", Native: &policy.Native{Launcher: "vibe-acp"}},
	}}}
	pr := policy.Profile{ID: "pi-scout", Routes: []string{"api", "go", "vibe", "gone"}}
	cases := []struct {
		name  string
		model string
		want  string
	}{
		{"a gateway route by its model prefix", "api/mistral-medium", "api"},
		{"a native route by its provider", "opencode-go/qwen3.8-flash", "go"},
		{"a native route without a provider serves no model id", "/qwen", ""},
		{"a model no route of the profile serves", "nope/x", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := routeForModel(p, pr, tc.model)
			if got.ID != tc.want || ok != (tc.want != "") {
				t.Fatalf("routeForModel(%q) = %q, %t, want %q", tc.model, got.ID, ok, tc.want)
			}
		})
	}
}

func TestTheTokenFallsBackToTheStoredLogin(t *testing.T) {
	h := newHarness(t)
	h.vars["HOME"] = h.dir
	// No sign-in stored: no token, and no error.
	h.expect(0, "hosts", "--policy", policyDir, "--inventory", h.inv)
	if got := h.srv.auth[len(h.srv.auth)-1]; got != "" {
		t.Fatalf("sent %q without a stored sign-in", got)
	}
	if err := os.MkdirAll(filepath.Join(h.dir, ".omnigent"), 0o700); err != nil {
		t.Fatal(err)
	}
	h.write(".omnigent/auth_tokens.json", `{"`+h.url+`": {"token": "stored", "refresh_token": "r"}}`)
	h.expect(0, "hosts", "--policy", policyDir, "--inventory", h.inv)
	if got := h.srv.auth[len(h.srv.auth)-1]; got != "Bearer stored" {
		t.Fatalf("sent %q, want the stored token", got)
	}
	// The server URL with a trailing slash finds the same sign-in.
	h.expect(0, "hosts", "--policy", policyDir, "--server", h.url+"/")
	if got := h.srv.auth[len(h.srv.auth)-1]; got != "Bearer stored" {
		t.Fatalf("sent %q for the URL with a slash", got)
	}
	// OMNIFLEET_TOKEN still wins.
	h.vars["OMNIFLEET_TOKEN"] = "env"
	h.expect(0, "hosts", "--policy", policyDir, "--inventory", h.inv)
	if got := h.srv.auth[len(h.srv.auth)-1]; got != "Bearer env" {
		t.Fatalf("sent %q, want the environment's token", got)
	}
	delete(h.vars, "OMNIFLEET_TOKEN")
	h.write(".omnigent/auth_tokens.json", `not json`)
	h.expectErr("auth_tokens.json", "hosts", "--policy", policyDir, "--inventory", h.inv)
	if err := os.Remove(filepath.Join(h.dir, ".omnigent", "auth_tokens.json")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(h.dir, ".omnigent", "auth_tokens.json"), 0o700); err != nil {
		t.Fatal(err)
	}
	h.expectErr("auth_tokens.json", "hosts", "--policy", policyDir, "--inventory", h.inv)
}
