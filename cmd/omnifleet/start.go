package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/JorisJonkers-dev/omnigent-fleet/internal/omniapi"
	"github.com/JorisJonkers-dev/omnigent-fleet/internal/placement"
	"github.com/JorisJonkers-dev/omnigent-fleet/internal/policy"
	"github.com/JorisJonkers-dev/omnigent-fleet/internal/render"
	"github.com/JorisJonkers-dev/omnigent-fleet/internal/task"
)

const usage = `omnifleet: the fleet's policy, bundles and dispatch for Omnigent.

  validate    [--policy DIR] [--inventory FILE]          check the policy and the inventory
  render      [--policy DIR] [--out DIR] [--check]       write bundles/ from the policy
  host-config --inventory FILE --role ROLE --launchers DIR
                                                         print a host's ~/.omnigent/config.yaml
  hosts       [--server URL]                             list connected hosts
  plan        --inventory FILE --kind KIND --profile ID [--private] [--no-fallback] [--used ROLE=N]...
                                                         say where a job would run, and why
  dispatch    --inventory FILE --kind KIND --profile ID --envelope FILE [--private] [--no-fallback]
              [--repo-url URL] [--dry-run]                 place a job and start its session
  drift       [--policy DIR] [--server URL]              compare bundles with registered agents

The server URL comes from --server, OMNIFLEET_SERVER or the inventory. A bearer token, when the
server needs one, comes from OMNIFLEET_TOKEN or the command in OMNIFLEET_TOKEN_COMMAND.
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
	p, _, err := c.loadChecked()
	var files []render.File
	if err == nil {
		files, err = render.Bundles(p)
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
	body, _ := render.HostConfig(p, inv.Hosts[i], render.HostOptions{Launchers: *launchers})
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

// usedFlag collects --used ROLE=N.
type usedFlag map[string]int

func (u usedFlag) String() string { return fmt.Sprint(map[string]int(u)) }

func (u usedFlag) Set(v string) error {
	role, n, ok := strings.Cut(v, "=")
	count, err := strconv.Atoi(n)
	if !ok || err != nil || count < 0 {
		return fmt.Errorf("--used takes ROLE=N, not %q", v)
	}
	u[role] = count
	return nil
}

type planFlags struct {
	common
	kind, profile string
	private       bool
	noFallback    bool
	used          usedFlag
}

func parsePlan(name string, args []string, e env, extra func(*flag.FlagSet)) (planFlags, error) {
	pf := planFlags{used: usedFlag{}}
	fs := newFlags(name, e, &pf.common)
	fs.StringVar(&pf.kind, "kind", "", "job kind: heavy, short or portable")
	fs.StringVar(&pf.profile, "profile", "", "worker profile")
	fs.BoolVar(&pf.private, "private", false, "the repository is private")
	fs.BoolVar(&pf.noFallback, "no-fallback", false, "refuse rather than take a fallback")
	fs.Var(pf.used, "used", "ROLE=N sessions already running on a role (repeatable)")
	if extra != nil {
		extra(fs)
	}
	return pf, fs.Parse(args)
}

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
	d, err := placement.Decide(p, *inv, placement.State{Online: online, Used: pf.used},
		placement.Request{Kind: pf.kind, Profile: pf.profile, Private: pf.private, NoFallback: pf.noFallback})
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

func cmdDispatch(ctx context.Context, args []string, e env) error {
	var envelopePath, repoURL string
	var dryRun bool
	pf, err := parsePlan("dispatch", args, e, func(fs *flag.FlagSet) {
		fs.StringVar(&envelopePath, "envelope", "", "task envelope JSON file")
		fs.StringVar(&repoURL, "repo-url", "", "clone URL, for a managed sandbox")
		fs.BoolVar(&dryRun, "dry-run", false, "place the job and print the session request, without creating it")
	})
	if err != nil {
		return err
	}
	data, err := os.ReadFile(envelopePath) //nolint:gosec // the operator's own envelope
	if err != nil {
		return err
	}
	var env task.Envelope
	if err := json.Unmarshal(data, &env); err != nil {
		return fmt.Errorf("%s: %w", envelopePath, err)
	}
	if err := env.Validate(); err != nil {
		return err
	}
	p, cl, d, err := decide(ctx, pf, e)
	if err != nil {
		return err
	}
	pr, _ := p.Profile(pf.profile)
	if pr.Access == "read-only" != env.ReadOnly {
		return fmt.Errorf("profile %s is %s, and the envelope's read_only is %t", pr.ID, pr.Access, env.ReadOnly)
	}
	req := omniapi.SessionRequest{AgentID: render.BundlePrefix + pr.ID, Title: env.ID}
	if d.Host.Role == "managed" {
		if repoURL == "" {
			return errors.New("a managed sandbox clones its repository: pass --repo-url")
		}
		req.HostType, req.Workspace = "managed", repoURL
	} else {
		// A fresh directory per task: a restarted job never inherits a previous run's tree.
		req.HostID = d.Host.HostID
		req.Workspace = strings.TrimSuffix(d.Host.WorkspaceRoot, "/") + "/" + env.ID + "-" + time.Now().UTC().Format("20060102T150405Z")
	}
	out, _ := json.MarshalIndent(req, "", "  ")
	_, _ = fmt.Fprintln(e.stdout, string(out))
	if dryRun {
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
	if err := cl.SendMessage(ctx, id, env.Message()); err != nil {
		return fmt.Errorf("session %s created, first message not sent: %w", id, err)
	}
	_, _ = fmt.Fprintf(e.stdout, "session %s on %s\n", id, d.Host.Role)
	return nil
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
		for _, want := range []string{r.Harness, render.Model(r)} {
			if want != "" && !bytes.Contains(cfg, []byte(strconv.Quote(want))) {
				drift = append(drift, fmt.Sprintf("%s: the server's config does not name %q", name, want))
			}
		}
	}
	for name := range registered {
		drift = append(drift, name+": registered, but no profile declares it")
	}
	return drift, nil
}
