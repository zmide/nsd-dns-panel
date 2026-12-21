#!/bin/sh
set -eu

if [ "$#" -eq 0 ]; then
	set -- serve
fi

case "$1" in
	serve)
		;;
	-*)
		exec nsd-dns "$@"
		;;
	ctl|sim-nsd|validate-config|adapt|list-modules|version|help|completion)
		exec nsd-dns "$@"
		;;
	*)
		exec "$@"
		;;
esac

# Default to Basic Auth out of the box when no auth env vars are supplied.
apply_default_auth() {
	if [ -z "${NSD_DNS_AUTH_DRIVER:-}" ] && [ -z "${NSD_DNS_AUTH_PASSWORD:-}" ] && [ -z "${NSD_DNS_API_TOKEN:-}" ]; then
		export NSD_DNS_AUTH_DRIVER="basic"
		export NSD_DNS_AUTH_USERNAME="${NSD_DNS_AUTH_USERNAME:-admin}"
		export NSD_DNS_AUTH_PASSWORD="changeme"
	fi
	if [ "${NSD_DNS_AUTH_DRIVER:-basic}" = "basic" ] && [ "${NSD_DNS_AUTH_PASSWORD:-}" = "changeme" ]; then
		echo "[entrypoint] WARNING: Using default Basic Auth password ('changeme'). Set NSD_DNS_AUTH_PASSWORD in production!" >&2
	fi
}

# Panel-only mode: connect to external NSD instance(s) configured via NSD_NODE_* / NSD_NODES_JSON.
case "$(printf '%s' "${NSD_EMBEDDED_ENABLED:-true}" | tr '[:upper:]' '[:lower:]')" in
	false|0|no|off)
		apply_default_auth
		echo "[entrypoint] Embedded NSD disabled; starting nsd-dns panel only."
		exec nsd-dns "$@"
		;;
esac

DATA_DIR="${NSD_DNS_DATA_DIR:-/data}"
NSD_DIR="${NSD_DATA_DIR:-${DATA_DIR}/nsd}"
NSD_CONF="${NSD_CONF_FILE:-${NSD_DIR}/nsd.conf}"
NSD_CONF_AUTO="${NSD_CONF_AUTO:-true}"
NSD_CERT_DIR="${NSD_CERT_DIR:-${NSD_DIR}/certs}"
NSD_PORT="${NSD_PORT:-53}"
NSD_CONTROL_PORT="${NSD_CONTROL_PORT:-8952}"
NSD_METRICS_PORT="${NSD_METRICS_PORT:-9100}"
NSD_SERVER_COUNT="${NSD_SERVER_COUNT:-1}"
NSD_VERBOSITY="${NSD_VERBOSITY:-1}"
NSD_IDENTITY="${NSD_IDENTITY:-nsd-dns-panel}"
NSD_RRL_RATELIMIT="${NSD_RRL_RATELIMIT:-200}"

TSIG_KEY_NAME="${NSD_NODE_TSIG_KEY_NAME:-panel-sync}"
TSIG_ALGO="${NSD_NODE_TSIG_ALGORITHM:-hmac-sha256}"
TSIG_FILE="${NSD_NODE_TSIG_SECRET_FILE:-${NSD_DIR}/tsig.secret}"
COOKIE_FILE="${NSD_DIR}/cookiesecrets.txt"

PRIMARY_LISTEN="${NSD_DNS_PRIMARY_LISTEN:-0.0.0.0:5354}"
PRIMARY_PORT="${PRIMARY_LISTEN##*:}"
case "$PRIMARY_PORT" in
	''|*[!0-9]*) PRIMARY_PORT=5354 ;;
esac

DNSTAP_LISTEN="${NSD_DNS_DNSTAP_LISTEN:-127.0.0.1:6000}"

mkdir -p "${NSD_DIR}/zones" "${NSD_DIR}/xfr" "${NSD_DIR}/conf.d" "${NSD_CERT_DIR}" /run/nsd

# 1. Auto-generate NSD remote-control mTLS certificates on first boot.
if [ ! -s "${NSD_CERT_DIR}/nsd_server.pem" ] || \
   [ ! -s "${NSD_CERT_DIR}/nsd_server.key" ] || \
   [ ! -s "${NSD_CERT_DIR}/nsd_control.pem" ] || \
   [ ! -s "${NSD_CERT_DIR}/nsd_control.key" ]; then
	echo "[entrypoint] Generating NSD mTLS remote-control certificates in ${NSD_CERT_DIR}..."
	nsd-control-setup -d "${NSD_CERT_DIR}" >/dev/null
fi

# 2. Load or generate persistent TSIG secret shared between Hidden Primary and NSD.
if [ -n "${NSD_NODE_TSIG_SECRET:-}" ]; then
	printf '%s\n' "${NSD_NODE_TSIG_SECRET}" > "${TSIG_FILE}"
	chmod 600 "${TSIG_FILE}"
elif [ ! -s "${TSIG_FILE}" ]; then
	echo "[entrypoint] Generating persistent TSIG key secret (${TSIG_KEY_NAME})..."
	openssl rand -base64 32 > "${TSIG_FILE}"
	chmod 600 "${TSIG_FILE}"
fi
TSIG_SECRET="$(tr -d '\r\n' < "${TSIG_FILE}")"

# 3. Initialize DNS Cookies secret file on first boot.
if [ ! -s "${COOKIE_FILE}" ]; then
	openssl rand -hex 16 > "${COOKIE_FILE}"
	chmod 600 "${COOKIE_FILE}"
fi

# 4. Auto-detect IPv6 availability to avoid bind errors on IPv4-only Docker bridges.
DO_IP6="$(printf '%s' "${NSD_DO_IP6:-auto}" | tr '[:upper:]' '[:lower:]')"
if [ "$DO_IP6" = "auto" ]; then
	if [ -f /proc/sys/net/ipv6/conf/all/disable_ipv6 ] && \
	   [ "$(cat /proc/sys/net/ipv6/conf/all/disable_ipv6 2>/dev/null || echo 1)" = "0" ] && \
	   [ -s /proc/net/if_inet6 ]; then
		DO_IP6="yes"
	else
		DO_IP6="no"
	fi
fi

# 5. Render managed nsd.conf unless explicitly disabled (NSD_CONF_AUTO=false).
case "$(printf '%s' "${NSD_CONF_AUTO}" | tr '[:upper:]' '[:lower:]')" in
	false|0|no|off)
		echo "[entrypoint] NSD_CONF_AUTO=false; using existing ${NSD_CONF}"
		;;
	*)
		DNSTAP_SECTION=""
		if [ -n "${DNSTAP_LISTEN}" ]; then
			case "${DNSTAP_LISTEN}" in
				/*|unix://*)
					DT_SOCK="${DNSTAP_LISTEN#unix://}"
					DNSTAP_SECTION="dnstap:
	dnstap-enable: yes
	dnstap-socket-path: \"${DT_SOCK}\"
	dnstap-send-identity: yes
	dnstap-send-version: yes
	dnstap-log-auth-query-messages: yes
	dnstap-log-auth-response-messages: yes"
					;;
				*)
					DT_PORT="${DNSTAP_LISTEN##*:}"
					case "$DT_PORT" in
						''|*[!0-9]*) DT_PORT=6000 ;;
					esac
					DNSTAP_SECTION="dnstap:
	dnstap-enable: yes
	dnstap-ip: \"127.0.0.1@${DT_PORT}\"
	dnstap-tls: no
	dnstap-send-identity: yes
	dnstap-send-version: yes
	dnstap-log-auth-query-messages: yes
	dnstap-log-auth-response-messages: yes"
					;;
			esac
		fi

		CATALOG_SECTION=""
		if [ -n "${NSD_DNS_CATALOG_ZONE:-}" ]; then
			CAT_GROUP="${NSD_DNS_CATALOG_GROUP_DEFAULT:-secondary}"
			CATALOG_SECTION="zone:
	name: \"${NSD_DNS_CATALOG_ZONE}\"
	catalog: consumer
	catalog-member-pattern: \"${CAT_GROUP}\"
	allow-notify: 127.0.0.1 ${TSIG_KEY_NAME}
	request-xfr: 127.0.0.1@${PRIMARY_PORT} ${TSIG_KEY_NAME}"
		fi

		EXTRA_INCLUDE=""
		for extra in "${NSD_DIR}"/conf.d/*.conf; do
			if [ -f "$extra" ]; then
				EXTRA_INCLUDE="include: \"${NSD_DIR}/conf.d/*.conf\""
				break
			fi
		done

		IP6_BIND=""
		if [ "$DO_IP6" = "yes" ]; then
			IP6_BIND="	ip-address: ::0"
		fi

		cat > "${NSD_CONF}" <<EOF
# Auto-generated by nsd-dns-panel All-in-One entrypoint.
# Place custom snippets in ${NSD_DIR}/conf.d/*.conf or set NSD_CONF_AUTO=false.

server:
	debug-mode: yes
	server-count: ${NSD_SERVER_COUNT}
	do-ip4: yes
	do-ip6: ${DO_IP6}
	ip-address: 0.0.0.0
${IP6_BIND}
	port: ${NSD_PORT}
	username: nsd
	chroot: ""
	zonesdir: "${NSD_DIR}/zones"
	zonelistfile: "${NSD_DIR}/zone.list"
	xfrdfile: "${NSD_DIR}/xfrd.state"
	xfrdir: "${NSD_DIR}/xfr"
	pidfile: "/run/nsd/nsd.pid"
	verbosity: ${NSD_VERBOSITY}
	identity: "${NSD_IDENTITY}"
	zonefiles-check: yes
	zonefiles-write: 60
	xfrd-reload-timeout: 1
	rrl-ratelimit: ${NSD_RRL_RATELIMIT}
	answer-cookie: yes
	cookie-secret-file: "${COOKIE_FILE}"
	metrics-enable: yes
	metrics-interface: 127.0.0.1
	metrics-port: ${NSD_METRICS_PORT}
	metrics-path: "/metrics"

${DNSTAP_SECTION}

remote-control:
	control-enable: yes
	control-interface: 127.0.0.1
	control-port: ${NSD_CONTROL_PORT}
	server-key-file: "${NSD_CERT_DIR}/nsd_server.key"
	server-cert-file: "${NSD_CERT_DIR}/nsd_server.pem"
	control-key-file: "${NSD_CERT_DIR}/nsd_control.key"
	control-cert-file: "${NSD_CERT_DIR}/nsd_control.pem"

key:
	name: "${TSIG_KEY_NAME}"
	algorithm: ${TSIG_ALGO}
	secret: "${TSIG_SECRET}"

pattern:
	name: "secondary"
	zonefile: "%s.zone"
	zonestats: "%s"
	allow-notify: 127.0.0.1 ${TSIG_KEY_NAME}
	request-xfr: 127.0.0.1@${PRIMARY_PORT} ${TSIG_KEY_NAME}

pattern:
	name: "default"
	include-pattern: "secondary"

pattern:
	name: "primary"
	zonefile: "%s.zone"
	zonestats: "%s"

${CATALOG_SECTION}

${EXTRA_INCLUDE}
EOF
		;;
esac

nsd-checkconf "${NSD_CONF}"
chown -R nsd:nsd "${NSD_DIR}" /run/nsd

# 6. Start embedded NSD and wait until NSDCT1 control interface is ready.
echo "[entrypoint] Starting embedded NSD on port ${NSD_PORT} (control 127.0.0.1:${NSD_CONTROL_PORT}, metrics 127.0.0.1:${NSD_METRICS_PORT})..."
nsd -d -c "${NSD_CONF}" &
NSD_PID=$!

i=0
NSD_READY=0
while [ "$i" -lt 50 ]; do
	if ! kill -0 "$NSD_PID" 2>/dev/null; then
		echo "[entrypoint] ERROR: embedded NSD exited unexpectedly during startup" >&2
		wait "$NSD_PID" || true
		exit 1
	fi
	if nsd-control -c "${NSD_CONF}" status >/dev/null 2>&1; then
		NSD_READY=1
		break
	fi
	i=$((i + 1))
	sleep 0.2
done

if [ "$NSD_READY" -ne 1 ]; then
	echo "[entrypoint] ERROR: timed out waiting for embedded NSD control interface" >&2
	kill -TERM "$NSD_PID" 2>/dev/null || true
	wait "$NSD_PID" 2>/dev/null || true
	exit 1
fi

# 7. Auto-wire panel environment variables to the embedded NSD node unless user overrode them.
export NSD_NODE_ID="${NSD_NODE_ID:-local-nsd}"
export NSD_NODE_NAME="${NSD_NODE_NAME:-local-nsd}"
export NSD_NODE_TRANSPORT="${NSD_NODE_TRANSPORT:-tls}"
export NSD_NODE_CONTROL_ADDR="${NSD_NODE_CONTROL_ADDR:-${NSD_CONTROL_ADDR:-127.0.0.1:${NSD_CONTROL_PORT}}}"
export NSD_NODE_DNS_ADDR="${NSD_NODE_DNS_ADDR:-127.0.0.1:${NSD_PORT}}"
export NSD_NODE_METRICS_URL="${NSD_NODE_METRICS_URL:-http://127.0.0.1:${NSD_METRICS_PORT}/metrics}"
export NSD_NODE_SYNC_MODE="${NSD_NODE_SYNC_MODE:-primary}"
export NSD_NODE_DEFAULT_PATTERN="${NSD_NODE_DEFAULT_PATTERN:-secondary}"
export NSD_NODE_CERT_DIR="${NSD_NODE_CERT_DIR:-${NSD_CERT_DIR}}"
export NSD_NODE_TSIG_KEY_NAME="${NSD_NODE_TSIG_KEY_NAME:-${TSIG_KEY_NAME}}"
export NSD_NODE_TSIG_ALGORITHM="${NSD_NODE_TSIG_ALGORITHM:-${TSIG_ALGO}}"
export NSD_NODE_TSIG_SECRET_FILE="${NSD_NODE_TSIG_SECRET_FILE:-${TSIG_FILE}}"

apply_default_auth

echo "[entrypoint] Starting nsd-dns panel on ${NSD_DNS_ADDR:-0.0.0.0:8092} (auth=${NSD_DNS_AUTH_DRIVER:-auto}, dnstap=${DNSTAP_LISTEN})..."
nsd-dns "$@" &
PANEL_PID=$!

STOPPING=0
shutdown() {
	if [ "$STOPPING" -eq 1 ]; then
		return
	fi
	STOPPING=1
	echo "[entrypoint] Received shutdown signal; stopping nsd-dns and NSD..."
	[ -n "${PANEL_PID:-}" ] && kill -TERM "$PANEL_PID" 2>/dev/null || true
	if [ -n "${NSD_PID:-}" ] && kill -0 "$NSD_PID" 2>/dev/null; then
		nsd-control -c "${NSD_CONF}" write >/dev/null 2>&1 || true
		kill -TERM "$NSD_PID" 2>/dev/null || true
	fi
}
trap shutdown TERM INT

EXIT_CODE=0
while true; do
	if ! kill -0 "$PANEL_PID" 2>/dev/null; then
		wait "$PANEL_PID" || EXIT_CODE=$?
		if [ "$STOPPING" -eq 0 ]; then
			echo "[entrypoint] nsd-dns exited (code=${EXIT_CODE}); stopping NSD..." >&2
			shutdown
		fi
		wait "$NSD_PID" 2>/dev/null || true
		exit "$EXIT_CODE"
	fi
	if ! kill -0 "$NSD_PID" 2>/dev/null; then
		wait "$NSD_PID" || EXIT_CODE=$?
		if [ "$STOPPING" -eq 0 ]; then
			echo "[entrypoint] NSD exited (code=${EXIT_CODE}); stopping nsd-dns..." >&2
			shutdown
		fi
		wait "$PANEL_PID" 2>/dev/null || true
		exit "$EXIT_CODE"
	fi
	sleep 1 &
	SLEEP_PID=$!
	wait "$SLEEP_PID" 2>/dev/null || true
done
