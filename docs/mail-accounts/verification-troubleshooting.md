# 验证与排障

本文用于确认邮箱连接、OAuth 授权、同步和发信是否正确完成，并按错误码或症状定位问题。所有操作只处理当前 OpenMailX 数据目录与目标账户，不会删除服务商上的历史邮件。

## 连接前检查

### OAuth 邮箱

- Gmail 与 Microsoft 365 / Outlook 在连接窗口中可用。
- 系统默认浏览器或网页 / PWA 的当前浏览器可以访问供应商登录页。
- Gmail 已启用 IMAP；Microsoft 邮箱允许 IMAP，并按需要允许 SMTP AUTH。
- Gmail 或 Microsoft 的组织管理员没有禁止第三方邮件客户端或所需权限。
- OpenMailX 在授权期间保持运行。

普通用户不需要检查或选择回调环境。Gmail 默认使用应用专用密码；改用 OAuth 后由 OpenMailX 自动选择 PKCE 回调或授权码回传。Microsoft 在可接收回调时使用 PKCE 自动回调，没有可用回调时同样使用授权码回传。

### IMAP / SMTP 凭据

- 服务商的 IMAP 与 SMTP 服务已开启；
- 使用应用专用密码、客户端授权码或专用密码，而不是网页密码；Gmail 默认使用 16 位应用专用密码；
- 主机、端口、加密方式与服务商一致；
- 至少有一个 IMAPS / SMTPS 或合理的 STARTTLS 组合；
- 使用代理时，代理允许连接目标主机与端口，认证信息有效。

## 验收步骤

### 1. 连接验证

OpenMailX 先验证 IMAP 登录，再验证 SMTP 认证。通用表单的“测试连接”执行相同检查，但不会创建或修改账户。

- 只有两项都成功，账户才会被创建或更新。
- 失败时不会保存半有效的连接。
- OAuth flow 完成后，后端还会验证令牌身份、IMAP XOAUTH2 与 SMTP XOAUTH2。
- 使用 SOCKS5 或 HTTP CONNECT 时，IMAP 与 SMTP 都经过同一代理；代理凭据与邮箱凭据分别加密保存，且不由 API 返回。

### 2. 首次同步

进入“设置 → 账户与同步”，点击“立即同步”并确认：

- 状态从“正在同步”变为“已同步”，或显示明确错误；
- 最近同步时间更新；
- 能打开账户收件箱及服务器实际存在的文件夹；
- 首次只导入最近 30 天、最多 300 封，因此旧邮件缺失属于当前边界。

### 3. 发信

向当前账户或其他可接收地址发送一封无附件测试邮件，确认：

- 发送队列最终显示“已发送”；
- 收件人收到邮件；
- 服务商网页版“已发送”中存在副本；
- 主题、正文和附件可读。

若队列状态为 `unknown`，SMTP `DATA` 可能已被服务器接收，但最终响应丢失。先在服务商“已发送”或收件人处核对，不要立即重复提交。

### 4. 状态写回

对一封测试邮件切换已读或标记，再执行同步：

- 服务器支持该操作时，其他客户端应显示相同状态；
- 移动邮件要求服务器支持 IMAP `MOVE`；
- 服务器不支持 `MOVE` 时，OpenMailX 不通过复制后删除模拟，以免误删。

### 5. 令牌刷新与重新授权

OAuth 访问令牌在到期前两分钟内自动刷新。刷新成功后，同步与发信继续使用同一账户，无需重新打开浏览器。

刷新令牌被撤销、管理员取消授权或供应商要求重新登录时：

- 账户进入需要重新授权状态；
- 设置页显示“重新授权”；
- 新授权必须返回原供应商与原 subject；
- 另一个邮箱会触发 `OAUTH_ACCOUNT_MISMATCH`，不能覆盖旧账户。

### 6. 邮件通知

在“设置 → 通知”添加通道并执行测试。再让其他地址向账户发送一封新的未读邮件：

- 推送服务应收到约定的标题、发件人、主题与正文摘要；
- 投递状态最终变为 `sent`；
- 通用 Webhook 包含 `X-OpenMailX-Event: mail.received`；
- 配置签名密钥时，`X-OpenMailX-Signature` 为 `sha256=` 加请求体 HMAC-SHA256 十六进制摘要；
- 失败投递按次数上限与退避策略重试，停用通道后不再发送。

首次历史同步、已读邮件和草稿不会触发通知。

## 错误码

| 错误码 | 含义 | 处理方式 |
| --- | --- | --- |
| `OAUTH_NOT_CONFIGURED` | 当前构建或部署没有该供应商的客户端配置 | 部署者检查构建值、`oauth.json` 或环境变量，然后重启 |
| `OAUTH_AUTHORIZATION_CODE_REQUIRED` | 手工授权码等待面板没有收到有效回调 URL 或授权码 | 复制本次浏览器地址栏的完整 URL，或只复制其中 `code` 参数 |
| `OAUTH_AUTHORIZATION_CODE_INVALID` | 提交值无法解析或超过安全长度 | 清除输入后重新复制当前 flow 的授权结果 |
| `OAUTH_DENIED` | 用户在供应商页面拒绝授权，或供应商返回拒绝结果 | 重新开始并同意完成连接所需的权限 |
| `OAUTH_STATE_INVALID` | state 不存在、已过期、已取消、已使用，或与 flow 不符 | 取消旧面板并从头开始，在 10 分钟内完成 |
| `OAUTH_FLOW_IN_PROGRESS` | 后端已经开始兑换令牌或写入账户，或该用户已有正在完成中的授权 | 保持面板打开并等待结果，不要重复提交、取消或再开一个新的授权请求 |
| `OAUTH_START_FAILED` | 供应商拒绝创建新的授权请求 | 检查网络、客户端配置与供应商服务状态；持续失败时查看服务日志中的阶段并联系部署者 |
| `OAUTH_CLIENT_CONFIGURATION` | 供应商拒绝了 OAuth 应用、账户类型、scope 或当前授权模式 | 部署者检查客户端 ID、租户、权限、回调登记，以及 Microsoft 是否启用了所选模式 |
| `OAUTH_CONSENT_REQUIRED` | 当前账户或组织需要重新登录、补充同意或管理员批准 | 重新授权；组织要求管理员同意时，先由管理员完成批准 |
| `OAUTH_IDENTITY_FAILED` | 供应商返回的身份令牌无法证明本次登录的邮箱身份 | 从头重新授权；持续失败时检查回调登记、客户端配置和供应商端点 |
| `OAUTH_TOKEN_RESPONSE_INVALID` | 供应商没有返回可复用连接所需的凭据 | 重新授权并检查 client 类型、scope 与租户配置 |
| `OAUTH_PROVIDER_UNAVAILABLE` | 供应商限流或暂时不可用 | 稍后重新开始；持续失败时检查网络与供应商状态 |
| `OAUTH_EXCHANGE_FAILED` | 授权或令牌交换在未归入更具体分类的阶段失败 | 检查网络、客户端配置、回调登记、Microsoft 租户与授权策略；必要时重新开始 |
| `OAUTH_ACCOUNT_MISMATCH` | 登录身份与要重新授权的旧账户不同 | 选择原邮箱重新授权 |
| `OAUTH_REAUTH_REQUIRED` | 刷新令牌已撤销或明确失效 | 点击“重新授权” |
| `OAUTH_REFRESH_FAILED` | 供应商暂时未能刷新访问令牌 | 保留连接并稍后重试；持续失败时检查网络与供应商状态 |
| `MICROSOFT_DEVICE_CODE_ONLY` | 尝试用密码连接 Microsoft 邮件主机 | 使用 Microsoft OAuth 登录；确认 IMAP / SMTP 主机不是 Microsoft 邮件服务 |

通用 IMAP / SMTP 错误详情会给出失败阶段：

- `field = "imap"`：检查 IMAP 主机、端口、TLS、用户名与密码；
- `field = "smtp"`：检查 SMTP 主机、端口、隐式 TLS / STARTTLS、用户名与密码。

代理握手失败会归入对应阶段。先使用“测试连接”确认代理类型、地址、认证和出站规则。

## 按症状排查

### 浏览器完成授权后等待面板没有继续

1. 确认提供等待面板的 OpenMailX 服务仍在运行。
2. 有自动回调时，确认浏览器返回的是当前服务地址，回调主机与 API 监听的回环地址一致（`127.0.0.1` 与 `localhost` 不会混用），授权请求尚未过期。
3. 页面提示本地回调地址无法连接时，复制完整地址栏 URL 回到当前等待面板；不要只截取网页显示的文字。
4. Gmail 改用 OAuth 且无入站回调时，应出现“回调地址或授权码”输入框。
5. Microsoft 有可用入站回调时，应打开 PKCE 授权页并在完成后自动返回；无回调时（Docker、fnOS 等）应出现“回调地址或授权码”输入框。
6. 只有 REST 调用为 Microsoft 显式指定 `authorizationMode=device_code` 时，才会显示一次性 `user_code`。
7. 浏览器没有打开时，使用等待面板的“打开授权页”或备用 HTTPS 链接。

### 等待面板要求粘贴回调，但当前是 NAS 或 fnOS

这是无入站回调时 Gmail（OAuth）与 Microsoft 的正常自动路径。OpenMailX 使用不监听的回环 redirect URI，不开放任何端口。授权码仍发送到当前 OpenMailX 后端，并用该 flow 的 PKCE verifier 交换。

不要尝试在 NAS 上开放端口 `53682`；Gmail 也可以改用默认的应用专用密码连接。

### Microsoft 显示 `user_code` 后无法完成（REST 显式设备码）

1. 打开面板中的 Microsoft 验证页。
2. 输入当前面板显示的代码，而不是旧 flow 的代码。
3. 保持等待面板和服务运行。
4. 过期后取消并重新开始；不要重复使用已失效的 `device_code`。

### OAuth 成功但 IMAP 或 SMTP 失败

令牌有效不代表服务商允许对应协议。Gmail 可能未开启 IMAP；Exchange Online 或组织策略可能单独禁用 IMAP、SMTP AUTH 或第三方应用。管理员启用策略后重新授权。

不要通过关闭 TLS、填入网页密码或启用基本认证绕过策略。

### 浏览器提示应用或环境不安全

不要伪造 User-Agent、关闭供应商安全检查或复用自动化浏览器 profile。OpenMailX 优先使用正常注册的系统默认浏览器；只有默认浏览器启动失败时才使用受控兼容窗口。

受控窗口被供应商拒绝时，先确保系统默认浏览器可用。Microsoft 设备验证页与无监听授权码流程始终使用普通外部页面；自动回调被供应商拒绝时，应检查应用登记，而不是改用密码或关闭安全策略。

### 应用专用密码或授权码被拒绝

- 确认服务商已开启 IMAP / SMTP；
- 生成新的应用专用密码或客户端授权码；
- 确认用户名与邮箱域名或企业账户格式一致；
- 确认没有误填网页密码；
- 删除旧凭据后重新连接，或编辑账户并替换两个密码字段。

### 同步卡住或超时

1. 检查 DNS、网络与防火墙能否访问 IMAP 端口；
2. 检查供应商是否要求 VPN、受管理网络或 IP 白名单；
3. 点击“立即同步”查看最近错误；
4. 确认主机、端口与 TLS 模式没有错配；
5. 使用代理时确认其允许连接 IMAP 与 SMTP 目标端口。

### 发信失败

1. 确认保存连接时 SMTP 已经验证成功；
2. 检查收件人、发信频率、大小和附件限制；
3. 对 `unknown` 发送记录先核对服务商“已发送”，不要盲目重试；
4. OAuth 账户提示需要重新授权时，先完成授权。

## 维护者验证

项目使用本地 TLS IMAP / SMTP 服务、OAuth 授权与令牌端点，以及可控时钟覆盖：

- Gmail 与 Microsoft 的 state、nonce、PKCE S256、授权码交换和 ID token 校验，以及 Microsoft 设备码授权；
- Gmail 与 Microsoft 有回调时的自动流程选择、无回调时的授权码回传，以及 REST 显式授权模式校验；
- 无回调 Gmail 授权码回传、Microsoft 自动授权码回传、固定 redirect 校验和 Microsoft 显式设备码；
- Microsoft 密码连接被拒绝；
- 设备码后台轮询、`slow_down`、取消、服务关闭和终态 SSE；
- SSE 不包含设备码、访问令牌或刷新令牌；
- IMAP / SMTP XOAUTH2、令牌刷新与回退状态；
- 跨用户访问拒绝、state 重放、授权码重放和重新授权 subject 校验；
- OAuth 凭据不进入普通 API、MCP、SSE 或明文数据库；
- 密码连接的 TLS / STARTTLS、IMAP `ID`、POP3 UIDL 增量收信、代理、同步与 SMTP outbox。

常用检查命令：

```bash
go test ./...
go test -race ./internal/service ./internal/httpapi ./internal/mailoauth
go vet ./...
npm --prefix web test
npm --prefix web run build
```

自动化测试不包含真实邮箱凭据，也不能替代供应商应用审核、实际管理员同意或真实账户上的同步与发信验收。
