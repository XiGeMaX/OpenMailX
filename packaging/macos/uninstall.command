#!/bin/bash

set -euo pipefail

APP_NAME="OpenMailX.app"
BUNDLE_ID="app.openmailx.desktop"
SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
PACKAGED_APP="${SCRIPT_DIR}/${APP_NAME}"
BINARY="${PACKAGED_APP}/Contents/MacOS/openmailx"
INSTALLED_APP="/Applications/${APP_NAME}"

if [[ ! -x "${BINARY}" ]]; then
  printf '%s\n' "The OpenMailX uninstaller could not find its application binary." >&2
  exit 1
fi

if /usr/bin/pgrep -x openmailx >/dev/null 2>&1; then
  printf '%s\n' "Closing OpenMailX..."
  /usr/bin/osascript -e "tell application id \"${BUNDLE_ID}\" to quit" >/dev/null 2>&1 || true
fi

for _ in {1..40}; do
  if ! /usr/bin/pgrep -x openmailx >/dev/null 2>&1; then
    break
  fi
  /bin/sleep 0.25
done

if /usr/bin/pgrep -x openmailx >/dev/null 2>&1; then
  printf '%s\n' "OpenMailX is still running. Close the app and any local service, then run this uninstaller again." >&2
  exit 1
fi

"${BINARY}" uninstall --confirm

if [[ -d "${INSTALLED_APP}" ]]; then
  /bin/rm -rf -- "${INSTALLED_APP}"
  printf 'Removed %s.\n' "${INSTALLED_APP}"
else
  printf '%s\n' "OpenMailX was not installed in /Applications; local data was still removed."
fi

printf '%s\n' "OpenMailX was completely uninstalled."
