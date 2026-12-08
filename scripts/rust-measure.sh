#!/bin/sh
# Measures what the fleet's Rust build settings cost and save, on real repositories, for the tables
# #64 (agent build defaults), #66 (linkers) and #69 (rust-analyzer) ask for. Run it on the host
# whose numbers count (the desktop), on clean checkouts, while nothing else builds.
#
# For each repository and each variant it runs, in a target directory of its own:
#   cold    cargo test --workspace --no-run --locked --timings   (every crate and every test binary)
#   relink  the same after touching one source file              (the inner loop: recompile and link)
# and records wall time and maximum RSS. Maximum RSS is the largest single process (rustc or the
# linker), not the sum: that is what one build adds to the builds cgroup at its worst moment.
#
# Variants:
#   cargo      Cargo's defaults: every core, full debug info
#   fleet      what worker sessions get (worker.env): CARGO_BUILD_JOBS, line-tables-only debug info
#   fleet-<l>  fleet with linker <l> (mold or wild), with --linkers, for each one on PATH; fleet
#              itself links with Rust's default, rust-lld on x86_64 Linux since 1.90
# With --analyzer it also runs `rust-analyzer analysis-stats` once per repository: its peak RSS is
# close to what a rust-analyzer server holds for that workspace.
#
# Usage: sh scripts/rust-measure.sh [--linkers] [--analyzer] REPO...
#   OUT        where results and target directories go (default ./rust-measure-out)
#   JOBS       CARGO_BUILD_JOBS of the fleet variants (default: a quarter of the cores, at least 2)
#   TOUCH      the file the relink step touches, relative to each repository (default: the first of
#              src/lib.rs, src/main.rs, crates/*/src/lib.rs)
# Results: $OUT/results.md, one table row per step, and each cold build's cargo-timing.html.
set -eu

linkers=false
analyzer=false
while [ $# -gt 0 ]; do
  case $1 in
  --linkers) linkers=true ;;
  --analyzer) analyzer=true ;;
  --) shift; break ;;
  -*) echo "usage: rust-measure.sh [--linkers] [--analyzer] REPO..." >&2; exit 2 ;;
  *) break ;;
  esac
  shift
done
[ $# -gt 0 ] || { echo "usage: rust-measure.sh [--linkers] [--analyzer] REPO..." >&2; exit 2; }

out=$(mkdir -p "${OUT:-rust-measure-out}" && cd "${OUT:-rust-measure-out}" && pwd)
cores=$(getconf _NPROCESSORS_ONLN 2>/dev/null || echo 8)
jobs=${JOBS:-$((cores / 4))}
[ "$jobs" -ge 2 ] || jobs=2

# GNU time (-v) on Linux, BSD time (-l) on macOS. NixOS has no /usr/bin/time: install `time`.
if /usr/bin/time -v true >/dev/null 2>&1; then
  timer='/usr/bin/time -v'
elif command -v time >/dev/null 2>&1 && "$(command -v time)" -v true >/dev/null 2>&1; then
  timer="$(command -v time) -v"
elif /usr/bin/time -l true >/dev/null 2>&1; then
  timer='/usr/bin/time -l'
else
  echo "rust-measure: no time(1) that reports memory; on NixOS add pkgs.time" >&2
  exit 1
fi

results=$out/results.md
if [ ! -s "$results" ]; then
  printf '| repository | variant | step | wall (s) | max RSS (MiB) |\n|---|---|---|---|---|\n' >"$results"
fi
printf 'host %s, %s cores, fleet jobs %s, %s\n' "$(uname -n)" "$cores" "$jobs" "$(rustc --version)" >"$out/host.txt"

# measure LOG CMD...: runs CMD under time(1), its output in LOG; sets wall (s) and rss (MiB).
measure() {
  log=$1
  shift
  start=$(date +%s)
  # shellcheck disable=SC2086 # the timer and its flag are two words
  if ! $timer "$@" >"$log" 2>&1; then
    echo "rust-measure: failed, see $log" >&2
    return 1
  fi
  wall=$(($(date +%s) - start))
  kib=$(sed -n 's/^[[:space:]]*Maximum resident set size (kbytes): \([0-9]*\)$/\1/p' "$log" | tail -n1)
  if [ -z "$kib" ]; then # BSD time prints bytes
    kib=$(($(sed -n 's/^[[:space:]]*\([0-9]*\)[[:space:]]*maximum resident set size$/\1/p' "$log" | tail -n1) / 1024))
  fi
  rss=$((kib / 1024))
}

row() { printf '| %s | %s | %s | %s | %s |\n' "$1" "$2" "$3" "$4" "$5" >>"$results"; }

# build REPO NAME VARIANT ENV...: the cold and relink steps of one variant.
build() {
  repo=$1 name=$2 variant=$3
  shift 3
  dir=$out/$name/$variant
  mkdir -p "$dir"
  set -- env -u RUSTFLAGS -u CARGO_ENCODED_RUSTFLAGS -u CARGO_BUILD_JOBS -u CARGO_PROFILE_DEV_DEBUG \
    -u CARGO_PROFILE_TEST_DEBUG CARGO_TARGET_DIR="$dir/target" "$@" \
    cargo test --manifest-path "$repo/Cargo.toml" --workspace --no-run --locked
  measure "$dir/cold.log" "$@" --timings
  row "$name" "$variant" cold "$wall" "$rss"
  cp "$dir"/target/cargo-timings/cargo-timing.html "$dir/" 2>/dev/null || true
  touch "$repo/$touch"
  measure "$dir/relink.log" "$@"
  row "$name" "$variant" "relink ($touch)" "$wall" "$rss"
}

for repo in "$@"; do
  repo=$(cd "$repo" && pwd)
  name=$(basename "$repo")
  touch=${TOUCH:-}
  if [ -z "$touch" ]; then
    for f in src/lib.rs src/main.rs "$repo"/crates/*/src/lib.rs; do
      f=${f#"$repo"/}
      [ -f "$repo/$f" ] && { touch=$f; break; }
    done
  fi
  [ -n "$touch" ] || { echo "rust-measure: $name: no source file to touch; set TOUCH" >&2; exit 1; }
  echo "rust-measure: $name (touches $touch)" >&2
  # Downloads once, so that no variant's cold build pays for them.
  cargo fetch --manifest-path "$repo/Cargo.toml" --locked

  build "$repo" "$name" cargo
  fleet="CARGO_BUILD_JOBS=$jobs CARGO_PROFILE_DEV_DEBUG=line-tables-only CARGO_PROFILE_TEST_DEBUG=line-tables-only"
  # shellcheck disable=SC2086 # one assignment per word
  build "$repo" "$name" fleet $fleet
  if [ "$linkers" = true ]; then
    for l in mold wild; do
      command -v "$l" >/dev/null 2>&1 || { echo "rust-measure: no $l on PATH, skipped" >&2; continue; }
      command -v clang >/dev/null 2>&1 || { echo "rust-measure: the linker variants need clang" >&2; break; }
      # Per-target variables, never RUSTFLAGS: the variant gets a target directory of its own anyway.
      # shellcheck disable=SC2086
      build "$repo" "$name" "fleet-$l" $fleet CARGO_TARGET_X86_64_UNKNOWN_LINUX_GNU_LINKER=clang \
        "CARGO_TARGET_X86_64_UNKNOWN_LINUX_GNU_RUSTFLAGS=-C link-arg=-fuse-ld=$l"
    done
  fi
  if [ "$analyzer" = true ]; then
    mkdir -p "$out/$name"
    measure "$out/$name/analysis-stats.log" rust-analyzer analysis-stats "$repo"
    row "$name" rust-analyzer analysis-stats "$wall" "$rss"
  fi
done
cat "$results"
