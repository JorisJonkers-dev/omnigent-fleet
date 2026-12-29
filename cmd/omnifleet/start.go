package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/JorisJonkers-dev/omnigent-fleet/internal/catalog"
	"github.com/JorisJonkers-dev/omnigent-fleet/internal/omniapi"
	"github.com/JorisJonkers-dev/omnigent-fleet/internal/policy"
	"github.com/JorisJonkers-dev/omnigent-fleet/internal/render"
	"github.com/JorisJonkers-dev/omnigent-fleet/internal/resolve"
)

const usage = `omnifleet: the fleet's policy, bundles and model routing for Omnigent.

  validate    [--policy DIR] [--inventory FILE]          check the policy and the inventory
  render      [--policy DIR] [--out DIR] [--check]       write bundles/ from the policy
  host-config --inventory FILE --role ROLE --launchers DIR [--secrets-dir DIR] [--acp-homes DIR] [--nix-store] [--home DIR]
                                                         print a host's ~/.omnigent/config.yaml
  harness-config --harness opencode|vibe --secrets-dir DIR
                                                         print a worker account's OpenCode or Vibe config
  hosts       [--server URL]                             list connected hosts
  drift       [--policy DIR] [--server URL]              compare bundles with registered agents
  models      --catalog FILE [--gateway-models FILE]     check model ids against models.dev's
                                                         api.json and the gateway's /v1/models
  resolve     --role ROLE --visibility V [--writer-vendor V]
              [--route ID] [--harness pi|opencode|vibe]
              [--catalog FILE] [--gateway-models FILE]   choose the role's worker and model; without
                                                         --catalog, models.dev's live catalog
  build-cgroup [--memory-high V] [--memory-max V] [--cpu-weight N] [--once]
                                                         move the host's compilers and linkers into
                                                         a cgroup with its own memory ceiling

V is the repository's visibility: public, private or unknown. An unknown visibility counts as
private, so no route that may keep prompts sees it. A critique needs --writer-vendor, the vendor
that wrote the work it reviews, and none means there is no vendor to steer clear of.

OMNIFLEET_POLICY names the policy directory when --policy is not given.

The server URL comes from --server, OMNIFLEET_SERVER or the inventory. A bearer token, when the
server needs one, comes from OMNIFLEET_TOKEN, the command in OMNIFLEET_TOKEN_COMMAND, or else the
sign-in "omnigent login" stored for that server in ~/.omnigent/auth_tokens.json.
`

// env is what a command reads from outside its arguments.
type env struct {
	getenv func(string) string
	stdout io.Writer
	stderr io.Writer
	http   *http.Client
	// command runs a shell command and returns its output; tests replace it.
	command func(ctx context.Context, line string) ([]byte, error)
}

func shellCommand(ctx context.Context, line string) ([]byte, error) {
	return exec.CommandContext(ctx, "sh", "-c", line).Output() //nolint:gosec // the operator's own token command
}

// start is main minus os.Exit, so tests can drive it.
func start(ctx context.Context, args []string, e env) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(e.stderr, usage)
		return 2
	}
	commands := map[string]func(context.Context, []string, env) error{
		"validate":       cmdValidate,
		"render":         cmdRender,
		"host-config":    cmdHostConfig,
		"harness-config": cmdHarnessConfig,
		"hosts":          cmdHosts,
		"models":         cmdModels,
		"resolve":        cmdResolve,
		"drift":          cmdDrift,
		"build-cgroup":   cmdBuildCgroup,
	}
	cmd, ok := commands[args[0]]
	if !ok {
		_, _ = fmt.Fprintf(e.stderr, "unknown command %q\n\n%s", args[0], usage)
		return 2
	}
	if err := cmd(ctx, args[1:], e); err != nil {
		_, _ = fmt.Fprintln(e.stderr, "omnifleet:", err)
		return 1
	}
	return 0
}

// common are the flags several commands share.
type common struct {
	policyDir string
	inventory string
	server    string
}

func newFlags(name string, e env, c *common) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(e.stderr)
	fs.StringVar(&c.policyDir, "policy", or(e.getenv("OMNIFLEET_POLICY"), "policy"), "policy directory")
	fs.StringVar(&c.inventory, "inventory", e.getenv("OMNIFLEET_INVENTORY"), "machine inventory file")
	fs.StringVar(&c.server, "server", e.getenv("OMNIFLEET_SERVER"), "Omnigent server URL")
	return fs
}

func (c common) load() (policy.Policy, *policy.Inventory, error) {
	p, err := policy.Load(c.policyDir)
	if err != nil {
		return policy.Policy{}, nil, err
	}
	if c.inventory == "" {
		return p, nil, nil
	}
	inv, err := policy.LoadInventory(c.inventory)
	if err != nil {
		return policy.Policy{}, nil, err
	}
	return p, &inv, nil
}

// loadChecked loads and refuses a policy with findings.
func (c common) loadChecked() (policy.Policy, *policy.Inventory, error) {
	p, inv, err := c.load()
	if err != nil {
		return p, inv, err
	}
	if findings := policy.Validate(p, inv); len(findings) > 0 {
		return p, inv, fmt.Errorf("the policy has %d findings; run `omnifleet validate`", len(findings))
	}
	return p, inv, nil
}

func (c common) client(ctx context.Context, e env, inv *policy.Inventory) (*omniapi.Client, error) {
	server := c.server
	if server == "" && inv != nil {
		server = inv.Server
	}
	if server == "" {
		return nil, errors.New("no server: pass --server, set OMNIFLEET_SERVER or name it in the inventory")
	}
	token := e.getenv("OMNIFLEET_TOKEN")
	if line := e.getenv("OMNIFLEET_TOKEN_COMMAND"); token == "" && line != "" {
		out, err := e.command(ctx, line)
		if err != nil {
			return nil, fmt.Errorf("token command: %w", err)
		}
		token = strings.TrimSpace(string(out))
	}
	if token == "" {
		stored, err := loginToken(e.getenv("HOME"), server)
		if err != nil {
			return nil, err
		}
		token = stored
	}
	return &omniapi.Client{BaseURL: server, Token: token, HTTP: e.http}, nil
}

func cmdValidate(_ context.Context, args []string, e env) error {
	var c common
	if err := newFlags("validate", e, &c).Parse(args); err != nil {
		return err
	}
	p, inv, err := c.load()
	if err != nil {
		return err
	}
	findings := policy.Validate(p, inv)
	for _, f := range findings {
		_, _ = fmt.Fprintln(e.stdout, f)
	}
	if len(findings) > 0 {
		return fmt.Errorf("%d findings", len(findings))
	}
	_, _ = fmt.Fprintln(e.stdout, "policy valid")
	return nil
}

func cmdRender(_ context.Context, args []string, e env) error {
	var c common
	fs := newFlags("render", e, &c)
	out := fs.String("out", ".", "repository root to write bundles/ under")
	check := fs.Bool("check", false, "fail when the committed bundles differ from the policy, and write nothing")
	if err := fs.Parse(args); err != nil {
		return err
	}
	// The coordinator's skills live under the policy directory's repository root.
	p, _, err := c.loadChecked()
	var files []render.File
	if err == nil {
		files, err = render.Bundles(p, filepath.Dir(c.policyDir))
	}
	if err != nil {
		return err
	}
	var stale []string
	for _, f := range files {
		target := filepath.Join(*out, f.Path)
		current, _ := os.ReadFile(target) //nolint:gosec // a path under the repository
		if bytes.Equal(current, f.Body) {
			continue
		}
		stale = append(stale, f.Path)
		if *check {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil { //nolint:gosec // bundles are public files
			return err
		}
		if err := os.WriteFile(target, f.Body, 0o644); err != nil { //nolint:gosec // bundles are public files
			return err
		}
	}
	orphans, err := orphanBundles(*out, files, !*check)
	if err != nil {
		return err
	}
	stale = append(stale, orphans...)
	if *check && len(stale) > 0 {
		return fmt.Errorf("bundles differ from the policy, run `omnifleet render`: %s", strings.Join(stale, ", "))
	}
	_, _ = fmt.Fprintf(e.stdout, "%d bundle files, %d changed\n", len(files), len(stale))
	return nil
}

// cmdHarnessConfig prints a worker account's OpenCode config (opencode.json, with every model the
// gateway lists to the worker's keys) or the config.toml of its Vibe home.
func cmdHarnessConfig(ctx context.Context, args []string, e env) error {
	var c common
	fs := newFlags("harness-config", e, &c)
	harness := fs.String("harness", "", "opencode or vibe")
	secrets := fs.String("secrets-dir", "", "the worker account's directory of secret files")
	if err := fs.Parse(args); err != nil {
		return err
	}
	p, err := policy.Load(c.policyDir)
	if err != nil {
		return err
	}
	switch *harness {
	case "opencode":
		if *secrets == "" {
			return errors.New("harness-config opencode needs --secrets-dir")
		}
		ids, _, err := gatewayIDs(ctx, e, p, *secrets)
		if err != nil {
			return err
		}
		_, err = e.stdout.Write(render.OpenCodeConfig(p, ids, *secrets))
		return err
	case "vibe":
		_, err = e.stdout.Write(render.VibeConfig(p))
		return err
	}
	return fmt.Errorf("unknown harness %q: opencode or vibe", *harness)
}

func cmdHostConfig(ctx context.Context, args []string, e env) error {
	var c common
	fs := newFlags("host-config", e, &c)
	role := fs.String("role", "", "host role in the inventory")
	launchers := fs.String("launchers", "", "absolute directory of the client launchers on the host, e.g. /home/<worker>/.local/bin")
	secrets := fs.String("secrets-dir", "", "for a worker account: the directory of its secret files, read instead of the secret store")
	nixStore := fs.Bool("nix-store", false, "on a NixOS host: grant every sandbox /nix/store, where nix-ld's loader and libraries live")
	home := fs.String("home", "", "for a worker account: its home directory; every sandbox then reads its rustup toolchains and mbx's Cargo shim and writes mbx's cache")
	acpHomes := fs.String("acp-homes", "", "directory holding one directory per ACP client (launcher, config, key), which only that client's sandbox reads")
	if err := fs.Parse(args); err != nil {
		return err
	}
	p, inv, err := c.loadChecked()
	if err != nil {
		return err
	}
	if inv == nil {
		return errors.New("host-config needs --inventory")
	}
	i := slices.IndexFunc(inv.Hosts, func(h policy.Host) bool { return h.Role == *role })
	if i < 0 {
		return fmt.Errorf("no host with role %q", *role)
	}
	// A worker account's render asks the gateway which models a Pi route serves. The listing is
	// best effort: a host config must render offline, and Pi then has no allowlist to enforce.
	var ids []string
	if *secrets != "" {
		var err error
		if ids, _, err = gatewayIDs(ctx, e, p, *secrets); err != nil {
			_, _ = fmt.Fprintf(e.stderr, "host-config: the gateway's model list is unavailable, so Pi's models are not listed: %v\n", err)
		}
	}
	// A validated inventory names only declared profiles, so the render cannot fail here.
	body := render.HostConfig(p, inv.Hosts[i], render.HostOptions{Launchers: *launchers, SecretsDir: *secrets, ACPHomes: *acpHomes, NixStore: *nixStore, Home: *home, GatewayIDs: ids})
	_, _ = e.stdout.Write(body)
	return nil
}

func cmdHosts(ctx context.Context, args []string, e env) error {
	var c common
	if err := newFlags("hosts", e, &c).Parse(args); err != nil {
		return err
	}
	_, inv, err := c.load()
	if err != nil {
		return err
	}
	cl, err := c.client(ctx, e, inv)
	if err != nil {
		return err
	}
	hosts, err := cl.Hosts(ctx)
	if err != nil {
		return err
	}
	for _, h := range hosts {
		_, _ = fmt.Fprintf(e.stdout, "%s\t%s\t%s\n", h.ID, h.Name, onlineWord(h.Online))
	}
	return nil
}

func onlineWord(online *bool) string {
	switch {
	case online == nil:
		return "unknown"
	case *online:
		return "online"
	}
	return "offline"
}

// visibility is what is known about the repository a job works in, as --visibility gives it.
type visibility string

const (
	visibilityPublic  visibility = "public"
	visibilityPrivate visibility = "private"
	visibilityUnknown visibility = "unknown"
)

// parseVisibility reads --visibility, which every resolve needs: nothing about
// the repository is guessed from a missing flag.
func parseVisibility(command, given string) (visibility, error) {
	switch visibility(given) {
	case visibilityPublic, visibilityPrivate, visibilityUnknown:
		return visibility(given), nil
	}
	return "", fmt.Errorf("%s needs --visibility public, private or unknown, not %q", command, given)
}

// unknown reports whether nobody vouched for the repository's visibility, which resolve reports as
// its own reason to skip a public route.
func (v visibility) unknown() bool { return v == visibilityUnknown }

func cmdDrift(ctx context.Context, args []string, e env) error {
	var c common
	if err := newFlags("drift", e, &c).Parse(args); err != nil {
		return err
	}
	p, inv, err := c.loadChecked()
	if err != nil {
		return err
	}
	cl, err := c.client(ctx, e, inv)
	if err != nil {
		return err
	}
	agents, err := cl.Agents(ctx)
	if err != nil {
		return err
	}
	registered := map[string]omniapi.Agent{}
	for _, a := range agents {
		if strings.HasPrefix(a.Name, render.BundlePrefix) {
			registered[a.Name] = a
		}
	}
	drift, err := compareAgents(ctx, cl, p, registered)
	if err != nil {
		return err
	}
	slices.Sort(drift)
	for _, d := range drift {
		_, _ = fmt.Fprintln(e.stdout, d)
	}
	if len(drift) > 0 {
		return fmt.Errorf("%d agents drift from the policy", len(drift))
	}
	_, _ = fmt.Fprintln(e.stdout, "no drift")
	return nil
}

// compareAgents compares each declared bundle with the agent registered under its name, and
// reports the fleet agents no profile declares.
func compareAgents(ctx context.Context, cl *omniapi.Client, p policy.Policy, registered map[string]omniapi.Agent) ([]string, error) {
	var drift []string
	for _, pr := range p.Profiles.Profiles {
		name := render.BundlePrefix + pr.ID
		a, ok := registered[name]
		delete(registered, name)
		if !ok {
			drift = append(drift, name+": not registered")
			continue
		}
		r, _ := p.Route(pr.Routes[0])
		cfg, err := cl.AgentConfig(ctx, a.ID)
		if err != nil {
			return nil, err
		}
		// A bundle pins no model: the coordinator chooses one, per task, so only the harness is compared.
		if !bytes.Contains(cfg, []byte(strconv.Quote(r.Harness))) {
			drift = append(drift, fmt.Sprintf("%s: the server's config does not name %q", name, r.Harness))
		}
	}
	for name := range registered {
		drift = append(drift, name+": registered, but no profile declares it")
	}
	return drift, nil
}

// cmdModels checks every model id the policy names against the catalogs given, so a model a
// provider retired fails here before a worker is sent to it.
func cmdModels(_ context.Context, args []string, e env) error {
	var c common
	fs := newFlags("models", e, &c)
	devPath := fs.String("catalog", "", "models.dev api.json")
	gwPath := fs.String("gateway-models", "", "the gateway's GET /v1/models answer")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *devPath == "" {
		return errors.New("models needs --catalog")
	}
	p, err := policy.Load(c.policyDir)
	if err != nil {
		return err
	}
	dev, err := os.ReadFile(*devPath) //nolint:gosec // the operator's own catalog file
	if err != nil {
		return err
	}
	var gw []byte
	if *gwPath != "" {
		if gw, err = os.ReadFile(*gwPath); err != nil { //nolint:gosec // the operator's own model list
			return err
		}
	}
	problems, skipped, err := catalog.Check(p, dev, gw)
	if err != nil {
		return err
	}
	for _, id := range skipped {
		_, _ = fmt.Fprintf(e.stderr, "models: route %s not checked: no catalog given for it\n", id)
	}
	for _, pr := range problems {
		_, _ = fmt.Fprintln(e.stdout, pr)
	}
	if len(problems) > 0 {
		return fmt.Errorf("%d model ids not vouched for", len(problems))
	}
	_, _ = fmt.Fprintln(e.stdout, "every checked model is listed")
	return nil
}

// cmdResolve chooses the model of one delegation from the live catalogs, so a model a provider
// added, renamed or retired needs no policy change, and prints the choice as JSON.
func cmdResolve(ctx context.Context, args []string, e env) error {
	var c common
	fs := newFlags("resolve", e, &c)
	role := fs.String("role", "", "worker role whose chain decides")
	given := fs.String("visibility", "", "the repository's visibility: public, private or unknown")
	writer := fs.String("writer-vendor", "", "the vendor that wrote the work a critique reviews; none when there is none")
	devPath := fs.String("catalog", "", "models.dev api.json; without it, the live catalog, cached for a day")
	gwPath := fs.String("gateway-models", "", "the gateway's GET /v1/models answer")
	route := fs.String("route", "", "take only the chain's rungs on this route, e.g. free-pi")
	harness := fs.String("harness", "", "take only the chain's rungs on this worker harness: pi, opencode or vibe")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *role == "" {
		return errors.New("resolve needs --role")
	}
	vis, err := parseVisibility("resolve", *given)
	if err != nil {
		return err
	}
	if *devPath == "" {
		cached, err := liveCatalog(ctx, e, time.Now())
		if err != nil {
			return err
		}
		*devPath = cached
	}
	p, err := policy.Load(c.policyDir)
	if err != nil {
		return err
	}
	if *gwPath == "" {
		listed, err := liveGateway(ctx, e, p, time.Now())
		if err != nil {
			return err
		}
		*gwPath = listed
	}
	writerVendor, err := resolve.ParseWriterVendor(p, *writer)
	if err != nil {
		return err
	}
	cat, err := readCatalogs(*devPath, *gwPath)
	if err != nil {
		return err
	}
	in := resolve.Input{
		Role:         *role,
		Private:      vis == visibilityPrivate,
		Unknown:      vis.unknown(),
		WriterVendor: writerVendor,
		Route:        *route,
		Harness:      *harness,
	}
	choice, err := resolve.Resolve(p, in, cat)
	if err != nil {
		return err
	}
	out, _ := json.MarshalIndent(choice, "", "  ")
	_, _ = fmt.Fprintln(e.stdout, string(out))
	return nil
}

// readCatalogs reads the two live model lists; an empty path reads none of them.
func readCatalogs(devPath, gwPath string) (resolve.Catalogs, error) {
	dev, err := os.ReadFile(devPath) //nolint:gosec // the operator's own catalog file
	if err != nil {
		return resolve.Catalogs{}, err
	}
	cat := resolve.Catalogs{ModelsDev: dev}
	if gwPath == "" {
		return cat, nil
	}
	gw, err := os.ReadFile(gwPath) //nolint:gosec // the operator's own model list
	if err != nil {
		return resolve.Catalogs{}, err
	}
	cat.Gateway = gw
	return cat, nil
}

// orphanBundles lists the directories under bundles/ that no profile renders, and removes them
// when remove is set. A missing bundles/ directory has none.
func orphanBundles(root string, files []render.File, remove bool) ([]string, error) {
	keep := map[string]bool{}
	for _, f := range files {
		keep[filepath.Dir(f.Path)] = true
	}
	entries, _ := os.ReadDir(filepath.Join(root, "bundles"))
	var orphans []string
	for _, e := range entries {
		dir := "bundles/" + e.Name()
		if keep[dir] {
			continue
		}
		orphans = append(orphans, dir)
		if remove {
			if err := os.RemoveAll(filepath.Join(root, dir)); err != nil {
				return nil, err
			}
		}
	}
	return orphans, nil
}

// loginToken reads the token `omnigent login` stored for server, or "" when there is none. The
// CLI refreshes it; an expired one is answered with 401, and `omnigent login` again fixes that.
func loginToken(home, server string) (string, error) {
	path := filepath.Join(home, ".omnigent", "auth_tokens.json")
	raw, err := os.ReadFile(path) //nolint:gosec // the operator's own sign-in file
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("read %s: %w", path, err)
	}
	var stored map[string]struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(raw, &stored); err != nil {
		return "", fmt.Errorf("read %s: %w", path, err)
	}
	return stored[strings.TrimRight(server, "/")].Token, nil
}

// modelsDevURL is models.dev's catalog of every provider's models.
const modelsDevURL = "https://models.dev/api.json"

// catalogMaxAge is how long a downloaded catalog is used before it is fetched again.
const catalogMaxAge = 24 * time.Hour

// liveCatalog is the path of models.dev's catalog in the user's cache directory, downloaded again
// when it is missing or older than catalogMaxAge. When the download fails, an older copy is used.
func liveCatalog(ctx context.Context, e env, now time.Time) (string, error) {
	dir := e.getenv("XDG_CACHE_HOME")
	if dir == "" {
		dir = filepath.Join(e.getenv("HOME"), ".cache")
	}
	path := filepath.Join(dir, "omnifleet", "models.dev.json")
	info, statErr := os.Stat(path)
	if statErr == nil && now.Sub(info.ModTime()) < catalogMaxAge {
		return path, nil
	}
	body, err := download(ctx, e.http, or(e.getenv("OMNIFLEET_CATALOG_URL"), modelsDevURL))
	if err != nil {
		if statErr == nil {
			_, _ = fmt.Fprintf(e.stderr, "omnifleet: %v; using the catalog from %s\n", err, info.ModTime().Format(time.RFC3339))
			return path, nil
		}
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", err
	}
	if err := os.WriteFile(path, body, 0o600); err != nil {
		return "", err
	}
	return path, nil
}

// gatewayMaxAge is how long the gateway's model list is reused: the gateway changes its
// deployments far more often than models.dev changes a model.
const gatewayMaxAge = time.Hour

// liveGateway is the path of the gateway's model list as this host's keys see it, cached for an
// hour, or "" when the host holds none of the keys. Each key lists only its own access groups, so
// the list is the union over every key the policy names that has a file in the secrets
// directory ($OMNIFLEET_SECRETS_DIR, by default the worker account's ~/.config/omnigent-worker).
func liveGateway(ctx context.Context, e env, p policy.Policy, now time.Time) (string, error) {
	dir := e.getenv("XDG_CACHE_HOME")
	if dir == "" {
		dir = filepath.Join(e.getenv("HOME"), ".cache")
	}
	path := filepath.Join(dir, "omnifleet", "gateway-models.json")
	if info, err := os.Stat(path); err == nil && now.Sub(info.ModTime()) < gatewayMaxAge {
		return path, nil
	}
	secrets := or(e.getenv("OMNIFLEET_SECRETS_DIR"), filepath.Join(e.getenv("HOME"), ".config", "omnigent-worker"))
	ids, held, err := gatewayIDs(ctx, e, p, secrets)
	if err != nil || !held {
		return "", err
	}
	var list struct {
		Data []map[string]string `json:"data"`
	}
	for _, id := range ids {
		list.Data = append(list.Data, map[string]string{"id": id})
	}
	body, _ := json.Marshal(list) //nolint:errchkjson // a list of strings always marshals
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", err
	}
	if err := os.WriteFile(path, body, 0o600); err != nil {
		return "", err
	}
	return path, nil
}

// gatewayIDs is the union of the gateway's model lists over every key the policy names that has
// a file in the secrets directory, and whether there was one.
func gatewayIDs(ctx context.Context, e env, p policy.Policy, secrets string) ([]string, bool, error) {
	url := or(e.getenv("OMNIFLEET_GATEWAY_URL"), p.Routes.Endpoints["gateway"]) + "/models"
	var out []string
	held := false
	for _, name := range credentials(p) {
		key, err := os.ReadFile(filepath.Join(secrets, name)) //nolint:gosec // a key file the policy names
		if err != nil {
			continue
		}
		held = true
		body, err := downloadWith(ctx, e.http, url, strings.TrimSpace(string(key)))
		if err != nil {
			return nil, true, err
		}
		ids, err := catalog.GatewayIDs(body)
		if err != nil {
			return nil, true, err
		}
		for _, id := range ids {
			if !slices.Contains(out, id) {
				out = append(out, id)
			}
		}
	}
	return out, held, nil
}

// credentials are the gateway keys the policy names: Pi's, each OpenCode route's and those of the
// accounts on the gateway. A plan's own key is never one: it goes to its provider alone.
func credentials(p policy.Policy) []string {
	names := []string{p.Routes.GatewayCredential}
	for _, r := range p.Routes.Routes {
		if r.Gateway != nil && r.Gateway.Credential != "" {
			names = append(names, r.Gateway.Credential)
		}
		if r.Native == nil {
			continue
		}
		for _, a := range r.Native.Accounts {
			if a.Endpoint == "gateway" {
				names = append(names, a.Credential)
			}
		}
	}
	return names
}

// download is the body of a GET that answers 200.
func download(ctx context.Context, c *http.Client, url string) ([]byte, error) {
	return downloadWith(ctx, c, url, "")
}

// downloadWith is download with a bearer token, when one is given.
func downloadWith(ctx context.Context, c *http.Client, url, token string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := c.Do(req)
	if err != nil {
		return nil, fmt.Errorf("GET %s: %w", url, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s: %d", url, resp.StatusCode)
	}
	return io.ReadAll(resp.Body)
}

// or is given, or fallback when given is empty.
func or(given, fallback string) string {
	if given != "" {
		return given
	}
	return fallback
}
