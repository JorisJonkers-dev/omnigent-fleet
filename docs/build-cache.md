# A read-only Rust build cache

Status: design, chosen in #65 and not yet built. Every worker session starts in a fresh worktree
with its own `target/` and compiles the whole dependency graph from scratch. That is most of a
session's build time and most of its memory burst. This design shares compiled dependencies between
sessions without breaking the rule in `architecture.md` that no worker writes a cache another
worker runs.

## The design

A trusted warmer writes an sccache disk cache. Worker sessions read it and never write it.

- **The warmer** is a systemd timer on each host. It runs as a dedicated account (`fleet-cache`)
  that holds no secrets and can write only the cache directory. For each public Rust repository
  the fleet works on, it fetches `main` and runs `cargo test --workspace --no-run --locked` with
  `RUSTC_WRAPPER=sccache` and the same Cargo settings worker sessions get (`worker.env`). It builds
  only reviewed code at a locked dependency set that has passed the 7-day publish hold and
  `cargo deny`.
- **Sessions** get `RUSTC_WRAPPER=sccache` with `SCCACHE_DIR` pointing at the cache and
  `SCCACHE_LOCAL_RW_MODE=READ_ONLY`. The worker account has read-only file permissions on the
  cache, and the sandbox grants it as a read path. A worker cannot add or replace an entry:
  sccache is told not to, and the file system refuses it if sccache tries.
- **Keys must match.** sccache keys on the compiler, its arguments, the environment variables a
  crate reads, and the source paths. The warmer therefore runs the pinned toolchain and exactly the
  `CARGO_*` settings of `worker.env`, from the same `setup.sh`. `SCCACHE_BASEDIRS` set to the
  checkout root (warmer) or worktree root (session) strips the differing paths from the keys.
- **Incremental crates are not cached.** Registry dependencies are not built incrementally, so
  they are cached; workspace crates stay incremental, so they are rebuilt in the session as they
  are today. `SCCACHE_ALLOW_INCREMENTAL=1` keeps sccache from refusing a build where
  `CARGO_INCREMENTAL=1` is set. Crates that link (`bin`, `cdylib`, `dylib`, `proc-macro`) are
  never cached, so proc macros still compile in every session.

## Why this keeps the trust rule

The rule exists because a cache one worker writes is code another worker runs. Here no worker
writes. The warmer compiles the same reviewed `main` and the same locked dependencies every worker
would compile anyway, so a compromised dependency reaches workers whether the cache exists or not.
The warmer runs that dependency's build scripts as `fleet-cache`, which holds nothing to steal and
can write nothing but the cache.

What is relaxed: a worker now runs objects it did not compile. They come from one account
rather than many, and that account sees no worker input.

## Limits

- **Public repositories only.** Every worker can read the cache, so it must hold nothing a worker
  of a lower access class may not see. Private repositories would need a cache per access class;
  that is out of scope until there is a reason.
- **Debug info names the warmer's checkout.** Backtraces in cached crates show the warmer's paths,
  not the worktree's. They still point at the right file and line.
- **`env!` paths.** With `SCCACHE_BASEDIRS`, a crate that reads `CARGO_MANIFEST_DIR` through
  `env!` can get the warmer's path. `SCCACHE_BASEDIRS_VERBATIM_ENV_DEPS=CARGO_MANIFEST_DIR,CARGO_MANIFEST_PATH`
  hashes those values verbatim, so those crates are cached per checkout and never get a wrong path.
- **Disk.** One cache per host, capped with `SCCACHE_CACHE_SIZE`. The warmer is its only writer,
  so it is also the only one that evicts.

## To settle while building it

- **One sccache server per session.** The server, not the client, runs `rustc`, so a server
  started in one session's sandbox cannot read another session's worktree. Each session needs its
  own server (its own port or socket, set in the session's environment), and a session must not
  find another session's server. Check the options of the pinned sccache version.
- **An unreachable server.** A session's build must fall back to plain `rustc` rather than fail.
- **Measure before rolling out.** The issue's acceptance test: a second session's cold
  `cargo test --no-run` on the same repository, with and without the cache, using
  `scripts/rust-measure.sh`.

## Rejected

- **A shared read-write cache** (sccache without the read-only mode, or one shared
  `CARGO_TARGET_DIR`). Any worker could poison what the others run. A shared target directory also
  serializes builds on Cargo's lock.
- **A seeded `target/`** copied or reflinked from a warm build. Cargo's fingerprints include
  absolute paths, so whether it is reused across worktrees is unproven. It also saves nothing over
  the cache for linked crates.
- **Crane / the Nix store.** Read-only and content-addressed by construction, but it needs a Nix
  expression per repository. Worth revisiting for the hottest repository if the cache falls short.
