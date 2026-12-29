---
name: rust-build-hygiene
description: How to build, check and test Rust cheaply on a host shared with other sessions. Use before running cargo build, check, test, clippy or run in any Rust repository, and when a Rust build is slow or is killed.
---

# Rust build hygiene

Many sessions build Rust on one host at once, and builds share one memory ceiling. Every crate
you compile, every link and every feature combination costs all of them memory and time.

## mbx

Cargo runs through mbx on fleet hosts: `command -v cargo` names mbx's shim, and builds end with an
`mbx[cache]:` line. mbx restores compilations other sessions already made, keeps `target` as a
link into its cache and cleans it up, and schedules compilers across all sessions.

- Use plain `cargo`. If `cargo` is not the shim, run the same command as `mbx build`, `mbx test`,
  `mbx check` or `mbx clippy`.
- Never set `CARGO_TARGET_DIR`, `RUSTC_WRAPPER` or `MBX_*`, and never replace or delete the
  `target` link. mbx then stops caching or managing that build.
- When a build is slower than expected, run `mbx explain --last` before anything else, and report
  the misses it names.

## The inner loop

- Use `cargo check` (or `cargo clippy`) while you edit. Build or test only when you need a
  binary or a test result.
- Use `--message-format=short` on `cargo check` / `cargo clippy` loops to keep error output small.
- Apply machine-applicable fixes with `cargo fix --allow-dirty` and `cargo clippy --fix
  --allow-dirty`; worktrees are always dirty.
- Silence warnings from dependencies with `cargo clippy -- --cap-lints warn` only when they bury
  your own; never as a way to pass CI.
- Scope every command to what you changed: `-p <crate>`, `--lib`, `--bin <name>`,
  `--test <file>`, and a test name filter (`cargo test -p foo parser::`).
- Compile the tests once with `cargo test --no-run`, then run the filtered tests you need.
- Use `cargo nextest run` where the repository already uses it. Don't add it.
- If rust-analyzer runs in the session, give it its own build folder (`cargo.targetDir = true`
  in `rust-analyzer.toml`, or `rust-analyzer.cargo.targetDir` in editor settings) so it does not
  hold Cargo's build lock while you build.
- If the repository has its own entry point (`task`, `just`, `make`, `./x`, a script), use it
  for the checks it defines, and apply these rules to the cargo commands you run yourself.

## Never

- `cargo clean`, or deleting `target/`. You throw away what you'll then rebuild; mbx collects
  build output itself.
- `--release`, unless the task is about release behaviour or performance.
- `--all-features`, or a new feature combination just to try something. Each combination
  compiles its own copy of the affected crates.
- `RUSTFLAGS`, `CARGO_ENCODED_RUSTFLAGS` or a toolchain switch (`+nightly`, `rustup override`):
  each invalidates every compiled crate. A new `CARGO_TARGET_DIR` starts from nothing.
- A `-j` higher than `CARGO_BUILD_JOBS`, or unsetting the host's `CARGO_*` settings. The host
  sets the jobs per session and line-tables-only debug info for dev and test builds. A build can
  differ from CI there; that is expected.

## Dependencies

- Adding a dependency is an architectural change. Check whether the workspace already has one
  that does the job, prefer `[workspace.dependencies]`, and give the reason in the report.

## When a build is killed

A build that dies with `signal: 9, SIGKILL` (or `(signal: 9, SIGKILL: kill)`) hit the builds'
memory ceiling: other sessions were building too. Don't retry the whole workspace. Retry once
with `-j 2` on the one crate or target that failed. If that fails as well, stop and report it.

## When a build is slow

Run `mbx explain --last` first: a miss it explains is cheaper to fix than a slow crate. Then run
`cargo build --timings -p <crate>` once and read `target/cargo-timings/cargo-timing.html`
before you change anything about the build. Report what is on the critical path. Don't change
the repository's profiles, linker or dependencies to speed up your own build unless the task asks.
