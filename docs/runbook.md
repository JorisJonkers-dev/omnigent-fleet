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

Omnigent sessions never run as the owner. A session sees the folder it is started in, and the
owner's home holds SSH keys, GitHub tokens and employer credentials, while Omnigent has no host
setting that limits where a session may start. Each host runs Omnigent as a separate worker
account, `omnigent`: a standard user with no administrator rights, its own home, clones,
toolchains and secrets, and none of the owner's. Run the bootstrap as yourself, after agent-kit
setup (which mints the machine's gateway key and writes the package proxy key):

```sh
inv=~/Projects/JorisJonkers-dev/omnigent-fleet-private/inventory.yaml
sh hosts/bootstrap.sh --role laptop --inventory "$inv"
```

It uses sudo for the steps that need it, stops at the first step it cannot finish with the fix,
and checks first at every step, so re-run it after a fix:

1. Checks: your home is closed to other accounts (mode 700). The worker account exists: on macOS
   the script creates it, hidden, with a random password nobody keeps; on NixOS it comes from
   nix-config's `omnigent` module. It is no administrator.
2. The fleet's public clone in the worker's `~/Projects/JorisJonkers-dev/omnigent-fleet`, at
   `--ref` (default `main`), and a copy of the inventory.
3. The worker's secrets, each written once into a file only the worker reads, under
   `~/.config/omnigent-worker` unless named otherwise. A background account's keychain is locked,
   so agent-kit's secret store cannot serve it:
   - `LITELLM_OMNIGENT_KEY`, copied from your secret store; Omnigent's gateway provider reads it
     with `cat`.
   - The package proxy key, copied to the worker's `~/.config/jorisjonkers/packages-token`.
   - `CLAUDE_CODE_OAUTH_TOKEN`: paste the output of `claude setup-token`, run with your personal
     subscription. The coordinator's launcher (`hosts/claude-personal`) reads it just before
     Claude starts; it is never in the service's environment.
   - The OpenCode API key (Zen and the Go plan), pasted, into the worker's OpenCode `auth.json`.
   - A GitHub fine-grained token, pasted: resource owner JorisJonkers-dev, Contents and Pull
     requests read and write. The worker's own `gh` stores it and serves git over HTTPS. The
     worker commits with your name and email: you review and are the author of record.
4. `hosts/worker-bootstrap.sh`, as the worker: mise, then `hosts/install.sh --apply` (the
   toolchains with Pi and Claude Code, the `omnigent` client, `~/.omnigent/config.yaml`,
   `~/.omnigent/worker.env` and the host service's scripts), then `omnigent login`, which prints a
   link you open to sign the worker in, then `hosts/register-bundles.sh` (section 3).
5. The host service, as the worker, started at boot without anyone logged in: a launchd daemon
   (`/Library/LaunchDaemons/dev.jorisjonkers.omnigent-worker.plist`, written by the script) on
   macOS, the `omnigent-host` systemd unit from nix-config on NixOS.
6. This host's id, once the server lists it online, recorded in the inventory.

`~/.omnigent/worker.env` is the environment every session starts with: each pinned toolchain's
bin directory first on PATH, with `GOROOT`, `JAVA_HOME` and the rustup toolchain, so each session
runs the pinned toolchains and keeps its build caches in its own session home. Mise shims are not
used: a shim resolves only inside a directory whose `mise.toml` pins the tool, and outside one it
fails, which Omnigent reports as a harness version that is too low. The service starts through
`omnigent-fleet-host`, which loads `worker.env` and the package proxy settings at every start and
names them in `OMNIGENT_RUNNER_ENV_PASSTHROUGH`. A change takes effect at the next service start.

The Vibe workers need agent-kit's Vibe launchers, which the worker account does not have; its host
config leaves them out. Both hosts are `always_on: false`; when the desktop is offline, the
coordinator runs the work on its own host.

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

## 4. Delegate through the supervisor

Open a session on the `fleet-supervisor` agent, on a host, and give it the goal. It starts each
worker as an Omnigent sub-agent with `sys_session_send`, which shows it in the Subagents panel,
and sends heavy work to the desktop with `sys_session_create`. Its `fleet-routing` skill says
which worker takes a task.

Before each delegation it runs `omnifleet resolve`, which `install.sh --apply` builds into
`~/.local/bin`; `worker.env` points it at this clone's `policy/` and the private inventory:

```sh
omnifleet resolve --role implement --visibility private
omnifleet resolve --role critique --visibility private --writer-vendor <vendor>
```

Resolve reads the live models.dev catalog, cached for a day under `~/.cache/omnifleet`, and prints
the worker (`profile`), `model`, `effort` and `vendor` as JSON. `--visibility` is required:
`public`, `private` or `unknown`, and `unknown` counts as `private`, so no route that may keep
prompts sees it. A critique names the vendor of the work it reviews, from the implementer's
resolve output, and resolve picks a model of another vendor. `none` means there is no writer to
steer clear of.

OpenCode and Pi list no models before a session starts, so Omnigent's model picker shows only
"default" for them. The coordinator passes resolve's model with each delegation instead.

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
  LITELLM_OMNIGENT_KEY`), then run agent-kit setup there, which mints a new one, then remove the worker's
  `~/.config/omnigent-worker/LITELLM_OMNIGENT_KEY` and run `hosts/bootstrap.sh` again. Pi reads it per session through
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
