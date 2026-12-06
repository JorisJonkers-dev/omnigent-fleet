#!/bin/sh
# The worker account's half of the setup. hosts/bootstrap.sh runs it as that account, after it has
# written the worker's secret files; it is not meant to be run by hand.
#
#   sh hosts/worker-bootstrap.sh --role desktop|laptop --inventory PATH
#
# Each step checks first and changes only what is missing:
#   1. mise, which installs the pinned worker toolchains
#   2. hosts/install.sh --apply: the toolchains with Pi and Claude Code, the omnigent client,
#      ~/.omnigent/config.yaml, ~/.omnigent/worker.env and the host service's scripts
#   3. omnigent login: prints a link the owner opens to sign the worker in, unless the stored
#      sign-in still works
#   4. hosts/register-bundles.sh: the fleet's agents on the server, uploaded when they changed
set -eu
here=$(cd "$(dirname "$0")" && pwd)
repo=$(dirname "$here")

role=''
inventory=''
while [ $# -gt 0 ]; do
  case $1 in
    --role) role=$2; shift 2 ;;
    --inventory) inventory=$2; shift 2 ;;
    *) echo "worker-bootstrap.sh: unknown argument $1" >&2; exit 2 ;;
  esac
done
[ -n "$role" ] && [ -n "$inventory" ] || { echo "usage: worker-bootstrap.sh --role desktop|laptop --inventory PATH" >&2; exit 2; }
[ "$(id -u)" -ne 0 ] || { echo "worker-bootstrap.sh: run it as the worker account, not root" >&2; exit 2; }
server=$(sed -n 's/^server:[[:space:]]*//p' "$inventory" | head -n1)
[ -n "$server" ] || { echo "worker-bootstrap.sh: the inventory names no server" >&2; exit 2; }

step() { printf '\n== worker: %s\n' "$1"; }
PATH="$HOME/.local/bin:$PATH"

# shellcheck source=hosts/versions.env
. "$here/versions.env"
# shellcheck source=hosts/proxy-env.sh
. "$here/proxy-env.sh"
proxy_env || true
mise_version() { mise --version 2>/dev/null | grep -Eo '^[0-9]+\.[0-9]+\.[0-9]+' | head -n1; }
mise_current() {
  [ "$(printf '%s\n%s\n' "$MISE_MIN" "$(mise_version)" | sort -t. -k1,1n -k2,2n -k3,3n | head -n1)" = "$MISE_MIN" ]
}

step "1/4 mise"
if ! command -v mise >/dev/null 2>&1; then
  curl -fsS https://mise.run | sh
fi
command -v mise >/dev/null 2>&1 || { echo "worker-bootstrap.sh: mise did not install; see https://mise.jdx.dev" >&2; exit 1; }
if ! mise_current; then
  # A mise the account does not own (Homebrew's, NixOS's) is upgraded by its owner; the worker
  # installs its own copy into ~/.local/bin, which comes first on PATH.
  curl -fsS https://mise.run | MISE_INSTALL_PATH="$HOME/.local/bin/mise" sh
  mise_current || { echo "worker-bootstrap.sh: mise $(mise_version) is older than $MISE_MIN" >&2; exit 1; }
fi
echo "mise $(mise_version)"

step "2/4 clients, toolchains and host config"
sh "$here/install.sh" --role "$role" --inventory "$inventory" --apply || {
  echo "worker-bootstrap.sh: prerequisites are missing; fix the lines above and run hosts/bootstrap.sh again" >&2
  exit 1
}
tools=$(MISE_CEILING_PATHS="$here" mise --cd "$here/workers" bin-paths 2>/dev/null | paste -sd: -) || tools=''
[ -z "$tools" ] || PATH="$tools:$PATH"

step "3/4 sign in to $server"
# A stored sign-in the server still accepts is kept: listing the hosts needs one. Otherwise the
# login prints a link: the owner opens it in their own browser and signs in.
if (cd "$repo" && go run ./cmd/omnifleet hosts --server "$server") >/dev/null 2>&1; then
  echo "already signed in to $server"
else
  BROWSER="echo" omnigent login "$server"
fi

step "4/4 the fleet's agents"
sh "$here/register-bundles.sh" --server "$server" --inventory "$inventory"
