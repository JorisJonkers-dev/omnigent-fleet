#!/bin/sh
# Prepare this machine as one connected host of the fleet, as your own account (hosts/bootstrap.sh runs it).
#
#   sh hosts/install.sh --role desktop|laptop --inventory PATH [--launchers DIR] [--apply]
#
# Without --apply it only checks: the pinned clients, the worker toolchains, agent-kit's launchers
# and secret reader, and what ~/.omnigent/config.yaml and ~/.omnigent/worker.env would become.
# With --apply it also writes those files, or a sibling *.omnifleet when one with other content is
# already there, never overwriting.
# Sign-in and the host service stay manual, because both open a browser:
#   omnigent login <server>
#   omnigent host enable --server <server>
set -eu

here=$(cd "$(dirname "$0")" && pwd)
repo=$(dirname "$here")
# shellcheck source=hosts/versions.env
. "$here/versions.env"

role=''
inventory=''
launchers="$HOME/.local/bin"
apply=false
while [ $# -gt 0 ]; do
  case $1 in
    --role) role=$2; shift 2 ;;
    --inventory) inventory=$2; shift 2 ;;
    --launchers) launchers=$2; shift 2 ;;
    --apply) apply=true; shift ;;
    *) echo "install.sh: unknown argument $1" >&2; exit 2 ;;
  esac
done
[ -n "$role" ] && [ -n "$inventory" ] || { echo "usage: install.sh --role ROLE --inventory PATH [--launchers DIR] [--apply]" >&2; exit 2; }

# The omnifleet helper below runs from the repository, so a relative --inventory would break there.
case $inventory in
  /*) ;;
  *) inventory="$PWD/$inventory" ;;
esac

missing=0
need() { echo "missing: $1" >&2; echo "  fix: $2" >&2; missing=$((missing + 1)); }

# version_ge A B: A >= B, numerically per dot-separated field.
version_ge() {
  [ "$(printf '%s\n%s\n' "$2" "$1" | sort -t. -k1,1n -k2,2n -k3,3n | head -n1)" = "$2" ]
}

omnifleet() { (cd "$repo" && go run ./cmd/omnifleet "$@"); }

config=$(omnifleet host-config --inventory "$inventory" --role "$role" --launchers "$launchers")
server=$(sed -n 's/^server:[[:space:]]*//p' "$inventory" | head -n1)

if command -v omnigent >/dev/null 2>&1; then
  have=$(omnigent --version 2>/dev/null | grep -Eo '[0-9]+\.[0-9]+\.[0-9]+' | head -n1)
  [ "$have" = "$OMNIGENT_VERSION" ] || need "omnigent $OMNIGENT_VERSION (have $have)" "uv tool install --force omnigent==$OMNIGENT_VERSION"
else
  need "omnigent $OMNIGENT_VERSION" "uv tool install omnigent==$OMNIGENT_VERSION"
fi

command -v agent-kit-secret >/dev/null 2>&1 || need agent-kit-secret "run agent-kit setup for this account"

# Each launcher the rendered config names must exist and be executable.
for cmd in $(printf '%s\n' "$config" | sed -n 's/^[[:space:]]*-\{0,1\}[[:space:]]*command:[[:space:]]*//p'); do
  [ -x "$cmd" ] || need "$cmd" "run agent-kit setup for this account; it installs claude-personal, vibe-acp and vibe-study-acp"
done

# Each credential a gateway provider reads must be in the secret store. Only presence is checked;
# the value is never printed.
for name in $(printf '%s\n' "$config" | sed -n 's/.*auth_command: agent-kit-secret get //p'); do
  agent-kit-secret get "$name" >/dev/null 2>&1 || need "secret $name" "agent-kit-secret set $name (a gateway credential the owner issues)"
done

if printf '%s\n' "$config" | grep -q 'kind: gateway'; then
  if command -v pi >/dev/null 2>&1; then
    have=$(pi --version 2>/dev/null | grep -Eo '[0-9]+\.[0-9]+\.[0-9]+' | head -n1)
    [ "$have" = "$PI_VERSION" ] || need "pi $PI_VERSION (have $have)" "npm install -g $PI_PACKAGE@$PI_VERSION"
  else
    need "pi $PI_VERSION" "npm install -g $PI_PACKAGE@$PI_VERSION"
  fi
fi

# The worker toolchains come from mise (hosts/workers/mise.toml), and the rendered host config
# grants every worker read access to them. Trust is local metadata, so it is safe in check mode.
if command -v mise >/dev/null 2>&1; then
  # A refusal here is not fatal: the check below reports it with the fix.
  mise trust "$here/workers/mise.toml" || true
  check_mise() {
    # A failing check is never "nothing missing": it counts as missing, so --apply installs.
    # Warnings on stderr are not part of the list.
    missing_tools=$(mise --cd "$here/workers" ls --missing 2>/dev/null) ||
      missing_tools="unknown: mise --cd $here/workers ls --missing failed"
  }
  check_mise
  if [ -n "$missing_tools" ] && [ "$apply" = true ]; then
    mise --cd "$here/workers" install
    check_mise
  fi
  [ -z "$missing_tools" ] || need "worker toolchains: $missing_tools" "mise trust \"$here/workers/mise.toml\" && mise --cd \"$here/workers\" install"
else
  need mise "curl https://mise.run | sh"
fi

# OpenCode runs natively, so it is not in the rendered config: the routes file says when it is
# needed — any opencode-native route that is not disabled.
if awk '/harness: opencode-native/ { h = 1 } /^[[:space:]]*status:/ { if (h && $2 != "disabled") found = 1; h = 0 } END { exit !found }' "$repo/policy/routes.yaml"; then
  if command -v opencode >/dev/null 2>&1; then
    have=$(opencode --version 2>/dev/null | grep -Eo '[0-9]+\.[0-9]+\.[0-9]+' | head -n1)
    if ! version_ge "$have" "$OPENCODE_MIN" || version_ge "$have" "$OPENCODE_BELOW"; then
      need "opencode >=$OPENCODE_MIN,<$OPENCODE_BELOW (have $have)" "install a matching OpenCode, or leave the OpenCode profiles out of this host's inventory entry"
    fi
  else
    need "opencode >=$OPENCODE_MIN,<$OPENCODE_BELOW" "install OpenCode"
  fi
fi

# The environment the host service must start with: every worker session inherits the mise shims,
# so it runs the pinned toolchains and keeps its build caches in its own session home.
tools_root=$(printf '%s\n' "$config" | awk '/read_paths:/ { g = 1; next } g && $1 == "-" { sub(/^[[:space:]]*-[[:space:]]*/, ""); sub(/^["'"'"']/, ""); sub(/["'"'"']$/, ""); print; exit }')
[ -n "$tools_root" ] || { echo "install.sh: the rendered host config names no tools_root" >&2; exit 2; }

worker_env="# The environment the host service starts every worker session with: the mise shims
# first on PATH, so each session runs the pinned toolchains and keeps its build caches in its own
# session home. Neither systemd's EnvironmentFile nor launchd expands variables, so PATH is
# written out in full. The package proxy settings are not here: omnigent-fleet-host adds them at
# service start, from the secret store.
PATH=$tools_root/shims:$HOME/.local/bin:/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin"

# The host service's entry point, on PATH: hosts/bootstrap.sh enables the service through it.
wrapper="$HOME/.local/bin/omnigent-fleet-host"
if [ "$apply" = true ]; then
  mkdir -p "$HOME/.local/bin"
  if cmp -s "$here/omnigent-fleet-host" "$wrapper"; then
    echo "$wrapper is current"
  else
    cp "$here/omnigent-fleet-host" "$wrapper" && chmod 755 "$wrapper"
    echo "wrote $wrapper"
  fi
elif ! cmp -s "$here/omnigent-fleet-host" "$wrapper"; then
  echo "--- $wrapper would be written (the host service's entry point)"
fi

worker_env_file="$HOME/.omnigent/worker.env"
if [ "$apply" = true ]; then
  mkdir -p "$HOME/.omnigent"
  if [ ! -e "$worker_env_file" ]; then
    printf '%s\n' "$worker_env" > "$worker_env_file"
    echo "wrote $worker_env_file"
  elif printf '%s\n' "$worker_env" | cmp -s - "$worker_env_file"; then
    echo "$worker_env_file is current"
  else
    printf '%s\n' "$worker_env" > "$worker_env_file.omnifleet"
    echo "$worker_env_file has other content; wrote $worker_env_file.omnifleet to merge by hand"
  fi
else
  echo "--- $worker_env_file would hold:"
  printf '%s\n' "$worker_env"
fi

target="$HOME/.omnigent/config.yaml"
if [ "$apply" = true ]; then
  mkdir -p "$HOME/.omnigent"
  if [ ! -e "$target" ]; then
    printf '%s\n' "$config" > "$target"
    echo "wrote $target"
  elif printf '%s\n' "$config" | cmp -s - "$target"; then
    echo "$target is current"
  else
    printf '%s\n' "$config" > "$target.omnifleet"
    echo "$target has other content; wrote $target.omnifleet to merge by hand"
  fi
else
  echo "--- $target would hold:"
  printf '%s\n' "$config"
fi

echo
if [ "$missing" -gt 0 ]; then
  echo "$missing prerequisites missing" >&2
  exit 1
fi
echo "prerequisites present. Next, as this account:"
echo "  omnigent login $server"
echo "  omnigent host enable --server $server"
echo "then record the host id from \`omnifleet hosts\` in the inventory."
