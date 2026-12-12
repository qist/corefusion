# CoreFusion 操作使用手册

> 语言： 简体中文 · [English](USER-GUIDE.en.md) · [繁體中文](USER-GUIDE.zh-TW.md) · [Русский](USER-GUIDE.ru.md) · [日本語](USER-GUIDE.ja.md) · [한국어](USER-GUIDE.ko.md) · [Deutsch](USER-GUIDE.de.md) · [Français](USER-GUIDE.fr.md) · [Español](USER-GUIDE.es.md) · [Português](USER-GUIDE.pt.md) · [Türkçe](USER-GUIDE.tr.md) · [Bahasa Indonesia](USER-GUIDE.id.md) · [ไทย](USER-GUIDE.th.md) · [Tiếng Việt](USER-GUIDE.vi.md) · [العربية](USER-GUIDE.ar.md) · [فارسی](USER-GUIDE.fa.md)

> 本手册面向 CoreFusion 使用者，涵盖从安装部署到日常运维的完整操作流程。

---

## 目录

1. [系统概述](#1-系统概述)
2. [安装部署](#2-安装部署)
3. [初始配置](#3-初始配置)
4. [仪表盘](#4-仪表盘)
5. [节点管理](#5-节点管理)
6. [协议中心](#6-协议中心)
7. [代理管理](#7-代理管理)
8. [分流资源](#8-分流资源)
9. [订阅中心](#9-订阅中心)
10. [客户管理](#10-客户管理)
11. [套餐管理](#11-套餐管理)
12. [充值管理](#12-充值管理)
13. [工单管理](#13-工单管理)
14. [证书管理](#14-证书管理)
15. [流量配额](#15-流量配额)
16. [链式代理](#16-链式代理)
17. [在线用户](#17-在线用户)
18. [用户管理](#18-用户管理)
19. [门户站点](#19-门户站点)
20. [系统设置](#20-系统设置)
21. [运行控制台](#21-运行控制台)
22. [数据库监控](#22-数据库监控)
23. [审计日志](#23-审计日志)
24. [日志管理](#24-日志管理)
25. [运营扩展](#25-运营扩展)
26. [常见问题](#26-常见问题)

---

## 1. 系统概述

CoreFusion 是一款多协议代理管理面板，支持 VLESS、VMess、Trojan、Shadowsocks、Hysteria2、TUIC 等多种协议，提供节点管理、订阅分发、客户管理、计费充值、证书管理、链式代理等完整功能。

### 1.1 核心功能

| 功能模块 | 说明 |
|---------|------|
| 多协议支持 | VLESS、VMess、Trojan、Shadowsocks、Hysteria2、TUIC、WireGuard 等 |
| 多核心支持 | Xray-core、sing-box 两个核心进程（Hysteria2/TUIC 等 QUIC 协议由 sing-box 承载） |
| 多节点管理 | 支持独立、镜像、主备、链式入口、链式出口五种节点类型 |
| 订阅分发 | 支持多格式订阅链接、订阅端点、订阅格式管理 |
| 计费系统 | 套餐模板、充值卡、余额管理、订单管理、代理员佣金 |
| 证书管理 | Let's Encrypt 自动签发、DNS-01/HTTP-01 验证、证书分发 |
| 链式代理 | 多出口负载均衡、外部节点注册、链式路由 |
| 流量配额 | 节点级月流量监控、自动暂停、重置日志 |
| 门户系统 | 可视化门户编辑器、多语言、自定义模板 |
| 通知系统 | 邮件、Telegram 通知，支持模板和群发 |

### 1.2 技术架构

- **后端**：Go 语言，gRPC 通信
- **前端**：Vue 3 + Element Plus
- **数据库**：SQLite（默认）/ MySQL / PostgreSQL
- **代理**：Caddy / Nginx 反向代理
- **面板端口**：由初始化向导指定（默认随机空闲端口，可填 8080）
- **Agent gRPC 端口**：默认 18443

---

## 2. 安装部署

### 2.1 支持的环境

| 项目 | 支持范围 |
|------|----------|
| 发行版 | Debian / Ubuntu、RHEL / CentOS / Rocky / AlmaLinux / Fedora、Alpine、Arch、openSUSE |
| CPU 架构 | 官方二进制：`amd64`、`arm64`；源码编译另支持 `armv7`、`armv6`、`386`、`ppc64le`、`s390x`、`riscv64`、`loong64` |
| 服务管理 | systemd（推荐）；容器等无 systemd 环境自动回落 `nohup` |
| 内存 / 磁盘 | ≥ 1 GB / ≥ 10 GB（数据库、证书、日志与核心二进制都放在数据目录） |
| 面板端口 | 由初始化向导指定（默认随机空闲端口，可填 `8080` 等）；初始化向导自身使用 18000–18999 的随机端口 |
| Agent gRPC | 默认 `18443` |

面板与 Agent 的**运行时外部命令**由安装脚本自动补齐（`scripts/install.sh` 与面板生成的
Agent 安装脚本都会做，`--no-deps` / `CF_SKIP_DEPS=1` 可跳过）：

| 用途 | 依赖 |
|------|------|
| 防火墙 / 限速 / 并发标记 | `nftables`（`nft`） |
| 限速队列、网卡与连接查看 | `iproute2`（`tc` / `ip` / `ss`） |
| 无 nft 时回退 | `iptables`（EL8+ 为 `iptables-nft`，EL7 为 `iptables`） |
| 并发连接统计 | `conntrack-tools`（`conntrack`） |
| 加载 `nf_conntrack` / `ifb` | `kmod`（`modprobe` / `lsmod`） |
| 进程检测与清理 | `procps`（`pgrep` / `pkill`） |
| 端口占用检测 / DH 参数 | `lsof` / `openssl` |
| 代理用户创建 | `shadow-utils`（Debian `passwd`，Alpine/Arch `shadow`） |
| 下载与解包 | `curl` / `ca-certificates` / `tar` / `gzip` / `xz` |

> 缺失 `nft` / `tc` 只影响限速与防火墙能力，不影响面板启动。
> 安装前可先用 `--cpu-info` 查看当前环境识别结果与依赖缺口。

### 2.2 一键在线安装（推荐）

```bash
curl -fsSL https://raw.githubusercontent.com/qist/corefusion/main/scripts/install.sh -o install.sh
sudo bash install.sh
```

也可以直接管道执行（无交互、无额外参数）：

```bash
curl -fsSL https://raw.githubusercontent.com/qist/corefusion/main/scripts/install.sh | sudo bash
```

脚本依次完成：

1. 识别发行版、CPU 架构与 libc，安装基础包与运行时依赖；
2. 从 GitHub Release 下载 `corefusion-linux-<arch>`，并用同名 `.sha256` 校验；
3. 安装到 `/opt/corefusion`，创建 `data/{sqlite,certs,logs,runtime}`；
4. 不写数据库配置，只预置 `SAFE_PATHS=data` 的占位 `.env`，保证首次启动进入初始化向导（完整 `.env` 由向导生成）；
5. 写入 systemd 服务并启动（无 systemd 时用 `nohup` 后台运行）；
6. 等待就绪并打印初始化地址、令牌与各目录位置。

安装完成后输出类似：

```text
==================================================================
 CoreFusion 安装完成
------------------------------------------------------------------
 安装目录 : /opt/corefusion
 数据目录 : /opt/corefusion/data
 二进制   : /opt/corefusion/corefusion
 日志     : journalctl -u corefusion -f
------------------------------------------------------------------
 初始化向导 : http://<服务器IP>:<随机端口>/init?init_token=<令牌>
 初始化令牌 : <令牌>
 有效期     : 2 小时（见启动日志）
 提示       : 令牌只显示一次；完成后向导端口关闭并自动切换到正式面板。
==================================================================
```

如果面板只监听 `127.0.0.1`（例如已配置反向代理），脚本会改为提示 SSH 隧道命令，而不是给一个访问不到的地址。

> 令牌丢失可重新查看启动日志：`journalctl -u corefusion -n 50 --no-pager`
> （无 systemd 时为 `tail -n 50 /opt/corefusion/data/logs/panel.log`）。

### 2.2.1 多语言输出

安装脚本内置简体中文、English、فارسی、Русский 四种界面语言，默认按系统 `LANG` 自动选择；也可显式指定：

```bash
# 指定英文
sudo bash install.sh --lang en

# 指定波斯语（环境变量方式）
sudo CF_LANG=fa bash install.sh

# 管道安装时传参
curl -fsSL https://raw.githubusercontent.com/qist/corefusion/main/scripts/install.sh | sudo bash -s -- --lang ru
```

支持 `zh` / `en` / `fa` / `ru`，也接受 `--lang=ru`。显式传入不支持的语言会报错并列出可选值。

### 2.3 指定版本 / 国内加速 / 离线安装

```bash
# 指定版本
sudo bash install.sh --version v0.17.1

# GitHub 下载加速（作为 URL 前缀）
sudo bash install.sh --mirror https://ghproxy.net --version latest

# 使用本地二进制（离线 / 内网 / 已交叉编译）
sudo bash install.sh --local ./dist/corefusion-linux-arm64

# 明确指定目标架构
sudo bash install.sh --arch arm64 --local ./corefusion-linux-arm64
```

> 不指定 `--version` 时取 GitHub Release 列表中最新的一条。本项目发布多为 pre-release，
> 因此脚本不会使用 `/releases/latest` 接口。
>
> 官方 Release 只提供 `amd64` / `arm64`；其他架构请用源码模式，或自行交叉编译后配合 `--local`。

### 2.4 源码编译安装

```bash
sudo bash install.sh --source --version v0.17.1
```

`--source` 会克隆源码（脚本位于源码目录内时直接使用现有源码）并执行 `make panel`。
依赖版本按系统环境自动选择：

| 依赖 | 选择策略 |
|------|----------|
| Go | 读取 `go.mod` 的 `toolchain` / `go` 指令（当前要求 **Go 1.27+**）；系统版本不足时下载对应工具链到 `<安装目录>/.toolchain` |
| Node | 默认 **Node 22 LTS**（Vite 构建要求 ≥ 18）；系统版本不足时下载官方构建 |
| Node（glibc < 2.28） | 自动改用 `unofficial-builds` 的 `glibc-217` 构建（如 CentOS 7） |
| Node（Alpine / musl） | 使用发行版 `nodejs` / `npm` |

可覆盖的变量：

```bash
# 指定 Go / Node 版本
sudo CF_GO_VERSION=1.27.5 CF_NODE_MAJOR=22 bash install.sh --source

# Go 工具链镜像（默认 https://go.dev/dl）
sudo CF_GO_MIRROR=https://golang.google.cn/dl bash install.sh --source
```

手动编译（开发 / 调试）：

```bash
git clone https://github.com/qist/corefusion.git
cd corefusion

# 前端 + 本机架构面板；前端通过 go:embed 打进二进制
make panel

# 交叉编译
make panel-linux-amd64
make panel-linux-arm64
```

> `go build ./...` 不会产出可执行文件。面板二进制必须用
> `go build -o corefusion ./cmd/corefusion/` 或 `make panel`。

### 2.5 安装参数速查

| 参数 | 说明 |
|------|------|
| `-d, --dir <PATH>` | 安装目录，默认 `/opt/corefusion` |
| `-v, --version <TAG>` | 面板版本，如 `v0.17.1`，默认 `latest` |
| `--binary` | 使用 GitHub Release 二进制（默认） |
| `--source` | 源码编译安装，自动准备匹配的 Go / Node |
| `--local <FILE>` | 使用本地二进制文件（离线安装） |
| `--arch <ARCH>` | 指定 CPU 架构：`amd64` / `arm64` / `armv7` / `armv6` / `386` / `ppc64le` / `s390x` / `riscv64` / `loong64` |
| `--mirror <URL>` | GitHub 下载加速前缀，如 `https://ghproxy.net` |
| `--repo <URL>` | 源码仓库地址，默认 `https://github.com/qist/corefusion.git` |
| `--ref <REF>` | 源码分支 / 标签，默认取 `--version`，否则 `main` |
| `--no-deps` | 跳过系统依赖安装（离线或已预装环境） |
| `--no-start` | 只安装并写入服务文件，不启动 |
| `--cpu-info` | 只输出环境识别与依赖缺口，不执行安装 |
| `--lang <LANG>` | 输出语言：`zh` / `en` / `fa` / `ru`（默认跟随系统 `LANG`） |
| `--uninstall` | 停止服务并删除程序（保留数据与 `.env`） |
| `--purge` | 与 `--uninstall` 连用，同时删除数据目录与 `.env` |

> 官方 Release 只提供 `amd64` / `arm64` 二进制；其它架构必须配合 `--source` 编译，否则下载会 404。

相关环境变量：

| 变量 | 作用 |
|------|------|
| `CF_GO_VERSION` | 覆盖源码模式要求的 Go 版本 |
| `CF_NODE_MAJOR` | 覆盖源码模式的 Node 主版本（默认 22） |
| `CF_GO_MIRROR` | Go 工具链下载镜像 |
| `CF_SKIP_DEPS` | Agent 安装脚本中设为 `1` 可跳过依赖安装 |
| `CF_LANG` | 覆盖安装脚本输出语言（等同 `--lang`） |

### 2.6 安装目录结构

```text
/opt/corefusion/
├── corefusion                 # 面板二进制
├── corefusion.bak             # 升级前的上一版（存在时）
├── .env                       # 环境配置（0600，初始化向导生成）
├── .env.secret                # 加密密钥文件（0600，首次启动生成）
├── .toolchain/                # 源码模式下载的 Go / Node（仅源码安装）
└── data/                      # 数据目录（SAFE_PATHS）
    ├── sqlite/app.db          # 默认 SQLite 数据库
    ├── certs/                 # 证书与私钥
    ├── logs/                  # 无 systemd 时的运行日志
    ├── runtime/               # 核心运行配置与状态
    ├── binaries/              # 下载的 xray / sing-box 等核心
    └── proxy/                 # 代理（Caddy/Nginx）站点与配置
```

> 安装脚本只创建 `sqlite/`、`certs/`、`logs/`、`runtime/`；`binaries/`、`proxy/`、`rules/` 等
> 在面板启动或安装核心后自动创建。
> 数据目录位置由 `.env` 的 `SAFE_PATHS` 决定，可以是绝对路径。更换安装目录不会自动搬迁数据。

### 2.7 服务管理

systemd（大多数发行版）：

```bash
systemctl status corefusion --no-pager
systemctl restart corefusion
systemctl stop corefusion
journalctl -u corefusion -f          # 实时日志
journalctl -u corefusion -n 100      # 最近 100 行
```

无 systemd（容器等）：

```bash
cd /opt/corefusion && ./corefusion            # 前台运行（调试）
cd /opt/corefusion && setsid nohup ./corefusion >> data/logs/panel.log 2>&1 &
tail -f data/logs/panel.log
```

> 无 systemd 时进程不会开机自启，服务器重启后需要重新拉起（或重跑安装脚本）。

### 2.8 升级与卸载

升级（保留数据与配置）：

```bash
sudo bash install.sh --version <新版本>
```

脚本会停止旧服务、备份为 `corefusion.bak`、替换二进制并重启；已有 `.env` 与 `data/` 不会被动。

卸载：

```bash
# 只删程序，保留数据与 .env
sudo bash install.sh --uninstall

# 连数据目录与 .env 一起删除（不可恢复）
sudo bash install.sh --uninstall --purge
```

#### 面板在线升级（推荐）

「系统设置 → 面板更新」（仅超级管理员可见）：

1. 顶部显示**当前版本**与**最新版本**；
2. 在版本下拉框选择目标版本（标 `pre` 的是预发布版，例如 `v0.13.0-rc.1`；
   当前架构没有二进制的版本会置灰并提示「无资产」）；
3. 点「更新」：面板自行下载 → 校验 SHA-256 → 替换二进制 → 重启；
   页面会短暂断开，约 10~30 秒后刷新即可；
4. 下方「历史」列出每次升级/回滚的状态与错误信息；
5. 「回滚」可回到上一次升级前自动备份的版本（按钮旁会提示备份版本与时间）。

注意事项：

- 面板本地没有对应架构的二进制时会从 GitHub Releases 下载；纯内网环境请改用
  `install.sh --version <版本>` 离线升级；
- 只替换程序，`data/`、`.env`、数据库不会改动，但升级前仍建议在
  「系统设置 → 备份还原」做一次备份；
- **从 v0.14.4 起订阅凭证加密落库**：首次启动会把订阅 token、短链 code、轮换历史
  和上游订阅 URL 加密，并新建短链撤销表；升级前务必备份数据库，回滚时必须连同
  升级前的数据库备份一起恢复，旧版本直接读新库会让订阅全部 404；
- 预发布版本（tag 带 `-rc`）用于灰度验证，建议先在单台面板观察再全量。

### 2.9 环境配置（.env）

完整的 `.env` 由**初始化向导在保存配置时生成**（数据库 DSN、数据目录、密钥、端口、域名等）。

安装脚本只在全新安装时预置一行占位，避免面板把已经存在的 `data/` 误判为“已初始化”而跳过向导：

```env
SAFE_PATHS=data
```

> 已有完整配置（`.env` 中含 `CF_DB_DSN`）时，安装 / 升级脚本不会覆盖，也不会再进入初始化向导。
> 之后手工编辑 `.env` 同样生效，改完重启面板即可。

#### 数据目录

```env
SAFE_PATHS=data                       # 相对安装目录
# SAFE_PATHS=/srv/corefusion-data     # 或绝对路径
```

#### 数据库配置

`CF_DB_DSN` 根据前缀自动识别数据库类型：

| 前缀 | 数据库 |
|------|--------|
| 不设置或裸路径 | SQLite（默认） |
| `sqlite://` | SQLite（显式） |
| `mysql://` | MySQL |
| `postgres://` / `postgresql://` | PostgreSQL |

`CF_DB_TYPE` 可选，用于覆盖自动检测（`sqlite` / `mysql` / `postgres`）。

> **密码加密存储**：通过面板写入（初始化向导 / 数据库切换）的 MySQL/PostgreSQL
> DSN 含数据库口令，会以 `enc:...` 形式（AES-256-GCM，密钥为 `CF_SECRET_ENCRYPTION_KEY`）
> 加密存进 `.env`；读取时自动解密，手工写明文 DSN 同样兼容。

**SQLite（默认）**

```env
# 裸路径（自动识别为 SQLite）
CF_DB_DSN=data/sqlite/app.db

# 或显式 sqlite:// 前缀
CF_DB_DSN=sqlite:///opt/corefusion/data/sqlite/app.db
```

**MySQL**

```env
# 格式：mysql://user:password@tcp(host:port)/dbname?params
CF_DB_DSN=mysql://corefusion:password@tcp(127.0.0.1:3306)/corefusion?charset=utf8mb4&parseTime=True&loc=Local
```

**PostgreSQL**

```env
# 格式：postgres://user:password@host:port/dbname?params
CF_DB_DSN=postgres://corefusion:password@127.0.0.1:5432/corefusion?sslmode=disable
```

#### 连接池（可选，MySQL/PostgreSQL）

```env
CF_DB_MAX_OPEN_CONNS=100
CF_DB_MAX_IDLE_CONNS=10
```

#### 其他常用项

| 变量 | 说明 |
|------|------|
| `JWT_SECRET` | 登录令牌签名密钥；缺失时首次启动自动生成 |
| `CF_SECRET_ENCRYPTION_KEY` | 敏感配置与订阅凭证加密密钥（AES-256-GCM）；缺失时自动生成 |
| `CF_INITIAL_ADMIN_PASSWORD` | 首次初始化时的管理员口令（可不设，默认随机生成并只打印一次） |
| `CF_NETWORK_TRAFFIC_ACCOUNTING` | 设为 `0` 关闭基于 iptables 的流量统计（默认开启） |
| `CF_NETWORK_TRAFFIC_TABLE` | 流量统计使用的 iptables 表名，默认 `corefusion` |

> **加密密钥存放在 `.env.secret`**：首次启动会把 `CF_SECRET_ENCRYPTION_KEY` 写入与 `.env` 同目录的 `.env.secret`（0600），不再写进 `.env`；`.env` 里的旧密钥会自动迁移过去。备份/迁移部署时务必单独保存该文件，丢失后所有 `enc:` 密文都无法解密。
>
> v0.14.4 起，`subscriptions.token`、短链 code 与轮换历史、`external_node_sources.source_url` 也使用这把密钥：token/URL 用随机或确定性 AES-256-GCM 密文回显，短链查询走 HMAC-SHA256 指纹；密钥丢失后这些凭证同样无法解密或匹配。

> 可信反向代理地址（用于取真实客户端 IP）不再通过环境变量配置，而是在
> 「系统设置 → 网络」中以 `panel.trusted_proxies` 保存。

> `.env` 与 `.env.secret` 都含敏感信息，面板启动时会自动把权限收紧到 `0600`。不要提交到版本库。

### 2.10 使用 Docker（可选，需自行构建镜像）

仓库**未内置** Dockerfile，如需容器化请自行编写镜像。参考运行参数：

```bash
docker run -d \
  --name corefusion \
  -p 8080:8080 \
  -p 18443:18443 \
  -v /opt/corefusion/data:/app/data \
  -v /opt/corefusion/.env:/app/.env \
  <your-image>
```

> 容器内通常没有 systemd 与 `nft` 权限，限速 / 防火墙相关功能不可用；
> 工作目录需与 `SAFE_PATHS` 的相对路径基准一致。

### 2.11 安装后自检

```bash
# 环境与依赖
sudo bash install.sh --cpu-info

# 服务状态
systemctl is-active corefusion

# 启动日志（含初始化地址与令牌）
journalctl -u corefusion -n 50 --no-pager

# 监听端口
ss -lntp | grep corefusion
```

---

## 3. 初始配置

首次启动时，若 `.env` 中没有有效的 `CF_DB_DSN`，面板**不会**直接提供管理界面，而是进入
**初始化向导**：只用 18000–18999 的随机端口和一次性令牌提供服务，配置保存后自动重启为正式面板。

### 3.1 打开初始化向导

1. 从安装脚本输出中复制「初始化向导」地址；
2. 或在服务器上查看日志：

```bash
journalctl -u corefusion -n 50 --no-pager | grep -A2 '初始化向导'
```

```text
CoreFusion 首次启动 - 初始化向导
  访问地址: http://<IP>:<端口>/init?init_token=<令牌>
  初始化令牌: <令牌>
  有效期: 2h0m0s
```

3. 浏览器打开该地址（含 `init_token`），令牌无需手工输入。

> 向导会话默认 **2 小时**过期。过期或面板重启后需重新获取；令牌不要分享给他人。
> 初始化完成后该端口关闭，仅正式面板端口对外服务。

### 3.2 向导步骤

向导共 8 步，可随时「上一步」修改，全部完成后才落库：

| 步骤 | 内容 |
|------|------|
| 1. 数据库 | SQLite / MySQL / PostgreSQL |
| 2. 数据目录 | 写入 `.env` 的 `SAFE_PATHS` |
| 3. 加密密钥 | `JWT_SECRET` 与 `CF_SECRET_ENCRYPTION_KEY` |
| 4. 核心安装 | 选择要安装的代理核心 |
| 5. 代理 | 不使用 / Nginx / Caddy |
| 6. 站点与域名 | 端口、访问路径、管理员账号、货币、时区、域名 |
| 7. HTTPS 证书 | 不启用 / 上传证书 / ACME 自动申请 |
| 8. 配置清单 | 复核、下载 `.env`、保存并重启 |

#### 步骤 1：数据库

- **SQLite（本地文件，推荐）**：文件路径留空即使用「数据目录/sqlite/app.db」。
- **MySQL / PostgreSQL**：填写主机、端口、用户名、密码、库名；PostgreSQL 可选 `disable` / `require` / `verify-full`。
- 点「测试连接」可先验证；保存下一步时也会测试。库不存在会自动尝试创建（账号无 `CREATE` 权限时请先手工建库）。
- 数据库连接串（含密码）会加密写入 `.env`。

#### 步骤 2：数据目录

存放数据库、证书、日志、核心二进制等，即 `.env` 的 `SAFE_PATHS`。默认 `data`（相对安装目录），
也可以填绝对路径。**创建后不要随意改动**，否则会找不到已有数据库与证书。

#### 步骤 3：加密密钥

- `JWT_SECRET`：登录令牌签名密钥。
- `CF_SECRET_ENCRYPTION_KEY`：敏感配置（数据库口令、证书 DNS 凭据、充值卡等）以及订阅 token / 短链 code / 轮换历史 / 上游订阅 URL 的加密密钥。
- 两者默认随机生成，可用「随机生成」重新取值。**更换 `CF_SECRET_ENCRYPTION_KEY` 会导致已加密数据无法解密**，务必备份。

#### 步骤 4：核心安装

勾选需要安装的代理核心：

- **Xray**：VLESS / VMess / Trojan / Shadowsocks 等；
- **sing-box**：Hysteria2 / TUIC 等 QUIC 协议由其承载。

保存并重启后由面板自动下载安装，可在「协议中心」查看版本与运行状态。也可以稍后再装。

#### 步骤 5：代理

- **不使用**：面板直接对外提供服务（需要自己处理 TLS）。
- **Nginx / Caddy**：由面板管理反向代理与证书托管，二者选一。

选择代理后，面板通常只监听 `127.0.0.1`，由代理对外服务。

#### 步骤 6：站点与域名

| 字段 | 说明 |
|------|------|
| 监听地址 | 自动推导：走代理 → `127.0.0.1`；不走代理且配置了证书 → `0.0.0.0`；其余 → `127.0.0.1` |
| 管理面板端口 | 默认随机分配空闲端口，可改（如 8080） |
| 订阅服务端口 | 可选，`0` 表示与主面板共用端口 |
| 门户站点端口 | 可选，`0` 表示与主面板共用端口 |
| 访问路径 | 管理面板前端路径，默认 `/`；API 固定为 `/api/v1` |
| 管理员用户名 / 密码 | 默认随机生成；**口令只在配置清单显示一次**，务必保存 |
| 访问方式 | 「域名」或「IP」 |
| 默认货币 / 时区 | 充值卡与余额的默认货币；面板时间与代理日志时区（如 `Asia/Shanghai`） |
| 一键添加到反向代理 | 选了代理且填了域名时，可把面板 / 订阅 / 门户域名一起反代 |

填了域名会写入对应配置（回调域名、订阅端点、分享域名）。

#### 步骤 7：HTTPS 证书

| 证书来源 | 说明 |
|----------|------|
| 暂不启用 HTTPS | 面板/门户/订阅以 HTTP 提供服务（不安全）；反向代理场景可稍后在代理侧补证书 |
| 上传自定义证书 | 粘贴证书 PEM 与私钥 PEM（仅域名访问方式） |
| ACME 自动申请 | 提交这一步即完成签发，支持域名与 IP 证书 |

ACME 选项：

- **CA 服务商**：Let's Encrypt、Let's Encrypt (Staging)、ZeroSSL、Google Public CA；
- **证书目标**：「配置域名」或「使用 IP」（仅 Let's Encrypt 支持 IP 证书）；
- **验证方式**：`HTTP-01`（需本机 80 端口）或 `DNS-01`（支持泛域名、无需 80 端口，需选择 DNS 服务商并填凭据）；
- **密钥类型 / 长度**：ECC 256/384 或 RSA 2048/3072/4096；
- **Google Public CA**：需要 EAB，可手工填 Key ID / HMAC，或用 GCP 服务账号自动申请。

> IP 证书会自动检测本机公网 IPv4/IPv6。若面板位于代理后面，签发 IP 证书时应注意取的是本机地址，
> 而不是代理出口地址。域名证书也可以在完成初始化后到「证书管理」中申请。

#### 步骤 8：配置清单

展示数据库、数据目录、核心、代理、端口、管理员账号、域名与 `.env` 键值（敏感项脱敏），并提供：

- **下载 .env**：保存一份配置副本；
- **访问地址**：面板 / 订阅 / 门户的最终 URL，HTTP 会标记「不安全」。

点「保存并重启」后写入数据库与 `.env`，面板自动重启切换到正式服务。

### 3.3 初始化完成

- 服务自动重启，启动日志会打印正式监听地址；
- 用配置清单中的管理员账号 + 访问地址 + 访问路径登录；
- 若口令丢失，可用 `./corefusion admin reset-password` 离线重置。

### 3.4 CLI 非交互初始化

适合自动化部署 / 无浏览器环境，直接落库并标记完成：

```bash
cd /opt/corefusion
./corefusion init \
  --db-type sqlite \
  --data-dir /opt/corefusion/data \
  --admin-username admin \
  --admin-password '改成强口令' \
  --listen-port 8080 \
  --proxy-type caddy \
  --cores xray,singbox \
  --panel-domain panel.example.com \
  --tls-mode acme --tls-domain panel.example.com --tls-email you@example.com
```

常用参数：

| 参数 | 说明 |
|------|------|
| `--db-type` / `--db-host` / `--db-port` / `--db-user` / `--db-password` / `--db-name` | 数据库配置 |
| `--data-dir` | 数据目录，默认取 `SAFE_PATHS` 或 `./data` |
| `--listen-port` / `--subscription-port` / `--portal-port` / `--web-path` | 端口与访问路径（默认随机空闲端口） |
| `--admin-username` / `--admin-password` | 管理员账号（口令留空则随机生成并只打印一次） |
| `--proxy-type` | `none` / `nginx` / `caddy` |
| `--cores` | 要安装的核心，逗号分隔：`xray,singbox` |
| `--panel-domain` / `--subscription-domain` / `--portal-domain` | 域名（会写入配置并加入反向代理） |
| `--tls-mode` | `none` / `self_signed` / `acme` |
| `--tls-domain` / `--tls-email` / `--tls-challenge` / `--tls-key-type` / `--tls-key-bits` | 证书参数（`--tls-challenge` 默认 `http-01`；用 `dns-01` 时需配合 `--tls-dns-channel` 或 `--tls-dns-provider`） |
| `--tls-ip-cert` | 为自动检测到的公网 IP 签发证书（仅 Let's Encrypt） |
| `--acme-provider` | `lets_encrypt` / `lets_encrypt_staging` / `zerossl` / `google` |
| `--currency` / `--timezone` | 默认货币 / 时区 |

完整参数：`./corefusion init --help`。初始化后启动：

```bash
systemctl restart corefusion
```

### 3.5 重新初始化

需要重走向导时（会删除 `.env` 与初始化标记，**保留数据**）：

```bash
cd /opt/corefusion
./corefusion reset-init      # 需输入 RESET 确认
systemctl restart corefusion
```

重启后按启动日志中的新地址与令牌重新进入向导。

> 重新初始化会重置管理员与访问路径；旧数据库中的业务数据仍在，但登录账号可能需要重建。
>
> `reset-init` 会删除整个 `.env`（包括 `SAFE_PATHS`）。**如果数据目录是自定义绝对路径**，
> 重启前先补回 `SAFE_PATHS`，否则面板会按默认的 `./data` 找库：
>
> ```bash
> printf 'SAFE_PATHS=/srv/corefusion-data\n' > /opt/corefusion/.env
> ```

### 3.6 首次登录后的安全设置

#### 修改初始密码

1. 点击右上角用户名；
2. 选择「修改密码」；
3. 输入原密码与新密码；
4. 点击「保存」。

#### 启用动态码登录（2FA / TOTP）

> 启用后账号改为**动态码登录**：登录时不再接受静态密码，只认认证器生成的 6 位动态码
> （或一次性恢复码）。这是“用动态码替代密码登录”，不是“密码 + 验证码”两步验证。

1. 点击右上角用户名；
2. 选择「开启 2FA」；
3. 输入当前密码（仅用于本次启用确认）；
4. 用认证器 App（Google Authenticator / 1Password 等）扫描二维码，或手动输入下方密钥；
5. 输入认证器生成的 6 位动态码完成启用；
6. **立即保存恢复码**（可下载文件），每张只能使用一次。

启用后的登录方式：

- 填用户名后，密码框会变为「6 位验证码 / 恢复码」，按钮变为「动态码登录」；
- 输入认证器当前动态码即可，**无需也不能再用静态密码**；
- 恢复码用一张少一张，建议用完后在「动态码登录（2FA）」中重新生成（重新生成会使旧码全部作废）。

认证器丢失且恢复码用完时，在服务器上离线关闭：

```bash
cd /opt/corefusion
./corefusion admin 2fa reset -u admin    # 关闭 2FA、清空密钥与恢复码、吊销全部会话
```

> 唯一的超级管理员如果既没有认证器也没有恢复码，网页端无法自助恢复，只能走上面的命令。

#### 配置 Passkey（可选）

1. 点击右上角用户名；
2. 选择「Passkey 管理」；
3. 点击「注册新 Passkey」；
4. 按提示完成设备认证。

> **注意**：Passkey 需要 HTTPS 或 localhost 环境，且域名需在白名单中。

---

## 4. 仪表盘

仪表盘展示多节点集群总览与节点健康监控。

### 4.1 查看内容

- **系统信息**：主机名、系统版本、运行时间、CPU、内存
- **流量统计**：实时带宽、总流量、月度趋势
- **节点健康**：在线/离线/降级节点数、高负载节点
- **异常告警**：离线节点、降级节点、即将过期证书、配额预警
- **集群资源**：平均 CPU、内存、磁盘、吞吐

### 4.2 操作

- 点击「查看详情」进入节点详情页
- 点击节点卡片查看实时状态
- 使用筛选器按状态、类型、区域过滤

---

## 5. 节点管理

节点管理是 CoreFusion 的核心功能，支持多种节点类型。

### 5.1 节点类型

| 类型 | 说明 |
|------|------|
| 独立节点 (standalone) | 独立运行的核心节点 |
| 镜像节点 (mirror) | 从目标节点同步配置 |
| 主备节点 (primary_backup) | 互为故障切换的伙伴节点 |
| 链式入口 (chain_entry) | 链式代理的入口节点 |
| 链式出口 (chain_exit) | 链式代理的出口节点 |

### 5.2 添加节点

1. 进入「节点管理」页面
2. 点击「新增服务器」
3. 填写基本信息：
   - 名称：如 `香港-HK01`
   - 主机名：IP 或域名
   - 区域：如 `HK`、`JP`、`US`
   - 节点类型：选择类型
4. 配置 Agent 端口（默认 18443）
5. 选择支持的核心
6. 点击「保存」

### 5.3 一键部署

1. 添加节点后，在节点列表的操作菜单选择「部署命令」（节点详情页也有「Bootstrap 安装命令」）
2. 复制命令，其中带一次性注册令牌（24 小时过期，不要重复使用）
3. 在远程节点上以 root 执行，命令形如：
   ```bash
   bash <(curl -fsSL "http://<面板地址>:<面板端口>/api/v1/agent/install?id=<节点ID>&token=<一次性令牌>&port=<面板端口>")
   ```
4. Agent 会下载安装包、注册到面板并启动

### 5.4 节点详情

点击节点进入详情页，可查看：
- **概览**：基本信息、Agent 状态、证书状态；资源卡片显示 CPU / 内存 / 磁盘占用、网卡上下行速率、内核用户流量速率、本月已用流量、TCP 连接数、系统负载与出口网卡累计流量（10 秒静默刷新）
- **协议中心**：核心进程配置
- **代理**：Caddy/Nginx 配置
- **核心进程**：启动/停止/重启
- **核心流量**：内核转发的用户流量速率与本月累计
- **WARP**：WARP 配置
- **直连域名**：域名管理
- **限速**：流量限速配置
- **证书**：证书绑定
- **在线用户**：实时在线用户

### 5.5 节点操作

- **同步配置**：将面板配置推送到节点
- **强制重连**：断开 Agent 连接并自动重连
- **更新 Agent（在线升级）**：节点详情 →「Agent 更新」：
  - 面板本地有同架构 Agent 二进制时，可直接「从面板更新」（内网/离线环境）；
  - 否则从 GitHub Releases 选择版本更新（运营环境通常走这条）；
  - 升级时 Agent 进程会短暂重启并自动重连，已在运行的节点核心/代理不会被一并回收；
  - 从旧版本升级上来的节点，Agent 首次连上面板会把面板更新签名公钥写入
    `config.yaml` 的 `update.public_key`（权限 `0600`，已有值不覆盖），之后自更新
    必须带 ed25519 签名，未签名或签名不符会被拒绝。
- **吊销证书**：吊销节点 Agent 证书

---

### 5.6 节点安全体检

节点详情 →「体检」：只读采集，不改动任何配置。

- **体检范围**：系统信息、SSH（密码 / 键盘交互 / root 登录 / MaxAuthTries / 密钥权限 / 22 端口是否限源）、
  防火墙识别（firewalld / ufw / nftables / iptables）、内核参数（连接队列、缓冲区、拥塞控制、conntrack、IPv6）、
  以及配置文件之间的覆盖关系。
- **结论分级**：high / warn / info / ok。只对未达标项给建议，避免刷屏。
- **建议命令会落盘**：内核参数统一写 `/etc/sysctl.d/99-corefusion.conf`（先按 key 去重再追加，最后 `sysctl --system`）；
  SSH 写 `/etc/ssh/sshd_config.d/00-corefusion-*.conf`；BBR 模块写 `/etc/modules-load.d/`。重启后仍然生效。
- **谁覆盖谁**：`CFG-01` 逐个 sysctl key 列出最后生效的文件与行号 —— `/etc/sysctl.conf` 永远最后加载，
  会压过 `99-corefusion.conf`；`CFG-02` 列出 sshd 的首个命中位置 —— sshd 先匹配生效，drop-in 需要 `00-` 前缀，
  且主配置的 `Include /etc/ssh/sshd_config.d/*.conf` 必须在相关指令之前，否则 drop-in 完全不生效（会直接 warn）。
- **IPv6**：只有节点确实存在全局 IPv6 时才检查。`singbr0`、`wg0`、`tun0` 这类隧道地址单独标记为 `tun`，
  由代理自动分配，**不要手工修改**，也不计入节点公网 IPv6。
- **root 登录**：`PermitRootLogin yes` 在 `PasswordAuthentication` / `KbdInteractiveAuthentication` 都为 no 时判 ok
  （只能密钥登录），不会要求你关掉 root。
- **完整调优文档**：弹窗里可一键复制 / 下载整段 Markdown；「在线查看」按当前界面语言跳转到仓库
  `docs/node-tuning.<lang>.md`（16 语言）。
- **缓存与定时**：结果缓存 10 分钟，可用 `refresh=1` 强制重采；定时体检默认关闭。

## 6. 协议中心

协议中心用于配置核心进程的协议参数。

### 6.1 支持的核心

| 核心 | 说明 |
|------|------|
| Xray-core | VLESS/VMess/Trojan/Shadowsocks 等多协议 |
| sing-box | 模块化通用代理平台，支持 TUN，并承载 Hysteria2/TUIC 等 QUIC 协议 |

### 6.2 配置模块

两个核心的模块并不一一对应，面板按所选核心展示：

**Xray-core**

- **日志**：访问日志、错误日志、输出方式
- **API**：gRPC API 监听地址、服务列表
- **DNS**：DNS 服务器、查询策略、静态 Hosts
- **路由**：路由规则、负载均衡、VLESS 路由
- **入站 / 出站**：协议、传输、TLS
- **传输**：WebSocket、gRPC、XHTTP 等（TUN 属于入站协议，不是传输层）
- **TLS**：证书、ALPN、uTLS 指纹、ECH
- **Reality**：Target 管理、密钥对、Short ID
- **健康检测 / FakeDNS / 指标 / 策略 / Geo 数据 / 版本限制**：探测、IP 池、Prometheus、超时缓冲、资源文件、核心版本区间

**sing-box**

- **日志**：级别、时间戳、输出
- **NTP**：时间同步
- **DNS**：DNS 服务器与规则
- **路由**：`final` 默认出站、**Rule Sets（规则集）**、**Rules（路由规则）**、默认域名解析器、网络策略与回退（见 6.6）
- **入站 / 出站**：协议、传输、TLS
- **端点（Endpoints）**：WireGuard（含 WARP 配置）、MASQUE 客户端等；可同时存在多个，用 `tag` 区分

> 端点开启「使用系统网络集成」时，「配置名称」就是内核网卡名：最长 15 字符、只能含字母数字与 `._-`，
> 超长或含非法字符会自动改用端点 `tag`。新建端点默认按协议带前缀（`wg-` / `ts-` / `oc-` /
> `ovpn-c-` / `ovpn-s-` / `mq-c-` / `mq-s-`），存量记录里旧的 `WireGuard-xxxxxx` 一类长名字
> 打开编辑器时就会显示为规范化后的名字。
- **内置服务**：sing-box 顶层 `services`，如 `hysteria-realm`、DERP、`resolved`
- **证书 / HTTP 客户端 / 网络命名空间**：按需展开的 JSON 段
- **实验性**：`clash_api` 等；**未开启时不会写入生成的配置**

> sing-box 1.12 起已移除路由里的 `geosite` / `geoip` 字段，Geo 分流统一走 `rule_set`；
> 旧字段会让核心解码失败（`unknown field`）。

### 6.3 入站配置

1. 选择核心和协议
2. 配置基础信息：
   - 标签（tag）
   - 监听地址和端口
   - 协议类型
3. 配置协议参数（UUID、密码等）
4. 配置传输方式（TCP、WebSocket、gRPC 等）
5. 配置 TLS（证书、ALPN）
6. 保存并应用到核心

> 新建入站默认监听 `::`（Linux 下为双栈，同时接受 IPv4 与 IPv6）；只有需要限定网卡或只监听
> IPv4 时才改成 `0.0.0.0` 或具体地址。

端口模式的「使用入站端口」还带 **自动创建防火墙放行规则**：打开入站编辑时会先探测节点防火墙，
检测到 firewalld / ufw / nftables / iptables 时可在保存时按监听协议（TCP/UDP）自动放行端口。

- hy2 / hysteria 的端口跳跃会同时放行监听端口与全部动态端口段（如 `20000-30000`），多段用逗号分隔；
- 放行是幂等的：已有覆盖规则（含端口段 / multiport）不会重复创建；
- 修改端口会先撤销旧规则再放行新端口；删除入站、关闭端口跳跃或切到 Unix Socket / tun（无监听端口）时自动清理；
- 未检测到已启用的防火墙时只显示提示，不会写入任何规则。

**传输与流控（flow）**：

- `xtls-rprx-vision` 只适用于裸 TCP/raw：gRPC、XHTTP、WebSocket 下客户端会直接失败
  （sing-box 报 `initialize vision: not a valid supported TLS connection`）或与服务端 flow 校验不一致
  （`flow mismatch`）。保存入站与生成运行配置时，面板都会自动清除非 raw/TCP 入站上的 vision；
- sing-box 的 transport 只有 http / ws / quic / grpc / httpupgrade，**裸 TCP 就是不指定传输层**；
  传输下拉第一项（空）即裸 TCP，写 `type: "tcp"` 会被核心拒载。

### 6.3.1 反代路径（接入域名 → 前置 TLS → 反代路径）

入站的传输路径是 `/`，而外层 nginx / caddy 把它挂在子路径上时（例如
`location /apps { proxy_pass http://127.0.0.1:8080/; }`），客户端必须连 `/apps` 才打得中，
否则订阅能拉、节点连不上。在「访问域名 → 前置 TLS」里填 **反代路径** 即可：

- 填 `/apps` 或 `/apps?ed=2560`（带早数据），订阅与分享链接会用它**替换**该入站的传输路径；
- 支持 ws、httpupgrade、xhttp、h2/http；raw/tcp、kcp 等无路径的传输会被忽略；
- 该字段与「是否由外层终结 TLS」无关：即使关闭前置 TLS（跟随核心），填了路径也生效；
- gRPC 没有 URL 前缀概念，客户端路径恒为 `/{serviceName}/…`，填写的路径会**并入 serviceName**
  （`/apps` + `svc` → `apps/svc`），反代需在 `grpc_pass` 上把该前缀去掉。

### 6.3.2 SNI 按域名分流（nginx / Caddy 差异）

前置 TLS 在 `:443` 上按 ClientHello 的 SNI 把连接分给不同后端：协议中心里的 REALITY 入站开启「自动添加到 SNI」、
普通 TLS 入站开启「自动加入 443 SNI 分流」后才会派生规则（关闭或未开启都不派生；UDP 承载协议不派生也不显示开关），
也可以在「代理管理 → SNI」里手写。两家代理都能按域名分流，差别在 PROXY protocol 的作用域。

| | nginx (stream) | Caddy (layer4) |
|---|---|---|
| `proxy_protocol` 作用域 | 面板打包的 nginx（带 `stream_pp_var` 补丁）：**每条 SNI 规则**可选 v1 / v2 / 关闭；官方或未打补丁的 nginx：整个监听组（`listen` 级），同端口要么全开、要么全关 | 每条路由（`proxy ... { proxy_protocol v1|v2 }`） |
| 同一 `:443` 同时承载 xray + sing-box | 打补丁后支持：xray 的 REALITY 发 v1/v2，sing-box 的规则设为关闭 | 支持：一条 SNI 走 xray（PP v2），另一条走 sing-box（不带 PP） |
| sing-box 的接入方式 | 打补丁后可与 xray 共用 `:443`（该域名关闭 PP）；否则走独立端口，或单独一个不开 PP 的监听组 | 与 xray 共用 `:443`，按 SNI 区分 |

说明：

- Caddy 的 PROXY Protocol 按站点（路由）独立选择：v1 / v2 / 关闭，默认沿用旧行为 v2；关闭后该站点不发 PROXY 头。
- 默认值仍是 `v1`（即旧的 `proxy_protocol on`）。站点可在「SNI 分流」里按域名改为 `v1`、`v2` 或关闭。`v2` 是二进制头
  （IPv4 固定 28 字节），比 v1 文本头（约 50~60 字节）更短；差异只在建连时出现一次，业务无感。
- 面板通过 Agent 执行 `nginx -V` 识别 `NGX_STREAM_PP_VAR`（能力标记 `stream_pp_var`），结果缓存 60 秒。未打补丁、探测
  失败或旧 Agent 时自动回退：整组写 `proxy_protocol on`（v1），并跳过 sing-box 的自动 SNI 派生规则（日志提示
  `skipped N sing-box REALITY SNI rule(s)`），不会生成 `nginx -t` 失败的配置。
- sing-box 的 REALITY / anytls 不能接收 PROXY 头，派生规则固定为关闭；手工把这类域名设成 v1/v2 会直接破坏握手。
- xray 在反代后面需要 PROXY protocol 才能拿到真实客户端 IP 和端口（`sockopt.acceptProxyProtocol`）；
  `realitySettings.xver` 是 xray 发给 dest 的，与这里无关。
- 「Reality 模板」里的 `singbox_listen_port` 是**本地 TLS 端点**（给 xray 做 dest / 给 sing-box 做 handshake），
  两家都支持，与上面的对外 SNI 分流是两件事。

### 6.4 出站配置

1. 添加出站
2. 配置标签和协议
3. 配置服务器地址和端口
4. 配置传输和 TLS
5. 保存并应用

### 6.5 分享链接

1. 在入站列表点击「分享链接」
2. 选择格式：
   - 分享链接（URI）
   - Mihomo YAML
   - sing-box JSON
   - Xray JSON
3. 复制链接或生成二维码

### 6.6 sing-box 路由与规则集

「协议中心」→ sing-box →「路由」分为两部分：**Rule Sets（规则集）** 声明可复用的规则文件，
**Rules（路由规则）** 决定匹配条件与出站。规则自上而下匹配，命中即停。

#### 6.6.1 Rule Sets

| 字段 | 说明 |
|------|------|
| tag | 规则集标识，Rules 通过它引用；全局唯一 |
| 类型 | `local` 读取节点本地文件；`remote` 由核心按 `update_interval` 自行下载 |
| 格式 | `.srs` 选 `binary`（默认）；源格式 `.json` 选 `source` |
| 路径 | `local` 的 `path` 相对节点数据目录，文件放在 `data/rules/` 时填 `rules/xxx.srs` |
| URL | `remote` 的下载地址；`download_detour` 指定下载走的出站（通常 `direct`） |

本地规则集（推荐，文件先在「分流资源 → 规则管理」下载）：

```jsonc
"route": {
  "rule_set": [
    { "type": "local", "tag": "geosite-cn", "format": "binary", "path": "rules/geosite-cn.srs" },
    { "type": "local", "tag": "geoip-cn", "format": "binary", "path": "rules/geoip-cn.srs" }
  ]
}
```

> 只在面板下载文件还不够：`local` 规则集必须先「推送到所有节点」，文件真正落到节点的
> `data/rules/` 后核心才能加载，否则启动会因找不到文件失败。

远程规则集（节点需能访问该 URL）：

```jsonc
{ "type": "remote", "tag": "geosite-openai", "format": "binary",
  "url": "https://raw.githubusercontent.com/SagerNet/sing-geosite/rule-set/geosite-openai.srs",
  "download_detour": "direct", "update_interval": "1d" }
```

选择本地文件时标签会按文件名自动带出（`rules/geosite-cn.srs` → `geosite-cn`），远程按 URL 末段
推导；格式也会按扩展名自动补（`.srs` → `binary`，`.json` → `source`）。自动填入的值可以随手改，
已填写的不会被覆盖。

> `download_detour` 从 sing-box 1.14 起标记为弃用（1.16 移除），当前 1.15 仍兼容；
> 新配置建议改用顶层 `http_clients` 配合 `route.default_http_client`。

#### 6.6.2 Rules

| 字段 | 匹配 |
|------|------|
| `domain` | 精确域名 |
| `domain_suffix` | 域名后缀（含子域） |
| `domain_keyword` | 子串匹配 |
| `domain_regex` | 正则 |
| `ip_cidr` / `ip_is_private` | 目标 IP |
| `source_ip_cidr` | 来源 IP |
| `port` / `port_range` | 目标端口 |
| `network` | `tcp` / `udp` |
| `rule_set` | 引用 Rule Sets 的 tag |
| `outbound` | 命中的出站 tag（须存在于「出站」或「端点」） |
| `type: "logical"` | 组合条件，`mode` 为 `and` / `or` |

同一条规则里的多个字段是「与」关系（例如 `network` + `port`），不必再套 `logical`；
只有需要「或 / 非」组合时才用 `type: "logical"`。`rule_set` 要写在 `rules` 的子规则里，
不能与 `rules` 平级：

```jsonc
"rules": [
  { "domain_suffix": ["gstatic.com", "googleapis.com"], "outbound": "direct" },
  { "domain_keyword": ["ip.sb", "yandex.com"], "outbound": "warp" },
  { "rule_set": ["geosite-openai", "geosite-google"], "outbound": "warp" },
  { "rule_set": ["geoip-cn"], "outbound": "warp" },
  { "network": "tcp", "port": 443,
    "rule_set": ["geosite-google"], "outbound": "warp" },
  { "type": "logical", "mode": "or",
    "rules": [
      { "rule_set": ["geosite-google"] },
      { "rule_set": ["geosite-openai"] }
    ],
    "outbound": "warp" }
]
```

#### 6.6.3 从 xray 规则迁移

| xray | sing-box |
|------|----------|
| 裸字符串（含 `domain` 数组里的裸值，子串匹配） | `"domain_keyword": ["ip.sb"]` |
| `"domain": ["a.com"]` | `"domain_keyword": ["a.com"]`；明确要后缀时用 `"domain_suffix": ["a.com"]`，精确匹配用 `"domain": ["a.com"]` |
| `"domain:clstorage.net"` | `"domain_suffix": ["clstorage.net"]` |
| `"full:a.com"` | `"domain": ["a.com"]` |
| `"regexp:..."` | `"domain_regex": ["..."]` |
| `"ip": ["geoip:cn"]` | `"rule_set": ["geoip-cn"]` |
| `"domain": ["geosite:cn"]` | `"rule_set": ["geosite-cn"]` |
| `"outboundTag": "direct"` | `"outbound": "direct"` |

注意：

- **tag 不跨核心通用**：xray 的出站 tag 不能直接写进 sing-box 规则，必须换成 sing-box
  「出站 / 端点」里真实存在的 tag；
- 出站或端点 tag 写错报 `outbound not found`，规则集 tag 写错报 `rule-set not found`；
- 直连 / 白名单规则放在最前面，命中后不会再被后面的规则覆盖。

### 6.7 路由规则排序与启用开关（xray / sing-box）

路由规则按列表顺序自上而下匹配，命中即停，所以**顺序就是优先级**。Xray 与 sing-box 的「路由」页都支持：

- **↑ / ↓ 调整顺序**：与「出站」一致。Xray 调整后立即保存并热下发到运行中的核心；sing-box 调整后点右上角「保存」生效（sing-box 路由没有热更，保存时按需重启核心）。分页时第一条不能上移、最后一条不能下移。
- **启用 / 停用开关**：每条规则左侧的开关。停用的规则仍保留在列表里，刷新后可见、可再次打开，但不会写入运行配置；编辑已停用的规则不会自动重新启用。
- **订阅格式模板**：停用规则直接过滤掉，面板内部字段不会下发给客户端。
- **默认基线顺序**：新建节点以及存量节点一次性迁移后，`gstatic.com` / `googleapis.com` 直连（连通性探测）排在最前，其次是内网直连、广告拦截；迁移只重排已有规则，不会新增或恢复被删除的规则。

> 直连 / 白名单规则要放在广告拦截或代理规则之前，避免被后面的规则截走。

---

## 7. 代理管理

代理管理用于配置 Caddy 或 Nginx 反向代理。

### 7.1 代理类型

- **Caddy**：自动 HTTPS、HTTP/1.1 与 HTTP/2（不启用 HTTP/3 / QUIC，避免 UDP 443 与 layer4 分流冲突）
- **Nginx**：高性能、灵活配置

### 7.2 站点配置

1. 进入「代理管理」页面
2. 选择代理类型（Caddy/Nginx）
3. 新增站点：
   - 域名
   - 上游地址（upstream）
   - 本地端口（local_port）
4. 保存配置

### 7.3 配置说明

- **upstream**：后端服务地址，如 `127.0.0.1:8082`
- **local_port**：本地监听端口，如 `8443`
- **portal_forward**：门户转发规则
- **subscription_forward**：订阅转发规则
- **SNI 分流**：入站为 TLS / REALITY 且客户端统一走 443 时，面板按 ClientHello 的 SNI 派生 443 TCP 分流规则
  （xray 的 `streamSettings` 与 sing-box 的 `tls.reality` 都会识别），前置代理只做 TCP 转发，TLS 仍在核心内终结。
  派生只认入站编辑器里的显式开关（REALITY：「自动添加到 SNI」；TLS：「自动加入 443 SNI 分流」，没配 ECH 也可开启）；
  关闭或未开启都不派生，UDP 承载协议（hysteria/hysteria2/tuic/wireguard）不派生也不显示开关

---

## 8. 分流资源

分流资源集中管理订阅与路由共用的公共资源，页面共 5 个标签页：

| 标签页 | 用途 |
|--------|------|
| 直连 & CF 优选域名 | 入口直连域名 / IP、Cloudflare 优选域名，供订阅与外部节点改写访问地址 |
| CF IP 池 | 优选 IP 源、端口与探测参数，供「访问域名」取值 |
| WAF 全局规则 | 反向代理 WAF 的规则源与规则文件，同步后推送到节点 |
| 规则管理 | 规则文件（`.srs` / `.json` / `.dat`）的下载、定时同步与推送 |
| 外部节点 | 导入 v2ray URI / Base64 / 订阅 URL 等外部节点（见 16.3） |

### 8.1 直连 & CF 优选域名

- **直连访问**：填写入口域名或 IP，默认端口 443，可绑定节点，留空表示全局；
- **CF 优选域名**：Cloudflare 优选域名 + 端口，可检测连通性；
- 这两类值会作为「访问域名」候选，用于订阅下发与外部节点改写（见 16.3）。

- **入口漂移（主备）**：直连条目可绑定 DNS 通道与记录名，主备切换/回切成功后自动把该域名的 A 记录
  指向当前 primary 的公网 IP（为空则内网 IP）。只支持已实现解析写入的服务商（Cloudflare 已验证；
  阿里云 / DNSPod / GoDaddy / Namecheap / Route53 / Google / 华为云已实现未实测）。Cloudflare 传播
  实测约 2~2.5 分钟，TTL 固定 60；TCP/REALITY 入口必须关闭橙云。

### 8.2 CF IP 池

- 维护优选 IP 源（含 `bestproxy` 类源）、抓取间隔与端口；
- 「探测设置」决定探测间隔、延迟阈值、探测入口节点与执行节点（面板本机或任意 Agent），可另选出口网卡；
  选择入口节点会按该线路真实拨号，未选入口只能本机直连、仅能过滤明显不通的 IP；
- 拨号核心必须装在**所选执行节点**上：页面按该节点实际安装情况列出可选核心与版本，「安装 / 重装」会直接装到该节点（远程节点由 Agent 下载，无需 SSH）；
- 「拨号工具」可选自动（使用已安装的核心）、`singbox`、`xray` 或 `mihomo`；未安装的核心不会出现在下拉里。
  探测以临时进程运行，结束即退出，不读写核心自己的配置；
- 「检测连通性」按当前页面只检测一类：CF IP 池页只更新优选 IP，分享域名页只更新优选域名，互不影响；
  不带类型时仍检测全部（兼容旧调用）；
- 「链式代理探测」是独立卡片：从指定出口经 CDN 域名/IP 回源到探针入站并发起真实请求，
  要求 HTTP 200 且上下行都有流量才算可用。它与优选探测**定时互斥** —— 开启后定时优选探测暂停，
  只跑链式代理探测（手动「检测连通性」不受影响）；可继承探测设置的间隔与拨号核心，也可独立设置；
  同样支持指定执行节点与出口网卡；
- 「访问域名」选 CF IP 池但未指定具体值时，会从池中随机取一条（含该条目端口）。

### 8.3 WAF 全局规则

- 配置 WAF 规则源地址与需要同步的规则文件；
- 同步后推送到节点，由节点上的代理（Nginx / Caddy）加载；
- 单个文件填了完整 URL 时直接按该 URL 下载，否则用「源地址 + /文件名」；
- 「匹配缓存」（`match_cache` / `config_match_cache`）默认开启：进程级有界缓存热点规则的匹配结果，
  降低每次请求的规则遍历开销。缓存仅在全局配置生效，不支持域名级覆盖；排查误报时可临时关闭做 A/B 对比
  （关闭后每次请求都做完整规则检测，CPU 开销更高）。
- 「SCORE 拦截阈值」（`score_block_threshold` / `config_score_block_threshold`）控制组合规则
  （`combo.jsonl`，随规则同步下发）中 `action: SCORE` 的命中如何处置：
  `0` 只记分不拦截；`1` 任意 SCORE 命中即拦截（等价开关）；`>1` 累计分值达到阈值才拦截。
  站点级可单独覆盖该值；`match_cache` 仍只支持全局。

#### 同步周期与时区

- 支持简化 cron：`@every 1h`、`0 * * * *`（每小时）、`0 */6 * * *`（每 6 小时整点）、
  `0 3 * * *`（每天 03:00）、`0 0 * * *`（每天 00:00）、`0 0 * * 0`（每周）；
- **时区**跟随「系统设置 → 面板配置 → 时区」（`panel.timezone`，默认 `Asia/Shanghai`）；
  未设置或名称非法时回落到服务器时区；
- **重启不重置**：上次同步时间保存在 `waf.github_source.last_sync`，面板重启后按
  「上次同步 + 间隔」继续；`@every` 同样以上次同步为基准；
- **错过补跑**：上次同步已超过一个周期（停机或频繁重启）时，启动后约 15 秒先补一次；
- 调度结果可在日志确认：
  `[WAFScheduler] next sync at 2026-11-20 18:34:12 CST+0800 (... tz=Asia/Shanghai)`；
- 手动「立即同步」不受周期限制，可随时拉取。

> 旧版本（≤ `v0.13.0-beta.100`）的定时器是「进程启动 + 间隔」，面板频繁重启会导致
> 24 小时同步永远不执行；升级到 `v0.13.0` 及以上即修复。

#### 面板管理接口白名单

面板转发域名会自动维护一份 URL 白名单（`whiteurl.rule`）：只跳过**管理端接口**的
URL / 参数 / POST 内容检查，IP、UA、Cookie、CC、文件上传仍照常生效。
这样保存支付站点（地址可能是 `http://127.0.0.1:18081` 等内网地址）、客户备注、
配置文本时不会被 SSRF / SQL 注入规则误拦。

系统块以「# 面板管理接口」开头，面板启动/升级时会幂等刷新；自定义规则请写在该块之外。

### 8.4 规则管理（路由规则文件）

本页只负责把规则文件下载到面板并推送到节点，**不会自动生效**；要参与分流，需到
「协议中心 → sing-box → 路由」的 Rule Sets 与 Rules 中引用（写法见 6.6）。

- **规则仓库**：填 `owner/repo`（GitHub，可浏览文件）或完整下载 URL；可设置定时同步
  （每 6 / 12 小时、每天凌晨 3 点、每天午夜、每周日）；
- **添加文件**：用于仓库 release 之外的单文件（如 SagerNet 的 `.srs` 分支文件），
  填完整 URL 后自动下载；
- **文件列表**：显示名称、大小、最后更新与「自动同步」开关，可单独「下载」；页面顶部「推送到所有节点」会把全部规则文件下发到各节点；
- 文件下载到面板 `data/rules/`，推送到节点后位于节点数据目录的 `rules/`，sing-box 中按
  `rules/<文件名>` 引用；
- 格式选择：
  - `.srs`：sing-box 二进制规则集，推荐，体积最小；
  - `.json`：源格式规则集，`rule_set` 需写 `format: "source"`；
  - `.dat`：xray 的 `geosite.dat` / `geoip.dat`，sing-box 不能直接使用。

> 页面顶部的「使用说明」折叠块内含引用示例、xray 写法对照与常见错误，可随时展开查看。

### 8.5 外部节点

外部节点的导入与管理见 [16.3 外部节点](#163-外部节点)。

---

## 9. 订阅中心

订阅中心负责把节点打包成客户端可用的订阅：先定义「订阅格式」（输出什么、带哪些规则、对哪些套餐可见），再定义「订阅端点」（对外域名 / 路径），最后把链接发给客户。

### 9.1 订阅格式管理

「订阅中心」→「订阅格式管理」，一行对应一种客户端输出：

| 字段 | 说明 |
|---|---|
| 名称 | 唯一；`?config=<名称>` 用它匹配，客户订阅详情里也会显示该名字 |
| 客户端类型 | clash / shadowrocket / singbox / v2ray，仅用于分类展示 |
| 输出格式 | `mihomo_yaml`（Clash/Mihomo）、`singbox_json`、`xray_json`、`base64_uri`、`raw_uri` |
| Content-Type / 扩展名 | 下发的响应头与文件名 |
| 平台 | win / mac / android / ios / universal；`?platform=` 用它匹配，留空 = 通用 |
| 绑定套餐 | 不选 = 所有套餐可用；选中后只有这些套餐的客户能看到/用到 |
| 规则 | 该格式自己的分流规则（Mihomo 用结构化编辑器，sing-box / Xray 逐条填 JSON）。**不同格式的规则互不转换、互不通用** |

说明：

- 同一种输出格式可以建多份（例如 `out`、`home`），客户链接里用 `config=` 指定；
- 客户订阅未指定 `config` 时，按「订阅绑定的配置 → `platform` 匹配 → 默认配置」的顺序取；
- sing-box 模板可自带 `route.rule_set` 供客户端使用，通常写成 `remote` 由客户端自行下载；
  「规则管理」推送到节点 `rules/` 的本地文件只供节点上的核心使用，客户端订阅拿不到；
- sing-box / Xray 模板生成时会清理悬空引用（`final`、`dns.final`、`default_domain_resolver`、
  `download_detour`、本地 `rule_set`、非法 `rule_set` 定义、空 `balancer` 等），避免客户端启动即 FATAL；
- 规则里的出站别名会按真实 tag 解析（`REJECT` / `blocked` → `block`、`DIRECT` → `direct`，大小写不敏感），
  无法解析的出站回落到默认出站，规则保留原位置；
- 固定生成 `tag = proxy` 的组：sing-box 用 `selector`，Xray 用 `random` balancer，并把规则里的
  `outbound: proxy` 自动改写成对应的 `balancerTag`。规则编辑器的出站候选从「代理组 + 自定义出站」动态读取，
  手填的 tag 仍会校验；
- sing-box / Xray 的配置必须单独创建，没创建就不会出现在客户链接里（见 10.3）；
- sing-box / Xray 模板会合并 `inbounds`（此前只合并 `log/dns/route/experimental`，Xray 为 `log/dns/routing/policy`），
  生成的订阅自带监听端口，客户端可直接加载；
- 节点名按「remark → 自动名脱敏 → 重名追加 `-2/-3`」生成：`inbound-<协议>-<端口>` 只保留协议，
  其它语言的 remark 原样保留；`proxy` / `direct` / `block` 是保留 tag，节点不会占用。

- Mihomo 规则的结构化编辑器支持逻辑规则 `AND` / `OR` / `NOT` / `SUB-RULE`：条件写成
  `((NETWORK,UDP),(DST-PORT,3478/19302))`；`SUB-RULE` 的第三列填子规则组名。条件必须用括号包裹；
- 规则类型已对齐最新 mihomo：新增 `IP-SUFFIX`、
  `SRC-IP-CIDR/SRC-IP-SUFFIX/SRC-IP-ASN/SRC-GEOIP`、`IN-PORT/IN-TYPE/IN-USER/IN-NAME/REMATCH-NAME`、
  `PROCESS-NAME-WILDCARD/REGEX`、`PROCESS-PATH-WILDCARD/REGEX`、`UID`、`DSCP`；
- `SUB-RULE` 引用的是 mihomo 配置里的 `sub-rules:` 段，面板暂未提供该段编辑，
  需要先在 YAML 导入或共享 config_json 里定义。

### 9.2 订阅端点管理

「订阅中心」→「订阅端点管理」，一行是一条对外访问地址：

| 字段 | 说明 |
|---|---|
| 域名 | 订阅对外域名 |
| 路径 | 域名下的前缀，默认 `/` |
| 启用 | 关闭后不参与链接生成 |
| 说明 | 备注 |

- 可以配置**多条**（多域名）；全部启用时，provider 里的域名按「本次请求实际使用的域名」优先（见 9.5）；
- 独立订阅端口在根路径服务（`/<token>`，无 `/sub` 前缀）；与面板共用端口时是 `/sub/<token>`；
- 反向代理必须透传 `X-Forwarded-Proto` / `X-Forwarded-Host`，否则只能回落到第一个启用端点。面板生成的 Caddy / Nginx 站点模板已自动写入这两个头；手工维护的反代配置需自行补齐。

### 9.3 订阅链接

基础形式：`https://<订阅域名>/<token>`（与面板共用端口时为 `https://<面板域名>/sub/<token>`）

| 参数 | 说明 |
|---|---|
| `format` | 输出格式，支持别名：`clash` → mihomo_yaml、`singbox`/`sing-box` → singbox_json、`xray` → xray_json、`raw` → raw_uri、`base64`/`v2ray` → base64_uri |
| `config` | 套用某份订阅格式（填名称），格式必须与 `format` 一致，否则忽略 |
| `platform` | 按平台匹配配置模板（未指定 `config` 时生效） |
| `providers` | `1` / `true`：Clash 进入 Provider 模式（`proxy-providers` + 组内 `use`）；缺省为节点内联 |

示例：

```bash
# Clash 动态订阅（配置模板 + providers）
https://sub.example.com/<token>?format=clash&config=out&providers=1

# sing-box / Xray（只在创建了对应格式的配置时有意义）
https://sub.example.com/<token>?format=singbox_json&config=sing-box-home
https://sub.example.com/<token>?format=xray_json&config=xray-home

# 通用客户端 / 明文
https://sub.example.com/<token>?format=base64_uri
https://sub.example.com/<token>?format=raw_uri
```

也可以使用**订阅短链**（见 9.4）：`https://sub.example.com/<20位短码>`，
格式/配置已固定在短链里，无需再带参数。

### 9.4 订阅短链（可选）

订阅中心每行的「短链」按钮可以为该订阅生成 20 位随机短码：

```text
https://<订阅域名>/<20位短码>          # 独立订阅端口
https://<面板域名>/<短码>              # 共用面板端口时（前缀按端点 path）
```

- 短链**直接返回订阅正文**（不 302），与长链接走同一套授权：订阅吊销/暂停/到期、
  客户封禁、token 轮换、短链禁用/过期都会立即失效；
- 短链里已经写死「格式 / 配置 / 平台 / providers」，客户不需要再拼 `?format=&config=`；
  创建时可以关闭「锁定参数」，允许 `?format=` 等参数临时覆盖；
- 门户和客户详情会优先使用短链；面板「设置 → 面板 → 订阅短链」控制全局开关，
  关闭后所有短链立即 404，长链接不受影响；
- 订阅访问日志会记录 `access_type=short_link` 与 `short_link_id`，可统计每条短链的命中次数；
- 门户/客户端详情里的链接按「套餐可见的格式 × 配置（× providers）」自动补齐，
  不会出现「短链 + 参数」的混合形式。
- **`mihomo_yaml` 短链必须绑定配置**：和 sing-box / Xray 一样，只有「订阅格式管理」里
  真实存在的配置才会生成短链；无配置的 mihomo 链接不再生成，打开「短链」弹窗时会
  自动清理该订阅下无配置的存量链接，手动创建/更新无配置的链接会被拒绝。
- **短码不以明文入库**：数据库只保存随机 AES-256-GCM 密文（用于回显完整 URL）
  和 HMAC-SHA256 指纹（用于等值查询）；轮换或删除后旧短码写入撤销表，不能再次解析，
  即使拿到数据库/备份也无法反推短码。

### 9.5 多域名与 Provider 模式

`providers=1` 时，生成的 `proxy-providers` 里每个 provider 的 `url` 会指回订阅端点，域名选择规则：

1. 优先**本次请求实际使用的域名**（`X-Forwarded-Host` 的第一个值，去掉端口；没有则用 `Host`），且必须命中一条**已启用**的端点；
2. 没命中时回落到 **ID 最小**的启用端点；
3. 路径取命中端点的 `path`，拼成 `https://<domain><path>/<token>?format=mihomo_proxies_yaml...`。

因此换域名不需要改面板配置：客户端改用新域名拉订阅，provider 里就会是新域名；旧域名留在端点列表且启用也不会被写死。客户端已缓存旧 provider 地址时，更新一次订阅（或清 providers 缓存 / 重启客户端）即可。

补充：

- 共享订阅格式（`config_json`）里写的 `proxy-providers` 会被忽略（避免多套餐串配置），provider 由套餐的节点组与外部来源自动生成；
- 内部 / 外部 provider 的缓存路径统一由「内部 Provider 默认参数 → 缓存路径模板」生成（默认 `./providers/{key}.yaml`），外部来源也不能单独指定；
- 旧版的保留 provider `subscription-nodes` 已不再下发：引用“全部节点”的组会展开为具体 provider，套餐没有具体 provider 时直接内联节点。

---

## 10. 客户管理

客户管理用于管理终端用户。

### 10.1 新增客户

1. 进入「客户管理」页面
2. 点击「新增客户」
3. 填写信息：
   - 邮箱
   - 密码
   - 套餐
   - 流量配额
   - 到期时间
4. 保存

### 10.2 客户操作

- **编辑**：修改客户信息
- **暂停**：暂停客户服务
- **恢复**：恢复已暂停客户
- **重置流量**：重置已用流量
- **重置密码**：重置客户密码
- **续费**：延长到期时间
- **升级/降级**：更换套餐
- **删除**：删除客户

### 10.3 订阅详情

客户管理列表 →「订阅」列点「详情」，弹窗按客户套餐可用的订阅格式列出链接：

- **Clash / Mihomo**：两条——节点内联版 与 `providers=1`（proxy-providers）版，链接带 `config=<配置名>`；
- **Sing-box / Xray**：只有创建了对应格式的订阅格式（且该配置对客户套餐可见）才显示，链接带 `config=<配置名>`；
- **Base64 URI / Raw URI**：始终显示（不带 config）；
- 每行可单独复制；点击某行会切换下方二维码，二维码对应当前选中的格式。

所以只建了 Clash 配置时，弹窗里就只有 Clash + Base64 + Raw；没建 sing-box / xray 配置就不会出现它们的链接。

同时可查看：流量使用、订单历史、交易记录。

---

## 11. 套餐管理

套餐管理用于配置销售套餐。

### 11.1 套餐模板

1. 进入「套餐管理」→「套餐模板」
2. 新增模板：
   - 模板名称
   - 分类（标准/高级/企业/试用）
   - 自动续费
   - 试用设置
3. 保存模板

### 11.2 套餐规格

1. 在模板下新增规格：
   - 规格名称（如月付、年付）
   - 价格（分）
   - 时长（天）
   - 流量（GB，0=不限）
   - 并发限制
   - 限速（Mbps）
2. 保存规格

### 11.3 流量叠加包

1. 进入「流量叠加包」
2. 新增叠加包：
   - 名称
   - 价格
   - 流量
   - 过期模式（延长天数/与套餐同期）
3. 保存

### 11.4 优惠码

1. 进入「优惠码」
2. 新增优惠码：
   - 优惠码
   - 类型（百分比/固定金额）
   - 折扣值
   - 使用次数限制
   - 有效期
   - 适用套餐
3. 保存

### 11.5 配额策略与自动重置

套餐模板与规格都可以配置「配额策略」，规格留空表示继承模板：

| 策略 | 到期时 | 续费时 |
|---|---|---|
| 续费累加（默认） | 保留未用完额度 | 原配额 + 本次配额，已用流量不清零 |
| 到期清空 | 未用完额度作废（清零） | 按本次套餐配额发放 |
| 续费重置 | 保留 | 按本次套餐配额重置，已用流量清零 |

- 规格弹窗另有「配额重置周期」：继承 / 不重置 / 月付；
- 选「月付」后，面板每小时巡检一次，到期把订阅已用流量清零（同时同步节点计数），
  并推进下一次重置时间；
- 续费是否叠加、到期是否作废，完全由这里的配置决定，不再写死。

---

## 12. 充值管理

充值管理用于管理充值站点、订单和充值卡。

> **支付接入说明**
>
> 面板**不直接接入支付机构**（支付宝、微信支付、Stripe、银行等），只接入**中间支付平台**；由中间支付平台接入对应的支付机构，完成签约、收单与结算，再按[支付回调 API](api/charge-callback.md) 把支付结果回调给面板。
>
> 中间支付平台**不在本项目范围内，需运营方自行开发（或使用自有系统）**。部署完成后在「充值站点」中登记该平台并完成域名验证，即可作为充值入口；这里的充值站点指的就是该中间支付平台，不是支付机构本身。支付资质、费率、结算与合规由运营方与支付机构、中间支付平台自行约定并承担。

### 12.1 充值站点

1. 进入「充值管理」→「充值站点」
2. 新增站点：
   - 站点名称
   - 该中间支付平台支持的支付方式（支付宝、微信、USDT、Stripe 等，由平台对接支付机构提供）
   - 货币
   - 汇率
3. 保存站点
4. 验证站点（HTTP 文件验证或 DNS 验证）
5. 列表中的「禁用/启用」只切换站点状态，不会改动站点地址、API Key、支付渠道或回调密钥；
6. 站点地址可以是内网/本地地址（如 `http://127.0.0.1:18081`）；面板转发域名的 WAF
   白名单已放行管理端保存操作，不会再被 SSRF 规则误拦。

### 12.2 充值订单

- 查看所有充值订单
- 按状态筛选（待支付、已支付、已失败、已过期、已退款）
- 按类型筛选：充值 / 套餐（含流量包购买），可与状态筛选组合
- 导出 CSV 跟随当前筛选，表头跟随界面语言
- 查看订单详情
- 管理员退款

### 12.3 充值卡

1. 进入「充值卡」
2. 新增卡：
   - 类型（金额型、套餐型、流量叠加包）
   - 面值/套餐
   - 过期时间
3. 或批量生成：
   - 生成数量（最多 1000 张）
   - 卡号前缀
   - 卡号格式
4. 导出 CSV

### 12.4 余额管理

- 查看客户余额
- 调整余额（增加/减少/设置）
- 调整冻结金额
- 查看交易记录

### 12.5 代理员

- 新增代理员
- 设置佣金比例
- 查看累计佣金
- 提现佣金

---

## 13. 工单管理

工单管理用于处理客户支持请求。

### 13.1 工单列表

- 查看所有工单
- 按状态筛选（待处理、已回复、已关闭）
- 按分类筛选（技术、账务、账号、其他）
- 按优先级筛选（低、普通、高、紧急）

### 13.2 工单操作

- **查看/回复**：查看工单详情并回复
- **分配**：将工单分配给管理员
- **关闭**：关闭已解决的工单

---

## 14. 证书管理

证书管理用于管理 TLS 证书。

### 14.1 签发证书

1. 进入「证书管理」页面
2. 点击「签发证书」
3. 填写信息：
   - 域名列表（每行一个）
   - 签发类型（域名证书/IP 证书）
   - 密钥类型（ECC/RSA）
   - 验证方式（DNS-01/HTTP-01）
   - DNS 提供商
   - 签发位置（面板本机/节点）
4. 点击「签发」

### 14.2 证书操作

- **续期**：手动续期证书
- **部署**：将证书部署到节点
- **分发**：分发到所有关联节点
- **迁移**：将旧证书引用迁移到新证书
- **下载**：下载证书文件（cert/fullchain/privkey）

### 14.3 上传证书

1. 点击「上传证书」
2. 选择上传方式：
   - 粘贴内容
   - 上传文件
3. 上传证书链和私钥
4. 保存

### 14.4 EAB 配置

- 管理 Google Public CA / ZeroSSL 的 EAB 配置
- 自动领取 EAB
- 签发时自动带上

---

## 15. 流量配额

流量配额用于监控节点月流量。

### 15.1 配额列表

- 查看所有节点的配额配置
- 显示配额大小、已用流量、剩余额度
- 显示用量占比

### 15.2 周期用量

- 查看每个节点的周期用量详情
- 显示入站/出站流量
- 显示周期开始/结束时间

### 15.3 重置日志

- 查看流量重置记录
- 显示重置周期、触发来源、操作人

---

## 16. 链式代理

链式代理用于配置多出口链路。

### 16.1 创建链路

1. 进入「链式代理」页面
2. 点击「新建链路」
3. 选择入口节点
4. 选择入口入站
5. 选择出口节点（可多选）
6. 为每个出口选择入站
7. 配置优先级/权重
8. 确认创建

### 16.2 链路管理

- 查看拓扑总览
- 编辑链路（优先级、权重、出站 tag）
- 删除链路
- 查看健康状态

### 16.3 外部节点

- 导入外部节点（v2ray URI、Base64 URI、订阅 URL）
- 注册外部入口
- 管理外部节点（支持单独编辑 / 删除）
- 访问域名：可为单个外部节点配置 CDN 加速 / 优选 IP（直连域名、CF 优选域名、CF IP 池、自定义）。
  只改写订阅下发的 server/port，SNI/Host 等保持导入值；未开启时使用导入的地址/端口
- 访问域名选择「CF 优选域名 / CF IP 池」但未指定具体值时，会从对应池随机选择一个（含该条目端口）；
  「直连域名 / 自定义」必须选择或填写具体值，否则回退节点自身地址

---

## 17. 在线用户

在线用户用于查看实时在线状态。

### 17.1 查看内容

- 在线订阅数
- 在线设备/IP 数
- 每个订阅的节点、IP、连接时间
- 实时上行 / 下行速率
- 总上行 / 总下行 / 累计流量

> 「总上行 / 总下行 / 累计流量」按**连续在线区间**累加：短连接重连、核心重启或流量计数器
> 复位都不会清零，只有超过 60 秒没有再次上报才视为新的一次在线并重新计数。
> 它与核心自身「本次启动后的累计流量」口径不同，更适合观察用户本次在线期间的实际用量。

### 17.2 筛选

- 按节点筛选
- 搜索邮箱 / 客户 / 节点 / IP

---

## 18. 用户管理

用户管理用于管理面板用户。

### 18.1 角色

| 角色 | 说明 |
|------|------|
| 超级管理员 (superAdmin) | 最高权限 |
| 管理员 (admin) | 管理权限 |
| 操作员 (operator) | 操作权限 |
| 查看者 (viewer) | 只读权限 |

### 18.2 新增用户

1. 进入「用户管理」页面
2. 点击「新增用户」
3. 填写信息：
   - 用户名
   - 邮箱
   - 密码
   - 角色
4. 保存

### 18.3 用户操作

- **编辑**：修改用户信息
- **删除**：删除用户

---

## 19. 门户站点

门户站点用于配置客户端门户页面。

### 19.1 基本设置

- 站点名称
- 站点描述
- 开放注册
- 门户访问路径
- 门户端口

### 19.2 外观配置

- 站点标题
- Logo URL
- 主色调、背景色、文字色、强调色
- 字体

### 19.3 导航管理

- 添加导航页
- 配置页面名称、图标、外部链接
- 管理导航项

### 19.4 模块管理

- 添加/编辑模块
- 配置模块标题、描述、图标
- 支持 Markdown、富文本、自定义 HTML

### 19.5 多语言

- 添加语言
- 管理文案
- 导入/导出 JSON

### 19.6 模板管理

- 切换模板
- 自定义 HTML/CSS/JS
- 重置为默认模板

### 19.7 充值入口

- 门户首页「去充值」支持两种方式：**在线支付**（选择已启用的充值站点）与**充值卡兑换**；
- 打开弹窗会自动加载可用站点并默认选中第一个在线站点；没有可用站点时只显示卡密兑换，
  不会出现空选项；
- 购买套餐/流量包时的「在线支付」使用同一套站点配置。

---

## 20. 系统设置

系统设置用于配置面板参数。

### 20.1 面板配置

- 监听地址和端口
- 数据目录
- 时区
- 订阅端口
- 导出上限
- 开放注册
- 面板模式（完整模式/纯管理模式）

### 20.2 安全设置

- 加密密钥管理
- JWT 密钥管理
- IP 黑名单
- Passkey 白名单域名

### 20.3 OAuth 配置

- GitHub OAuth
- Google OAuth
- 回调地址配置

### 20.4 通知设置

- 邮件通知（SMTP）
- Telegram 通知
- 通知模板
- 监控设置

### 20.5 备份还原

- 创建备份
- 备份列表
- 下载备份
- 还原备份
- 定时备份
- 远程存储（FTP/S3/WebDAV）

### 20.6 自解封配置

- 启用自解封
- 冷却时间
- 适用状态

---

## 21. 运行控制台

运行控制台用于管理配置快照和应用任务。

### 21.1 配置快照

- 创建快照
- 查看快照列表
- 回滚到指定快照
- 删除快照

### 21.2 应用任务

- 查看最近任务
- 立即应用配置（DB→运行时）
- 预检（校验端口冲突与配置 JSON）
- 取消任务
- 重试任务

### 21.3 节点验证

- 选择节点并验证
- 查看验证结果
- 验证全部节点

### 21.4 紧急停用

- 紧急停用代理（写入空入站配置）
- 立即停止所有入站流量

---

## 22. 数据库监控

数据库监控用于查看数据库运行状态。

### 22.1 监控内容

- 数据库引擎
- 数据库大小
- 连通性
- 延迟
- 连接池状态
- 缓存统计
- 查询统计

### 22.2 支持引擎

- SQLite
- MySQL
- PostgreSQL

---

## 23. 审计日志

审计日志用于查看操作记录。

### 23.1 查看内容

- 类别
- 事件类型
- 结果
- 来源 IP
- 用户
- 详情

### 23.2 节点操作日志

- 查看节点操作记录
- 按节点筛选

---

## 24. 日志管理

日志管理用于查看系统日志。

### 24.1 日志类型

- 面板日志
- 节点日志
- 核心日志
- 代理日志

### 24.2 操作

- 查看日志
- 下载日志
- 清理日志

---

## 25. 运营扩展

运营扩展（`/client-ext`）用于配置邀请推广、返佣与提现；「合规文档」（`/legal-documents`）用于维护门户侧协议。

### 25.1 邀请推广与返佣

- **返利配置**：返利比例（被邀请人首次付费金额的百分比，`0` = 关闭返利）、佣金模式（仅首次付费 / 所有付费）、最低提现金额（佣金余额达到该值才可申请提现）
- **邀请码**：启用后注册必须填写邀请码；可设置邀请码长度、过期天数、最大使用次数（`0` = 不限），并生成/查看邀请码列表
- **提现审核**：按待处理 / 通过 / 拒绝筛选；审核时填写处理备注，记录打款方式与钱包地址
- **邀请记录**：邀请人、被邀请人、佣金金额与佣金状态

### 25.2 合规文档

- 分别维护「隐私政策」与「服务条款」，按语言（locale）各存一份 Markdown，右侧实时预览；
- 每份文档可填写外链 URL 覆盖内置页面，未填时使用内置页面地址（页面内可直接复制链接）；
- 门户按当前语言展示对应版本，缺失语言时回退默认语言。

---

## 26. 常见问题

### 26.1 面板无法启动

- 检查端口是否被占用
- 检查 `.env` 配置是否正确
- 查看日志：`journalctl -u corefusion -f`；无 systemd 时 `tail -f <安装目录>/data/logs/panel.log`

### 26.2 节点离线

- 检查 Agent 是否运行：`systemctl status corefusion-agent`
- 检查网络连接
- 检查防火墙规则（18443 端口）

### 26.3 证书签发失败

- 检查域名解析
- 检查 80 端口是否开放
- 检查 DNS 提供商配置
- 查看证书日志

### 26.4 订阅无法使用

- 检查订阅链接是否正确
- 检查节点是否在线
- 检查核心进程是否运行
- 检查防火墙规则

### 26.5 充值回调失败

- 检查回调地址是否正确
- 检查站点密钥是否匹配
- 检查 IP 白名单
- 查看订单日志

### 26.6 门户页面无法访问

- 检查门户端口是否开放
- 检查门户路径配置
- **重点**：确认反向代理把门户域名转发到**门户引擎端口**，而不是面板主端口——转发到错误端口会表现为白屏或打开面板而非门户。检查代理站点记录里的 `upstream` / `local_port`。
- 直接访问 `http://<门户域名>:<门户端口>` 验证门户引擎本身是否正常
- 检查反向代理配置
- 查看门户日志

---

## 附录

### A. 默认端口

| 端口 | 用途 |
|------|------|
| 由初始化向导指定（默认随机空闲端口） | 管理面板（可改） |
| 18443 | Agent gRPC（可改） |
| 0（默认未启用） | 订阅引擎独立端口（留空或 0 表示共用主端口） |
| 0（默认未启用） | 门户引擎独立端口（留空或 0 表示共用主端口） |
| 80 / 443 | 反向代理（Caddy/Nginx）HTTP/HTTPS |

### B. 默认路径

| 路径 | 用途 |
|------|------|
| `/` | 管理面板（配置了独立门户引擎时，门户也挂在 `/`） |
| `/sub/:token` | 订阅拉取（未配置独立订阅端口时） |
| `/p` | 门户页面（未配置独立门户端口时） |
| `/:token` | 订阅拉取（配置独立订阅端口后，无 `/sub` 前缀） |

### C. 命令行工具

面板二进制实际支持以下子命令（无参数时默认启动 server）：

```bash
# 启动面板（等价于 ./corefusion server）
./corefusion

# 运行数据库迁移
./corefusion migrate

# 非交互初始化 / 重置初始化状态（见 3.4、3.5）
./corefusion init --help
./corefusion reset-init

# 离线管理命令（无法登录时使用）
./corefusion admin reset-password -u admin -p '新口令'
./corefusion admin 2fa reset -u admin
./corefusion admin list

# 查看版本 / 帮助
./corefusion version
./corefusion help
```

> 有 systemd 时用 `systemctl restart corefusion` 与 `journalctl -u corefusion -f` 管理；
> 没有 systemd（容器等）时结束旧进程后重新 `nohup` 启动，日志见 `data/logs/panel.log`。

---

> **文档版本**: v1.4
> **最后更新**: 2026-11-27
> **适用版本**: CoreFusion v0.17.1
