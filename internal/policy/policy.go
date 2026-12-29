// Package policy reads the fleet's declarations (routes, profiles, model chains and the machine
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
	// Accounts are the accounts the launcher spends, in order, for a client that starts on a key
	// (Vibe) rather than on one sign-in of its own.
	Accounts []Account `yaml:"accounts"`
	// ModelIDs are the client's own ids of the models it names differently from the gateway. Every
	// other model has one name on both.
	ModelIDs map[string]string `yaml:"model_ids"`
	// Thinking is how hard a model thinks, by model. Vibe runs a model without one on that model's
	// lowest level.
	Thinking map[string]string `yaml:"thinking"`
}

// Account is one allowance a native client's launcher can start on. The client reaches the
// provider's own endpoint with a plan's key; an account on the gateway is an API allowance, whose
// model prefix selects it there.
type Account struct {
	ID          string `yaml:"id"`
	Endpoint    string `yaml:"endpoint"`
	Credential  string `yaml:"credential"`
	ModelPrefix string `yaml:"model_prefix"`
}

// Gateway is a route through the estate's model gateway. The gateway holds the upstream
// credential, the model mapping and the account cap. A route names the model prefix that selects
// its account. A Pi route uses the host's gateway_credential; an OpenCode route names the
// OpenCode provider the worker's opencode.json declares for it and the key that provider reads.
type Gateway struct {
	ModelPrefix string `yaml:"model_prefix"`
	Provider    string `yaml:"provider"`
	Credential  string `yaml:"credential"`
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

// Profile is what a worker may do.
type Profile struct {
	ID          string   `yaml:"id"`
	Description string   `yaml:"description"`
	Routes      []string `yaml:"routes"`
	Access      string   `yaml:"access"`
	Network     string   `yaml:"network"`
	Tools       Tools    `yaml:"tools"`
	Integration bool     `yaml:"integration"`
	// Role is the worker role a generated profile was made from; empty for a declared profile.
	Role string `yaml:"-"`
}

// Role is one kind of worker job: what it may touch and reach, whatever route runs it.
type Role struct {
	ID          string `yaml:"id"`
	Description string `yaml:"description"`
	Access      string `yaml:"access"`
	Network     string `yaml:"network"`
}

// WorkerHarness is one harness workers run on, with the short id its profiles are named by.
type WorkerHarness struct {
	ID      string `yaml:"id"`
	Harness string `yaml:"harness"`
}

// Profiles is policy/profiles.yaml: the declared profiles, the worker roles that every worker
// harness runs, and the worker harnesses themselves.
type Profiles struct {
	Profiles        []Profile       `yaml:"profiles"`
	Roles           []Role          `yaml:"roles"`
	WorkerHarnesses []WorkerHarness `yaml:"worker_harnesses"`
}

// Family is a line of models, named by a shape rather than a version: the newest id the live
// catalog lists under Vendor that matches one of its Match globs is the model of the family.
type Family struct {
	Vendor string   `yaml:"vendor"`
	Match  []string `yaml:"match"`
}

// Rung is one route a role prefers for a family of models, and the effort to ask for. Effort is
// empty when the harness's own default is wanted.
type Rung struct {
	Route  string `yaml:"route"`
	Family string `yaml:"family"`
	Effort string `yaml:"effort"`
}

// Chains is policy/chains.yaml: the model families, and each role's rungs in preference order.
// No entry names a model id, so a new release of a family needs no policy change.
type Chains struct {
	Families map[string]Family `yaml:"families"`
	Chains   map[string][]Rung `yaml:"chains"`
}

// Expand appends one generated profile per worker harness and role, named `<harness>-<role>`.
// A profile's routes are every route of its harness that is not disabled, in file order, so a
// profile carries no model: the coordinator chooses one, per task.
func (p *Policy) Expand() {
	for _, wh := range p.Profiles.WorkerHarnesses {
		routes := p.harnessRoutes(wh.Harness)
		if len(routes) == 0 {
			continue // validation reports a harness no route uses
		}
		for _, role := range p.Profiles.Roles {
			p.Profiles.Profiles = append(p.Profiles.Profiles, Profile{
				ID:          wh.ID + "-" + role.ID,
				Description: role.Description + " On harness " + wh.ID + ".",
				Routes:      routes,
				Access:      role.Access,
				Network:     role.Network,
				Role:        role.ID,
			})
		}
	}
}

// harnessRoutes returns the id of every route of a harness that is not disabled, in file order.
func (p *Policy) harnessRoutes(harness string) []string {
	var ids []string
	for _, r := range p.Routes.Routes {
		if r.Harness == harness && r.Status != "disabled" {
			ids = append(ids, r.ID)
		}
	}
	return ids
}

// Host is one machine of the inventory.
type Host struct {
	Role          string `yaml:"role"`
	Name          string `yaml:"name"`
	HostID        string `yaml:"host_id"`
	OS            string `yaml:"os"`
	Sandbox       string `yaml:"sandbox"`
	WorkspaceRoot string `yaml:"workspace_root"`
	// ToolsRoot is where mise installs the worker toolchains. Every sandbox the host runs
	// receives it as a read path, so a worker may run the toolchains but write only in its
	// workspace (render.HostConfig).
	ToolsRoot string `yaml:"tools_root"`
	AlwaysOn  bool   `yaml:"always_on"`
	Enabled   *bool  `yaml:"enabled"`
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
	Routes   Routes
	Profiles Profiles
	Chains   Chains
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

// Load reads routes.yaml, profiles.yaml and chains.yaml from dir.
func Load(dir string) (Policy, error) {
	var p Policy
	if err := decodeFile(filepath.Join(dir, "routes.yaml"), &p.Routes); err != nil {
		return Policy{}, err
	}
	if err := decodeFile(filepath.Join(dir, "profiles.yaml"), &p.Profiles); err != nil {
		return Policy{}, err
	}
	if err := decodeFile(filepath.Join(dir, "chains.yaml"), &p.Chains); err != nil {
		return Policy{}, err
	}
	p.Expand()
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
