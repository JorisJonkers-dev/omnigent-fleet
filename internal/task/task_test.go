package task

import (
	"slices"
	"strings"
	"testing"
)

const sha = "0123456789abcdef0123456789abcdef01234567"

func good() Envelope {
	return Envelope{
		ID: "t1", Repository: "o/r", BaseCommit: sha, Branch: "b", Goal: "do it",
		Paths: []string{"src/a.go", "docs"}, Checks: []string{"task test"}, MaxTurns: 5, MaxMinutes: 9,
	}
}

func TestAWellFormedEnvelopeIsAccepted(t *testing.T) {
	if err := good().Validate(); err != nil {
		t.Fatal(err)
	}
	ro := Envelope{ID: "t", Repository: "r", BaseCommit: sha, Goal: "g", ReadOnly: true}
	if err := ro.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestEachDefectOfAnEnvelopeIsReported(t *testing.T) {
	cases := []struct {
		name   string
		change func(*Envelope)
		want   string
	}{
		{"no id", func(e *Envelope) { e.ID = "" }, "names its id"},
		{"no repository", func(e *Envelope) { e.Repository = "" }, "names its id"},
		{"no goal", func(e *Envelope) { e.Goal = "" }, "names its id"},
		{"a short commit", func(e *Envelope) { e.BaseCommit = "abc123" }, "not a full commit id"},
		{"a writing job without paths", func(e *Envelope) { e.Paths = nil }, "names the paths"},
		{"an absolute path", func(e *Envelope) { e.Paths = []string{"/etc"} }, "not a clean path"},
		{"an unclean path", func(e *Envelope) { e.Paths = []string{"a/../b"} }, "not a clean path"},
		{"a path outside", func(e *Envelope) { e.Paths = []string{"../x"} }, "not a clean path"},
		{"a writing job without checks", func(e *Envelope) { e.Checks = nil }, "names the checks"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := good()
			tc.change(&e)
			if err := e.Validate(); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestTheMessageCarriesEveryFieldAWorkerNeeds(t *testing.T) {
	m := good().Message()
	for _, want := range []string{"Task t1", "Base commit: " + sha, "Branch: b", "- src/a.go", "- `task test`", "Stop after 5 turns or 9 minutes"} {
		if !strings.Contains(m, want) {
			t.Errorf("message lacks %q:\n%s", want, m)
		}
	}
	ro := Envelope{ID: "t", Repository: "r", BaseCommit: sha, Goal: "g", ReadOnly: true}.Message()
	if !strings.Contains(ro, "Read only") || strings.Contains(ro, "Branch:") || strings.Contains(ro, "Paths:") || strings.Contains(ro, "Stop after") {
		t.Errorf("read-only message:\n%s", ro)
	}
}

func TestOnlyPathsOutsideTheEnvelopeAreReported(t *testing.T) {
	got := good().OutsidePaths([]string{"src/a.go", "docs/x.md", "src/b.go", "docsextra"})
	if !slices.Equal(got, []string{"src/b.go", "docsextra"}) {
		t.Fatalf("outside = %v", got)
	}
}

func TestAJobStopsOnlyOnTheLimitsItSets(t *testing.T) {
	base := Envelope{ID: "t", Repository: "r", BaseCommit: sha, Goal: "g", ReadOnly: true}
	turns, minutes := base, base
	turns.MaxTurns = 7
	minutes.MaxMinutes = 3
	if m := turns.Message(); !strings.Contains(m, "Stop after 7 turns.") {
		t.Errorf("turns only:\n%s", m)
	}
	if m := minutes.Message(); !strings.Contains(m, "Stop after 3 minutes.") {
		t.Errorf("minutes only:\n%s", m)
	}
}
