#!/bin/sh
# Step 3 of hosts/setup.sh, the part that gives the worker the two Vibe plans' keys, run on its own:
# a key in the owner's secret store is copied, another is asked for, a general API key is refused,
# and --check changes nothing. The secret store, curl and the worker's files are stubs.
set -eu
root=$(cd "$(dirname "$0")/.." && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
failed=0
mkdir -p "$work/bin" "$work/store"
cat >"$work/bin/agent-kit-secret" <<'STUB'
#!/bin/sh
cat "$WORK/store/$2" 2>/dev/null
STUB
# Mistral's whoami: a key that starts with api- is a general one, down- gets no answer.
cat >"$work/bin/curl" <<'STUB'
#!/bin/sh
printf '%s\n' "$*" >>"$WORK/curl.args"
key=$(sed -n 's/^header = "Authorization: Bearer \(.*\)"$/\1/p')
case $key in
  down-*) exit 22 ;;
  api-*) printf '{"plan_type": "API"}\n' ;;
  *) printf '{\n  "plan_type": "CHAT"\n}\n' ;;
esac
STUB
chmod +x "$work/bin/agent-kit-secret" "$work/bin/curl"
sed -n '/^# The two Vibe plans\./,/^done$/p' "$root/hosts/setup.sh" >"$work/step"
[ -s "$work/step" ] || { echo 'FAIL the step is not in hosts/setup.sh' >&2; exit 1; }

# step CHECK PASTED: run the step; what is pasted answers every question.
step() {
  {
    # shellcheck disable=SC2016 # the stubs are written out, not expanded here
    printf '%s\n' 'ok() { echo "ok: $1"; }; did() { echo "did: $1"; }; would() { echo "would: $1"; }' \
      'note() { echo "note: $1"; }; miss() { echo "miss: $1"; }; has_secret() { [ -s "$1" ]; }; put_secret() { cat >"$1"; }' \
      'ask() { echo "asked: $1" >&2; [ -n "$PASTED" ] || return 1; printf %s "$PASTED"; }'
    printf 'check=%s secrets=%s\n' "$1" "$work/worker"
    cat "$work/step"
  } >"$work/run"
  WORK=$work PASTED=$2 PATH="$work/bin:$PATH" sh -eu "$work/run" >"$work/out" 2>&1 || { echo 'exited' >>"$work/out"; }
}
fresh() { rm -rf "$work/worker" "$work/store"; mkdir -p "$work/worker" "$work/store"; }
says() {
  if grep -qxF -- "$2" "$work/out"; then printf 'ok   %s\n' "$1"; else
    printf 'FAIL %s: no line %s in:\n' "$1" "$2" >&2; cat "$work/out" >&2; failed=$((failed + 1)); fi
}
holds() {
  if [ "$(cat "$work/worker/$2" 2>/dev/null)" = "$3" ]; then printf 'ok   %s\n' "$1"; else
    printf 'FAIL %s: %s\n' "$1" "$(cat "$work/worker/$2" 2>&1)" >&2; failed=$((failed + 1)); fi
}

printf 'setup.sh, the Vibe plans\n'
fresh; echo stored-study >"$work/store/MISTRAL_STUDY_API_KEY"
step false pasted-personal
holds 'a key in the store is copied' MISTRAL_STUDY_API_KEY stored-study
holds 'a key that is not in the store is asked for' MISTRAL_PERSONAL_API_KEY pasted-personal
if grep -q 'study\|personal' "$work/curl.args"; then echo 'FAIL a key is in an argument of curl' >&2; failed=$((failed + 1)); else echo 'ok   no key is in an argument of curl'; fi
step false other
says 'a key the worker has is left alone' 'ok: the key of the personal Vibe plan'
holds 'and keeps its value' MISTRAL_PERSONAL_API_KEY pasted-personal

fresh; step false api-general
says 'a general API key is refused' 'miss: the key of the personal Vibe plan is a general API key, which does not spend the plan'
if [ -e "$work/worker/MISTRAL_PERSONAL_API_KEY" ]; then echo 'FAIL a refused key is written' >&2; failed=$((failed + 1)); else echo 'ok   and is not written'; fi
fresh; step false down-key
holds 'a key Mistral does not answer about is kept' MISTRAL_PERSONAL_API_KEY down-key
fresh; step false ''
says 'nothing pasted is reported, and holds nothing up' 'note: no key of the personal Vibe plan: Vibe runs on its other accounts; run setup.sh again to add it'
if grep -q '^miss' "$work/out"; then echo 'FAIL a plan without a key counts as missing' >&2; failed=$((failed + 1)); else echo 'ok   and does not count as missing'; fi

fresh; echo stored-study >"$work/store/MISTRAL_STUDY_API_KEY"
step true pasted
says '--check says it would copy' 'would: copy the key of the Study Vibe plan'
says '--check says it would ask' 'would: ask for the key of the personal Vibe plan'
if [ -z "$(ls "$work/worker")" ]; then echo 'ok   --check writes nothing'; else echo 'FAIL --check wrote a key' >&2; failed=$((failed + 1)); fi

[ "$failed" = 0 ] || { printf '%s failed\n' "$failed" >&2; exit 1; }
