package resolve

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/JorisJonkers-dev/omnigent-fleet/internal/policy"
)

// devCatalog is models.dev's api.json as far as resolve reads it. Each OpenCode provider also
// lists the newest deepseek id of the other kind (a free offering on Go, a paid one on Zen), so a
// route that chose it would run a model it may not bill. The deprecated and the
// tool-less ids of the glm family are the newest of it, so choosing glm-5.10-flash shows they
// are dropped rather than matched.
const devCatalog = `{
  "opencode-go": {"models": {
    "qwen3.8-flash": {"tool_call": true},
    "qwen3.10-flash": {"tool_call": true},
    "glm-5.3-flash": {"tool_call": true},
    "glm-5.10-flash": {"tool_call": true},
    "glm-9-flash": {"tool_call": true, "status": "deprecated"},
    "zai-glm-9.9-flash": {"tool_call": false},
    "minimax-m3.1-flash": {"tool_call": true},
    "minimax-m3.10-flash": {"tool_call": true},
    "deepseek-v4.1-flash": {"tool_call": true},
    "deepseek-v9-flash-free": {"tool_call": true}
  }},
  "opencode": {"models": {
    "deepseek-v4.1-flash-free": {"tool_call": true},
    "deepseek-v10-flash-free": {"tool_call": true},
    "deepseek-v99-flash": {"tool_call": true}
  }}
}`

// gatewayCatalog is the gateway's GET /v1/models answer: ids under their route's prefix, and one
// id under a prefix no route names. `codestral-embed` and `mistral-large-latest` are the newest ids
// of their names, so a family that is not anchored on a version would choose one.
const gatewayCatalog = `{"data": [
  {"id": "api/mistral-medium-9"},
  {"id": "api/mistral-medium-11"},
  {"id": "api/mistral-large-4"},
  {"id": "api/codestral-2"},
  {"id": "api/codestral-embed"},
  {"id": "api/mistral-large-latest"},
  {"id": "free/hy3-flash"},
  {"id": "free/hy4-flash-free"},
  {"id": "free/glm-5.3-flash"},
  {"id": "other/x"}
]}`

func both() Catalogs    { return Catalogs{ModelsDev: []byte(devCatalog), Gateway: []byte(gatewayCatalog)} }
func devOnly() Catalogs { return Catalogs{ModelsDev: []byte(devCatalog)} }
func gwOnly() Catalogs  { return Catalogs{Gateway: []byte(gatewayCatalog)} }

// fleet is a small policy: a native OpenCode Go route, a public Zen route, two gateway routes, a
// disabled route, a route on a harness no worker runs, and a native route without a provider.
func fleet() policy.Policy {
	return policy.Policy{
		Routes: policy.Routes{Routes: []policy.Route{
			{ID: "go", Harness: "opencode-native", Path: "native", DataScope: "any", Status: "unverified", Native: &policy.Native{Provider: "opencode-go"}},
			{ID: "zen", Harness: "opencode-native", Path: "native", Pricing: "free", DataScope: "public", Status: "unverified", Native: &policy.Native{Provider: "opencode"}},
			{ID: "api", Harness: "pi", Path: "gateway", DataScope: "any", Status: "unverified", Gateway: &policy.Gateway{ModelPrefix: "api/"}},
			{ID: "free", Harness: "pi", Path: "gateway", DataScope: "public", Status: "unverified", Gateway: &policy.Gateway{ModelPrefix: "free/"}},
			{ID: "off-route", Harness: "pi", Path: "gateway", DataScope: "any", Status: "disabled", Gateway: &policy.Gateway{ModelPrefix: "off/"}},
			{ID: "vibe", Harness: "acp:vibe", Path: "native", DataScope: "any", Status: "unverified", Native: &policy.Native{Launcher: "vibe-acp"}},
			{ID: "plans", Harness: "acp:vibe", Path: "native", DataScope: "any", Status: "unverified", Native: &policy.Native{Launcher: "vibe-acp"}, Models: []string{"plan/codestral-2", "plan/mistral-medium-3", "mistral-medium-2"}},
			{ID: "orphan-runner", Harness: "acp:ghost", Path: "native", DataScope: "any", Status: "unverified", Native: &policy.Native{Provider: "opencode"}},
		}},
		Profiles: policy.Profiles{
			Roles: []policy.Role{{ID: "scout"}, {ID: "research"}, {ID: "implement"}, {ID: "critique"}},
			WorkerHarnesses: []policy.WorkerHarness{
				{ID: "pi", Harness: "pi"},
				{ID: "opencode", Harness: "opencode-native"},
				{ID: "vibe", Harness: "acp:vibe"},
			},
		},
		Chains: policy.Chains{
			Families: map[string]policy.Family{
				"glm-flash":      {Vendor: "glm", Match: []string{"glm-*-flash", "zai-glm-*-flash"}},
				"deepseek-flash": {Vendor: "deepseek", Match: []string{"deepseek-v*-flash", "deepseek-v*-flash-free"}},
				"mistral-large":  {Vendor: "mistral", Match: []string{"mistral-large-[0-9]*"}},
				"mistral-medium": {Vendor: "mistral", Match: []string{"mistral-medium-[0-9]*"}},
				"codestral":      {Vendor: "mistral", Match: []string{"codestral-[0-9]*"}},
				"qwen-flash":     {Vendor: "qwen", Match: []string{"qwen*-flash"}},
				"minimax-flash":  {Vendor: "minimax", Match: []string{"minimax-m*-flash"}},
				"hy-flash":       {Vendor: "hy", Match: []string{"hy*-flash", "hy*-flash-free"}},
				"wonky":          {Vendor: "wonky", Match: []string{"["}},
			},
			Chains: map[string][]policy.Rung{
				"scout":      {{Route: "go", Family: "qwen-flash"}, {Route: "api", Family: "mistral-medium"}, {Route: "free", Family: "hy-flash"}},
				"research":   {{Route: "go", Family: "minimax-flash"}, {Route: "api", Family: "mistral-medium"}, {Route: "free", Family: "glm-flash"}},
				"implement":  {{Route: "go", Family: "glm-flash", Effort: "high"}, {Route: "api", Family: "codestral"}, {Route: "zen", Family: "deepseek-flash"}},
				"critique":   {{Route: "go", Family: "deepseek-flash", Effort: "high"}, {Route: "api", Family: "mistral-large"}, {Route: "go", Family: "glm-flash"}},
				"review-pub": {{Route: "zen", Family: "deepseek-flash"}, {Route: "api", Family: "mistral-large"}},
				"zen-only":   {{Route: "zen", Family: "deepseek-flash"}},
				"public-st":  {{Route: "free", Family: "glm-flash"}, {Route: "api", Family: "mistral-medium"}},
				"off-start":  {{Route: "off-route", Family: "glm-flash"}, {Route: "api", Family: "mistral-medium"}},
				"gap":        {{Route: "vibe", Family: "glm-flash"}, {Route: "go", Family: "glm-flash"}},
				"plan":       {{Route: "plans", Family: "mistral-medium"}},
				"gap-w":      {{Route: "api", Family: "mistral-medium"}, {Route: "go", Family: "glm-flash"}},
				"no-family":  {{Route: "go", Family: "mistral-large"}, {Route: "api", Family: "mistral-large"}},
				"orphan":     {{Route: "orphan-runner", Family: "deepseek-flash"}, {Route: "go", Family: "glm-flash"}},
				"all-skipt":  {{Route: "free", Family: "glm-flash"}, {Route: "free", Family: "hy-flash"}},
				"bad-route":  {{Route: "gone", Family: "glm-flash"}},
				"bad-fam":    {{Route: "go", Family: "nonesuch"}},
				"bad-glob":   {{Route: "go", Family: "wonky"}, {Route: "go", Family: "glm-flash"}},
				"large":      {{Route: "api", Family: "mistral-large"}},
				"coder":      {{Route: "api", Family: "codestral"}},
				"empty":      {},
			},
		},
	}
}

func TestResolveWalksTheChainUntilAModelIsUsable(t *testing.T) {
	cases := []struct {
		name    string
		in      Input
		cat     Catalogs
		want    Choice
		wantErr string
	}{
		{
			name: "the newest model of the first rung wins",
			in:   Input{Role: "scout"},
			cat:  both(),
			want: Choice{Route: "go", Harness: "opencode", Profile: "opencode-scout", Model: "opencode-go/qwen3.10-flash", Vendor: "qwen"},
		},
		{
			name: "a rung asks for its effort",
			in:   Input{Role: "implement"},
			cat:  both(),
			want: Choice{Route: "go", Harness: "opencode", Profile: "opencode-implement", Model: "opencode-go/glm-5.10-flash", Vendor: "glm", Effort: "high"},
		},
		{
			name: "a deprecated or tool-less model is never chosen",
			in:   Input{Role: "implement"},
			cat:  devOnly(),
			want: Choice{Route: "go", Harness: "opencode", Profile: "opencode-implement", Model: "opencode-go/glm-5.10-flash", Vendor: "glm", Effort: "high"},
		},
		{
			name: "a native route names its provider and the gateway its prefix",
			in:   Input{Role: "zen-only"},
			cat:  both(),
			want: Choice{Route: "zen", Harness: "opencode", Profile: "opencode-zen-only", Model: "opencode/deepseek-v10-flash-free", Vendor: "deepseek"},
		},
		{
			name: "a public route is taken for public work",
			in:   Input{Role: "public-st"},
			cat:  both(),
			want: Choice{Route: "free", Harness: "pi", Profile: "pi-public-st", Model: "free/glm-5.3-flash", Vendor: "glm"},
		},
		{
			name: "a private repository skips a public route",
			in:   Input{Role: "public-st", Private: true},
			cat:  both(),
			want: Choice{
				Route: "api", Harness: "pi", Profile: "pi-public-st", Model: "api/mistral-medium-11", Vendor: "mistral",
				Skipped: []string{"free: public route for a private repository"},
			},
		},
		{
			name: "an unknown visibility is treated as private",
			in:   Input{Role: "public-st", Unknown: true},
			cat:  both(),
			want: Choice{
				Route: "api", Harness: "pi", Profile: "pi-public-st", Model: "api/mistral-medium-11", Vendor: "mistral",
				Skipped: []string{"free: visibility unknown"},
			},
		},
		{
			name: "a reviewer takes the deepest rung of its chain",
			in:   Input{Role: "critique", WriterVendor: "glm"},
			cat:  both(),
			want: Choice{Route: "go", Harness: "opencode", Profile: "opencode-critique", Model: "opencode-go/deepseek-v4.1-flash", Vendor: "deepseek", Effort: "high"},
		},
		{
			name: "a reviewer never runs the writer's vendor",
			in:   Input{Role: "critique", WriterVendor: "deepseek"},
			cat:  both(),
			want: Choice{
				Route: "api", Harness: "pi", Profile: "pi-critique", Model: "api/mistral-large-4", Vendor: "mistral",
				Skipped: []string{"go: same vendor as the writer"},
			},
		},
		{
			name: "a reviewer's writer's vendor is compared in any case",
			in:   Input{Role: "critique", WriterVendor: "DEEPSEEK"},
			cat:  both(),
			want: Choice{
				Route: "api", Harness: "pi", Profile: "pi-critique", Model: "api/mistral-large-4", Vendor: "mistral",
				Skipped: []string{"go: same vendor as the writer"},
			},
		},
		{
			name: "a family anchored on a version skips a latest id",
			in:   Input{Role: "large"},
			cat:  both(),
			want: Choice{Route: "api", Harness: "pi", Profile: "pi-large", Model: "api/mistral-large-4", Vendor: "mistral"},
		},
		{
			name: "a family anchored on a version skips an embed id",
			in:   Input{Role: "coder"},
			cat:  both(),
			want: Choice{Route: "api", Harness: "pi", Profile: "pi-coder", Model: "api/codestral-2", Vendor: "mistral"},
		},
		{
			name: "a public route refuses a private repository before the writer's vendor",
			in:   Input{Role: "review-pub", Private: true, WriterVendor: "deepseek"},
			cat:  both(),
			want: Choice{
				Route: "api", Harness: "pi", Profile: "pi-review-pub", Model: "api/mistral-large-4", Vendor: "mistral",
				Skipped: []string{"zen: public route for a private repository"},
			},
		},
		{
			name:    "a critique without the writer's vendor is an error",
			in:      Input{Role: "critique"},
			cat:     both(),
			wantErr: "critique needs the writer's vendor",
		},
		{
			name: "a disabled route is skipped",
			in:   Input{Role: "off-start"},
			cat:  both(),
			want: Choice{
				Route: "api", Harness: "pi", Profile: "pi-off-start", Model: "api/mistral-medium-11", Vendor: "mistral",
				Skipped: []string{"off-route: route is disabled"},
			},
		},
		{
			name: "a route no catalog covers is skipped",
			in:   Input{Role: "gap"},
			cat:  devOnly(),
			want: Choice{
				Route: "go", Harness: "opencode", Profile: "opencode-gap", Model: "opencode-go/glm-5.10-flash", Vendor: "glm",
				Skipped: []string{"vibe: no catalog for route"},
			},
		},
		{
			name: "a route asked for takes only its own rungs",
			in:   Input{Role: "scout", Route: "free"},
			cat:  both(),
			want: Choice{
				Route: "free", Harness: "pi", Profile: "pi-scout", Model: "free/hy4-flash-free", Vendor: "hy",
				Skipped: []string{"go: not route free", "api: not route free"},
			},
		},
		{
			name: "a harness asked for takes only the rungs its workers run",
			in:   Input{Role: "scout", Harness: "pi"},
			cat:  both(),
			want: Choice{
				Route: "api", Harness: "pi", Profile: "pi-scout", Model: "api/mistral-medium-11", Vendor: "mistral",
				Skipped: []string{"go: not harness pi"},
			},
		},
		{
			name:    "a route the policy does not declare is refused",
			in:      Input{Role: "scout", Route: "nowhere"},
			cat:     both(),
			wantErr: `no route "nowhere"`,
		},
		{
			name:    "a worker harness the fleet does not run is refused",
			in:      Input{Role: "scout", Harness: "cursor"},
			cat:     both(),
			wantErr: `no worker harness "cursor"`,
		},
		{
			name: "a native route without a provider is read from the models it declares, by its own name",
			in:   Input{Role: "plan"},
			cat:  Catalogs{},
			want: Choice{Route: "plans", Harness: "vibe", Profile: "vibe-plan", Model: "plan/mistral-medium-3", Vendor: "mistral"},
		},
		{
			name: "a gateway rung without the gateway list is skipped",
			in:   Input{Role: "gap-w"},
			cat:  devOnly(),
			want: Choice{
				Route: "go", Harness: "opencode", Profile: "opencode-gap-w", Model: "opencode-go/glm-5.10-flash", Vendor: "glm",
				Skipped: []string{"api: no catalog for route"},
			},
		},
		{
			name: "a native rung without models.dev is skipped",
			in:   Input{Role: "scout"},
			cat:  gwOnly(),
			want: Choice{
				Route: "api", Harness: "pi", Profile: "pi-scout", Model: "api/mistral-medium-11", Vendor: "mistral",
				Skipped: []string{"go: no catalog for route"},
			},
		},
		{
			name: "a rung whose family the catalog lacks is skipped",
			in:   Input{Role: "no-family"},
			cat:  both(),
			want: Choice{
				Route: "api", Harness: "pi", Profile: "pi-no-family", Model: "api/mistral-large-4", Vendor: "mistral",
				Skipped: []string{"go: no model of family mistral-large"},
			},
		},
		{
			name: "a rung on a harness no worker runs is skipped",
			in:   Input{Role: "orphan"},
			cat:  both(),
			want: Choice{
				Route: "go", Harness: "opencode", Profile: "opencode-orphan", Model: "opencode-go/glm-5.10-flash", Vendor: "glm",
				Skipped: []string{"orphan-runner: no worker harness runs acp:ghost"},
			},
		},
		{
			name: "a family whose glob is not a glob matches nothing",
			in:   Input{Role: "bad-glob"},
			cat:  both(),
			want: Choice{
				Route: "go", Harness: "opencode", Profile: "opencode-bad-glob", Model: "opencode-go/glm-5.10-flash", Vendor: "glm",
				Skipped: []string{"go: no model of family wonky"},
			},
		},
		{
			name:    "an empty chain is an error",
			in:      Input{Role: "empty"},
			cat:     both(),
			wantErr: "no rung of the empty chain is usable",
		},
		{
			name:    "every rung skipped is an error naming each",
			in:      Input{Role: "all-skipt", Private: true},
			cat:     both(),
			wantErr: "free: public route for a private repository; free: public route for a private repository",
		},
		{
			name:    "a chain for a role without one is an error",
			in:      Input{Role: "ghost"},
			cat:     both(),
			wantErr: `no chain for role "ghost"`,
		},
		{
			name:    "a rung naming an undeclared route is an error",
			in:      Input{Role: "bad-route"},
			cat:     both(),
			wantErr: `chain names route "gone"`,
		},
		{
			name:    "a rung naming an undeclared family is an error",
			in:      Input{Role: "bad-fam"},
			cat:     both(),
			wantErr: `chain names family "nonesuch"`,
		},
		{
			name:    "a malformed models.dev catalog is an error",
			in:      Input{Role: "scout"},
			cat:     Catalogs{ModelsDev: []byte("nope")},
			wantErr: "models.dev catalog",
		},
		{
			name:    "a malformed gateway list is an error",
			in:      Input{Role: "scout"},
			cat:     Catalogs{ModelsDev: []byte(devCatalog), Gateway: []byte("nope")},
			wantErr: "gateway model list",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Resolve(fleet(), tc.in, tc.cat)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want it to contain %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("err = %v", err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("choice = %+v\nwant      %+v", got, tc.want)
			}
		})
	}
}

func TestTheNewestIdIsPickedInNaturalVersionOrder(t *testing.T) {
	cases := []struct {
		name string
		ids  []string
		want string
	}{
		{"a longer number is newer", []string{"m-9", "m-10"}, "m-10"},
		{"two numbers of one length compare by digit", []string{"m-11", "m-10"}, "m-11"},
		{"leading zeros do not change a version", []string{"m-07", "m-7", "m-6"}, "m-07"},
		{"a digit run and a text run compare as text", []string{"m-1", "m-1b"}, "m-1b"},
		{"text sorts after digits", []string{"m-x", "m-9"}, "m-x"},
		{"a digit run against a text run compares as text", []string{"o4-flash", "4o-flash"}, "o4-flash"},
		{"an id that is a prefix of another is older", []string{"x-1", "x-1-free"}, "x-1-free"},
		{"no ids at all", nil, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := newest(tc.ids); got != tc.want {
				t.Fatalf("newest = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestMatchingKeepsOnlyTheIdsAFamilyGlobCovers(t *testing.T) {
	got := matching([]string{"glm-5.3-flash", "glm-5.3", "zai-glm-5.3-flash"}, []string{"glm-*-flash", "zai-glm-*-flash"})
	if want := []string{"glm-5.3-flash", "zai-glm-5.3-flash"}; !slices.Equal(got, want) {
		t.Fatalf("matching = %v, want %v", got, want)
	}
}

func TestStripKeepsOnlyTheIdsUnderThePrefix(t *testing.T) {
	if got := strip([]string{"api/a", "other/b", "api/"}, "api/"); !slices.Equal(got, []string{"a", ""}) {
		t.Fatalf("strip = %v", got)
	}
}

func TestVendorOfNamesTheFamilyAModelIdBelongsTo(t *testing.T) {
	cases := []struct {
		name  string
		id    string
		want  string
		found bool
	}{
		{"a family names its vendor", "mistral-large-4", "mistral", true},
		{"a family whose globs cover a suffixed id", "hy3-flash", "hy", true},
		{"a model no family matches has no vendor", "magistral-medium", "", false},
		{"a version anchor leaves an embed id out", "codestral-embed", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := VendorOf(fleet(), tc.id)
			if got != tc.want || ok != tc.found {
				t.Fatalf("VendorOf(%q) = %q, %t, want %q, %t", tc.id, got, ok, tc.want, tc.found)
			}
		})
	}
}

func TestVendorsListsEachDeclaredVendorOnceInFamilyOrder(t *testing.T) {
	p := fleet()
	p.Chains.Families["no-vendor"] = policy.Family{Match: []string{"nothing-*"}}
	p.Chains.Families["another-mistral"] = policy.Family{Vendor: "mistral", Match: []string{"magistral-*"}}
	want := []string{"mistral", "deepseek", "glm", "hy", "minimax", "qwen", "wonky"}
	if got := Vendors(p); !slices.Equal(got, want) {
		t.Fatalf("Vendors = %v, want %v", got, want)
	}
}

func TestParseWriterVendorAcceptsNoneAndTheDeclaredVendors(t *testing.T) {
	cases := []struct {
		name    string
		given   string
		want    string
		wantErr string
	}{
		{"no flag gives no vendor to avoid", "", "", ""},
		{"no flag names nothing", "", "", ""},
		{"none names no vendor to avoid", "None", "none", ""},
		{"the coordinator's own work names anthropic", "anthropic", "anthropic", ""},
		{"a declared vendor is taken as it is written", "glm", "glm", ""},
		{"a vendor in another case is taken", "Mistral", "mistral", ""},
		{"an undeclared vendor lists the ones there are", "openai", "", `--writer-vendor "openai" is not one of none, anthropic`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseWriterVendor(fleet(), tc.given)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want it to contain %q", err, tc.wantErr)
				}
				if !strings.Contains(err.Error(), "mistral") {
					t.Fatalf("err = %v, want it to name the vendors", err)
				}
				return
			}
			if err != nil || got != tc.want {
				t.Fatalf("ParseWriterVendor(%q) = %q, %v, want %q", tc.given, got, err, tc.want)
			}
		})
	}
}

func TestMayRunHoldsANativeRouteToTheOfferingsItsPricingAllows(t *testing.T) {
	goRoute := policy.Route{ID: "go", Pricing: "subscription", Native: &policy.Native{Provider: "opencode-go"}}
	zenRoute := policy.Route{ID: "zen", Pricing: "free", Native: &policy.Native{Provider: "opencode"}}
	apiRoute := policy.Route{ID: "api", Pricing: "metered", Gateway: &policy.Gateway{ModelPrefix: "api/"}}
	cases := []struct {
		name  string
		route policy.Route
		id    string
		want  bool
	}{
		{"a paid native route runs a paid offering", goRoute, "glm-5.3-flash", true},
		{"a paid native route runs no free offering", goRoute, "hy4-flash-free", false},
		{"a free native route runs its free offering", zenRoute, "hy4-flash-free", true},
		{"a free native route runs no other offering", zenRoute, "glm-5.3-flash", false},
		{"a gateway route leaves pricing to the gateway", apiRoute, "hy4-flash-free", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := MayRun(tc.route, tc.id); got != tc.want {
				t.Fatalf("MayRun(%s, %q) = %t, want %t", tc.route.ID, tc.id, got, tc.want)
			}
		})
	}
}

func TestAnOpenCodeGatewayModelIsNamedUnderItsProvider(t *testing.T) {
	r := policy.Route{Gateway: &policy.Gateway{ModelPrefix: "opencode-go/", Provider: "litellm-opencode-go"}}
	if got := modelID(r, "m"); got != "litellm-opencode-go/m" {
		t.Fatal(got)
	}
}
