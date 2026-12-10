# shellcheck shell=sh
# The compile scheduler's memory budget for the sessions, taken from the builds cgroup's ceiling.
# Sourced by omnigent-fleet-host, which exports the result as MBX_SCHEDULER_MEMORY and passes it to
# the sessions; never run.

# mbx_scheduler_memory SIZE: the MBX_SCHEDULER_MEMORY value that follows a builds cgroup of SIZE, a
# systemd size: 85% of it, in whole MiB. SIZE is a byte count, or a number with a 1024-based K, M,
# G or T suffix, with the i and B endings systemd writes (16G, 16GiB and 16GB alike). Prints one
# line to stderr and fails on a SIZE it cannot read, so the caller sets nothing.
mbx_scheduler_memory() {
  size=${1:-}
  case $size in
  *B) size=${size%B} ;;
  esac
  case $size in
  *i) size=${size%i} ;;
  esac
  n=$size
  mult=1
  case $size in
  *K) n=${size%K}; mult=1024 ;;
  *M) n=${size%M}; mult=1048576 ;;
  *G) n=${size%G}; mult=1073741824 ;;
  *T) n=${size%T}; mult=1099511627776 ;;
  esac
  case $n in
  '' | *[!0-9]*)
    echo "omnigent-fleet-host: not a memory size: ${1:-}; leaving MBX_SCHEDULER_MEMORY unset" >&2
    return 1
    ;;
  esac
  echo $((n * mult * 85 / 100 / 1048576))MiB
}
