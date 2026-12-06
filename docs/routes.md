# Route migration

How each entitlement moves from the current agent-kit model gateway to the fleet. The old path
stays installed and working until the owner retires it, so every row can be rolled back on its
own.

| Entitlement | Today | In the fleet | Status |
|---|---|---|---|
| Claude (personal) | Interactive `claude-personal`; gateway client `claude-personal` | `supervisor` on Claude Code, through the `claude-personal` launcher | unverified |
| Vibe plans (personal and Study) | Gateway step `vibe-plan`, accounts `vibe-study` then `vibe`, chosen by the client | `vibe-*` profiles: Vibe over ACP (`vibe-acp`) on `litellm-vibe-cli`; the gateway balances both plans | unverified |
| Mistral API (personal and Study) | OpenCode, gateway step `vibe-api`, accounts chosen by the client | Pi, model prefix `vibe-api/`; the gateway balances both accounts, each under its own cap | unverified |
| Free pool | OpenCode, gateway step `free-proxy` | disabled: the Pi gateway credential holds `vibe-api` only; free rungs run on OpenCode Zen | disabled |
| OpenCode Zen free | OpenCode, gateway step `free-zen` | `opencode-zen-*`: OpenCode's own provider, `-free` ids only | unverified |
| OpenCode Go | OpenCode through the gateway's key, step `go` | `opencode-go-*`: OpenCode's own Go sign-in | unverified |
| OpenCode Go free offerings | none | `opencode-go-free`: disabled until each model's billing is verified | disabled |
| Codex | Codex CLI | not in the fleet | out of scope |
| Local model server | gateway step `local` | Pi, disabled (no GPU server) | disabled |

A route becomes `enabled` only after its smoke test and quota evidence are in
[verification.md](verification.md).

## What changes for each entitlement

- **Subscriptions stay on their own client.** The Vibe plans run only in Vibe, the Zen free
  models and the Go plan only in OpenCode, and Claude only in Claude Code, each signed in to its
  own account. That is what the subsidised access covers.
- **One gateway credential per machine.** All Pi routes of a host share it; the model prefix
  (`vibe-api/`, `free/`) selects the entitlement; the gateway balances its accounts and keeps
  each account's cap and spend apart. The credential reaches those two and nothing else.
- **No paid fallback from a free route.** A free profile has only free routes. When they refuse,
  the job fails; it does not move to a paid route.

## Rollback

Per entitlement, from the fastest to the most complete:

1. **Stop delegating** to the profile: set its route `status: disabled` and re-render, so resolve
   skips it. Running sessions finish.
2. **Stop a host:** `omnigent host disable` on that host stops its service. The legacy gateway
   still works there, because nothing of it was removed.
3. **Revoke a machine's gateway credential** (`LITELLM_OMNIGENT_KEY`). The legacy credentials
   are separate, so the old routes keep working.
4. **Remove the profile** from the host's inventory entry and rerun `hosts/install.sh --apply`.
5. **Take the server down:** pause the `omnigent` Project with the estate rollback procedure.
   No other Project depends on it.
