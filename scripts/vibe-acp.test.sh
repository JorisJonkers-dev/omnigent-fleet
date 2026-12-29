#!/bin/sh
# hosts/vibe-acp, Vibe's launcher, on the config the fixture policy's shape gives it: which account a
# session starts on, what Vibe is started with (its own home and agents home, the account's
# instructions and skills when it can read them), and what --accounts reports. curl and the pinned
# vibe-acp are stubs, so nothing is asked of Mistral: a stub answers with the percentage the test
# set for the key it was given.
set -eu
root=$(cd "$(dirname "$0")/.." && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
failed=0
mkdir -p "$work/vibe/keys" "$work/bin" "$work/tmp" "$work/used" "$work/home"
cp "$root/hosts/vibe-acp" "$work/vibe/vibe-acp"
cat >"$work/vibe/config.toml" <<'TOML'
active_model = "vibe/large"

[[providers]]
name = "study"
api_base = "https://plan.example/v1"
api_key_env_var = "STUDY_KEY"
api_style = "openai"
backend = "mistral"

[[providers]]
name = "personal"
api_base = "https://plan.example/v1"
api_key_env_var = "PERSONAL_KEY"
api_style = "openai"
backend = "mistral"

[[providers]]
name = "api"
api_base = "https://gateway.example/v1"
api_key_env_var = "GATEWAY_KEY"
api_style = "openai"
backend = "generic"

[[models]]
name = "large-0711"
provider = "study"
alias = "study/large"

[[models]]
name = "large-0711"
provider = "personal"
alias = "personal/large"

[[models]]
name = "api/large"
provider = "api"
alias = "api/large"
TOML
# The key arrives in curl's config on stdin; its arguments must not hold it.
cat >"$work/bin/curl" <<'STUB'
#!/bin/sh
printf '%s\n' "$*" >>"$WORK/curl.args"
key=$(sed -n 's/^header = "Authorization: Bearer \(.*\)"$/\1/p')
[ -s "$WORK/used/$key" ] || exit 22
printf '{\n  "vibe_budget": {"initial_budget": 100.0, "usage_percentage": %s, "reset_at": null},\n  "api_budget": {"usage_percentage": 100.0}\n}\n' "$(cat "$WORK/used/$key")"
STUB
cat >"$work/bin/vibe-acp" <<'STUB'
#!/bin/sh
echo "args: $*"
echo "keys: ${STUDY_KEY:-none} ${PERSONAL_KEY:-none} ${GATEWAY_KEY:-none}"
[ ! -e "$VIBE_HOME/AGENTS.md" ] || echo "instructions: $(cat "$VIBE_HOME/AGENTS.md")"
echo "agents home: $([ "${AGENTS_HOME:-}" = "$VIBE_HOME/agents" ] && echo inside || echo outside)"
[ ! -L "$VIBE_HOME/skills" ] || echo "skills: $(readlink "$VIBE_HOME/skills")"
cat "$VIBE_HOME/config.toml"
STUB
chmod +x "$work/bin/curl" "$work/bin/vibe-acp"

# launch [ARGS...]: run the launcher; its output is in $work/out, its messages in $work/err.
launch() {
  rc=0
  WORK=$work HOME=$work/home TMPDIR=$work/tmp PATH="$work/vibe:$work/bin:$PATH" \
    sh "$work/vibe/vibe-acp" "$@" >"$work/out" 2>"$work/err" || rc=$?
}
# given STUDY PERSONAL API: each account's key, `-` for none; every percentage is forgotten.
given() {
  rm -f "$work/vibe/keys/"* "$work/used/"*
  [ "$1" = - ] || printf '%s\n' "$1" >"$work/vibe/keys/STUDY_KEY"
  [ "$2" = - ] || printf '%s\n' "$2" >"$work/vibe/keys/PERSONAL_KEY"
  [ "$3" = - ] || printf '%s\n' "$3" >"$work/vibe/keys/GATEWAY_KEY"
}
uses() { printf '%s' "$2" >"$work/used/$1"; }
pass() { printf 'ok   %s\n' "$1"; }
flunk() { printf 'FAIL %s\n' "$1" >&2; cat "$work/out" "$work/err" >&2; failed=$((failed + 1)); }
# starts_on ACCOUNT LABEL: Vibe was started and its vibe/large is ACCOUNT's.
starts_on() {
  if [ "$rc" = 0 ] && awk -v RS= -v p="provider = \"$1\"" 'index($0, p) && index($0, "alias = \"vibe/large\"") { found = 1 } END { exit !found }' "$work/out" &&
    [ "$(grep -c 'alias = "vibe/large"' "$work/out")" = 1 ]; then pass "$2"; else flunk "$2"; fi
}
# says LINE FILE LABEL: FILE holds LINE whole.
says() { if grep -qxF -- "$1" "$work/$2"; then pass "$3"; else flunk "$3"; fi; }

printf 'vibe-acp\n'
# macOS's sh writes a here-document to a temporary file, which a session's sandbox refuses. Other shells may not,
# so the launcher's text is what is checked.
if grep -v '^ *#' "$root/hosts/vibe-acp" | grep -q '<<'; then flunk 'the launcher has no here-document'; else pass 'the launcher has no here-document'; fi
given s-key p-key g-key; uses s-key 12.5; uses p-key 0
launch --flag
starts_on study 'the first plan with allowance left is the one a session starts on'
says 'args: --flag' out "Vibe gets the launcher's arguments"
says 'keys: s-key p-key g-key' out "Vibe gets every account's key, for the models named by account"
says 'alias = "personal/large"' out "every account's own models stay in the config"
says 'agents home: inside' out "Vibe's agents home stays inside the session's own home"
if grep -q '^skills:' "$work/out"; then flunk 'no account skills are linked when it cannot read them'; else pass 'no account skills are linked when it cannot read them'; fi
if grep -q 's-key' "$work/curl.args"; then flunk 'no key is in an argument of curl'; else pass 'no key is in an argument of curl'; fi

given s-key p-key g-key; uses s-key 100.0; uses p-key 40
launch
starts_on personal 'a spent first plan is passed over for the second'
given s-key p-key g-key; uses s-key 99.4; uses p-key 98.9
launch
starts_on personal 'the last percent of a plan starts no session'
given s-key p-key g-key; uses s-key 100; uses p-key 131.2
launch
starts_on api 'with both plans spent a session starts on the API allowance'
given s-key p-key -; uses s-key 100; uses p-key 100
launch
starts_on personal 'with every account spent the last one starts and says so itself'
given - p-key g-key; uses p-key 3
launch
starts_on personal 'an account without a key is passed over'
given s-key p-key g-key
launch
starts_on study 'a plan whose allowance Mistral does not tell is tried'

given s-key p-key g-key; uses s-key 100; uses p-key 7
launch --accounts
says "study: 100% of this month's Vibe allowance used, passed over" out '--accounts names a spent plan'
says "personal: 7% of this month's Vibe allowance used" out '--accounts names what a plan has used'
says 'api: the API allowance, through the gateway' out '--accounts names the API allowance'
says 'this session: personal' out '--accounts names the account a session would take'
if grep -q '^args:' "$work/out"; then flunk '--accounts starts no Vibe'; else pass '--accounts starts no Vibe'; fi

mkdir "$work/home/.claude" && echo 'the account rules' >"$work/home/.claude/CLAUDE.md"
mkdir -p "$work/home/.claude/skills/ask" && printf -- '---\nname: ask\n---\n' >"$work/home/.claude/skills/ask/SKILL.md"
launch
says 'instructions: the account rules' out "a session that can read the account's instructions gets them"
says "skills: $work/home/.claude/skills" out "a session that can read the account's skills gets them in its Vibe home"

given - - -
launch
if [ "$rc" = 1 ] && grep -q 'run hosts/setup.sh' "$work/err"; then pass 'without any key it refuses and says what to run'; else flunk 'without any key it refuses and says what to run'; fi

[ "$failed" = 0 ] || { printf '%s failed\n' "$failed" >&2; exit 1; }
