#!/bin/sh
# Prepare this machine as one connected host of the fleet, as your own account (hosts/bootstrap.sh runs it).
#
#   sh hosts/install.sh --role desktop|laptop --inventory PATH [--launchers DIR] [--apply]
#
# Without --apply it only checks: the pinned clients, the worker toolchains, agent-kit's launchers
# and secret reader, and what ~/.omnigent/config.yaml and ~/.omnigent/worker.env would become.
# With --apply it also installs what is missing (the omnigent client, the worker toolchains with
# pi) and writes those files. Both files are generated: one with other content is replaced, and
# the old one is kept as *.bak.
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

omnigent_version() { command -v omnigent >/dev/null 2>&1 && omnigent --version 2>/dev/null | grep -Eo '[0-9]+\.[0-9]+\.[0-9]+' | head -n1; }
have=$(omnigent_version || true)
# Through the package proxy, which holds a release back for 7 days. OMNIFLEET_OMNIGENT_FROM_PYPI=1
# installs the pinned client from pypi.org instead, for the days the server runs a release the
# proxy does not serve yet.
if [ "$have" != "$OMNIGENT_VERSION" ] && [ "$apply" = true ] && command -v uv >/dev/null 2>&1; then
  if [ "${OMNIFLEET_OMNIGENT_FROM_PYPI:-}" = 1 ]; then
    uv tool install --force --default-index https://pypi.org/simple "omnigent==$OMNIGENT_VERSION" || true
  else
    uv tool install --force "omnigent==$OMNIGENT_VERSION" || true
  fi
  PATH="$HOME/.local/bin:$PATH"
  have=$(omnigent_version || true)
fi
[ "$have" = "$OMNIGENT_VERSION" ] || need "omnigent $OMNIGENT_VERSION${have:+ (have $have)}" \
  "the package proxy may still hold it back (7 days from release); OMNIFLEET_OMNIGENT_FROM_PYPI=1 installs it from pypi.org"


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
  # Downloads and their attestation checks fail now and then on a flaky network; try again.
  tries=0
  while [ -n "$missing_tools" ] && [ "$apply" = true ] && [ "$tries" -lt 3 ]; do
    tries=$((tries + 1))
    [ "$tries" -eq 1 ] || { echo "mise install: try $tries of 3" >&2; sleep $((tries * 5)); }
    # A version manager's Ruby settings (RVM's GEM_HOME and GEM_PATH) break mise's gem installs.
    env -u GEM_HOME -u GEM_PATH -u RUBYOPT -u RUBYLIB mise --cd "$here/workers" install || true
    check_mise
  done
  [ -z "$missing_tools" ] || need "worker toolchains: $missing_tools" "mise trust \"$here/workers/mise.toml\" && mise --cd \"$here/workers\" install"
else
  need mise "curl https://mise.run | sh"
fi

# OpenCode runs natively, so it is not in the rendered config: the routes file says when it is
# needed — any opencode-native route that is not disabled. OpenCode 2 ships only through
# Homebrew (agent-kit setup installs it), with no 2.0.x left to pin, so a newer 2.x is accepted
# and Omnigent's own range check is turned off for workers (OMNIGENT_OPENCODE_SKIP_VERSION_CHECK
# in worker.env). docs/verification.md records the check that a session still runs.
opencode_skip=''
if awk '/harness: opencode-native/ { h = 1 } /^[[:space:]]*status:/ { if (h && $2 != "disabled") found = 1; h = 0 } END { exit !found }' "$repo/policy/routes.yaml"; then
  if command -v opencode >/dev/null 2>&1; then
    have=$(opencode --version 2>/dev/null | grep -Eo '[0-9]+\.[0-9]+\.[0-9]+' | head -n1)
    if ! version_ge "$have" "$OPENCODE_MIN" || version_ge "$have" "$OPENCODE_MAJOR_BELOW"; then
      need "opencode >=$OPENCODE_MIN,<$OPENCODE_MAJOR_BELOW (have $have)" "brew upgrade opencode, or leave the OpenCode profiles out of this host's inventory entry"
    elif version_ge "$have" "$OPENCODE_BELOW"; then
      echo "note: opencode $have is newer than Omnigent's tested range (<$OPENCODE_BELOW); workers run it with the range check off" >&2
      opencode_skip='
# OpenCode is newer than the range Omnigent 0.24 tested; it runs with that check off.
OMNIGENT_OPENCODE_SKIP_VERSION_CHECK=1'
    fi
  else
    need "opencode >=$OPENCODE_MIN" "run agent-kit setup (it installs OpenCode 2 with Homebrew)"
  fi
fi

# The environment the host service must start with. A mise shim resolves a tool from the mise.toml
# of the directory it runs in, and a worker runs in its own workspace, where no mise.toml pins
# these tools: there a shim fails ("No version is set"), and Omnigent reads a harness that fails
# to report its version as too old. So PATH names each pinned tool's bin directory itself, and
# the toolchain variables mise would set come along. MISE_CEILING_PATHS keeps this repository's own
# mise.toml (its build tools) out. A worker keeps its build caches in its own session home.
tools_root=$(printf '%s\n' "$config" | awk '/read_paths:/ { g = 1; next } g && $1 == "-" { sub(/^[[:space:]]*-[[:space:]]*/, ""); sub(/^["'"'"']/, ""); sub(/["'"'"']$/, ""); print; exit }')
[ -n "$tools_root" ] || { echo "install.sh: the rendered host config names no tools_root" >&2; exit 2; }

tool_path=''
tool_vars=''
if command -v mise >/dev/null 2>&1; then
  tool_path=$(MISE_CEILING_PATHS="$here" mise --cd "$here/workers" bin-paths 2>/dev/null | paste -sd: -) || tool_path=''
  # GOBIN and CARGO_HOME would point installs and caches into the shared toolchains; left out.
  tool_vars=$(MISE_CEILING_PATHS="$here" mise --cd "$here/workers" env 2>/dev/null |
    grep -E '^export (GOROOT|JAVA_HOME|RUSTUP_HOME|RUSTUP_TOOLCHAIN)=' | sed 's/^export //' | tr -d "'\"") || tool_vars=''
fi
[ -n "$tool_path" ] || need "the worker toolchains' bin directories" "mise --cd \"$here/workers\" install"

worker_env="# The environment the host service starts every worker session with: each pinned toolchain's
# bin directory first on PATH (hosts/workers/mise.toml), and the toolchain variables. Neither
# systemd's EnvironmentFile nor launchd expands variables, so PATH is written out in full. The
# package proxy settings are not here: omnigent-fleet-host adds them at service start, from
# agent-kit's package token file.
PATH=$tool_path:$HOME/.local/bin:/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin${tool_vars:+
$tool_vars}
# The coordinator's omnifleet reads this clone's policy and the private inventory.
OMNIFLEET_POLICY=$repo/policy
OMNIFLEET_INVENTORY=$inventory$opencode_skip"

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

# omnifleet on PATH, for the coordinator's fleet-routing skill: resolve picks a worker's model and
# hosts lists the host ids. It is built from this clone, so a pull and a new install update it.
fleet_cli="$HOME/.local/bin/omnifleet"
if [ "$apply" = true ]; then
  if (cd "$repo" && env -u GOBIN go build -o "$fleet_cli" ./cmd/omnifleet); then
    echo "built $fleet_cli"
  else
    need "omnifleet on PATH" "(cd \"$repo\" && go build -o \"$fleet_cli\" ./cmd/omnifleet)"
  fi
elif [ ! -x "$fleet_cli" ]; then
  echo "--- $fleet_cli would be built (the coordinator's routing helper)"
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
    cp "$worker_env_file" "$worker_env_file.bak"
    printf '%s\n' "$worker_env" > "$worker_env_file"
    echo "replaced $worker_env_file; the old one is $worker_env_file.bak"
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
    cp "$target" "$target.bak"
    printf '%s\n' "$config" > "$target"
    echo "replaced $target; the old one is $target.bak"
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
echo "prerequisites present"
