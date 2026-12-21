#!/usr/bin/env bash
set -euo pipefail

# Resolves release channel (release vs nightly), semantic version, container registry,
# image tags, cache settings, and skip logic for BOTH GitHub Actions and Gitea Actions.

EVENT_NAME="${GITHUB_EVENT_NAME:-workflow_dispatch}"
REF_TYPE="${GITHUB_REF_TYPE:-branch}"
REF_NAME="${GITHUB_REF_NAME:-main}"
SHA="${GITHUB_SHA:-$(git rev-parse HEAD 2>/dev/null || echo '0000000')}"
SHORT_SHA="${SHA:0:7}"
SERVER_URL="${GITHUB_SERVER_URL:-https://github.com}"
SERVER_URL="${SERVER_URL%/}"
REPO="${GITHUB_REPOSITORY:-zmide/nsd-dns-panel}"
REPO_LOWER="$(printf '%s' "${REPO}" | tr '[:upper:]' '[:lower:]')"
ACTOR="${GITHUB_ACTOR:-ci}"

INPUT_CHANNEL="${INPUT_CHANNEL:-}"
INPUT_VERSION="${INPUT_VERSION:-}"
INPUT_FORCE="${INPUT_FORCE:-false}"

SERVER_HOST="$(printf '%s' "${SERVER_URL}" | sed -E 's#^https?://##; s#/.*$##')"
SERVER_HOST_LOWER="$(printf '%s' "${SERVER_HOST}" | tr '[:upper:]' '[:lower:]')"

if [ "${SERVER_HOST_LOWER}" = "github.com" ]; then
	PLATFORM="github"
	DEFAULT_REGISTRY="ghcr.io"
	DEFAULT_CACHE_MODE="gha"
else
	PLATFORM="gitea"
	DEFAULT_REGISTRY="${SERVER_HOST_LOWER}"
	DEFAULT_CACHE_MODE="none"
fi

REGISTRY="${CONTAINER_REGISTRY:-${DEFAULT_REGISTRY}}"
REGISTRY="$(printf '%s' "${REGISTRY}" | tr '[:upper:]' '[:lower:]' | sed 's#/$##')"

if [ -n "${IMAGE_NAME:-}" ]; then
	IMAGE_REF="$(printf '%s' "${IMAGE_NAME}" | tr '[:upper:]' '[:lower:]')"
else
	IMAGE_REF="${REGISTRY}/${REPO_LOWER}"
fi

CACHE_MODE="${DOCKER_CACHE_MODE:-${DEFAULT_CACHE_MODE}}"
PLATFORMS="${DOCKER_PLATFORMS:-linux/amd64,linux/arm64}"
DATE_STAMP="$(date -u +%Y%m%d)"

# Determine release channel
if [ -n "${INPUT_CHANNEL}" ]; then
	CHANNEL="${INPUT_CHANNEL}"
elif [ "${EVENT_NAME}" = "schedule" ]; then
	CHANNEL="nightly"
elif [ "${REF_TYPE}" = "tag" ] && [[ "${REF_NAME}" == v* ]]; then
	CHANNEL="release"
else
	CHANNEL="nightly"
fi

SHOULD_RUN="true"
IS_PRERELEASE="false"
RELEASE_TAG=""
VERSION=""
RELEASE_NAME=""
DOCKER_TAGS=""

case "${CHANNEL}" in
	release)
		RAW_TAG="${INPUT_VERSION:-${REF_NAME}}"
		if [ -z "${RAW_TAG}" ] || [ "${RAW_TAG}" = "main" ]; then
			echo "ERROR: release channel requires a v* git tag or explicit version input" >&2
			exit 1
		fi
		case "${RAW_TAG}" in
			v*) RELEASE_TAG="${RAW_TAG}" ;;
			*)  RELEASE_TAG="v${RAW_TAG}" ;;
		esac
		VERSION="${RELEASE_TAG#v}"
		RELEASE_NAME="nsd-dns-panel ${RELEASE_TAG}"

		if [[ "${VERSION}" == *-* ]]; then
			IS_PRERELEASE="true"
		fi

		# Build Docker tag list
		TAGS=("${IMAGE_REF}:${VERSION}" "${IMAGE_REF}:${RELEASE_TAG}" "${IMAGE_REF}:sha-${SHORT_SHA}")
		if [ "${IS_PRERELEASE}" = "false" ] && [[ "${VERSION}" =~ ^([0-9]+)\.([0-9]+)\.([0-9]+)$ ]]; then
			MAJOR="${BASH_REMATCH[1]}"
			MINOR="${BASH_REMATCH[2]}"
			TAGS+=("${IMAGE_REF}:${MAJOR}.${MINOR}" "${IMAGE_REF}:${MAJOR}" "${IMAGE_REF}:latest")
		fi
		DOCKER_TAGS="$(printf '%s\n' "${TAGS[@]}")"
		;;

	nightly)
		RELEASE_TAG="nightly"
		VERSION="nightly-${DATE_STAMP}-${SHORT_SHA}"
		RELEASE_NAME="Nightly Build (${DATE_STAMP} / ${SHORT_SHA})"
		IS_PRERELEASE="true"

		# Skip scheduled nightly builds when HEAD has not changed since the current nightly tag.
		if [ "${EVENT_NAME}" = "schedule" ] && [ "${INPUT_FORCE}" != "true" ]; then
			EXISTING_NIGHTLY_SHA="$(git rev-parse -q --verify refs/tags/nightly^{commit} 2>/dev/null || true)"
			if [ -n "${EXISTING_NIGHTLY_SHA}" ] && [ "${EXISTING_NIGHTLY_SHA}" = "${SHA}" ]; then
				SHOULD_RUN="false"
			fi
		fi

		DOCKER_TAGS="$(printf '%s\n' \
			"${IMAGE_REF}:nightly" \
			"${IMAGE_REF}:nightly-${DATE_STAMP}" \
			"${IMAGE_REF}:nightly-${SHORT_SHA}")"
		;;

	*)
		echo "ERROR: unsupported channel '${CHANNEL}' (expected 'release' or 'nightly')" >&2
		exit 1
		;;
esac

CACHE_FROM=""
CACHE_TO=""
case "${CACHE_MODE}" in
	gha)
		CACHE_FROM="type=gha"
		CACHE_TO="type=gha,mode=max"
		;;
	registry)
		CACHE_FROM="type=registry,ref=${IMAGE_REF}:buildcache"
		CACHE_TO="type=registry,ref=${IMAGE_REF}:buildcache,mode=max"
		;;
	none|"")
		CACHE_FROM=""
		CACHE_TO=""
		;;
	*)
		echo "ERROR: unsupported DOCKER_CACHE_MODE '${CACHE_MODE}' (expected gha, registry, or none)" >&2
		exit 1
		;;
esac

emit() {
	local key="$1"
	local val="$2"
	if [ -n "${GITHUB_OUTPUT:-}" ]; then
		if [[ "${val}" == *$'\n'* ]]; then
			{
				printf '%s<<__EOF_CI_OUT__\n' "${key}"
				printf '%s\n' "${val}"
				printf '__EOF_CI_OUT__\n'
			} >> "${GITHUB_OUTPUT}"
		else
			printf '%s=%s\n' "${key}" "${val}" >> "${GITHUB_OUTPUT}"
		fi
	else
		printf '%s=%s\n' "${key}" "${val}"
	fi
}

emit "platform" "${PLATFORM}"
emit "channel" "${CHANNEL}"
emit "should_run" "${SHOULD_RUN}"
emit "version" "${VERSION}"
emit "release_tag" "${RELEASE_TAG}"
emit "release_name" "${RELEASE_NAME}"
emit "is_prerelease" "${IS_PRERELEASE}"
emit "short_sha" "${SHORT_SHA}"
emit "date_stamp" "${DATE_STAMP}"
emit "registry" "${REGISTRY}"
emit "image_ref" "${IMAGE_REF}"
emit "default_actor" "${ACTOR}"
emit "platforms" "${PLATFORMS}"
emit "cache_from" "${CACHE_FROM}"
emit "cache_to" "${CACHE_TO}"
emit "docker_tags" "${DOCKER_TAGS}"
