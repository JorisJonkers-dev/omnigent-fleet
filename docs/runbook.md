# Runbook

Each section names its preconditions. Steps marked **owner** need the owner's authorization:
production credentials, billing, or estate changes.

## 1. First deployment of the server

1. **Owner:** release auth-api with the `omnigent` OIDC client ([staged/auth-api-client.md](staged/auth-api-client.md)).
2. **Owner:** write `oidc_client_secret` and `oidc_cookie_secret` to Vault at
   `secret/data/omnigent/omnigent`. The client secret is the value auth-api's
   `auth.clients.omnigent.secret` holds. The cookie secret is 32 random bytes, base64.
3. **Owner:** add `omnigent` to the estate's `participants.yml` ([staged/estate-participant.md](staged/estate-participant.md)).
4. Merge to `main`. release-please opens a release PR; merging it tags `vX.Y.Z`, and
   `publish.yml` builds the image, tests it, and publishes the Intent Fragment.
5. Watch the estate's delivery run, then check: `curl -fsS https://omnigent.jorisjonkers.dev/health`.
6. Sign in once in the browser to create the owner's account.

## 2. Enrol a connected host

On the host, as the account that runs the workers (on the desktop, a dedicated user; on the
laptop, the owner's account):

```sh
inv=~/Projects/JorisJonkers-dev/omnigent-fleet-private/inventory.yaml
sh hosts/install.sh --role desktop --inventory "$inv"            # check only
# fix each "missing:" line, then:
sh hosts/install.sh --role desktop --inventory "$inv" --apply    # writes ~/.omnigent/config.yaml
omnigent login https://omnigent.jorisjonkers.dev
omnigent host enable --server https://omnigent.jorisjonkers.dev
```

On the desktop the worker account needs lingering, so its service runs without a login session.
On NixOS that is `users.users.<worker>.linger = true` in nix-config.

Then read the host id with `omnifleet hosts --inventory "$inv"`, write it to the host's
`host_id` in the private inventory, and commit there.

## 3. Register the bundles

From the coordinator's machine, signed in:

```sh
for b in bundles/*/; do omnigent agent add "$b" --server https://omnigent.jorisjonkers.dev; done
omnifleet drift --inventory "$inv"
```

`omnigent agent add DIR` uploads the bundle directory and installs it as a reusable agent; a
second upload of the same name is a new version. `drift` must print `no drift`.

## 4. Dispatch a job

```sh
cat > task.json <<'JSON'
{"id": "fix-123", "repository": "JorisJonkers-dev/example", "base_commit": "<40 hex>",
 "branch": "fix/123", "goal": "…", "paths": ["internal/x"], "checks": ["task test"]}
JSON
omnifleet dispatch --inventory "$inv" --kind heavy --profile pi-paid-implement --envelope task.json --dry-run
omnifleet dispatch --inventory "$inv" --kind heavy --profile pi-paid-implement --envelope task.json
```

`max_turns` and `max_minutes` are optional. A job without them runs until it finishes; spend is
capped per account in the gateway, not per job.

Add `--private` for a private repository: placement then refuses a public-only profile.

## 5. Change the policy

Edit `policy/*.yaml`, then `task render` and `task check`. Bundles are generated; never edit one
by hand. After merge, register the changed bundles again (section 3) and run `drift`.

## 6. Upgrades

- **Server:** Renovate bumps the tag and digest in `Dockerfile` together. Merge, release, and
  check `/health` and the version in the UI. Sessions on connected hosts reconnect on their own.
- **Host clients:** bump `hosts/versions.env` in the same change as the server, then on each host
  run the fix lines `install.sh` prints, and `omnigent host enable --server …` again to restart
  the service.

## 7. Rotate a credential

- **Gateway credential** (`OMNIGENT_GATEWAY_KEY`): the owner issues a new one for that machine,
  then `agent-kit-secret set OMNIGENT_GATEWAY_KEY` there. Pi reads it per session through
  `auth_command`, so no restart.
- **OIDC client or cookie secret:** write the new value to Vault. The Project's rotation is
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
| A Pi session fails on its first call | `agent-kit-secret get OMNIGENT_GATEWAY_KEY >/dev/null` as the worker account |
| An OpenCode session refuses to start | The installed OpenCode is outside the range in `hosts/versions.env` |
| `drift` lists a bundle | Register it again (section 3) |
| Sign-in loops | The redirect URI in auth-api must be exactly `https://omnigent.jorisjonkers.dev/auth/callback` |
