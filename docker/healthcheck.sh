#!/bin/sh
set -eu

ADDR="${NSD_DNS_ADDR:-0.0.0.0:8092}"
HTTP_PORT="${ADDR##*:}"
case "$HTTP_PORT" in
	''|*[!0-9]*) HTTP_PORT=8092 ;;
esac

wget -q -T 3 -O /dev/null "http://127.0.0.1:${HTTP_PORT}/healthz"

case "$(printf '%s' "${NSD_EMBEDDED_ENABLED:-true}" | tr '[:upper:]' '[:lower:]')" in
	false|0|no|off)
		exit 0
		;;
esac

NSD_CONF="${NSD_CONF_FILE:-${NSD_DNS_DATA_DIR:-/data}/nsd/nsd.conf}"
nsd-control -c "${NSD_CONF}" status >/dev/null
