# Staged changes in other repositories

Each file here is a change another repository needs before the fleet goes live. None has been
made: each needs the owner's authorization, because it issues credentials, registers a sign-in
client, or changes the estate. Each can be made and reverted on its own.

| File | Repository | Needed for |
|---|---|---|
| [litellm-vibe-pools.md](litellm-vibe-pools.md) | litellm | One `vibe/` and one `vibe-api/` pool over both accounts |
| [gateway-credentials.md](gateway-credentials.md) | agent-kit | One gateway credential per machine, for the Pi routes |
| [auth-api-client.md](auth-api-client.md) | auth-api | Sign-in to the server |
| [estate-participant.md](estate-participant.md) | estate | Delivery of the server |
| [nix-config-worker.md](nix-config-worker.md) | nix-config | The desktop's worker account |
