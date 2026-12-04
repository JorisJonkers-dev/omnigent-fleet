#!/bin/sh
# Check the secrets a connected host's account holds. Nothing here asks for a value: agent-kit's
# setup provisions all of them (hosts/bootstrap.sh runs it first), the same way it does for every
# workstation. The server's own secrets live in Vault and are written by the estate's
# bootstrap/secrets.sh (--only omnigent).
#
#   sh hosts/secrets.sh     say what is missing and how to fix it; exit 1 when anything is
#
# - LITELLM_OMNIGENT_KEY: this machine's LiteLLM key for the gateway routes. agent-kit setup mints
#   it (registry route `omnigent`) and stores it in the secret store (agent-kit-secret).
# - The package proxy key: the workstation key agent-kit setup writes to
#   $XDG_CONFIG_HOME/jorisjonkers/packages-token (mode 0600). hosts/omnigent-fleet-host reads it.
# Values are never printed.
set -eu

missing=0
need() { echo "missing: $1" >&2; echo "  fix: $2" >&2; missing=$((missing + 1)); }
ok() { echo "ok: $1"; }

command -v agent-kit-secret >/dev/null 2>&1 || {
  echo "secrets.sh: agent-kit-secret is missing; run agent-kit setup for this account" >&2
  exit 2
}

kit_root=${AGENT_KIT_ROOT:-$HOME/Projects/JorisJonkers-dev/agent-kit}
setup="$kit_root/installer/setup-workstation.sh"

if agent-kit-secret has LITELLM_OMNIGENT_KEY >/dev/null 2>&1; then
  ok "LITELLM_OMNIGENT_KEY (this machine's gateway key) is in the secret store"
else
  need "LITELLM_OMNIGENT_KEY (this machine's gateway key)" "$setup (it mints the key)"
fi

token="${XDG_CONFIG_HOME:-$HOME/.config}/jorisjonkers/packages-token"
if [ -s "$token" ]; then
  ok "the package proxy key is in $token"
else
  need "the package proxy key ($token)" "$setup (it writes the workstation key)"
fi

# OpenCode keeps its own sign-in (the Go plan) in its auth file. Zen's free models need none, so
# a missing sign-in only takes the opencode-go route out; it is reported, not counted.
if command -v opencode >/dev/null 2>&1 && ! opencode auth list 2>/dev/null | grep -qi 'opencode'; then
  echo "note: OpenCode has no stored sign-in; the opencode-go route stays unavailable until 'opencode auth login'" >&2
fi

if [ "$missing" -gt 0 ]; then
  echo "$missing missing" >&2
  exit 1
fi
echo "every secret this host needs is present"
