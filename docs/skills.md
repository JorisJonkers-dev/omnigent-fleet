# Skills, tools and flows

What Omnigent 0.24.0 offers for a coordinator-and-workers fleet, what the fleet uses, and what it
leaves for later. Sources: the upstream repository at v0.24.0 and its issue tracker; there is
almost no third-party Omnigent ecosystem yet, so upstream's own examples are the proven flows.

## How a session gets skills and tools

- **Bundle skills:** `skills/<name>/SKILL.md` inside the bundle. A bundle skill wins over a host
  skill of the same name.
- **Host skills:** a Claude session picks up the host's skills and enabled plugins from
  `$CLAUDE_CONFIG_DIR` (else `~/.claude`), unless the bundle says `skills: none`. A bundle's
  `skills:` is a filter (`all`, `none`, or a list of names), not a source.
- **Sandboxed Claude sessions get a private home without the host's Claude state.** That is why
  the `supervisor` bundle runs with `sandbox: {type: none}`: it keeps `~/.claude-personal`'s
  skills, plugins and MCP servers, exactly as an interactive session.
- **MCP servers:** in a bundle under `tools: <name>: {type: mcp, command|url, ...}`; inherited from
  the host's Claude, Codex, Cursor and Pi configs unless `~/.omnigent/config.yaml` says
  `mcp: {inherit: false, allow: [...]}` (also per harness under `harness.<id>.mcp`).
- No git-URL skill source exists; skills ship in the bundle or on the host.

## What the fleet uses

| Piece | Where | Why |
|---|---|---|
| `spawn: true` | `supervisor` bundle | Gives the coordinator `sys_session_create` and `sys_session_message`: it launches the `fleet-*` agents on a host (`placement: host` / `same_host` / `managed`) and talks to them, upstream's `polly` pattern |
| The owner's Claude profile | `supervisor`, unconfined | agent-kit's skills (delegate, estate, review, TDD and others), MCP servers and language servers, already curated |
| No inherited skills or MCP | worker bundles | Workers get only what their sandbox allows; they read the envelope and the repository |
| `omnifleet dispatch` | outside Omnigent | Placement and the task envelope, for jobs started by the owner or a script rather than by the coordinator |

## Upstream flows worth adopting next

| Flow | Upstream | Fit |
|---|---|---|
| Cross-vendor review | `examples/polly` skill `cross-review` | A worker on one vendor reviews another's patch before integration. Copy into the supervisor bundle's `skills/` once the fleet is live |
| Fan-out | `examples/polly` skill `fanout` | Parallel read-only scouts (`pi-read-only`) over one question |
| Automations | `POST /v1/scheduled-tasks` (`agent_id`, `prompt`, `rrule`, at least 10 minutes apart) | Scheduled dependency or CI-failure sweeps on `pi-free` against public repositories |
| Policies | server or bundle `policies:`; builtins `cost_budget`, `user_daily_cost_budget`, `max_tool_calls_per_session`, `deny_trivial_to_expensive_model` | A per-session cost budget on `pi-paid-implement`, on top of the gateway's account caps |
| Workflow skill | built-in `workflow` (flag `workflows`) | Multi-step runs with a journal; evaluate after the first month |

## Upstream issues that touch this fleet (open at 2026-12-04)

| Issue | Effect here |
|---|---|
| #14872 | Headless Pi ignores `max_output_tokens`; a truncated turn reports as completed. Checks in the envelope catch it |
| #15583 | Pi host skills not discovered before launch. Workers use no host skills |
| #11719 | opencode-native's own Bash runs outside the OS sandbox. OpenCode profiles are on public repositories only, but the host account still matters: run them as the worker user |
| #11844 | OpenCode ignores `opencode.json` when `opencode.jsonc` exists. Keep one of them in the worker home |
| #13123 | `/health` can stall in a burst of launches, and a liveness probe then restarts the one replica. Watch for restarts in phase 4 |
| #13184, #15951 | Hosts shown offline after a clock step, or a tunnel dropping every five minutes on a machine-client token. Hosts here sign in as the owner |
| #12455 | Requests to the gateway carry no session or agent tag yet, so the gateway attributes spend by credential and model only |
