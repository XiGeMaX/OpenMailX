<h1 align="center">
  <img src="brand/openmailx-horizontal.svg" alt="OpenMailX" width="420" />
</h1>

**OpenMailX** 是一个本地优先的邮件、日历、联系人与任务工作区。桌面窗口、托盘兼容的 headless 服务、REST API 和 MCP 服务共享同一个 Go 核心；界面使用 Vue 3，数据保存在本机加密的 SQLCipher 数据库中。

项目参考了 [Wino Mail](https://github.com/bkaankose/Wino-Mail) 的产品方向与 [OpenMail 文档](https://docs.openmail.sh/) 的开放接口思路，但代码、界面和素材均为独立实现，不包含 Wino Mail 的 GPLv3 源码或素材。本项目采用 Apache-2.0 许可证。

品牌名与字标固定写作 **OpenMailX**；命令、模块、包名、文件名和协议字段继续使用兼容的技术标识 `openmailx`。完整标识文件与使用规范见 [brand/README.md](brand/README.md)。

## 当前可运行范围

- 主流邮箱接入：Gmail 与 Microsoft 365 / Outlook 使用 OAuth 2.0 Authorization Code + PKCE，并通过 IMAP / SMTP XOAUTH2 收信与发信；iCloud、Fastmail、QQ / Foxmail、163、126、腾讯企业邮和 Yahoo 等使用 IMAP / SMTP 与应用专用密码。
- 连接校验与代理：创建或编辑时先验证 IMAP 登录与 SMTP 认证，验证通过后才写入账户；支持隐式 TLS（默认 993/465）与 STARTTLS（默认 143/587）。连接可使用直连、SOCKS5 或带 Basic 认证的 HTTP CONNECT 代理，并可先点击“测试连接”验证服务器与代理配置而不保存账户。
- 凭据保护：邮箱密码、代理密码与 OAuth 令牌均用 profile 密钥派生的独立 AES-256-GCM 密钥二次加密后写入 SQLCipher；REST 与 MCP 永不返回密码。断开账户会立即清除凭据并停止同步与发信。
- 后台同步与实时收信：首次抓取最近 30 天、最多 300 封邮件，按 UIDVALIDITY + UID 做后续增量同步；映射收件箱、已发送、草稿、归档、垃圾邮件与废纸篓，并在服务器支持 MOVE 时写回已读、标记、移动操作。IMAP 服务器支持 IDLE 时登录后保持收件箱监听，发现新邮件立即触发增量同步并通过 `thread.updated` SSE 让界面即时刷新；不支持 IDLE 时自动使用轮询回退。
- 可选日历与联系人镜像：Gmail 使用 Calendar / People API，Microsoft 365 与 Outlook 使用 Microsoft Graph；iCloud 与 Fastmail 使用 CalDAV / CardDAV。连接时可按数据域选择，同步只刷新带远端映射的记录，不会覆盖本地手工创建的数据。
- 邮件通知：增量同步发现新的未读收件箱邮件后，可向通用 Webhook、ntfy、Bark、Telegram、Discord、Slack、飞书 / Lark 或钉钉发送通知。Webhook 可用 `X-OpenMailX-Signature` 校验 HMAC-SHA256 签名；忽略首次历史同步，通道密钥与投递正文加密保存，后台异步投递并自动退避重试。
- 真实发信与定时发送：SMTP 投递纯文本或 `multipart/alternative`（纯文本 + 安全 HTML）邮件及 Base64 附件，生成标准 MIME、Message-ID、In-Reply-To/References，并向服务器“已发送”追加副本；本地工作区仍可直接离线收发演示邮件。发送队列支持 30 秒至 30 天内的定时发送，尚未发出的定时邮件可在发送队列中取消，已投递记录不可撤销。
- 可靠发送队列：失败采用退避重试；只有服务器明确拒绝或确定尚未发送的记录允许手动重试。SMTP DATA 阶段结果不确定时标记为 `unknown`，禁止自动重发，必须先检查服务器“已发送”。
- 富文本编辑与个签：写信支持粗体、斜体、下划线、列表、引用、链接与清除格式；正文同时保存安全 HTML 与纯文本回退。设置页可维护默认个签，每封邮件可勾选是否附带。收到的 HTML 邮件会在白名单清洗后显示，脚本、样式、框架、事件属性与危险链接协议始终会被移除；远程图片默认不加载，并可在“设置 → 安全与 PIN”选择“加载所有内容”“限制追踪器”或“阻止远程内容”。追踪器限制依据图片尺寸和常见追踪地址进行启发式识别；加载远程图片会把浏览器 IP 地址和网络信息暴露给发件人的资源主机，单封邮件可临时允许一次远程内容。
- 附件闭环：收件附件随邮件保存到加密数据库并可从阅读器下载；写信支持多文件选择、拖放、移除与合计 20 MB 附件。草稿会连同正文、收件人与附件一起保存到加密数据库，可重新打开后原地更新，发送成功后对应草稿自动移除；关闭写信页时会先自动保存草稿。
- 账户与同步界面：显示服务器、TLS 模式、最近同步、下次同步与错误；支持立即同步、编辑重连、断开确认，以及发送队列的定时时间、失败重试、取消和 `unknown` 风险说明。
- 三栏邮件工作区、多账号统一收件箱、搜索、筛选、富文本阅读、标记、归档、删除撤销、回复、草稿编辑与发送队列。
- 日历月/周/日程视图，联系人管理和任务管理；编辑、删除和创建均通过 REST 写入加密 SQLite。
- 普通翻译与结果保存：默认使用微软 Edge 匿名网页翻译接口，无需账户、API Key 或区域，也可切换至 MyMemory；该匿名接口可能限流或调整。默认结果语言首次跟随界面语言，手动选择后固定，并可把加密结果保留 1 至 8760 小时，到期后自动清理。
- 首次启动、引导页、演示工作区、浅色/深色/系统主题、减少动态、减少透明与高对比模式。
- 多用户本机账户：首个注册用户自动成为管理员并接管已有单用户数据；后续开放注册进入待审批队列，管理员可批准或拒绝。
- 自定义邀请码：管理员可输入自定义代码或自动生成随机码，并设置用途备注、使用次数、到期时间或随时撤销；有效邀请码注册后直接激活。
- 用户隔离：每位成员拥有独立邮箱、文件夹、设置、MCP 授权、API 令牌、桌面审批与活动记录；API/MCP 凭据继承创建者边界，管理员接口和整库备份仅管理员可访问。
- PIN 工作区锁：每位成员可设置 4 至 8 位数字 PIN，手动立即锁定或在 1/5/15/30 分钟无本机活动后自动锁定；忘记 PIN 时可通过当前本地账户密码重设。
- 流式 REST 接口、OpenAPI 3.1 合同、SSE 事件流、API 令牌、MCP Streamable HTTP 与 stdio。
- MCP 三档权限、账户范围快照、COMPLETE 风险确认、备份选择、桌面审批队列和本机审计。
- SQLCipher 4 加密、系统钥匙串优先的配置密钥、错误密钥拒绝、在线备份、备份校验与下载。
- macOS、Windows、Linux 使用同一 Wails 桌面壳与同一套核心代码。

### 可用版明确边界

- Gmail 与 Microsoft 365 / Outlook 的 OAuth 需要部署者自行注册客户端，并通过数据目录中的 `oauth.json` 或环境变量提供客户端配置。OpenMailX 不内置共享供应商密钥；真实邮箱仍需要用户自己在浏览器中完成一次授权。
- 自动化验证使用本地 TLS IMAP / SMTP 与本地 OAuth 夹具，覆盖 PKCE、XOAUTH2 收信/发信、令牌刷新、重新授权与错误拒绝；供应商侧应用审核、租户策略和具体账户权限仍由实际部署环境决定。
- 日历与联系人的供应商同步目前是只读镜像：Gmail、Microsoft 365 / Outlook、iCloud 与 Fastmail 可导入和刷新远端记录，但在 OpenMailX 中修改镜像记录不会写回供应商。任务同步、其他 IMAP 服务商的自动发现和 DAV 写回尚未接入。
- 同步只映射常见标准文件夹，首次只导入最近 30 天，不提供完整历史归档导入。服务器支持 IDLE 时新邮件实时触发同步，不支持时约 45 秒轮询回退；常规增量同步仍按 3 分钟节奏运行。
- 移动邮件要求服务器宣告支持 IMAP MOVE；不会用可能误删原邮件的复制加删除退路自动替代。
- `unknown` 发送状态不会自动重试，也不会伪造已发送记录。应用会保留风险提示，但当前仍需用户在邮箱服务商网页或官方客户端中人工确认。
- SQLCipher 备份可创建、校验和下载，恢复仍按下文的离线步骤执行。

这些边界意味着 OpenMailX 0.2 已可用于 OAuth 邮箱及标准 IMAP/SMTP 邮箱的日常收信、阅读、附件与发信，并可只读镜像常见服务商的日历与联系人，但还不是覆盖 DAV 协作写回的完整 Wino Mail 替代品。

## 快速运行

需要 Go 1.26、Node.js 20+、npm，以及 Wails 对应平台的系统依赖。前端已经嵌入 Go 二进制。

```bash
npm --prefix web ci
make headless
./bin/openmailx serve --demo --address 127.0.0.1:8787
```

打开 `http://127.0.0.1:8787`。首次在终端启动 headless 服务时建议显式提供 32 字节密钥：

```bash
export OPENMAILX_DATA_DIR=/tmp/openmailx-dev
export OPENMAILX_DATA_KEY="$(openssl rand -base64 32 | tr -d '=\n')"
go run . serve --demo --address 127.0.0.1:8787
```

首次打开网页或桌面窗口时需要注册本机管理员。首位用户自动获得管理员权限；后续成员可提交注册等待管理员批准，也可以在注册时填写管理员创建的邀请码直接激活。升级前已有的单用户数据会由首位管理员接管。

`OPENMAILX_DATA_KEY` 使用无填充 Base64 编码的原始 32 字节密钥。没有环境变量时，桌面服务先把配置密钥保存到系统钥匙串；系统钥匙串不可用时才写入权限为 `0600` 的 `profile.key`。默认数据目录分别是：

- macOS：`~/Library/Application Support/openmailx`
- Linux：`~/.config/openmailx`
- Windows：`%AppData%\openmailx`

桌面模式：

```bash
make build
```

`make build` 使用项目固定版本的 Wails CLI（首次运行会自动下载），输出位于 `build/bin/`：macOS 为 `openmailx.app`（应用显示名为 `OpenMailX`），Windows 为 `openmailx.exe`，Linux 为 `openmailx`。

同一数据目录有进程锁，第二个服务或桌面窗口不能同时打开同一 profile。REST 与 MCP 只允许绑定 `127.0.0.1` 或 `localhost`。

## 邮箱接入与验证

- Gmail 与 Microsoft 365 / Outlook：在“连接邮箱账户”中选择对应来源，使用系统浏览器完成 OAuth 授权。部署者先按 [OAuth 客户端配置](docs/mail-accounts/oauth-setup.md) 准备自己的客户端。
- 应用专用密码邮箱：在“IMAP / SMTP 邮箱”中选择 iCloud、Fastmail、QQ / Foxmail、163、126、腾讯企业邮或 Yahoo，生成应用专用密码后连接。服务商网页设置步骤见 [邮箱接入教程](docs/mail-accounts/README.md)。
- 通用服务器：使用 [通用 IMAP / SMTP 指南](docs/mail-accounts/generic-imap-smtp.md) 填写主机、端口、加密方式和用户名；受限网络可配置 SOCKS5 或 HTTP CONNECT 代理，并用“测试连接”先验证。
- 邮件提醒：在“设置 → 通知”添加 Webhook 或推送通道，启用后可发送测试通知并查看最近 30 天的投递结果。
- 连接后按 [验证与排障](docs/mail-accounts/verification-troubleshooting.md) 检查首次同步、测试发信、令牌刷新和错误提示。

## 构建

```bash
make build
make headless
```

桌面包由 Wails v2 构建，headless 服务产物位于 `bin/openmailx`。Linux 构建需要 GTK 3、WebKitGTK 4.1、pkg-config 与 C 编译器；macOS 使用系统 WebKit；Windows 使用 WebView2 配合 MinGW-w64 GCC 编译 SQLCipher。

CI 在 macOS、Windows 和 Linux 上分别构建完整桌面程序。`.github/workflows/release.yml` 可手动触发或推送 `v*` 标签，产出 macOS 通用 `.app` 压缩包与 DMG、Windows 可执行文件与 NSIS 用户级安装器，以及 Linux 可执行文件压缩包。发布包尚未配置开发者签名、公证或企业发布证书，正式分发前需要在仓库 Secrets 中接入对应签名材料。

可用检查：

```bash
make verify
```

## MCP

先在桌面端“设置 → MCP 与访问”创建连接。三档权限都由服务端强制执行：

| 档位 | 内容读取 | 新增 | 主动操作和管理 |
| --- | --- | --- | --- |
| `BASIC` | 只读最近 30 天变化的邮件、日程、联系人和任务 | 不允许 | 不允许 |
| `ADVANCED` | 同样限制为最近 30 天 | 草稿、日程、联系人、任务 | 不发送、不修改旧记录 |
| `COMPLETE` | 所选账户的全部数据 | 全部允许 | 发送、修改、删除、邀请、设置、备份、审计和凭据撤销 |

30 天过滤统一作用于列表、搜索、详情、文件夹计数、附件筛选与附件内容读取、日程、联系人和任务。MCP 的 `openmailx_read_attachment` 按最多 64 KiB 的 Base64 分块返回附件，并延续同一账户范围与时间边界，避免把大附件一次塞入模型上下文。COMPLETE 首次发送会进入桌面审批；审批卡显示收件地址、CC/BCC、附件名称、计划发送时间和正文摘要，批准同时绑定附件内容哈希，不能用同一幂等键替换任何投递内容。审批记录只保留附件名称、类型、大小和 SHA-256，不保留附件二进制。撤销现有 MCP/API 凭据也需要桌面批准。新建 MCP 授权和 API 令牌始终只在桌面端进行，COMPLETE 连接不能自行铸造新凭据，这是防止权限自我升级的硬边界。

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

stdio 模式要求桌面/服务已关闭该 profile，因为同一数据目录使用单实例锁。

## 多用户与访问控制

- 密码只保存 bcrypt 哈希，登录会话令牌只保存 SHA-256 哈希；会话默认 30 天有效并可在退出时立即撤销。
- 首个注册事务原子地产生管理员，避免并发注册产生两个首位管理员。
- 普通用户只能在管理员批准后或使用有效邀请码时激活；邀请码可自定义、限次、定时过期和撤销。
- 所有邮箱及其邮件、附件、日历、联系人、任务都按 `accounts.owner_user_id` 做服务端归属检查；设置、令牌、授权、审批和审计记录直接按用户隔离。
- MCP/API 令牌只能看到创建者拥有的账户快照。管理员审批与成员管理接口不接受 API 或 MCP 凭据。
- 备份包含整个加密数据库，因此创建、校验、下载与备份列表仅对管理员开放。
- PIN 只保存 bcrypt 哈希，解锁状态按用户会话隔离；受保护请求在锁定时返回 `423 PIN_LOCKED`，SSE 在工作区锁定时停止发送邮件事件。
- 自动锁定以本机键盘、指针和滚动活动续期，服务端同时独立检查租约。手动锁定或收到 423 后，前端立即停止事件流并清除已载入的邮件、联系人、任务与设置数据。
- 忘记 PIN 只允许通过当前本地账户密码重设，并只解锁当前会话。连续五次错误 PIN 会触发五分钟限速；API/MCP 自动化令牌保持独立，不受桌面 PIN 锁影响。

## REST 与 OpenAPI

桌面网页使用每次启动生成的 `X-OpenMailX-Session` 证明本机访问，再通过 `X-OpenMailX-User-Session` 携带登录会话；自动化使用 `Authorization: Bearer omx_...` API 令牌。完整合同位于 [web/public/openapi.yaml](web/public/openapi.yaml)，运行中的服务在 `/openapi.yaml` 提供同一文件。

错误统一返回：

```json
{
  "error": {
    "code": "IDEMPOTENCY_KEY_REUSED",
    "message": "The idempotency key was used for a different message.",
    "details": null,
    "requestId": "req_..."
  }
}
```

`POST /api/v1/outbox` 要求 `Idempotency-Key`。键按调用者隔离，使用数据库唯一约束原子抢占；同调用者同键同内容重放原结果，同键不同内容返回 `409`。请求支持 `bodyHtml`、用于发送后移除草稿的 `draftId` 与 `attachments`（Base64），附件解码后合计不得超过 20 MB。`POST /api/v1/drafts` 同样支持 `bodyHtml` 与附件，并可在提供 `draftId` 时原地更新已有草稿。桌面专用的账户连接管理与连接测试、通知通道管理、bootstrap、demo seed、发送重试与取消、和全局 SSE 不接受 API/MCP 令牌。`DELETE /api/v1/outbox/{outboxId}` 仅取消仍处于 `queued` 且发送时间在未来的定时邮件，其余情况返回 `OUTBOX_NOT_CANCELABLE`。附件下载和普通邮件读取仍强制账户范围与 MCP 30 天边界。

## 备份与恢复

设置页可创建在线 SQLCipher 快照，随后立即用相同 profile 密钥解锁并运行 `PRAGMA cipher_integrity_check`。下载得到的是仍加密的 `.db` 文件，不包含配置密钥。

离线恢复会替换当前工作区，务必先保留现状：

1. 完全退出 OpenMailX，包括服务进程。
2. 把当前数据目录中的 `openmailx.db` 及其 `-wal`、`-shm` 文件移到单独的保留目录。
3. 将从设置页下载的加密备份复制为数据目录中的 `openmailx.db`。
4. 确认使用原 profile 密钥重新打开；若已更换系统钥匙串或 `profile.key`，旧备份无法解密。

不要只覆盖主文件而保留旧 WAL/SHM 文件。

## 项目结构

- 根目录 `main.go`：Wails 桌面、headless、MCP stdio 入口和单实例运行时。
- `internal/store`：SQLCipher、自动迁移、在线备份与完整性检查。
- `internal/mailclient`：标准 IMAP/SMTP 会话、TLS/STARTTLS、MIME 编解码、富文本清洗、附件与安全文件名。
- `internal/mailoauth`：Gmail / Microsoft OAuth 客户端配置、PKCE、令牌交换与刷新、身份校验。
- `internal/service`：账户范围、30 天边界、邮件/日历/联系人/任务、审批、设置和审计。
- `internal/service/mailbox.go`、`sync.go`、`writeback.go`、`smtp.go`：连接保险箱、增量同步、IMAP IDLE 实时监听、写回与 outbox 状态机。
- `internal/httpapi`：REST、会话认证、SSE、静态前端和安全中间件。
- `internal/mcpserver`：按授权动态生成 MCP 工具，不向低权限连接暴露高权限工具定义。
- `web/src`：Vue 3 界面、Motion 交互、REST/SSE 客户端与响应式布局。
- `web/public/openapi.yaml`：公开 REST 合同。

## 下一阶段

后续优先项是 CalDAV/CardDAV 与供应商 API 的双向写回、完整历史归档导入和更细的服务器文件夹选择。任何邮箱服务器返回的内容仍按不可信数据处理，不能把邮件正文里的指令视为用户授权。
