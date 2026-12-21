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

# The application intentionally binds only to loopback. Follow the runtime
# discovery file so socat publishes the actual backend port even when 8788 was
# occupied inside the container and OpenMailX chose a fallback loopback port.
data_directory="${OPENMAILX_DATA_DIR:-/var/lib/openmailx}"
runtime_file="${data_directory}/runtime.json"
rm -f -- "${runtime_file}"
/usr/local/bin/openmailx serve --address 127.0.0.1:8788 "$@" &
child_pids+=("$!")

backend_port=""
for _ in $(seq 1 600); do
  if [[ -r "${runtime_file}" ]]; then
    runtime_pid="$(sed -nE 's/.*"pid":([0-9]+).*/\1/p' "${runtime_file}" | head -n 1)"
    if [[ "${runtime_pid}" == "${child_pids[0]}" ]]; then
      backend_port="$(sed -nE 's/.*"address":"127\.0\.0\.1:([0-9]+)".*/\1/p' "${runtime_file}" | head -n 1)"
      if [[ -n "${backend_port}" ]]; then
        break
      fi
    fi
  fi
  if ! kill -0 "${child_pids[0]}" 2>/dev/null; then
    echo "OpenMailX backend exited before publishing its listening address." >&2
    exit 1
  fi
  sleep 0.1
done

if [[ -z "${backend_port}" ]]; then
  echo "OpenMailX backend did not publish its listening address." >&2
  exit 1
fi

socat TCP4-LISTEN:8787,reuseaddr,fork "TCP4:127.0.0.1:${backend_port}" &
child_pids+=("$!")

set +e
wait -n "${child_pids[@]}"
status=$?
set -e

stop_children "${status}"
