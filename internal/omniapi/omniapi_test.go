package omniapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// fake records each request and answers from a table keyed by "METHOD path".
type fake struct {
	t        *testing.T
	answers  map[string]string
	requests []string
	bodies   []string
	auth     []string
}

func (f *fake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	key := r.Method + " " + r.URL.EscapedPath()
	body, _ := io.ReadAll(r.Body)
	f.requests = append(f.requests, key)
	f.bodies = append(f.bodies, string(body))
	f.auth = append(f.auth, r.Header.Get("Authorization"))
	answer, ok := f.answers[key]
	if !ok {
		http.Error(w, "no such route", http.StatusNotFound)
		return
	}
	_, _ = io.WriteString(w, answer)
}

func serve(t *testing.T, answers map[string]string) (*Client, *fake) {
	t.Helper()
	f := &fake{t: t, answers: answers}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	return &Client{BaseURL: srv.URL + "/", Token: "tok", HTTP: srv.Client()}, f
}

func TestHostsAreListedWithTheBearerToken(t *testing.T) {
	c, f := serve(t, map[string]string{"GET /v1/hosts": `{"hosts":[{"host_id":"h1","name":"desk","online":true},{"host_id":"h2","name":"lap"}]}`})
	hosts, err := c.Hosts(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(hosts) != 2 || hosts[0].ID != "h1" || !*hosts[0].Online || hosts[1].Online != nil {
		t.Fatalf("hosts = %+v", hosts)
	}
	if f.auth[0] != "Bearer tok" {
		t.Fatalf("auth = %q", f.auth[0])
	}
}

func TestASessionIsCreatedMessagedReadAndInterrupted(t *testing.T) {
	c, f := serve(t, map[string]string{
		"POST /v1/sessions":           `{"id":"s1"}`,
		"POST /v1/sessions/s1/events": ``,
		"GET /v1/sessions/s1":         `{"id":"s1","status":"running","runner_online":true}`,
	})
	ctx := t.Context()
	id, err := c.CreateSession(ctx, SessionRequest{AgentID: "a", Title: "t", HostID: "h1", Workspace: "/w/t"})
	if err != nil || id != "s1" {
		t.Fatalf("id = %q, err = %v", id, err)
	}
	if err := c.SendMessage(ctx, id, "hello"); err != nil {
		t.Fatal(err)
	}
	if err := c.Interrupt(ctx, id); err != nil {
		t.Fatal(err)
	}
	s, err := c.Session(ctx, id)
	if err != nil || s.Status != "running" || !s.RunnerOnline {
		t.Fatalf("session = %+v, err = %v", s, err)
	}
	var created map[string]any
	_ = json.Unmarshal([]byte(f.bodies[0]), &created)
	if created["host_id"] != "h1" || created["workspace"] != "/w/t" || created["host_type"] != nil {
		t.Fatalf("create body = %s", f.bodies[0])
	}
	if !strings.Contains(f.bodies[1], `"input_text"`) || !strings.Contains(f.bodies[1], "hello") {
		t.Fatalf("message body = %s", f.bodies[1])
	}
	if f.bodies[2] != `{"type":"interrupt"}` {
		t.Fatalf("interrupt body = %s", f.bodies[2])
	}
}

func TestAgentsAndTheirConfigAreRead(t *testing.T) {
	c, f := serve(t, map[string]string{
		"GET /v1/agents":            `{"data":[{"id":"ag1","name":"fleet-x"}]}`,
		"GET /v1/agents/ag1/config": `{"harness":"pi"}`,
	})
	agents, err := c.Agents(t.Context())
	if err != nil || len(agents) != 1 || agents[0].Name != "fleet-x" {
		t.Fatalf("agents = %+v, err = %v", agents, err)
	}
	cfg, err := c.AgentConfig(t.Context(), "ag1")
	if err != nil || string(cfg) != `{"harness":"pi"}` {
		t.Fatalf("config = %s, err = %v", cfg, err)
	}
	c.Token = ""
	_, _ = c.Agents(t.Context())
	if f.auth[len(f.auth)-1] != "" {
		t.Fatal("a token was sent when none is set")
	}
}

func TestAnErrorStatusCarriesTheResponse(t *testing.T) {
	c, _ := serve(t, map[string]string{})
	_, err := c.Hosts(t.Context())
	var se *StatusError
	if !errors.As(err, &se) || se.Code != http.StatusNotFound || !strings.Contains(se.Error(), "GET /v1/hosts: 404 no such route") {
		t.Fatalf("err = %v", err)
	}
}

func TestTransportAndDecodeFailuresAreReturned(t *testing.T) {
	c, _ := serve(t, map[string]string{"GET /v1/hosts": `not json`})
	if _, err := c.Hosts(t.Context()); err == nil {
		t.Error("no error for a body that is not JSON")
	}
	bad := &Client{BaseURL: "http://127.0.0.1:1", HTTP: http.DefaultClient}
	if _, err := bad.Hosts(t.Context()); err == nil {
		t.Error("no error when nothing listens")
	}
	worse := &Client{BaseURL: "http://bad\x7f", HTTP: http.DefaultClient}
	if _, err := worse.Hosts(t.Context()); err == nil {
		t.Error("no error for a URL that cannot be built")
	}
	if _, err := c.CreateSession(t.Context(), SessionRequest{}); err == nil {
		t.Error("no error for a route the server does not answer")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := c.Hosts(ctx); err == nil {
		t.Error("no error for a cancelled context")
	}
}

func TestAnUnmarshalableRequestIsRefusedBeforeSending(t *testing.T) {
	c, f := serve(t, map[string]string{})
	if err := c.do(t.Context(), http.MethodPost, "/x", func() {}, nil); err == nil {
		t.Fatal("no error for a body JSON cannot encode")
	}
	if len(f.requests) != 0 {
		t.Fatal("the request was sent")
	}
}

// failingBody is a response body whose read fails.
type failingBody struct{}

func (failingBody) Read([]byte) (int, error) { return 0, errors.New("read failed") }
func (failingBody) Close() error             { return nil }

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestAResponseBodyThatCannotBeReadIsAnError(t *testing.T) {
	c := &Client{BaseURL: "http://x", HTTP: &http.Client{Transport: roundTrip(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: failingBody{}}, nil
	})}}
	if _, err := c.Hosts(t.Context()); err == nil || !strings.Contains(err.Error(), "read failed") {
		t.Fatalf("err = %v", err)
	}
}

func TestAnEmptySuccessfulAnswerDecodesToNothing(t *testing.T) {
	c, _ := serve(t, map[string]string{"GET /v1/agents": ``})
	agents, err := c.Agents(t.Context())
	if err != nil || agents != nil {
		t.Fatalf("agents = %v, err = %v", agents, err)
	}
}

// pager answers GET /v1/agents?scope=user page by page, keyed by the after cursor.
type pager struct {
	pages map[string]string
	seen  []string
}

func (p *pager) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	p.seen = append(p.seen, r.URL.RawQuery)
	if r.URL.Query().Get("scope") != "user" {
		http.Error(w, "wrong scope", http.StatusBadRequest)
		return
	}
	answer, ok := p.pages[r.URL.Query().Get("after")]
	if !ok {
		http.Error(w, "no such page", http.StatusNotFound)
		return
	}
	_, _ = io.WriteString(w, answer)
}

func TestAgentsReadsTheCallersAgentsPageByPage(t *testing.T) {
	p := &pager{pages: map[string]string{
		"":   `{"data":[{"id":"a1","name":"fleet-a"}],"has_more":true,"last_id":"a1"}`,
		"a1": `{"data":[{"id":"a2","name":"fleet-b"}],"has_more":true,"last_id":"a1"}`,
	}}
	srv := httptest.NewServer(p)
	t.Cleanup(srv.Close)
	c := &Client{BaseURL: srv.URL, HTTP: srv.Client()}
	// The second page repeats its cursor, which ends the walk rather than looping.
	agents, err := c.Agents(t.Context())
	if err != nil || len(agents) != 2 || agents[1].Name != "fleet-b" || len(p.seen) != 2 {
		t.Fatalf("agents = %+v, err = %v, queries = %v", agents, err, p.seen)
	}
	p.pages["a1"] = `{"data":[],"has_more":true}`
	if agents, err := c.Agents(t.Context()); err != nil || len(agents) != 1 {
		t.Fatalf("a page without a cursor ends the walk: agents = %+v, err = %v", agents, err)
	}
	delete(p.pages, "a1")
	if _, err := c.Agents(t.Context()); err == nil {
		t.Fatal("a failed page is an error")
	}
}

func TestAHostsStatusSaysWhetherItIsOnline(t *testing.T) {
	c, _ := serve(t, map[string]string{"GET /v1/hosts": `{"hosts":[{"host_id":"h1","status":"online"},{"host_id":"h2","status":"offline"},{"host_id":"h3","status":"offline","online":true}]}`})
	hosts, err := c.Hosts(t.Context())
	if err != nil || !*hosts[0].Online || *hosts[1].Online || !*hosts[2].Online {
		t.Fatalf("hosts = %+v, err = %v", hosts, err)
	}
}
