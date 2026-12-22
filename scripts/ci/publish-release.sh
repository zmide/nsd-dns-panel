#!/usr/bin/env bash
set -euo pipefail

# Publishes a formal or rolling nightly Release and uploads all assets in DIST_DIR
# for BOTH GitHub Actions (GitHub REST API) and self-hosted Gitea Actions (Gitea REST API).

PLATFORM="${RELEASE_PLATFORM:-}"
SERVER_URL="${GITHUB_SERVER_URL:-${GITEA_SERVER_URL:-https://github.com}}"
SERVER_URL="${SERVER_URL%/}"
REPO="${GITHUB_REPOSITORY:-${GITEA_REPOSITORY:-}}"
: "${REPO:?GITHUB_REPOSITORY is required}"
SHA="${GITHUB_SHA:-$(git rev-parse HEAD)}"
CHANNEL="${CHANNEL:?CHANNEL is required}"
VERSION="${VERSION:?VERSION is required}"
RELEASE_TAG="${RELEASE_TAG:?RELEASE_TAG is required}"
RELEASE_NAME="${RELEASE_NAME:-nsd-dns-panel ${RELEASE_TAG}}"
IS_PRERELEASE="${IS_PRERELEASE:-false}"
IMAGE_REF="${IMAGE_REF:-}"
DIST_DIR="${DIST_DIR:-dist/release}"
TOKEN="${RELEASE_TOKEN:-${GITHUB_TOKEN:-}}"
DRY_RUN="${DRY_RUN:-false}"

if [ -z "${PLATFORM}" ]; then
	HOST="$(printf '%s' "${SERVER_URL}" | sed -E 's#^https?://##; s#/.*$##' | tr '[:upper:]' '[:lower:]')"
	if [ "${HOST}" = "github.com" ]; then
		PLATFORM="github"
	else
		PLATFORM="gitea"
	fi
fi

if [ ! -d "${DIST_DIR}" ]; then
	echo "ERROR: DIST_DIR '${DIST_DIR}' does not exist" >&2
	exit 1
fi

if [ "${PLATFORM}" = "github" ]; then
	API_BASE="${GITHUB_API_URL:-https://api.github.com}/repos/${REPO}"
	UPLOAD_BASE="https://uploads.github.com/repos/${REPO}"
	AUTH_HEADER="Authorization: Bearer ${TOKEN}"
	ACCEPT_HEADER="Accept: application/vnd.github+json"
else
	API_BASE="${SERVER_URL}/api/v1/repos/${REPO}"
	UPLOAD_BASE="${API_BASE}"
	AUTH_HEADER="Authorization: token ${TOKEN}"
	ACCEPT_HEADER="Accept: application/json"
fi

# Generate release notes with recent commits, Docker pull hint, and SHA256SUMS.
PREV_TAG="$(git describe --tags --abbrev=0 --match 'v*' "${SHA}^" 2>/dev/null || true)"
if [ -n "${PREV_TAG}" ]; then
	COMMITS="$(git log --no-merges --pretty=format:'- %s (`%h`)' "${PREV_TAG}..${SHA}" -n 50 || true)"
else
	COMMITS="$(git log --no-merges --pretty=format:'- %s (`%h`)' "${SHA}" -n 30 || true)"
fi
[ -z "${COMMITS}" ] && COMMITS="- No new commits since ${PREV_TAG:-initial commit}."

DOCKER_TAG_HINT="${VERSION}"
[ "${CHANNEL}" = "nightly" ] && DOCKER_TAG_HINT="nightly"

CHECKSUMS=""
if [ -f "${DIST_DIR}/SHA256SUMS.txt" ]; then
	CHECKSUMS="$(cat "${DIST_DIR}/SHA256SUMS.txt")"
fi

RELEASE_BODY="## nsd-dns-panel ${VERSION}

- **Channel**: \`${CHANNEL}\`
- **Commit**: \`${SHA}\`
- **Docker Image**: \`${IMAGE_REF:+${IMAGE_REF}:${DOCKER_TAG_HINT}}\`

### Changes
${COMMITS}

### Checksums (SHA-256)
\`\`\`
${CHECKSUMS}
\`\`\`"

if [ "${DRY_RUN}" = "true" ]; then
	echo "[publish-release] DRY_RUN=true platform=${PLATFORM} api=${API_BASE} tag=${RELEASE_TAG} prerelease=${IS_PRERELEASE}"
	echo "--- Release Body ---"
	echo "${RELEASE_BODY}"
	echo "--- Assets ---"
	ls -1 "${DIST_DIR}"
	exit 0
fi

if [ -z "${TOKEN}" ]; then
	echo "ERROR: RELEASE_TOKEN (or GITHUB_TOKEN) is required to publish releases" >&2
	exit 1
fi

# Keep rolling nightly git tag pointed at the current commit before upserting release.
if [ "${CHANNEL}" = "nightly" ]; then
	echo "[publish-release] Moving rolling git tag '${RELEASE_TAG}' to ${SHA}..."
	git config user.name "${GITHUB_ACTOR:-ci-bot}"
	git config user.email "${GITHUB_ACTOR:-ci-bot}@users.noreply.local"
	git tag -f "${RELEASE_TAG}" "${SHA}"
	git push --force origin "refs/tags/${RELEASE_TAG}"
fi

api_request() {
	local method="$1"
	local url="$2"
	local body="${3:-}"
	local out_file="$4"
	local extra_headers=(-H "${AUTH_HEADER}" -H "${ACCEPT_HEADER}")
	if [ "${PLATFORM}" = "github" ]; then
		extra_headers+=(-H "X-GitHub-Api-Version: 2022-11-28")
	fi
	if [ -n "${body}" ]; then
		curl -sS -o "${out_file}" -w '%{http_code}' -X "${method}" \
			"${extra_headers[@]}" \
			-H "Content-Type: application/json" \
			--data "${body}" \
			"${url}"
	else
		curl -sS -o "${out_file}" -w '%{http_code}' -X "${method}" \
			"${extra_headers[@]}" \
			"${url}"
	fi
}

json_build_release() {
	if command -v jq >/dev/null 2>&1; then
		jq -n \
			--arg tag "${RELEASE_TAG}" \
			--arg target "${SHA}" \
			--arg name "${RELEASE_NAME}" \
			--arg body "${RELEASE_BODY}" \
			--argjson pre "${IS_PRERELEASE}" \
			'{tag_name:$tag, target_commitish:$target, name:$name, body:$body, draft:false, prerelease:$pre}'
	else
		python3 - "${RELEASE_TAG}" "${SHA}" "${RELEASE_NAME}" "${RELEASE_BODY}" "${IS_PRERELEASE}" <<'PY'
import json, sys
print(json.dumps({
    "tag_name": sys.argv[1],
    "target_commitish": sys.argv[2],
    "name": sys.argv[3],
    "body": sys.argv[4],
    "draft": False,
    "prerelease": sys.argv[5].lower() == "true",
}))
PY
	fi
}

json_field() {
	local file="$1"
	local field="$2"
	if command -v jq >/dev/null 2>&1; then
		jq -r ".${field} // empty" "${file}"
	else
		python3 - "${file}" "${field}" <<'PY'
import json, sys
data = json.load(open(sys.argv[1]))
val = data.get(sys.argv[2], "")
print("" if val is None else val)
PY
	fi
}

json_asset_id_by_name() {
	local file="$1"
	local asset_name="$2"
	if command -v jq >/dev/null 2>&1; then
		jq -r --arg n "${asset_name}" '.[] | select(.name == $n) | .id' "${file}" | head -n 1
	else
		python3 - "${file}" "${asset_name}" <<'PY'
import json, sys
items = json.load(open(sys.argv[1]))
for item in items:
    if item.get("name") == sys.argv[2]:
        print(item.get("id", ""))
        break
PY
	fi
}

TMP_DIR="$(mktemp -d)"
trap 'rm -rf "${TMP_DIR}"' EXIT

PAYLOAD="$(json_build_release)"
RESP_FILE="${TMP_DIR}/release.json"

HTTP_CODE="$(api_request GET "${API_BASE}/releases/tags/${RELEASE_TAG}" "" "${RESP_FILE}")"
if [ "${HTTP_CODE}" = "200" ]; then
	RELEASE_ID="$(json_field "${RESP_FILE}" "id")"
	echo "[publish-release] Updating existing ${PLATFORM} release id=${RELEASE_ID} (${RELEASE_TAG})..."
	UPD_CODE="$(api_request PATCH "${API_BASE}/releases/${RELEASE_ID}" "${PAYLOAD}" "${RESP_FILE}")"
	if [ "${UPD_CODE}" -lt 200 ] || [ "${UPD_CODE}" -ge 300 ]; then
		echo "ERROR: failed to update release (HTTP ${UPD_CODE}): $(cat "${RESP_FILE}")" >&2
		exit 1
	fi
elif [ "${HTTP_CODE}" = "404" ]; then
	echo "[publish-release] Creating new ${PLATFORM} release (${RELEASE_TAG})..."
	CRT_CODE="$(api_request POST "${API_BASE}/releases" "${PAYLOAD}" "${RESP_FILE}")"
	if [ "${CRT_CODE}" -lt 200 ] || [ "${CRT_CODE}" -ge 300 ]; then
		echo "ERROR: failed to create release (HTTP ${CRT_CODE}): $(cat "${RESP_FILE}")" >&2
		exit 1
	fi
	RELEASE_ID="$(json_field "${RESP_FILE}" "id")"
else
	echo "ERROR: failed to query release tag '${RELEASE_TAG}' (HTTP ${HTTP_CODE}): $(cat "${RESP_FILE}")" >&2
	exit 1
fi

if [ -z "${RELEASE_ID}" ]; then
	echo "ERROR: could not determine release ID from API response" >&2
	exit 1
fi

# Fetch existing assets so re-runs / rolling nightly cleanly replace stale files.
ASSETS_FILE="${TMP_DIR}/assets.json"
ASSETS_CODE="$(api_request GET "${API_BASE}/releases/${RELEASE_ID}/assets" "" "${ASSETS_FILE}")"
if [ "${ASSETS_CODE}" != "200" ]; then
	printf '[]\n' > "${ASSETS_FILE}"
fi

# For rolling nightly releases, delete all previous assets whose filenames changed (e.g. older dates/SHAs).
if [ "${CHANNEL}" = "nightly" ]; then
	OLD_IDS=""
	if command -v jq >/dev/null 2>&1; then
		OLD_IDS="$(jq -r '.[].id // empty' "${ASSETS_FILE}")"
	else
		OLD_IDS="$(python3 -c 'import json,sys; [print(a["id"]) for a in json.load(open(sys.argv[1])) if "id" in a]' "${ASSETS_FILE}")"
	fi
	for old_id in ${OLD_IDS}; do
		echo "[publish-release] Removing previous nightly asset id=${old_id}..."
		api_request DELETE "${API_BASE}/releases/${RELEASE_ID}/assets/${old_id}" "" "${TMP_DIR}/del.json" >/dev/null || true
	done
	printf '[]\n' > "${ASSETS_FILE}"
fi

for file in "${DIST_DIR}"/*; do
	[ -f "${file}" ] || continue
	NAME="$(basename "${file}")"
	EXISTING_ID="$(json_asset_id_by_name "${ASSETS_FILE}" "${NAME}")"
	if [ -n "${EXISTING_ID}" ]; then
		echo "[publish-release] Replacing existing asset ${NAME} (id=${EXISTING_ID})..."
		api_request DELETE "${API_BASE}/releases/${RELEASE_ID}/assets/${EXISTING_ID}" "" "${TMP_DIR}/del.json" >/dev/null || true
	fi

	echo "[publish-release] Uploading asset ${NAME}..."
	UP_RESP="${TMP_DIR}/upload.json"
	if [ "${PLATFORM}" = "github" ]; then
		UP_CODE="$(curl -sS -o "${UP_RESP}" -w '%{http_code}' -X POST \
			-H "${AUTH_HEADER}" \
			-H "${ACCEPT_HEADER}" \
			-H "X-GitHub-Api-Version: 2022-11-28" \
			-H "Content-Type: application/octet-stream" \
			--data-binary "@${file}" \
			"${UPLOAD_BASE}/releases/${RELEASE_ID}/assets?name=${NAME}")"
	else
		UP_CODE="$(curl -sS -o "${UP_RESP}" -w '%{http_code}' -X POST \
			-H "${AUTH_HEADER}" \
			-H "${ACCEPT_HEADER}" \
			-F "attachment=@${file}" \
			"${UPLOAD_BASE}/releases/${RELEASE_ID}/assets?name=${NAME}")"
	fi

	if [ "${UP_CODE}" -lt 200 ] || [ "${UP_CODE}" -ge 300 ]; then
		echo "ERROR: failed to upload asset ${NAME} (HTTP ${UP_CODE}): $(cat "${UP_RESP}")" >&2
		exit 1
	fi
done

echo "[publish-release] Successfully published ${PLATFORM} release ${RELEASE_TAG} (id=${RELEASE_ID})."
