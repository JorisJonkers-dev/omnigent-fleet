// Package policy reads the fleet's declarations (routes, profiles, placement and the machine
// inventory) and checks them against each other. It does no I/O beyond reading the files it is
// pointed at, so every rule is a pure function of the documents.
package policy

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"
)

// Route is one upstream entitlement a worker may spend.
type Route struct {
	ID           string      `yaml:"id"`
	Description  string      `yaml:"description"`
	Harness      string      `yaml:"harness"`
	Entitlement  string      `yaml:"entitlement"`
	Pricing      string      `yaml:"pricing"`
	Path         string      `yaml:"path"`
	Native       *Native     `yaml:"native"`
	Gateway      *Gateway    `yaml:"gateway"`
	Models       []string    `yaml:"models"`
	DefaultModel string      `yaml:"default_model"`
	Candidates   []Candidate `yaml:"candidates"`
	DataScope    string      `yaml:"data_scope"`
	Status       string      `yaml:"status"`
	Legacy       Legacy      `yaml:"legacy"`
}

// Native is a route on the client's own account sign-in.
type Native struct {
	Endpoint string `yaml:"endpoint"`
	// Provider is the client's own provider id, for OpenCode.
	Provider string `yaml:"provider"`
	// Launcher is the command, on the host's launcher directory, that starts the client signed
	// in to this route's account.
	Launcher string `yaml:"launcher"`
}

// Gateway is a route through the estate's model gateway. The gateway holds the upstream
// credential, the model mapping and the account cap. A route names only the model prefix that
// selects its account; every gateway route of a host shares that host's one credential.
type Gateway struct {
	ModelPrefix string `yaml:"model_prefix"`
}

// Candidate is an offering not yet classified by billing evidence.
type Candidate struct {
	ID    string `yaml:"id"`
	Claim string `yaml:"claim"`
}

// Legacy records how the route is selected before the migration, for the rollback path.
type Legacy struct {
	Harness   string `yaml:"harness"`
	Selection string `yaml:"selection"`
}

// Routes is policy/routes.yaml.
type Routes struct {
	Endpoints map[string]string `yaml:"endpoints"`
	// GatewayCredential is the secret-store name of a host's one gateway credential. Each host
	// holds its own value under this name, so a machine is revoked alone.
	GatewayCredential string  `yaml:"gateway_credential"`
	Routes            []Route `yaml:"routes"`
}

// Tools is a profile's capability selection.
type Tools struct {
	InheritNativeProfile bool     `yaml:"inherit_native_profile"`
	Skills               []string `yaml:"skills"`
	MCP                  []string `yaml:"mcp"`
	LSP                  []string `yaml:"lsp"`
}

// Limits stop a job.
type Limits struct {
	MaxTurns   int     `yaml:"max_turns"`
	MaxMinutes int     `yaml:"max_minutes"`
	MaxUSD     float64 `yaml:"max_usd"`
}

// Profile is what a worker may do.
type Profile struct {
	ID          string   `yaml:"id"`
	Description string   `yaml:"description"`
	Routes      []string `yaml:"routes"`
	Access      string   `yaml:"access"`
	Network     string   `yaml:"network"`
	Hosts       []string `yaml:"hosts"`
	Tools       Tools    `yaml:"tools"`
	Limits      Limits   `yaml:"limits"`
	Integration bool     `yaml:"integration"`
}

// Profiles is policy/profiles.yaml.
type Profiles struct {
	Profiles []Profile `yaml:"profiles"`
}

// JobKind is where one kind of job prefers to run, and where it may go instead.
type JobKind struct {
	Prefer   []string `yaml:"prefer"`
	Fallback []string `yaml:"fallback"`
}

// Placement is policy/placement.yaml. Its `rules` are prose for people: each is enforced by
// the placement package, and the text is kept so a reader sees them beside the job kinds.
type Placement struct {
	JobKinds map[string]JobKind  `yaml:"job_kinds"`
	Rules    []map[string]string `yaml:"rules"`
}

// Host is one machine of the inventory.
type Host struct {
	Role          string   `yaml:"role"`
	Name          string   `yaml:"name"`
	HostID        string   `yaml:"host_id"`
	OS            string   `yaml:"os"`
	Sandbox       string   `yaml:"sandbox"`
	WorkspaceRoot string   `yaml:"workspace_root"`
	Slots         int      `yaml:"slots"`
	Profiles      []string `yaml:"profiles"`
	AlwaysOn      bool     `yaml:"always_on"`
	Enabled       *bool    `yaml:"enabled"`
}

// IsEnabled reports whether the host takes jobs; an inventory entry is enabled unless it says not.
func (h Host) IsEnabled() bool {
	return h.Enabled == nil || *h.Enabled
}

// Inventory is the machine inventory.
type Inventory struct {
	Server string `yaml:"server"`
	Hosts  []Host `yaml:"hosts"`
}

// Policy is every declaration of the policy directory.
type Policy struct {
	Routes    Routes
	Profiles  Profiles
	Placement Placement
}

// Route returns the route with the id given.
func (p Policy) Route(id string) (Route, bool) {
	for _, r := range p.Routes.Routes {
		if r.ID == id {
			return r, true
		}
	}
	return Route{}, false
}

// Profile returns the profile with the id given.
func (p Policy) Profile(id string) (Profile, bool) {
	for _, pr := range p.Profiles.Profiles {
		if pr.ID == id {
			return pr, true
		}
	}
	return Profile{}, false
}

// Load reads routes.yaml, profiles.yaml and placement.yaml from dir.
func Load(dir string) (Policy, error) {
	var p Policy
	if err := decodeFile(filepath.Join(dir, "routes.yaml"), &p.Routes); err != nil {
		return Policy{}, err
	}
	if err := decodeFile(filepath.Join(dir, "profiles.yaml"), &p.Profiles); err != nil {
		return Policy{}, err
	}
	if err := decodeFile(filepath.Join(dir, "placement.yaml"), &p.Placement); err != nil {
		return Policy{}, err
	}
	return p, nil
}

// LoadInventory reads a machine inventory.
func LoadInventory(path string) (Inventory, error) {
	var inv Inventory
	if err := decodeFile(path, &inv); err != nil {
		return Inventory{}, err
	}
	return inv, nil
}

// decodeFile decodes one YAML document strictly: an unknown field is an error, so a typo in a
// policy file fails validation instead of silently meaning nothing.
func decodeFile(path string, out any) error {
	data, err := os.ReadFile(path) //nolint:gosec // the path is the operator's own policy file
	if err != nil {
		return err
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(out); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}
