# Skills, tools and flows

What Omnigent 0.24.0 offers for a coordinator-and-workers fleet, what the fleet uses, and what it
leaves for later. Sources: the upstream repository at v0.24.0 and its issue tracker; there is
almost no third-party Omnigent ecosystem yet, so upstream's own examples are the proven flows.
Skills themselves come from large community collections and one of our own; see "Community skills
instead of our own" and "Routing".

## How a session gets skills and tools

- **Bundle skills:** `skills/<name>/SKILL.md` inside the bundle. A bundle skill wins over a host
  skill of the same name.
- **Host skills:** a Claude session picks up the host's skills and enabled plugins from
  `$CLAUDE_CONFIG_DIR` (else `~/.claude`), unless the bundle says `skills: none`. A bundle's
  `skills:` is a filter (`all`, `none`, or a list of names), not a source.
- **Sandboxed Claude sessions get a private home without the host's Claude state.** That is why
  the `supervisor` bundle runs with `sandbox: {type: none}`: it keeps the worker's `~/.claude`
  skills, plugins and MCP servers, exactly as an interactive session.
- **MCP servers:** in a bundle under `tools: <name>: {type: mcp, command|url, ...}`; inherited from
  the host's Claude, Codex, Cursor and Pi configs unless `~/.omnigent/config.yaml` says
  `mcp: {inherit: false, allow: [...]}` (also per harness under `harness.<id>.mcp`).
- No git-URL skill source exists; skills ship in the bundle or on the host.

## What the fleet uses

| Piece | Where | Why |
|---|---|---|
| `tools.agents` | `supervisor` bundle | Every worker profile is a declared sub-agent under `agents/<profile>/`: the coordinator starts one with `sys_session_send` (task, model, effort), reads it with `sys_session_get_history`, and sees it in the Subagents panel. Upstream's `polly` pattern, without its commit trailer |
| `spawn: true` | `supervisor` bundle | Adds `sys_session_create`: the coordinator starts a registered `fleet-*` agent on another host (`placement: host`), for heavy work on the desktop |
| The owner's Claude profile | `supervisor`, unconfined | agent-kit's skills (delegate, estate, review, TDD and others), MCP servers and language servers, already curated |
| No inherited skills or MCP | worker bundles | Workers get only what their sandbox allows; they read the task and the repository |
| `rust-build-hygiene`, `rust-memory-efficient` | `skills/`; shipped in the `*-implement` bundles (both), the `*-critique` bundles (memory) and `supervisor` (both) | Our own, because no community skill covers a build host that many sessions share (#67, #68). A sub-agent under `supervisor/agents/` ships none, because Claude Code takes every Markdown file there for a subagent, so the implementer instructions carry the main rules. Whether a Pi, OpenCode or Vibe worker loads a bundle skill is still to be confirmed; the instructions don't depend on it |

## Routing

The coordinator routes each task itself (`skills/fleet-routing`). The layers:

- **Bundles** are static permission shapes: what a role may touch and reach. They are generated
  from `policy/` and pin no model.
- **The coordinator** decides, per task, which role does it: a small task stays with it, evidence
  goes to a scout, documentation to a researcher, a scoped change to an implementer, a diff to a
  critic.
- **`omnifleet resolve`** picks the model. It walks `policy/chains.yaml` against the live models.dev
  and gateway catalogs and prints `{route, harness, profile, model, vendor, effort, skipped}`. The
  coordinator resolves before every delegation and never names a model id from memory. It takes the
  repository's `--visibility` (`public`, `private` or `unknown`, and unknown counts as private) and,
  for a critique, the writer's vendor.
- **Omnigent** starts the worker: `sys_session_send` with the profile as `agent` and resolve's
  `model` and `effort` in `args`. Resolve already refused what may not run: a public-only route
  for a private repository, and a critique model of the writer's vendor. Vendor names compare in
  any case; `anthropic` names the coordinator's own work.

`.github/workflows/catalog.yml` runs daily. It downloads models.dev's api.json, checks every model
id the policy names against it, and resolves every role for a public and a private repository,
with a critique resolved once per vendor of the implement chain's families (glm, mistral,
deepseek). A model the policy names that is gone, deprecated or has no tool calls, or a role that
resolves to nothing, fails the run.

Skills from community collections are vendored at a recorded upstream commit and updated by pull
request. They never update themselves.

## Upstream flows worth adopting next

| Flow | Upstream | Fit |
|---|---|---|
| Cross-vendor review | `examples/polly/skills/cross-review` | A reviewer from another vendor gets only the diff and the contract. It turns blocking issues into fix tasks and loops until the diff is clean. Add it to the supervisor bundle once the fleet is live |
| Fan-out | `examples/polly/skills/fanout` | Parallel read-only scouts (`*-scout`) on one question, each in its own worktree |
| Investigate | `examples/polly/skills/investigate` | Delegated debugging that reports back without editing |
| Report-only audit | `examples/sentinel` | A sandboxed, read-only security audit agent; a template for a `*-critique` audit job |
| Automations | `POST /v1/scheduled-tasks` (`agent_id`, `prompt`, `rrule`, at least 10 minutes apart) | Scheduled dependency or CI-failure sweeps on `pi-free` against public repositories |
| Workflow skill | built-in `workflow` (flag `workflows`) | Multi-step runs with a journal; evaluate after the first month |

The fleet sets no per-profile limits on turns, minutes or spend, and no Omnigent cost-budget
policies. Upstream recommends none, and its examples set none. A job may still name a turn or
minute limit in its task. Spend is capped per account in the gateway.
Upstream budgets also react only after the fact: #7359 is a sub-agent loop that reached $379 on
a $100 limit.

## Community skills instead of our own

The fleet takes its skills from large, maintained collections. Each one updates through its own
marketplace or package, so nobody here writes or maintains a copy. All were checked on 2026-12-04
(stars and last push are from the GitHub API).

| Collection | Stars, last push, licence | Covers | Harnesses and updates |
|---|---|---|---|
| [obra/superpowers](https://github.com/obra/superpowers) | 332k, 2026-11-28, MIT | TDD, systematic debugging, verification before completion, brainstorming, writing and executing plans, parallel sub-agents, requesting and receiving review | Claude Code through `claude-plugins-official` (updates itself); Pi with `pi install git:github.com/obra/superpowers`; OpenCode and Codex have their own installers. One curator, not open to new skills |
| [mattpocock/skills](https://github.com/mattpocock/skills) | 339k, 2026-12-03, MIT | Two-axis code review in parallel sub-agents, TDD, diagnosing bugs, research, grilling, spec to tickets, `implement-spec` fan-out | Claude Code and Codex plugins update themselves; other harnesses through `npx skills add mattpocock/skills -a pi` or `-a opencode` |
| [garrytan/gstack](https://github.com/garrytan/gstack) | 142k, 2026-12-04, MIT | `/review` panel with a second-vendor reviewer, `/qa`, `/build-check`, a destructive-command guard, parallel worktree crews | Claude Code and Codex in full, OpenCode experimental, no Pi. The second reviewer shells out to the other vendor's CLI |
| [wshobson/agents](https://github.com/wshobson/agents) | 43k, 2026-12-02, MIT | 185 skills and 199 agents generated per harness: orchestration, code review, debugging | Claude Code marketplace; `make install-pi` and `make install-opencode` (updated by `git pull`) |
| [anthropics/skills](https://github.com/anthropics/skills) | 204k, 2026-12-03 | The SKILL.md format and `skill-creator`; no workflow skills | Claude Code marketplace |
| [vercel-labs/skills](https://github.com/vercel-labs/skills) (`npx skills`) | 42k, 2026-12-04, MIT | Installs any skill repository into Pi, OpenCode, Codex, Claude Code and others, with a committed `skills-lock.json` | `npx skills update` from a scheduled job |

Essentials:

- **Coordinator:** superpowers and mattpocock/skills, as the owner's Claude profile already
  installs them, plus Polly's `cross-review` and `fanout` from upstream. Overlapping triggers
  compete, so do not add gstack's review or brainstorming skills on top.
- **Pi and OpenCode workers:** only the fleet's own Rust skills, by role. When a profile needs a skill, pin it with
  `npx skills` and its lockfile into the host account's `~/.agents/skills`, which Pi, OpenCode
  and Codex all read. Pi also reads `.agents/skills` in the repository.
- **Vibe:** Vibe reads SKILL.md folders from the `skills` folder of its home. The launcher links the worker
  account's `~/.claude/skills` there when it can read them: the coordinator on Vibe can, a worker's sandbox cannot.
- **Cross-model review through the gateway:** no maintained collection does this over an
  OpenAI-compatible endpoint. gstack and
  [Dzazaleo/adversarial-review-skills](https://github.com/Dzazaleo/adversarial-review-skills)
  (5 stars) call the other vendor's CLI instead. Polly's `cross-review` spawns an Omnigent
  sub-agent, so it already works with any profile, the gateway's included.

## Monitoring

Omnigent 0.24.0 has no Prometheus endpoint. Upstream closed the request (#1053) as not planned.
What exists:

| Signal | Source | Use |
|---|---|---|
| Server up | `GET /health` | The deployment's probes and an uptime check |
| Hosts online | `GET /v1/hosts` (`omnifleet hosts`) | Alert when a host in the inventory is offline |
| Spend and tokens | the web UI's Usage page | Per harness and model |
| Traces | opt-in OpenTelemetry through MLflow tracing (`omnigent/runtime/telemetry.py`); `designs/OBSERVABILITY.md` is still "Proposed" | Later, through an OTLP collector |
| Host logs | `~/.omnigent/logs` on each host | Debugging a host |
| Gateway | LiteLLM's Prometheus metrics, by key alias and model group, and its Grafana dashboard | Spend and errors per host credential; the gateway already exports these |

The cheapest useful monitor is a scheduled `omnifleet hosts` against the inventory, plus the
gateway's existing dashboards. That needs no change to Omnigent.

## Fleet patches to Omnigent

The fleet doesn't contribute to Omnigent's own repository. It fixes what it needs in the installed
client instead: `hosts/setup.sh` applies every patch in `hosts/patches/omnigent` after installing
Omnigent, and `task patches` checks in CI that each one still fits the pinned `OMNIGENT_VERSION`.
Each patch file says what it fixes.

| Patch | Fixes |
|---|---|
| `0001-acp-mcp-sandbox-grants` | Vibe workers had no Omnigent tools: the tool relay (`serve-mcp`) Vibe starts in its own sandbox could not import (no writable temp folder), had no access to its bridge and socket folders, and on NixOS lacked `NIX_LD`. The sandbox gets only that session's relay folders, never the shared root that holds other sessions' tokens |
| `0002-bwrap-shell-request-nix-ld` | On NixOS a sandboxed shell started as an isolated Bubblewrap request died before it ran ("Shell request init did not publish readiness"): its launcher dropped `NIX_LD` |
| `0003-acp-vibe-tool-names` | Vibe could not use an Omnigent tool it asks approval for, so its coordinator started no worker: Omnigent did not know the name Vibe gives the tool and refused without asking. Policies and the user now decide, and the tools native sessions run without a prompt run without one |

When a version bump no longer fits a patch, `task patches` fails on the bump's pull request: rebase
the patch on the new release, or delete it if that release fixed the bug.

## Upstream issues that touch this fleet (open at 2026-12-04)

| Issue | Effect here |
|---|---|
| #14872 | Headless Pi ignores `max_output_tokens`; a truncated turn reports as completed. The checks the coordinator runs catch it |
| #15583 | Pi host skills not discovered before launch. Workers use no host skills |
| #11719 | opencode-native's own Bash runs outside the OS sandbox. OpenCode profiles are on public repositories only, but the host account still matters: run them as the worker user |
| #11844 | OpenCode ignores `opencode.json` when `opencode.jsonc` exists. Keep one of them in the worker home |
| #13123 | `/health` can stall in a burst of launches, and a liveness probe then restarts the one replica. Watch for restarts in phase 4 |
| #13184, #15951 | Hosts shown offline after a clock step, or a tunnel dropping every five minutes on a machine-client token. Hosts here sign in as the owner |
| #12455 | Requests to the gateway carry no session or agent tag yet, so the gateway attributes spend by credential and model only |
| #5563 (closed) | `omni host enable` on macOS once starved Claude sessions under load. Check the laptop's service after upgrading |
