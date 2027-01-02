<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="brand/variants/openmailx-horizontal-white.svg">
    <source media="(prefers-color-scheme: light)" srcset="brand/openmailx-horizontal.svg">
    <img src="brand/openmailx-horizontal.svg" alt="OpenMailX" width="460">
  </picture>
</p>

<p align="center"><strong>本地优先的加密邮件、日历、联系人与任务工作台</strong></p>

<p align="center">
  <img alt="Go 1.26.12" src="https://img.shields.io/badge/Go-1.26.12-00ADD8?style=flat-square&logo=go&logoColor=white" />
  <img alt="Vue 3.5" src="https://img.shields.io/badge/Vue-3.5-42B883?style=flat-square&logo=vuedotjs&logoColor=white" />
  <img alt="Wails v2" src="https://img.shields.io/badge/Wails-v2-DF0000?style=flat-square" />
  <img alt="SQLCipher 4" src="https://img.shields.io/badge/SQLCipher-4-5B6472?style=flat-square" />
  <img alt="OpenAPI 3.1" src="https://img.shields.io/badge/OpenAPI-3.1-6BA539?style=flat-square&logo=openapiinitiative&logoColor=white" />
  <img alt="MCP" src="https://img.shields.io/badge/MCP-Streamable_HTTP-2563D9?style=flat-square" />
</p>

<p align="center"><a href="README.en.md">English</a> · 简体中文</p>

OpenMailX 是一个本地优先的加密邮件工作台：桌面端、浏览器 / PWA、Docker、飞牛 fnOS、REST / SSE 与 MCP 共用同一套 Go 核心。它连接真实邮箱，并将邮件、日历、联系人和任务保存在当前 profile 的 SQLCipher 数据库中。

> [!NOTE]
> OpenMailX 不提供托管账户或中继服务。邮箱同步直接连接邮件服务商；AI、翻译、远程图片和外部通知仅在配置或触发时访问对应服务。

<p align="center">
  <img src="docs/images/readme/workspace.png" width="100%" alt="OpenMailX 三栏邮件工作区：统一收件箱、邮件列表与阅读窗格">
</p>

| 日历 | 任务 |
| :---: | :---: |
| <img src="docs/images/readme/calendar.png" width="100%" alt="OpenMailX 日历与日程视图"> | <img src="docs/images/readme/tasks.png" width="100%" alt="OpenMailX 分组任务视图"> |

| 自动化权限 | 外观与无障碍 |
| :---: | :---: |
| <img src="docs/images/readme/automation.png" width="100%" alt="OpenMailX 的 REST 与 MCP 权限设置"> | <img src="docs/images/readme/appearance-light.png" width="100%" alt="OpenMailX 浅色外观与主题设置"> |

## 功能

| 模块 | 能力 |
| --- | --- |
| 邮件 | Gmail / Google Workspace 应用专用密码；Microsoft 365 / Outlook OAuth 2.0 + XOAUTH2；IMAP、POP3、SMTP；TLS / STARTTLS、SOCKS5、HTTP CONNECT；IMAP IDLE 与增量同步；富文本写信、附件、草稿、定时发送和幂等 outbox。 |
| 工作区 | 三栏收件箱、搜索与筛选、回复 / 归档 / 删除 / 撤销；月 / 周 / 日程视图与 ICS 订阅；iCloud / Fastmail 的 CalDAV、CardDAV 只读镜像；本地联系人和分组任务。 |
| 附件与翻译 | 附件收集规则、ZIP 打包与已下载搜索；Microsoft Edge 匿名接口或 MyMemory 翻译，结果可按 1–8760 小时加密保存。 |
| AI | 可配置公网 OpenAI 兼容端点，用于摘要、草稿回复、润色、扩写、翻译、每日简报、垃圾邮件规则、附件筛选和规则生成。模型无工具调用或自主发送权限。 |
| 通知 | Webhook（HMAC-SHA256）、ntfy、Bark、Telegram、Discord、Slack、飞书 / Lark、钉钉；桌面端支持系统通知、托盘未读提醒和 Dock 角标。 |
| 安全与治理 | SQLCipher 4 数据库、敏感字段 AES-256-GCM、bcrypt 密码、哈希化登录 / API / MCP 令牌、按用户隔离、出站地址检查、PIN 锁定、加密备份与审计。 |

## 架构

<p align="center">
  <img src="docs/images/readme/architecture.svg" width="100%" alt="OpenMailX 架构图：Desktop、Browser / PWA、REST 与 MCP 共享 Go Core、加密状态、外部协议和审批边界">
</p>

桌面端和 Web 界面使用 Wails / Vue 3；身份、账户范围、权限、同步、审批和存储集中在 Go 核心。REST 与 MCP 复用同样的业务和安全边界。

## 邮箱接入

| 邮箱 | 认证方式 | 协议 |
| --- | --- | --- |
| Gmail / Google Workspace | 16 位应用专用密码 | IMAP（默认）或 POP3 收信，SMTP 发信 |
| Microsoft 365 / Outlook | OAuth 2.0 + XOAUTH2 | IMAP、SMTP |
| iCloud、Fastmail、QQ / Foxmail、网易 163 / 126、腾讯企业邮、Yahoo | 应用专用密码、授权码或客户端专用密码 | IMAP 或 POP3 收信，SMTP 发信 |
| 其他标准邮箱 | 自定义凭据 | IMAP / POP3 / SMTP，可按地址自动发现服务器或手动配置 |

Microsoft Web 端默认使用设备码验证码登录；桌面端默认使用授权码 + PKCE 的浏览器回调，两种入口均可切换为粘贴授权码。自动发现会依次使用内置目录、公开 MX、autoconfig、Thunderbird 数据库和常见主机名，过程不会发送密码。

接入指引：[邮箱总览](docs/mail-accounts/README.md) · [Gmail](docs/mail-accounts/gmail.md) · [Microsoft 365 / Outlook](docs/mail-accounts/microsoft-365-outlook.md) · [OAuth 登录流程](docs/mail-accounts/oauth-login-flow.md) · [通用 IMAP / SMTP](docs/mail-accounts/generic-imap-smtp.md) · [排障](docs/mail-accounts/verification-troubleshooting.md)

## REST 与 MCP

REST 使用版本化前缀 `/api/v1`，实时事件端点位于 `/api/v1/events/stream`；MCP 支持 `/mcp` Streamable HTTP 和 `mcp-stdio`。OpenAPI 3.1 合同位于 [web/public/openapi.yaml](web/public/openapi.yaml)，运行时同时提供 `/openapi.yaml`。

| 档位 | 数据范围 | 写入能力 | 确认要求 |
| --- | --- | --- | --- |
| `BASIC` | 最近 30 天 | 只读 | — |
| `ADVANCED` | 最近 30 天 | 创建草稿、日程、联系人和任务 | 禁止发送及修改旧记录 |
| `COMPLETE` | 所选账户全部数据 | 全部操作 | 首次发送和撤销现有凭据需要桌面确认 |

`POST /api/v1/outbox` 必须携带 `Idempotency-Key`：相同调用者、键和内容会重放原结果；同键不同内容返回 `409 IDEMPOTENCY_KEY_REUSED`。

MCP HTTP 客户端配置：

```json
{
  "mcpServers": {
    "openmailx": {
      "type": "http",
      "url": "http://127.0.0.1:8787/mcp",
      "headers": {
        "Authorization": "Bearer omx_mcp_REPLACE_ME"
      }
    }
  }
}
```

stdio 模式：

```bash
OPENMAILX_MCP_TOKEN=omx_mcp_REPLACE_ME \
OPENMAILX_DATA_DIR=/path/to/same/profile \
  openmailx mcp-stdio
```

> [!IMPORTANT]
> 同一数据目录受单实例进程锁保护。运行 `mcp-stdio` 前，先关闭占用该 profile 的桌面端或无头服务。

## 快速开始

### 下载安装

从 GitHub Releases 获取预构建版本：

| 平台 | 产物 |
| --- | --- |
| macOS | Universal（Intel / Apple Silicon）`.dmg` 与 `.zip` |
| Windows | x64 / ARM64 安装器和便携 `.zip` |
| Linux | x64 / ARM64 AppImage、`.deb`、`.rpm`、Arch 包和便携包 |
| 飞牛 fnOS | `platform=all` 签名 FPK，包含 x86_64 与 aarch64 服务 |
| Docker | `ghcr.io/xigemax/openmailx:latest`，支持 `linux/amd64` 与 `linux/arm64` |

### Docker Compose

仓库根目录的 [`docker-compose.yml`](docker-compose.yml) 使用官方镜像，挂载 `./data` 并将服务发布到 `8787`：

```bash
git clone https://github.com/<repository-owner>/OpenMailX.git
cd OpenMailX

umask 077
printf 'OPENMAILX_DATA_KEY=%s\n' \
  "$(openssl rand -base64 32 | tr -d '=\n')" > .env
install -d -m 700 data

# Linux 或检查挂载属主的 NAS
sudo chown -R 10001:10001 data

docker compose -f docker-compose.yml up -d
```

打开 `http://127.0.0.1:8787`；局域网访问使用 `http://<服务器地址>:8787`。首次打开后立即创建管理员，首位注册用户获得管理员权限。

> [!WARNING]
> 必须同时备份 `OPENMAILX_DATA_KEY` 与 `./data`；缺少原始密钥将无法解密已有数据库。公网访问应置于 HTTPS 反向代理或 VPN 后，并通过 `OPENMAILX_ALLOWED_HOSTS` 限制允许的 Host。

### 源码运行

无头运行需要 Go 1.26.12、Node.js 20.19+、npm 和 C 编译器；桌面构建还需要 Wails v2 的平台依赖。

```bash
npm --prefix web ci
make headless

export OPENMAILX_DATA_DIR=/tmp/openmailx-dev
export OPENMAILX_DATA_KEY="$(openssl rand -base64 32 | tr -d '=\n')"
go run . serve --address 127.0.0.1:8787
```

开发界面时，在另一个终端运行 `npm --prefix web run dev`；Vite 会从同一数据目录的 `runtime.json` 发现后端。后续启动必须复用同一个 `OPENMAILX_DATA_KEY`。

`serve` 只允许绑定 `127.0.0.1` 或 `localhost`。端口被占用时会改用另一个回环端口并写入 `runtime.json`；使用 `--strict-port` 可改为直接失败。

构建桌面应用：

```bash
npm --prefix web ci
make build
```

产物位于 `build/bin`：macOS 为 `openmailx.app`，Windows 为 `openmailx.exe`，Linux 为 `openmailx`。

## 数据与备份

| 平台 | 默认数据目录 |
| --- | --- |
| macOS | `~/Library/Application Support/openmailx` |
| Linux | `~/.config/openmailx` |
| Windows | `%AppData%\openmailx` |
| Docker | `/var/lib/openmailx` |

- `OPENMAILX_DATA_KEY` 为无填充 Base64 编码的 32 字节原始密钥。未配置时优先使用系统钥匙串，不可用时才写入权限为 `0600` 的 `profile.key`。
- 备份支持手动 / 定时、完整 / 范围快照、校验、下载、上传恢复和恢复前安全快照。本地仓库使用 profile 派生密钥加密；带密钥导出的 `.omxb` 使用 Argon2id + AES-256-GCM。
- 完整恢复替换当前工作区，范围恢复只替换声明的账户与日期窗口。备份不包含邮箱登录凭据及 AI、翻译、通知集成密钥，恢复后需重新认证和填写密钥。
- 旧版 `.db` 快照可离线恢复，但必须先退出服务并移除旧 WAL / SHM 文件。`.omxb` 应通过应用内上传恢复，不能直接改名为数据库文件。

## 构建与测试

```bash
make test      # Go 测试 + Vue 类型检查与测试
make check     # go vet + Vue 类型检查
make verify    # test、check、govulncheck、race 与前端生产构建
make headless  # 构建 bin/openmailx
make build     # 构建 Wails 桌面应用
```

推送 `vMAJOR.MINOR.PATCH` 标签或手动触发 `.github/workflows/release.yml` 会生成桌面端、飞牛 FPK、Docker 多架构镜像与 `SHA256SUMS`。

## 当前边界

- 首次同步仅导入最近 30 天且最多 300 封邮件；不提供完整历史归档导入或完整的服务器文件夹镜像。
- 移动邮件要求服务器支持 IMAP `MOVE`；OpenMailX 不会以“复制后删除”替代。POP3 状态仅保存在本地。
- iCloud / Fastmail 的 CalDAV、CardDAV 导入目前只读；联系人写回、任务双向同步尚未实现。
- SMTP 进入 `DATA` 后结果不确定的记录保持 `unknown`，不会自动重试。
- 翻译、AI、远程图片和外部通知会将相关数据发送至已配置的第三方服务。

## 文档

- [文档索引](docs/README.md)
- [邮箱接入与排障](docs/mail-accounts/README.md)
- [附件收集与筛选](docs/mail-accounts/attachment-collection.md)
- [OpenAPI 3.1 合同](web/public/openapi.yaml)
- [飞牛 fnOS 打包与隔离设计](docs/fnos.md)
- [界面设计规范](docs/ui-design.md) 与 [动效设计规范](docs/motion-design.md)
- [AI 提示词与边界](docs/ai-prompts.md)
- [品牌标识与使用规范](brand/README.md)
