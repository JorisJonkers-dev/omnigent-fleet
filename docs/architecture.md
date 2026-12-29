# Architecture

## Components

```
                 omnigent.jorisjonkers.dev (k3s, public edge, sign-in through auth-api)
                 ┌──────────────────────────────────────────┐
                 │ Omnigent server 0.24.0  ── platform-postgres
                 │ one replica; artifacts on a 10Gi volume  │
                 └───────────▲───────────────▲──────────────┘
                   WebSocket │               │ WebSocket
        ┌────────────────────┴──┐     ┌──────┴────────────────┐
        │ desktop (NixOS)       │     │ laptop (macOS)        │
        │ omnigent host service │     │ omnigent host service │
        │ linux_bwrap sandbox   │     │ darwin_seatbelt       │
        │ heavy jobs first      │     │ short jobs first      │
        └───────────────────────┘     └───────────────────────┘
```

- **Server.** Upstream's server image, pinned by digest, run as uid 10001 on a read-only root. It
  is deployed by deploy-kit from `deploy/omnigent.project.yml`. It keeps sessions in
  `platform-postgres` and artifacts on a reconstructible volume. It runs exactly one replica,
  because the registry of connected runners is in memory. Its config (`server/config.yaml`) names
  Vibe, so the web UI offers it under Harnesses: started from there it is plain Vibe in the chosen
  folder, unconfined, with a card for each tool Vibe wants approved and without the fleet's
  instructions.
- **Sign-in.** OIDC against auth-api, as Grimoire does. The edge is anonymous, and the server
  enforces sign-in itself, so CLI hosts and WebSockets work without a forward-auth hop.
- **Connected hosts.** The desktop and the laptop each run `omnigent host` as a service of a
  separate worker account, `omnigent`, never as the owner. Every worker session runs in Omnigent's
  OS sandbox on that host: bubblewrap on Linux, Seatbelt on macOS. The coordinator runs unconfined,
  as the worker account.
- **Managed sandboxes** on the cluster are designed in but disabled. See "Deferred" below.
- **Clients.** The web UI is served by the server itself; the macOS desktop app and the mobile
  apps sign in through the same OIDC client ([clients.md](clients.md)).
- **The coordinator** is the `supervisor` bundle: Claude Code with the owner's profile, unconfined,
  with `spawn: true` so it starts and messages worker sessions itself ([skills.md](skills.md)).

## Configuration ownership

| Owner | Holds |
|---|---|
| This repository | Routes, profiles, model chains, the generated bundles, host config, the server's Intent |
| `omnigent-fleet-private` | The inventory: host names, host ids, sandboxes, workspace roots and tools roots |
| agent-kit | Mints the worker's gateway keys on the owner's machine (`registry/estate-tooling.yaml`, agents `omnigent*`); the coordinator's skills, plugins and settings come from the owner's Claude homes by `hosts/setup.sh --migrate` |
| The model gateway | Upstream provider credentials, account caps and model mapping, for the routes that use it |

No raw provider credential is in this repository, in a bundle, or in a host config. The worker
account holds one gateway key per harness, each in a file only it reads; every config names only
the file. Subscriptions hold none: they use their client's own sign-in.

The gateway is a single Omnigent `providers` entry per host. A bundle pins no model: the gateway
provider names the first gateway route's `default_model` when it declares one (none does today),
and the coordinator sends a full model id whose prefix selects the account. Simpler designs were checked
and rejected: Omnigent 0.24.0 has no
server-level gateway that hosts inherit, and the gateway's OIDC sign-in needs an Enterprise
licence.

## Routing

A route separates four facts that the old setup mixed together:

| Fact | Values |
|---|---|
| Harness | `claude-native`, `pi`, `opencode-native`, `acp:vibe` |
| Entitlement | whose account or allowance pays |
| Pricing | `subscription`, `metered`, `free`, `included` |
| Path | `native`: the client's own account sign-in. `gateway`: the estate's model gateway, where the model prefix selects the account |

Where a job runs is a separate decision, made by the coordinator. A route never names a host.

The routes and their harnesses follow the owner's rules:

| Route | Harness | Why there |
|---|---|---|
| `claude` | Claude Code | The worker's one Claude, on the personal subscription's sign-in; no API key |
| `vibe` | Vibe over ACP, straight at Mistral | The Study plan, then the personal one, then, last and through the gateway, the API allowance of both keys and of the general Mistral API keys. Mistral bills a plan's key as API use when any other program sends it, the gateway included |
| `opencode-go`, `opencode-go-free` | OpenCode, through the gateway | The Go plan is served only to OpenCode |
| `free` | OpenCode, through the gateway | The general free pool, with Zen's free models; public work only, on its own key |
| `opencode-zen` | OpenCode | Disabled: it needs OpenCode's own sign-in, and the free pool covers it |
| `free-pi` | Pi, through the gateway | The general free pool, public work only, on Pi's own key |
| `vibe-api` | Pi | Disabled: Pi holds one key, now the free pool's; the API allowances are the `vibe` route's last account |
| `local` | Pi | Disabled: the desktop's GPU model server is gone |

Codex is signed in to the owner's personal account in the worker account; no route uses it yet.

## Profiles

A profile is what a worker may do, on one harness. Worker profiles are generated: every worker
harness runs every role, as the profile `<harness>-<role>`, so `omnifleet render` writes one
bundle per pair. The declared profiles are the two coordinators: `supervisor` on Claude Code and
`supervisor-vibe` on Vibe.

| Role | Access | Network | For |
|---|---|---|---|
| `scout` | read-only | inference | Inventory, evidence from code, config and logs |
| `research` | read-only | web | Documentation, release notes and prior art |
| `implement` | write-assigned | packages | A scoped change with named paths and checks |
| `critique` | read-only | web | An independent review of a diff against its spec |

Worker harnesses: `pi` (the `free-pi` route), `opencode` (`opencode-zen` and
`opencode-go`) and `vibe`. That gives 12 worker bundles, from `pi-scout` to `vibe-critique`. A
profile's routes are its harness's routes that are not disabled. No profile pins a model: the
bundle names only the harness and the sandbox shape, and the coordinator chooses a model, per task.
`opencode-go-free` joins once one of its offerings is verified, `local` once its model server is
back, and Claude workers once a sandboxed Claude session keeps its sign-in.

Implementers get no open web. A worker that can write and reach any host can be steered by one
page into sending private code anywhere. When an implementer needs documentation, it says so, and
the coordinator sends a `research` worker.

`omnifleet resolve` refuses a public-only route for a private repository, and for one of unknown
visibility: the model chosen per task decides what may be sent. No profile works on employer repositories: the fleet runs on
self-hosted infrastructure.

## Isolation

Isolation is enforced at the OS boundary. Tool selection chooses capabilities; it never confines.

- `access: read-only` gives the sandbox no writable path. `write-assigned` makes the workspace
  writable. The task names the paths a patch may touch, and the coordinator refuses a patch
  outside them.
- Network is open for every worker. Omnigent 0.24 enforces per-host egress rules only for Codex
  and the Claude SDK: Pi, OpenCode and Vibe over ACP refuse a sandbox that names them ("The
  selected harness does not support os_env.sandbox.egress_rules"), and each needs the network
  for its model. The profile's `network` class (`inference`, `packages`, `web`) is kept in the
  policy and the worker's instructions, and becomes an egress list again once Omnigent enforces
  one for these harnesses. Filesystem confinement is unchanged.
- Each session starts in a fresh workspace, `<workspace_root>/<task id>-<UTC timestamp>`. A
  restart is a fresh session, never a resume of a half-written tree.
- Sessions run as the worker account `omnigent`, never as the owner. Omnigent has no host setting
  that limits where a session starts, and the coordinator runs unconfined, so the account is the
  boundary that holds: the owner's home is closed to it (mode 700, which `hosts/setup.sh`
  checks), and it holds only its own clones, toolchains and secrets. Inside it, the sandbox is the
  second boundary: a worker reads only its workspace, the toolchains and Omnigent's own package,
  and writes only its workspace. Phase 3 of verification.md checks both.

The host's inventory names a `tools_root`, and the rendered host config grants it to every
sandbox as a read path (`runner.sandbox_grants`), with uv's data directory beside it
(`<tools_root>/../uv`), where the Pythons that Vibe and Omnigent's helpers run on live: workers
read the pinned toolchains from `tools_root` and keep their build caches in their own session home.
On NixOS the host config also grants `/nix/store` (`host-config --nix-store`): uv's Pythons and
mise's precompiled toolchains start through nix-ld, whose loader and libraries live in the store,
and the host wrapper resolves the session's `NIX_LD` variables, and the `PATH` entries under
`/run/current-system` (where the coreutils that the launchers call live), to store paths at every
start, because a sandbox has no `/run/current-system`. Omnigent strips every variable a sandbox
does not allow, so each worker profile allows the two `NIX_LD` variables (`env_passthrough`), and
the relay that Vibe starts for its Omnigent tools and the launcher of each isolated shell carry
them too (`hosts/patches/omnigent`). Without them nix-ld looks for its loader under `/run/current-system`,
and every sandboxed shell command fails. The same holds for TLS: `/etc/ssl/certs` links into
`/etc/static`, which no sandbox has, so the wrapper names the CA bundle by its store path in
`SSL_CERT_FILE`, `NIX_SSL_CERT_FILE`, `GIT_SSL_CAINFO`, `CURL_CA_BUNDLE`, `CARGO_HTTP_CAINFO` and
`REQUESTS_CA_BUNDLE`, which every worker profile lets through; without them git, curl, Cargo and
Python fail every TLS connection in a sandbox. nix-config's `omnigentWorker` module
restarts the host service when a rebuild changes nix-ld or the system path, so the paths follow the
system without a setup run, and a garbage collection never removes a store path the running service
names. The system path changes with most rebuilds, so a rebuild usually ends the turns that are
running on the desktop. Cargo's and Gradle's homes are not shared: they hold configuration and
binaries a build runs. Rust compilations are: every session, the sandboxed workers included,
builds through mbx against one writable cache, which also manages target directories and
schedules the host's compilers ([build-cache.md](build-cache.md)).

Omnigent hides every entry whose name starts with a dot, in the workspace and under each read
grant. The worker bundles keep three names readable (`cwd_allow_hidden`): `.venv`, Omnigent's own
default, and `.bin` and `.mise`, because the clients and language servers mise installs from npm
(Pi, pyright, the TypeScript server) start from `node_modules/.bin` and load their packages from
mise's store in `node_modules/.mise`. They also keep a repository's own dot-named files readable:
`.git`, `.github`, `.cargo`, the git attributes and ignores, and checked-in tool settings
(`AllowHidden` in `internal/render/render.go` lists them). A worker clones its repository into
its workspace and works there, so git runs inside the sandbox and the repository's CI is in
view. A worktree does not work: its `.git` points into the main clone, outside the sandbox. Every
other dot-named entry stays hidden, credentials included (`.env`, `.netrc`, `.npmrc`, `.ssh`,
`.aws`, the agents' homes).

Pi reaches the gateway with the host's one credential, `LITELLM_OMNIGENT_KEY`, which holds only the
public-only `free` access group: a Pi worker reaches no billed model, whatever its prompt says, and
the coordinator never sends it private work. Omnigent gives a harness one provider per host, so Pi
cannot hold a second, private key. OpenCode's free rungs use `LITELLM_OMNIGENT_FREE_KEY`, also public-only. Workers install packages
from the public registries; each repository's own package manager config holds its 7-day release age.

Omnigent hands a session only an allowlist of the service's environment (`PATH`, `HOME` and a few
more). `omnigent-fleet-host` lists every other variable it sets (the toolchain variables and
`OMNIFLEET_*` from `worker.env`) in
`OMNIGENT_RUNNER_ENV_PASSTHROUGH`, Omnigent's own setting for that. Without it a session sees none
of them.

### Memory

On NixOS the host service runs with cgroup delegation (nix-config's `omnigentWorker` module:
`Delegate=yes`, `DelegateSubgroup=main`). The host, its sessions and their harnesses run in the
service's `main` subgroup, which has no memory limit of its own; the service's `MemoryMax` is only a
backstop that keeps the desktop alive. Builds are what grow: a few concurrent Rust builds, each with
a linker near a gigabyte, filled the old service-wide `MemoryHigh` and the kernel throttled every
process under it, the host included, until the server marked the host offline.

`omnifleet build-cgroup`, which `omnigent-fleet-host` starts beside the host, creates a `builds`
subgroup with the limits the module passes (`OMNIFLEET_BUILD_MEMORY_HIGH`,
`OMNIFLEET_BUILD_MEMORY_MAX`, `OMNIFLEET_BUILD_CPU_WEIGHT`) and moves every compiler, linker and
Cargo process it finds in `main` there, four times a second. A process started by a moved one starts
in `builds` already. Sandboxes see no `/sys`, so a build cannot move itself; the mover runs outside
them, as the worker account, which owns the delegated cgroup. Past `memory.high` the kernel slows
the builds; past `memory.max` it kills one build process, and the host and its other sessions run
on. On macOS, and on a service without delegation, the mover ends at once and builds share the
host's limits.

The mover also reports, every five seconds, to the journal: when the full memory pressure of `main`
(the ten-second average) reaches 5%, when the some pressure of `builds` reaches 50%, when either falls
back below, and each build process the kernel killed at `memory.max`. It reports a change, never a
state that stays, so a journal alert on these lines needs no rate limit.
`OMNIFLEET_MAIN_PRESSURE_FULL` and `OMNIFLEET_BUILD_PRESSURE_SOME` set the two thresholds. It polls
instead of using kernel pressure triggers, which an unprivileged account may only set with windows
that are a multiple of two seconds.

Cargo itself is bounded too. `hosts/setup.sh` writes three Cargo settings into `worker.env`, and
every worker profile lets them through its sandbox (`env_passthrough`): `CARGO_BUILD_JOBS`, a
quarter of the host's cores and at least two, so one session's build no longer starts a `rustc` per
core; and `CARGO_PROFILE_DEV_DEBUG` and `CARGO_PROFILE_TEST_DEBUG` set to `line-tables-only`, which
keeps file and line in backtraces and shrinks the objects the linker holds in memory. Settings from
the environment override a repository's own profiles, so a worker's build can differ from CI there;
the implementer instructions say so. No `RUSTFLAGS` is set: it would change every crate's hash.
`scripts/rust-measure.sh` measures what these settings cost and save on real repositories: wall
time and peak memory of a cold build and of a rebuild after one touched file, with Cargo's defaults,
with the fleet's settings and, with `--linkers`, with mold or wild; with `--analyzer` also the
memory of `rust-analyzer analysis-stats`.

## Delegation

Delegation is Omnigent's own. Each coordinator's bundle (`fleet-supervisor` on Claude Code,
`fleet-supervisor-vibe` on Vibe) declares every worker profile as a
sub-agent (`tools.agents`, with the workers under `agents/<profile>/`), so the coordinator starts
a worker with `sys_session_send`, passing the task, the model and the effort, and the worker shows
in the Subagents panel. `spawn: true` adds `sys_session_create`, which starts a registered
`fleet-*` agent on another host: heavy work goes to the desktop when it is online, and otherwise
runs on the coordinator's own host.

What the fleet adds is the routing: `omnifleet resolve` picks the worker and its model from
`policy/chains.yaml` and the live catalog, and the coordinator's `fleet-routing` skill says when
to delegate, how to brief a worker and how a critique stays on another vendor. Public work
starts on the free pool; `--harness` and `--route` let the coordinator run any role on any worker
harness. Pi's models are listed in the host config, so `sys_list_models` offers them; OpenCode
lists none before a session starts.

### The coordinator on Vibe

`fleet-supervisor-vibe` gets what the Claude one gets: Omnigent's session tools with every worker,
the `fleet-routing` skill, the worker account's own skills (`~/.claude/skills`) and instructions
(`~/.claude/CLAUDE.md`), and an unconfined shell with `git`, `gh` and `omnifleet`. It does not get
Claude Code's plugins. Two things differ:

- It asks. A Vibe worker runs its tools without asking because its sandbox confines it. The
  coordinator has no sandbox, so each tool Vibe wants approved shows as a card in the session. Vibe
  can remember an answer for the session. Starting a worker asks too. The Omnigent tools that Claude
  Code and Codex sessions run without a prompt, such as reading a worker's answer, do not ask.
- A critique of its own work names the vendor of the model it ran (`--writer-vendor mistral`), so the
  critic runs on another one.

### The accounts of Vibe

`policy/routes.yaml` lists the accounts of the `vibe` route in the order they are spent, and Vibe's
launcher (`hosts/vibe-acp`) picks one when a session starts: the first that has a key and has not
used its month's Vibe allowance, which Mistral tells without a model call. When Mistral does not
tell, the account is tried. The choice holds for the session: when a plan runs out midway, that turn
ends with Vibe's usage limit and the next session starts on the next account. A model named by its
account, such as `vibe-personal/glm-5.3-flash`, runs on that account whatever the launcher chose.

The route's `default_model` is what the coordinator starts on, and what plain Vibe from the web UI
does: Mistral 5 Flash. `thinking` sets how hard a model thinks wherever it runs, a worker included;
a model without a level there runs on its lowest. Omnigent offers no model choice for Vibe before a
session starts. After the first answer the session's model picker lists every model.

### Model lists

Policy does not hard-code the models of a gateway route. A gateway route declares no `models` and
no `default_model`: the gateway's own listing, the ids under the route's `model_prefix`, is its
model list, and the chains pick a model per delegation by family. Each consumer reads the listing:
`resolve` (`--gateway-models`, or the keys in the worker's secrets directory), `harness-config
opencode` (declares every listed id as an OpenCode model) and `host-config --secrets-dir` (Pi's
allowlist). Where a render cannot reach the gateway (no key, or the gateway is down), a route's
declared `models` still apply and, with none, Pi has no allowlist. A route keeps a static list only where
nothing can be listed: a native route, whose ids `omnifleet models` checks against models.dev, and an
ACP client such as Vibe, whose config declares an alias for each model.

The tests do not read `policy/`. They run on a small synthetic policy under `testdata/policy/` and
assert what the code does with it; one test checks that `policy/` validates and that the committed
bundles are what it renders.

## Deferred

- **Managed sandboxes.** Upstream runs one Kubernetes Job per session in a second namespace, with
  a Role over jobs, pods and secrets. deploy-kit admits a spawned pod only in the process's own
  namespace, and API access only for listed holders. Enabling them needs an estate admission
  decision. The cluster also has no gVisor or Kata runtime class, so a managed sandbox would be a
  plain container.
- **The native client registration.** deploy-kit's `client` block has no matching resource on the
  cluster yet. The server uses a confidential OIDC client registered in auth-api instead.
