#!/usr/bin/env bash
set -euo pipefail

event_name="${GITHUB_EVENT_NAME:?GITHUB_EVENT_NAME is required}"

if [[ "${event_name}" == "push" ]]; then
  tag="${GITHUB_REF_NAME:?GITHUB_REF_NAME is required}"
  if [[ ! "${tag}" =~ ^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z]+([.-][0-9A-Za-z]+)*)?$ ]]; then
    echo "release tags must be vMAJOR.MINOR.PATCH with an optional SemVer prerelease: ${tag}" >&2
    exit 1
  fi
  version="${tag#v}"
  product_version="${version%%-*}"
  prerelease="false"
  if [[ "${version}" == *-* ]]; then
    prerelease="true"
  fi
elif [[ "${event_name}" == "workflow_dispatch" ]]; then
  product_version="$(
    node -e \
      'const fs = require("node:fs"); process.stdout.write(JSON.parse(fs.readFileSync("wails.json", "utf8")).info.productVersion);'
  )"
  if [[ ! "${product_version}" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
    echo "wails.json info.productVersion must be MAJOR.MINOR.PATCH: ${product_version}" >&2
    exit 1
  fi
  version="${product_version}-dev.${GITHUB_SHA:0:7}"
  prerelease="true"
else
  echo "unsupported release event: ${event_name}" >&2
  exit 1
fi

node - "${product_version}" <<'NODE'
const fs = require("node:fs");
const path = "wails.json";
const config = JSON.parse(fs.readFileSync(path, "utf8"));
config.info.productVersion = process.argv[2];
fs.writeFileSync(path, `${JSON.stringify(config, null, 2)}\n`);
NODE

source_date_epoch="$(git show -s --format=%ct HEAD)"
if [[ "${prerelease}" == "true" ]]; then
  fnos_version="${product_version}-${GITHUB_RUN_NUMBER:-${source_date_epoch}}"
else
  fnos_version="${version}"
fi

{
  printf 'version=%s\n' "${version}"
  printf 'product_version=%s\n' "${product_version}"
  printf 'fnos_version=%s\n' "${fnos_version}"
  printf 'source_date_epoch=%s\n' "${source_date_epoch}"
  printf 'prerelease=%s\n' "${prerelease}"
} >> "${GITHUB_OUTPUT:?GITHUB_OUTPUT is required}"
