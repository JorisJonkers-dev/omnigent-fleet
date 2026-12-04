# Agents

Guidance for any coding agent working in this repository: the owner's Omnigent deployment and
worker fleet.

The repo's agent contract is [CLAUDE.md](CLAUDE.md); the estate-wide conventions are at https://github.com/JorisJonkers-dev/workspace/blob/main/CLAUDE.md.

## Build and test

Tasks are defined in `Taskfile.yml`; `task --list` shows them. Tool versions are pinned in `mise.toml`.

- `task check` runs lint, the generation check, unit and integration tests, the policy check, build and the secrets scan
- `task test` holds every package to 100% of statements, branches, conditions and functions
- `task render` regenerates `bundles/` from `policy/`; never edit a bundle by hand
- `task intent` validates `deploy/omnigent.project.yml` with the pinned deploy-kit

## Rules for this repository

- Host names, host ids and paths of a real machine go in `omnigent-fleet-private`, never here.
- A route never holds a raw provider credential. Subscriptions run on their own client's sign-in;
  gateway routes name only the environment variable of their own credential.
- A costless route reaches nothing that bills. `omnifleet validate` enforces it; keep it that way.
