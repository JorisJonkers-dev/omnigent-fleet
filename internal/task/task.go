// Package task is the envelope every delegated job carries: what to do, on which exact input,
// what it may touch, how acceptance is decided and when to stop. The worker reads it as its first
// message, and the coordinator checks the returned patch against it.
package task

import (
	"errors"
	"fmt"
	"path"
	"regexp"
	"strings"
)

var commit = regexp.MustCompile(`^[0-9a-f]{40}$`)

// Envelope is one job.
type Envelope struct {
	ID         string   `json:"id"`
	Repository string   `json:"repository"`
	BaseCommit string   `json:"base_commit"`
	Branch     string   `json:"branch"`
	Goal       string   `json:"goal"`
	Paths      []string `json:"paths"`
	ReadOnly   bool     `json:"read_only"`
	Checks     []string `json:"checks"`
	// MaxTurns and MaxMinutes are optional: a job without them runs until it finishes.
	MaxTurns   int `json:"max_turns,omitempty"`
	MaxMinutes int `json:"max_minutes,omitempty"`
}

// Validate refuses an envelope a worker could not act on safely.
func (e Envelope) Validate() error {
	var errs []error
	if e.ID == "" || e.Repository == "" || e.Goal == "" {
		errs = append(errs, errors.New("an envelope names its id, repository and goal"))
	}
	if !commit.MatchString(e.BaseCommit) {
		errs = append(errs, fmt.Errorf("base commit %q is not a full commit id", e.BaseCommit))
	}
	if !e.ReadOnly && len(e.Paths) == 0 {
		errs = append(errs, errors.New("a writing job names the paths it may change"))
	}
	for _, p := range e.Paths {
		if path.IsAbs(p) || p != path.Clean(p) || strings.HasPrefix(p, "..") {
			errs = append(errs, fmt.Errorf("path %q is not a clean path inside the repository", p))
		}
	}
	if !e.ReadOnly && len(e.Checks) == 0 {
		errs = append(errs, errors.New("a writing job names the checks that accept it"))
	}
	return errors.Join(errs...)
}

// Message is the envelope as the worker's first message.
func (e Envelope) Message() string {
	var b strings.Builder
	fmt.Fprintf(&b, "Task %s\n\nRepository: %s\nBase commit: %s\n", e.ID, e.Repository, e.BaseCommit)
	if e.Branch != "" {
		fmt.Fprintf(&b, "Branch: %s\n", e.Branch)
	}
	fmt.Fprintf(&b, "\nGoal:\n%s\n\n", e.Goal)
	if e.ReadOnly {
		b.WriteString("Read only: change nothing.\n")
	}
	if len(e.Paths) > 0 {
		b.WriteString("Paths:\n")
		for _, p := range e.Paths {
			fmt.Fprintf(&b, "- %s\n", p)
		}
	}
	if len(e.Checks) > 0 {
		b.WriteString("Acceptance checks:\n")
		for _, c := range e.Checks {
			fmt.Fprintf(&b, "- `%s`\n", c)
		}
	}
	if e.MaxTurns > 0 || e.MaxMinutes > 0 {
		fmt.Fprintf(&b, "Stop after %s.\n", stopAfter(e.MaxTurns, e.MaxMinutes))
	}
	return b.String()
}

// OutsidePaths returns the changed paths a writing job was not allowed to touch. A changed path
// is allowed when it is one of the envelope's paths or lies under one of them.
func (e Envelope) OutsidePaths(changed []string) []string {
	var out []string
	for _, c := range changed {
		allowed := false
		for _, p := range e.Paths {
			if c == p || strings.HasPrefix(c, strings.TrimSuffix(p, "/")+"/") {
				allowed = true
				break
			}
		}
		if !allowed {
			out = append(out, c)
		}
	}
	return out
}

// stopAfter words the limits a job set, leaving out the one it did not.
func stopAfter(turns, minutes int) string {
	switch {
	case turns > 0 && minutes > 0:
		return fmt.Sprintf("%d turns or %d minutes", turns, minutes)
	case turns > 0:
		return fmt.Sprintf("%d turns", turns)
	default:
		return fmt.Sprintf("%d minutes", minutes)
	}
}
