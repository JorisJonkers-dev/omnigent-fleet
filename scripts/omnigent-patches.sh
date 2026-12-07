#!/bin/sh
# Every patch in hosts/patches/omnigent applies to the omnigent that hosts/versions.env pins, the
# way hosts/setup.sh applies it: to the released wheel from pypi.org. A Renovate bump of
# OMNIGENT_VERSION that a patch no longer fits fails here, not on a host's next setup run.
set -eu
root=$(cd "$(dirname "$0")/.." && pwd)
# shellcheck source=hosts/versions.env
. "$root/hosts/versions.env"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

curl -fsSL "https://pypi.org/pypi/omnigent/$OMNIGENT_VERSION/json" -o "$work/release.json"
url=$(python3 -I -c '
import json, sys
wheels = [f["url"] for f in json.load(open(sys.argv[1]))["urls"] if f["packagetype"] == "bdist_wheel"]
print(wheels[0] if wheels else "")' "$work/release.json")
[ -n "$url" ] || { echo "omnigent $OMNIGENT_VERSION has no wheel on pypi.org" >&2; exit 1; }
curl -fsSL "$url" -o "$work/omnigent.whl"
python3 -I -m zipfile -e "$work/omnigent.whl" "$work/site"

status=0
for patch in "$root"/hosts/patches/omnigent/*.patch; do
  [ -e "$patch" ] || continue
  name=$(basename "$patch" .patch)
  if GIT_CEILING_DIRECTORIES="$work/site" git -C "$work/site" apply --check "$patch" 2>/dev/null; then
    echo "ok   $name fits omnigent $OMNIGENT_VERSION"
  elif GIT_CEILING_DIRECTORIES="$work/site" git -C "$work/site" apply -R --check "$patch" 2>/dev/null; then
    echo "FAIL $name: omnigent $OMNIGENT_VERSION already has this change; delete the patch" >&2
    status=1
  else
    echo "FAIL $name does not fit omnigent $OMNIGENT_VERSION; rebase it on that version or drop it if upstream fixed the bug" >&2
    GIT_CEILING_DIRECTORIES="$work/site" git -C "$work/site" apply --check "$patch" 2>&1 | sed 's/^/     /' >&2 || true
    status=1
  fi
done
exit "$status"
