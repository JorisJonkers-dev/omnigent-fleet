# shellcheck shell=sh
# Step 5 of hosts/setup.sh, sourced by it: copy the owner's agent history into the worker account.
#
# Only work under ~/Projects/<owner> is copied, and only for an owner whose clones do not commit
# with an @nedap.com address: the employer's repositories never reach the worker. An owner with no
# clone to ask is left out too, as is anything outside ~/Projects (temporary directories). Paths are rewritten from the owner's
# home to the worker's, so a session resumes in the worker's clone at the same place. No credential
# is copied: no Claude sign-in or settings env, hooks or helpers, no OpenCode account or
# credential rows, no Pi auth, no Vibe .env. Each tool is migrated once: a marker in the worker's
# secrets directory makes a later run skip it, so the copy never overwrites what the worker has
# written since.
#
# Uses from setup.sh: as_worker, worker_home, secrets, check, ok, did, would, note, miss.
# shellcheck disable=SC2154,SC2016 # those come from setup.sh; quoted code expands elsewhere

# migration_owners: the owners under ~/Projects whose work may move. The git address a clone
# commits with (its includeIf rules applied) tells the employer's accounts apart.
migration_owners() {
  for dir in "$HOME/Projects"/*/; do
    owner=$(basename "$dir")
    [ "$owner" != worktrees ] || continue
    email=''
    for g in "$dir"*/.git; do
      [ -e "$g" ] || continue
      email=$(git -C "$(dirname "$g")" config user.email 2>/dev/null || true)
      [ -z "$email" ] || break
    done
    case $(printf '%s' "$email" | tr '[:upper:]' '[:lower:]') in
      '') note "left out $owner: no clone says which address it commits with" >&2 ;;
      *@nedap.com) note "left out $owner: the employer's (commits as @nedap.com)" >&2 ;;
      *) printf '%s\n' "$owner" ;;
    esac
  done
}

# allowed_dir PATH: whether PATH is under ~/Projects/<owner> for one of the owners.
allowed_dir() {
  for o in $owners; do
    case $1 in "$HOME/Projects/$o" | "$HOME/Projects/$o/"*) return 0 ;; esac
  done
  return 1
}

# migrated TOOL / mark TOOL: the once-only marker.
migrated() { as_worker test -e "$secrets/migrated-$1"; }
mark() { as_worker sh -c 'umask 077; : > "$1"' _ "$secrets/migrated-$1"; }

# rewrite DIR: the owner's home becomes the worker's in every text file under DIR.
rewrite() {
  find "$1" -type f \( -name '*.json' -o -name '*.jsonl' -o -name '*.md' -o -name '*.toml' -o -name '*.txt' -o -name '*.yaml' \) \
    -exec env FROM="$HOME/" TO="$worker_home/" perl -pi -e 's/\Q$ENV{FROM}\E/$ENV{TO}/g' {} +
}

# ship SUBDIR: the staged SUBDIR into the worker's home, owned by the worker.
ship() {
  tar -C "$stage" -cf - "$1" | as_worker tar -C "$worker_home" -xf -
}

migrate_claude() {
  src="$HOME/.claude-personal"
  [ -d "$src" ] || { note "Claude: no $src"; return; }
  if migrated claude; then ok "Claude: migrated before"; return; fi
  okey=$(printf '%s' "$HOME" | tr '/.' '--')
  wkey=$(printf '%s' "$worker_home" | tr '/.' '--')
  out="$stage/.claude-personal"
  mkdir -p "$out/projects"
  sessions=0 skipped=0
  for d in "$src/projects"/*/; do
    [ -d "$d" ] || continue
    base=$(basename "$d")
    keep=false
    for o in $owners; do
      prefix="$okey-Projects-$(printf '%s' "$o" | tr '/.' '--')"
      case $base in "$prefix" | "$prefix"-*) keep=true ;; esac
    done
    if [ "$keep" = true ]; then
      sessions=$((sessions + $(find "$d" -maxdepth 1 -name '*.jsonl' | wc -l)))
      [ "$check" = true ] || rsync -a "$d" "$out/projects/$wkey${base#"$okey"}/"
    else
      skipped=$((skipped + 1))
    fi
  done
  if [ "$check" = true ]; then
    would "Claude: $sessions sessions, skills, agents, commands, plugins and settings ($skipped other projects left out)"
    return
  fi
  # Skills and plugins may be links into other clones: copy what they point at.
  for item in CLAUDE.md skills agents commands plugins output-styles; do
    [ -e "$src/$item" ] && rsync -aL "$src/$item" "$out/"
  done
  # Settings without anything that runs or authenticates as the owner: env, hooks and helpers name
  # the owner's tools and keys.
  if [ -f "$src/settings.json" ]; then
    python3 - "$src/settings.json" "$out/settings.json" <<'PY'
import json, sys
s = json.load(open(sys.argv[1]))
for k in ("env", "hooks", "statusLine", "apiKeyHelper", "awsAuthRefresh", "awsCredentialExport", "otelHeadersHelper"):
    s.pop(k, None)
json.dump(s, open(sys.argv[2], "w"), indent=2)
PY
  fi
  # The prompt history, for the kept projects only.
  if [ -f "$src/history.jsonl" ]; then
    # shellcheck disable=SC2086 # one argument per owner
    python3 - "$src/history.jsonl" "$out/history.jsonl" "$HOME" $owners <<'PY'
import json, sys
src, dst, home, owners = sys.argv[1], sys.argv[2], sys.argv[3], sys.argv[4:]
roots = [f"{home}/Projects/{o}" for o in owners]
with open(src) as f, open(dst, "w") as out:
    for line in f:
        try:
            p = json.loads(line).get("project", "")
        except ValueError:
            continue
        if any(p == r or p.startswith(r + "/") for r in roots):
            out.write(line)
PY
  fi
  rewrite "$out"
  ship .claude-personal
  mark claude
  did "Claude: $sessions sessions, skills, agents, commands, plugins and settings ($skipped other projects left out; settings without env, hooks or helpers)"
}

migrate_opencode() {
  db="$HOME/.local/share/opencode/opencode.db"
  [ -f "$db" ] || { note "OpenCode: no $db"; return; }
  if migrated opencode; then ok "OpenCode: migrated before"; return; fi
  if as_worker test -s "$worker_home/.local/share/opencode/opencode.db"; then
    note "OpenCode: the worker has its own history already; left as it is"
    return
  fi
  where=''
  for o in $owners; do
    where="$where OR directory = '$HOME/Projects/$o' OR directory LIKE '$HOME/Projects/$o/%'"
  done
  where="(${where# OR })"
  keep=$(sqlite3 -readonly "$db" "SELECT count(*) FROM session_v2 WHERE $where")
  drop=$(sqlite3 -readonly "$db" "SELECT count(*) FROM session_v2 WHERE NOT $where")
  if [ "$check" = true ]; then
    would "OpenCode: $keep sessions ($drop elsewhere left out)"
    return
  fi
  out="$stage/.local/share/opencode"
  mkdir -p "$out"
  sqlite3 "$db" ".backup '$out/opencode.db'"
  # No sign-ins, no machine key, no sessions from elsewhere; then every path to the worker's home.
  {
    echo "PRAGMA foreign_keys = ON;"
    echo "DELETE FROM credential; DELETE FROM account_state; DELETE FROM account; DELETE FROM control_account; DELETE FROM machine;"
    echo "DELETE FROM event_sequence WHERE aggregate_id IN (SELECT id FROM session_v2 WHERE NOT $where);"
    echo "DELETE FROM session_v2 WHERE NOT $where;"
    echo "DELETE FROM project WHERE id NOT IN (SELECT DISTINCT project_id FROM session_v2 WHERE project_id IS NOT NULL);"
    sqlite3 "$out/opencode.db" "SELECT 'UPDATE \"' || m.name || '\" SET \"' || c.name || '\" = replace(\"' || c.name || '\", ''$HOME/'', ''$worker_home/'') WHERE typeof(\"' || c.name || '\") = ''text'' AND instr(\"' || c.name || '\", ''$HOME/'') > 0;' FROM sqlite_master m, pragma_table_info(m.name) c WHERE m.type = 'table' AND m.name NOT LIKE 'sqlite_%'"
    echo "VACUUM;"
  } | sqlite3 "$out/opencode.db" || { miss "OpenCode: the copy could not be cleaned" "report it; nothing was copied"; return; }
  ship .local/share/opencode
  mark opencode
  did "OpenCode: $keep sessions ($drop elsewhere left out; no sign-ins)"
}

migrate_pi() {
  src="$HOME/.pi/agent/sessions"
  [ -d "$src" ] || { note "Pi: no $src"; return; }
  if migrated pi; then ok "Pi: migrated before"; return; fi
  # Pi names a session folder after its directory: "--" + the path without its leading slash, with
  # each slash a dash, + "--".
  pkey=$(printf '%s' "${HOME#/}" | tr '/' '-')
  wkey=$(printf '%s' "${worker_home#/}" | tr '/' '-')
  out="$stage/.pi/agent/sessions"
  sessions=0 skipped=0
  for d in "$src"/*/; do
    [ -d "$d" ] || continue
    base=$(basename "$d")
    keep=false
    for o in $owners; do
      case $base in "--$pkey-Projects-$o--" | "--$pkey-Projects-$o-"*) keep=true ;; esac
    done
    if [ "$keep" = true ]; then
      sessions=$((sessions + $(find "$d" -maxdepth 1 -name '*.jsonl' | wc -l)))
      [ "$check" = true ] || { mkdir -p "$out" && rsync -a "$d" "$out/--$wkey${base#"--$pkey"}/"; }
    else
      skipped=$((skipped + 1))
    fi
  done
  if [ "$check" = true ]; then would "Pi: $sessions sessions ($skipped other folders left out)"; return; fi
  [ -d "$out" ] || { note "Pi: no sessions under the owners' projects"; mark pi; return; }
  rewrite "$out"
  ship .pi/agent/sessions
  mark pi
  did "Pi: $sessions sessions ($skipped other folders left out)"
}

migrate_vibe() {
  if migrated vibe; then ok "Vibe: migrated before"; return; fi
  out="$stage/.vibe-litellm/logs/session"
  sessions=0 skipped=0
  for dir in "$HOME"/.vibe*/logs/session; do
    [ -d "$dir" ] || continue
    for f in "$dir"/*; do
      [ -f "$f" ] || continue
      # Kept when it names one of the owners' projects and no other project.
      keep=false
      for o in $owners; do grep -qF "$HOME/Projects/$o" "$f" && keep=true; done
      if [ "$keep" = true ] && grep -oE "$HOME/Projects/[^/\"]+" "$f" | sort -u | while read -r p; do allowed_dir "$p" || exit 1; done; then
        sessions=$((sessions + 1))
        [ "$check" = true ] || { mkdir -p "$out" && cp -p "$f" "$out/"; }
      else
        skipped=$((skipped + 1))
      fi
    done
  done
  if [ "$check" = true ]; then would "Vibe: $sessions sessions ($skipped others left out)"; return; fi
  if [ "$sessions" -eq 0 ]; then note "Vibe: no sessions under the owners' projects"; mark vibe; return; fi
  rewrite "$out"
  ship .vibe-litellm/logs/session
  mark vibe
  did "Vibe: $sessions sessions ($skipped others left out)"
}

migrate_history() {
  stage=$(mktemp -d "${TMPDIR:-/tmp}/fleet-migrate.XXXXXX")
  chmod 700 "$stage"
  # shellcheck disable=SC2064 # the path is fixed now
  trap "rm -rf '$stage'" EXIT
  owners=$(migration_owners | paste -sd' ' -)
  [ -n "$owners" ] || { note "no owner's work to move"; return; }
  note "owners whose work moves: $owners"
  migrate_claude
  migrate_opencode
  migrate_pi
  migrate_vibe
}
