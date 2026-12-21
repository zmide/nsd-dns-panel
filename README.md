# nsd-dns-panel

**English** | [简体中文](./README.zh-CN.md)

A web management panel for [NSD](https://nlnetlabs.nl/projects/nsd/) authoritative DNS servers. Manage zones, records, DNSSEC, and multiple NSD nodes from a browser without hand-editing zone files or running `nsd-control` over SSH.

## Features

- **Zones & Records**: Manage 19 DNS record types (`A`, `AAAA`, `CNAME`, `TXT`, `MX`, `NS`, `SRV`, `CAA`, `PTR`, `HTTPS`, `SVCB`, `TLSA`, `SSHFP`, `NAPTR`, `DS`, `URI`, `CERT`, `LOC`, `SMIMEA`) with syntax checks, automatic SOA serial updates, batch editing, BIND zone import/export, and built-in lookup testing.
- **DNSSEC & CNAME Flattening**: Enable DNSSEC signing, rotate keys, and copy DS records in one click; automatically flatten apex (`@`) or all CNAME records.
- **Multi-Node Sync & Control**: Keep one or more NSD servers in sync automatically (via AXFR/IXFR + NOTIFY, Catalog Zone, or zone files) and check status or reload nodes remotely.
- **Analytics & Rollback**: Monitor query metrics and live query logs (via NSD metrics and dnstap), compare zone revision diffs, roll back changes in one click, and trigger webhooks on updates.

## Screenshots

| DNS Records | Domains |
| --- | --- |
| ![DNS Records](./docs/screenshots/records.png) | ![Domains](./docs/screenshots/zones.png) |
| **DNS Servers** | **Analytics** |
| ![DNS Servers](./docs/screenshots/servers.png) | ![Analytics](./docs/screenshots/analytics.png) |

## Quick Start

### Option 1: Docker Compose (Recommended)

Starts both NSD and the panel together, pre-configured and ready to use on first boot:

```bash
cp .env.example .env
# Change NSD_DNS_AUTH_PASSWORD in .env before exposing to a network.
# If port 53 is already occupied on your host, set NSD_DNS_PUBLIC_PORT=5353.
docker compose up -d --build
```

Open `http://localhost:8092` and sign in with `admin` / `changeme` (or the password you set in `.env`). Health check: `/healthz`.

### Option 2: Connect to Existing NSD Server(s)

Set `NSD_EMBEDDED_ENABLED=false` to disable the bundled NSD and manage your existing NSD server(s):

```bash
docker run -d --name nsd-dns-panel \
  -p 8092:8092 -p 5354:5354/tcp -p 5354:5354/udp \
  -v ./data:/data \
  -v /etc/nsd/certs:/etc/nsd/certs:ro \
  -e NSD_EMBEDDED_ENABLED=false \
  -e NSD_DNS_AUTH_USERNAME=admin \
  -e NSD_DNS_AUTH_PASSWORD='change-this-password' \
  -e NSD_NODE_NAME=nsd-edge-1 \
  -e NSD_NODE_CONTROL_ADDR=10.0.0.10:8952 \
  -e NSD_NODE_DNS_ADDR=10.0.0.10:53 \
  -e NSD_NODE_CERT_DIR=/etc/nsd/certs \
  nsd-dns-panel:local
```

> **Tip:** You can also omit `NSD_NODE_*` and add NSD servers directly from the **DNS Servers** page in the Web UI, or pre-register multiple servers via `NSD_NODES_JSON` (see [`.env.example`](./.env.example)) or [`config.example.yaml`](./config.example.yaml).

### Option 3: Binary / From Source

Download a pre-built release archive from **Releases**, or build from source (requires Go `1.27+`, Node.js `24+`, pnpm `10+`):

```bash
make install && make build
./dist/nsd-dns serve --config ./config.example.yaml
```

## Configuration

Configure the panel using either a **YAML / JSON file** (`--config` or `NSD_DNS_CONFIG`, see [`config.example.yaml`](./config.example.yaml)) or **environment variables** (see [`.env.example`](./.env.example)).

### Common Environment Variables

| Variable | Default | Description |
| --- | --- | --- |
| `NSD_DNS_CONFIG` | — | Path to a YAML/JSON config file (overrides env-based setup) |
| `NSD_DNS_ADDR` | `127.0.0.1:8092` (`0.0.0.0:8092` in Docker) | Web UI and API listen address |
| `NSD_DNS_DATA_DIR` | `./data` (`/data` in Docker) | Data directory for panel state and keys |
| `NSD_DNS_AUTH_DRIVER` | `noop` (`basic` in Docker) | Auth mode: `basic`, `token`, `header`, or `noop` |
| `NSD_DNS_AUTH_USERNAME` / `NSD_DNS_AUTH_PASSWORD` | `admin` / — (`changeme` in Docker) | Credentials for `basic` auth |
| `NSD_DNS_API_TOKEN` | — | Bearer token for `token` auth |
| `NSD_DNS_SYNC_DRIVER` | `primary` | Zone sync mode: `primary` (Hidden Primary) or `zonefile` |
| `NSD_DNS_PRIMARY_LISTEN` | `127.0.0.1:5354` (`0.0.0.0:5354` in Docker) | Hidden Primary AXFR/IXFR listen address |
| `NSD_DNS_CATALOG_ZONE` | — | Optional RFC 9432 Catalog Zone v2 name (e.g. `catalog.invalid`) |
| `NSD_DNS_DNSTAP_LISTEN` | — (`127.0.0.1:6000` in Docker) | dnstap receiver address (`host:port` or Unix socket path) |
| `NSD_EMBEDDED_ENABLED` | `true` (Docker only) | Run the bundled NSD inside the container |
| `NSD_NODE_*` / `NSD_NODES_JSON` | — | Pre-register external NSD server(s) on startup |

> **Security:** Before exposing the panel publicly, change the default password (or switch to `token` / reverse-proxy `header` auth) and serve it behind HTTPS.

## CLI

```bash
nsd-dns serve [flags]                  # Start the panel
nsd-dns validate-config -c config.yaml # Validate a config file without starting listeners
nsd-dns ctl <command> [args...]        # Send remote-control commands directly to NSD
nsd-dns sim-nsd [flags]                # Start a local mock NSD server for testing
nsd-dns version                        # Print version
```

## Development

```bash
make install   # Install Go and frontend dependencies
make dev       # Run backend and frontend with hot reload on :8092
make test      # Run Go tests
make test-web  # Run frontend tests
```
