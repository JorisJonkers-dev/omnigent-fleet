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
account, `omnigent`: a standard user with no administrator rights and its own home, clones,
clients, keys and sign-ins.

One command sets a host up, run as yourself in a terminal: it clones this repository and the
private one into `~/Projects/JorisJonkers-dev`, fast-forwarding the ones that are already there,
and then runs `hosts/setup.sh`, whose step 0 runs agent-kit setup as you, which mints the
worker's gateway keys (`--no-agent-kit` skips it). On NixOS, deploy nix-config's
`services.omnigentWorker` first: it declares the account and the `omnigent-host` unit.

```sh
curl -fsSL https://raw.githubusercontent.com/JorisJonkers-dev/omnigent-fleet/main/hosts/bootstrap.sh | sh -s -- --role laptop   # on a Mac
curl -fsSL https://raw.githubusercontent.com/JorisJonkers-dev/omnigent-fleet/main/hosts/bootstrap.sh | sh -s -- --role desktop   # on the NixOS desktop
```

The setup's own flags (`--check`, `--migrate`) can be appended to the one-liner. Each step prints
✓ (right already), + (changed), ~ (would change, with `--check`) or ✗ with the fix. A run changes
only what is missing or stale, so run the one-liner again after a fix. It uses sudo for the steps
that need it.

0. **agent kit:** agent-kit's workstation setup, run as you: it mints the four gateway keys in
   your secret store, which step 3 copies into the worker's. A step of agent-kit's own that fails
   does not stop the setup; its "Still to do" list says what to redo. `--no-agent-kit` skips it.
1. **account:** your home is closed to other accounts; the worker account exists (macOS: created
   here, hidden, with a random password nobody keeps) and is no administrator.
2. **clone:** the fleet's public clone in the worker's `~/Projects/JorisJonkers-dev/omnigent-fleet`,
   at `--ref` (default `main`), and a copy of the inventory.
3. **secrets**, each in a file under the worker's `~/.config/omnigent-worker` that only it reads
   (a background account's keychain is locked):
   - the four gateway keys, copied from your secret store: `LITELLM_OMNIGENT_KEY` (Pi),
     `LITELLM_OMNIGENT_OPENCODE_KEY` and `LITELLM_OMNIGENT_FREE_KEY` (OpenCode) and
     `LITELLM_OMNIGENT_VIBE_KEY` (Vibe's API allowance). A key cannot tell which client calls it, so
     each client and the public-only free pool have their own;
   - the two Vibe plans' keys, which the worker's Vibe uses straight at Mistral:
     `MISTRAL_STUDY_API_KEY`, copied from your secret store when you signed in with
     `vibe-study --login`, and `MISTRAL_PERSONAL_API_KEY`. One that is not in your store is asked for:
     sign in to that plan's account at <https://chat.mistral.ai/code/extensions>, create a Vibe CLI
     key and paste it. A key from console.mistral.ai is a general API key and is refused here;
   - `CLAUDE_CODE_OAUTH_TOKEN`: paste the output of `claude setup-token`, run with your personal
     subscription. `hosts/claude`, the worker's one Claude (default `~/.claude`), reads it just
     before Claude starts;
   - one GitHub fine-grained token per owner (`FLEET_TOKEN_OWNERS`, by default JorisJonkers-dev and
     ExtraToast), from a link setup prints that prefills the form: the owner, a year's lifetime,
     write on contents, pull requests, issues, commit statuses, Actions and workflows, read on
     code quality, code scanning, Dependabot and secret scanning alerts, deployments and Pages
     (`FLEET_TOKEN_PERMISSIONS`). Choose All repositories and generate it; GitHub has no API that
     creates one. git and `gh` pick the token for the
     repository's owner (`hosts/git-credential-fleet`, `hosts/gh`). Everything is authored as
     you: the worker commits with your git name and email.
4. **worker**, run as the worker (`setup.sh --worker`), which never reads your home:
   - the pinned toolchains and clients (`hosts/workers/mise.toml`): Claude Code, Codex, Pi, the
     Vibe CLI, gh and the languages, one of each. Homebrew is not on the worker's PATH, so the
     owner's own clients there are not either; OpenCode is linked from it (or nix-config's);
   - the `omnigent` client and `omnifleet`;
   - the launchers and the generated configs: `~/.omnigent/config.yaml`, `~/.omnigent/worker.env`,
     OpenCode's gateway providers (`omnifleet harness-config opencode`, every model the worker's
     keys list) and Vibe's own directory `~/.local/libexec/omnigent-fleet/vibe`: its launcher, its
     config (`omnifleet harness-config vibe`) and its keys, which only Vibe's sandbox can
     read (Omnigent grants an ACP agent the directory its command is in). Every
     model goes through the gateway except those of the Claude, Codex and Vibe accounts;
   - Codex signed in to your personal ChatGPT account and the worker signed in to Omnigent: each
     prints a link and a code to open once;
   - the fleet's agents on the server (section 3).
5. **migrate**, with `--migrate`: your Claude, Codex, OpenCode, Pi and Vibe history moves into
   the worker account, once per agent home. What moves is decided by the account a home is signed
   in to: a home signed in with an `@nedap.com` address (the employer's) stays, whatever its
   name, because a machine may have the work account in `~/.claude-personal`; every other home
   moves, and one with no sign-in to read (Pi, Vibe) moves with a note. Every Claude home
   (`~/.claude`, `~/.claude-*`) goes into the worker's one Claude home, `~/.claude`. Paths are rewritten
   to the worker's home so a session resumes in the worker's clone. No credential moves: Claude's
   settings lose `env`, hooks and helpers, OpenCode its account and credential rows, and no Claude,
   Codex, Pi or Vibe sign-in is read beyond the address.
   The owner's clones under `~/Projects/<owner>` (each owner in `FLEET_TOKEN_OWNERS`) are copied
   into the worker's `~/Projects/<owner>`: `.git`, the tracked files and the untracked files git
   does not ignore, without build output or caches (`node_modules`, `target`, `.gradle`, `.venv`
   and the like). A worktree is copied only when it holds work, changes not committed or commits
   on no remote: it is added again to the worker's copy of its repository, on its branch, with
   its changed files on top. A clone or worktree the worker has already is left alone.
6. **service:** the host service as the worker, at boot, with nobody logged in: a launchd daemon
   on macOS (`/Library/LaunchDaemons/dev.jorisjonkers.omnigent-worker.plist`), the
   `omnigent-host` unit on NixOS. On macOS a second daemon,
   `dev.jorisjonkers.omnigent-disk-sweep`, runs the disk sweep (section 11) as the worker every
   Sunday at 04:00, logging to `~/.omnigent/logs/host/disk-sweep.log` beside the service's log.
7. **host id:** recorded in the inventory once the server lists the host online, committed and
   pushed.

`~/.omnigent/worker.env` is the environment every session starts with: each pinned toolchain's
bin directory first on PATH, not mise shims, which fail outside a directory that pins the tool.
The service starts through `omnigent-fleet-host`, which loads it
and names its variables in `OMNIGENT_RUNNER_ENV_PASSTHROUGH`; no key is in it. Both hosts are
`always_on: false`; when the desktop is offline, the coordinator runs the work on its own host.

## 3. Register the bundles

`hosts/setup.sh` does this in step 4, on every host, so a run after a bundle change registers
it. To do it on its own, signed in:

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

Before each delegation it runs `omnifleet resolve`, which `hosts/setup.sh` builds into the
worker's `~/.local/bin`; `worker.env` points it at the clone's `policy/`, the private inventory
and the worker's gateway keys, with which it reads the gateway's model list:

```sh
omnifleet resolve --role implement --visibility private
omnifleet resolve --role critique --visibility private --writer-vendor <vendor>
omnifleet resolve --role research --visibility public --harness opencode   # this harness only
omnifleet resolve --role implement --visibility public --route free-pi     # this route only
```

What each Vibe account has left, and which one the next session starts on, asked as the worker:

```sh
~/.local/libexec/omnigent-fleet/vibe/vibe-acp --accounts
```

Every chain opens on the free pool for public work, Pi's `free-pi` first and OpenCode's `free`
next; a private or unknown repository skips both. Every chain also has a rung on each worker
harness, so `--harness pi|opencode|vibe` gives every role on every harness.

Resolve reads the live models.dev catalog, cached for a day under `~/.cache/omnifleet`, and prints
the worker (`profile`), `model`, `effort` and `vendor` as JSON. `--visibility` is required:
`public`, `private` or `unknown`, and `unknown` counts as `private`, so no route that may keep
prompts sees it. A critique names the vendor of the work it reviews, from the implementer's
resolve output, and resolve picks a model of another vendor. `none` means there is no writer to
steer clear of.

The host config binds Pi to the gateway with every model the gateway lists under a Pi route's
prefix, plus any the route declares (`inference.harnesses.pi.model_allowlist`), so the model
picker and `sys_list_models` offer each of them for a Pi worker, and a Pi worker refuses any other.
`host-config --secrets-dir` asks the gateway with the worker's keys; when it cannot, it says so on
stderr and writes no allowlist, which leaves Pi unrestricted until `hosts/setup.sh` is run again with
the gateway reachable. OpenCode lists no models before a session starts; the coordinator passes
resolve's model with each delegation.

The coordinator's workers are sub-agents of its bundle, under `agents/<profile>/`, with their
instructions in `INSTRUCTIONS.txt`: Claude Code loads the bundle as a plugin and would take an
`AGENTS.md` there for a Claude subagent, which runs on Claude whatever its name.

## 5. Change the policy

Edit `policy/*.yaml`, then `task render` and `task check`. Bundles are generated; never edit one
by hand. After merge, register the changed bundles again (section 3) and run `drift`.

## 6. Upgrades

- **Server:** Renovate bumps the tag and digest in `Dockerfile` together. Merge, release, and
  check `/health` and the version in the UI. Sessions on connected hosts reconnect on their own.
- **Host clients:** Renovate bumps `OMNIGENT_VERSION` in `hosts/versions.env` with the server
  image, and the agent clients in `hosts/workers/mise.toml` (Claude Code, Codex, Pi, Vibe), in
  one "agent clients" group as soon as they are published: no 7-day hold, at any hour, merged
  once CI passes (`renovate.json`). They install from public npm and pypi.org, not the package
  proxy. After a merge, update each host with the bootstrap one-liner (section 2):

```sh
curl -fsSL https://raw.githubusercontent.com/JorisJonkers-dev/omnigent-fleet/main/hosts/bootstrap.sh | sh -s -- --role laptop   # --role desktop on the NixOS desktop
```

## 7. Rotate a credential

- **Gateway keys** (`LITELLM_OMNIGENT_KEY` for Pi, `LITELLM_OMNIGENT_OPENCODE_KEY`,
  `LITELLM_OMNIGENT_FREE_KEY`, `LITELLM_OMNIGENT_VIBE_KEY`): revoke one with agent-kit
  (`agent-kit-keys --table <agent-kit>/registry/generated/workstation-secrets.json revoke NAME`),
  run agent-kit setup, which mints a new one, then remove the worker's
  `~/.config/omnigent-worker/NAME` and run `hosts/setup.sh` again. Every harness reads its key
  per session, so no restart.
- **A Vibe plan's key** (`MISTRAL_STUDY_API_KEY`, `MISTRAL_PERSONAL_API_KEY`): for Study run
  `vibe-study --login`; then remove the worker's `~/.config/omnigent-worker/NAME` (`sudo rm`) and run
  `hosts/setup.sh` again. The next Vibe session uses it.
- **Claude token or a GitHub token:** remove its file in the worker's `~/.config/omnigent-worker`
  (`sudo rm`) and run `hosts/setup.sh` again; it asks for a new one.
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

## 11. Sweep a host's disk

A host that builds all day fills its disk with Cargo build output and with worktrees nobody comes
back to. `scripts/disk-sweep.sh` is the one command that reclaims it, and it is the only place
that throws build output away:

```sh
sh scripts/disk-sweep.sh --dry-run          # what it would do, under ~/Projects
sh scripts/disk-sweep.sh --dry-run --idle-days 7 "$HOME/Projects"
sh scripts/disk-sweep.sh                    # do it
```

It prints ROOT's free space, then:

1. **Cargo build output:** `cargo clean-all --keep-days 7 -y ROOT` deletes the build output in the
   projects under ROOT that no build has touched for a week. A dry run passes cargo-clean-all's
   own `--dry-run`; if the tool is not installed the sweep says so and carries on with step 2.
2. **Worktrees:** it reports every worktree under `ROOT/<owner>/worktrees/<repository>/<branch>`
   whose newest commit is older than `--idle-days` (default 14) and that has no file changed
   since, outside `.git`, `target` and `node_modules`, with its branch, whether it has uncommitted
   changes, and whether its branch has commits on no remote. It never deletes a worktree: a worktree can hold the only copy of work, and a report the owner
   reads is what removes it. To remove one, after checking the report:
   `git -C <clone> worktree remove <path>`, and `git branch -D <branch>` when the report says
   nothing is unshared and nothing is uncommitted.

On macOS `hosts/setup.sh` installs the sweep as the daemon above, weekly at 04:00, so a host
sweeps itself and a run that changes nothing else restarts the service and reinstalls the job.
Run `hosts/setup.sh` again after pulling to pick up a changed sweep, and read
`~/.omnigent/logs/host/disk-sweep.log` for what it last did. On NixOS the unit is declared in
nix-config, not here.
