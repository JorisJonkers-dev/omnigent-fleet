#!/bin/sh
# What scripts/disk-sweep.sh reports, and what it refuses to do: the Cargo sweep without its tool,
# the dry run that deletes nothing, the worktrees it names and the ones it leaves alone. The sweep
# runs as a script with cargo-clean-all and git stubbed first on PATH, so the test never touches a
# Cargo cache or a real repository.
set -eu
root=$(cd "$(dirname "$0")/.." && pwd)
sweep="$root/scripts/disk-sweep.sh"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
failed=0
# is TEXT FILE: FILE holds TEXT, printed as ok or FAIL with LABEL.
holds() {
  if grep -F -- "$1" "$2" >/dev/null; then
    printf 'ok   %s\n' "$3"
  else
    printf 'FAIL %s\n' "$3" >&2
    failed=$((failed + 1))
  fi
}
# absents TEXT FILE: FILE does not hold TEXT.
absents() {
  if grep -F -- "$1" "$2" >/dev/null; then
    printf 'FAIL %s\n' "$3" >&2
    failed=$((failed + 1))
  else
    printf 'ok   %s\n' "$3"
  fi
}

# stubs DIR: DIR first on PATH. cargo-clean-all records its arguments in $work/calls.log and, with
# SWEEP_DELETE set, deletes that file; git answers the questions the report asks of a worktree,
# from the name of its branch directory.
stubs() {
  dir=$1
  mkdir -p "$dir"
  cat >"$dir/cargo-clean-all" <<STUB
#!/bin/sh
printf '%s\n' "\$*" >>"$work/calls.log"
if [ -n "\${SWEEP_DELETE:-}" ]; then : >"\$SWEEP_DELETE"; fi
exit 0
STUB
  cat >"$dir/git" <<'STUB'
#!/bin/sh
# git -C TREE SUB, as the sweep asks it. The answers follow the branch directory's name.
name=$(basename "$2")
case $3 in
  rev-parse) printf '0123456789abcdef0123456789abcdef01234567\n' ;;
  # Newer than the 14 days default, so only the aged fixture trees are reported.
  show) printf '%s\n' "${SWEEP_COMMIT:-1700000000}" ;;
  symbolic-ref)
    case $name in stale) printf 'feature/stale\n' ;; *) exit 1 ;; esac ;;
  status)
    case $name in stale) printf ' M file\n' ;; esac ;;
  rev-list)
    case $name in gone) printf '2\n' ;; *) printf '0\n' ;; esac ;;
  *) exit 1 ;;
esac
STUB
  chmod +x "$dir/cargo-clean-all" "$dir/git"
}

printf 'disk-sweep.sh\n'

dir="$work/bin"
stubs "$dir"
# ROOT/<owner>/worktrees/<repository>/<branch>, the shape hosts/migrate.sh writes, and two
# directories in other shapes: one without a .git, one an owner's directory, not a worktree.
for tree in owner/worktrees/repo/stale owner/worktrees/repo/gone owner/worktrees/repo/fresh; do
  mkdir -p "$work/root/$tree"
  : >"$work/root/$tree/.git"
done
mkdir -p "$work/root/loose" "$work/root/owner/dirty-store/fresh"
# fresh has a file changed today; .git does not count, only the work in the tree.
: >"$work/root/owner/worktrees/repo/fresh/file"
# stale and gone were last touched in 2021, everything in them and their .git, which is where a
# worktree's newest file lies. fresh keeps this run's time.
for tree in stale gone; do
  tree="$work/root/owner/worktrees/repo/$tree"
  : >"$tree/file"
  find "$tree" -exec touch -t 202101010000 {} +
done
SWEEP_COMMIT=1600000000
export SWEEP_COMMIT

run() {
  PATH="$dir:$PATH" sh "$sweep" "$@" >"$work/out" 2>&1 || true
}

# A dry run: the sweep asked for its own dry run, and only the idle worktrees reported.
run --dry-run "$work/root"
holds "disk sweep of $work/root" "$work/out" "names ROOT"
holds "  before: " "$work/out" "free space before"
holds "would run cargo clean-all --keep-days 7 -y $work/root" "$work/out" "prints the sweep in a dry run"
holds "clean-all --keep-days 7 --dry-run -y $work/root" "$work/calls.log" "asks cargo-clean-all for its own dry run"
holds "$work/root/owner/worktrees/repo/stale" "$work/out" "names an idle worktree"
holds "branch: feature/stale" "$work/out" "prints its branch"
holds "uncommitted changes, nothing unshared" "$work/out" "reports changes and shared commits"
holds "$work/root/owner/worktrees/repo/gone" "$work/out" "names a second idle worktree"
holds "branch: detached at 0123456789ab" "$work/out" "names a detached head"
holds "no uncommitted changes, has commits on no remote" "$work/out" "reports commits on no remote"
absents "worktrees/repo/fresh" "$work/out" "leaves a fresh worktree out"
absents "dirty-store" "$work/out" "reads no directory in another shape"
holds "  after: " "$work/out" "free space after"

# A run: the sweep without its dry run this time, and --idle-days 0 reports a fresh tree.
: >"$work/calls.log"
run --idle-days 0 "$work/root"
holds "clean-all --keep-days 7 -y $work/root" "$work/calls.log" "runs the sweep with the week it keeps"
absents "--dry-run" "$work/calls.log" "a run has no dry run"
holds "worktrees/repo/fresh" "$work/out" "--idle-days 0 reports a fresh worktree"

# Without cargo-clean-all: said on stderr, and the worktrees are still reported.
rm -f "$dir/cargo-clean-all"
run --dry-run "$work/root"
holds "cargo-clean-all is not installed" "$work/out" "says when the tool is missing"
holds "$work/root/owner/worktrees/repo/gone" "$work/out" "still reports worktrees"

# Nothing to report.
run "$work/root/loose"
holds "  none" "$work/out" "says there is nothing to report"

# A bad argument is an error, not a sweep of some other directory.
if PATH="$dir:$PATH" sh "$sweep" --idle-days a-fortnight "$work/root" >/dev/null 2>&1; then rc=0; else rc=$?; fi
if [ "$rc" = 2 ]; then
  printf 'ok   --idle-days takes a number\n'
else
  printf 'FAIL --idle-days takes a number (exit %s)\n' "$rc" >&2
  failed=$((failed + 1))
fi

printf '\n%s failed\n' "$failed" >&2
[ "$failed" -eq 0 ]
