#!/usr/bin/env bash
set -Eeuo pipefail

binary_x86=""
binary_arm=""
version=""
fnpack=""
key_file=""
cert_file=""
output_dir="dist"
unsigned=false

while [[ $# -gt 0 ]]; do
  case "$1" in
    --binary-x86) binary_x86="${2:?missing value for --binary-x86}"; shift 2 ;;
    --binary-arm) binary_arm="${2:?missing value for --binary-arm}"; shift 2 ;;
    --version) version="${2:?missing value for --version}"; shift 2 ;;
    --fnpack) fnpack="${2:?missing value for --fnpack}"; shift 2 ;;
    --key-file) key_file="${2:?missing value for --key-file}"; shift 2 ;;
    --cert-file) cert_file="${2:?missing value for --cert-file}"; shift 2 ;;
    --unsigned) unsigned=true; shift ;;
    --output-dir) output_dir="${2:?missing value for --output-dir}"; shift 2 ;;
    *)
      printf 'Unknown argument: %s\n' "$1" >&2
      exit 2
      ;;
  esac
done

for required in binary_x86 binary_arm version fnpack; do
  if [[ -z "${!required}" ]]; then
    printf 'Missing required argument: %s\n' "${required}" >&2
    exit 2
  fi
done
if [[ ! "${version}" =~ ^[0-9]+\.[0-9]+\.[0-9]+(-[0-9]+)?$ ]]; then
  printf 'fnOS package version must be MAJOR.MINOR.PATCH or MAJOR.MINOR.PATCH-REVISION: %s\n' "${version}" >&2
  exit 2
fi
if [[ ! -f "${binary_x86}" || ! -f "${binary_arm}" || ! -x "${fnpack}" ]]; then
  printf 'A packaged fnOS binary or the fnpack executable is missing.\n' >&2
  exit 2
fi
if [[ "${unsigned}" == "true" ]]; then
  if [[ -n "${key_file}" || -n "${cert_file}" ]]; then
    printf 'Use either --unsigned or both --key-file and --cert-file, not both modes.\n' >&2
    exit 2
  fi
else
  if [[ -z "${key_file}" || -z "${cert_file}" ]]; then
    printf 'Signed mode requires both --key-file and --cert-file; use --unsigned for a debug package.\n' >&2
    exit 2
  fi
  if [[ ! -f "${key_file}" || ! -f "${cert_file}" ]]; then
    printf 'The configured fnOS signing files are missing.\n' >&2
    exit 1
  fi
fi

"${fnpack}" --help >/dev/null
"${fnpack}" cert --help >/dev/null
"${fnpack}" build --help >/dev/null

x86_description="$(file "${binary_x86}")"
arm_description="$(file "${binary_arm}")"
[[ "${x86_description}" == *"ELF"* && "${x86_description}" == *"x86-64"* ]] ||
  { printf 'The x86 payload is not an x86-64 Linux binary.\n' >&2; exit 1; }
[[ "${arm_description}" == *"ELF"* && "${arm_description}" == *"ARM"* && "${arm_description}" == *"aarch64"* ]] ||
  { printf 'The ARM payload is not an AArch64 Linux binary.\n' >&2; exit 1; }

stage="$(mktemp -d "${RUNNER_TEMP:-/tmp}/openmailx-fnos-stage.XXXXXX")"
package_work="$(mktemp -d "${RUNNER_TEMP:-/tmp}/openmailx-fnos-pack.XXXXXX")"
cleanup() {
  rm -rf -- "${stage}" "${package_work}"
}
trap cleanup EXIT

cp -R packaging/fnos/template/. "${stage}/"
install -d -m 0755 "${stage}/app"
install -m 0755 "${binary_x86}" "${stage}/app/openmailx-fnos-x86"
install -m 0755 "${binary_arm}" "${stage}/app/openmailx-fnos-arm"
chmod 0755 "${stage}"/cmd/*

python3 - "${stage}/manifest.in" "${stage}/manifest" "${version}" <<'PY'
import pathlib
import sys

source = pathlib.Path(sys.argv[1]).read_text(encoding="utf-8")
rendered = (
    source.replace("@VERSION@", sys.argv[3])
    .replace("@PLATFORM@", "all")
    .replace("@CHANGELOG@", f"OpenMailX {sys.argv[3]} for fnOS.")
)
pathlib.Path(sys.argv[2]).write_text(rendered, encoding="utf-8")
PY
rm "${stage}/manifest.in"

for document in \
  "${stage}/app/ui/config" \
  "${stage}/config/privilege" \
  "${stage}/config/resource" \
  "${stage}/wizard/uninstall"; do
  python3 -m json.tool "${document}" >/dev/null
done

for icon in \
  "${stage}/ICON.PNG" \
  "${stage}/ICON_256.PNG" \
  "${stage}/app/ui/images/icon_256.png"; do
  python3 - "${icon}" <<'PY'
import pathlib
import struct
import sys

path = pathlib.Path(sys.argv[1])
data = path.read_bytes()
if len(data) > 1024 * 1024:
    raise SystemExit(f"{path.name} exceeds 1024 KiB")
if len(data) < 24 or data[:8] != b"\x89PNG\r\n\x1a\n" or data[12:16] != b"IHDR":
    raise SystemExit(f"{path.name} is not a PNG")
width, height = struct.unpack(">II", data[16:24])
if (width, height) != (256, 256):
    raise SystemExit(f"{path.name} must be 256x256, got {width}x{height}")
PY
done

build_args=(build --directory "${stage}")
signature_suffix=""
if [[ -n "${key_file}" ]]; then
  build_args+=(
    --key "${key_file}"
    --cert "${cert_file}"
  )
else
  build_args+=(--nosign)
  signature_suffix="-unsigned"
fi

(
  cd "${package_work}"
  env \
    -u FNOS_SIGNING_KEY_B64 \
    -u FNOS_SIGNING_CERT_B64 \
    -u FNOS_SIGNING_KEY \
    -u FNOS_SIGNING_CERT \
    "${fnpack}" "${build_args[@]}"
)

shopt -s nullglob
packages=("${package_work}"/*.fpk)
if [[ "${#packages[@]}" -ne 1 ]]; then
  printf 'fnpack did not produce exactly one FPK.\n' >&2
  exit 1
fi

mkdir -p "${output_dir}"
output="${output_dir}/OpenMailX-${version}-fnos-all${signature_suffix}.fpk"
checksum="${output}.sha256"
if [[ -e "${output}" || -L "${output}" || -e "${checksum}" || -L "${checksum}" ]]; then
  printf 'Refusing to overwrite an existing fnOS package output: %s\n' "${output}" >&2
  exit 1
fi
install -m 0644 "${packages[0]}" "${output}"
test -s "${output}"

output_name="${output##*/}"
if command -v sha256sum >/dev/null 2>&1; then
  (cd "${output_dir}" && sha256sum "${output_name}") > "${checksum}"
elif command -v shasum >/dev/null 2>&1; then
  (cd "${output_dir}" && shasum -a 256 "${output_name}") > "${checksum}"
else
  printf 'A SHA-256 tool (sha256sum or shasum) is required to checksum the FPK.\n' >&2
  rm -f -- "${output}"
  exit 1
fi
test -s "${checksum}"
printf '%s\n%s\n' "${output}" "${checksum}"
