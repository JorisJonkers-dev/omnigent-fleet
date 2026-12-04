package placement

import (
	"errors"
	"strings"
	"testing"

	"github.com/JorisJonkers-dev/omnigent-fleet/internal/policy"
)

func fixture() (policy.Policy, policy.Inventory, State) {
	off := false
	p := policy.Policy{
		Routes: policy.Routes{Routes: []policy.Route{
			{ID: "paid", DataScope: "any"},
			{ID: "free", DataScope: "public"},
		}},
		Profiles: policy.Profiles{Profiles: []policy.Profile{
			{ID: "impl", Routes: []string{"paid"}, Hosts: []string{"desktop", "laptop", "managed"}},
			{ID: "cheap", Routes: []string{"free"}, Hosts: []string{"desktop"}},
		}},
		Placement: policy.Placement{JobKinds: map[string]policy.JobKind{
			"heavy": {Prefer: []string{"desktop"}, Fallback: []string{"laptop", "managed"}},
		}},
	}
	inv := policy.Inventory{Hosts: []policy.Host{
		{Role: "desktop", HostID: "d1", Slots: 2, Profiles: []string{"impl", "cheap"}},
		{Role: "laptop", HostID: "l1", Slots: 1, Profiles: []string{"impl"}},
		{Role: "managed", HostID: "m1", Slots: 1, Profiles: []string{"impl"}, Enabled: &off},
	}}
	s := State{Online: map[string]bool{"d1": true, "l1": true}, Used: map[string]int{}}
	return p, inv, s
}

func TestAJobGoesToItsPreferredHostWhenThatHostCanTakeIt(t *testing.T) {
	p, inv, s := fixture()
	d, err := Decide(p, inv, s, Request{Kind: "heavy", Profile: "impl"})
	if err != nil || d.Host.Role != "desktop" || d.Fallback {
		t.Fatalf("decision = %+v, err = %v", d, err)
	}
}

func TestEachReasonAHostIsPassedOverIsRecorded(t *testing.T) {
	cases := []struct {
		name   string
		change func(*policy.Policy, *policy.Inventory, *State)
		want   string
	}{
		{"offline", func(_ *policy.Policy, _ *policy.Inventory, s *State) { s.Online["d1"] = false }, "desktop: offline"},
		{"slots used", func(_ *policy.Policy, _ *policy.Inventory, s *State) { s.Used["desktop"] = 2 }, "all 2 slots in use"},
		{"not registered", func(_ *policy.Policy, inv *policy.Inventory, _ *State) { inv.Hosts[0].HostID = "" }, "not registered"},
		{"profile not installed", func(_ *policy.Policy, inv *policy.Inventory, _ *State) { inv.Hosts[0].Profiles = nil }, "does not install"},
		{"not in the inventory", func(_ *policy.Policy, inv *policy.Inventory, _ *State) { inv.Hosts = inv.Hosts[1:] }, "not in the inventory"},
		{"profile not for the role", func(p *policy.Policy, _ *policy.Inventory, _ *State) {
			p.Profiles.Profiles[0].Hosts = []string{"laptop"}
		}, "does not run here"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p, inv, s := fixture()
			tc.change(&p, &inv, &s)
			d, err := Decide(p, inv, s, Request{Kind: "heavy", Profile: "impl"})
			if err != nil || d.Host.Role != "laptop" || !d.Fallback {
				t.Fatalf("decision = %+v, err = %v", d, err)
			}
			if !strings.Contains(strings.Join(d.Reasons, "\n"), tc.want) {
				t.Fatalf("reasons %v lack %q", d.Reasons, tc.want)
			}
		})
	}
}

func TestADisabledFallbackIsSkippedAndNoHostIsAnError(t *testing.T) {
	p, inv, s := fixture()
	s.Online = map[string]bool{}
	d, err := Decide(p, inv, s, Request{Kind: "heavy", Profile: "impl"})
	if !errors.Is(err, ErrNoHost) {
		t.Fatalf("err = %v", err)
	}
	if !strings.Contains(strings.Join(d.Reasons, "\n"), "managed: disabled") {
		t.Fatalf("reasons = %v", d.Reasons)
	}
}

func TestNoFallbackRefusesInsteadOfFallingBack(t *testing.T) {
	p, inv, s := fixture()
	s.Online["d1"] = false
	_, err := Decide(p, inv, s, Request{Kind: "heavy", Profile: "impl", NoFallback: true})
	if !errors.Is(err, ErrNoHost) {
		t.Fatalf("err = %v", err)
	}
}

func TestAPrivateRepositoryNeverGetsAPublicOnlyProfile(t *testing.T) {
	p, inv, s := fixture()
	if _, err := Decide(p, inv, s, Request{Kind: "heavy", Profile: "cheap", Private: true}); err == nil {
		t.Fatal("a private job got a free profile")
	}
	if d, err := Decide(p, inv, s, Request{Kind: "heavy", Profile: "impl", Private: true}); err != nil || d.Host.Role != "desktop" {
		t.Fatalf("decision = %+v, err = %v", d, err)
	}
}

func TestAnUnknownKindOrProfileIsRefused(t *testing.T) {
	p, inv, s := fixture()
	if _, err := Decide(p, inv, s, Request{Kind: "tiny", Profile: "impl"}); err == nil {
		t.Error("no error for an unknown kind")
	}
	if _, err := Decide(p, inv, s, Request{Kind: "heavy", Profile: "ghost"}); err == nil {
		t.Error("no error for an unknown profile")
	}
}
