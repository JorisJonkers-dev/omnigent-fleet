#!/bin/sh
# Make this machine a connected host of the fleet in one run, as your own account: toolchains,
# secrets, Omnigent's host config, sign-in and the host service. Workers run as the same account;
# Omnigent's OS sandbox (bubblewrap, Seatbelt) is what keeps them from your files and network.
#
#   sh hosts/bootstrap.sh --role desktop|laptop --inventory PATH [--launchers DIR]
#
# Each step is safe to re-run: it checks first and changes only what is missing. It stops at the
# first step it cannot finish and prints the fix. The steps:
#   1. mise, which installs the pinned worker toolchains
#   2. agent-kit setup (installer/setup-workstation.sh), which installs the clients and mints or
#      writes every key this host needs, then hosts/secrets.sh to check them
#   3. hosts/install.sh --apply: the pinned clients, the toolchains, ~/.omnigent/config.yaml and
#      ~/.omnigent/worker.env
#   4. omnigent login, in the browser
#   5. hosts/register-bundles.sh: the fleet's agents on the server, uploaded when they changed
#   6. omnigent host enable, through omnigent-fleet-host: the service starts that wrapper, which
#      loads worker.env and the package proxy key at every start, so no key sits in the service
#      definition
#   7. both checks again, and this host's id written into the inventory, committed and pushed
set -eu
here=$(cd "$(dirname "$0")" && pwd)
repo=$(dirname "$here")

role=''
inventory=''
launchers=''
while [ $# -gt 0 ]; do
  case $1 in
    --role) role=$2; shift 2 ;;
    --inventory) inventory=$2; shift 2 ;;
    --launchers) launchers=$2; shift 2 ;;
    *) echo "bootstrap.sh: unknown argument $1" >&2; exit 2 ;;
  esac
done
[ -n "$role" ] && [ -n "$inventory" ] || { echo "usage: bootstrap.sh --role desktop|laptop --inventory PATH [--launchers DIR]" >&2; exit 2; }
case $inventory in
  /*) ;;
  *) inventory="$PWD/$inventory" ;;
esac
[ -f "$inventory" ] || { echo "bootstrap.sh: no inventory at $inventory" >&2; exit 2; }
[ "$(id -u)" -ne 0 ] || { echo "bootstrap.sh: run it as your own account, not root" >&2; exit 2; }
server=$(sed -n 's/^server:[[:space:]]*//p' "$inventory" | head -n1)
[ -n "$server" ] || { echo "bootstrap.sh: the inventory names no server" >&2; exit 2; }

step() { printf '\n== %s\n' "$1"; }
install_args="--role $role --inventory $inventory"
[ -z "$launchers" ] || install_args="$install_args --launchers $launchers"

# shellcheck source=hosts/versions.env
. "$here/versions.env"
mise_version() { mise --version 2>/dev/null | grep -Eo '^[0-9]+\.[0-9]+\.[0-9]+' | head -n1; }
mise_current() {
  [ "$(printf '%s\n%s\n' "$MISE_MIN" "$(mise_version)" | sort -t. -k1,1n -k2,2n -k3,3n | head -n1)" = "$MISE_MIN" ]
}

step "1/7 mise"
if command -v mise >/dev/null 2>&1; then
  if ! mise_current; then
    echo "mise $(mise_version) is older than $MISE_MIN; upgrading"
    if command -v brew >/dev/null 2>&1 && brew list --formula mise >/dev/null 2>&1; then
      brew upgrade mise
    else
      mise self-update --yes
    fi
  fi
  mise_current || { echo "bootstrap.sh: mise $(mise_version) is older than $MISE_MIN; upgrade it and run this again" >&2; exit 1; }
  echo "mise $(mise_version)"
else
  curl -fsS https://mise.run | sh
  PATH="$HOME/.local/bin:$PATH"
  command -v mise >/dev/null 2>&1 || { echo "bootstrap.sh: mise did not install; see https://mise.jdx.dev" >&2; exit 1; }
fi

step "2/7 agent-kit setup and secrets"
kit_root=${AGENT_KIT_ROOT:-$HOME/Projects/JorisJonkers-dev/agent-kit}
[ -x "$kit_root/installer/setup-workstation.sh" ] || {
  echo "bootstrap.sh: no agent-kit at $kit_root; clone it there or set AGENT_KIT_ROOT" >&2
  exit 1
}
git -C "$kit_root" pull --ff-only --quiet || echo "bootstrap.sh: could not update $kit_root; using it as it is" >&2
"$kit_root/installer/setup-workstation.sh" || {
  echo "bootstrap.sh: agent-kit setup did not finish; fix what it reports and run this again" >&2
  exit 1
}
sh "$here/secrets.sh" || {
  echo "bootstrap.sh: secrets are missing; fix the lines above and run this again" >&2
  exit 1
}

step "3/7 clients, toolchains and host config"
# shellcheck disable=SC2086 # install_args holds flags split on purpose; paths carry no spaces
sh "$here/install.sh" $install_args --apply || {
  echo "bootstrap.sh: prerequisites are missing; fix the lines above and run this again" >&2
  exit 1
}

step "4/7 sign in to $server"
# A stored sign-in the server still accepts is kept: listing the hosts needs one. Only a missing,
# expired or rejected sign-in opens the browser.
if (cd "$repo" && go run ./cmd/omnifleet hosts --server "$server") >/dev/null 2>&1; then
  echo "already signed in to $server"
else
  omnigent login "$server"
fi

step "5/7 the fleet's agents"
sh "$here/register-bundles.sh" --server "$server" --inventory "$inventory"

step "6/7 the host service"
env_file="$HOME/.omnigent/worker.env"
[ -f "$env_file" ] || { echo "bootstrap.sh: $env_file is missing; step 3 writes it" >&2; exit 1; }
command -v omnigent-fleet-host >/dev/null 2>&1 || PATH="$HOME/.local/bin:$PATH"
(
  set -a
  # shellcheck disable=SC1090 # written by install.sh
  . "$env_file"
  set +a
  OMNIGENT_WRAPPER_COMMAND=omnigent-fleet-host omnigent host enable --server "$server"
)

step "7/7 check"
sh "$here/secrets.sh"
# shellcheck disable=SC2086
sh "$here/install.sh" $install_args >/dev/null
# The server names the host after this machine's hostname. Its id goes into the inventory entry
# for --role, and the inventory's repository commits and pushes the change.
hosts=$(cd "$repo" && go run ./cmd/omnifleet hosts --inventory "$inventory") || {
  echo "bootstrap.sh: could not list the server's hosts; run omnigent login and this again" >&2
  exit 1
}
name=$(hostname)
host_id=$(printf '%s\n' "$hosts" | awk -F '\t' -v n="$name" -v s="${name%.local}" '$2 == n || $2 == s || $2 == s ".local" { print $1; exit }')
[ -n "$host_id" ] || { echo "bootstrap.sh: the server lists no host named $name yet; run this again in a minute" >&2; exit 1; }
tmp="$inventory.tmp.$$"
awk -v role="$role" -v id="$host_id" '
  /^[[:space:]]*-[[:space:]]*role:/ { here = ($0 ~ ("role:[[:space:]]*" role "([[:space:]]|$)")) }
  here && /^[[:space:]]*host_id:/ && !done { sub(/host_id:[[:space:]]*("[^"]*"|[^[:space:]#]*)/, "host_id: \"" id "\""); done = 1 }
  { print }
' "$inventory" > "$tmp" && mv "$tmp" "$inventory"
inv_dir=$(dirname "$inventory")
if git -C "$inv_dir" diff --quiet -- "$inventory" 2>/dev/null; then
  echo "this host is enrolled as $host_id; the inventory already records it"
elif git -C "$inv_dir" rev-parse --git-dir >/dev/null 2>&1; then
  git -C "$inv_dir" commit --quiet -m "chore(inventory): record the $role host id" -- "$inventory"
  git -C "$inv_dir" push --quiet || echo "bootstrap.sh: committed the host id; push $inv_dir yourself" >&2
  echo "this host is enrolled as $host_id, recorded in the inventory"
else
  echo "this host is enrolled as $host_id, written to $inventory"
fi
