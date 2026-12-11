#!/bin/sh
# Step 0 of hosts/setup.sh, agent-kit's workstation setup, run on its own with curl and bash
# stubbed: --check is passed through only under --check, a failing agent-kit setup does not stop
# the host setup, and --no-agent-kit skips it. Nothing is fetched or run.
set -eu
root=$(cd "$(dirname "$0")/.." && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
failed=0
mkdir "$work/bin"
cat >"$work/bin/curl" <<'STUB'
#!/bin/sh
while [ $# -gt 1 ]; do [ "$1" = -o ] && echo '# kit' >"$2"; shift; done
STUB
cat >"$work/bin/bash" <<'STUB'
#!/bin/sh
shift
echo "kit args: [$*]"
exit "${KIT_RC:-0}"
STUB
chmod +x "$work/bin/curl" "$work/bin/bash"
# The step, from its section line to the next one.
sed -n '/^section "0\/7 agent kit"/,/^section "1\/7 account"/p' "$root/hosts/setup.sh" | sed '$d' >"$work/step"

# step NO_AGENT_KIT CHECK KIT_RC: run the step and print what it said.
step() {
  {
    # shellcheck disable=SC2016 # the stubs are written out, not expanded here
    echo 'section() { :; }; ok() { echo "ok: $1"; }; note() { echo "note: $1"; }'
    echo "no_agent_kit=$1 check=$2"
    cat "$work/step"
    echo 'echo "continued"'
  } >"$work/run"
  KIT_RC=$3 PATH="$work/bin:$PATH" sh "$work/run" 2>&1
}

# expect NAME OUTPUT LINE: OUTPUT holds LINE.
expect() {
  if printf '%s\n' "$2" | grep -qxF "$3"; then
    printf 'ok   %s\n' "$1"
  else
    printf 'FAIL %s: no line %s in:\n%s\n' "$1" "$3" "$2" >&2
    failed=$((failed + 1))
  fi
}

printf 'setup.sh step 0\n'
out=$(step false false 0)
expect 'a normal run passes no --check' "$out" 'kit args: []'
out=$(step false true 0)
expect '--check is passed through' "$out" 'kit args: [--check]'
out=$(step false false 1)
expect 'a failing agent-kit setup is noted' "$out" "note: agent-kit setup reported failures; read its 'Still to do' list above and run this again once they are fixed"
expect 'and the host setup continues' "$out" 'continued'
out=$(step true false 0)
expect '--no-agent-kit skips it' "$out" 'note: agent-kit setup skipped (--no-agent-kit)'

printf '\n%s failed\n' "$failed" >&2
[ "$failed" -eq 0 ]
