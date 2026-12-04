package catalog

import (
	"slices"
	"strings"
	"testing"

	"github.com/JorisJonkers-dev/omnigent-fleet/internal/policy"
)

const dev = `{"opencode":{"models":{
  "ok-free":{"tool_call":true},
  "old-free":{"tool_call":true,"status":"deprecated"},
  "chat-free":{"tool_call":false}}}}`

func fleet() policy.Policy {
	return policy.Policy{Routes: policy.Routes{Routes: []policy.Route{
		{ID: "zen", Status: "unverified", Native: &policy.Native{Provider: "opencode"}, Models: []string{"ok-free", "old-free", "chat-free", "gone-free"}},
		{ID: "pi", Status: "enabled", Gateway: &policy.Gateway{ModelPrefix: "free/"}, Models: []string{"a", "b"}},
		{ID: "vibe", Status: "unverified", Native: &policy.Native{Launcher: "vibe-acp"}, Models: []string{"x"}},
		{ID: "coordinator", Status: "unverified", Native: &policy.Native{Launcher: "claude"}},
		{ID: "off", Status: "disabled", Native: &policy.Native{Provider: "opencode"}, Models: []string{"gone"}},
	}}}
}

func TestEachModelACatalogDoesNotVouchForIsAProblem(t *testing.T) {
	problems, skipped, err := Check(fleet(), []byte(dev), []byte(`{"data":[{"id":"free/a"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, p := range problems {
		got = append(got, p.String())
	}
	want := []string{
		"zen: old-free: models.dev marks it deprecated",
		"zen: chat-free: models.dev says it has no tool calls",
		"zen: gone-free: models.dev does not list it under opencode",
		"pi: free/b: the gateway does not list it",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("problems:\n%s", strings.Join(got, "\n"))
	}
	if !slices.Equal(skipped, []string{"vibe"}) {
		t.Fatalf("skipped = %v", skipped)
	}
}

func TestWithoutAGatewayListTheGatewayRoutesAreSkipped(t *testing.T) {
	_, skipped, err := Check(fleet(), []byte(dev), nil)
	if err != nil || !slices.Equal(skipped, []string{"pi", "vibe"}) {
		t.Fatalf("skipped = %v, err = %v", skipped, err)
	}
}

func TestAMalformedCatalogIsAnError(t *testing.T) {
	if _, _, err := Check(fleet(), []byte("nope"), nil); err == nil || !strings.Contains(err.Error(), "models.dev") {
		t.Fatalf("err = %v", err)
	}
	if _, _, err := Check(fleet(), []byte(dev), []byte("nope")); err == nil || !strings.Contains(err.Error(), "gateway") {
		t.Fatalf("err = %v", err)
	}
}

func TestProvidersIsTheUsableIdsOfEachProvider(t *testing.T) {
	got, err := Providers([]byte(dev))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got["opencode"], []string{"ok-free"}) {
		t.Fatalf("opencode = %v, want only the usable id", got["opencode"])
	}
	if ids, ok := got["unlisted"]; ok || ids != nil {
		t.Fatalf("a provider models.dev does not list has %v", ids)
	}
	if _, err := Providers([]byte("nope")); err == nil || !strings.Contains(err.Error(), "models.dev") {
		t.Fatalf("err = %v", err)
	}
}

func TestGatewayIDsReadsAListAndPassesOnNone(t *testing.T) {
	ids, err := GatewayIDs([]byte(`{"data":[{"id":"free/a"}]}`))
	if err != nil || !slices.Equal(ids, []string{"free/a"}) {
		t.Fatalf("ids = %v, err = %v", ids, err)
	}
	if ids, err := GatewayIDs(nil); err != nil || ids != nil {
		t.Fatalf("a nil list gave %v, %v", ids, err)
	}
	if _, err := GatewayIDs([]byte("nope")); err == nil || !strings.Contains(err.Error(), "gateway") {
		t.Fatalf("err = %v", err)
	}
}
