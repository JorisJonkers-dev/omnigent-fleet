#!/bin/sh
# Make this machine a connected host of the fleet: one command, run as yourself (the owner), safe to
# run again. Omnigent sessions never run as the owner: a session sees the folder it starts in, and
# the owner's home holds SSH keys, tokens and employer credentials. The fleet runs as a separate
# worker account, `omnigent`, with its own home, clones, clients, keys and sign-ins.
#
#   sh hosts/setup.sh --role laptop|desktop --inventory PATH [--ref BRANCH] [--check] [--migrate] [--no-agent-kit]
#
#   --check     report each step's state and change nothing
#   --no-agent-kit  skip step 0, agent-kit's workstation setup (the four gateway keys step 3 copies)
#   --migrate   also copy your Claude, Codex, OpenCode, Pi and Vibe history into the worker
#               account: every agent home not signed in with an @nedap.com address (the
#               employer's), with paths rewritten to the worker's home and no credentials
#               (hosts/migrate.sh), and your clones under ~/Projects/<owner> with the worktrees
#               that hold work, without build output. With --check it shows what it would copy.
#
# Steps (each checks first and changes only what is missing or stale):
#   0 agent kit  agent-kit's workstation setup, run as you (the four gateway keys step 3 copies);
#                its failures do not stop the setup and do not count as missing. --no-agent-kit
#                skips it
#   1 account    your home is closed to other accounts; the worker account exists and is no
#                administrator (macOS: created here; NixOS: nix-config's omnigent module)
#   2 clone      the fleet's public clone in the worker's ~/Projects, at --ref, and the inventory
#   3 secrets    the worker's keys and sign-ins, each in a file only the worker reads: the four
#                gateway keys (copied from yours), the two Vibe plans' keys (the Study one copied
#                from yours after `vibe-study --login`, else pasted once), a Claude token and
#                one GitHub token per owner (pasted once), and your git identity
#   4 worker     as the worker: toolchains and clients (Claude Code, Codex, Pi, OpenCode, Vibe, gh),
#                the omnigent client, the harness configs (every model through the gateway except
#                the Claude, Codex and Vibe accounts), launchers, the Codex and Omnigent
#                sign-ins, and the fleet's agents on the server
#   5 migrate    with --migrate: your agent history, as above
#   6 service    the host service as the worker, at boot, with nobody logged in
#   7 host id    this host's id in the inventory, committed and pushed
#
# The script runs itself again as the worker for step 4 (--worker); that half never reads the
# owner's home.
set -eu

worker=omnigent
# The GitHub owners the worker gets a token for (one fine-grained token each).
token_owners=${FLEET_TOKEN_OWNERS:-JorisJonkers-dev ExtraToast}
# What the worker's tokens may do: work on code, issues and pull requests, re-run CI and edit
# workflows; read alerts, deployments and Pages. Override with FLEET_TOKEN_PERMISSIONS.
token_permissions=${FLEET_TOKEN_PERMISSIONS:-contents=write&pull_requests=write&issues=write&statuses=write&actions=write&workflows=write&code_quality=read&security_events=read&vulnerability_alerts=read&secret_scanning_alerts=read&deployments=read&pages=read&metadata=read}
# The keys Vibe's launcher starts on (policy/routes.yaml, route vibe): the Study plan's, the
# personal plan's and the gateway's for the API allowance.
vibe_keys='MISTRAL_STUDY_API_KEY MISTRAL_PERSONAL_API_KEY LITELLM_OMNIGENT_VIBE_KEY'
here=$(cd "$(dirname "$0")" && pwd)
repo=$(dirname "$here")

role='' inventory='' ref=main check=false migrate=false no_agent_kit=false phase=owner
while [ $# -gt 0 ]; do
  case $1 in
    --role) role=$2; shift 2 ;;
    --inventory) inventory=$2; shift 2 ;;
    --ref) ref=$2; shift 2 ;;
    --check) check=true; shift ;;
    --migrate) migrate=true; shift ;;
    --no-agent-kit) no_agent_kit=true; shift ;;
    --worker) phase=worker; shift ;;
    -h | --help) sed -n '2,/^set -eu/p' "$0" | sed '$d; s/^# \{0,1\}//'; exit 0 ;;
    *) echo "setup.sh: unknown argument $1 (see --help)" >&2; exit 2 ;;
  esac
done
[ -n "$role" ] && [ -n "$inventory" ] || { echo "usage: setup.sh --role laptop|desktop --inventory PATH [--ref BRANCH] [--check] [--migrate] [--no-agent-kit]" >&2; exit 2; }
case $inventory in /*) ;; *) inventory="$PWD/$inventory" ;; esac
[ -f "$inventory" ] || { echo "setup.sh: no inventory at $inventory" >&2; exit 2; }
# Not the folder this was started in: after `sudo su` that is still the other account's, where git
# and agent-kit's setup fail on files you may not read.
cd "$HOME"
server=$(sed -n 's/^server:[[:space:]]*//p' "$inventory" | head -n1)
[ -n "$server" ] || { echo "setup.sh: the inventory names no server" >&2; exit 2; }
os=$(uname -s)

# ---- output ----------------------------------------------------------------------------------
if [ -t 1 ] && [ -z "${NO_COLOR:-}" ]; then
  b=$(printf '\033[1m') g=$(printf '\033[32m') y=$(printf '\033[33m') r=$(printf '\033[31m') d=$(printf '\033[2m') n=$(printf '\033[0m')
else
  b='' g='' y='' r='' d='' n=''
fi
# tail_of FILE: the end of a log, dimmed and with any credential in a URL masked.
tail_of() { [ -s "$1" ] && tail -n 15 "$1" | sed -E 's#://[^/@ ]+@#://***@#g; s/^/    /' | sed "s/^/$d/; s/\$/$n/" >&2; return 0; }
section() { printf '\n%s%s%s\n' "$b" "$1" "$n"; }
ok() { printf '  %s✓%s %s\n' "$g" "$n" "$1"; }
did() { printf '  %s+%s %s\n' "$y" "$n" "$1"; }
would() { printf '  %s~%s %s %s(--check: not changed)%s\n' "$y" "$n" "$1" "$d" "$n"; }
note() { printf '  %s·%s %s\n' "$d" "$n" "$1"; }
missing=0
miss() { printf '  %s✗%s %s\n    %sfix:%s %s\n' "$r" "$n" "$1" "$d" "$n" "$2" >&2; missing=$((missing + 1)); }
fail() { printf '  %s✗%s %s\n' "$r" "$n" "$1" >&2; exit 1; }

# put PATH CONTENT LABEL: write a generated file when it differs, keeping other content as *.bak.
put() {
  if [ -e "$1" ] && printf '%s\n' "$2" | cmp -s - "$1"; then
    ok "$3"
  elif [ "$check" = true ]; then
    would "$3 ($1)"
  else
    mkdir -p "$(dirname "$1")"
    [ ! -e "$1" ] || cp "$1" "$1.bak"
    printf '%s\n' "$2" > "$1"
    did "$3 ($1${4:+, the old one is $1.bak})"
  fi
}

# load_daemon PLIST LABEL: write PLIST from stdin as a root launchd daemon, then load it. Written
# through a .new file so a run that dies halfway leaves the loaded plist untouched; bootout before
# bootstrap so a second run replaces the job instead of failing on the one already loaded.
load_daemon() {
  sudo tee "$1.new" >/dev/null
  sudo mv "$1.new" "$1"
  sudo chown root:wheel "$1"
  sudo chmod 644 "$1"
  sudo launchctl bootout "system/$2" >/dev/null 2>&1 || true
  sudo launchctl bootstrap system "$1" || fail "launchd did not load $1"
}

# version_ge A B: A >= B, numerically per dot-separated field.
version_ge() { [ "$(printf '%s\n%s\n' "$2" "$1" | sort -t. -k1,1n -k2,2n -k3,3n | head -n1)" = "$2" ]; }

# ================================================================================================
# The worker's half: run as the worker account, from its own clone, by step 4.
# ================================================================================================
worker_phase() {
  [ "$(id -un)" = "$worker" ] || { echo "setup.sh --worker runs as $worker" >&2; exit 2; }
  cd "$HOME"
  # mbx's Cargo shim (written by `mbx setup`, in mbx's data directory) and its cache, which every
  # sandbox may write (omnifleet host-config --home).
  if [ "$os" = Darwin ]; then mbx_data="$HOME/Library/Application Support/mbx"; else mbx_data="$HOME/.local/share/mbx"; fi
  mbx_cache="$HOME/.cache/mbx"
  # zword's store and import root (docs/zword.md), which every sandbox shares (host-config --home).
  zword_store="$HOME/.cache/zword-store"
  zword_samples="$HOME/.local/share/zword-samples"
  # shellcheck source=hosts/versions.env
  . "$here/versions.env"
  secrets="${XDG_CONFIG_HOME:-$HOME/.config}/omnigent-worker"
  bin="$HOME/.local/bin"
  acp_homes="$HOME/.local/libexec/omnigent-fleet"
  PATH="$bin:$PATH"
  log="$HOME/.local/state/omnigent-worker"
  mkdir -p "$log"
  # NixOS: precompiled toolchains run through nix-ld. mise finds it by NIX_LD, which this clean
  # environment lacks, and without it compiles node, python and ruby from source, which fails
  # with no compiler on the host. The same variables go into every worker session (4c); the host
  # wrapper resolves them to store paths at each start, because a sandbox reads /nix/store
  # (host-config --nix-store) but has no /run/current-system.
  nix_ld=''
  nix_store=''
  if [ -e /etc/NIXOS ] && [ -e /run/current-system/sw/share/nix-ld/lib/ld.so ]; then
    nix_store=--nix-store
    NIX_LD=/run/current-system/sw/share/nix-ld/lib/ld.so
    NIX_LD_LIBRARY_PATH=/run/current-system/sw/share/nix-ld/lib
    MISE_ALL_COMPILE=false
    export NIX_LD NIX_LD_LIBRARY_PATH MISE_ALL_COMPILE
    nix_ld="
NIX_LD=$NIX_LD
NIX_LD_LIBRARY_PATH=$NIX_LD_LIBRARY_PATH"
  elif [ -e /etc/NIXOS ]; then
    miss "nix-ld" "enable programs.nix-ld in nix-config (devWorkstation does) and deploy"
  fi

  section "  4a toolchains and clients"
  have=$(mise --version 2>/dev/null | grep -Eo '[0-9]+\.[0-9]+\.[0-9]+' | head -n1 || true)
  if [ -n "$have" ] && version_ge "$have" "$MISE_MIN"; then
    ok "mise $have"
  elif [ "$check" = true ]; then
    would "install mise >= $MISE_MIN into $bin"
  else
    curl -fsSL https://mise.run | MISE_INSTALL_PATH="$bin/mise" sh >/dev/null && did "mise $(mise --version | grep -Eo '[0-9]+\.[0-9]+\.[0-9]+' | head -n1)"
  fi
  if command -v mise >/dev/null 2>&1; then
    mise trust --quiet "$here/workers/mise.toml" 2>/dev/null || true
    gaps=$(mise --cd "$here/workers" ls --missing 2>/dev/null | awk '{print $1}' | paste -sd' ' -) || gaps='unknown'
    tries=0
    while [ -n "$gaps" ] && [ "$check" = false ] && [ "$tries" -lt 3 ]; do
      tries=$((tries + 1))
      [ "$tries" -eq 1 ] || { note "mise install: try $tries of 3"; sleep $((tries * 5)); }
      env -u GEM_HOME -u GEM_PATH -u RUBYOPT -u RUBYLIB mise --cd "$here/workers" install >"$log/mise-install.log" 2>&1 || true
      gaps=$(mise --cd "$here/workers" ls --missing 2>/dev/null | awk '{print $1}' | paste -sd' ' -) || gaps='unknown'
    done
    if [ -z "$gaps" ]; then ok "the pinned toolchains and clients (hosts/workers/mise.toml)"
    elif [ "$check" = true ]; then would "install $gaps"
    else
      tail_of "$log/mise-install.log"
      miss "toolchains not installed: $gaps" "the lines above are the end of $log/mise-install.log; run this again once that is fixed"
    fi
    tools=$(MISE_CEILING_PATHS="$here" mise --cd "$here/workers" bin-paths 2>/dev/null | paste -sd: -) || tools=''
    [ -z "$tools" ] || PATH="$tools:$PATH"
    # mbx runs every Cargo command of every session against one shared cache: compilations, managed
    # target directories (cleaned up by mbx itself) and one compile scheduler for the host. Its
    # Cargo shim goes first on the sessions' PATH (worker.env, below); `mbx setup` writes it, and
    # points rust-analyzer's background check at it. It edits no mise or shell config here: mise
    # is not activated in this script, so setup keeps to the shim.
    mbx_exe=$(mise --cd "$here/workers" which mbx 2>/dev/null || true)
    if [ -z "$mbx_exe" ]; then miss "mbx" "hosts/workers/mise.toml pins mr-boxington; the mise install above did not install it"
    elif [ "$check" = true ]; then
      if env -u MISE_SHELL "$mbx_exe" setup --status >/dev/null 2>&1; then ok "mbx's Cargo shim"; else would "run mbx setup"; fi
    elif env -u MISE_SHELL "$mbx_exe" setup </dev/null >"$log/mbx-setup.log" 2>&1 && mkdir -p "$mbx_cache"; then
      did "mbx's Cargo shim in $mbx_data/bin, cache $mbx_cache"
    else
      tail_of "$log/mbx-setup.log"
      miss "mbx setup" "the lines above are the end of $log/mbx-setup.log"
    fi
    # zword (docs/zword.md): the pinned release must report the pinned commit, and its store and
    # import root are folders only the worker opens. An existing folder is never changed.
    zword_exe=$(mise --cd "$here/workers" which zword 2>/dev/null || true)
    if [ -z "$zword_exe" ]; then
      [ "$check" = true ] || miss "zword" "hosts/workers/mise.toml pins github:sai2fast/zword; the mise install above did not install it"
    elif "$zword_exe" --version 2>/dev/null | grep -q "(commit $(printf %.12s "$ZWORD_COMMIT"),"; then
      ok "zword $("$zword_exe" --version | head -n1)"
    else
      miss "zword is not built from commit $ZWORD_COMMIT ($("$zword_exe" --version 2>/dev/null | head -n1))" "the pin in hosts/workers/mise.toml and ZWORD_COMMIT in hosts/versions.env must name one release"
    fi
    for dir in "$zword_store" "$zword_samples"; do
      if [ -d "$dir" ]; then
        mode=$(stat -c %a "$dir" 2>/dev/null || stat -f %Lp "$dir")
        if [ "$mode" = 700 ]; then ok "$dir (mode 700)"; else miss "$dir has mode $mode" "chmod 700 \"$dir\""; fi
      elif [ "$check" = true ]; then would "create $dir (mode 700)"
      else (umask 077 && mkdir -p "$dir") && chmod 700 "$dir" && did "$dir (mode 700)"; fi
    done
    # mise's npm installer skips install scripts, and Claude Code's puts its native program in
    # place; without it `claude --version` fails, which Omnigent reports as a CLI too old to use.
    cc=$(mise --cd "$here/workers" where npm:@anthropic-ai/claude-code 2>/dev/null || true)
    if [ -n "$cc" ] && ! "$cc/node_modules/.bin/claude" --version >/dev/null 2>&1; then
      if [ "$check" = true ]; then would "run Claude Code's install script"
      elif (cd "$cc/node_modules/@anthropic-ai/claude-code" && node install.cjs) >"$log/claude-postinstall.log" 2>&1 &&
        "$cc/node_modules/.bin/claude" --version >/dev/null 2>&1; then
        did "Claude Code's native program ($("$cc/node_modules/.bin/claude" --version | head -n1))"
      else
        tail_of "$log/claude-postinstall.log"
        miss "Claude Code's native program" "the lines above are the end of $log/claude-postinstall.log"
      fi
    fi
  else
    [ "$check" = true ] || miss "mise" "curl https://mise.run | sh, as $worker"
    tools=''
  fi
  for c in claude codex pi vibe-acp gh go uv; do
    command -v "$c" >/dev/null 2>&1 || [ "$check" = true ] || miss "$c" "it is pinned in hosts/workers/mise.toml; run this again"
  done
  # Homebrew stays off the worker's PATH: the owner's own clients live there (a second Codex among
  # them), and the worker has one of each. Only OpenCode is taken from it, by a link.
  for oc in /opt/homebrew/bin/opencode /usr/local/bin/opencode; do
    [ -x "$oc" ] || continue
    if [ "$(readlink "$bin/opencode" 2>/dev/null)" = "$oc" ]; then :
    elif [ "$check" = true ]; then would "link $bin/opencode to $oc"
    else mkdir -p "$bin" && ln -sf "$oc" "$bin/opencode" && did "linked $bin/opencode to $oc"; fi
    break
  done
  # tmux: Omnigent runs every native harness (Claude Code, Codex, Pi, OpenCode) in tmux and
  # refuses one older than 3.3. macOS: Homebrew's, linked like OpenCode; NixOS: nix-config's
  # services.omnigentWorker puts it on the system PATH.
  for tm in /opt/homebrew/bin/tmux /usr/local/bin/tmux; do
    [ -x "$tm" ] || continue
    if [ "$(readlink "$bin/tmux" 2>/dev/null)" = "$tm" ]; then :
    elif [ "$check" = true ]; then would "link $bin/tmux to $tm"
    else mkdir -p "$bin" && ln -sf "$tm" "$bin/tmux" && did "linked $bin/tmux to $tm"; fi
    break
  done
  have=$(tmux -V 2>/dev/null | grep -Eo '[0-9]+\.[0-9]+' | head -n1)
  if [ -z "$have" ]; then
    miss "tmux" "brew install tmux (macOS) or deploy nix-config's services.omnigentWorker (NixOS)"
  elif version_ge "$have.0" "$TMUX_MIN"; then ok "tmux $have"
  else miss "tmux >= $TMUX_MIN (have $have)" "brew upgrade tmux (macOS) or nix-config (NixOS)"; fi
  # One Codex: the pinned one, in the default ~/.codex. Counted by the file each entry resolves
  # to, so a folder that is on PATH twice is one Codex.
  codexes=$(IFS=:; for dir in $PATH; do [ -x "$dir/codex" ] && readlink -f "$dir/codex"; done | sort -u | grep -c . || true)
  if [ "$codexes" -gt 1 ]; then miss "$codexes codex binaries on the worker's PATH" "remove all but the pinned one (hosts/workers/mise.toml)"
  elif [ "$codexes" -eq 1 ]; then ok "one codex, $(command -v codex), home ~/.codex"; fi
  if command -v opencode >/dev/null 2>&1; then
    have=$(opencode --version 2>/dev/null | grep -Eo '[0-9]+\.[0-9]+\.[0-9]+' | head -n1)
    if ! version_ge "$have" "$OPENCODE_MIN" || version_ge "$have" "$OPENCODE_MAJOR_BELOW"; then
      miss "opencode >=$OPENCODE_MIN,<$OPENCODE_MAJOR_BELOW (have $have)" "brew upgrade opencode (macOS) or the nix-config package (NixOS)"
    else
      ok "opencode $have (the system's)"
    fi
  else
    miss "opencode" "brew install opencode (macOS) or nix-config's agent workstation role (NixOS)"
  fi

  section "  4b the omnigent client"
  omnigent_version() { command -v omnigent >/dev/null 2>&1 && omnigent --version 2>/dev/null | grep -Eo '[0-9]+\.[0-9]+\.[0-9]+' | head -n1; }
  have=$(omnigent_version || true)
  # From pypi.org, without the 7-day release age, like the other agent clients.
  index='--default-index https://pypi.org/simple'
  if [ "$have" = "$OMNIGENT_VERSION" ]; then
    ok "omnigent $have"
  elif [ "$check" = true ]; then
    would "install omnigent $OMNIGENT_VERSION${have:+ (have $have)}"
  else
    # shellcheck disable=SC2086 # an optional pair of words
    uv tool install --force --python "$OMNIGENT_PYTHON" $index "omnigent==$OMNIGENT_VERSION" >"$log/omnigent-install.log" 2>&1 || true
    have=$(omnigent_version || true)
    if [ "$have" = "$OMNIGENT_VERSION" ]; then did "omnigent $have"
    else
      tail_of "$log/omnigent-install.log"
      miss "omnigent $OMNIGENT_VERSION${have:+ (have $have)}" "the lines above are the end of $log/omnigent-install.log"
    fi
  fi
  # The fleet's fixes to the installed omnigent, until upstream ships them (hosts/patches/omnigent,
  # each file says what it fixes). A reinstall drops them; this applies them again. git apply runs
  # in the package folder and never looks above it for a repository.
  # The Python beside the omnigent the version check above ran.
  omnigent_py="$(dirname "$(readlink -f "$(command -v omnigent || echo /nonexistent)")")/python"
  site=$("$omnigent_py" -I -c 'import omnigent, os; print(os.path.dirname(os.path.dirname(omnigent.__file__)))' 2>/dev/null || true)
  # A patch that changed since it was applied fits neither way: the old version is in the files.
  # A clean reinstall of the same version removes every patch, and the loop below applies them all
  # again. `task patches` keeps each one fitting the clean release.
  stale=''
  for patch in "$here"/patches/omnigent/*.patch; do
    [ -e "$patch" ] && [ -n "$site" ] || continue
    GIT_CEILING_DIRECTORIES="$site" git -C "$site" apply -R --check "$patch" 2>/dev/null ||
      GIT_CEILING_DIRECTORIES="$site" git -C "$site" apply --check "$patch" 2>/dev/null ||
      stale="$stale $(basename "$patch" .patch)"
  done
  if [ -z "$stale" ]; then :
  elif [ "$check" = true ]; then
    would "reinstall omnigent $OMNIGENT_VERSION to take the changed patch$stale"
  else
    # shellcheck disable=SC2086 # an optional pair of words
    uv tool install --force --reinstall --python "$OMNIGENT_PYTHON" $index "omnigent==$OMNIGENT_VERSION" >"$log/omnigent-install.log" 2>&1 || true
    did "reinstalled omnigent $(omnigent_version || echo '?') to take the changed patch$stale"
  fi
  for patch in "$here"/patches/omnigent/*.patch; do
    [ -e "$patch" ] || continue
    name=$(basename "$patch" .patch)
    if [ -z "$site" ]; then
      miss "omnigent patch $name" "install omnigent first (above), then run this again"
    elif GIT_CEILING_DIRECTORIES="$site" git -C "$site" apply -R --check "$patch" 2>/dev/null; then
      ok "omnigent patch $name"
    elif [ "$check" = true ] && case " $stale " in *" $name "*) true ;; *) false ;; esac; then
      would "apply omnigent patch $name after the reinstall"
    elif ! GIT_CEILING_DIRECTORIES="$site" git -C "$site" apply --check "$patch" 2>/dev/null; then
      miss "omnigent patch $name does not fit omnigent ${have:-?}" "drop it if this omnigent has the fix, or rebase it on this version"
    elif [ "$check" = true ]; then
      would "apply omnigent patch $name"
    elif GIT_CEILING_DIRECTORIES="$site" git -C "$site" apply "$patch"; then
      did "omnigent patch $name"
    else
      miss "omnigent patch $name" "git -C \"$site\" apply \"$patch\""
    fi
  done
  fleet_cli="$bin/omnifleet"
  if [ "$check" = true ]; then
    note "omnifleet is rebuilt from this clone on every run"
  elif (cd "$repo" && env -u GOBIN go build -o "$fleet_cli" ./cmd/omnifleet); then
    ok "omnifleet, built from this clone"
  else
    miss "omnifleet" "(cd \"$repo\" && go build -o \"$fleet_cli\" ./cmd/omnifleet)"
  fi
  export OMNIFLEET_POLICY="$repo/policy" OMNIFLEET_INVENTORY="$inventory"
  omnifleet() { if [ -x "$fleet_cli" ]; then "$fleet_cli" "$@"; else (cd "$repo" && go run ./cmd/omnifleet "$@"); fi; }

  section "  4c launchers and harness configs"
  for script in omnigent-fleet-host mbx-memory.sh:mbx-memory claude gh git-credential-fleet; do
    src="$here/${script%%:*}"
    dst="$bin/${script#*:}"
    if cmp -s "$src" "$dst"; then ok "$dst"
    elif [ "$check" = true ]; then would "copy $dst"
    else mkdir -p "$bin" && cp "$src" "$dst" && chmod 755 "$dst" && did "$dst"; fi
  done
  # Vibe's own directory: its launcher, its config and its keys (the two plans' and the gateway's),
  # which only Vibe's sandbox reads (hosts/vibe-acp). No sandbox reads $secrets.
  vibe_home="$acp_homes/vibe"
  # vibe_key_absent NAME: a plan without a key only takes that account from Vibe, so it holds nothing
  # up; the gateway's key is one of the four agent-kit mints.
  vibe_key_absent() {
    case $1 in
      LITELLM_*) miss "Vibe's $1" "run hosts/setup.sh as the owner" ;;
      *) note "no $1: Vibe runs on its other accounts; run hosts/setup.sh as the owner to add it" ;;
    esac
  }
  if [ -e "$bin/vibe-acp" ]; then
    if [ "$check" = true ]; then would "remove the old launcher $bin/vibe-acp"
    else rm -f "$bin/vibe-acp" && did "removed the old launcher $bin/vibe-acp"; fi
  fi
  if cmp -s "$here/vibe-acp" "$vibe_home/vibe-acp"; then ok "$vibe_home/vibe-acp"
  elif [ "$check" = true ]; then would "copy $vibe_home/vibe-acp"
  else mkdir -p "$vibe_home" && chmod 700 "$vibe_home" && cp "$here/vibe-acp" "$vibe_home/vibe-acp" && chmod 755 "$vibe_home/vibe-acp" && did "$vibe_home/vibe-acp"; fi
  put "$vibe_home/config.toml" "$(omnifleet harness-config --harness vibe)" "the Vibe config"
  for name in $vibe_keys; do
    if [ ! -s "$secrets/$name" ]; then vibe_key_absent "$name"
    elif cmp -s "$secrets/$name" "$vibe_home/keys/$name"; then ok "Vibe's $name in $vibe_home"
    elif [ "$check" = true ]; then would "copy Vibe's $name to $vibe_home"
    else (umask 077 && mkdir -p "$vibe_home/keys" && cp "$secrets/$name" "$vibe_home/keys/$name") && chmod 600 "$vibe_home/keys/$name" && did "Vibe's $name in $vibe_home"; fi
  done
  # The one key of before the plans had their own.
  if [ -e "$vibe_home/key" ]; then
    if [ "$check" = true ]; then would "remove $vibe_home/key"
    else rm -f "$vibe_home/key" && did "removed $vibe_home/key"; fi
  fi
  config=$(omnifleet host-config --role "$role" --launchers "$bin" --secrets-dir "$secrets" --acp-homes "$acp_homes" --home "$HOME" $nix_store)
  # Two parts of this file are written by Omnigent, not by the fleet config; keep both. The host
  # writes its identity (host: host_id, name) on its first start: without it the next start
  # mints a new host. Signing in writes the default server (server:): without it the CLI, such
  # as `omnigent import`, talks to a local server that knows no host ("host not found").
  host_block=$(awk '/^(host|server):/ { keep = 1; print; next } keep && /^[^[:space:]]/ { keep = 0 } keep' "$HOME/.omnigent/config.yaml" 2>/dev/null || true)
  printf '%s\n' "$host_block" | grep -q '^server:' || host_block="server: $server${host_block:+
$host_block}"
  config="$config
$host_block"
  put "$HOME/.omnigent/config.yaml" "$config" "Omnigent's host config"
  opencode_cfg=$(omnifleet harness-config --harness opencode --secrets-dir "$secrets") || opencode_cfg=''
  if [ -n "$opencode_cfg" ]; then
    put "${XDG_CONFIG_HOME:-$HOME/.config}/opencode/opencode.json" "$opencode_cfg" "OpenCode's gateway providers"
  else
    miss "OpenCode's config" "check the worker's gateway keys in $secrets"
  fi
  # Claude Code asks for its first-run choices before anything else; the worker has made them.
  [ -s "$HOME/.claude.json" ] || put "$HOME/.claude.json" '{"hasCompletedOnboarding": true, "theme": "dark"}' "Claude Code's first-run state"
  # git reaches each owner's repositories with that owner's token; gh picks it the same way.
  if [ "$(git config --global credential.https://github.com.helper 2>/dev/null)" = "$bin/git-credential-fleet" ]; then
    ok "git's credential helper"
  elif [ "$check" = true ]; then
    would "set git's credential helper to $bin/git-credential-fleet"
  else
    git config --global credential.https://github.com.useHttpPath true
    git config --global credential.https://github.com.helper "$bin/git-credential-fleet"
    did "git's credential helper"
  fi

  tools_root=$(printf '%s\n' "$config" | awk '/read_paths:/ { g = 1; next } g && $1 == "-" { sub(/^[[:space:]]*-[[:space:]]*/, ""); gsub(/["'"'"']/, ""); print; exit }')
  [ -n "$tools_root" ] || fail "the rendered host config names no tools_root"
  tool_vars=$(MISE_CEILING_PATHS="$here" mise --cd "$here/workers" env 2>/dev/null |
    grep -E '^export (GOROOT|JAVA_HOME|RUSTUP_HOME|RUSTUP_TOOLCHAIN)=' | sed 's/^export //' | tr -d "'\"") || tool_vars=''
  # Rust builds share the host: Cargo starts one rustc per core in every session, so a few
  # concurrent builds fill the builds cgroup. Each session gets a quarter of the cores (at least
  # two), and dev and test builds keep only line tables (file and line in backtraces), which
  # shrinks what the linker holds in memory. Both override the repository's own settings.
  cores=$(getconf _NPROCESSORS_ONLN 2>/dev/null || echo 8)
  cargo_jobs=$((cores / 4))
  [ "$cargo_jobs" -ge 2 ] || cargo_jobs=2
  opencode_skip=''
  if command -v opencode >/dev/null 2>&1 && version_ge "$(opencode --version | grep -Eo '[0-9]+\.[0-9]+\.[0-9]+' | head -n1)" "$OPENCODE_BELOW"; then
    opencode_skip='
# OpenCode is newer than the range Omnigent tested; it runs with that check off.
OMNIGENT_OPENCODE_SKIP_VERSION_CHECK=1'
  fi
  put "$HOME/.omnigent/worker.env" "# The environment every worker session starts with (written by hosts/setup.sh): each pinned
# toolchain's bin directory first on PATH, not mise shims, which fail outside a pinned directory.
# PATH is quoted: on macOS mbx's shim lives under ~/Library/Application Support.
PATH=\"$mbx_data/bin:$bin:$tools:/run/current-system/sw/bin:/usr/local/bin:/usr/bin:/bin\"${tool_vars:+
$tool_vars}
OMNIFLEET_POLICY=$repo/policy
OMNIFLEET_INVENTORY=$inventory
OMNIFLEET_SECRETS_DIR=$secrets
CARGO_BUILD_JOBS=$cargo_jobs
CARGO_PROFILE_DEV_DEBUG=line-tables-only
CARGO_PROFILE_TEST_DEBUG=line-tables-only
# Cargo resolves no crate version published less than 7 days ago unless Cargo.lock already holds
# it (Cargo 1.100, registry.global-min-publish-age); an environment variable, since a sandboxed
# session's CARGO_HOME is private and reads no ~/.cargo/config.toml.
CARGO_REGISTRY_GLOBAL_MIN_PUBLISH_AGE=\"7 days\"
# mbx (hosts/workers/mise.toml): one cache every session reads and writes, which the host config
# grants every sandbox; test binaries wait for the same compile scheduler as the compilers;
# crates that read CARGO_MANIFEST_DIR still let their dependents share across checkouts; and
# everything mbx keeps (compilations, managed targets, incremental state) stays within one budget.
MBX_CACHE_DIR=$mbx_cache
MBX_SCHEDULER_TESTS=1
MBX_SHARE_WORKSPACE_ROOT=1
MBX_GC_MAX_TOTAL_SIZE=$MBX_BUDGET$nix_ld$opencode_skip" "the session environment"

  section "  4d sign-ins"
  for name in LITELLM_OMNIGENT_KEY LITELLM_OMNIGENT_OPENCODE_KEY LITELLM_OMNIGENT_FREE_KEY LITELLM_OMNIGENT_VIBE_KEY CLAUDE_CODE_OAUTH_TOKEN; do
    [ -s "$secrets/$name" ] || miss "$name" "step 3 writes it; run setup.sh again as the owner"
  done
  if ! command -v codex >/dev/null 2>&1; then
    miss "Codex sign-in" "codex is not installed (4a); run this again once it is"
  elif codex login status >/dev/null 2>&1; then
    ok "Codex, signed in"
  elif [ "$check" = true ]; then
    would "sign Codex in to your personal ChatGPT account"
  else
    printf '  Codex: sign in with your %spersonal%s ChatGPT account; open the link it prints and enter the code.\n' "$b" "$n"
    if codex login --device-auth; then did "Codex, signed in"; else miss "Codex sign-in" "run setup.sh again"; fi
  fi
  if ! command -v omnigent >/dev/null 2>&1; then
    miss "Omnigent sign-in" "omnigent is not installed (4b); run this again once it is"
  elif omnifleet hosts --server "$server" --policy "$repo/policy" --inventory "$inventory" >/dev/null 2>&1; then
    ok "Omnigent, signed in"
  elif [ "$check" = true ]; then
    would "sign the worker in to $server"
  else
    printf '  Omnigent: open the link below and sign in as yourself.\n'
    if BROWSER="echo" omnigent login "$server"; then did "Omnigent, signed in"; else miss "Omnigent sign-in" "run setup.sh again"; fi
  fi

  section "  4e the fleet's agents"
  if [ "$check" = true ]; then
    note "the agents are registered from bundles/ on every run"
  elif sh "$here/register-bundles.sh" --server "$server" --inventory "$inventory" >/dev/null 2>&1; then
    ok "agents registered on $server"
  else
    miss "agent registration" "sh \"$here/register-bundles.sh\", as $worker, shows why"
  fi
  [ "$missing" -eq 0 ] || exit 1
}

if [ "$phase" = worker ]; then
  worker_phase
  exit 0
fi

# ================================================================================================
# The owner's half.
# ================================================================================================
[ "$(id -u)" -ne 0 ] || { echo "setup.sh: run it as yourself, not root; it asks for sudo itself" >&2; exit 2; }
[ "$(id -un)" != "$worker" ] || { echo "setup.sh: run it as the owner, not as $worker" >&2; exit 2; }
printf '%sOmnigent fleet setup%s: %s as %s, worker account %s\n' "$b" "$n" "$(hostname)" "$role" "$worker"
[ "$check" = false ] || note "--check: nothing is changed"

# as_worker CMD...: a command as the worker, from /, with none of the owner's environment: sudo
# keeps the working directory, and the owner's is under a home the worker cannot enter.
as_worker() {
  (cd / && sudo -u "$worker" -H env -i HOME="$worker_home" USER="$worker" LOGNAME="$worker" SHELL=/bin/sh \
    PATH="$worker_home/.local/bin:/etc/profiles/per-user/$worker/bin:/run/current-system/sw/bin:/usr/local/bin:/usr/bin:/bin" \
    LANG="${LANG:-C.UTF-8}" TERM="${TERM:-dumb}" NO_COLOR="${NO_COLOR:-}" \
    "$@")
}
# put_secret PATH: stdin into a file only the worker reads.
put_secret() {
  # shellcheck disable=SC2016 # expanded by the worker's shell
  as_worker sh -c 'umask 077; mkdir -p "$(dirname "$1")"; cat > "$1.tmp" && mv "$1.tmp" "$1"' _ "$1"
}
has_secret() { as_worker test -s "$1"; }
ask() {
  printf '    %s: ' "$1" >&2
  stty -echo 2>/dev/null || true
  IFS= read -r value || value=''
  stty echo 2>/dev/null || true
  printf '\n' >&2
  [ -n "$value" ] || fail "nothing pasted for $1"
  printf '%s' "$value"
}

section "0/7 agent kit"
# agent-kit's workstation setup, run as the owner: it mints the four gateway keys in your secret
# store, which step 3 copies into the worker's. It reports its own steps and exits non-zero when
# one fails; that must not stop this setup (the keys land on the next run) and must not count
# toward missing, which gates the service start. --check is passed through: with --check it
# reports and changes nothing. --no-agent-kit skips the step.
if [ "$no_agent_kit" = true ]; then
  note "agent-kit setup skipped (--no-agent-kit)"
elif ! command -v curl >/dev/null 2>&1 || ! command -v bash >/dev/null 2>&1; then
  note "agent-kit setup skipped: no curl or bash on PATH; run agent-kit's setup-workstation.sh yourself"
else
  kit_url=https://github.com/JorisJonkers-dev/agent-kit/releases/latest/download/setup-workstation.sh
  kit=$(mktemp)
  if curl -fsSL "$kit_url" -o "$kit" && [ -s "$kit" ]; then
    kit_args=''
    [ "$check" = true ] && kit_args=--check
    # shellcheck disable=SC2086 # empty, or the one word --check
    if bash "$kit" $kit_args; then
      ok "agent-kit setup${kit_args:+ ($kit_args)}"
    else
      note "agent-kit setup reported failures; read its 'Still to do' list above and run this again once they are fixed"
    fi
  else
    note "agent-kit's setup-workstation.sh could not be fetched; run it yourself: curl -fsSL $kit_url | bash"
  fi
  rm -f "$kit"
fi

section "1/7 account"
case $os in Darwin) mode=$(stat -f %Lp "$HOME") ;; *) mode=$(stat -c %a "$HOME") ;; esac
case $mode in
  700 | 750 | 710) ok "your home is closed to other accounts (mode $mode)" ;;
  *) fail "your home $HOME has mode $mode; run chmod 700 \"$HOME\" and this again" ;;
esac
if id "$worker" >/dev/null 2>&1; then
  :
elif [ "$os" != Darwin ]; then
  fail "there is no $worker account; enable nix-config's services.omnigentWorker on this host and deploy it"
elif [ "$check" = true ]; then
  would "create the hidden standard account $worker"
  exit 0
else
  # A random password nobody keeps: the account never logs in.
  sudo sysadminctl -addUser "$worker" -fullName "Omnigent worker" -home "/Users/$worker" \
    -password "$(openssl rand -base64 33)" >/dev/null 2>&1 || fail "sysadminctl could not create $worker"
  sudo dscl . create "/Users/$worker" IsHidden 1
  sudo createhomedir -c -u "$worker" >/dev/null
  did "created the hidden standard account $worker"
fi
# shellcheck disable=SC2016 # expanded by the worker's shell
worker_home=$(cd / && sudo -u "$worker" -H sh -c 'echo "$HOME"')
[ -d "$worker_home" ] || fail "the $worker account has no home at $worker_home"
if [ "$os" = Darwin ]; then
  ! dseditgroup -o checkmember -m "$worker" admin >/dev/null 2>&1 || fail "$worker is an administrator; remove it from the admin group"
else
  ! id -nG "$worker" | tr ' ' '\n' | grep -qx -e wheel -e sudo -e admin || fail "$worker may use sudo; remove it from wheel"
fi
ok "$worker, a standard account, home $worker_home"

section "2/7 clone"
clone="$worker_home/Projects/JorisJonkers-dev/omnigent-fleet"
secrets="$worker_home/.config/omnigent-worker"
worker_inventory="$secrets/inventory.yaml"
if as_worker test -d "$clone/.git"; then
  as_worker git -C "$clone" fetch --quiet origin
elif [ "$check" = true ]; then
  would "clone the fleet into $clone"
else
  as_worker git clone --quiet https://github.com/JorisJonkers-dev/omnigent-fleet.git "$clone"
fi
if as_worker test -d "$clone/.git"; then
  before=$(as_worker git -C "$clone" rev-parse --short HEAD)
  if [ "$check" = false ]; then
    as_worker git -C "$clone" checkout --quiet "$ref"
    as_worker git -C "$clone" merge --quiet --ff-only "origin/$ref"
  fi
  after=$(as_worker git -C "$clone" rev-parse --short HEAD)
  if [ "$before" = "$after" ]; then ok "$clone at $after ($ref)"; else did "$clone at $after ($ref, was $before)"; fi
fi
if has_secret "$worker_inventory" && as_worker cat "$worker_inventory" | cmp -s - "$inventory"; then
  ok "the inventory"
elif [ "$check" = true ]; then
  would "copy the inventory"
else
  put_secret "$worker_inventory" < "$inventory" && did "the inventory"
fi

section "3/7 secrets"
for name in LITELLM_OMNIGENT_KEY LITELLM_OMNIGENT_OPENCODE_KEY LITELLM_OMNIGENT_VIBE_KEY LITELLM_OMNIGENT_FREE_KEY; do
  if has_secret "$secrets/$name"; then
    ok "$name"
  elif ! key=$(agent-kit-secret get "$name" 2>/dev/null) || [ -z "$key" ]; then
    miss "$name is not in your secret store" "run agent-kit setup, which mints it (agent-kit registry: agents omnigent*)"
  elif [ "$check" = true ]; then
    would "copy $name"
  else
    printf '%s' "$key" | put_secret "$secrets/$name" && did "$name"
  fi
done
# The two Vibe plans. Mistral bills a Vibe key as the plan only when Vibe itself uses it, so the
# worker's Vibe holds the keys and no gateway does.
# is_api_key KEY: Mistral says this is a general API key, which spends the API allowance instead.
# An answer that does not say so, or none, passes.
is_api_key() {
  printf 'header = "Authorization: Bearer %s"\n' "$1" | curl -qsf -m 10 -K - https://console.mistral.ai/api/vibe/whoami 2>/dev/null |
    tr -d ' \t\r\n' | grep -qi '"plan_type":"api"'
}
for plan in STUDY:Study PERSONAL:personal; do
  name=MISTRAL_${plan%%:*}_API_KEY
  plan="the ${plan#*:} Vibe plan"
  if has_secret "$secrets/$name"; then
    ok "the key of $plan"
    continue
  fi
  key=$(agent-kit-secret get "$name" 2>/dev/null) || key=''
  if [ "$check" = true ]; then
    if [ -n "$key" ]; then would "copy the key of $plan"; else would "ask for the key of $plan"; fi
    continue
  fi
  if [ -z "$key" ]; then
    note "Open https://chat.mistral.ai/code/extensions signed in to the account of $plan, create a Vibe CLI key and paste it."
    key=$(ask "Key of $plan") || key=''
  fi
  if [ -z "$key" ]; then
    note "no key of $plan: Vibe runs on its other accounts; run setup.sh again to add it"
  elif is_api_key "$key"; then
    miss "the key of $plan is a general API key, which does not spend the plan" "create one at https://chat.mistral.ai/code/extensions, not at console.mistral.ai, and run setup.sh again"
  else
    printf '%s' "$key" | put_secret "$secrets/$name" && did "the key of $plan"
  fi
done
if has_secret "$secrets/CLAUDE_CODE_OAUTH_TOKEN"; then
  ok "the Claude token"
elif [ "$check" = true ]; then
  would "ask for a Claude token"
else
  note "Run 'claude setup-token' in another terminal, signed in to your personal subscription, and paste the token."
  ask "Claude token" | put_secret "$secrets/CLAUDE_CODE_OAUTH_TOKEN" && did "the Claude token"
fi
for owner in $token_owners; do
  file="$secrets/GITHUB_TOKEN_$(printf '%s' "$owner" | tr 'a-z-' 'A-Z_')"
  if has_secret "$file"; then
    ok "the GitHub token for $owner"
  elif [ "$check" = true ]; then
    would "ask for a GitHub token for $owner"
  else
    # A prefilled form (GitHub's URL parameters for fine-grained tokens): the owner, the
    # permissions and a year's lifetime are set; repository access is chosen in the form.
    url="https://github.com/settings/personal-access-tokens/new?name=omnigent-worker-$owner&description=Omnigent+worker+account+on+$(hostname -s)&target_name=$owner&expires_in=366&$token_permissions"
    note "Open this link, choose All repositories, and Generate token:"
    printf '    %s\n' "$url"
    ask "GitHub token for $owner" | put_secret "$file" && did "the GitHub token for $owner"
  fi
done
# The coordinator commits as you: you review and are the author of record.
for key in user.name user.email; do
  want=$(git config --global "$key" || true)
  have=$(as_worker git config --global "$key" 2>/dev/null || true)
  if [ -z "$want$have" ]; then
    miss "git $key is not set" "git config --global $key '...' in your own account, then run this again"
  elif [ -z "$want" ] || [ "$have" = "$want" ]; then
    # Yours is unset or unreadable: the worker keeps the one it has.
    ok "git $key"
  elif [ "$check" = true ]; then
    would "set git $key"
  else
    as_worker git config --global "$key" "$want" && did "git $key"
  fi
done

section "4/7 worker"
if ! as_worker test -f "$clone/hosts/setup.sh"; then
  fail "the worker's clone has no hosts/setup.sh; step 2 did not finish"
fi
flags="--worker --role $role --inventory $worker_inventory"
[ "$check" = false ] || flags="$flags --check"
# shellcheck disable=SC2086 # words of fixed flags
as_worker sh "$clone/hosts/setup.sh" $flags || missing=$((missing + 1))

section "5/7 migrate"
if [ "$migrate" = false ]; then
  note "skipped; --migrate copies your Claude, Codex, OpenCode, Pi and Vibe history"
else
  # shellcheck source=hosts/migrate.sh
  . "$here/migrate.sh"
  migrate_history
fi

section "6/7 service"
if [ "$check" = true ]; then
  note "the service is (re)started on every run that changes nothing else"
elif [ "$missing" -gt 0 ]; then
  fail "the steps above marked ✗ are not done; fix them and run this again, and the service starts once none is left"
elif [ "$os" = Darwin ]; then
  label=dev.jorisjonkers.omnigent-worker
  plist="/Library/LaunchDaemons/$label.plist"
  log="$worker_home/.omnigent/logs/host/service.log"
  as_worker mkdir -p "$(dirname "$log")"
  # A launchd daemon runs as the worker at boot without a login; `omnigent host enable` can only
  # install a launch agent for the account that runs it.
  load_daemon "$plist" "$label" <<PLIST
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
    <key>PATH</key><string>$worker_home/.local/bin:/usr/local/bin:/usr/bin:/bin</string>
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
  did "started $label as $worker (log $log)"
  # A second daemon sweeps the disk every Sunday at 04:00: scripts/disk-sweep.sh deletes the Cargo
  # build output no build has touched for a week and reports the worktrees nobody has touched for
  # two weeks (it deletes none of them). It runs the worker's clone of this repository, as the
  # worker, so the sweep changes with a pull, and logs beside the service. A missed run fires at
  # the next login, which is safe: the sweep deletes nothing that is in use and reports the rest.
  sweep_label=dev.jorisjonkers.omnigent-disk-sweep
  sweep_plist="/Library/LaunchDaemons/$sweep_label.plist"
  sweep_log="$worker_home/.omnigent/logs/host/disk-sweep.log"
  # The pinned toolchains' bin directories, from the worker's hosts/workers/mise.toml: a daemon
  # starts with none of the worker's shell setup, and cargo-clean-all is one of those tools.
  sweep_bins=$(as_worker env MISE_CEILING_PATHS="$here" mise --cd "$here/workers" bin-paths 2>/dev/null | paste -sd: -) || sweep_bins=''
  load_daemon "$sweep_plist" "$sweep_label" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key><string>$sweep_label</string>
  <key>UserName</key><string>$worker</string>
  <key>ProgramArguments</key>
  <array>
    <string>/bin/sh</string>
    <string>$clone/scripts/disk-sweep.sh</string>
  </array>
  <key>EnvironmentVariables</key>
  <dict>
    <key>HOME</key><string>$worker_home</string>
    <key>USER</key><string>$worker</string>
    <key>LOGNAME</key><string>$worker</string>
    <key>SHELL</key><string>/bin/zsh</string>
    <key>PATH</key><string>$worker_home/.local/bin${sweep_bins:+:$sweep_bins}:/usr/local/bin:/usr/bin:/bin</string>
  </dict>
  <key>WorkingDirectory</key><string>$worker_home</string>
  <key>StartCalendarInterval</key><dict><key>Weekday</key><integer>0</integer><key>Hour</key><integer>4</integer><key>Minute</key><integer>0</integer></dict>
  <key>StandardOutPath</key><string>$sweep_log</string>
  <key>StandardErrorPath</key><string>$sweep_log</string>
</dict>
</plist>
PLIST
  did "started $sweep_label as $worker, Sundays at 04:00 (log $sweep_log)"
else
  unit=omnigent-host.service
  systemctl cat "$unit" >/dev/null 2>&1 || fail "there is no $unit; enable nix-config's services.omnigentWorker and deploy"
  sudo systemctl restart "$unit"
  did "restarted $unit"
fi

section "7/7 host id"
if [ "$check" = true ]; then
  note "recorded once the service is online"
  [ "$missing" -eq 0 ] || exit 1
  exit 0
fi
# This host as Omnigent knows it: the id and name the host service saved in the worker's config
# on its first start, and keeps. `hostname` is only the fallback for a host not yet started: on
# macOS it follows the network (a campus Wi-Fi names the Mac wlan….example.edu), while the service
# keeps the name it first saw.
saved=$(as_worker awk '/^host:/ { h = 1; next } h && /^[^[:space:]]/ { h = 0 }
  h && $1 == "host_id:" { gsub(/["'"'"']/, "", $2); id = $2 } h && $1 == "name:" { gsub(/["'"'"']/, "", $2); nm = $2 }
  END { print id "\t" nm }' "$worker_home/.omnigent/config.yaml" 2>/dev/null || true)
saved_id=$(printf '%s' "$saved" | cut -f1)
name=$(printf '%s' "$saved" | cut -f2)
[ -n "$name" ] || name=$(hostname)
host_id=''
hosts_err=$(mktemp)
tries=0
while [ -z "$host_id" ] && [ "$tries" -lt 30 ]; do
  tries=$((tries + 1))
  # The policy and inventory by path: as_worker runs from /, where no policy/ is.
  hosts=$(as_worker "$worker_home/.local/bin/omnifleet" hosts --server "$server" --policy "$clone/policy" \
    --inventory "$worker_inventory" 2>"$hosts_err") || hosts=''
  host_id=$(printf '%s\n' "$hosts" | awk -F '\t' -v id="$saved_id" -v n="$name" -v s="${name%.local}" '
    $3 != "online" { next }
    id != "" && $1 == id { print $1; exit }
    id == "" && ($2 == n || $2 == s || $2 == s ".local") { print $1; exit }')
  [ -n "$host_id" ] || sleep 4
done
if [ -z "$host_id" ]; then
  [ -s "$hosts_err" ] && { note "omnifleet hosts said:"; tail_of "$hosts_err"; }
  [ -z "$hosts" ] || { note "the server lists:"; printf '%s\n' "$hosts" | sed 's/^/    /'; }
  note "the end of the service log:"
  as_worker tail -n 15 "$worker_home/.omnigent/logs/host/service.log" 2>/dev/null | sed 's/^/    /' || true
  rm -f "$hosts_err"
  fail "the server lists no online host ${saved_id:-named $name}${saved_id:+ ($name)}; run this again once the lines above are fixed"
fi
rm -f "$hosts_err"
tmp="$inventory.tmp.$$"
awk -v role="$role" -v id="$host_id" '
  /^[[:space:]]*-[[:space:]]*role:/ { here = ($0 ~ ("role:[[:space:]]*" role "([[:space:]]|$)")) }
  here && /^[[:space:]]*host_id:/ && !done { sub(/host_id:[[:space:]]*("[^"]*"|[^[:space:]#]*)/, "host_id: \"" id "\""); done = 1 }
  { print }
' "$inventory" > "$tmp" && mv "$tmp" "$inventory"
inv_dir=$(dirname "$inventory")
if git -C "$inv_dir" diff --quiet -- "$inventory" 2>/dev/null; then
  ok "enrolled as $host_id"
elif git -C "$inv_dir" rev-parse --git-dir >/dev/null 2>&1; then
  git -C "$inv_dir" commit --quiet -m "chore(inventory): record the $role host id" -- "$inventory"
  git -C "$inv_dir" push --quiet || note "committed; push $inv_dir yourself"
  did "enrolled as $host_id, recorded in the inventory"
else
  did "enrolled as $host_id, written to $inventory"
fi
printf '\n%sdone%s: the fleet runs on %s as %s.\n' "$g" "$n" "$name" "$worker"
