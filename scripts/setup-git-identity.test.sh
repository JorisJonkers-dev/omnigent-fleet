#!/bin/sh
# Step 3 of hosts/setup.sh, the part that gives the worker your git name and address, run on its
# own: yours are copied, an unset one never overwrites the worker's, and --check changes nothing.
# git and sudo are stubs.
set -eu
root=$(cd "$(dirname "$0")/.." && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
failed=0
sed -n '/^# The coordinator commits as you/,/^done$/p' "$root/hosts/setup.sh" >"$work/step"
[ -s "$work/step" ] || { echo 'FAIL the step is not in hosts/setup.sh' >&2; exit 1; }

# step CHECK: run the step. Yours are in $work/you, the worker's in $work/worker, a file per key.
step() {
  {
    # shellcheck disable=SC2016 # the stubs are written out, not expanded here
    printf '%s\n' 'ok() { echo "ok: $1"; }; did() { echo "did: $1"; }; would() { echo "would: $1"; }; miss() { echo "miss: $1"; }' \
      'who=you' \
      'git() { [ "$1 $2" = "config --global" ] || return 2; if [ $# = 4 ]; then printf %s "$4" >"$WORK/$who/$3"; else cat "$WORK/$who/$3" 2>/dev/null; fi; }' \
      'as_worker() { ( who=worker; "$@" ); }'
    printf 'check=%s worker=omnigent\n' "$1"
    cat "$work/step"
  } >"$work/run"
  WORK=$work sh -eu "$work/run" >"$work/out" 2>&1 || echo 'exited' >>"$work/out"
}
# give WHO NAME ADDRESS: what WHO has set; an empty one is not set.
give() {
  rm -rf "${work:?}/$1"; mkdir -p "$work/$1"
  [ -z "$2" ] || printf %s "$2" >"$work/$1/user.name"
  [ -z "$3" ] || printf %s "$3" >"$work/$1/user.email"
}
says() {
  if grep -qF -- "$2" "$work/out"; then printf 'ok   %s\n' "$1"; else
    printf 'FAIL %s: no %s in:\n' "$1" "$2" >&2; cat "$work/out" >&2; failed=$((failed + 1)); fi
}
holds() {
  if [ "$(cat "$work/worker/$2" 2>/dev/null)" = "$3" ]; then printf 'ok   %s\n' "$1"; else
    printf 'FAIL %s: "%s"\n' "$1" "$(cat "$work/worker/$2" 2>/dev/null)" >&2; failed=$((failed + 1)); fi
}

printf 'setup.sh, the git identity\n'
give you Ada ada@example.org; give worker '' ''
step false
holds 'your name is copied' user.name Ada
holds 'your address is copied' user.email ada@example.org
step false
says 'a second run changes nothing' 'ok: git user.name'

give you '' ''; give worker Ada ada@example.org
step false
holds 'an unset name leaves the worker its own' user.name Ada
holds 'an unset address leaves the worker its own' user.email ada@example.org
says 'and says so' 'ok: git user.name'

give you '' ada@example.org; give worker '' ''
step false
says 'a name nobody has is missing' 'miss: git user.name'
if [ -e "$work/worker/user.name" ]; then echo 'FAIL an empty name is written' >&2; failed=$((failed + 1)); else echo 'ok   and is not written empty'; fi
holds 'the address is still copied' user.email ada@example.org

give you Ada ada@example.org; give worker '' ''
step true
says '--check says what it would set' 'would: set git user.name'
if [ -z "$(ls "$work/worker")" ]; then echo 'ok   --check writes nothing'; else echo 'FAIL --check wrote a value' >&2; failed=$((failed + 1)); fi

[ "$failed" = 0 ] || { printf '%s failed\n' "$failed" >&2; exit 1; }
