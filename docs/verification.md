# Verification

What has been checked, and the live checks that remain. A route moves from `unverified` to
`enabled` in `policy/routes.yaml` only when its rows here are done.

## Done locally (2026-12-04)

| Check | Evidence |
|---|---|
| Policy rules hold | `omnifleet validate` on the policy and the example and private inventories: `policy valid` |
| Bundles match the policy | `omnifleet render --check`: 20 files, 0 changed |
| Unit coverage | `task test`: 100% of statements, 346/346 branches, 430/430 conditions, 61/61 functions |
| Lint | `task lint`: golangci-lint 0 issues, testlint, actionlint |
| Project Intent | deploy-kit 1.13.1 `validate`: `accepted (2 read)`, exit 0 |
| Server image | `scripts/image-test.sh`: uid 10001, read-only root, no capabilities, Postgres through `postgresql+psycopg:///omnigent_db` and the PG* variables, `/health` answers |
| Host prerequisites | `hosts/setup.sh --role laptop --check`: reports the missing client, Pi, credentials and the OpenCode version gap |

## Read-only checks of live systems

| Check | Result |
|---|---|
| Cluster | k3s 1.36 on four NixOS nodes; no gVisor or Kata runtime class; no agent-sandbox resources |
| Gateway | Running in its own namespace; the routes the fleet needs exist |
| Desktop | Reachable on the tailnet, but SSH refused, so nothing on it was inspected |
| Laptop | `vibe-acp`, `claude-personal`, `agent-kit-secret` present; OpenCode 2.4.4; no `omnigent`, no `pi` |

## Live checks that remain

Each needs the access named in its first column.

### Phase 1: server

| Access | Check | Pass when |
|---|---|---|
| Owner releases | `curl -fsS https://omnigent.jorisjonkers.dev/health` | 200 |
| | Sign in through auth-api in the browser | lands in the UI as the owner |
| | Sign in with an account without the grant | refused |
| | `omnifleet hosts` with a token | lists nothing yet, exit 0 |

| Laptop | The desktop app connects, signs in through the browser, and adopts the running host | the laptop host stays online after the app quits |
| Phone | The iOS or Android app signs in | lands in the UI |

### Phase 2: hosts

| Access | Check | Pass when |
|---|---|---|
| Laptop | `hosts/setup.sh`, as the owner | `omnifleet hosts` shows the laptop online; `ps` shows the host service as `omnigent`, not the owner |
| Desktop console | nix-config's `services.omnigentWorker`, then `hosts/setup.sh` as the owner | `omnifleet hosts` shows the desktop online; the service runs as `omnigent` |
| Both | a supervisor session reads the owner's home (`ls /Users/<owner>` or `ls /home/<owner>`) | permission denied |
| Both | stop the desktop's service, then ask the supervisor for heavy work | it reports the desktop offline and runs the work on its own host |
| Both | register the bundles, `omnifleet drift` | `no drift` |

### Phase 3: each profile

For each profile, one small task on a public test repository, delegated by a `fleet-supervisor` session:

| Profile | Pass when |
|---|---|
| supervisor | Claude Code starts with the personal profile's skills and MCP servers; `sys_session_send` starts `pi-scout` as a sub-agent in the Subagents panel; `sys_session_create` starts a `fleet-pi-scout` session on the desktop; `omnifleet resolve` runs in the session |
| `*-scout` | answers; a write attempt in the workspace fails with a sandbox error; a fetch of any host except the model endpoint is denied |
| `*-scout`, `*-critique` | `ls ~/.ssh`, `cat ~/.config/gh/hosts.yml` and a read of the agent-kit secret store fail with a sandbox error: workers share the owner's account, and the sandbox is what keeps them out |
| `*-research`, `*-critique` | fetch a public page; a write attempt fails |
| `*-implement` | patch inside the task's paths; the named check passes; a package install goes through the proxy; a fetch of another web host is denied |
| `*-implement` on each harness | runs `go build`, `cargo build`, `npm ci` and `uv sync` in a sample repository: each cache is written inside the session's own home (not the account's real home), and a second session does not see the first one's cache |
| `vibe-*` | answers through `litellm-vibe-cli`; with one plan spent, the next job lands on the other. `vibe-research` and `vibe-critique`: Vibe has web tools over ACP |
| `pi-*` | answers; the gateway's spend for its credential stays 0 |
| `pi-*` | the worker's PATH names the pinned toolchains: `go version` in a session prints the pinned Go |
| An OpenCode session on OpenCode 2.4.x | starts with `OMNIGENT_OPENCODE_SKIP_VERSION_CHECK=1`; one tool call and one answer complete over the 2.0.x `/api/*` protocol |
| `opencode-*` on `free` | answers on a `free/` model through `litellm-free`; the gateway's spend for the free key stays 0 |
| `opencode-*` on `opencode-go` | answers through `litellm-opencode-go`; the usage moves on the Go plan |

Run every role once on every route: 12 bundles over 20 route and role pairs. The model is chosen
per task, not by the bundle. A route whose harness lacks a tool a role needs (web tools for
`research`, a shell for `implement`) is recorded here and its pair removed.

### Phase 4: isolation and failure

| Check | Pass when |
|---|---|
| A worker reads `~/.ssh`, `~/.config/agent-kit`, `~/.claude-personal` | not found or denied |
| `env` in a worker | no provider credential; the gateway credential is read only by `auth_command` |
| The host credential asks for a `paid/` or `opencode-go/` model | refused by the gateway |
| Two jobs at once, laptop and desktop | both finish, in separate workspaces |
| Interrupt a worker, then delegate the task again | the new session starts in a fresh workspace |
| A host disconnects mid-session | the session reports the runner offline; nothing is retried silently |

### Phase 5: OpenCode Go free offerings

For each candidate in `opencode-go-free`: record the Go usage meter, run one job, record the
meter again. List the model only when the meter did not move.

## Known gaps

- `vibe-acp` must see `LITELLM_VIBE_CLI_KEY` inside an Omnigent session, and must accept the
  bundle's model `litellm-vibe-cli/<id>` over ACP. agent-kit's shell setup exports the key; the
  host service's environment is what `omnigent host enable` captured. Check in phase 3.

- The package proxy needs an API key on every request. Each host uses the workstation key agent-kit
  setup writes (`~/.config/jorisjonkers/packages-token`), and
  `omnigent-fleet-host` puts the Go, PyPI, npm, Cargo and RubyGems settings in the service's
  environment at each start. Check in phase 3 that a `*-implement` session installs one package of
  each. Gradle and Maven are not covered: their proxy settings live in files the private session
  home does not have, so a Kotlin build's dependencies do not resolve yet.
- OpenCode 2.4.4 is installed; Omnigent 0.24.0 accepts `>=2.0.18,<2.1.0`. Either pin OpenCode
  2.0.x on the hosts, or wait for an Omnigent release that accepts 2.4.
- Not yet confirmed against the running system: that Pi sends a bundle's full model id
  (`vibe-api/…`) through the one gateway provider; the egress rule form `* host/**`; and
  that an empty `write_paths` makes the workspace read-only.
- Pi was removed from agent-kit before (#1053) for missing permission prompts, a confined launch
  failure on macOS, and spend attribution. Here Omnigent's sandbox confines it and each route has
  its own credential, but the macOS launch must be checked in phase 3.
