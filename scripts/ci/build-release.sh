#!/usr/bin/env bash
set -euo pipefail

# Cross-compiles embedded-UI nsd-dns binaries and packages release archives + SHA256SUMS.txt.

VERSION="${VERSION:?VERSION is required}"
DIST_DIR="${DIST_DIR:-dist/release}"
TARGETS="${TARGETS:-linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64}"
SKIP_WEB_BUILD="${SKIP_WEB_BUILD:-false}"
APP_NAME="nsd-dns-panel"
BIN_NAME="nsd-dns"

ROOT_DIR="$(cd "$(dirname "$0")/../.." && pwd)"
cd "${ROOT_DIR}"

if [ "${SKIP_WEB_BUILD}" != "true" ]; then
	echo "[build-release] Building embedded Vue 3 Web UI..."
	pnpm build:web
fi

rm -rf "${DIST_DIR}"
mkdir -p "${DIST_DIR}"

LDFLAGS="-s -w -X github.com/zmide/nsd-dns-panel/cli.Version=${VERSION}"

zip_dir() {
	local src_dir="$1"
	local out_zip="$2"
	if command -v zip >/dev/null 2>&1; then
		(cd "$(dirname "${src_dir}")" && zip -q -r "${out_zip}" "$(basename "${src_dir}")")
	else
		python3 - "${src_dir}" "${out_zip}" <<'PY'
import os, sys, zipfile
src_dir, out_zip = sys.argv[1], sys.argv[2]
base_parent = os.path.dirname(os.path.abspath(src_dir))
with zipfile.ZipFile(out_zip, "w", zipfile.ZIP_DEFLATED) as zf:
    for root, _, files in os.walk(src_dir):
        for fn in sorted(files):
            full = os.path.join(root, fn)
            zf.write(full, os.path.relpath(full, base_parent))
PY
	fi
}

for target in ${TARGETS}; do
	GOOS="${target%/*}"
	GOARCH="${target#*/}"
	EXT=""
	if [ "${GOOS}" = "windows" ]; then
		EXT=".exe"
	fi

	STAGE_NAME="${APP_NAME}_${VERSION}_${GOOS}_${GOARCH}"
	STAGE_DIR="$(mktemp -d)/${STAGE_NAME}"
	mkdir -p "${STAGE_DIR}"

	echo "[build-release] Building ${GOOS}/${GOARCH} (${VERSION})..."
	CGO_ENABLED=0 GOOS="${GOOS}" GOARCH="${GOARCH}" \
		go build -trimpath -tags embedweb -ldflags="${LDFLAGS}" \
		-o "${STAGE_DIR}/${BIN_NAME}${EXT}" ./cmd/nsd-dns

	for extra in config.example.yaml docker-compose.yml .env.example; do
		if [ -f "${extra}" ]; then
			cp "${extra}" "${STAGE_DIR}/"
		fi
	done

	ABS_DIST="$(cd "${DIST_DIR}" && pwd)"
	if [ "${GOOS}" = "windows" ]; then
		ARCHIVE="${ABS_DIST}/${STAGE_NAME}.zip"
		zip_dir "${STAGE_DIR}" "${ARCHIVE}"
	else
		ARCHIVE="${ABS_DIST}/${STAGE_NAME}.tar.gz"
		tar -C "$(dirname "${STAGE_DIR}")" -czf "${ARCHIVE}" "${STAGE_NAME}"
	fi
	rm -rf "$(dirname "${STAGE_DIR}")"
	echo "[build-release] Packaged $(basename "${ARCHIVE}")"
done

echo "[build-release] Generating SHA256SUMS.txt..."
(
	cd "${DIST_DIR}"
	if command -v sha256sum >/dev/null 2>&1; then
		sha256sum -- * > SHA256SUMS.txt
	else
		shasum -a 256 -- * > SHA256SUMS.txt
	fi
)

ls -lh "${DIST_DIR}"
