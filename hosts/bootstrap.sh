#!/bin/sh
# Make this machine a connected host of the fleet, run by a separate worker account. Run it as
# yourself (the owner); it uses sudo for the steps that need it. Omnigent sessions never run as the
# owner: a session started in a folder sees that folder, and the owner's home holds SSH keys,
# GitHub tokens and employer credentials. The worker account has its own home, clones, toolchains
# and secrets, and none of the owner's.
#
#   sh hosts/bootstrap.sh --role desktop|laptop --inventory PATH [--ref BRANCH]
#
# Each step checks first and changes only what is missing, so it is safe to run again. The steps:
#   1. checks: the owner's home is closed to other accounts; the worker account exists (macOS:
#      created here, a hidden standard user; NixOS: from nix-config's omnigent module) and is no
#      administrator
#   2. the fleet's clone in the worker account (public, over HTTPS), at --ref (default main), and a
#      copy of the inventory
#   3. the worker's secrets, each written once into a file only the worker reads:
#      - LITELLM_OMNIGENT_KEY, copied from the owner's secret store (agent-kit setup mints it)
#      - the package proxy key, copied from agent-kit's package token file
#      - CLAUDE_CODE_OAUTH_TOKEN: paste the output of `claude setup-token` (personal subscription)
#      - the OpenCode API key (Zen and Go), pasted
#      - a GitHub fine-grained token for JorisJonkers-dev repositories (contents and pull requests,
#        read and write), pasted; stored by the worker's own gh
#   4. hosts/worker-bootstrap.sh, as the worker: toolchains, clients, host config, sign-in (it
#      prints a link you open) and the fleet's agents
#   5. the host service, as the worker: a launchd daemon on macOS (written here), the systemd unit
#      on NixOS (from nix-config), started at boot without anyone logged in
#   6. this host's id written into the inventory, committed and pushed
set -eu

worker=omnigent
role=''
inventory=''
ref=main
while [ $# -gt 0 ]; do
  case $1 in
    --role) role=$2; shift 2 ;;
    --inventory) inventory=$2; shift 2 ;;
    --ref) ref=$2; shift 2 ;;
    *) echo "bootstrap.sh: unknown argument $1" >&2; exit 2 ;;
  esac
done
[ -n "$role" ] && [ -n "$inventory" ] || { echo "usage: bootstrap.sh --role desktop|laptop --inventory PATH [--ref BRANCH]" >&2; exit 2; }
case $inventory in
  /*) ;;
  *) inventory="$PWD/$inventory" ;;
esac
[ -f "$inventory" ] || { echo "bootstrap.sh: no inventory at $inventory" >&2; exit 2; }
[ "$(id -u)" -ne 0 ] || { echo "bootstrap.sh: run it as yourself, not root; it asks for sudo itself" >&2; exit 2; }
[ "$(id -un)" != "$worker" ] || { echo "bootstrap.sh: run it as the owner, not as $worker" >&2; exit 2; }
server=$(sed -n 's/^server:[[:space:]]*//p' "$inventory" | head -n1)
[ -n "$server" ] || { echo "bootstrap.sh: the inventory names no server" >&2; exit 2; }
os=$(uname -s)

step() { printf '\n== %s\n' "$1"; }
fail() { echo "bootstrap.sh: $1" >&2; exit 1; }

# as_worker CMD...: run a command as the worker, with its own PATH and no environment of the
# owner's. It starts in /: sudo keeps the working directory, and the owner's, under a home closed
# to the worker, would fail every command that looks at it.
as_worker() {
  cd /
  sudo -u "$worker" -H env -i HOME="$worker_home" USER="$worker" LOGNAME="$worker" SHELL=/bin/sh \
    PATH="$worker_home/.local/bin:/opt/homebrew/bin:/etc/profiles/per-user/$worker/bin:/run/current-system/sw/bin:/usr/local/bin:/usr/bin:/bin" \
    LANG="${LANG:-C.UTF-8}" OMNIFLEET_OMNIGENT_FROM_PYPI="${OMNIFLEET_OMNIGENT_FROM_PYPI:-}" "$@"
}
# put_file PATH: write stdin into a file of the worker's that only the worker reads.
put_file() {
  # shellcheck disable=SC2016 # expanded by the worker's shell
  as_worker sh -c 'umask 077; mkdir -p "$(dirname "$1")"; cat > "$1.tmp" && mv "$1.tmp" "$1"' _ "$1"
}
has_file() { as_worker test -s "$1"; }
# ask LABEL: read one secret from the terminal without echoing it.
ask() {
  printf '%s: ' "$1" >&2
  stty -echo 2>/dev/null || true
  IFS= read -r value || value=''
  stty echo 2>/dev/null || true
  printf '\n' >&2
  [ -n "$value" ] || fail "nothing pasted for $1"
  printf '%s' "$value"
}

step "1/6 checks and the worker account"
case $os in
  Darwin) mode=$(stat -f %Lp "$HOME") ;;
  *) mode=$(stat -c %a "$HOME") ;;
esac
case $mode in
  700 | 750 | 710) ;;
  *) fail "your home $HOME has mode $mode, so other accounts can read into it; run chmod 700 \"$HOME\" and this again" ;;
esac
if ! id "$worker" >/dev/null 2>&1; then
  [ "$os" = Darwin ] || fail "there is no $worker account; enable nix-config's omnigent module on this host and rebuild"
  echo "creating the hidden standard account $worker (sudo)"
  # A random password nobody keeps: the account never logs in.
  sudo sysadminctl -addUser "$worker" -fullName "Omnigent worker" -home "/Users/$worker" \
    -password "$(openssl rand -base64 33)" >/dev/null 2>&1 || fail "sysadminctl could not create $worker"
  sudo dscl . create "/Users/$worker" IsHidden 1
  sudo createhomedir -c -u "$worker" >/dev/null
fi
worker_home=$(cd / && sudo -u "$worker" -H sh -c 'echo "$HOME"')
[ -d "$worker_home" ] || fail "the $worker account has no home at $worker_home"
if [ "$os" = Darwin ]; then
  ! dseditgroup -o checkmember -m "$worker" admin >/dev/null 2>&1 || fail "$worker is an administrator; remove it from the admin group"
else
  ! id -nG "$worker" | tr ' ' '\n' | grep -qx -e wheel -e sudo -e admin || fail "$worker may use sudo; remove it from wheel"
fi
echo "worker account $worker, home $worker_home"

step "2/6 the fleet's clone and the inventory"
clone="$worker_home/Projects/JorisJonkers-dev/omnigent-fleet"
if as_worker test -d "$clone/.git"; then
  as_worker git -C "$clone" fetch --quiet origin
else
  as_worker git clone --quiet https://github.com/JorisJonkers-dev/omnigent-fleet.git "$clone"
fi
as_worker git -C "$clone" checkout --quiet "$ref"
as_worker git -C "$clone" merge --quiet --ff-only "origin/$ref"
echo "$clone at $(as_worker git -C "$clone" rev-parse --short HEAD) ($ref)"
secrets="$worker_home/.config/omnigent-worker"
worker_inventory="$secrets/inventory.yaml"
put_file "$worker_inventory" < "$inventory"

step "3/6 the worker's secrets"
if has_file "$secrets/LITELLM_OMNIGENT_KEY"; then
  echo "ok: LITELLM_OMNIGENT_KEY"
else
  key=$(agent-kit-secret get LITELLM_OMNIGENT_KEY) || fail "your secret store has no LITELLM_OMNIGENT_KEY; run agent-kit setup, which mints it"
  printf '%s' "$key" | put_file "$secrets/LITELLM_OMNIGENT_KEY"
  echo "wrote LITELLM_OMNIGENT_KEY"
fi
packages="$worker_home/.config/jorisjonkers/packages-token"
if has_file "$packages"; then
  echo "ok: the package proxy key"
else
  own="${XDG_CONFIG_HOME:-$HOME/.config}/jorisjonkers/packages-token"
  [ -s "$own" ] || fail "no package proxy key at $own; run agent-kit setup, which writes it"
  put_file "$packages" < "$own"
  echo "wrote the package proxy key"
fi
if has_file "$secrets/CLAUDE_CODE_OAUTH_TOKEN"; then
  echo "ok: the Claude token"
else
  echo "Run 'claude setup-token' in another terminal, signed in to your personal subscription, and paste the token."
  ask "Claude token" | put_file "$secrets/CLAUDE_CODE_OAUTH_TOKEN"
  echo "wrote the Claude token"
fi
opencode_auth="$worker_home/.local/share/opencode/auth.json"
if has_file "$opencode_auth"; then
  echo "ok: the OpenCode key"
else
  echo "Paste your OpenCode API key (https://opencode.ai/auth); it serves Zen and the Go plan."
  key=$(ask "OpenCode API key")
  printf '{"opencode": {"type": "api", "key": "%s"}}\n' "$key" | put_file "$opencode_auth"
  echo "wrote the OpenCode key"
fi
if as_worker gh auth status --hostname github.com >/dev/null 2>&1; then
  echo "ok: GitHub"
else
  echo "Create a fine-grained token at https://github.com/settings/personal-access-tokens/new:"
  echo "  resource owner JorisJonkers-dev, all repositories, Contents and Pull requests read and write."
  ask "GitHub token" | as_worker gh auth login --hostname github.com --git-protocol https --with-token
  echo "signed the worker's gh in"
fi
as_worker gh auth setup-git --hostname github.com
# The coordinator commits as the owner: the owner reviews and is the author of record.
as_worker git config --global user.name "$(git config --global user.name)"
as_worker git config --global user.email "$(git config --global user.email)"

step "4/6 the worker's half"
as_worker sh "$clone/hosts/worker-bootstrap.sh" --role "$role" --inventory "$worker_inventory" ||
  fail "the worker's half did not finish; fix what it reports and run this again"

step "5/6 the host service"
if [ "$os" = Darwin ]; then
  label=dev.jorisjonkers.omnigent-worker
  plist="/Library/LaunchDaemons/$label.plist"
  log="$worker_home/.omnigent/logs/host/service.log"
  as_worker mkdir -p "$(dirname "$log")"
  # The daemon runs as the worker at boot, without anyone logged in: `omnigent host enable` can only
  # install a launch agent for the account that runs it, which needs that account's login.
  sudo tee "$plist" >/dev/null <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key><string>$label</string>
  <key>UserName</key><string>$worker</string>
  <key>ProgramArguments</key>
  <array>
    <string>$worker_home/.local/bin/omnigent-fleet-host</string>
    <string>host-service-entry</string>
    <string>--server</string>
    <string>$server</string>
  </array>
  <key>EnvironmentVariables</key>
  <dict>
    <key>HOME</key><string>$worker_home</string>
    <key>USER</key><string>$worker</string>
    <key>LOGNAME</key><string>$worker</string>
    <key>SHELL</key><string>/bin/zsh</string>
    <key>PATH</key><string>$worker_home/.local/bin:/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin</string>
  </dict>
  <key>WorkingDirectory</key><string>$worker_home</string>
  <key>RunAtLoad</key><true/>
  <key>KeepAlive</key><dict><key>SuccessfulExit</key><false/></dict>
  <key>ThrottleInterval</key><integer>10</integer>
  <key>StandardOutPath</key><string>$log</string>
  <key>StandardErrorPath</key><string>$log</string>
</dict>
</plist>
PLIST
  sudo chown root:wheel "$plist"
  sudo chmod 644 "$plist"
  sudo launchctl bootout "system/$label" >/dev/null 2>&1 || true
  sudo launchctl bootstrap system "$plist" || fail "launchd did not load $plist"
  echo "started $label as $worker; log $log"
else
  unit=omnigent-host.service
  systemctl cat "$unit" >/dev/null 2>&1 || fail "there is no $unit; enable nix-config's omnigent module on this host and rebuild"
  sudo systemctl restart "$unit"
  echo "restarted $unit"
fi

step "6/6 check"
name=$(hostname)
host_id=''
tries=0
while [ -z "$host_id" ] && [ "$tries" -lt 30 ]; do
  tries=$((tries + 1))
  # shellcheck disable=SC2016 # expanded by the worker's shell
  hosts=$(as_worker sh -c 'cd "$1" && PATH="$(MISE_CEILING_PATHS="$1/hosts" mise --cd "$1/hosts/workers" bin-paths | paste -sd: -):$PATH" go run ./cmd/omnifleet hosts --server "$2"' _ "$clone" "$server" 2>/dev/null) || hosts=''
  host_id=$(printf '%s\n' "$hosts" | awk -F '\t' -v n="$name" -v s="${name%.local}" '($2 == n || $2 == s || $2 == s ".local") && $3 == "online" { print $1; exit }')
  [ -n "$host_id" ] || sleep 4
done
[ -n "$host_id" ] || fail "the server lists no online host named $name; see the service log and run this again"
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
