# nsd-dns-panel

[English](./README.md) | **简体中文**

面向 [NSD](https://nlnetlabs.nl/projects/nsd/) 权威 DNS 服务器的 Web 管理面板。在浏览器中即可完成域名解析、DNSSEC、多节点同步与流量查看，无需手动维护 zone 文件或登录服务器执行 `nsd-control`。

## 功能特性

- **域名与解析记录**：支持 19 种 DNS 记录类型（`A`、`AAAA`、`CNAME`、`TXT`、`MX`、`NS`、`SRV`、`CAA`、`PTR`、`HTTPS`、`SVCB`、`TLSA`、`SSHFP`、`NAPTR`、`DS`、`URI`、`CERT`、`LOC`、`SMIMEA`），支持记录校验、SOA 序列号自动递增、批量编辑、BIND 文件导入/导出及在线解析验证。
- **DNSSEC 与 CNAME 扁平化**：一键开启 DNSSEC 签名、轮转密钥并获取 DS 记录；支持根域名（`@`）或全部 CNAME 记录自动扁平化。
- **多节点同步与控制**：自动将变更同步至一台或多台 NSD 服务器（支持 AXFR/IXFR + NOTIFY、Catalog Zone 或 Zonefile 同步），并远程查看节点状态与重载配置。
- **流量监控与版本回滚**：查看查询统计与实时解析日志（支持 NSD 指标与 dnstap），对比历史变更并一键回滚，支持审计日志与变更 Webhook 通知。

## 页面预览

| DNS 记录管理 | 域名列表 |
| --- | --- |
| ![DNS 记录管理](./docs/screenshots/zh/records.png) | ![域名列表](./docs/screenshots/zh/zones.png) |
| **服务器节点** | **流量分析** |
| ![服务器节点](./docs/screenshots/zh/servers.png) | ![流量分析](./docs/screenshots/zh/analytics.png) |

## 快速开始

### 方式一：Docker Compose 一键部署（推荐）

同时启动 NSD 与管理面板，首次启动自动完成证书、密钥与监控配置，开箱即用：

```bash
cp .env.example .env
# 对外访问前请修改 .env 中的 NSD_DNS_AUTH_PASSWORD
# 若宿主机 53 端口已被占用，可将 NSD_DNS_PUBLIC_PORT 改为 5353
docker compose up -d --build
```

启动后访问 `http://localhost:8092`，默认账号密码为 `admin` / `changeme`（健康检查：`/healthz`）。

### 方式二：仅运行面板，连接已有 NSD 服务器

设置 `NSD_EMBEDDED_ENABLED=false` 关闭容器内置 NSD，直接管理已有 NSD 节点：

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

> **提示：** 也可以不填 `NSD_NODE_*`，启动后直接在 Web 界面的 **服务器节点** 页面添加节点；如需预配置多台节点，可使用 `NSD_NODES_JSON`（见 [`.env.example`](./.env.example)）或在 [`config.example.yaml`](./config.example.yaml) 中声明。

### 方式三：直接运行二进制 / 源码构建

从 **Releases** 下载预编译包，或从源码构建（需 Go `1.27+`、Node.js `24+`、pnpm `10+`）：

```bash
make install && make build
./dist/nsd-dns serve --config ./config.example.yaml
```

## 配置说明

支持 **YAML / JSON 配置文件**（`--config` 或 `NSD_DNS_CONFIG`，参考 [`config.example.yaml`](./config.example.yaml)）和 **环境变量**（完整列表见 [`.env.example`](./.env.example)）两种方式。

### 常用环境变量

| 变量 | 默认值 | 说明 |
| --- | --- | --- |
| `NSD_DNS_CONFIG` | — | YAML / JSON 配置文件路径（设置后优先使用配置文件） |
| `NSD_DNS_ADDR` | `127.0.0.1:8092`（Docker 为 `0.0.0.0:8092`） | Web 界面与 API 监听地址 |
| `NSD_DNS_DATA_DIR` | `./data`（Docker 为 `/data`） | 数据与密钥存放目录 |
| `NSD_DNS_AUTH_DRIVER` | `noop`（Docker 为 `basic`） | 鉴权方式：`basic` / `token` / `header` / `noop` |
| `NSD_DNS_AUTH_USERNAME` / `NSD_DNS_AUTH_PASSWORD` | `admin` / —（Docker 为 `changeme`） | `basic` 模式账号密码 |
| `NSD_DNS_API_TOKEN` | — | `token` 模式 Bearer Token |
| `NSD_DNS_SYNC_DRIVER` | `primary` | 同步模式：`primary`（Hidden Primary）或 `zonefile` |
| `NSD_DNS_PRIMARY_LISTEN` | `127.0.0.1:5354`（Docker 为 `0.0.0.0:5354`） | Hidden Primary 的 AXFR/IXFR 监听地址 |
| `NSD_DNS_CATALOG_ZONE` | — | 可选 RFC 9432 Catalog Zone v2 名称（如 `catalog.invalid`） |
| `NSD_DNS_DNSTAP_LISTEN` | —（Docker 为 `127.0.0.1:6000`） | dnstap 日志接收地址（`host:port` 或 Unix Socket 路径） |
| `NSD_EMBEDDED_ENABLED` | `true`（仅 Docker） | 是否在容器内启动内置 NSD |
| `NSD_NODE_*` / `NSD_NODES_JSON` | — | 启动时预注册单台或多台外部 NSD 节点 |

> **安全提示：** 对公网暴露前，请修改默认密码（或改用 `token` / 反向代理 `header` 鉴权）并配合 HTTPS 使用。

## 常用 CLI 命令

```bash
nsd-dns serve [flags]                  # 启动管理面板
nsd-dns validate-config -c config.yaml # 校验配置文件（不启动监听）
nsd-dns ctl <command> [args...]        # 直接向 NSD 发送远程控制命令
nsd-dns sim-nsd [flags]                # 启动本地模拟 NSD 服务（用于测试）
nsd-dns version                        # 查看版本号
```

## 本地开发

```bash
make install   # 安装 Go 与前端依赖
make dev       # 启动前后端热重载开发服务（:8092）
make test      # 运行 Go 测试
make test-web  # 运行前端测试
```
