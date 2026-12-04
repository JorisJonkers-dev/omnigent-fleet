# Gateway credential (agent-kit)

One new entry under `litellm.routes` in `registry/estate-tooling.yaml`. agent-kit setup issues a
credential per machine and stores it in that machine's secret store as `OMNIGENT_GATEWAY_KEY`.
Revoking one machine's credential affects nothing else; the legacy credentials are unchanged.

```yaml
    # The Omnigent fleet's Pi routes (JorisJonkers-dev/omnigent-fleet, policy/routes.yaml): the
    # Mistral API pool and the free pool, nothing else. The model prefix selects the
    # account and the account caps here are authoritative, so one credential per machine is
    # enough. No `paid`, `auto` or `canonical`: nothing billable is reachable as a fallback.
    - agent: omnigent
      key_env: OMNIGENT_GATEWAY_KEY
      budget_eur: null
      budget_duration: null
      data_scope: any
      models: ["vibe-api/*", "free"]
      providers: []
```

`vibe-api/*` names the wildcard deployment directly, as the `local` key names `local/*`. Once the
staged gateway change ([litellm-vibe-pools.md](litellm-vibe-pools.md)) is in, it spans both API
accounts. That is open-source LiteLLM; only access groups *on*
wildcard models and JWT sign-in need the Enterprise licence, and neither is used.

`data_scope: any` because the credential serves private work through the API accounts. Keeping
public-only work on `free/` models is the bundles' job: each bundle pins its model, and
placement refuses a public-only profile for a private repository.
