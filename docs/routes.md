# Route migration

How each entitlement moves from the current agent-kit model gateway to the fleet. The old path
stays installed and working until the owner retires it, so every row can be rolled back on its
own.

| Entitlement | Today | In the fleet | Status |
|---|---|---|---|
| Claude (personal) | Interactive `claude-personal`; gateway client `claude-personal` | `supervisor` on Claude Code, through the worker's `claude` launcher (route `claude`) | unverified |
| Vibe plans (personal and Study) | Gateway step `vibe-plan`, accounts `vibe-study` then `vibe`, chosen by the client | `vibe-*` profiles and `supervisor-vibe`: Vibe over ACP (`vibe-acp`), straight at Mistral with each plan's own key; the launcher takes Study, then personal | unverified |
| Mistral API (personal and Study) | OpenCode, gateway step `vibe-api`, accounts chosen by the client | The `vibe` route's last account, once both plans are spent: the gateway's `vibe/<model>`, which sends the two Vibe keys as API use and falls back to `vibe-api/<model>`, each account under its own cap. Pi's route `vibe-api` is disabled | unverified |
| Free pool on Pi | none | `pi-*`: Pi, model prefix `free/`, on `LITELLM_OMNIGENT_KEY` (public-only) | unverified |
| Free pool | OpenCode, gateway step `free-proxy` | `opencode-*`: OpenCode on `litellm-free` (`free/<model>`, Zen's free models among them), with its own public-only key | unverified |
| OpenCode Zen free | OpenCode, gateway step `free-zen` | disabled: it needs OpenCode's own sign-in; the free pool serves Zen's free models | disabled |
| OpenCode Go | OpenCode through the gateway's key, step `go` | `opencode-*`: OpenCode on `litellm-opencode-go` (`opencode-go/<model>`), with its own key | unverified |
| OpenCode Go free offerings | none | `opencode-go-free`: disabled until each model's billing is verified | disabled |
| Codex | Codex CLI | the worker account signs Codex in to the owner's personal ChatGPT account; no route uses it yet | planned |
| Local model server | gateway step `local` | Pi, disabled (no GPU server) | disabled |

A route becomes `enabled` only after its smoke test and quota evidence are in
[verification.md](verification.md).

## What changes for each entitlement

- **Subscriptions stay on their own client.** The Vibe plans run only in Vibe, the Go plan only in
  OpenCode, and Claude only in Claude Code. That is what the subsidised access covers.
- **Everything but a client's own account goes through the gateway.** Claude (and Codex) use their
  account sign-ins and Vibe its plans' keys; OpenCode and Pi reach their models through LiteLLM,
  which holds the provider keys and the caps.
- **A Vibe plan never goes through the gateway.** Mistral counts a Vibe key that a third-party tool
  sends as API use: on 2026-12-29 the same key answered in Vibe and was refused through the gateway
  with 402 `billing_api_budget_exhausted`.
- **One gateway key per harness.** A key cannot tell which client calls it, so each harness of a
  host has its own: Pi `LITELLM_OMNIGENT_KEY` (`free`, public-only), OpenCode
  `LITELLM_OMNIGENT_OPENCODE_KEY` (`opencode-go`) and `LITELLM_OMNIGENT_FREE_KEY` (`free`,
  public-only), Vibe `LITELLM_OMNIGENT_VIBE_KEY` (`vibe` and `vibe-api`, once both plans are spent). Each reaches its groups and nothing
  else; the model prefix selects the account.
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
4. **Remove the profile** from the host's inventory entry and rerun `hosts/setup.sh`.
5. **Take the server down:** pause the `omnigent` Project with the estate rollback procedure.
   No other Project depends on it.
