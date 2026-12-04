package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const sha = "0123456789abcdef0123456789abcdef01234567"

// server is a fake Omnigent: answers keyed by "METHOD path", and every request body it saw.
type server struct {
	answers map[string]string
	seen    []string
}

func (s *server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	key := r.Method + " " + r.URL.Path
	s.seen = append(s.seen, key+" "+string(body))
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
		"GET /v1/agents":              `{"agents":[{"id":"a-ro","name":"fleet-pi-read-only"},{"id":"a-impl","name":"fleet-pi-paid-implement"}]}`,
		"POST /v1/sessions":           `{"id":"s1"}`,
		"POST /v1/sessions/s1/events": ``,
	}}, dir: t.TempDir(), vars: map[string]string{}}
	ts := httptest.NewServer(h.srv)
	t.Cleanup(ts.Close)
	h.url = ts.URL
	h.inv = h.write("inventory.yaml", `server: `+ts.URL+`
hosts:
  - {role: desktop, name: desk, host_id: d1, os: linux, sandbox: linux_bwrap, workspace_root: /w, slots: 1, profiles: [pi-read-only, pi-paid-implement]}
  - {role: laptop, name: lap, host_id: l1, os: darwin, sandbox: darwin_seatbelt, workspace_root: /u, slots: 1, profiles: [pi-read-only, supervisor]}
  - {role: managed, name: k3s, host_id: m1, sandbox: pod, slots: 1, profiles: [pi-free]}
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
	for _, cmd := range []string{"validate", "render", "host-config", "hosts", "plan", "dispatch", "drift"} {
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
	bad := h.write("bad.yaml", "hosts:\n  - {role: desktop, os: linux, sandbox: linux_bwrap, workspace_root: rel, slots: 1}\n")
	h.expectErr("1 findings", "validate", "--policy", policyDir, "--inventory", bad)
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
	for _, name := range []string{"routes.yaml", "profiles.yaml", "placement.yaml"} {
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
	cfg := filepath.Join(out, "bundles", "pi-free", "config.yaml")
	if err := os.WriteFile(cfg, []byte("edited"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.expectErr("bundles/pi-free/config.yaml", "render", "--policy", policyDir, "--out", out, "--check")
	if got, _ := os.ReadFile(cfg); /* #nosec G304 -- a test temp file */ string(got) != "edited" {
		t.Fatal("--check wrote a file")
	}
}

func TestRenderFailsOnAnInvalidPolicyAnUnrenderableOneAndUnwritableOutput(t *testing.T) {
	h := newHarness(t)
	h.expectErr("findings", "render", "--policy", copyPolicy(t, "status: unverified", "status: maybe"))
	h.expectErr("has no host", "render", "--policy", copyPolicy(t, "gateway: https://litellm.jorisjonkers.dev/v1", "gateway: \"%zz\""))
	fileOut := h.write("a-file", "")
	h.expect(1, "render", "--policy", policyDir, "--out", fileOut)
	dirOut := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dirOut, "bundles", "pi-free", "config.yaml"), 0o750); err != nil {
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
	h.expect(0, "plan", "--policy", policyDir, "--inventory", h.inv, "--kind", "heavy", "--profile", "pi-paid-implement")
	if !strings.HasPrefix(h.out.String(), "desktop\tdesk\td1\tfallback=false") {
		t.Fatal(h.out.String())
	}
	h.expect(0, "plan", "--policy", policyDir, "--inventory", h.inv, "--kind", "short", "--profile", "pi-read-only", "--used", "laptop=1")
	if !strings.HasPrefix(h.out.String(), "desktop") || !strings.Contains(h.errOut.String(), "laptop: all 1 slots in use") {
		t.Fatalf("stdout %q stderr %q", h.out.String(), h.errOut.String())
	}
	h.expectErr("no host may take", "plan", "--policy", policyDir, "--inventory", h.inv, "--kind", "portable", "--profile", "pi-free")
	h.expectErr("needs --inventory", "plan", "--policy", policyDir, "--kind", "heavy", "--profile", "pi-free")
	h.expect(1, "plan", "--policy", h.dir, "--inventory", h.inv)
	h.expectErr("--used takes ROLE=N", "plan", "--used", "laptop")
	h.expect(1, "plan", "--used", "laptop=x")
	h.expect(1, "plan", "--used", "laptop=-1")
	noServer := h.write("noserver.yaml", "hosts: []\n")
	h.expectErr("no server", "plan", "--policy", policyDir, "--inventory", noServer, "--kind", "heavy", "--profile", "pi-free")
	delete(h.srv.answers, "GET /v1/hosts")
	h.expectErr("404", "plan", "--policy", policyDir, "--inventory", h.inv, "--kind", "heavy", "--profile", "pi-free")
}

func TestTheUsedFlagPrintsItsCounts(t *testing.T) {
	if got := (usedFlag{"desktop": 2}).String(); got != "map[desktop:2]" {
		t.Fatal(got)
	}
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
	h.expect(0, "dispatch", "--policy", policyDir, "--inventory", h.inv, "--kind", "heavy", "--profile", "pi-paid-implement", "--envelope", envelope(h, false))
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
	h.expect(0, "dispatch", "--dry-run", "--policy", policyDir, "--inventory", h.inv, "--kind", "short", "--profile", "pi-read-only", "--envelope", envelope(h, true))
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
	args := []string{"dispatch", "--dry-run", "--policy", policyDir, "--inventory", h.inv, "--kind", "portable", "--profile", "pi-free", "--envelope", envelope(h, false)}
	h.expectErr("pass --repo-url", args...)
	h.expect(0, append(args, "--repo-url", "https://github.com/o/r.git")...)
	if !strings.Contains(h.out.String(), `"host_type": "managed"`) || !strings.Contains(h.out.String(), `"workspace": "https://github.com/o/r.git"`) {
		t.Fatal(h.out.String())
	}
}

func TestDispatchRefusesWhatItCannotStartSafely(t *testing.T) {
	h := newHarness(t)
	base := []string{"--policy", policyDir, "--inventory", h.inv, "--kind", "heavy"}
	run := func(want string, extra ...string) {
		t.Helper()
		h.expectErr(want, append(append([]string{"dispatch"}, base...), extra...)...)
	}
	run("no such file", "--profile", "pi-paid-implement", "--envelope", filepath.Join(h.dir, "none.json"))
	run("unexpected end of JSON input", "--profile", "pi-paid-implement", "--envelope", h.write("junk.json", "{"))
	run("not a full commit id", "--profile", "pi-paid-implement", "--envelope", h.write("short.json", `{"id":"t","repository":"r","goal":"g","base_commit":"abc","read_only":true}`))
	run("the envelope's read_only is false", "--profile", "pi-read-only", "--envelope", envelope(h, false))
	run("the envelope's read_only is true", "--profile", "pi-paid-implement", "--envelope", envelope(h, true))
	run("unknown profile", "--profile", "ghost", "--envelope", envelope(h, false))
	h.srv.answers["GET /v1/agents"] = `{"agents":[]}`
	run("is not registered", "--profile", "pi-paid-implement", "--envelope", envelope(h, false))
	delete(h.srv.answers, "GET /v1/agents")
	run("GET /v1/agents: 404", "--profile", "pi-paid-implement", "--envelope", envelope(h, false))
}

func TestDispatchReportsASessionWhoseFirstMessageFailed(t *testing.T) {
	h := newHarness(t)
	args := []string{"dispatch", "--policy", policyDir, "--inventory", h.inv, "--kind", "heavy", "--profile", "pi-paid-implement", "--envelope", envelope(h, false)}
	delete(h.srv.answers, "POST /v1/sessions/s1/events")
	h.expectErr("session s1 created, first message not sent", args...)
	delete(h.srv.answers, "POST /v1/sessions")
	h.expectErr("POST /v1/sessions: 404", args...)
}

func TestDriftComparesRegisteredAgentsWithTheBundles(t *testing.T) {
	h := newHarness(t)
	agents := `{"agents":[{"id":"other","name":"someone-else"},{"id":"extra","name":"fleet-retired"}`
	configs := map[string]string{}
	for _, name := range []string{"supervisor", "pi-read-only", "pi-read-web", "pi-paid-implement", "pi-free", "vibe", "opencode-zen-free", "opencode-go", "opencode-go-free"} {
		agents += `,{"id":"` + name + `","name":"fleet-` + name + `"}`
		configs[name] = `{"harness":"pi","model":"vibe-api/mistral-medium"}`
	}
	h.srv.answers["GET /v1/agents"] = agents + "]}"
	for id, cfg := range configs {
		h.srv.answers["GET /v1/agents/"+id+"/config"] = cfg
	}
	h.expectErr("agents drift", "drift", "--policy", policyDir, "--inventory", h.inv)
	out := h.out.String()
	for _, want := range []string{"fleet-retired: registered, but no profile declares it", `fleet-vibe: the server's config does not name "acp:vibe"`} {
		if !strings.Contains(out, want) {
			t.Fatalf("stdout lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "fleet-pi-read-only") || strings.Contains(out, "someone-else") {
		t.Fatalf("drift names a matching or foreign agent:\n%s", out)
	}
	delete(h.srv.answers, "GET /v1/agents/vibe/config")
	h.expectErr("404", "drift", "--policy", policyDir, "--inventory", h.inv)
}

func TestDriftIsCleanWhenEveryBundleIsRegisteredAsDeclared(t *testing.T) {
	h := newHarness(t)
	agents := `{"agents":[`
	for i, name := range []string{"supervisor", "pi-read-only", "pi-read-web", "pi-paid-implement", "pi-free", "vibe", "opencode-zen-free", "opencode-go", "opencode-go-free"} {
		if i > 0 {
			agents += ","
		}
		agents += `{"id":"` + name + `","name":"fleet-` + name + `"}`
		h.srv.answers["GET /v1/agents/"+name+"/config"] = `{"harness":"claude-native","h2":"pi","h4":"acp:vibe","h5":"opencode-native",` +
			`"m":"vibe-api/mistral-medium","m2":"free/glm-5.3-flash","m3":"deepseek-v4.1-flash-free","m4":"glm-5.3-flash","m5":"litellm-vibe-cli/mistral-vibe-cli-with-tools"}`
	}
	h.srv.answers["GET /v1/agents"] = agents + "]}"
	h.expect(0, "drift", "--policy", policyDir, "--inventory", h.inv)
	h.srv.answers["GET /v1/agents"] = `{"agents":[]}`
	h.expectErr("9 agents drift", "drift", "--policy", policyDir, "--inventory", h.inv)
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
