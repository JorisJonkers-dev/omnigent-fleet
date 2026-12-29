#!/bin/sh
# What hosts/bootstrap.sh does before it hands over to hosts/setup.sh: which repository it clones
# (the public one over https, the private one with gh when gh is signed in, else over SSH), which
# ones it fast-forwards when they are already there, and what it hands the setup. The test runs
# the script with HOME in a temp directory and PATH stubs for git, gh and sh that answer every
# call by recording it, so nothing is cloned, nothing diverges and no setup runs; gh's sign-in is
# switched with GH_AUTH_OK.
set -eu
root=$(cd "$(dirname "$0")/.." && pwd)
bootstrap="$root/hosts/bootstrap.sh"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
failed=0
CALLS=$work/calls.log
sh_bin=$(command -v sh)
# The repositories as bootstrap sees them, under the test's HOME.
fleet="$work/home/Projects/JorisJonkers-dev/omnigent-fleet"
private="$work/home/Projects/JorisJonkers-dev/omnigent-fleet-private"

# holds TEXT FILE LABEL: FILE holds TEXT.
holds() {
  if grep -F -- "$1" "$2" >/dev/null; then
    printf 'ok   %s\n' "$3"
  else
    printf 'FAIL %s: no %s in %s\n' "$3" "$1" "$2" >&2
    failed=$((failed + 1))
  fi
}
# absents TEXT FILE LABEL: FILE does not hold TEXT.
absents() {
  if grep -F -- "$1" "$2" >/dev/null; then
    printf 'FAIL %s: %s in %s\n' "$3" "$1" "$2" >&2
    failed=$((failed + 1))
  else
    printf 'ok   %s\n' "$3"
  fi
}
# has TEXT STRING LABEL: STRING holds TEXT (a run's output, which is not a file).
has() {
  case $2 in
    *"$1"*) printf 'ok   %s\n' "$3" ;;
    *) printf 'FAIL %s: no %s in it\n' "$3" "$1" >&2; failed=$((failed + 1)) ;;
  esac
}
# holds_line LINE FILE LABEL: FILE holds LINE as a line of its own, so a call is checked whole.
holds_line() {
  if grep -Fx -- "$1" "$2" >/dev/null; then
    printf 'ok   %s\n' "$3"
  else
    printf 'FAIL %s: no line %s in %s\n' "$3" "$1" "$2" >&2
    failed=$((failed + 1))
  fi
}
# rc_is WANT LABEL: the last run exited WANT.
rc_is() {
  if [ "$rc" = "$1" ]; then
    printf 'ok   %s\n' "$2"
  else
    printf 'FAIL %s: exit %s, want %s\n' "$2" "$rc" "$1" >&2
    failed=$((failed + 1))
  fi
}

# stubs DIR: DIR first on PATH. git, gh and sh answer every call by recording it in $CALLS, and
# gh signs in only with GH_AUTH_OK=yes, so every choice bootstrap makes is in the log.
stubs() {
  dir=$1
  mkdir -p "$dir"
  cat >"$dir/git" <<STUB
#!/bin/sh
printf '%s\n' "git \$*" >>"$CALLS"
exit 0
STUB
  cat >"$dir/gh" <<STUB
#!/bin/sh
printf '%s\n' "gh \$*" >>"$CALLS"
[ "\$1 \$2" = "auth status" ] && [ "\${GH_AUTH_OK:-}" = yes ] && exit 0
exit 1
STUB
  cat >"$dir/sh" <<STUB
#!/bin/sh
printf '%s\n' "sh \$*" >>"$CALLS"
exit 0
STUB
  chmod +x "$dir/git" "$dir/gh" "$dir/sh"
}

# run ARGS...: bootstrap with ARGS, HOME in the temp directory and the stubs first on PATH; its
# output in $out and its status in $rc.
run() {
  rc=0
  out=$(HOME="$work/home" PATH="$work/bin:$PATH" "$sh_bin" "$bootstrap" "$@" 2>&1) || rc=$?
}

mkdir -p "$work/home"
printf 'bootstrap.sh\n'
stubs "$work/bin"
GH_AUTH_OK=yes
export GH_AUTH_OK

# Nothing is cloned yet: the public repository over https, the private one with gh, which is
# signed in.
: >"$CALLS"
run --role desktop
holds_line "git clone --quiet https://github.com/JorisJonkers-dev/omnigent-fleet.git $fleet" "$CALLS" \
  "clones the public repository over https"
holds_line "gh repo clone JorisJonkers-dev/omnigent-fleet-private $private" "$CALLS" \
  "clones the private repository with gh"
absents "git clone --quiet git@github.com:JorisJonkers-dev/omnigent-fleet-private.git" "$CALLS" \
  "leaves SSH alone while gh is signed in"

# gh is there but not signed in: the private repository goes over SSH.
unset GH_AUTH_OK
: >"$CALLS"
run --role desktop
holds_line "git clone --quiet git@github.com:JorisJonkers-dev/omnigent-fleet-private.git $private" "$CALLS" \
  "clones the private repository over SSH when gh is not signed in"
absents "gh repo clone" "$CALLS" "leaves gh alone when it is not signed in"

# From here on the repositories are already cloned, so bootstrap fast-forwards them and reaches
# the setup: a minimal stand-in for both clones, which the stubs' calls never touch.
mkdir -p "$fleet/hosts" "$private"
: >"$fleet/hosts/setup.sh"

# Both clones are already there: they are fast-forwarded, not cloned, and the setup gets the
# caller's --inventory instead of the default one.
mkdir -p "$fleet/.git" "$private/.git"
: >"$CALLS"
run --role desktop --inventory /my/inventory.yaml
holds_line "git -C $fleet pull --ff-only" "$CALLS" "fast-forwards the public clone"
holds_line "git -C $private pull --ff-only" "$CALLS" "fast-forwards the private clone"
absents "clone --quiet" "$CALLS" "clones nothing that is already there"
holds_line "sh $fleet/hosts/setup.sh --role desktop --inventory /my/inventory.yaml" "$CALLS" \
  "hands the setup the caller's flags"
absents "$private/inventory.yaml" "$CALLS" "keeps the default inventory out when the caller names one"

# A pull that cannot fast-forward stops with the path named, before anything else runs.
cat >"$work/bin/git" <<'STUB'
#!/bin/sh
exit 1
STUB
chmod +x "$work/bin/git"
: >"$CALLS"
run --role desktop
rc_is 1 "stops when a pull fails"
has "$fleet could not be fast-forwarded" "$out" "names the path it stopped at"

# The setup is handed the default inventory when the caller names none. The private clone is
# missing again, so the run also clones it, over SSH while gh stays unsigned in.
stubs "$work/bin"
rm -rf "$private"
: >"$CALLS"
run --role desktop
holds_line "sh $fleet/hosts/setup.sh --inventory $private/inventory.yaml --role desktop" "$CALLS" \
  "hands the setup the default inventory and the caller's flags"

# git runs in your home, not in the folder the caller stands in, which may be one you cannot read;
# the setup gets the caller's folder back.
printf '%s\n' '#!/bin/sh' "pwd >>'$work/git.pwd'" >"$work/bin/git"
printf '%s\n' '#!/bin/sh' "pwd >>'$work/sh.pwd'" >"$work/bin/sh"
mkdir -p "$private/.git" "$work/elsewhere"
(cd "$work/elsewhere" && run --role desktop)
if [ "$(sort -u "$work/git.pwd")" = "$work/home" ]; then
  printf 'ok   runs git in your home folder\n'
else
  printf 'FAIL runs git in %s\n' "$(sort -u "$work/git.pwd")" >&2
  failed=$((failed + 1))
fi
if [ "$(cat "$work/sh.pwd")" = "$work/elsewhere" ]; then
  printf 'ok   runs the setup in the folder the caller stands in\n'
else
  printf 'FAIL runs the setup in %s\n' "$(cat "$work/sh.pwd")" >&2
  failed=$((failed + 1))
fi

# The setup knows the flag a bootstrap caller may pass through: its help mentions it.
if sh "$root/hosts/setup.sh" --help | grep -F -- "--no-agent-kit" >/dev/null; then
  printf 'ok   setup.sh --help mentions --no-agent-kit\n'
else
  printf 'FAIL setup.sh --help does not mention --no-agent-kit\n' >&2
  failed=$((failed + 1))
fi

printf '\n%s failed\n' "$failed" >&2
[ "$failed" -eq 0 ]
