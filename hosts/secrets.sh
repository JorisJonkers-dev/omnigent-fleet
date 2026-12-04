#!/bin/sh
# The secrets a connected host's account holds, checked and, with --set, written. Run it as your
# own account; hosts/bootstrap.sh runs it. The server's own secrets
# live in Vault and are written by the estate's bootstrap/secrets.sh (--only omnigent).
#
#   sh hosts/secrets.sh                 check only: say what is missing and how to fix it
#   sh hosts/secrets.sh --set           ask for each missing value and store it
#   sh hosts/secrets.sh --set --rotate  ask for every value again, present or not
#
# Values go to the account's secret store (agent-kit-secret: the login Keychain on macOS,
# libsecret on Linux) on stdin, never as an argument, and are never printed. A value read from
# Vault needs the vault CLI signed in (VAULT_ADDR, VAULT_TOKEN or `vault login`).
set -eu

set_values=false
rotate=false
while [ $# -gt 0 ]; do
  case $1 in
    --set) set_values=true; shift ;;
    --rotate) rotate=true; shift ;;
    *) echo "secrets.sh: unknown argument $1" >&2; exit 2 ;;
  esac
done

missing=0
need() { echo "missing: $1" >&2; echo "  fix: $2" >&2; missing=$((missing + 1)); }
ok() { echo "ok: $1"; }

command -v agent-kit-secret >/dev/null 2>&1 || {
  echo "secrets.sh: agent-kit-secret is missing; run agent-kit setup for this account" >&2
  exit 2
}

# ask NAME PROMPT: read a value without echoing it, and store it. An empty answer stores nothing.
ask() {
  printf '%s: ' "$2" >&2
  stty -echo 2>/dev/null || true
  value=''
  IFS= read -r value || true
  stty echo 2>/dev/null || true
  echo >&2
  [ -n "$value" ] || return 1
  printf '%s' "$value" | agent-kit-secret put "$1"
  value=''
  agent-kit-secret has "$1"
}

# from_vault NAME PATH FIELD: copy a field from Vault into the secret store, never printing it.
from_vault() {
  command -v vault >/dev/null 2>&1 && vault token lookup >/dev/null 2>&1 || return 1
  value=$(vault kv get -mount=secret -field="$3" "$2" 2>/dev/null) || return 1
  [ -n "$value" ] || return 1
  printf '%s' "$value" | agent-kit-secret put "$1"
  value=''
  agent-kit-secret has "$1"
}

# secret NAME WHAT FIX [VAULT_PATH VAULT_FIELD]: check one secret, and with --set store it.
secret() {
  name=$1 what=$2 fix=$3
  if [ "$rotate" = false ] && agent-kit-secret has "$name" >/dev/null 2>&1; then
    ok "$name ($what) is in the secret store"
    return 0
  fi
  if [ "$set_values" = true ]; then
    if [ $# -ge 5 ] && from_vault "$name" "$4" "$5"; then
      ok "$name copied from secret/$4 → $5"
      return 0
    fi
    if ask "$name" "Paste $name, $what (Enter skips)"; then
      ok "$name stored"
      return 0
    fi
  fi
  need "$name ($what)" "$fix"
}

# agent-kit mints this machine's gateway key (route `omnigent` in its registry) and stores it.
kit_root=${AGENT_KIT_ROOT:-$HOME/Projects/JorisJonkers-dev/agent-kit}
kit_keys="${XDG_DATA_HOME:-$HOME/.local/share}/agent-kit/bin/agent-kit-keys"
kit_table="$kit_root/registry/generated/workstation-secrets.json"
if [ "$set_values" = true ] && ! agent-kit-secret has OMNIGENT_GATEWAY_KEY >/dev/null 2>&1 \
  && [ -x "$kit_keys" ] && [ -f "$kit_table" ]; then
  "$kit_keys" --table "$kit_table" ensure </dev/tty || true
fi
secret OMNIGENT_GATEWAY_KEY "this machine's LiteLLM credential for the Pi routes" \
  "run agent-kit setup, which mints it (or: agent-kit-keys --table $kit_table ensure)"

secret PACKAGES_KEY_FLEET "the package proxy key workers install dependencies with" \
  "sh hosts/secrets.sh --set, signed in to Vault (secret/packages-system/keys → fleet), or paste it" \
  packages-system/keys fleet

# OpenCode keeps its own sign-ins (Zen and the Go plan) in its auth file, not in the secret store.
if command -v opencode >/dev/null 2>&1; then
  if opencode auth list 2>/dev/null | grep -qi 'opencode'; then
    ok "OpenCode has a stored sign-in"
  elif [ "$set_values" = true ]; then
    if opencode auth login; then ok "OpenCode signed in"; else need "an OpenCode sign-in" "opencode auth login (Zen, then the Go plan)"; fi
  else
    need "an OpenCode sign-in" "opencode auth login (Zen, then the Go plan)"
  fi
fi

if [ "$missing" -gt 0 ]; then
  echo "$missing missing" >&2
  exit 1
fi
echo "every secret this host needs is present"
