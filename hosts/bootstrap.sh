#!/bin/sh
# Set a machine up as a connected host of the fleet, from nothing, in one command: the first thing
# to run on a new host, in a terminal. It fetches the two repositories the setup needs into your
# ~/Projects/JorisJonkers-dev (the public one over https, the private one with gh when you are
# signed in to it, else over SSH), fast-forwards the ones that are already there, and then runs
# hosts/setup.sh, whose steps 0-7 do the rest: agent-kit's workstation setup, the worker account,
# the secrets, the clients, the service. Run it again any time; it updates the clones and the
# setup changes only what is missing or stale.
#
#   curl -fsSL https://raw.githubusercontent.com/JorisJonkers-dev/omnigent-fleet/main/hosts/bootstrap.sh \
#     | sh -s -- --role laptop|desktop [more setup.sh flags]
#
# It needs git, and the setup asks for tokens and sudo: when this script is piped, its stdin is the
# pipe and no terminal, so the setup is handed /dev/tty instead. Your own --inventory replaces the
# private clone's inventory, the default.
set -eu

# fail MESSAGE: say why on stderr and stop.
fail() { printf 'bootstrap.sh: %s\n' "$1" >&2; exit 1; }

# pull PATH: fast-forward the clone at PATH. A pull that cannot fast-forward stops here: the clone
# is dirty or has diverged, and only whoever works there should resolve that.
pull() {
  printf 'bootstrap.sh: updating %s\n' "$1"
  git -C "$1" pull --ff-only ||
    fail "$1 could not be fast-forwarded; commit or stash your changes there, or reset the clone, and run this again"
}

command -v git >/dev/null 2>&1 || fail "git is not installed; install it and run this again"
[ -n "${HOME:-}" ] || fail "HOME is not set; run this as yourself"

# A folder you may not read (after `sudo su`, the other account's) stops git and gh; the caller's
# own folder is the setup's again below, for a relative --inventory.
started=$PWD
cd "$HOME" || fail "your home folder $HOME cannot be opened"

dir="$HOME/Projects/JorisJonkers-dev"
fleet="$dir/omnigent-fleet"
private="$dir/omnigent-fleet-private"

if [ -d "$fleet/.git" ]; then
  pull "$fleet"
else
  printf 'bootstrap.sh: cloning %s\n' "$fleet"
  git clone --quiet https://github.com/JorisJonkers-dev/omnigent-fleet.git "$fleet" ||
    fail "cloning https://github.com/JorisJonkers-dev/omnigent-fleet.git into $fleet failed; fix the reason above and run this again"
fi

if [ -d "$private/.git" ]; then
  pull "$private"
else
  printf 'bootstrap.sh: cloning %s\n' "$private"
  # The private repository: gh, when it is installed and signed in, else git over SSH. gh asks for
  # no key setup; SSH needs yours already on GitHub.
  if command -v gh >/dev/null 2>&1 && gh auth status >/dev/null 2>&1; then
    gh repo clone JorisJonkers-dev/omnigent-fleet-private "$private" ||
      fail "gh could not clone JorisJonkers-dev/omnigent-fleet-private into $private; fix the reason above and run this again"
  else
    git clone --quiet git@github.com:JorisJonkers-dev/omnigent-fleet-private.git "$private" ||
      fail "cloning git@github.com:JorisJonkers-dev/omnigent-fleet-private.git into $private failed; fix the reason above and run this again"
  fi
fi

[ -f "$fleet/hosts/setup.sh" ] || fail "$fleet has no hosts/setup.sh; it is not a clone of the fleet"

# The setup reads the private clone's inventory unless the caller names another one.
inventory_needed=true
for arg in "$@"; do
  case $arg in
    --inventory) inventory_needed=false ;;
  esac
done
if [ "$inventory_needed" = true ]; then
  set -- --inventory "$private/inventory.yaml" "$@"
fi

# The setup asks for tokens and sudo: when this script is piped, stdin is the pipe the script was
# read from, so the setup is handed the terminal instead. Where there is no terminal at all (a
# CI run, a job with no controlling terminal), it runs with the stdin it has and fails at its
# first ask; there is nothing to hand it. Its status is this script's.
printf 'bootstrap.sh: running %s\n' "$fleet/hosts/setup.sh"
cd "$started" 2>/dev/null || true
if [ -t 0 ] || ! (: </dev/tty) 2>/dev/null; then
  sh "$fleet/hosts/setup.sh" "$@"
else
  sh "$fleet/hosts/setup.sh" "$@" </dev/tty
fi
