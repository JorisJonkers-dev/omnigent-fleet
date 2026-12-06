// Package resolve chooses the model of one delegation from the live catalogs. A role's chain names
// routes and model families, never model ids, so a provider's new release is picked up without a
// policy change; the data rules and the reviewer's independence are enforced here, in code, and
// every rung that is skipped is reported with its reason.
package resolve

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/JorisJonkers-dev/omnigent-fleet/internal/catalog"
	"github.com/JorisJonkers-dev/omnigent-fleet/internal/policy"
)

// CritiqueRole is the one role that must not share a vendor with the work it reviews: a reviewer
// that agrees by construction is no second opinion.
const CritiqueRole = "critique"

// None is the --writer-vendor value that names no vendor to steer clear of: work the coordinator
// wrote itself, or work several vendors contributed to.
const None = "none"

// Input is one delegation: which role runs, and what is known about the data and the writer.
type Input struct {
	// Role is the worker role whose chain decides.
	Role string
	// Private is true when the repository is private.
	Private bool
	// Unknown is true when the repository's visibility is not known.
	Unknown bool
	// WriterVendor is the vendor that wrote the work a critique reviews. A reviewer must not
	// agree with a model of the same vendor by construction.
	WriterVendor string
	// Route, when set, takes only the chain's rungs on that route: the coordinator asks for one
	// outright, such as the free pool on Pi.
	Route string
	// Harness, when set, takes only the chain's rungs whose worker runs on that harness, by its
	// short id (pi, opencode or vibe): every role runs on every worker harness.
	Harness string
}

// Catalogs are the live model lists, either of which may be nil when it was not fetched.
type Catalogs struct {
	// ModelsDev is models.dev's api.json.
	ModelsDev []byte
	// Gateway is the gateway's GET /v1/models answer.
	Gateway []byte
}

// Choice is the model one delegation runs, and every rung it skipped before that one.
type Choice struct {
	Route   string   `json:"route"`
	Harness string   `json:"harness"`
	Profile string   `json:"profile"`
	Model   string   `json:"model"`
	Vendor  string   `json:"vendor"`
	Effort  string   `json:"effort,omitempty"`
	Skipped []string `json:"skipped,omitempty"`
}

// Resolve walks the role's chain in preference order and returns the first rung it can take. A
// rung is skipped, with its reason, when it may not serve this work or has no model to offer.
func Resolve(p policy.Policy, in Input, cat Catalogs) (Choice, error) {
	if in.Role == CritiqueRole && in.WriterVendor == "" {
		return Choice{}, errors.New("critique needs the writer's vendor")
	}
	rungs, ok := p.Chains.Chains[in.Role]
	if !ok {
		return Choice{}, fmt.Errorf("no chain for role %q", in.Role)
	}
	if _, ok := p.Route(in.Route); in.Route != "" && !ok {
		return Choice{}, fmt.Errorf("no route %q", in.Route)
	}
	if _, ok := harnessByID(p, in.Harness); in.Harness != "" && !ok {
		return Choice{}, fmt.Errorf("no worker harness %q", in.Harness)
	}
	lists, err := read(cat)
	if err != nil {
		return Choice{}, err
	}
	var skipped []string
	for _, rung := range rungs {
		if why := unasked(p, in, rung); why != "" {
			skipped = append(skipped, rung.Route+": "+why)
			continue
		}
		choice, why, err := try(p, in, lists, rung)
		if err != nil {
			return Choice{}, err
		}
		if why == "" {
			choice.Skipped = skipped
			return choice, nil
		}
		skipped = append(skipped, rung.Route+": "+why)
	}
	return Choice{}, fmt.Errorf("no rung of the %s chain is usable: %s", in.Role, strings.Join(skipped, "; "))
}

// try is what one rung offers, or why it is skipped. An error is a policy the code cannot walk:
// validation reports those before a delegation reaches here.
func try(p policy.Policy, in Input, lists catalogs, rung policy.Rung) (Choice, string, error) {
	r, ok := p.Route(rung.Route)
	if !ok {
		return Choice{}, "", fmt.Errorf("chain names route %q, which the policy does not declare", rung.Route)
	}
	family, ok := p.Chains.Families[rung.Family]
	if !ok {
		return Choice{}, "", fmt.Errorf("chain names family %q, which the policy does not declare", rung.Family)
	}
	if why := refusal(r, family, in); why != "" {
		return Choice{}, why, nil
	}
	ids, ok := lists.ids(r)
	if !ok {
		return Choice{}, "no catalog for route", nil
	}
	id := newest(matching(priced(r, ids), family.Match))
	if id == "" {
		return Choice{}, "no model of family " + rung.Family, nil
	}
	harness, ok := harnessID(p, r.Harness)
	if !ok {
		return Choice{}, "no worker harness runs " + r.Harness, nil
	}
	return Choice{
		Route:   r.ID,
		Harness: harness,
		Profile: harness + "-" + in.Role,
		Model:   modelID(r, id),
		Vendor:  family.Vendor,
		Effort:  rung.Effort,
	}, "", nil
}

// unasked is why a rung is not the one the coordinator asked for, or "" when it is.
func unasked(p policy.Policy, in Input, rung policy.Rung) string {
	if in.Route != "" && rung.Route != in.Route {
		return "not route " + in.Route
	}
	if in.Harness == "" {
		return ""
	}
	r, _ := p.Route(rung.Route) // try reports a rung on an undeclared route
	if h, _ := harnessID(p, r.Harness); h != in.Harness {
		return "not harness " + in.Harness
	}
	return ""
}

// harnessByID is the harness a worker harness id runs, and whether the fleet declares it.
func harnessByID(p policy.Policy, id string) (string, bool) {
	for _, wh := range p.Profiles.WorkerHarnesses {
		if wh.ID == id {
			return wh.Harness, true
		}
	}
	return "", false
}

// refusal is why a rung may not run this work at all: the data rules and the reviewer's
// independence come before what a catalog offers.
func refusal(r policy.Route, family policy.Family, in Input) string {
	if r.Status == "disabled" {
		return "route is disabled"
	}
	if why := scope(r, in); why != "" {
		return why
	}
	// A vendor's spelling is the family's; the operator's may be any case.
	if strings.EqualFold(family.Vendor, in.WriterVendor) {
		return "same vendor as the writer"
	}
	return ""
}

// scope refuses a public route for work that may not go public. An unknown visibility is treated
// as private, because a provider that may keep prompts must not see a repository nobody vouched
// for.
func scope(r policy.Route, in Input) string {
	if r.DataScope != "public" {
		return ""
	}
	switch {
	case in.Private:
		return "public route for a private repository"
	case in.Unknown:
		return "visibility unknown"
	}
	return ""
}

// harnessID is the short id a worker harness is named by, and whether the fleet runs it.
func harnessID(p policy.Policy, harness string) (string, bool) {
	for _, wh := range p.Profiles.WorkerHarnesses {
		if wh.Harness == harness {
			return wh.ID, true
		}
	}
	return "", false
}

// priced keeps the ids a route may bill, so a rung offers only the offerings its pricing allows.
func priced(r policy.Route, ids []string) []string {
	var out []string
	for _, id := range ids {
		if MayRun(r, id) {
			out = append(out, id)
		}
	}
	return out
}

// MayRun reports whether a route may run a model id under its own pricing: a free route only its
// `-free` offerings, and any other route none of them, so a paid route never runs a free offering
// whose billing is unverified. A gateway route names no provider offering, so its pricing decides
// nothing here.
func MayRun(r policy.Route, id string) bool {
	if r.Native == nil {
		return true
	}
	return strings.HasSuffix(id, "-free") == (r.Pricing == "free")
}

// modelID is how a harness names the chosen model: a gateway route's prefix and the id, or a
// native route's provider and the id.
func modelID(r policy.Route, id string) string {
	if r.Gateway != nil && r.Gateway.Provider != "" {
		return r.Gateway.Provider + "/" + id
	}
	if r.Gateway != nil {
		return r.Gateway.ModelPrefix + id
	}
	if r.Native.Provider == "" {
		for _, m := range r.Models {
			if m[strings.LastIndex(m, "/")+1:] == id {
				return m
			}
		}
	}
	return r.Native.Provider + "/" + id
}

// familyNames are the policy's family names in order, so a lookup that takes the first match does
// not depend on the map's iteration order.
func familyNames(p policy.Policy) []string {
	return slices.Sorted(maps.Keys(p.Chains.Families))
}

// VendorOf is the vendor that makes a model id a route serves: the first family in the policy
// whose glob matches the id. A model no family matches has no known vendor.
func VendorOf(p policy.Policy, id string) (string, bool) {
	for _, name := range familyNames(p) {
		family := p.Chains.Families[name]
		if slices.ContainsFunc(family.Match, func(glob string) bool { return matches(glob, id) }) {
			return family.Vendor, true
		}
	}
	return "", false
}

// Vendors lists the vendors the policy's families declare, in family name order and without
// repeats.
func Vendors(p policy.Policy) []string {
	var out []string
	for _, name := range familyNames(p) {
		vendor := p.Chains.Families[name].Vendor
		if vendor != "" && !slices.Contains(out, vendor) {
			out = append(out, vendor)
		}
	}
	return out
}

// Coordinator is the vendor of the coordinator's own work. No family runs it, so a critique of
// that work may take any rung; naming it keeps a typo from passing as a vendor.
const Coordinator = "anthropic"

// ParseWriterVendor reads a --writer-vendor value: empty when the flag was not given, None for work
// with no vendor to steer clear of, Coordinator for the coordinator's own work, or one of the
// vendors the policy's families declare, in its declared spelling. Any other value is an error
// naming the vendors it may be.
func ParseWriterVendor(p policy.Policy, given string) (string, error) {
	if given == "" {
		return "", nil
	}
	vendors := append([]string{None, Coordinator}, Vendors(p)...)
	for _, vendor := range vendors {
		if strings.EqualFold(vendor, given) {
			return vendor, nil
		}
	}
	return "", fmt.Errorf("--writer-vendor %q is not one of %s", given, strings.Join(vendors, ", "))
}

// catalogs are the live lists, read once: the usable model ids of each provider, and the
// gateway's ids with their prefix still on. A nil field covers no route.
type catalogs struct {
	providers map[string][]string
	gateway   []string
}

// read parses the catalogs given; a nil one is left out, so no id from it can be chosen.
func read(cat Catalogs) (catalogs, error) {
	var out catalogs
	if cat.ModelsDev != nil {
		providers, err := catalog.Providers(cat.ModelsDev)
		if err != nil {
			return catalogs{}, err
		}
		out.providers = providers
	}
	if cat.Gateway != nil {
		gateway, err := catalog.GatewayIDs(cat.Gateway)
		if err != nil {
			return catalogs{}, err
		}
		out.gateway = gateway
	}
	return out, nil
}

// ids is the model ids a route's catalog lists, with the gateway prefix stripped, and whether a
// catalog covers the route at all.
func (c catalogs) ids(r policy.Route) ([]string, bool) {
	switch {
	case r.Gateway != nil && c.gateway != nil:
		return strip(c.gateway, r.Gateway.ModelPrefix), true
	case r.Native != nil && r.Native.Provider != "" && c.providers != nil:
		return c.providers[r.Native.Provider], true
	case r.Native != nil && r.Native.Provider == "" && len(r.Models) > 0:
		// A client with its own provider and no public catalog (Vibe over ACP): the models the
		// route declares, by the name after the client's provider.
		var out []string
		for _, m := range r.Models {
			out = append(out, m[strings.LastIndex(m, "/")+1:])
		}
		return out, true
	}
	return nil, false
}

// strip drops the model prefix from every gateway id that carries it: the prefix selects the
// route's account, and the model is what follows.
func strip(ids []string, prefix string) []string {
	var out []string
	for _, id := range ids {
		if after, ok := strings.CutPrefix(id, prefix); ok {
			out = append(out, after)
		}
	}
	return out
}

// matching is the ids that match one of a family's globs.
func matching(ids, globs []string) []string {
	var out []string
	for _, id := range ids {
		if slices.ContainsFunc(globs, func(glob string) bool { return matches(glob, id) }) {
			out = append(out, id)
		}
	}
	return out
}

// matches reports whether one glob matches a whole id. A pattern that is not a glob matches
// nothing rather than everything.
func matches(glob, id string) bool {
	ok, err := path.Match(glob, id)
	return err == nil && ok
}

// newest is the id that sorts last in natural version order, and empty for none.
func newest(ids []string) string {
	best := ""
	for _, id := range ids {
		if best == "" || compareIDs(id, best) > 0 {
			best = id
		}
	}
	return best
}

// compareIDs orders two model ids by natural version order: a run of digits compares as a number,
// so mistral-large-10 is newer than mistral-large-9, and any other run compares as text.
func compareIDs(a, b string) int {
	runA, runB := runs(a), runs(b)
	for i := range min(len(runA), len(runB)) {
		if c := compareRun(runA[i], runB[i]); c != 0 {
			return c
		}
	}
	return cmp.Compare(len(runA), len(runB))
}

// runs splits an id into its runs of digits and its runs of anything else.
func runs(id string) []string {
	var out []string
	for i := 0; i < len(id); {
		j := i + 1
		for j < len(id) && digit(id[j]) == digit(id[i]) {
			j++
		}
		out = append(out, id[i:j])
		i = j
	}
	return out
}

// compareRun compares two runs: two runs of digits compare as numbers, anything else as text.
func compareRun(a, b string) int {
	if digit(a[0]) && digit(b[0]) {
		return compareNumbers(a, b)
	}
	return strings.Compare(a, b)
}

// compareNumbers compares two runs of digits without parsing them, so a long id cannot overflow.
func compareNumbers(a, b string) int {
	a, b = strings.TrimLeft(a, "0"), strings.TrimLeft(b, "0")
	if len(a) != len(b) {
		return cmp.Compare(len(a), len(b))
	}
	return strings.Compare(a, b)
}

func digit(b byte) bool { return b >= '0' && b <= '9' }
