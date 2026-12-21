#!/usr/bin/env bash
set -euo pipefail

repo_root="$(cd -- "$(dirname -- "$0")/../.." && pwd)"
cd "${repo_root}"

mode="${1:-}"
case "${mode}" in
  go-default)
    dependencies="$(go list -deps .)"
    if grep -Fq '/internal/fnos' <<<"${dependencies}"; then
      printf '%s\n' \
        'default Go dependency graph unexpectedly includes internal/fnos' >&2
      exit 1
    fi
    printf '%s\n' 'default Go dependency graph excludes internal/fnos'
    ;;
  web-default)
    if [[ ! -s web/dist/sw.js ]]; then
      printf '%s\n' 'default Web build did not produce sw.js' >&2
      exit 1
    fi
    printf '%s\n' 'default Web build includes its service worker'
    ;;
  web-fnos)
    if [[ ! -d web/dist ]]; then
      printf '%s\n' 'fnOS Web build directory is missing' >&2
      exit 1
    fi
    service_worker_file="$(
      find web/dist -type f \( \
        -name 'sw.js' -o \
        -name 'service-worker.js' -o \
        -name 'workbox-*.js' \
      \) -print -quit
    )"
    if [[ -n "${service_worker_file}" ]]; then
      printf 'fnOS Web build contains a service worker asset: %s\n' \
        "${service_worker_file}" >&2
      exit 1
    fi
    if grep -R -I -E \
      'serviceWorker[[:space:]]*\.[[:space:]]*register|serviceWorker\[["'\'']register["'\'']\]' \
      web/dist >/dev/null; then
      printf '%s\n' \
        'fnOS Web build contains service worker registration code' >&2
      exit 1
    fi
    printf '%s\n' 'fnOS Web build contains no service worker or registration code'
    ;;
  *)
    printf 'usage: %s {go-default|web-default|web-fnos}\n' "$0" >&2
    exit 2
    ;;
esac
