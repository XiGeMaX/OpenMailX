<h1 align="center">
  <img src="brand/openmailx-horizontal.svg" alt="OpenMailX" width="430" />
</h1>

<p align="center"><strong>把邮件、日历、联系人和任务，收进一个由你掌控的本地工作区。</strong></p>

<p align="center">
  <img alt="Go 1.26" src="https://img.shields.io/badge/Go-1.26.12-00ADD8?style=flat-square&logo=go&logoColor=white" />
  <img alt="Vue 3.5" src="https://img.shields.io/badge/Vue-3.5-42B883?style=flat-square&logo=vuedotjs&logoColor=white" />
  <img alt="Wails v2" src="https://img.shields.io/badge/Wails-v2-DF0000?style=flat-square" />
  <img alt="SQLCipher 4" src="https://img.shields.io/badge/SQLCipher-4-5B6472?style=flat-square" />
  <img alt="OpenAPI 3.1" src="https://img.shields.io/badge/OpenAPI-3.1-6BA539?style=flat-square&logo=openapiinitiative&logoColor=white" />
  <img alt="MCP" src="https://img.shields.io/badge/MCP-Streamable_HTTP-2563D9?style=flat-square" />
</p>

**OpenMailX** 是一个本地优先的加密邮件工作台。它通过 Gmail 应用专用密码、Microsoft OAuth（Web 默认设备码验证码登录，也支持授权码 + PKCE 回调或粘贴授权码）或 IMAP / POP3 / SMTP 接入真实邮箱，把邮件、日历、联系人与任务放进同一套界面；桌面端、浏览器 / PWA、REST / SSE 与 MCP 客户端共享同一个 Go 核心，数据保存在本机 SQLCipher 数据库中。

> [!NOTE]
> 项目本身不依赖托管的 OpenMailX 账户或中继服务。邮箱同步会连接你的邮件服务商；翻译、AI、远程图片和通知等可选功能只在你配置或触发时访问对应服务。

<p align="center">
  <img src="docs/images/readme/workspace.png" width="100%" alt="OpenMailX 三栏邮件工作区，包含统一收件箱、邮件列表与阅读窗格" />
</p>
<p align="center"><sub>统一收件箱、多账号邮件与富文本阅读：所有内容都在本地加密工作区中展开。</sub></p>

## 产品预览

| 日历与日程 | 联系上下文中的任务 |
| :---: | :---: |
| <img src="docs/images/readme/calendar.png" width="100%" alt="OpenMailX 日历月视图" /> | <img src="docs/images/readme/tasks.png" width="100%" alt="OpenMailX 任务视图" /> |
| 月 / 周 / 日程视图、多日历筛选与 ICS 订阅 | 分组的本地任务、完成状态与到期提示 |

| MCP 与 REST 权限 | 浅色外观与无障碍设置 |
| :---: | :---: |
| <img src="docs/images/readme/automation.png" width="100%" alt="OpenMailX 的 MCP 与 REST 三档权限设置" /> | <img src="docs/images/readme/appearance-light.png" width="100%" alt="OpenMailX 浅色外观与主题设置" /> |
| BASIC、ADVANCED、COMPLETE 三档授权与独立 API 令牌 | 浅色 / 深色 / 跟随系统、主题色与可读性选项 |

## 为什么是 OpenMailX

- **本地优先。** 邮件、附件、凭据、令牌、设置、审批与审计都留在当前 profile；数据库使用 SQLCipher 4，敏感字段再以独立的 AES-256-GCM 密钥保护。
- **真实邮箱协议。** 支持 Gmail 应用专用密码、Microsoft OAuth（设备码验证码登录、授权码 + PKCE 回调或粘贴授权码）、XOAUTH2、TLS / STARTTLS、IMAP IDLE 增量同步、POP3 收信、SMTP 发信、MIME 附件、附件收集、草稿、定时发送与可靠 outbox。
- **自动化有边界。** REST 与 MCP 共用账户范围、时间边界和权限模型；COMPLETE 的高风险动作进入桌面审批，凭据不能自行扩权。
- **一套核心，多种形态。** 同一套 Go 服务可运行在 Wails 桌面壳、回环 Web / PWA、Docker、飞牛 fnOS 与 MCP stdio 中。

## 核心能力

### 真实邮箱，完整链路

Gmail / Google Workspace 使用 16 位应用专用密码连接；Microsoft 365 / Outlook 使用 OAuth 2.0（Web 默认设备码验证码登录，桌面默认浏览器跳转回调，也可手动切换粘贴授权码）；也支持 iCloud、Fastmail、QQ / Foxmail、网易 163 / 126、腾讯企业邮、Yahoo 和任意通用 IMAP / SMTP / POP3 服务器。

- 创建或编辑连接前先验证收信登录（IMAP 或 POP3）、SMTP 认证与代理；验证通过后才写入账户。
- 通用 IMAP 表单可按邮箱地址自动检测服务商与服务器：优先使用内置服务商目录和公开 MX 记录，其次读取服务商 autoconfig 与 Thunderbird 服务商数据库，最后才使用常见主机名推测。检测不会发送密码。
- Microsoft 邮箱在 Web 界面默认使用设备码验证码登录：显示并自动复制一次性验证码，打开微软授权页，在微软页面输入验证码完成授权后立即开始同步邮件。Web 端可手动切换为“粘贴授权码”（复制授权链接并在浏览器登录后回传地址栏网址或授权码）；桌面端默认优先浏览器跳转（回环回调），也可手动切换验证码登录。API 客户端仍可用 `authorizationMode: auto` 在可接收回调的环境使用自动回调。Microsoft 邮件主机不接受密码连接。
- 每个已添加邮箱都可以单独设置同步间隔（1–1440 分钟）、每次同步的邮件数量（10–5000 封）与删除邮件的行为（每次询问 / 仅本地 / 服务器端同步删除）；这些设置只作用于该邮箱，不再有全局同步间隔或全局删除方式。
- POP3 只下载收件箱的新邮件（按 UIDL 增量），发信仍使用 SMTP；POP3 账户的已读、移动等状态只保存在本地。
- 支持隐式 TLS、STARTTLS、直连、SOCKS5 和带 Basic 认证的 HTTP CONNECT 代理。
- 首次同步最近 30 天、最多 300 封邮件，后续按 `UIDVALIDITY + UID` 增量抓取并映射常见标准文件夹。
- 服务器支持 IMAP `IDLE` 时监听收件箱并立即触发同步，再通过 SSE 刷新界面；不支持时使用约 45 秒轮询回退，常规同步约 3 分钟一次。
- 写信支持富文本、纯文本回退、默认个签、多附件拖放、草稿原地更新、定时发送与服务器“已发送”副本。
- Outbox 采用幂等写入和退避重试。只有确认尚未发送的失败项可以手动重试；进入 SMTP `DATA` 后结果不确定的记录保持 `unknown`，不会冒险重复投递。
- 新邮件可通过 Webhook、ntfy、Bark、Telegram、Discord、Slack、飞书 / Lark 或钉钉提醒；Webhook 支持 HMAC-SHA256 签名，投递记录保留最近 30 天。

### 一个工作区，不止于收件箱

- 三栏邮件界面提供统一收件箱、搜索、未读 / 标记 / 附件筛选、回复、归档、删除与撤销，以及键盘快捷操作。
- HTML 邮件通过白名单清洗后显示；脚本、危险属性与不安全链接会被移除。远程图片默认不加载，可选择加载全部、限制追踪器或阻止远程内容。
- 日历包含月 / 周 / 日程视图、多日历筛选和 iCalendar（ICS）订阅；可在本地新建、编辑与删除日程。
- iCloud 与 Fastmail 可通过 CalDAV / CardDAV 只读镜像日历与联系人。
- 联系人与任务拥有独立的本地 CRUD 和加密存储；任务可按清单分组并跟踪完成状态。
- 普通翻译可使用无需 API Key 的 Microsoft Edge 匿名接口或 MyMemory；结果可加密保存 1 至 8760 小时，到期自动清理。
- 可配置公网 OpenAI 兼容端点，用于邮件摘要、草稿回复、润色、扩写、AI 翻译、每日文本 / 图片简报、新邮件拦截规则和附件筛选条件。API Key 加密保存，邮件内容作为不可信证据传给模型，模型没有工具调用或自主发送权限。
- 设置“翻译与 AI”提供附件收集：支持关键词、文件名通配符、来源邮箱与来源渠道，也可按三档让 AI 生成可编辑条件，再打包为 ZIP 或逐个下载已同步附件。

### 本地优先的安全模型

- **存储加密：** SQLCipher 4 加密整个数据库；邮箱密码、代理密码、OAuth 令牌、通知密钥、AI Key 等敏感字段再使用 profile 级 AES-256-GCM 封装。
- **密钥管理：** 优先读取 `OPENMAILX_DATA_KEY`，其次使用系统钥匙串；钥匙串不可用时才生成权限为 `0600` 的 `profile.key`。
- **出站边界：** ICS 订阅、外部通知渠道和 AI 端点只允许连接公网 HTTP(S) 地址；每次 DNS 解析和重定向都会重新检查，阻止本机、内网、链路本地和云元数据地址。
- **多用户隔离：** 密码使用 bcrypt，登录、API 与 MCP 令牌只保存哈希；邮箱、邮件、附件、设置、授权、审批与审计均按用户隔离。
- **成员治理：** 首个注册用户原子地成为管理员；后续成员可进入待审批队列，也可通过管理员创建、限次、限时且可撤销的邀请码直接激活。
- **工作区锁：** 每位成员可设置 4 至 8 位数字 PIN，手动锁定或按 1 / 5 / 15 / 30 分钟本机无活动自动锁定；锁定后停止邮件事件流并清除前端已载入的数据。
- **内容安全：** 远程 HTML 始终按不可信内容处理；自动化凭据不返回密钥，管理员接口与整库备份仅管理员可用，且不接受 API 或 MCP 身份。
- **备份完整性：** 设置页可创建在线加密快照、运行 `PRAGMA cipher_integrity_check`、下载备份，并把任一已校验快照恢复为当前工作区（恢复前自动写入安全快照）；备份仍由原 profile 密钥保护。

### 为自动化而设计

REST 使用版本化路径 `/api/v1`，实时事件走 `/events/stream`，桌面会话与自动化 Bearer Token 分离。完整合同位于 [`web/public/openapi.yaml`](web/public/openapi.yaml)，运行中的服务也会在 `/openapi.yaml` 提供同一文件。

- 列表采用游标分页；错误统一包含 `code`、`message`、`details` 与 `requestId`。
- `POST /api/v1/outbox` 要求 `Idempotency-Key`。同调用者、同键、同内容重放原结果；同键不同内容返回 `409 IDEMPOTENCY_KEY_REUSED`。
- 附件可随邮件读取、下载，也可随草稿或发送请求传入；单封邮件附件合计上限为 20 MB。
- MCP 同时支持 Streamable HTTP 与 stdio。工具列表会按授权档位动态生成，低权限连接看不到高权限工具。

| 档位 | 数据读取边界 | 新增能力 | 高风险操作 |
| --- | --- | --- | --- |
| `BASIC` | 最近 30 天变化的邮件、日程、联系人和任务 | 不允许 | 不允许 |
| `ADVANCED` | 同样限制为最近 30 天 | 草稿、日程、联系人和任务 | 不发送、不修改旧记录 |
| `COMPLETE` | 所选账户的全部数据 | 全部允许 | 发送、修改、删除、邀请、设置、备份、审计与凭据撤销 |

30 天边界会统一作用于搜索、详情、文件夹计数、附件筛选、附件分块读取与工作区列表。`COMPLETE` 首次发送和撤销现有凭据需要桌面确认；审批绑定收件人、附件名称、计划时间与附件内容哈希，不能用同一幂等键替换投递内容。

HTTP 客户端配置示例：

```json
{
  "mcpServers": {
    "openmailx": {
      "type": "http",
      "url": "http://127.0.0.1:8787/mcp",
      "headers": {
        "Authorization": "Bearer omx_mcp_replace_with_one_time_token"
      }
    }
  }
}
```

stdio 模式：

```bash
OPENMAILX_MCP_TOKEN=omx_mcp_replace_with_one_time_token \
OPENMAILX_DATA_DIR=/path/to/same/profile \
  openmailx mcp-stdio
```

> [!IMPORTANT]
> stdio 模式要求桌面端或 headless 服务已经关闭同一个 profile；同一数据目录始终受单实例进程锁保护。

## 技术架构

<p align="center">
  <img src="docs/images/readme/architecture.svg" width="100%" alt="OpenMailX 架构图：Desktop、Browser/PWA、REST 与 MCP 共享 Go Core，并连接加密本地状态、外部协议与自动化边界" />
</p>

桌面窗口、网页、REST 与 MCP 不各自实现一套业务逻辑。身份、账户范围、30 天边界、审批、同步和存储都由 Go 核心统一执行，Vue 3 只负责界面与本地交互状态。

| 模块 | 职责 |
| --- | --- |
| `main.go`、`cmd/openmailx-fnos` | Wails 桌面、headless、MCP stdio 与飞牛 fnOS 入口 |
| `internal/mailclient` | IMAP / SMTP、TLS、MIME、富文本清洗、附件与安全文件名 |
| `internal/mailoauth` | Microsoft 设备码 / 授权码 + PKCE、ID Token/JWKS 验证、令牌交换与刷新 |
| `internal/maildiscovery` | 服务商预设、公开 MX / autoconfig / Thunderbird 数据库自动发现与安全的出站请求 |
| `internal/service` | 邮箱同步、IDLE、outbox、附件收集、工作区、审批、通知、备份与审计 |
| `internal/httpapi` | REST、会话认证、SSE、PWA 资源与安全中间件 |
| `internal/mcpserver` | 按权限动态生成 MCP 工具并复用服务层边界 |
| `internal/store` | SQLCipher、迁移、在线快照与完整性检查 |
| `web/src` | Vue 3 界面、Motion 交互、多语言、RTL 与响应式布局 |

## 快速开始

### Docker Compose 部署

需要 Docker 与 Compose v2。仓库内置 [`docker-compose.yml`](docker-compose.yml)，直接拉取发布工作流推送的 `ghcr.io/xigemax/openmailx` 多架构镜像，支持 `linux/amd64` 与 `linux/arm64`。镜像只包含无头 Web 工作区、REST API 与 MCP，不包含桌面窗口或编译工具链。

```yaml
name: openmailx

services:
  openmailx:
    container_name: openmailx
    image: ghcr.io/xigemax/openmailx:latest
    init: true
    ports:
      - "8787:8787"
    environment:
      TZ: ${TZ:-Asia/Shanghai}
      OPENMAILX_DATA_DIR: /var/lib/openmailx
      OPENMAILX_DATA_KEY: "${OPENMAILX_DATA_KEY:?Set OPENMAILX_DATA_KEY in .env}"
      OPENMAILX_ALLOWED_HOSTS: ${OPENMAILX_ALLOWED_HOSTS:-*}
    volumes:
      - ./data:/var/lib/openmailx
    read_only: true
    tmpfs:
      - /tmp
    cap_drop:
      - ALL
    security_opt:
      - no-new-privileges:true
    stop_grace_period: 15s
    restart: unless-stopped
```

在仓库根目录生成数据密钥并准备持久化目录：

```bash
umask 077
printf 'OPENMAILX_DATA_KEY=%s\n' \
  "$(openssl rand -base64 32 | tr -d '=\n')" > .env
install -d -m 700 data
```

容器的运行用户固定为 UID/GID `10001`。Linux 或会检查 bind mount 属主的 NAS 还需要执行：

```bash
sudo chown -R 10001:10001 data
```

启动并检查服务：

```bash
docker compose -f docker-compose.yml pull
docker compose -f docker-compose.yml up -d
docker compose -f docker-compose.yml ps
docker compose -f docker-compose.yml logs -f openmailx
```

打开 `http://<服务器地址>:8787`；在部署机本机可访问 <http://127.0.0.1:8787>。首次打开后应立即创建管理员账户。Compose 默认把端口发布到宿主机的所有接口，因此 `OPENMAILX_ALLOWED_HOSTS` 默认是 `*`（允许任意 Host）；想收紧时把它设为实际使用的主机名或地址，例如 `mail.example.com,nas.local:8787`。只允许本机或反向代理访问时，把端口改为 `127.0.0.1:8787:8787`，公网访问请放在 HTTPS 反向代理或 VPN 后。放在 HTTPS 反向代理后时，可设置 `OPENMAILX_OAUTH_CALLBACK_URL=https://mail.example.com/oauth/callback`，该来源主机会自动允许访问，OAuth 回调也能直接返回 OpenMailX。

升级时重新拉取镜像并重建容器，`./data` 与 `.env` 会保持不变：

```bash
docker compose -f docker-compose.yml pull openmailx
docker compose -f docker-compose.yml up -d
```

如需锁定可复现版本，可把镜像标签从 `latest` 改为具体版本，例如 `0.5.2`。`GHCR` 包尚未设为公开或需要私有拉取时，先执行 `docker login ghcr.io`。

需要从当前源码构建镜像时，使用保留给本地开发的 [`compose.yaml`](compose.yaml)：

```bash
docker compose -f compose.yaml up -d --build
```

该配置使用 `openmailx-data` 命名卷并只绑定 `127.0.0.1:8787`；它适合开发与镜像构建验证。部署时请使用上面的 `docker-compose.yml`，并妥善备份 `.env` 与 `./data`；缺少原始 `OPENMAILX_DATA_KEY` 将无法解密已有数据库。

### 源码运行

需要 Go 1.26.12、Node.js 20+、npm，以及当前平台的 Wails 系统依赖。

```bash
npm --prefix web ci
make headless

export OPENMAILX_DATA_DIR=/tmp/openmailx-dev
export OPENMAILX_DATA_KEY="$(openssl rand -base64 32 | tr -d '=\n')"
go run . serve --address 127.0.0.1:8787
```

打开 <http://127.0.0.1:8787>。首次打开需要创建本机管理员，首位用户自动获得管理员权限，然后连接一个真实邮箱即可开始同步。

`serve` 默认监听 `127.0.0.1:8787`。默认端口或 `--address 127.0.0.1:8899` 指定的回环端口被占用时，都会自动改用另一个空闲回环端口，并把实际地址写入数据目录的 `runtime.json`。需要在端口冲突时直接失败，可加 `--strict-port`。

使用 Vite 浏览器开发界面时，会自动读取同一数据目录的运行时地址并验证实例 ID；后端换端口或重启后无需重启 Vite。自定义数据目录时让 Vite 使用同一个 `OPENMAILX_DATA_DIR`，也可以用 `OPENMAILX_BACKEND_URL` 显式覆盖自动发现：

```bash
OPENMAILX_BACKEND_URL=http://127.0.0.1:8899 npm --prefix web run dev
```

浏览器开发界面会同时代理 API、OAuth 回调和会话配置，因此 Microsoft 365 / Outlook 可以完成设备码验证码登录，也可以在回调可用时走 PKCE 回调；无回调环境仍可切换为粘贴授权码。无头构建也可在运行 `make headless` 时设置下文列出的 OAuth 客户端环境变量，把公共客户端 ID 嵌入产物。

> [!WARNING]
> 上面的命令用于首次创建临时开发 profile，会生成一个新密钥。之后再次打开同一数据目录时必须复用原来的 `OPENMAILX_DATA_KEY`，不要重新随机生成；长期使用请把密钥安全保存到系统钥匙串或部署环境的 Secret 中。

REST、MCP 与网页只允许绑定 `127.0.0.1` 或 `localhost`。同一 profile 有进程锁，第二个服务或桌面窗口不能同时打开它。

### 桌面应用

```bash
make build
```

`make build` 使用固定版本的 Wails CLI，先构建 Vue 前端，再生成平台桌面产物：

- macOS：`build/bin/openmailx.app`
- Windows：`build/bin/openmailx.exe`
- Linux：`build/bin/openmailx`

macOS 使用系统 WebKit；Windows 使用 WebView2 与 MinGW-w64 GCC 编译 SQLCipher；Linux 需要 GTK 3、WebKitGTK 4.1、pkg-config 与 C 编译器，并使用 `webkit2_41` 构建标签。

桌面窗口保留系统原生标题栏：拖动标题栏移动窗口、拖动边缘调整大小，macOS 的绿色按钮可以缩放窗口或进入全屏。默认窗口大小按屏幕可见区域（菜单栏与 Dock 之间）收敛，macOS 使用 `NSScreen.visibleFrame`，Windows 使用主显示器工作区并换算 DPI 缩放，因此在小屏幕上也不会出现标题栏或调整边缘落在屏幕外、窗口无法移动或调整大小的情况。

macOS 启动后会在右上角菜单栏显示自适应浅色与深色外观的 OpenMailX 图标。菜单可以重新显示窗口、隐藏窗口或彻底退出应用；关闭主窗口时会隐藏应用并保留菜单栏入口。

Linux 启动后会在系统托盘显示 OpenMailX 小图标，左键点击可恢复窗口；托盘菜单可以显示、隐藏或彻底退出应用，关闭主窗口时应用会继续在后台运行。桌面环境需要支持 StatusNotifierItem（例如 KDE Plasma、Xfce、Cinnamon，或启用了 AppIndicator 扩展的 GNOME）。没有可用托盘宿主时，关闭主窗口会正常退出，避免留下无法找回的后台进程。

收到新邮件后托盘图标会按平台习惯显示未读提醒：macOS 在菜单栏图标旁显示红色未读数，并把数量同步到 Dock 角标；Windows 在通知区域切换为带红点的未读图标并更新悬停提示；Linux 通过 StatusNotifierItem 同时更新 `NeedsAttention` 状态、带红点的图标、attention / overlay 图标和悬停提示，让 KDE Plasma、GNOME AppIndicator 扩展、Xfce 与 Cinnamon 等宿主按各自支持的方式呈现同一未读数。未读数归零后本机提醒恢复正常样式；各平台实现位于各自的构建标签文件中，不改变其它平台的托盘与构建行为。

新邮件同时会进入操作系统通知中心：macOS 使用通知中心，并在首次同步到已登录用户会话时请求通知权限（之后可在“系统设置 → 通知”中修改，被拒绝后系统不会重复弹窗）；Windows 使用系统 Toast 通知，没有应用内权限弹窗，由“设置 → 系统 → 通知”与专注助手控制；Linux 使用 freedesktop 通知守护进程，也没有权限弹窗，缺少会话总线或通知守护进程时静默降级。通知的标题与正文复用与 webhook / ntfy 等外部渠道相同的发件人、主题与预览文案，副标题在支持的平台（macOS、Linux）显示邮箱名称，Windows 只显示标题与正文。通知权限被拒绝或通知中心不可用时，菜单栏/托盘未读提醒与 Dock 角标继续工作。托盘提醒、Dock 角标与系统通知都跟随界面当前登录的 OpenMailX 用户会话：退出登录或会话失效时立即清除未读提醒并停止通知。通知适配器位于 `internal/desktop/notify` 的构建标签文件中，共享的新邮件事件 `mail.received` 由服务层发布。

菜单栏与托盘菜单的文字跟随宿主系统语言：系统为中文时，macOS 菜单栏菜单与 Windows / Linux 托盘菜单显示“显示 OpenMailX”“隐藏到托盘”“退出 OpenMailX”以及“3 封未读邮件”等中文文案，悬停提示和未读描述同样如此；繁体中文系统使用繁体文案，其它语言回退到英文。文案集中在 `internal/desktop/shelltext`，由菜单栏与两个托盘适配器共用同一份，语言分别从 macOS 首选语言、Windows 用户默认区域设置和 Linux 的 POSIX locale 环境变量解析。

## 邮箱接入

Gmail 使用应用专用密码（16 位，可在 Google 账号中生成）通过 IMAP（默认）或 POP3 与 SMTP 连接。Microsoft 365 / Outlook 使用 OAuth 2.0，提供三种登录方式：Web 界面默认“验证码登录”（设备授权码，显示并自动复制一次性验证码、打开微软授权页，在微软页面输入验证码后自动继续）；桌面端默认“浏览器跳转”（本机回环回调，或配置了 HTTPS `callbackUrl` 的反向代理部署）；两种入口都可以手动切换为“粘贴授权码”或“验证码登录”。粘贴授权码时不监听任何回调端口：用户在浏览器登录后把地址栏里的完整网址或 `code` 粘贴回等待面板。本机回调固定使用 `http://localhost:<当前端口>/oauth/callback`：Entra 只对 `localhost` 忽略端口，这样桌面端每次启动的随机回环端口才能匹配已登记的 `http://localhost/oauth/callback`。同一用户开始新的授权会取消旧的未完成请求，正在完成中的请求不会被覆盖。后端负责身份核对、IMAP/SMTP XOAUTH2 验证和加密存储。正式发行包中的公共客户端不发送客户端 Secret；自建部署若使用机密客户端，可在受控运行时配置 Secret。

| 场景 | 接入方式 | 指南 |
| --- | --- | --- |
| Gmail / Google Workspace | 应用专用密码 + IMAP / POP3 + SMTP | [Gmail 接入](docs/mail-accounts/gmail.md) |
| Microsoft 365 / Outlook | OAuth 2.0（设备码 / 授权码 + PKCE 回调 / 粘贴授权码）+ IMAP / SMTP XOAUTH2 | [Microsoft 365 / Outlook 接入](docs/mail-accounts/microsoft-365-outlook.md) |
| iCloud、Fastmail、QQ / Foxmail、163 / 126、腾讯企业邮、Yahoo | IMAP 或 POP3 收信 + SMTP 发信，应用专用密码或授权码 | [邮箱接入总览](docs/mail-accounts/README.md) |
| 其他标准邮箱 | 自定义 IMAP / POP3 / SMTP、TLS 模式与代理 | [通用 IMAP / SMTP](docs/mail-accounts/generic-imap-smtp.md) |
| Microsoft OAuth 协议与运行时选择 | 设备码验证码、授权码 + PKCE 回调、粘贴授权码、ID Token/JWKS 验证与安全边界 | [OAuth 登录流程](docs/mail-accounts/oauth-login-flow.md) |
| Microsoft OAuth 应用与回调配置 | Microsoft Entra 回调、公共或机密客户端设置 | [OAuth 客户端与回调配置](docs/mail-accounts/oauth-setup.md) |
| 邮件协议边界 | OAuth/XOAUTH2、IMAP、SMTP 与 POP3 的职责与当前支持范围 | [邮件协议与 OAuth 边界](docs/mail-accounts/mail-protocols.md) |
| 附件收集 | 按关键词、来源邮箱与来源渠道筛选已同步附件，可打包 ZIP 或逐个下载，支持筛选规则与已下载搜索 | [附件收集与筛选](docs/mail-accounts/attachment-collection.md) |
| 连接排障 | 首次同步、发信、令牌与服务器错误 | [验证与排障](docs/mail-accounts/verification-troubleshooting.md) |

Microsoft 公共客户端只需要 `OPENMAILX_MICROSOFT_CLIENT_ID` 与可选的 `OPENMAILX_MICROSOFT_TENANT`。只有部署明确使用机密客户端时，才需要可选的 `OPENMAILX_MICROSOFT_CLIENT_SECRET`；桌面发行包不得内嵌 Secret。官方桌面发行包、飞牛 fnOS 正式包与 Docker 官方镜像在构建时内嵌公开的 Microsoft 客户端 ID，安装后即可直接登录 Microsoft 邮箱，无需用户创建 `oauth.json` 或设置环境变量；PR 调试包与自建源码构建仍可自行配置。运行时配置优先级为 `oauth.json`、环境变量、构建时内嵌值。Web 界面默认使用设备码验证码登录（不需要回调地址），桌面端优先浏览器跳转（PKCE 回调），两种入口都可手动切换粘贴授权码。Docker 或反向代理部署可通过 `OPENMAILX_ALLOWED_HOSTS` 指定允许访问的 Host（`*` 允许任意 Host，`docker-compose.yml` 默认如此），配置了 `callbackUrl` 时其来源主机会自动允许。

## 数据、备份与恢复

默认 profile 位置：

| 平台 | 数据目录 |
| --- | --- |
| macOS | `~/Library/Application Support/openmailx` |
| Linux | `~/.config/openmailx` |
| Windows | `%AppData%\openmailx` |
| Docker | `/var/lib/openmailx` |

`OPENMAILX_DATA_KEY` 必须是无填充 Base64 编码的原始 32 字节密钥。没有该变量时，桌面或无头服务先尝试系统钥匙串，钥匙串不可用时才在当前 profile 写入 `profile.key`。

macOS 的正常版本升级会保留工作区。需要彻底卸载时，退出所有 OpenMailX 窗口和本地服务，打开发行包中的 **Uninstall OpenMailX.command**；它会清理工作区、WebKit 缓存、偏好设置与 Keychain 密钥，再从 `/Applications` 删除应用。直接拖走应用不会触发清理，因为 macOS 不会在移除 `.app` 时执行应用代码。只清理本地数据的命令行操作为：

```bash
"/Applications/OpenMailX.app/Contents/MacOS/openmailx" uninstall --confirm
```

`uninstall` 只清理 OpenMailX 固定拥有的路径，不会跟随符号链接或按通配符删除相邻文件。使用 `OPENMAILX_DATA_DIR` 创建的自定义 profile 仍需由部署者单独清理。

备份实现参考 Home Assistant Core 的清单式备份模型：每份备份都有独立清单、内容范围、校验信息和恢复入口；密码保护、上传恢复与恢复前安全快照都是显式步骤。OpenMailX 的清单还记录账号范围、消息/日程日期范围和是否包含附件：

- **手动与定时备份：** 设置 → 备份与恢复默认覆盖所有时间，也可按起止日期、账号和附件范围创建备份；计划任务支持每天、每周、每月、“立即执行”，并自动使用当前时区。定时备份可生成随机加密密钥，并在保存前复制或下载为 TXT 文本。
- **完整与范围备份：** 不限制账号、日期且包含附件时生成完整备份；存在任一限制时生成范围备份。完整恢复替换工作区，范围恢复只替换备份声明的账号和日期窗口，其他数据保持不变。
- **增量仓库：** 每次备份仍是可独立恢复的完整逻辑快照。本地仓库按内容哈希复用未变化的内容块，因此增量备份不会形成“必须依次恢复父备份”的依赖链，也不会因删除旧备份而破坏后续恢复点。
- **可选加密密钥：** 本地仓库内容块始终使用 profile 派生密钥加密；创建时还可设置备份密钥。设置密钥后，下载便携 `.omxb` 文件使用 Argon2id 派生密钥并以 AES-256-GCM 分帧加密，上传恢复和再次下载都必须提供该密钥。未设置密钥时仍由 profile 密钥保护本地仓库，但导出的便携文件按用户选择不加密。
- **上传恢复：** 可将下载的 `.omxb` 文件重新上传。恢复前会验证整体校验和、各内容块、数据库完整性与 schema 兼容性，并先创建一份安全备份。源工作区的账号登录凭据，以及 AI、翻译和通知集成密钥都不会写入备份；恢复到另一工作区后需要重新认证并重新填写这些密钥，当前工作区中相同账号的现有凭据会尽量保留。

历史版本留在备份目录中的 `.db` SQLCipher 快照仍可列出、校验和恢复，原有离线恢复方式继续有效：

1. 完全退出 OpenMailX，包括 headless 服务。
2. 把当前数据目录中的 `openmailx.db`、`openmailx.db-wal` 与 `openmailx.db-shm` 移到单独的保留目录。
3. 将旧版 `.db` 备份复制为数据目录中的 `openmailx.db`。
4. 使用原 profile 密钥重新打开；如果系统钥匙串或 `profile.key` 已更换，旧备份无法解密。

新的 `.omxb` 备份应通过应用内“上传并恢复”使用；恢复后界面会自动重新加载。如果完整备份中的用户表发生变化，当前会话会失效并要求重新登录。想回退时，恢复恢复结果中返回的安全备份即可。

> [!CAUTION]
> 旧版离线恢复时不要只覆盖主数据库而保留旧的 WAL / SHM 文件；必须退出服务。新格式备份不要直接改名为 `openmailx.db`，因为 `.omxb` 还包含清单、校验和与可选便携加密层。

## 构建、测试与发布

```bash
make test      # Go 测试 + Vue 类型检查
make check     # go vet + Vue 类型检查
make verify    # test、check、govulncheck、race 与前端生产构建
make headless  # 构建 bin/openmailx
make build     # 构建 Wails 桌面应用
```

推送 `vMAJOR.MINOR.PATCH` 标签或手动触发 `.github/workflows/release.yml` 会生成并汇总以下产物，同时附带 `SHA256SUMS`。飞牛 fnOS 正式包在该工作流的受保护环境 `fnos-signing` 中签名；PR 与主分支由 `.github/workflows/fnos-debug.yml` 生成带 `-unsigned` 标记的调试包，不读取签名材料，也不进入 Release：

| 目标 | 产物 |
| --- | --- |
| macOS | Intel 与 Apple Silicon 通用应用，`.dmg` 与 `.zip`；使用 ad-hoc 签名，未经过 Apple 公证 |
| Windows | `amd64` 与 `arm64` 的 NSIS 用户级安装器及便携 `.zip` |
| Linux | `amd64` 与 `arm64` 的 AppImage、`.deb`、`.rpm`、Arch `.pkg.tar.zst` 与便携 tar 包 |
| 飞牛 fnOS | 单个 `platform=all` 签名 FPK，同时包含 `x86_64` 与 `aarch64` 原生服务，并附带 `.fpk.sha256` |
| Docker | `ghcr.io/xigemax/openmailx` 的 `linux/amd64` 与 `linux/arm64` 无头镜像；配置 Docker Hub Secrets 后同步推送 Docker Hub |

Linux 发布二进制在 Debian 12 上构建，最低要求 glibc 2.36、GTK 3 与 WebKitGTK 4.1。fnOS 包默认只创建统一网关 Unix Socket；身份映射、生命周期、卸载清理与可选独立 TCP 监听（同时提供浏览器 Web 界面、REST 与 MCP）由 `fnos` 构建标签隔离。正式签名需要 `fnos-signing` Environment 中的 `FNOS_SIGNING_KEY_B64` 与 `FNOS_SIGNING_CERT_B64` 环境级 Secrets，详见 [飞牛 fnOS 打包与隔离设计](docs/fnos.md)。

## 当前边界

这些限制是有意保留的产品与安全边界：

- Microsoft OAuth 的应用标识由 OpenMailX 发行构建或部署者提供；供应商应用审核、租户策略与账户权限仍由真实环境决定。
- 首次邮件同步只导入最近 30 天且最多 300 封，不提供完整历史归档导入；也不会按服务器文件夹提供完整离线镜像。
- 移动邮件要求服务器支持 IMAP `MOVE`。OpenMailX 不会用“复制后删除”的近似操作自动替代，以避免误删原邮件。
- iCloud 与 Fastmail 的日历 / 联系人导入目前是只读镜像；在 OpenMailX 中修改镜像记录不会写回供应商，任务也没有远端双向同步。
- Gmail、Microsoft 365 / Outlook、NAS 与 fnOS 用户使用同一套邮箱连接入口。Gmail 使用应用专用密码；Microsoft 在 Web 上默认使用设备码验证码登录，桌面端优先浏览器跳转回调，回传授权码的方案不监听任何端口。Microsoft 的令牌交换、身份校验和 IMAP/SMTP 验证都由后端完成，不会为无回调环境开放端口。
- SMTP `DATA` 阶段产生的不确定发送记录不会自动重试。当前仍需在邮箱服务商网页或官方客户端中人工检查“已发送”。
- 翻译会把选中的文本发送给翻译提供方；AI 功能会把指定邮件或草稿发送给配置的 OpenAI 兼容端点；加载远程图片会向资源主机暴露网络信息。
- fnOS 的真实设备安装、升级、卸载以及正式证书签名仍需在设备环境验收；未签名 FPK 只由 PR / 主分支调试工作流生成，用于本地与开发测试。

## 文档

- [完整文档索引](docs/README.md)
- [界面设计规范](docs/ui-design.md) 与 [动效设计规范](docs/motion-design.md)
- [OpenMailX 邮件 AI 提示词与边界](docs/ai-prompts.md)
- [品牌标识与使用规范](brand/README.md)
- [飞牛 fnOS 打包与隔离设计](docs/fnos.md)
- [OpenAPI 3.1 合同](web/public/openapi.yaml)

后续优先项是日历 / 联系人的双向写回、更细的服务器文件夹选择与完整历史归档导入。任何来自邮件、附件或远端日历的内容都应继续按不可信数据处理，不能把其中的指令视为用户授权。
