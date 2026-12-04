#!/bin/sh
# Prepare this machine as one connected host of the fleet, as the account that runs the workers.
#
#   sh hosts/install.sh --role desktop|laptop --inventory PATH [--launchers DIR] [--apply]
#
# Without --apply it only checks: the pinned clients, agent-kit's launchers and secret reader,
# and what ~/.omnigent/config.yaml would become. With --apply it also writes that file, or a
# sibling config.yaml.omnifleet when one with other content is already there, never overwriting.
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

# OpenCode runs natively, so it is not in the rendered config: read the role's profiles instead.
if awk -v r="$role" '/role:/ { cur = ($0 ~ "role: " r "([^a-z-]|$)") } cur && /profiles:/ && /opencode/ { found = 1 } END { exit !found }' "$inventory"; then
  if command -v opencode >/dev/null 2>&1; then
    have=$(opencode --version 2>/dev/null | grep -Eo '[0-9]+\.[0-9]+\.[0-9]+' | head -n1)
    if ! version_ge "$have" "$OPENCODE_MIN" || version_ge "$have" "$OPENCODE_BELOW"; then
      need "opencode >=$OPENCODE_MIN,<$OPENCODE_BELOW (have $have)" "install a matching OpenCode for the worker account, or leave the OpenCode profiles out of this host's inventory entry"
    fi
  else
    need "opencode >=$OPENCODE_MIN,<$OPENCODE_BELOW" "install OpenCode for the worker account"
  fi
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
