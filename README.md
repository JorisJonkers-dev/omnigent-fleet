# omnigent-fleet

The owner's agent fleet on [Omnigent](https://github.com/omnigent-ai/omnigent): the server on the
estate's k3s cluster, the desktop and the laptop as connected hosts, and the worker profiles that
run on them. A coordinator plans, hands bounded tasks to cheap workers when that clearly pays off,
and integrates their results. There are two: Claude Code with the personal profile
(`fleet-supervisor`) and Vibe (`fleet-supervisor-vibe`).

Machine-specific values (host names, host ids, workspace paths) live in the private
`omnigent-fleet-private` repository. This repository holds everything that is the same on every
machine.

| Path | What it is |
|---|---|
| `policy/routes.yaml` | One route per entitlement a worker may spend: harness, who pays, how it is reached |
| `policy/profiles.yaml` | Worker profiles: access, network and the routes they use. Every host runs every profile |
| `policy/chains.yaml` | Model families and each role's routes in preference order, for `omnifleet resolve` |
| `policy/inventory.example.yaml` | The shape of the private inventory |
| `bundles/<profile>/` | Generated Omnigent agent bundles, one per profile; each coordinator's carries every worker as a sub-agent. Do not edit; run `task render` |
| `cmd/omnifleet` | The CLI: validate, render, host-config, harness-config, hosts, drift, models, resolve |
| `hosts/` | Connected-host setup: `bootstrap.sh` (the one command, from a new host) and `setup.sh` (its steps), the worker account's launchers and the pinned client versions |
| `deploy/` | The deploy-kit Project Intent for the server |
| `Dockerfile`, `server/` | The pinned upstream server image, run as an unprivileged user, and the server's config |
| `docs/` | Architecture, routes, runbook, verification, inventory, staged cross-repo changes |

## Commands

```sh
task check                                     # everything CI runs
task render                                    # regenerate bundles/ after a policy change
task policy                                    # policy validates; bundles match it
NODE_AUTH_TOKEN=$(gh auth token) task intent   # deploy-kit validates the Project file

# Against the private inventory:
inv=../omnigent-fleet-private/inventory.yaml
go run ./cmd/omnifleet validate --inventory $inv
go run ./cmd/omnifleet hosts --inventory $inv
go run ./cmd/omnifleet resolve --role implement --visibility private
go run ./cmd/omnifleet drift --inventory $inv
sh hosts/setup.sh --role laptop --inventory $inv --check

# Set a host up, or update one (as the owner, on the host; --role laptop on a
# Mac, --role desktop on the NixOS desktop):
curl -fsSL https://raw.githubusercontent.com/JorisJonkers-dev/omnigent-fleet/main/hosts/bootstrap.sh | sh -s -- --role laptop
```

Delegation runs inside Omnigent: the `fleet-supervisor` agent starts its workers with Omnigent's
own session tools, and its `fleet-routing` skill uses `omnifleet resolve` to pick each worker's
model. This repository renders the agents and sets up the hosts; it starts no sessions.

The server and token come from `--server`, `OMNIFLEET_SERVER` or the inventory, and from
`OMNIFLEET_TOKEN` or `OMNIFLEET_TOKEN_COMMAND`.

Start with [docs/architecture.md](docs/architecture.md), then [docs/runbook.md](docs/runbook.md).
[docs/clients.md](docs/clients.md) covers the web UI and apps; [docs/skills.md](docs/skills.md)
the skills, tools and flows.
