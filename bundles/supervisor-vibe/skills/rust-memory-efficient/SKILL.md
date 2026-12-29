---
name: rust-memory-efficient
description: Rules for Rust code that uses little memory at run time and at build time. Use when writing or reviewing Rust types, collections, strings, async code or generic APIs, and when a Rust service or tool uses too much memory.
---

# Memory-efficient Rust

Measure before you optimise, and keep the simple version where profiling shows no cost.

## Measure first

- Heap: `heaptrack`, `dhat` (the `dhat` crate; last release 2024, still works) or `bytehound`.
  Type sizes: `std::mem::size_of::<T>()`.
- Never change a layout or the global allocator without a measurement on the real workload.
- Pin the size of a hot type once you've made it small:
  `const _: () = assert!(std::mem::size_of::<Token>() <= 16);`

## Types

- Box a rare large enum variant (`clippy::large_enum_variant`). Don't box a variant that is hot.
- Use niche-optimised options: `Option<NonZeroU32>` is 4 bytes, `Option<Box<T>>` and
  `Option<&T>` are pointer-sized.
- Use the smallest integer type that fits, and `bitflags` for sets of flags.
- `repr(C)` and `repr(packed)` are for FFI and wire formats, not for saving memory. A reference to
  a misaligned field of a packed struct is undefined behaviour.

## Strings

- `&'static str` for constants, `Box<str>` for immutable owned text (16 bytes and no spare
  capacity, against 24 for `String`), `Cow<'static, str>` when it is mostly static.
- `Arc<str>` for text that is actually shared. Never `Arc<String>`.
- Many repeated identifiers: intern them (`lasso`; last release 2024). Many short strings that
  profiling shows: `compact_str`.
- Take `&str` and `&[T]` parameters when the function doesn't need ownership.

## Collections

- `Vec::with_capacity` when the size is known; `shrink_to_fit` or `into_boxed_slice` after a bulk
  build that stays.
- `Box<[T]>` for contents that never change. `smallvec` or `arrayvec` for small, bounded lists.

## Allocation and copies

- Borrow instead of cloning (`clippy::redundant_clone`). Reuse buffers in loops: `clear()`,
  `clone_from`.
- Iterate and stream instead of collecting (`clippy::needless_collect`).
- Parse without copying where it matters: `bytes::Bytes`, `#[serde(borrow)]` with `Cow`.
- An arena (`bumpalo`) for per-request bulk allocation. It keeps its memory until reset.
- A different allocator (`mimalloc`, `tikv-jemallocator`) or `MALLOC_ARENA_MAX` only after the
  allocation rate is down, and measured.

## Async

- `Box::pin` a large future held across an await (`clippy::large_futures`). Every task holds its
  whole future.

## Build memory

- Generic code is compiled once per type it's used with. At crate boundaries, write a thin generic
  wrapper over a non-generic inner function, or take `&dyn Trait`. Find the worst offenders with
  `cargo llvm-lines`.
- Keep derives and other proc macros out of the crates everything else waits on.

## Lints

These are the lints that catch most of the above. Turn them on in a repository only with its owner:

```toml
[lints.clippy]
large_enum_variant = "warn"          # perf; enum-variant-size-threshold, default 200
box_collection = "warn"              # perf
boxed_local = "warn"                 # perf
unnecessary_to_owned = "warn"        # perf
vec_box = "warn"                     # complexity
large_futures = "warn"               # pedantic; future-size-threshold, default 16384
large_stack_arrays = "warn"          # pedantic; array-size-threshold, default 16384
large_types_passed_by_value = "warn" # pedantic; pass-by-value-size-limit, default 256
trivially_copy_pass_by_ref = "warn"  # pedantic
inefficient_to_string = "warn"       # pedantic
format_push_string = "warn"          # pedantic
assigning_clones = "warn"            # pedantic
redundant_clone = "warn"             # nursery: expect false positives
needless_collect = "warn"            # nursery: expect false positives
rc_buffer = "warn"                   # restriction
```

Thresholds go in `clippy.toml`. A finding you keep gets an `#[allow(clippy::...)]` with a reason.
