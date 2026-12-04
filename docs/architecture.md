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
  because the registry of connected runners is in memory.
- **Sign-in.** OIDC against auth-api, as Grimoire does. The edge is anonymous, and the server
  enforces sign-in itself, so CLI hosts and WebSockets work without a forward-auth hop.
- **Connected hosts.** The desktop and the laptop each run `omnigent host` as a per-user service,
  for the account that runs the workers. Every session runs in Omnigent's OS sandbox on that
  host: bubblewrap on Linux, Seatbelt on macOS.
- **Managed sandboxes** on the cluster are designed in but disabled. See "Deferred" below.
- **Clients.** The web UI is served by the server itself; the macOS desktop app and the mobile
  apps sign in through the same OIDC client ([clients.md](clients.md)).
- **The coordinator** is the `supervisor` bundle: Claude Code with the owner's profile, unconfined,
  with `spawn: true` so it starts and messages worker sessions itself ([skills.md](skills.md)).

## Configuration ownership

| Owner | Holds |
|---|---|
| This repository | Routes, profiles, placement, the generated bundles, host config, the server's Intent |
| `omnigent-fleet-private` | The inventory: host names, host ids, sandboxes, workspace roots |
| agent-kit | The client launchers (`claude-personal`, `vibe-acp`) and the Vibe home's gateway provider, the secret store reader `agent-kit-secret`, and the coordinator's profile: its skills, MCP servers, plugins and language servers |
| The model gateway | Upstream provider credentials, account caps and model mapping, for the routes that use it |

No raw provider credential is in this repository, in a bundle, or in a host config. A host holds
exactly one gateway credential, `OMNIGENT_GATEWAY_KEY`, in its secret store; its config names
only the command that reads it. Subscriptions hold none: they use their client's own sign-in.

The gateway is a single Omnigent `providers` entry per host. Every Pi bundle pins a full model id
such as `vibe-api/mistral-medium` or `free/glm-5.3-flash`, so the bundle, not the host,
chooses the account. Simpler designs were checked and rejected: Omnigent 0.24.0 has no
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

Where a job runs is a separate decision, made by placement. A route never names a host.

The routes and their harnesses follow the owner's rules:

| Route | Harness | Why there |
|---|---|---|
| `claude-personal` | Claude Code | The account's own sign-in; no API key |
| `vibe` | Vibe over ACP | Both plans; the gateway balances them and moves to the other when one is spent |
| `opencode-zen`, `opencode-go`, `opencode-go-free` | OpenCode | Zen's free models and the Go plan are served only to OpenCode |
| `vibe-api` | Pi | Both Mistral API allowances, balanced the same way; not tied to a client |
| `free` | Pi | The general free pool; Pi suits it best |
| `local` | Pi | Disabled: the desktop's GPU model server is gone |

Codex is not in the fleet yet.

## Profiles

A profile is what a worker may do. Its routes are in preference order, and all of them share
harness, pricing and data scope, so moving to the next route never changes who pays, what runs,
or what data may leave. `omnifleet validate` refuses a mix.

| Profile | Routes | Access | Network |
|---|---|---|---|
| `supervisor` | claude-personal | write-assigned, integrates | web |
| `pi-read-only` | vibe-api | read-only | inference |
| `pi-read-web` | vibe-api | read-only | web |
| `pi-paid-implement` | vibe-api | write-assigned | packages |
| `pi-free` | free | write-assigned | packages |
| `vibe` | vibe | write-assigned | packages |
| `opencode-zen-free` | opencode-zen | write-assigned | packages |
| `opencode-go` | opencode-go | write-assigned | packages |
| `opencode-go-free` | opencode-go-free (disabled until billing is verified) | write-assigned | packages |

Profiles on a `public` data-scope route (`pi-free`, `opencode-zen-free`, `opencode-go-free`) may
work only on public repositories. Placement refuses them for a private repository. No profile
works on employer repositories: the fleet runs on self-hosted infrastructure.

## Isolation

Isolation is enforced at the OS boundary. Tool selection chooses capabilities; it never confines.

- `access: read-only` gives the sandbox no writable path. `write-assigned` makes the workspace
  writable. The task envelope names the paths a patch may touch, and integration refuses a patch
  outside them.
- `network: inference` allows only the route's model endpoint. `packages` adds the package proxy
  and GitHub reads. `web` allows any host. Egress outside the list is denied by Omnigent's proxy.
- Each session starts in a fresh workspace, `<workspace_root>/<task id>-<UTC timestamp>`. A
  restart is a fresh session, never a resume of a half-written tree.
- The workers' account on the desktop is a dedicated user, so the sandbox's reads of `$HOME` see
  no owner credentials.

## Placement

`policy/placement.yaml` gives each job kind its preferred hosts and its fallbacks:

| Kind | Prefers | Falls back to |
|---|---|---|
| `heavy` | desktop | managed |
| `short` | laptop, desktop | managed |
| `portable` | managed | desktop, laptop |

`omnifleet plan` prints the decision and the reason each host was passed over: not in the
inventory, disabled, not registered, or offline. Every host runs every profile and takes any
number of sessions; the owner decides what to start where. A fallback is always reported;
`--no-fallback` refuses instead. A host that loses its connection does not stop being used by
the server's sessions. Placement only avoids it for new work.

## Task envelope

Every job carries an envelope (`internal/task`): id, repository, a full 40-character base commit,
branch, goal, paths, checks, and optional limits on turns and minutes. A writing job must name its paths
and checks. `dispatch` checks the envelope against the profile's access before it creates a
session, and sends the envelope as the first message.

## Deferred

- **Managed sandboxes.** Upstream runs one Kubernetes Job per session in a second namespace, with
  a Role over jobs, pods and secrets. deploy-kit admits a spawned pod only in the process's own
  namespace, and API access only for listed holders. Enabling them needs an estate admission
  decision. The cluster also has no gVisor or Kata runtime class, so a managed sandbox would be a
  plain container.
- **The native client registration.** deploy-kit's `client` block has no matching resource on the
  cluster yet. The server uses a confidential OIDC client registered in auth-api instead.
