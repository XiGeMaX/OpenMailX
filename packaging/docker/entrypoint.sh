#!/usr/bin/env bash
set -Eeuo pipefail

child_pids=()

stop_children() {
  local status="$1"
  local pid

  trap - EXIT INT TERM
  for pid in "${child_pids[@]}"; do
    kill -TERM "${pid}" 2>/dev/null || true
  done
  for pid in "${child_pids[@]}"; do
    wait "${pid}" 2>/dev/null || true
  done
  exit "${status}"
}

trap 'stop_children $?' EXIT
trap 'stop_children 130' INT
trap 'stop_children 143' TERM

# The application intentionally binds only to loopback; socat publishes it to
# the container interface while preserving the original Host header and stream.
/usr/local/bin/openmailx serve --address 127.0.0.1:8788 "$@" &
child_pids+=("$!")

socat TCP4-LISTEN:8787,reuseaddr,fork TCP4:127.0.0.1:8788 &
child_pids+=("$!")

set +e
wait -n "${child_pids[@]}"
status=$?
set -e

stop_children "${status}"
