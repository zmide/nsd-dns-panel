# nsd-dns-panel

[![Go](https://img.shields.io/badge/Go-1.27+-00ADD8?logo=go&logoColor=white)](https://go.dev/)
[![Vue 3](https://img.shields.io/badge/Vue-3.5-4FC08D?logo=vuedotjs&logoColor=white)](https://vuejs.org/)
[![NSD](https://img.shields.io/badge/NSD-4.15.4-2F6F4E)](https://nlnetlabs.nl/projects/nsd/)
[![Docker](https://img.shields.io/badge/Docker-All--in--One-2496ED?logo=docker&logoColor=white)](./Dockerfile)

Cloudflare 风格的 [NSD (NLnet Labs Authoritative DNS)](https://nlnetlabs.nl/projects/nsd/) 权威 DNS 控制平面。单二进制交付，集成了 Vue 3 管理面板、内置 Hidden Primary 同步引擎、原生 NSDCT1 mTLS 远程控制与实时可观测能力。

## 核心特性

- **权威记录与 Zone 管理**：支持 19 种 DNS 记录类型（`A`、`AAAA`、`CNAME`、`TXT`、`MX`、`NS`、`SRV`、`CAA`、`PTR`、`HTTPS`、`SVCB`、`TLSA`、`SSHFP`、`NAPTR`、`DS`、`URI`、`CERT`、`LOC`、`SMIMEA`），具备 RFC 语义校验、自动 SOA 序列号（`YYYYMMDDnn`）、批量操作、BIND Zonefile 预览导入/导出及在线权威解析拨测。
- **CNAME Flattening 与 DNSSEC**：支持根域名（`@`）及全量 CNAME 扁平化自动解析；内置一键式 DNSSEC（`ECDSAP256SHA256` KSK/ZSK 生成、自动签名、密钥轮转与 DS 记录展示）。
- **双模式多节点同步**：
  - **Hidden Primary（默认）**：内置 Go 权威主站，通过 AXFR / RFC 1995 IXFR 增量传输、DNS NOTIFY、TSIG 认证与 RFC 9432 Catalog Zone v2 自动同步多台 NSD 节点。
  - **Zonefile 模式**：原子写入预校验 BIND Zone 文件并触发 `nsd-control` 重载，适合单机或共享存储部署。
- **原生 NSD 集群运维**：纯 Go 实现 NSDCT1 控制协议（mTLS / Unix Socket），提供节点健康探测、Zone 同步状态追踪、运行时控制、TSIG 密钥管理与 DNS Cookie 密钥轮转。
- **实时可观测与审计**：采集 NSD Prometheus `/metrics` 统计与 dnstap（Frame Streams）实时查询日志；内置 Zone 修订历史 Diff 与一键回滚、审计日志及 HMAC-SHA256 签名 Webhook。
- **轻量交付与模块化扩展**：纯 Go SQLite（`CGO_ENABLED=0`）+ 嵌入式 Vue 3 SPA（中英双语、深浅色主题、WebSocket 实时同步状态）；支持 YAML/JSON 配置与可插拔模块，亦可作为 Go 模块嵌入宿主服务。

## 架构概览

```mermaid
flowchart LR
    UI["Web UI (Vue 3 SPA) / API Client"] -->|"/luvia (Luxo RPC + WS)"| Panel["nsd-dns-panel (Go)"]
    Panel --- Store["SQLite / Memory + AES-256-GCM Secrets"]
    Panel -->|"AXFR / IXFR + NOTIFY + TSIG + Catalog v2"| NSD["NSD Node(s)"]
    Panel -->|"NSDCT1 (mTLS / Unix Socket)"| NSD
    NSD -->|"Prometheus /metrics"| Panel
    NSD -->|"dnstap (Frame Streams)"| Panel
    Panel -->|"HMAC-SHA256 Events"| Webhook["Audit / Webhook"]
```

## 快速开始

### 方式一：Docker Compose 一体化部署（推荐）

镜像内置 **NSD 4.15.4 + 控制面板**，首次启动会自动生成 mTLS 证书、持久化 TSIG 密钥、DNS Cookie 密钥并预连本地 NSD（含 Prometheus 指标与 dnstap 采集）。

```bash
cp .env.example .env
# 强烈建议修改 .env 中的 NSD_DNS_AUTH_PASSWORD
# 若宿主机 53 端口已被占用（如 systemd-resolved），可将 NSD_DNS_PUBLIC_PORT 改为 5353
docker compose up -d --build
```

启动后访问 `http://localhost:8092`（默认 Basic Auth：`admin` / `changeme`，健康检查端点：`/healthz`）。

### 方式二：仅运行面板连接外部 NSD 集群

关闭容器内置 NSD，直接通过环境变量（或挂载 `config.yaml`）接入已有的 NSD 节点：

```bash
docker run -d --name nsd-dns-panel \
  -p 8092:8092 -p 5354:5354/tcp -p 5354:5354/udp \
  -v ./data:/data \
  -v /etc/nsd/certs:/etc/nsd/certs:ro \
  -e NSD_EMBEDDED_ENABLED=false \
  -e NSD_DNS_AUTH_DRIVER=basic \
  -e NSD_DNS_AUTH_USERNAME=admin \
  -e NSD_DNS_AUTH_PASSWORD='replace-with-strong-password' \
  -e NSD_NODE_NAME=nsd-edge-1 \
  -e NSD_NODE_CONTROL_ADDR=10.0.0.10:8952 \
  -e NSD_NODE_DNS_ADDR=10.0.0.10:53 \
  -e NSD_NODE_METRICS_URL=http://10.0.0.10:9100/metrics \
  -e NSD_NODE_CERT_DIR=/etc/nsd/certs \
  nsd-dns-panel:local
```

> [!TIP]
> 若使用 `docker compose`，可在 [`.env.example`](./.env.example) / [`docker-compose.yml`](./docker-compose.yml) 中设置 `NSD_EMBEDDED_ENABLED=false` 并取消注释 `NSD_NODE_*` 或 `NSD_NODES_JSON`（支持 JSON 数组声明多节点），或在 YAML 的 `apps.management.nodes` 中声明；启动时会幂等注册并自动探测节点健康状态。

### 方式三：从源码构建单二进制

**环境要求**：Go `1.27+`、Node.js `>= 24`、pnpm `10+`。

```bash
make install
make build                  # 构建含嵌入式 Web UI 的单二进制（dist/nsd-dns）
# make build-headless       # 或仅构建无 UI 的 API 二进制

./dist/nsd-dns serve --config ./config.example.yaml
```

## 配置说明

支持 **配置文件（YAML / JSON）** 与 **环境变量** 两种启动方式：

- **配置文件**：参考 [`config.example.yaml`](./config.example.yaml)，支持 `{env.VAR}` 占位符。启动前可无副作用校验：
  ```bash
  ./dist/nsd-dns validate-config --config ./config.example.yaml
  ```
- **环境变量**：未指定 `--config` / `NSD_DNS_CONFIG` 时，自动按环境变量组装配置，完整列表见 [`.env.example`](./.env.example)。

### 常用环境变量

| 变量 | 默认值 | 说明 |
| --- | --- | --- |
| `NSD_DNS_CONFIG` | — | YAML / JSON 配置文件路径（设置后优先于环境变量模式） |
| `NSD_DNS_ADDR` | `127.0.0.1:8092`（Docker 为 `0.0.0.0:8092`） | Web UI 与 Luxo RPC 监听地址 |
| `NSD_DNS_DATA_DIR` | `./data`（Docker 为 `/data`） | SQLite 数据库与加密密钥目录 |
| `NSD_DNS_AUTH_DRIVER` | `noop`（Docker 为 `basic`） | 鉴权驱动：`noop` / `basic` / `token` / `header` |
| `NSD_DNS_AUTH_USERNAME` / `NSD_DNS_AUTH_PASSWORD` | `admin` / —（Docker 为 `changeme`） | `basic` 模式账号密码 |
| `NSD_DNS_API_TOKEN` | — | `token` 模式 Bearer Token |
| `NSD_DNS_SYNC_DRIVER` | `primary` | 同步驱动：`primary`（Hidden Primary）或 `zonefile` |
| `NSD_DNS_PRIMARY_LISTEN` | `127.0.0.1:5354`（Docker 为 `0.0.0.0:5354`） | Hidden Primary DNS 监听地址（AXFR/IXFR） |
| `NSD_DNS_CATALOG_ZONE` | — | 可选 RFC 9432 Catalog Zone v2 名称（如 `catalog.invalid`） |
| `NSD_DNS_DNSTAP_LISTEN` | —（Docker 为 `127.0.0.1:6000`） | dnstap 采集监听地址（Unix Socket 路径或 `host:port`） |
| `NSD_DNS_FLATTEN_RESOLVERS` | `1.1.1.1:53,8.8.8.8:53` | CNAME Flattening 上游解析器列表（逗号分隔） |
| `NSD_EMBEDDED_ENABLED` | `true`（仅 Docker） | 是否在容器内启动内置 NSD |
| `NSD_NODE_*` / `NSD_NODES_JSON` | — | 声明式预注册单台或多台 NSD 节点（控制地址、证书、TSIG 等） |

> [!IMPORTANT]
> **安全提示**
> - 对外网暴露面板前，请务必修改默认密码（或启用 `token` / 反向代理 `header` 鉴权）并配合 HTTPS 反向代理。
> - 配置文件中若省略 `auth` 块，默认仅允许本机回环访问；`config.example.yaml` 仅适用于本机开发环境。
> - 节点 mTLS 私钥、TSIG 密钥与 DNSSEC 私钥均使用 **AES-256-GCM** 加密存储（`secrets.file` 默认在数据目录生成 `0600` 权限密钥文件，也可通过 `NSD_DNS_SECRET_KEY` 注入）。

## CLI 命令

| 命令 | 说明 |
| --- | --- |
| `nsd-dns serve` | 启动管理面板、Hidden Primary 与 Web UI（支持 `-c` / `--listen` / `--data-dir` / `--primary-listen` / `--dnstap-listen`） |
| `nsd-dns ctl <cmd> [args...]` | 通过 NSDCT1（mTLS 或 Unix Socket）直接向 NSD 发送控制命令 |
| `nsd-dns sim-nsd` | 启动本地 TLS 1.3 NSDCT1 + 权威 DNS 协议模拟器，用于零依赖开发与演示 |
| `nsd-dns validate-config -c <file>` | 校验配置文件结构与模块参数（不启动任何监听端口） |
| `nsd-dns adapt -c <file>` | 将 YAML 配置转换为标准 JSON 配置输出 |
| `nsd-dns list-modules` | 列出所有已注册模块（支持 `--namespace` 过滤） |
| `nsd-dns version` | 打印构建版本号 |

## 本地开发

```bash
# 1. 安装前后端依赖
make install

# 2. 启动热重载开发模式（Air 后端 :8092 + Vite 前端代理）
make dev
```

无需本机安装 NSD，即可用内置模拟器联调完整同步、监控与解析链路：

```bash
go run ./cmd/nsd-dns sim-nsd \
  --control-addr 127.0.0.1:18952 \
  --dns-addr 127.0.0.1:15353 \
  --primary-addr 127.0.0.1:5354 \
  --metrics-addr 127.0.0.1:19100 \
  --cert-dir ./data/sim-certs
```

### API 契约与测试

项目使用 [`origin/dns.luxo`](./origin/dns.luxo) 作为前后端 API 单一事实来源，修改后需重新生成 Go / TypeScript 代码：

```bash
make generate           # 重新生成 service/dns/luxo 与 web/gen/luxo
make check-generated    # 检查生成代码是否与契约同步
make test               # Go 全量测试（含 -race）
make test-web           # 前端 Vitest 单元测试
make lint               # go vet + vue-tsc + oxlint
```

## 模块化扩展与目录结构

项目基于内置模块内核（`pkg/dnskernel`）组装各子系统，可运行 `nsd-dns list-modules` 查看所有已注册模块：

| 命名空间 | 内置实现 | 说明 |
| --- | --- | --- |
| `apps` | `apps.management` | 控制平面核心应用（支持作为 Go 库嵌入宿主服务） |
| `auth` | `auth.noop`, `auth.basic`, `auth.token`, `auth.header` | HTTP 鉴权驱动 |
| `state` | `state.sqlite`, `state.memory` | 状态存储（WAL 模式纯 Go SQLite / 内存） |
| `secrets` | `secrets.file`, `secrets.env`, `secrets.ephemeral` | AES-256-GCM 凭据加密 |
| `sync` | `sync.primary`, `sync.zonefile` | Hidden Primary 与原子写 Zonefile 同步 |
| `hooks` | `hooks.audit`, `hooks.webhook` | 审计日志与签名 Webhook 事件通知 |
| `webui` | `webui.embedded` | 嵌入式静态前端（`-tags embedweb`） |
| 配置适配器 | `yaml` / `yml` | 将 YAML 适配为标准 JSON 配置（`nsd-dns adapt`） |

```text
.
├── cmd/nsd-dns/      # CLI 入口
├── cli/              # serve / ctl / sim-nsd / validate-config 等子命令
├── pkg/              # 核心可复用包（dnskernel、dnszone、nsdctl、metrics、dnstap 等）
├── modules/          # 可插拔模块（management、auth、state、secrets、sync、hooks、webui）
├── origin/           # Luxo API 契约定义（dns.luxo）
├── service/dns/      # 生成的 Luxo 服务端代码与 Resolver 实现
├── web/              # Vue 3 + TypeScript + Vite 前端源码
└── docker/           # All-in-One 容器入口脚本与健康检查
```
