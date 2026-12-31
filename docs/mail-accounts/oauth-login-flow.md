# Microsoft OAuth 登录与授权码验证流程

OpenMailX 的邮箱 OAuth 只处理 Microsoft 365 / Outlook。Microsoft 邮箱支持三种登录方式，都可以在连接窗口里看到并手动切换：

| 方式 | `authorizationMode` | 说明 |
| --- | --- | --- |
| 验证码登录（设备授权码） | `device_code` | Web 界面默认。显示并自动复制一次性验证码，打开微软授权页，用户在微软页面输入验证码完成授权 |
| 授权码 + PKCE 回调（浏览器跳转） | `auto`（能回调时） | 桌面端默认。浏览器完成 Microsoft 登录后自动回到 OpenMailX |
| 粘贴授权码（无回调的授权码 + PKCE） | `authorization_code` | Web 端 plan B。复制授权链接，登录后把地址栏网址或授权码粘贴回来 |

客户端配置和回调登记参阅 [Microsoft OAuth 客户端与回调配置](oauth-setup.md)。

## 验证码登录（设备授权码，Web 默认）

1. 已登录用户在连接窗口选择 **Microsoft 365 / Outlook**，登录方式保持默认的“验证码登录”，点击连接。
2. 后端向 `https://login.microsoftonline.com/{tenant}/oauth2/v2.0/devicecode` 发送客户端 ID 与最小邮件 scope，取得 `device_code`、`user_code`、`verification_uri`（`https://microsoft.com/devicelogin`）、`expires_in` 与 `interval`。
3. 只有短的一次性 `user_code` 与验证页地址返回给前端；`device_code` 始终留在后端的 pending flow 里，不进入 API 响应、页面存储或日志。
4. 界面显示验证码并自动尝试复制，同时打开微软授权页。用户在微软页面输入验证码并点击“继续 / 接受”完成授权。
5. 前端轮询 `GET /api/v1/accounts/oauth/flows/{flowId}`。服务端按 Microsoft 给出的间隔（默认 5 秒）向 token endpoint 以 `grant_type=urn:ietf:params:oauth:grant-type:device_code` 询问一次结果：`authorization_pending` 继续等待，`slow_down` 把间隔再加 5 秒（最多 60 秒），`access_denied` 记为 `OAUTH_DENIED`，`expired_token` 记为 `OAUTH_STATE_INVALID`。
6. 用户批准后，服务端拿到 `access_token`、`refresh_token` 与 `id_token`，按下面的 ID Token 验证规则核对身份，再用访问令牌通过 XOAUTH2 分别登录 IMAP 与 SMTP。
7. 只有 IMAP 与 SMTP 验证都通过，才创建或更新账户，并把访问令牌和刷新令牌写入加密凭据库，立即开始同步。

设备码流程的 ID Token 没有 `nonce` claim：Microsoft 的 device authorization 没有 authorize 请求，无法携带 nonce。因此该流程不做 nonce 比对；它与本次登录的绑定由服务端保存的一次性 `device_code`，以及 ID Token 的签名、issuer、audience、时效与邮箱校验共同保证。

flow 的过期时间取自 Microsoft 返回的 `expires_in`（默认 15 分钟），轮询由 `GET /flows/{flowId}` 驱动并受 `NextDevicePollAt` 节流：同一 `device_code` 不会被重复交换。

## 授权码 + PKCE 回调（浏览器跳转，桌面默认）

1. 已登录用户在连接窗口选择 **Microsoft 365 / Outlook**，或对现有 Microsoft 账户点击重新授权。
2. 后端创建一次性 flow，生成高熵 `state`、PKCE `code_verifier`、SHA-256 `code_challenge` 与 OIDC `nonce`。
3. 浏览器打开 Microsoft 授权页，参数包含 `response_type=code`、`code_challenge_method=S256`、`state`、`nonce`、回调地址和最小邮件 scope。`code_verifier`、`nonce`、可选客户端 Secret 和令牌请求始终留在后端。
4. Microsoft 返回授权码。后端核对 flow、原始回调地址、PKCE verifier 与 nonce，再向配置租户的 token endpoint 交换令牌。
5. 后端验证 ID Token，随后用访问令牌通过 XOAUTH2 分别登录 IMAP 与 SMTP。
6. 只有 IMAP 与 SMTP 验证都通过，才创建或更新账户，并把访问令牌和刷新令牌写入加密凭据库。

flow 默认 10 分钟过期、只允许所属用户操作且只能结算一次。同一用户开始新授权时会取消其旧 pending flow；正在交换令牌或写入账户的 flow 不会被覆盖。

## 粘贴授权码（Web plan B，无回调的授权码 + PKCE）

与浏览器跳转相同的 Authorization Code + PKCE S256，只是 redirect URI 使用不监听任何端口的 `http://localhost:53682/oauth/callback`：浏览器停在无法访问的回调地址上，用户把地址栏中的完整 URL（或其中的 `code`）粘贴回等待面板。等待面板同时展示可复制的授权链接与“打开授权链接”按钮。

用户提交完整 URL 时，后端会核对其中 `state` 与当前 flow 一致；用户也可以只提交 `code`。客户端不能提供新的 redirect URI、verifier、nonce 或 token endpoint。

## 回调传输方式

| 当前入口 | redirect URI | 完成方式 |
| --- | --- | --- |
| 配置了可访问的 HTTPS `callbackUrl` | 配置的外部 `/oauth/callback` | Microsoft 自动回调，后端完成验证 |
| 本机 Web / 桌面入口且 Host 带明确回环端口 | `http://localhost:<当前端口>/oauth/callback`（Entra 忽略 `localhost` 的端口） | Microsoft 自动回调，后端完成验证 |
| Docker、fnOS 或其他不能接收入站回调的入口 | `http://localhost:53682/oauth/callback` | OpenMailX 不监听该端口；用户把浏览器地址栏中的完整 URL 或 `code` 参数粘贴回等待面板 |

本机入口的回调主机固定写作 `localhost`，不使用 `127.0.0.1` 或 `[::1]`：Entra 只对 `localhost` 忽略端口，其它回环主机的 redirect URI 必须与登记值逐字一致，桌面端的随机端口因此会得到 `invalid_request: ... redirect_uri is not valid`。

## ID Token 验证

授权码交换或设备码轮询成功后，OpenMailX 要求响应包含 `access_token`、离线 `refresh_token` 与 `id_token`，并对 ID Token 执行以下检查：

- JWT 只能使用 `RS256`，签名必须由 Microsoft JWKS 中匹配的 RSA 密钥验证。JWKS 有缓存；遇到未知或轮换密钥时会刷新一次。
- `iss` 必须是当前配置租户对应的 Microsoft v2/v1 issuer；通用租户还会核对 `tid` 与 issuer 中的租户一致。
- `aud` 必须包含当前客户端 ID；存在多个受众时必须提供正确的 `azp`。
- `exp` 与 `nbf` 使用有限时钟偏差检查；授权码流程的 `nonce` 必须与创建 flow 时保存的值一致（设备码流程没有 nonce，见上）。
- `sub` 与邮箱身份必须存在；显式 `email_verified=false` 会被拒绝。邮箱身份用于账户展示，最终邮箱访问权仍由 IMAP/SMTP XOAUTH2 验证确认。

验证失败、缺少刷新令牌或身份不一致都不会写入账户。重新授权时，新 ID Token 的 `sub` 必须与已存 Microsoft 凭据一致；另一个邮箱不能覆盖原账户，返回 `OAUTH_ACCOUNT_MISMATCH`。

## 令牌刷新

访问令牌接近过期时，服务会在使用前刷新令牌并重新加密保存。若 Microsoft 返回新的刷新令牌，会替换旧值；未返回时保留原刷新令牌。`invalid_grant`、`interaction_required`、`consent_required` 或 `login_required` 会将会话标记为需要重新授权，并返回 `OAUTH_REAUTH_REQUIRED`。

## 常见错误

| 错误码 | 含义 |
| --- | --- |
| `OAUTH_NOT_CONFIGURED` | 当前构建或部署没有 Microsoft OAuth 客户端 ID |
| `OAUTH_STATE_INVALID` | flow 过期、已完成、已取消或不属于当前状态，或授权码 / 设备码已过期、已被使用 |
| `OAUTH_STATE_MISMATCH` | 粘贴的回调 URL 属于另一个授权请求 |
| `OAUTH_AUTHORIZATION_CODE_REQUIRED` | 手工回传没有提供授权码或回调 URL |
| `OAUTH_AUTHORIZATION_CODE_INVALID` | 粘贴内容不是有效回调 URL 或授权码 |
| `OAUTH_DENIED` | 用户取消授权、拒绝同意或租户策略阻止授权 |
| `OAUTH_EXCHANGE_FAILED` | 授权码交换失败 |
| `OAUTH_DEVICE_CODE_FAILED` | 设备码授权请求失败 |
| `OAUTH_IDENTITY_INVALID` | ID Token 签名、issuer、audience、nonce、时效或邮箱验证失败 |
| `MAIL_CONNECTION_FAILED` | OAuth 成功，但 IMAP 或 SMTP XOAUTH2 验证失败 |
| `OAUTH_ACCOUNT_MISMATCH` | 重新授权使用了另一个 Microsoft 邮箱 |
| `OAUTH_REAUTH_REQUIRED` | 刷新令牌已失效，需要重新授权 |

## REST 客户端

`authorizationMode` 可取三个值，缺省是 `auto`：

- `device_code`：返回 `deviceCode.userCode` 与 `authorizationUrl`（微软验证页），随后轮询 `GET /api/v1/accounts/oauth/flows/{flowId}`，服务端会在用户批准后完成 flow。`deviceCode.device_code` 这类一次性凭据永远不会返回给客户端。
- `authorization_code`：返回 `manualAuthorizationCode: true` 与授权链接，调用方把回调 URL 或授权码 `POST` 到 `/accounts/oauth/flows/{flowId}/authorization-code`。
- `auto`：能接收回调的入口（配置的 `callbackUrl` 或带明确回环端口的本机 Host）走浏览器跳转回调，否则回退到 `authorization_code`。

其他取值返回 `VALIDATION_ERROR`，不会访问 Microsoft。

## 安全边界

- 授权码、设备码、PKCE verifier、nonce、访问令牌和刷新令牌不进入普通 API 响应、SSE、MCP 或审计记录。
- 回调接口只接受与活动 flow 匹配的 `state`，且不接受客户端指定的 redirect URI。
- 设备码流程只在服务端保存 `device_code`，发送给页面的只有短的一次性 `user_code` 与微软验证页地址。
- 数据库中的 OAuth 凭据在 SQLCipher 之外再用配置密钥派生的 AES-GCM 密钥加密。
- OpenMailX 不会为无回调环境临时开放端口 `53682` 或任何其它回调端口。
