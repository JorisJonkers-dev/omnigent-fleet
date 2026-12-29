# Inventory of what the fleet reuses

Collected read-only on 2026-12-04. No secret values were read or recorded; only names.

## From agent-kit

| Piece | Used for |
|---|---|
| `hosts/claude` | The coordinator, and the worker's `claude`: the default `~/.claude`, signed in with the subscription's token |
| `vibe-acp` | Vibe over ACP on the personal Vibe sign-in |
| `litellm-vibe-cli` in the Vibe home | Vibe's gateway provider on agent-kit's existing Vibe credential; Mistral bills it as API use, so the `vibe` route does not use it |
| `agent-kit-secret get NAME` | Reads a credential from the macOS Keychain or libsecret; Pi's `auth_command` |
| The coordinator's profile | Its skills, MCP servers, plugins and language servers are used as installed; the supervisor bundle inherits them |
| The key registry | Where the fleet's gateway credentials are declared and issued (agent-kit `registry/estate-tooling.yaml`, route `omnigent`: one `LITELLM_OMNIGENT_KEY` per machine, `free` only, public-only) |

## Lessons taken from agent-kit and the gateway

- **Free never falls back to paid.** agent-kit enforces it per gateway step; here a profile
  cannot mix pricing, and a costless route can name only a prefix that never bills.
- **Few credentials.** Account caps and spend already live in the gateway per account, so the
  fleet needs one credential per machine, not one per route.
- **Isolation at the OS boundary.** agent-kit moved every worker into a sandbox after a delegate
  escaped its working tree. Omnigent's sandbox plays that role here, per session.
- **Subscriptions run on their own client.** The gateway already gives the Vibe plan only to the
  Vibe CLI; the fleet applies the same rule to every subscription.
- **Generated configuration is checked, not trusted.** agent-kit and the gateway both test their
  rendered config in CI; here `render --check` and `drift` do the same for bundles.

## Not reused

- **Docker Sandboxes (sbx)** as the worker backend: Omnigent's own sandbox replaces it for fleet
  sessions. agent-kit's gateway keeps using sbx.
- **The gateway's step chains** (fallback across accounts): a profile's routes play that role, but
  only within one pricing and data scope.

## Clients on the laptop

| Client | State |
|---|---|
| `omnigent` | not installed |
| `pi` | not installed |
| `opencode` | 2.4.4, outside Omnigent 0.24.0's accepted range |
| Vibe | installed, both ACP launchers present |
| Claude Code | installed, personal profile present |

The desktop could not be inspected: SSH was refused.
