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
	"time"

	"github.com/JorisJonkers-dev/omnigent-fleet/internal/policy"
)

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
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		h.t.Fatal(err)
	}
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
	for _, cmd := range []string{"validate", "render", "host-config", "hosts", "drift", "resolve"} {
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
	for _, name := range []string{"routes.yaml", "profiles.yaml", "chains.yaml"} {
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
	h.expectErr("findings", "render", "--policy", copyPolicy(t, "gateway: https://litellm.jorisjonkers.dev/v1", "gateway: \"%zz\""))
	// A valid policy outside the repository has no coordinator skill to ship.
	h.expectErr("supervisor skill", "render", "--policy", copyPolicy(t, "status: unverified", "status: unverified"))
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
	if !strings.Contains(h.out.String(), "command: /l/claude") {
		t.Fatal(h.out.String())
	}
	h.expect(0, "host-config", "--policy", policyDir, "--inventory", h.inv, "--role", "laptop", "--launchers", "/l", "--secrets-dir", "/s", "--acp-homes", "/h", "--nix-store")
	if out := h.out.String(); !strings.Contains(out, "auth_command: cat /s/LITELLM_OMNIGENT_KEY") || strings.Contains(out, "agent-kit-secret") || !strings.Contains(out, "command: /h/vibe/vibe-acp") || !strings.Contains(out, "- /nix/store") {
		t.Fatalf("a worker account's config reads the secret store:\n%s", out)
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
	h.expect(0, "models", "--policy", policyDir, "--catalog", both)
	if !strings.Contains(h.out.String(), "every checked model is listed") || !strings.Contains(h.errOut.String(), "route free-pi not checked") {
		t.Fatalf("stdout %q stderr %q", h.out.String(), h.errOut.String())
	}
	gw := h.write("gw.json", `{"data":[]}`)
	h.expectErr("model ids not vouched for", "models", "--policy", policyDir, "--catalog", both, "--gateway-models", gw)
	if !strings.Contains(h.out.String(), "free/") {
		t.Fatal(h.out.String())
	}
	h.expectErr("needs --catalog", "models", "--policy", policyDir)
	h.expect(1, "models", "--policy", h.dir, "--catalog", both)
	h.expect(1, "models", "--policy", policyDir, "--catalog", filepath.Join(h.dir, "missing.json"))
	h.expect(1, "models", "--policy", policyDir, "--catalog", both, "--gateway-models", filepath.Join(h.dir, "missing.json"))
	h.expectErr("models.dev catalog", "models", "--policy", policyDir, "--catalog", h.write("bad.json", "nope"))
	h.expect(1, "models", "--bogus")
}

// gatewayList is a gateway model list that covers the repository policy's gateway routes in part.
const gatewayList = `{"data":[{"id":"vibe-api/mistral-medium-9"},{"id":"free/hy3-flash"},{"id":"opencode-go/glm-5.3-flash"},{"id":"opencode-go/qwen3.8-flash"},{"id":"opencode-go/deepseek-v4.1-flash"},{"id":"opencode-go/hy4-flash"},{"id":"opencode-go/glm-5.3"}]}`

// liveCatalogs writes a models.dev answer and a gateway list that cover some of the repository
// policy's routes: the native OpenCode routes read models.dev, the gateway routes the list.
func liveCatalogs(h *harness) (dev, gateway string) {
	h.t.Helper()
	dev = h.write("dev.json", `{"opencode-go":{"models":{"glm-5.3-flash":{"tool_call":true},"qwen3.8-flash":{"tool_call":true},"deepseek-v4.1-flash":{"tool_call":true},"hy4-flash":{"tool_call":true},"glm-5.3":{"tool_call":true},"glm-9-flash":{"tool_call":true,"status":"deprecated"}}},"opencode":{"models":{"deepseek-v4.1-flash-free":{"tool_call":true}}}}`)
	gateway = h.write("gw.json", gatewayList)
	return dev, gateway
}

func TestResolvePrintsTheModelItsChainChooses(t *testing.T) {
	h := newHarness(t)
	dev, gateway := liveCatalogs(h)
	h.expect(0, "resolve", "--policy", policyDir, "--role", "scout", "--route", "opencode-go", "--visibility", "public", "--catalog", dev, "--gateway-models", gateway)
	for _, want := range []string{`"route": "opencode-go"`, `"harness": "opencode"`, `"profile": "opencode-scout"`, `"model": "litellm-opencode-go/hy4-flash"`, `"vendor": "hy"`} {
		if !strings.Contains(h.out.String(), want) {
			t.Fatalf("stdout lacks %q:\n%s", want, h.out.String())
		}
	}
	h.expect(0, "resolve", "--policy", policyDir, "--role", "research", "--visibility", "public", "--catalog", dev, "--gateway-models", gateway)
	if !strings.Contains(h.out.String(), `"model": "litellm-vibe-cli/mistral-medium"`) || !strings.Contains(h.out.String(), "free: no model of family deepseek-flash") {
		t.Fatalf("a skipped rung is not reported:\n%s", h.out.String())
	}
	h.expect(0, "resolve", "--policy", policyDir, "--role", "implement", "--route", "opencode-go", "--visibility", "private", "--catalog", dev, "--gateway-models", gateway)
	if !strings.Contains(h.out.String(), `"effort": "high"`) || !strings.Contains(h.out.String(), `"model": "litellm-opencode-go/glm-5.3"`) {
		t.Fatalf("stdout lacks the effort:\n%s", h.out.String())
	}
	h.expect(0, "resolve", "--policy", policyDir, "--role", "critique", "--visibility", "unknown", "--catalog", dev, "--gateway-models", gateway, "--writer-vendor", "mistral")
	if !strings.Contains(h.out.String(), `"model": "litellm-opencode-go/glm-5.3"`) {
		t.Fatalf("stdout lacks the reviewer's model:\n%s", h.out.String())
	}
	h.expect(0, "resolve", "--policy", policyDir, "--role", "implement", "--visibility", "public", "--catalog", dev, "--gateway-models", gateway, "--writer-vendor", "none")
	if !strings.Contains(h.out.String(), `"model": "litellm-vibe-cli/codestral"`) {
		t.Fatalf("none as the writer's vendor changed the choice:\n%s", h.out.String())
	}
}

func TestResolveRefusesWhatItCannotChoose(t *testing.T) {
	h := newHarness(t)
	dev, gateway := liveCatalogs(h)
	h.expectErr("resolve needs --role", "resolve", "--policy", policyDir)
	h.expectErr("resolve needs --visibility public, private or unknown", "resolve", "--policy", policyDir, "--role", "scout")
	h.expectErr("critique needs the writer's vendor", "resolve", "--policy", policyDir, "--role", "critique", "--visibility", "public", "--catalog", dev)
	h.expectErr(`--writer-vendor "openai" is not one of none, anthropic`, "resolve", "--policy", policyDir, "--role", "scout", "--visibility", "public", "--catalog", dev, "--writer-vendor", "openai")
	h.expectErr(`no chain for role "ghost"`, "resolve", "--policy", policyDir, "--role", "ghost", "--visibility", "public", "--catalog", dev, "--gateway-models", gateway)
	h.expect(1, "resolve", "--policy", h.dir, "--role", "scout", "--visibility", "public", "--catalog", dev)
	h.expect(1, "resolve", "--policy", policyDir, "--role", "scout", "--visibility", "public", "--catalog", filepath.Join(h.dir, "none.json"))
	h.expect(1, "resolve", "--policy", policyDir, "--role", "scout", "--visibility", "public", "--catalog", dev, "--gateway-models", filepath.Join(h.dir, "none.json"))
	h.expectErr("models.dev catalog", "resolve", "--policy", policyDir, "--role", "scout", "--visibility", "public", "--catalog", h.write("bad.json", "nope"))
	empty := h.write("empty.json", `{"opencode-go":{"models":{}}}`)
	freeOnly := h.write("gw-free.json", `{"data":[{"id":"free/glm-5.3-flash"}]}`)
	// Work that may not go public never reaches a free model: with only free models listed, the
	// scout falls to the Vibe plans, whose models the route declares.
	for _, visibility := range []string{"private", "unknown"} {
		h.expect(0, "resolve", "--policy", policyDir, "--role", "scout", "--visibility", visibility, "--catalog", empty, "--gateway-models", freeOnly)
		if !strings.Contains(h.out.String(), `"route": "vibe"`) || strings.Contains(h.out.String(), "free/") {
			t.Fatalf("%s work reached a free model or no fallback:\n%s", visibility, h.out.String())
		}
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

func TestResolveWithoutACatalogDownloadsModelsDevAndCachesItForADay(t *testing.T) {
	h := newHarness(t)
	dev, _ := liveCatalogs(h)
	body, err := os.ReadFile(dev) //nolint:gosec // the test's own catalog file
	if err != nil {
		t.Fatal(err)
	}
	h.srv.answers["GET /api.json"] = string(body)
	h.vars["XDG_CACHE_HOME"] = filepath.Join(h.dir, "cache")
	h.vars["OMNIFLEET_CATALOG_URL"] = h.url + "/api.json"
	h.srv.answers["GET /models"] = gatewayList
	h.vars["OMNIFLEET_GATEWAY_URL"] = h.url
	h.vars["OMNIFLEET_SECRETS_DIR"] = filepath.Join(h.dir, "secrets")
	h.write("secrets/LITELLM_OMNIGENT_OPENCODE_KEY", "k\n")
	h.expect(0, "resolve", "--policy", policyDir, "--role", "implement", "--route", "opencode-go", "--visibility", "public")
	if !strings.Contains(h.out.String(), `"model": "litellm-opencode-go/glm-5.3"`) {
		t.Fatalf("the downloaded catalog did not decide:\n%s", h.out.String())
	}
	cached := filepath.Join(h.dir, "cache", "omnifleet", "models.dev.json")
	// A fresh copy is used without asking again.
	delete(h.srv.answers, "GET /api.json")
	h.expect(0, "resolve", "--policy", policyDir, "--role", "implement", "--route", "opencode-go", "--visibility", "public")
	// An old copy is used, with a note, when the download fails.
	old := time.Now().Add(-48 * time.Hour)
	if err := os.Chtimes(cached, old, old); err != nil {
		t.Fatal(err)
	}
	h.expect(0, "resolve", "--policy", policyDir, "--role", "implement", "--route", "opencode-go", "--visibility", "public")
	if !strings.Contains(h.errOut.String(), "using the catalog from") {
		t.Fatalf("stderr lacks the note on the old copy: %q", h.errOut.String())
	}
}

func TestResolveListsTheGatewayModelsWithEveryKeyTheWorkerHolds(t *testing.T) {
	h := newHarness(t)
	dev, _ := liveCatalogs(h)
	h.vars["OMNIFLEET_GATEWAY_URL"] = h.url
	h.vars["OMNIFLEET_SECRETS_DIR"] = filepath.Join(h.dir, "secrets")
	h.vars["XDG_CACHE_HOME"] = filepath.Join(h.dir, "cache")
	resolve := []string{"resolve", "--policy", policyDir, "--role", "scout", "--visibility", "public", "--catalog", dev}
	h.write("secrets/LITELLM_OMNIGENT_KEY", "a\n")
	h.write("secrets/LITELLM_OMNIGENT_OPENCODE_KEY", "b\n")
	h.expectErr("/models: 404", resolve...)
	h.srv.answers["GET /models"] = "nope"
	h.expectErr("gateway model list", resolve...)
	// Two keys that list the same models: each id once.
	h.srv.answers["GET /models"] = gatewayList
	h.expect(0, resolve...)
	body, err := os.ReadFile(filepath.Join(h.dir, "cache", "omnifleet", "gateway-models.json"))
	if err != nil || strings.Count(string(body), "opencode-go/qwen3.8-flash") != 1 {
		t.Fatalf("%v %s", err, body)
	}
	// A list older than an hour is asked for again.
	old := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(filepath.Join(h.dir, "cache", "omnifleet", "gateway-models.json"), old, old); err != nil {
		t.Fatal(err)
	}
	h.expect(0, resolve...)
	// A cache that cannot be written fails.
	h.vars["XDG_CACHE_HOME"] = h.write("cache-file", "")
	h.expect(1, resolve...)
	ro := filepath.Join(h.dir, "ro")
	if err := os.MkdirAll(filepath.Join(ro, "omnifleet"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(ro, "omnifleet"), 0o500); err != nil { //nolint:gosec // a directory the test makes unwritable
		t.Fatal(err)
	}
	h.vars["XDG_CACHE_HOME"] = ro
	h.expect(1, resolve...)
}

func TestResolveFailsWhenNoCatalogCanBeDownloadedOrKept(t *testing.T) {
	h := newHarness(t)
	h.vars["HOME"] = h.dir
	h.vars["OMNIFLEET_CATALOG_URL"] = h.url + "/api.json"
	h.expectErr("api.json: 404", "resolve", "--policy", policyDir, "--role", "implement", "--route", "opencode-go", "--visibility", "public")
	h.vars["OMNIFLEET_CATALOG_URL"] = "http://127.0.0.1:1/api.json"
	h.expectErr("127.0.0.1:1", "resolve", "--policy", policyDir, "--role", "implement", "--route", "opencode-go", "--visibility", "public")
	h.vars["OMNIFLEET_CATALOG_URL"] = "http://bad host/"
	h.expectErr("invalid", "resolve", "--policy", policyDir, "--role", "implement", "--route", "opencode-go", "--visibility", "public")
	h.srv.answers["GET /api.json"] = "{}"
	h.vars["OMNIFLEET_CATALOG_URL"] = h.url + "/api.json"
	// The cache directory cannot be made under a file, nor the catalog written into a read-only one.
	h.vars["XDG_CACHE_HOME"] = h.write("a-file", "")
	h.expectErr("not a directory", "resolve", "--policy", policyDir, "--role", "implement", "--route", "opencode-go", "--visibility", "public")
	ro := filepath.Join(h.dir, "ro")
	if err := os.MkdirAll(filepath.Join(ro, "omnifleet"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(ro, "omnifleet"), 0o500); err != nil { //nolint:gosec // a directory the test makes unwritable //nolint:gosec // a read-only directory, to make the write fail
		t.Fatal(err)
	}
	h.vars["XDG_CACHE_HOME"] = ro
	h.expectErr("permission denied", "resolve", "--policy", policyDir, "--role", "implement", "--route", "opencode-go", "--visibility", "public")
}

func TestThePolicyDirectoryComesFromTheEnvironment(t *testing.T) {
	h := newHarness(t)
	h.vars["OMNIFLEET_POLICY"] = policyDir
	h.expect(0, "validate")
}

func TestHarnessConfigPrintsAWorkersOpenCodeAndVibeConfigs(t *testing.T) {
	h := newHarness(t)
	h.vars["OMNIFLEET_GATEWAY_URL"] = h.url
	h.srv.answers["GET /models"] = gatewayList
	secrets := filepath.Join(h.dir, "secrets")
	h.write("secrets/LITELLM_OMNIGENT_OPENCODE_KEY", "k\n")
	h.expect(0, "harness-config", "--policy", policyDir, "--harness", "opencode", "--secrets-dir", secrets)
	if !strings.Contains(h.out.String(), `"litellm-opencode-go"`) || !strings.Contains(h.out.String(), "qwen3.8-flash") {
		t.Fatal(h.out.String())
	}
	h.expect(0, "harness-config", "--policy", policyDir, "--harness", "vibe")
	if !strings.Contains(h.out.String(), "LITELLM_OMNIGENT_VIBE_KEY") {
		t.Fatal(h.out.String())
	}
	h.expectErr("needs --secrets-dir", "harness-config", "--policy", policyDir, "--harness", "opencode")
	h.expectErr(`unknown harness "x"`, "harness-config", "--policy", policyDir, "--harness", "x")
	h.expect(1, "harness-config", "--policy", h.dir, "--harness", "vibe")
	h.expect(1, "harness-config", "--bogus")
	h.srv.answers["GET /models"] = "nope"
	h.expectErr("gateway model list", "harness-config", "--policy", policyDir, "--harness", "opencode", "--secrets-dir", secrets)
}
