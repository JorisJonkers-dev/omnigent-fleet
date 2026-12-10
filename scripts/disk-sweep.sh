#!/bin/sh
# Reclaim disk on a host every worker builds on: prune Cargo build output older than a week, then
# report the git worktrees nobody has touched for two weeks. Nothing is decided here that cannot be
# read on the host; the sweep is the only place that throws build output away.
#
#   sh scripts/disk-sweep.sh [--dry-run] [--idle-days N] [ROOT]
#
#   ROOT        the directory the workers clone into (default ~/Projects). Worktrees live under
#               ROOT/<owner>/worktrees/<repository>/<branch>, where hosts/migrate.sh puts them.
#   --dry-run   print what would happen: cargo-clean-all's own dry run, where it has one, and no
#               deletion of any kind.
#   --idle-days how long a worktree may go untouched before it is reported (default 14).
#
# Step 1 is `cargo clean-all --keep-days 7 -y`, which deletes Cargo build output in the projects
# under ROOT that no build has touched for a week. Step 2 reports worktrees whose newest commit is
# older than --idle-days and that have no file changed since (outside .git and build output), with
# the branch, whether it has uncommitted changes and whether its branch has commits on no remote. It never deletes a worktree: a worktree can hold
# the only copy of work, and a report the owner reads is what removes it.
#
# The free space of ROOT is printed before and after. Exit 0 when both steps ran; a step that could
# not run says so on stderr and still lets the other one finish.
set -eu

days=14
dry_run=false
root=''
while [ $# -gt 0 ]; do
  case $1 in
    --dry-run) dry_run=true; shift ;;
    --idle-days)
      [ $# -ge 2 ] || { echo "disk-sweep.sh: --idle-days needs a number of days" >&2; exit 2; }
      days=$2
      shift 2
      ;;
    -h | --help) sed -n '2,/^set -eu/p' "$0" | sed '$d; s/^# \{0,1\}//'; exit 0 ;;
    -*) echo "disk-sweep.sh: unknown option $1 (see --help)" >&2; exit 2 ;;
    *)
      root=$1
      shift
      ;;
  esac
done
root=${root:-$HOME/Projects}
case $days in '' | *[!0-9]*) echo "disk-sweep.sh: --idle-days takes a whole number of days, not '$days'" >&2; exit 2 ;; esac
[ -d "$root" ] || { echo "disk-sweep.sh: no directory at $root" >&2; exit 2; }

# The destructive command, and where "now" comes from, named so the script says what it deletes in
# one place.
clean_all() { cargo clean-all "$@"; }
now() { date +%s; }
# quiet CMD...: run a command and drop its output; its exit status is what matters.
quiet() { "$@" >/dev/null 2>&1; }
# free_root: free space in the filesystem holding ROOT.
free_root() {
  if quiet df -Pk "$root"; then
    df -Pk "$root" | awk 'NR == 2 { printf "%.1f GB free\n", $4 / 1048576 }'
  else
    df -h "$root" | awk 'NR == 2 { print $4 " free" }'
  fi
}
# recent TREE: the first file in TREE changed in the last $days days, skipping .git and build
# output, which a build or a fetch touches without anyone working there. Empty when there is none.
recent() {
  find "$1" \( -name .git -o -name target -o -name node_modules \) -prune -o \
    -type f -mtime "-$days" -print 2>/dev/null | head -n1
}

printf 'disk sweep of %s\n' "$root"
printf '  before: %s\n' "$(free_root)"
cutoff=$(( $(now) - days * 86400 ))

printf '\nstep 1: cargo clean-all --keep-days 7 (build output no build has touched for a week)\n'
if ! command -v cargo-clean-all >/dev/null 2>&1; then
  echo "  cargo-clean-all is not installed: skipping the Cargo sweep (hosts/workers/mise.toml pins it; run hosts/setup.sh)" >&2
elif [ "$dry_run" = true ]; then
  echo "  dry run: would run cargo clean-all --keep-days 7 -y $root"
  # The dry-run flag is cargo-clean-all's, passed through untouched, so a release without one
  # fails visibly here instead of the message guessing at a flag it has never seen.
  clean_all --keep-days 7 --dry-run -y "$root" ||
    echo "  cargo clean-all ran without its dry run: nothing was deleted" >&2
elif clean_all --keep-days 7 -y "$root"; then
  echo "  swept the Cargo build output in $root"
else
  echo "  cargo clean-all failed; nothing else in this step is affected" >&2
fi

printf '\nstep 2: worktrees untouched for %s days (reported only, never deleted)\n' "$days"
idle=0
# The layout hosts/migrate.sh writes: one directory per repository, one per branch under it.
for worktree in "$root"/*/worktrees/*/*; do
  [ -d "$worktree" ] && [ -e "$worktree/.git" ] || continue
  head=$(git -C "$worktree" rev-parse HEAD 2>/dev/null) || continue
  # When the work's commit was made, as its author made it: a rebase or a push rewrites the
  # committer date, which would make an old branch look new.
  committed=$(git -C "$worktree" show -s --format=%at HEAD 2>/dev/null) || continue
  # --idle-days 0 reports every worktree; find's day count would still see this second's files.
  [ "$committed" -le "$cutoff" ] || continue
  if [ "$days" -gt 0 ] && [ -n "$(recent "$worktree")" ]; then continue; fi
  idle=$((idle + 1))
  on_branch=$(git -C "$worktree" symbolic-ref -q --short HEAD 2>/dev/null || true)
  branch=${on_branch:-detached at $(printf '%s' "$head" | cut -c1-12)}
  if [ -n "$(git -C "$worktree" status --porcelain 2>/dev/null | head -n1)" ]; then
    changes="uncommitted changes"
  else
    changes="no uncommitted changes"
  fi
  # On its own branch, so a commit another branch already reaches does not count again; a
  # detached head has only its own history to ask about.
  if [ "$(git -C "$worktree" rev-list --count "${on_branch:-$head}" --not --remotes 2>/dev/null || echo 0)" -gt 0 ]; then
    unshared="has commits on no remote"
  else
    unshared="nothing unshared"
  fi
  printf '  %s\n' "$worktree"
  printf '    branch: %s\n' "$branch"
  printf '    %s, %s; last commit %s, no file changed since\n' "$changes" "$unshared" \
    "$(date -d "@$committed" '+%Y-%m-%d' 2>/dev/null || date -r "$committed" '+%Y-%m-%d')"
done
if [ "$idle" -eq 0 ]; then
  echo "  none"
fi

printf '\n  after: %s\n' "$(free_root)"
exit 0
