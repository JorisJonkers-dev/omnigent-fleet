# The shared Rust build cache (mbx)

Every worker session builds in its own worktree. Without a shared cache each one compiles the whole
dependency graph again, keeps its own `target/` for as long as the worktree lives, and starts as
many compilers as `CARGO_BUILD_JOBS` allows, whatever the other sessions are doing. mbx
([mr-boxington](https://mr-boxington.jdx.dev)) addresses all three for every session on a host, the
sandboxed workers included:

- **Shared compilations.** mbx wraps rustc and keeps a content-addressed store of compiler
  outputs. A second worktree of the same repository restores the dependencies the first one built
  instead of compiling them.
- **Managed target directories.** A checkout's `target` becomes a link into mbx's cache. mbx
  removes the target of a deleted checkout, and collects targets and stored compilations down to
  one budget (`MBX_GC_MAX_TOTAL_SIZE`, `hosts/versions.env`).
- **One compile scheduler per host.** Every Cargo command on the host draws compilers, and with
  `MBX_SCHEDULER_TESTS=1` test binaries, from one CPU and memory pool kept in the cache.

This replaces the read-only sccache warmer that #65 first chose. The fleet accepts that every
session writes the shared cache: what a session builds becomes a compilation another session may
restore.

## How a session gets it

- `hosts/workers/mise.toml` pins `mr-boxington`. `hosts/setup.sh` runs `mbx setup`, which installs
  mbx's Cargo shim in mbx's data directory (`~/.local/share/mbx/bin` on Linux,
  `~/Library/Application Support/mbx/bin` on macOS) and points rust-analyzer's background check at
  it. The shim's directory comes first on the sessions' `PATH` in `worker.env`, so a plain `cargo`
  runs through mbx. The sessions do not run mise's activation, so mise's own `mr_boxington` option
  would not reach them.
- `worker.env` sets `MBX_CACHE_DIR=~/.cache/mbx` on every OS, `MBX_SCHEDULER_TESTS=1`,
  `MBX_SHARE_WORKSPACE_ROOT=1` (crates that read `CARGO_MANIFEST_DIR` stay tied to their checkout,
  but their dependents share again) and the budget. The worker bundles pass these variables into
  the sandbox.
- A sandbox sees none of the account's home. `omnifleet host-config --home` grants every sandbox
  write access to `~/.cache/mbx`, and read access to mbx's data directory (the shim) and to
  `~/.rustup`. Without that read grant each sandboxed session's rustup installed the pinned
  toolchain again into its private home.
- mbx refuses to build with a cache it cannot write (`Permission denied`), so a sandbox without
  the grant fails its Rust builds rather than building without the cache.

## Checking it

- In a session: `command -v cargo` names the shim, and a build ends with an `mbx[cache]:` line.
- `mbx explain --last` lists every miss of the last build with its cause.
- `mbx cache stats` and `mbx gc --dry-run` show what the cache holds and what collection would
  remove.

## Interactions

- The weekly disk sweep (`scripts/disk-sweep.sh`) still runs cargo-clean-all over `~/Projects`.
  It skips a `target` that is a link, so it removes only the ordinary `target/` folders mbx has not
  adopted yet; mbx adopts a checkout's `target/` on its first build there.
- The builds cgroup (`architecture.md`, Memory) still caps what all builds use together. mbx's
  scheduler decides how many compilers start; the cgroup is the backstop. The host wrapper sizes
  the scheduler's memory budget from the cgroup's own ceiling (`MBX_SCHEDULER_MEMORY`, 85% of
  `OMNIFLEET_BUILD_MEMORY_HIGH`), so mbx stops admitting compiles where the kernel would throttle
  them.
- CI is unchanged: the reusable Rust workflow in github-workflows keeps `Swatinem/rust-cache`.
  `jdx/mr-boxington-action` can replace it later.
