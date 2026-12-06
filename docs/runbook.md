# Runbook

Each section names its preconditions. Steps marked **owner** need the owner's authorization:
production credentials, billing, or estate changes.

## 1. First deployment of the server

1. **Owner:** release auth-api with the `omnigent` OIDC client ([staged/auth-api-client.md](staged/auth-api-client.md)).
2. **Owner:** in the estate repository, run `bootstrap/secrets.sh --only omnigent`. It writes the
   client secret to both `secret/auth-api` (`auth.clients.omnigent.secret`) and
   `secret/omnigent/omnigent` (`oidc_client_secret`), mints `oidc_cookie_secret` where it is
   missing, reads both back and restarts auth-api when its copy changed. Re-running it changes
   nothing that is already right.
3. **Owner:** add `omnigent` to the estate's `participants.yml` ([staged/estate-participant.md](staged/estate-participant.md)).
4. Merge to `main`. release-please opens a release PR; merging it tags `vX.Y.Z`, and
   `publish.yml` builds the image, tests it, and publishes the Intent Fragment.
5. Watch the estate's delivery run, then check: `curl -fsS https://omnigent.jorisjonkers.dev/health`.
6. Sign in once in the browser to create the owner's account.

## 2. Enrol a connected host

On the host, as your own account (workers run as the same account, inside Omnigent's OS
sandbox), after agent-kit setup:

```sh
inv=~/Projects/JorisJonkers-dev/omnigent-fleet-private/inventory.yaml
sh hosts/bootstrap.sh --role desktop --inventory "$inv"
```

`hosts/bootstrap.sh` runs every step below and stops at the first one it cannot finish, with the
fix. Each step checks first, so re-run it after a fix:

1. mise, installed when missing and upgraded when older than `MISE_MIN` in `hosts/versions.env`
   (an older Homebrew build cannot verify GitHub's release attestations).
2. agent-kit setup (`installer/setup-workstation.sh` in your agent-kit clone, pulled first), then
   `hosts/secrets.sh` to check what it provisioned.
3. `hosts/install.sh --apply`: installs the `omnigent` client (`uv tool install`), the worker
   toolchains with Pi (`hosts/workers/mise.toml`, retried up to three times), and writes
   `~/.omnigent/config.yaml` and `~/.omnigent/worker.env`. Both files are generated: one with other
   content is replaced and kept as `*.bak`. OpenCode is agent-kit's Homebrew OpenCode 2; one newer
   than Omnigent's tested range (<2.1.0) runs with `OMNIGENT_OPENCODE_SKIP_VERSION_CHECK=1` in
   `worker.env`.
4. `omnigent login`, in the browser.
5. `hosts/register-bundles.sh`: the fleet's agents on the server (section 3).
6. `omnigent host enable`, through `omnigent-fleet-host`.
7. Both checks again, and this host's id recorded in the inventory.

Nothing in the bootstrap asks for a key. agent-kit setup provisions both, as it does on every
workstation: it mints `LITELLM_OMNIGENT_KEY` (this machine's gateway credential, route `omnigent`
in agent-kit's registry) into the secret store, asking only for your auth.jorisjonkers.dev
sign-in when it has to mint, and it writes the workstation's package proxy key to
`~/.config/jorisjonkers/packages-token`. `hosts/secrets.sh` checks that both are there and notes
when OpenCode has no sign-in (only the `opencode-go` route needs one); values are never printed.

With `--apply` the script also installs the pinned toolchains (`hosts/workers/mise.toml`) and
writes `~/.omnigent/worker.env`, the environment every worker session starts with: each pinned
toolchain's bin directory first on PATH, with `GOROOT`, `JAVA_HOME` and the rustup toolchain, so
each session runs the pinned toolchains and keeps its build caches in its own session home. Mise
shims are not used: a shim resolves only inside a directory whose `mise.toml` pins the tool, and
outside one it fails, which Omnigent reports as a harness version that is too low. It also copies `hosts/omnigent-fleet-host` to `~/.local/bin`. Step 5 enables the
service (a systemd user unit on Linux, a LaunchAgent on macOS) with `OMNIGENT_WRAPPER_COMMAND`
naming that wrapper, so the service starts through it: at every start it loads `worker.env` and
reads the package proxy key from `~/.config/jorisjonkers/packages-token` into the package
managers' settings. No key is
written into the service definition. A change to `worker.env` takes effect at the next service
start.

The service runs while you are logged in: the host's secrets live in the login Keychain or the
Secret Service, which unlock at login. Both hosts are `always_on: false`, and placement falls back
when one is offline.

Step 6 finds this machine in `omnifleet hosts` by its hostname, writes its id to the `host_id` of
the `--role` entry in the private inventory, and commits and pushes that repository. `omnifleet`
signs in with the token `omnigent login` stored in `~/.omnigent/auth_tokens.json`, unless
`OMNIFLEET_TOKEN` or `OMNIFLEET_TOKEN_COMMAND` gives one.

## 3. Register the bundles

`hosts/bootstrap.sh` does this in step 5, on every host, so a bootstrap after a bundle change
registers it. To do it on its own, signed in:

```sh
sh hosts/register-bundles.sh --server https://omnigent.jorisjonkers.dev --inventory "$inv"
```

It uploads every directory in `bundles/` with `omnigent agent add` when `omnifleet drift` reports
anything or the bundles changed since this machine last registered them, and then requires
`no drift`. `omnigent agent add` replaces an agent of the same name in place. The agents are the
owner's own (`GET /v1/agents?scope=user`); the server's built-in agents are not compared.

## 4. Dispatch a job

```sh
cat > task.json <<'JSON'
{"id": "fix-123", "repository": "JorisJonkers-dev/example", "base_commit": "<40 hex>",
 "branch": "fix/123", "goal": "…", "paths": ["internal/x"], "checks": ["task test"]}
JSON
omnifleet resolve --role implement --visibility private --catalog models.dev.json
omnifleet dispatch --inventory "$inv" --kind heavy --profile <profile> --model <model> \
  --visibility private --effort <effort> --envelope task.json --dry-run
omnifleet dispatch --inventory "$inv" --kind heavy --profile <profile> --model <model> \
  --visibility private --effort <effort> --envelope task.json
```

Resolve first, every dispatch: the catalog moves. Take `profile`, `model` and `effort` from
resolve's JSON output. Dispatch refuses a worker job without `--model`, because a worker bundle
pins no model and the harness's default was never checked against the repository.

`--visibility` is required on both commands: `public`, `private` or `unknown`. Resolve and
placement refuse a public-only route or profile for a private repository, and `unknown` counts as
`private`.

A critique job also names the vendor that wrote the work it reviews:

```sh
omnifleet resolve --role critique --visibility private --writer-vendor <vendor> --catalog models.dev.json
omnifleet dispatch --inventory "$inv" --kind heavy --profile <profile> --model <model> \
  --visibility private --writer-vendor <vendor> --envelope task.json
```

`--writer-vendor` is the vendor of the implementer's model, from its resolve output; it is
required for a critique and accepted in any case. `none` means there is no writer to steer clear
of, which is what the other roles pass. Dispatch refuses a critique whose model is the writer's
vendor, and one no family in `policy/chains.yaml` places.

`max_turns` and `max_minutes` are optional. A job without them runs until it finishes; spend is
capped per account in the gateway, not per job.

## 5. Change the policy

Edit `policy/*.yaml`, then `task render` and `task check`. Bundles are generated; never edit one
by hand. After merge, register the changed bundles again (section 3) and run `drift`.

## 6. Upgrades

- **Server:** Renovate bumps the tag and digest in `Dockerfile` together. Merge, release, and
  check `/health` and the version in the UI. Sessions on connected hosts reconnect on their own.
- **Host clients:** bump `OMNIGENT_VERSION` in `hosts/versions.env` in the same change as the
  server, then run `hosts/bootstrap.sh` again on each host. The package proxy serves a release
  7 days after it is published; until then `OMNIFLEET_OMNIGENT_FROM_PYPI=1 sh hosts/bootstrap.sh …`
  installs the pinned client from pypi.org.

## 7. Rotate a credential

- **Gateway credential** (`LITELLM_OMNIGENT_KEY`): revoke it with agent-kit
  (`agent-kit-keys --table <agent-kit>/registry/generated/workstation-secrets.json revoke
  LITELLM_OMNIGENT_KEY`), then run agent-kit setup there, which mints a new one. Pi reads it per session through
  `auth_command`, so no restart.
- **OIDC client secret:** in the estate repository, `bootstrap/secrets.sh --only omnigent --rotate`.
  The cookie secret is never rotated by that script; write a new one to Vault by hand.
- **OIDC client or cookie secret, after a write:** the Project's rotation is
  `restart`, so deploy-kit restarts the server. A cookie rotation signs everybody out.
- **A host's registration:** `omnigent host reset-id`, then enrol it again (section 2).

## 8. Backup and restore

- **Sessions and accounts** are in `platform-postgres` and follow its backups.
- **Artifacts** are on a reconstructible volume: losing it loses stored artifacts, not sessions.
- **Configuration** is this repository and the private inventory.

## 9. Rollback

See [routes.md](routes.md#rollback) for one entitlement. For the server, roll the `omnigent`
Project back to an earlier release with the estate rollback procedure.

## 10. Troubleshooting

| Symptom | Check |
|---|---|
| `plan` says `offline` | `omnigent host status` on the host; the service's log (`journalctl --user -u omnigent-host` or `~/Library/Logs`) |
| `plan` says `not registered with the server yet` | The inventory's `host_id` is empty; see section 2 |
| A Pi session fails on its first call | `agent-kit-secret get LITELLM_OMNIGENT_KEY >/dev/null` |
| An OpenCode session refuses to start | `~/.omnigent/worker.env` lacks `OMNIGENT_OPENCODE_SKIP_VERSION_CHECK=1` for an OpenCode above 2.0.x, or OpenCode is 3.x |
| `drift` lists a bundle | Register it again (section 3) |
| Sign-in loops | The redirect URI in auth-api must be exactly `https://omnigent.jorisjonkers.dev/auth/callback` |
