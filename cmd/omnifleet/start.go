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
	"github.com/JorisJonkers-dev/omnigent-fleet/internal/placement"
	"github.com/JorisJonkers-dev/omnigent-fleet/internal/policy"
	"github.com/JorisJonkers-dev/omnigent-fleet/internal/render"
	"github.com/JorisJonkers-dev/omnigent-fleet/internal/resolve"
	"github.com/JorisJonkers-dev/omnigent-fleet/internal/task"
)

const usage = `omnifleet: the fleet's policy, bundles and dispatch for Omnigent.

  validate    [--policy DIR] [--inventory FILE]          check the policy and the inventory
  render      [--policy DIR] [--out DIR] [--check]       write bundles/ from the policy
  host-config --inventory FILE --role ROLE --launchers DIR
                                                         print a host's ~/.omnigent/config.yaml
  hosts       [--server URL]                             list connected hosts
  plan        --inventory FILE --kind KIND --profile ID --visibility V [--no-fallback]
                                                         say where a job would run, and why
  dispatch    --inventory FILE --kind KIND --profile ID --envelope FILE --visibility V
              --model ID [--effort LEVEL] [--writer-vendor V] [--repo-url URL] [--dry-run]
                                                         place a job and start its session
  drift       [--policy DIR] [--server URL]              compare bundles with registered agents
  models      --catalog FILE [--gateway-models FILE]     check model ids against models.dev's
                                                         api.json and the gateway's /v1/models
  resolve     --role ROLE --visibility V [--writer-vendor V]
              --catalog FILE [--gateway-models FILE]     choose the role's model from the catalogs

V is the repository's visibility: public, private or unknown. An unknown visibility counts as
private, so no route that may keep prompts sees it. A worker dispatch needs --model, the id
resolve chose, because a bundle pins none; a critique needs --writer-vendor, the vendor that
wrote the work it reviews, and none means there is no vendor to steer clear of.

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
		"validate":    cmdValidate,
		"render":      cmdRender,
		"host-config": cmdHostConfig,
		"hosts":       cmdHosts,
		"models":      cmdModels,
		"resolve":     cmdResolve,
		"plan":        cmdPlan,
		"dispatch":    cmdDispatch,
		"drift":       cmdDrift,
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
	fs.StringVar(&c.policyDir, "policy", "policy", "policy directory")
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

func cmdHostConfig(_ context.Context, args []string, e env) error {
	var c common
	fs := newFlags("host-config", e, &c)
	role := fs.String("role", "", "host role in the inventory")
	launchers := fs.String("launchers", "", "absolute directory of agent-kit's launchers on the host, e.g. /home/<worker>/.local/bin")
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
	// A validated inventory names only declared profiles, so the render cannot fail here.
	body := render.HostConfig(p, inv.Hosts[i], render.HostOptions{Launchers: *launchers})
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

type planFlags struct {
	common
	kind, profile string
	visibility    string
	noFallback    bool
}

// visibility is what is known about the repository a job works in, as --visibility gives it.
type visibility string

const (
	visibilityPublic  visibility = "public"
	visibilityPrivate visibility = "private"
	visibilityUnknown visibility = "unknown"
)

// parseVisibility reads --visibility, which every placement and every resolve needs: nothing about
// the repository is guessed from a missing flag.
func parseVisibility(command, given string) (visibility, error) {
	switch visibility(given) {
	case visibilityPublic, visibilityPrivate, visibilityUnknown:
		return visibility(given), nil
	}
	return "", fmt.Errorf("%s needs --visibility public, private or unknown, not %q", command, given)
}

// private reports whether the work may reach only the routes that may serve private data. An
// unknown visibility counts as private: a provider that may keep prompts must not see a repository
// nobody vouched for.
func (v visibility) private() bool { return v == visibilityPrivate || v == visibilityUnknown }

// unknown reports whether nobody vouched for the repository's visibility, which resolve reports as
// its own reason to skip a public route.
func (v visibility) unknown() bool { return v == visibilityUnknown }

func parsePlan(name string, args []string, e env, extra func(*flag.FlagSet)) (planFlags, error) {
	pf := planFlags{}
	fs := newFlags(name, e, &pf.common)
	fs.StringVar(&pf.kind, "kind", "", "job kind: heavy, short or portable")
	fs.StringVar(&pf.profile, "profile", "", "worker profile")
	fs.StringVar(&pf.visibility, "visibility", "", "the repository's visibility: public, private or unknown")
	fs.BoolVar(&pf.noFallback, "no-fallback", false, "refuse rather than take a fallback")
	if extra != nil {
		extra(fs)
	}
	if err := fs.Parse(args); err != nil {
		return pf, err
	}
	vis, err := parseVisibility(name, pf.visibility)
	if err != nil {
		return pf, err
	}
	pf.visibility = string(vis)
	return pf, nil
}

// vis is the visibility the flags gave, checked when they were parsed.
func (pf planFlags) vis() visibility { return visibility(pf.visibility) }

// decide places a job against what the server reports online.
func decide(ctx context.Context, pf planFlags, e env) (policy.Policy, *omniapi.Client, placement.Decision, error) {
	p, inv, err := pf.loadChecked()
	if err != nil {
		return p, nil, placement.Decision{}, err
	}
	if inv == nil {
		return p, nil, placement.Decision{}, errors.New("placement needs --inventory")
	}
	cl, err := pf.client(ctx, e, inv)
	if err != nil {
		return p, nil, placement.Decision{}, err
	}
	hosts, err := cl.Hosts(ctx)
	if err != nil {
		return p, cl, placement.Decision{}, err
	}
	online := map[string]bool{}
	for _, h := range hosts {
		// A host the server lists without a status is one it holds a connection for.
		online[h.ID] = h.Online == nil || *h.Online
	}
	d, err := placement.Decide(p, *inv, placement.State{Online: online},
		placement.Request{Kind: pf.kind, Profile: pf.profile, Private: pf.vis().private(), NoFallback: pf.noFallback})
	for _, r := range d.Reasons {
		_, _ = fmt.Fprintln(e.stderr, "placement:", r)
	}
	return p, cl, d, err
}

func cmdPlan(ctx context.Context, args []string, e env) error {
	pf, err := parsePlan("plan", args, e, nil)
	if err != nil {
		return err
	}
	_, _, d, err := decide(ctx, pf, e)
	if err != nil {
		return err
	}
	_, _ = fmt.Fprintf(e.stdout, "%s\t%s\t%s\tfallback=%t\n", d.Host.Role, d.Host.Name, d.Host.HostID, d.Fallback)
	return nil
}

// dispatchFlags are what a dispatch is told besides where the job runs: the files of the task, and
// the model, effort and writer's vendor that `omnifleet resolve` chose for it.
type dispatchFlags struct {
	envelopePath, repoURL, model, effort, writerVendor string
	dryRun                                             bool
}

// parseDispatch reads a dispatch's own flags and the placement flags it shares with plan.
func parseDispatch(args []string, e env) (dispatchFlags, planFlags, error) {
	var df dispatchFlags
	pf, err := parsePlan("dispatch", args, e, func(fs *flag.FlagSet) {
		fs.StringVar(&df.envelopePath, "envelope", "", "task envelope JSON file")
		fs.StringVar(&df.repoURL, "repo-url", "", "clone URL, for a managed sandbox")
		fs.StringVar(&df.model, "model", "", "model id `omnifleet resolve` chose; a worker job is refused without one")
		fs.StringVar(&df.effort, "effort", "", "reasoning effort for the model, such as high")
		fs.StringVar(&df.writerVendor, "writer-vendor", "", "the vendor that wrote the work a critique reviews; required for a critique")
		fs.BoolVar(&df.dryRun, "dry-run", false, "place the job and print the session request, without creating it")
	})
	return df, pf, err
}

func cmdDispatch(ctx context.Context, args []string, e env) error {
	df, pf, err := parseDispatch(args, e)
	if err != nil {
		return err
	}
	envelope, err := readEnvelope(df.envelopePath)
	if err != nil {
		return err
	}
	p, cl, d, err := decide(ctx, pf, e)
	if err != nil {
		return err
	}
	pr, _ := p.Profile(pf.profile)
	if err := checkDispatch(p, pr, envelope, df, pf.vis()); err != nil {
		return err
	}
	req, err := sessionRequest(pr, d.Host, envelope, df.model, df.effort, df.repoURL)
	if err != nil {
		return err
	}
	out, _ := json.MarshalIndent(req, "", "  ")
	_, _ = fmt.Fprintln(e.stdout, string(out))
	if df.dryRun {
		return nil
	}
	agents, err := cl.Agents(ctx)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(agents, func(a omniapi.Agent) bool { return a.Name == req.AgentID })
	if i < 0 {
		return fmt.Errorf("agent %s is not registered; see docs/runbook.md, \"Register bundles\"", req.AgentID)
	}
	req.AgentID = agents[i].ID
	id, err := cl.CreateSession(ctx, req)
	if err != nil {
		return err
	}
	if err := cl.SendMessage(ctx, id, envelope.Message()); err != nil {
		return fmt.Errorf("session %s created, first message not sent: %w", id, err)
	}
	_, _ = fmt.Fprintf(e.stdout, "session %s on %s\n", id, d.Host.Role)
	return nil
}

// checkDispatch refuses a job the policy may not run as asked: an envelope whose read_only the
// profile does not match, a worker job without the model resolve chose, a critique without the
// writer's vendor, and a model the profile may not serve in this repository.
func checkDispatch(p policy.Policy, pr policy.Profile, envelope task.Envelope, df dispatchFlags, vis visibility) error {
	if pr.Access == "read-only" != envelope.ReadOnly {
		return fmt.Errorf("profile %s is %s, and the envelope's read_only is %t", pr.ID, pr.Access, envelope.ReadOnly)
	}
	// A worker bundle pins no model, so a job without one runs the harness's default, which no rule
	// has checked: refused when a route of the profile is public, or the job is a critique, whose
	// vendor must be known. A profile whose every route may serve any repository, such as Vibe
	// over ACP, which chooses its own model, may go without one.
	if !pr.Integration && df.model == "" && (hasPublicRoute(p, pr) || pr.Role == resolve.CritiqueRole) {
		return fmt.Errorf("profile %s needs --model: run `omnifleet resolve` for its role, and pass the model it chose", pr.ID)
	}
	writerVendor, err := resolve.ParseWriterVendor(p, df.writerVendor)
	if err != nil {
		return err
	}
	if pr.Role == resolve.CritiqueRole && writerVendor == "" {
		return fmt.Errorf("profile %s needs --writer-vendor, the vendor that wrote the work it reviews", pr.ID)
	}
	return checkModel(p, pr, modelChoice{model: df.model, visibility: vis, writerVendor: writerVendor})
}

// readEnvelope reads and checks a task envelope.
func readEnvelope(path string) (task.Envelope, error) {
	data, err := os.ReadFile(path) //nolint:gosec // the operator's own envelope
	if err != nil {
		return task.Envelope{}, err
	}
	var envelope task.Envelope
	if err := json.Unmarshal(data, &envelope); err != nil {
		return task.Envelope{}, fmt.Errorf("%s: %w", path, err)
	}
	return envelope, envelope.Validate()
}

// sessionRequest is the session a dispatch creates: the model and effort chosen for the job, in
// the workspace it runs in. A managed sandbox clones the repository; a connected host gets a
// fresh directory per task, so a restarted job never inherits a previous run's tree.
func sessionRequest(pr policy.Profile, host policy.Host, envelope task.Envelope, model, effort, repoURL string) (omniapi.SessionRequest, error) {
	req := omniapi.SessionRequest{
		AgentID:         render.BundlePrefix + pr.ID,
		Title:           envelope.ID,
		ModelOverride:   model,
		ReasoningEffort: effort,
	}
	if host.Role == "managed" {
		if repoURL == "" {
			return omniapi.SessionRequest{}, errors.New("a managed sandbox clones its repository: pass --repo-url")
		}
		req.HostType, req.Workspace = "managed", repoURL
		return req, nil
	}
	req.HostID = host.HostID
	req.Workspace = strings.TrimSuffix(host.WorkspaceRoot, "/") + "/" + envelope.ID + "-" + time.Now().UTC().Format("20060102T150405Z")
	return req, nil
}

// modelChoice is what a dispatch asks about the model it runs: the id, the repository's
// visibility, and the vendor a critique must not agree with.
type modelChoice struct {
	model        string
	visibility   visibility
	writerVendor string
}

// checkModel refuses a model no route of the profile serves, one whose route may not serve this
// repository or run it under its pricing, and one a critique may not review with. The route is
// identified the way the harness names its models: a gateway route by its prefix, a native route
// by its provider.
// hasPublicRoute reports whether a route of the profile serves public data only.
func hasPublicRoute(p policy.Policy, pr policy.Profile) bool {
	for _, id := range pr.Routes {
		if r, _ := p.Route(id); r.DataScope == "public" {
			return true
		}
	}
	return false
}

func checkModel(p policy.Policy, pr policy.Profile, c modelChoice) error {
	if c.model == "" {
		return nil
	}
	r, ok := routeForModel(p, pr, c.model)
	if !ok {
		return fmt.Errorf("no route of profile %s serves model %q; run `omnifleet resolve`", pr.ID, c.model)
	}
	if c.visibility.private() && r.DataScope == "public" {
		return fmt.Errorf("%s is a public route, and the repository's visibility is %s", r.ID, c.visibility)
	}
	if err := checkPricing(r, c.model); err != nil {
		return err
	}
	if pr.Role != resolve.CritiqueRole {
		return nil
	}
	return checkVendor(p, r, c.model, c.writerVendor)
}

// checkPricing refuses a model whose offering the route may not spend: a native route runs its
// `-free` offerings only when it is free itself, and runs none of them when it bills.
func checkPricing(r policy.Route, model string) error {
	id := modelAfterPrefix(r, model)
	if resolve.MayRun(r, id) {
		return nil
	}
	if strings.HasSuffix(id, "-free") {
		return fmt.Errorf("%s is a free offering, and route %s does not run free offerings", model, r.ID)
	}
	return fmt.Errorf("route %s runs only free offerings, and %s is not one", r.ID, model)
}

// checkVendor refuses a critique model of the writer's vendor, and one whose vendor no family of
// the policy names: a reviewer that agrees by construction is no second opinion, and one nobody
// can place cannot be told apart from it.
func checkVendor(p policy.Policy, r policy.Route, model, writerVendor string) error {
	vendor, known := resolve.VendorOf(p, modelAfterPrefix(r, model))
	switch {
	case !known:
		return fmt.Errorf("%s has an unknown vendor, and a critique may not risk the writer's", model)
	case strings.EqualFold(vendor, writerVendor):
		return fmt.Errorf("%s is a %s model, and the writer's vendor is %s", model, vendor, writerVendor)
	}
	return nil
}

// modelAfterPrefix is a model id as the route's catalog names it: the gateway prefix selects the
// route's account and a native route's provider names the client, so the model is what follows.
func modelAfterPrefix(r policy.Route, model string) string {
	switch {
	case r.Gateway != nil:
		return strings.TrimPrefix(model, r.Gateway.ModelPrefix)
	case r.Native != nil && r.Native.Provider != "":
		return strings.TrimPrefix(model, r.Native.Provider+"/")
	}
	return model
}

// routeForModel is the route of a profile a model id belongs to.
func routeForModel(p policy.Policy, pr policy.Profile, model string) (policy.Route, bool) {
	for _, id := range pr.Routes {
		r, ok := p.Route(id)
		if !ok {
			continue
		}
		if r.Gateway != nil && strings.HasPrefix(model, r.Gateway.ModelPrefix) {
			return r, true
		}
		if r.Native != nil && r.Native.Provider != "" && strings.HasPrefix(model, r.Native.Provider+"/") {
			return r, true
		}
	}
	return policy.Route{}, false
}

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
		// A bundle pins no model: dispatch chooses one, per job, so only the harness is compared.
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

// cmdResolve chooses the model of one dispatch from the live catalogs, so a model a provider
// added, renamed or retired needs no policy change, and prints the choice as JSON.
func cmdResolve(_ context.Context, args []string, e env) error {
	var c common
	fs := newFlags("resolve", e, &c)
	role := fs.String("role", "", "worker role whose chain decides")
	given := fs.String("visibility", "", "the repository's visibility: public, private or unknown")
	writer := fs.String("writer-vendor", "", "the vendor that wrote the work a critique reviews; none when there is none")
	devPath := fs.String("catalog", "", "models.dev api.json")
	gwPath := fs.String("gateway-models", "", "the gateway's GET /v1/models answer")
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
		return errors.New("resolve needs --catalog")
	}
	p, err := policy.Load(c.policyDir)
	if err != nil {
		return err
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
