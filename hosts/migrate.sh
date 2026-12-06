# shellcheck shell=sh
# Step 5 of hosts/setup.sh, sourced by it: copy the owner's agent history into the worker account.
#
# What moves is decided per agent home by the account it is signed in to: a home signed in with an
# @nedap.com address (the employer's) stays, whatever its name; every other home moves. A machine
# may have the profiles mixed up, with the work account in ~/.claude-personal and the personal one
# in ~/.claude, so the name of a home decides nothing. A home with no sign-in to read (Pi, Vibe and
# a key-only Codex hold none) moves, and the run says so.
#
#   Claude   ~/.claude (account in ~/.claude.json) and every ~/.claude-* (account in its
#            .claude.json): sessions, prompt history, memory, skills, agents, commands and
#            plugins, into the worker's one Claude home, ~/.claude
#   Codex    ~/.codex: sessions and prompt history (account in auth.json's id token)
#   OpenCode ~/.local/share/opencode/opencode.db (account rows): sessions
#   Pi       ~/.pi/agent/sessions
#   Vibe     ~/.vibe*/logs/session, into the worker's Vibe home
#
# Paths are rewritten from the owner's home to the worker's, so a session resumes in the worker's
# clone at the same place. No credential moves: no Claude or Codex sign-in, Claude settings without
# env, hooks or helpers, no OpenCode account or credential rows, no Pi auth, no Vibe .env. Each
# home moves once: a marker in the worker's secrets directory makes a later run skip it, so the
# copy never overwrites what the worker has written since.
#
# Uses from setup.sh: as_worker, worker_home, secrets, check, token_owners, ok, did, would, note,
# miss.
# shellcheck disable=SC2154,SC2016 # those come from setup.sh; quoted code expands elsewhere

employer_domain=${FLEET_EMPLOYER_DOMAIN:-nedap.com}

# account KIND FILE: the address a home is signed in with, or nothing.
account() {
  python3 - "$1" "$2" <<'PY' 2>/dev/null || true
import base64, json, sys
kind, path = sys.argv[1], sys.argv[2]
email = ""
if kind == "claude":
    email = (json.load(open(path)).get("oauthAccount") or {}).get("emailAddress", "")
elif kind == "codex":
    token = (json.load(open(path)).get("tokens") or {}).get("id_token", "")
    if token.count(".") == 2:
        part = token.split(".")[1]
        claims = json.loads(base64.urlsafe_b64decode(part + "=" * (-len(part) % 4)))
        email = claims.get("email", "")
print(email)
PY
}

# movable LABEL EMAIL: whether a home signed in as EMAIL moves, saying why.
movable() {
  domain=$(printf '%s' "${2##*@}" | tr '[:upper:]' '[:lower:]')
  case $2 in
    '') note "$1: no sign-in to read; it moves" ;;
    *) [ "$domain" != "$employer_domain" ] || { note "$1: signed in at $domain, the employer's; it stays"; return 1; }
       note "$1: signed in at $domain; it moves" ;;
  esac
}

migrated() { as_worker test -e "$secrets/migrated-$1"; }
mark() { as_worker sh -c 'umask 077; : > "$1"' _ "$secrets/migrated-$1"; }

# rewrite DIR: the owner's home becomes the worker's in every text file under DIR.
rewrite() {
  find "$1" -type f \( -name '*.json' -o -name '*.jsonl' -o -name '*.md' -o -name '*.toml' -o -name '*.txt' -o -name '*.yaml' \) \
    -exec env FROM="$HOME/" TO="$worker_home/" perl -pi -e 's/\Q$ENV{FROM}\E/$ENV{TO}/g' {} +
}

# ship SUBDIR: the staged SUBDIR into the worker's home, owned by the worker. Files the worker
# already has are kept.
ship() {
  tar -C "$stage" -cf - "$1" | as_worker tar -C "$worker_home" -xkf - 2>/dev/null || true
}

count() { find "$@" -type f -name '*.jsonl' 2>/dev/null | wc -l | tr -d ' '; }

migrate_claude_home() {
  src=$1 accounts=$2 name=$(basename "$1")
  marker="claude-${name#.}"
  if migrated "$marker"; then ok "Claude $name: moved before"; return; fi
  movable "Claude $name" "$(account claude "$accounts")" || return 0
  sessions=$(count "$src/projects")
  if [ "$check" = true ]; then would "Claude $name: $sessions sessions, its memory, skills, agents, commands and plugins"; return; fi
  okey=$(printf '%s' "$HOME" | tr '/.' '--')
  wkey=$(printf '%s' "$worker_home" | tr '/.' '--')
  out="$stage/.claude"
  rm -rf "$out" && mkdir -p "$out/projects"
  for entry in "$src/projects"/*/; do
    [ -d "$entry" ] || continue
    base=$(basename "$entry")
    case $base in "$okey"*) base="$wkey${base#"$okey"}" ;; esac
    rsync -a --chmod=u+w "$entry" "$out/projects/$base/"
  done
  # Skills and plugins may be links into other clones: copy what they point at.
  for item in CLAUDE.md skills agents commands plugins output-styles plans; do
    [ -e "$src/$item" ] && rsync -aL --chmod=u+w "$src/$item" "$out/"
  done
  # Settings without anything that runs or authenticates as the owner.
  if [ -f "$src/settings.json" ]; then
    python3 - "$src/settings.json" "$out/settings.json" <<'PY'
import json, sys
s = json.load(open(sys.argv[1]))
for k in ("env", "hooks", "statusLine", "apiKeyHelper", "awsAuthRefresh", "awsCredentialExport", "otelHeadersHelper"):
    s.pop(k, None)
json.dump(s, open(sys.argv[2], "w"), indent=2)
PY
  fi
  [ -f "$src/history.jsonl" ] && cp "$src/history.jsonl" "$out/history.$marker.jsonl"
  rewrite "$out"
  ship .claude
  # The prompt history of each home is appended to the worker's.
  if [ -f "$out/history.$marker.jsonl" ]; then
    as_worker sh -c 'cat "$1" >> "$2" && rm -f "$1"' _ "$worker_home/.claude/history.$marker.jsonl" "$worker_home/.claude/history.jsonl"
  fi
  mark "$marker"
  did "Claude $name: $sessions sessions, its memory, skills, agents, commands and plugins (settings without env, hooks or helpers)"
}

migrate_claude() {
  # ~/.claude-personal first, so its skills and settings win where two homes have the same.
  for dir in "$HOME/.claude-personal" "$HOME"/.claude-* "$HOME/.claude"; do
    [ -d "$dir" ] || continue
    case $dir in "$HOME/.claude-personal") [ "${seen_personal:-}" != 1 ] || continue; seen_personal=1 ;; esac
    if [ "$dir" = "$HOME/.claude" ]; then accounts="$HOME/.claude.json"; else accounts="$dir/.claude.json"; fi
    migrate_claude_home "$dir" "$accounts"
  done
}

migrate_codex() {
  src="$HOME/.codex"
  [ -d "$src" ] || { note "Codex: no $src"; return; }
  if migrated codex; then ok "Codex: moved before"; return; fi
  movable "Codex" "$(account codex "$src/auth.json")" || return 0
  sessions=$(count "$src/sessions" "$src/archived_sessions")
  if [ "$check" = true ]; then would "Codex: $sessions sessions and the prompt history"; return; fi
  out="$stage/.codex"
  mkdir -p "$out"
  for item in sessions archived_sessions; do
    [ -d "$src/$item" ] && rsync -a --chmod=u+w "$src/$item" "$out/"
  done
  [ -f "$src/history.jsonl" ] && cp "$src/history.jsonl" "$out/history.migrated.jsonl"
  rewrite "$out"
  ship .codex
  if [ -f "$out/history.migrated.jsonl" ]; then
    as_worker sh -c 'cat "$1" >> "$2" && rm -f "$1"' _ "$worker_home/.codex/history.migrated.jsonl" "$worker_home/.codex/history.jsonl"
  fi
  mark codex
  did "Codex: $sessions sessions and the prompt history"
}

migrate_opencode() {
  db="$HOME/.local/share/opencode/opencode.db"
  [ -f "$db" ] || { note "OpenCode: no $db"; return; }
  if migrated opencode; then ok "OpenCode: moved before"; return; fi
  email=$(python3 -c 'import sqlite3,sys
db=sqlite3.connect("file:%s?mode=ro" % sys.argv[1], uri=True)
rows=[]
for t in ("account","control_account"):
    try: rows += [r[0] for r in db.execute("SELECT email FROM %s" % t) if r[0]]
    except sqlite3.Error: pass
emp=[e for e in rows if e.lower().endswith("@"+sys.argv[2])]
print((emp or rows or [""])[0])' "$db" "$employer_domain" 2>/dev/null || true)
  movable "OpenCode" "$email" || return 0
  if as_worker test -s "$worker_home/.local/share/opencode/opencode.db"; then
    note "OpenCode: the worker has its own history already; left as it is"
    return
  fi
  sessions=$(sqlite3 -readonly "$db" "SELECT count(*) FROM session_v2")
  if [ "$check" = true ]; then would "OpenCode: $sessions sessions"; return; fi
  out="$stage/.local/share/opencode"
  mkdir -p "$out"
  sqlite3 "$db" ".timeout 10000" ".backup '$out/opencode.db'" ||
    { miss "OpenCode: its database could not be copied" "close OpenCode and run this again"; return; }
  # No sign-ins and no machine key; then every path to the worker's home. The path updates are
  # written out first: a reader of the copy still open while the cleaning runs locks it.
  fix_paths=$(sqlite3 "$out/opencode.db" "SELECT 'UPDATE \"' || m.name || '\" SET \"' || c.name || '\" = replace(\"' || c.name || '\", ''$HOME/'', ''$worker_home/'') WHERE typeof(\"' || c.name || '\") = ''text'' AND instr(\"' || c.name || '\", ''$HOME/'') > 0;' FROM sqlite_master m, pragma_table_info(m.name) c WHERE m.type = 'table' AND m.name NOT LIKE 'sqlite_%'") ||
    { miss "OpenCode: the copy could not be read" "report it; nothing was copied"; return; }
  # The sign-in tables differ between OpenCode releases; empty the ones this copy has.
  clear_signins=$(sqlite3 "$out/opencode.db" "SELECT 'DELETE FROM \"' || name || '\";' FROM sqlite_master WHERE type = 'table' AND name IN ('credential', 'account_state', 'account', 'control_account', 'machine')") ||
    { miss "OpenCode: the copy could not be read" "report it; nothing was copied"; return; }
  printf '%s\n' "PRAGMA foreign_keys = ON;" "$clear_signins" "$fix_paths" "VACUUM;" | sqlite3 "$out/opencode.db" || { miss "OpenCode: the copy could not be cleaned" "report it; nothing was copied"; return; }
  ship .local/share/opencode
  mark opencode
  did "OpenCode: $sessions sessions (no sign-ins)"
}

migrate_pi() {
  src="$HOME/.pi/agent/sessions"
  [ -d "$src" ] || { note "Pi: no $src"; return; }
  if migrated pi; then ok "Pi: moved before"; return; fi
  movable "Pi" "" || return 0
  sessions=$(count "$src")
  if [ "$check" = true ]; then would "Pi: $sessions sessions"; return; fi
  # Pi names a session folder after its directory: "--" + the path without its leading slash, with
  # each slash a dash, + "--".
  pkey=$(printf '%s' "${HOME#/}" | tr '/' '-')
  wkey=$(printf '%s' "${worker_home#/}" | tr '/' '-')
  out="$stage/.pi/agent/sessions"
  mkdir -p "$out"
  for entry in "$src"/*/; do
    [ -d "$entry" ] || continue
    base=$(basename "$entry")
    case $base in "--$pkey"*) base="--$wkey${base#"--$pkey"}" ;; esac
    rsync -a --chmod=u+w "$entry" "$out/$base/"
  done
  rewrite "$out"
  ship .pi/agent/sessions
  mark pi
  did "Pi: $sessions sessions"
}

migrate_vibe() {
  if migrated vibe; then ok "Vibe: moved before"; return; fi
  out="$stage/.vibe-litellm/logs/session"
  sessions=0
  for dir in "$HOME"/.vibe*/logs/session; do
    [ -d "$dir" ] || continue
    sessions=$((sessions + $(find "$dir" -path "$dir/plugins" -prune -o -type f -print | wc -l)))
  done
  [ "$sessions" -gt 0 ] || { note "Vibe: no sessions"; return; }
  movable "Vibe" "" || return 0
  if [ "$check" = true ]; then would "Vibe: $sessions sessions"; return; fi
  mkdir -p "$out"
  for dir in "$HOME"/.vibe*/logs/session; do
    # Vibe keeps installed plugin packages under plugins/: not history, and read-only.
    [ -d "$dir" ] && rsync -a --chmod=u+w --exclude=/plugins/ "$dir/" "$out/"
  done
  rewrite "$out"
  ship .vibe-litellm/logs/session
  mark vibe
  did "Vibe: $sessions sessions"
}

# need CMD PACKAGE: CMD on PATH. NixOS hosts may lack rsync or sqlite3; there they come from
# nixpkgs for this run, without a deploy.
need() {
  command -v "$1" >/dev/null 2>&1 && return 0
  if command -v nix >/dev/null 2>&1; then
    for out in $(nix --extra-experimental-features 'nix-command flakes' build --no-link --print-out-paths "nixpkgs#$2" 2>/dev/null); do
      [ -x "$out/bin/$1" ] && { PATH="$out/bin:$PATH"; note "$1 from nixpkgs, for this run"; return 0; }
    done
  fi
  miss "$1, which the migration needs" "install $2 and run this again"
  return 1
}

# ---- repositories ----------------------------------------------------------------------------
# The owner's clones under ~/Projects/<owner> for each owner in $token_owners, into the worker's
# ~/Projects/<owner>: .git, the tracked files and the untracked ones git does not ignore, without
# build output or caches. A worktree moves only when it holds work: changes not committed, or
# commits on no remote. It is added again to the worker's copy of its repository, on its branch,
# with its changed files on top. A clone or worktree the worker has already is left alone.

repo_skip='node_modules|target|.gradle|build|dist|out|.venv|venv|__pycache__|.pytest_cache|.mypy_cache|.ruff_cache|.next|.nuxt|.output|.turbo|.parcel-cache|coverage|.cache|.terraform|.direnv|result|.idea|.vscode'

# repo_files DIR GIT: NUL-separated paths under DIR to copy, .git first when GIT is "with-git".
repo_files() {
  python3 - "$1" "$2" "$repo_skip" <<'PY'
import os, subprocess, sys
root, with_git, skip = sys.argv[1], sys.argv[2] == "with-git", set(sys.argv[3].split("|"))
out = sys.stdout.buffer
if with_git:
    for base, dirs, files in os.walk(os.path.join(root, ".git")):
        rel = os.path.relpath(base, root)
        out.write(rel.encode() + b"\0")
        for f in files:
            out.write(os.path.join(rel, f).encode() + b"\0")
def worktree(prefix):
    # The tracked files and the untracked ones git does not ignore, of the working tree at
    # root/prefix; a checked-out submodule is walked the same way, with its .git file.
    here = os.path.join(root.encode(), prefix)
    def run(*a):
        return [p for p in subprocess.run(["git", "-C", here, *a], capture_output=True, check=True).stdout.split(b"\0") if p]
    gitlinks = {line.split(b"\t", 1)[1] for line in run("ls-files", "-sz") if line.startswith(b"160000 ")}
    for p in run("ls-files", "-z"):
        full = os.path.join(here, p)
        if p in gitlinks:
            if os.path.lexists(os.path.join(full, b".git")):
                out.write(os.path.join(prefix, p) + b"\0")
                out.write(os.path.join(prefix, p, b".git") + b"\0")
                worktree(os.path.join(prefix, p))
        elif os.path.lexists(full) and not os.path.isdir(full):
            out.write(os.path.join(prefix, p) + b"\0")
    for p in run("ls-files", "-oz", "--exclude-standard"):
        if not skip.intersection(p.decode(errors="replace").split("/")):
            out.write(os.path.join(prefix, p) + b"\0")
worktree(b"")
PY
}

# copy_tree SRC DEST GIT [keep]: those files of SRC into DEST in the worker's account; with keep,
# only files DEST lacks.
copy_tree() {
  # shellcheck disable=SC2016 # expanded by the worker's shell
  repo_files "$1" "$3" | tar -C "$1" --null --no-recursion -T - -cf - 2>/dev/null |
    as_worker sh -c 'mkdir -p "$1" && if [ "$2" = keep ]; then tar -C "$1" -xkf - 2>/dev/null || true; else tar -C "$1" -xf -; fi' _ "$2" "${4:-}"
}
listed() { as_worker grep -qxF "$1" "$secrets/$2" 2>/dev/null; }
# shellcheck disable=SC2016 # expanded by the worker's shell
list() { as_worker sh -c 'printf "%s\n" "$1" >> "$2"' _ "$1" "$secrets/$2"; }

# copy_repo SRC DEST: a clone, staged next to DEST and moved into place whole, so an interrupted
# run leaves no half copy that a later run would take for done.
copy_repo() {
  # shellcheck disable=SC2016 # expanded by the worker's shell
  as_worker sh -c 'rm -rf "$1.partial"' _ "$2" &&
    copy_tree "$1" "$2.partial" with-git &&
    as_worker sh -c '{ [ ! -d "$2" ] || rmdir "$2"; } && mv "$1.partial" "$2"' _ "$2" "$2"
}

# owner_repos OWNER: the clones under ~/Projects/OWNER, nested ones too (as _local/<group>/<repo>),
# parents first; not worktrees, and nothing under build output.
owner_repos() {
  find "$HOME/Projects/$1" -mindepth 2 -maxdepth 4 \( -path "$HOME/Projects/$1/worktrees" -o -name node_modules -o -name target -o -name .venv \) -prune \
    -o -type d -name .git -print 2>/dev/null | sed 's#/\.git$##' | sort
}

in_progress() {
  [ -n "$(git -C "$1" status --porcelain 2>/dev/null | head -n 1)" ] && return 0
  [ "$(git -C "$1" rev-list --count HEAD --not --remotes 2>/dev/null || echo 0)" -gt 0 ]
}

migrate_repos() {
  copied=0 kept=0 wt_copied=0 wt_clean=0
  for owner in $token_owners; do
    for src in $(owner_repos "$owner"); do
      dest="$worker_home/${src#"$HOME/"}"
      if listed "$dest" migrated-repos; then kept=$((kept + 1)); continue; fi
      copied=$((copied + 1))
      [ "$check" = true ] && continue
      if as_worker test -e "$dest/.git"; then
        # Copied by an earlier version, which left out submodules: add what is missing only.
        copy_tree "$src" "$dest" with-git keep
      else
        copy_repo "$src" "$dest" || { miss "copy of ${src#"$HOME/"}" "run this again"; continue; }
      fi
      list "$dest" migrated-repos
    done
  done
  for owner in $token_owners; do
    for wt in "$HOME/Projects/$owner/worktrees"/*/*/; do
      wt=${wt%/}
      [ -e "$wt/.git" ] || continue
      if ! in_progress "$wt"; then wt_clean=$((wt_clean + 1)); continue; fi
      # The repository's git directory: <repo>/.git, or <repo>/.git/modules/<path> for a worktree
      # of a submodule. The worker's copy is at the same place under its home.
      common=$(git -C "$wt" rev-parse --path-format=absolute --git-common-dir) || continue
      case $common in "$HOME/Projects/$owner/"*) ;; *) continue ;; esac
      gitdir="$worker_home/${common#"$HOME/"}"
      dest="$worker_home/${wt#"$HOME/"}"
      # Done once listed; a worktree there but not listed was interrupted and is finished now.
      if listed "$dest" migrated-worktrees; then continue; fi
      wt_copied=$((wt_copied + 1))
      [ "$check" = true ] && continue
      branch=$(git -C "$wt" symbolic-ref -q --short HEAD || true)
      sha=$(git -C "$wt" rev-parse HEAD)
      # The copied repository still lists the owner's worktrees, which the worker cannot reach.
      as_worker git --git-dir="$gitdir" worktree prune 2>/dev/null || true
      if as_worker test -e "$dest/.git"; then :
      elif ! { [ -n "$branch" ] && as_worker git --git-dir="$gitdir" worktree add --force --quiet "$dest" "$branch" >/dev/null 2>&1; } &&
        ! as_worker git --git-dir="$gitdir" worktree add --quiet --detach "$dest" "$sha" >/dev/null 2>&1; then
        miss "worktree ${dest#"$worker_home/"}" "its repository was not copied; run this again"
        continue
      fi
      copy_tree "$wt" "$dest" without-git
      # Files deleted in the owner's worktree go in the worker's too.
      # shellcheck disable=SC2016 # expanded by the worker's shell
      # A deleted submodule is a directory.
      git -C "$wt" ls-files -dz | as_worker sh -c 'cd "$1" && xargs -0 rm -rf --' _ "$dest" || true
      list "$dest" migrated-worktrees
    done
  done
  if [ "$check" = true ]; then
    would "repositories: $copied to copy ($kept there already); worktrees with work: $wt_copied to copy ($wt_clean clean, left behind)"
  else
    did "repositories: $copied copied ($kept there already); worktrees with work: $wt_copied copied ($wt_clean clean, left behind)"
  fi
}

migrate_history() {
  for tool in rsync:rsync sqlite3:sqlite python3:python3 perl:perl; do
    need "${tool%%:*}" "${tool#*:}" || return 0
  done
  stage=$(mktemp -d "${TMPDIR:-/tmp}/fleet-migrate.XXXXXX")
  chmod 700 "$stage"
  # shellcheck disable=SC2064 # the path is fixed now
  trap "chmod -R u+w '$stage' 2>/dev/null; rm -rf '$stage'" EXIT
  migrate_claude
  migrate_codex
  migrate_opencode
  migrate_pi
  migrate_vibe
  migrate_repos
}
