#!/bin/sh
# Register the fleet's agents on the server: every bundle in bundles/ is uploaded with
# `omnigent agent add`, which replaces an agent of the same name in place. Run it signed in
# (`omnigent login`); hosts/bootstrap.sh runs it on every host.
#
#   sh hosts/register-bundles.sh --server URL [--inventory PATH]
#
# It uploads only when needed: when `omnifleet drift` reports anything, or when the bundles
# changed since this machine last registered them (a hash in ~/.omnigent/fleet-bundles.sha256).
# A second upload of unchanged bundles would only add a version. Afterwards drift must be clean.
set -eu
here=$(cd "$(dirname "$0")" && pwd)
repo=$(dirname "$here")

server=''
inventory=''
while [ $# -gt 0 ]; do
  case $1 in
    --server) server=$2; shift 2 ;;
    --inventory) inventory=$2; shift 2 ;;
    *) echo "register-bundles.sh: unknown argument $1" >&2; exit 2 ;;
  esac
done
[ -n "$server" ] || { echo "usage: register-bundles.sh --server URL [--inventory PATH]" >&2; exit 2; }

drift() {
  if [ -n "$inventory" ]; then
    (cd "$repo" && go run ./cmd/omnifleet drift --server "$server" --inventory "$inventory")
  else
    (cd "$repo" && go run ./cmd/omnifleet drift --server "$server")
  fi
}

# The bundles' content, in a stable order. sha256sum on Linux, shasum on macOS.
sum() { if command -v sha256sum >/dev/null 2>&1; then sha256sum; else shasum -a 256; fi; }
hash=$(cd "$repo" && find bundles -type f | LC_ALL=C sort | while IFS= read -r f; do printf '%s\n' "$f"; cat "$f"; done | sum | cut -d' ' -f1)
state="$HOME/.omnigent/fleet-bundles.sha256"

if drift >/dev/null 2>&1 && [ -f "$state" ] && [ "$(cat "$state")" = "$hash" ]; then
  echo "the server's agents match bundles/; nothing to register"
  exit 0
fi

for dir in "$repo"/bundles/*/; do
  omnigent agent add "${dir%/}" --server "$server" >/dev/null || {
    echo "register-bundles.sh: could not register $(basename "$dir"); run omnigent login and this again" >&2
    exit 1
  }
  echo "registered fleet-$(basename "$dir")"
done

out=$(drift 2>&1) || {
  printf '%s\n' "$out" >&2
  echo "register-bundles.sh: the server still drifts from the policy after registering" >&2
  exit 1
}
mkdir -p "$(dirname "$state")"
printf '%s\n' "$hash" > "$state"
echo "$out"
