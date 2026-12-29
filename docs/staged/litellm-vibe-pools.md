# One `vibe/` and one `vibe-api/` pool (litellm)

> The `vibe/` half is superseded: Mistral bills a Vibe key that comes through the gateway as API
> use, so the fleet's Vibe uses the plans directly ([routes.md](../routes.md)). The `vibe-api/` pool
> stays the last account.

Today `vibe/*` serves only the personal plan and `vibe-api/*` only the personal API account; the
Study accounts have their own prefixes, and the client chooses between them. The fleet names one
route each, so the gateway should do the choosing.

Add the Study account as a second deployment of each wildcard group in `config/config.yaml`, at
the same `order`, so the router spreads requests over both and a 402 or 429 cools the spent one
down and moves to the other:

```yaml
  - model_name: vibe/*
    litellm_params: { model: mistral/*, litellm_credential_name: vibe }
    model_info: { account: vibe, health_check_model: mistral/mistral-small-latest }
  - model_name: vibe/*
    litellm_params: { model: mistral/*, litellm_credential_name: vibe-study }
    model_info: { account: vibe-study, health_check_model: mistral/mistral-small-latest }
  - model_name: vibe-api/*
    litellm_params: { model: mistral/*, litellm_credential_name: vibe-api }
    model_info: { account: vibe-api, health_check_model: mistral/mistral-small-latest }
  - model_name: vibe-api/*
    litellm_params: { model: mistral/*, litellm_credential_name: vibe-study-api }
    model_info: { account: vibe-study-api, health_check_model: mistral/mistral-small-latest }
```

`vibe-study/*` and `vibe-study-api/*` stay, so a caller can still pin one account. Each account
keeps its own cap (`account_budget.py`), which the router's budget check enforces per deployment.

To check before merging:
- The router balances two deployments of one wildcard `model_name` the same way it does a
  canonical group, and cools a wildcard deployment on a 402 or 429. The generated file sets
  explicit cooldown policies for its groups; these static entries may need the same.
- agent-kit's `vibe-plan` and `vibe-api` steps still try both accounts themselves; with this change
  their first attempt already balances, which does no harm.

Revert: delete the two added entries.
