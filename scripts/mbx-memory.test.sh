#!/bin/sh
# What hosts/mbx-memory.sh converts, and what it refuses: the systemd sizes the builds cgroup's
# ceiling comes in (nix-config writes them), a plain byte count, and values it cannot read. The
# test sources the conversion alone, so nothing here touches the host service's environment.
set -eu
root=$(cd "$(dirname "$0")/.." && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
failed=0
# shellcheck source=hosts/mbx-memory.sh
. "$root/hosts/mbx-memory.sh"

# converts VALUE WANT: mbx_scheduler_memory prints WANT for VALUE.
converts() {
  got=$(mbx_scheduler_memory "$1" 2>/dev/null) || got=''
  if [ "$got" = "$2" ]; then
    printf 'ok   %s -> %s\n' "$1" "$2"
  else
    printf 'FAIL %s: got %s, want %s\n' "$1" "$got" "$2" >&2
    failed=$((failed + 1))
  fi
}

# refuses VALUE: the conversion fails, prints nothing on stdout and one line on stderr.
refuses() {
  if out=$(mbx_scheduler_memory "$1" 2>"$work/err"); then
    printf 'FAIL %s: accepted, printed %s\n' "$1" "$out" >&2
    failed=$((failed + 1))
  elif [ -n "$out" ]; then
    printf 'FAIL %s: printed %s on stdout\n' "$1" "$out" >&2
    failed=$((failed + 1))
  elif [ "$(wc -l <"$work/err")" -eq 1 ]; then
    printf 'ok   %s refused: %s\n' "$1" "$(cat "$work/err")"
  else
    printf 'FAIL %s: %s lines on stderr, want one\n' "$1" "$(wc -l <"$work/err")" >&2
    failed=$((failed + 1))
  fi
}

printf 'mbx-memory.sh\n'

# The sizes nix-config writes for the builds cgroup, and the first one as a plain byte count: the
# suffixed and plain forms must agree.
converts 16G 13926MiB
converts 17179869184 13926MiB
converts 512M 435MiB
converts 20480K 17MiB
converts 1T 891289MiB

# What it cannot read: a lowercase suffix and a fraction. Nothing set, one line on stderr.
refuses 16m
refuses 16.5G

printf '\n%s failed\n' "$failed" >&2
[ "$failed" -eq 0 ]
