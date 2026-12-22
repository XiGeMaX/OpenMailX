# OAuth 登录流程

本文说明 OpenMailX 如何根据当前入口能力自动选择 Gmail 与 Microsoft 的 OAuth 流程。普通用户连接邮箱时不需要选择环境或授权模式；维护者配置客户端和回调时参阅 [OAuth 客户端与回调配置](oauth-setup.md)。

## 流程边界

OpenMailX 使用 OAuth 取得邮箱访问令牌，再通过 XOAUTH2 登录 IMAP 与 SMTP。OAuth 本身不传输邮件，具体协议职责见 [邮件协议与 OAuth 边界](mail-protocols.md)。

一次 OAuth 登录由后端创建的 flow 表示。flow 绑定当前用户、待创建或重新授权的账户以及本次表单参数，默认在 10 分钟后过期。一个 flow 只完成一次，授权码、设备码、PKCE verifier 和身份 nonce 只在服务端使用。

## 自动选择

自动选择发生在每次开始授权时，不保存为全局设置，也不会从其他 flow 继承。入口能力来自当前 HTTP 请求，而不是客户端声明的模式。

| 当前入口 | Gmail | Microsoft 365 / Outlook |
| --- | --- | --- |
| 配置了可访问的公网 HTTPS `callbackUrl` | Authorization Code + PKCE S256，自动回调 | Authorization Code + PKCE S256，自动回调 |
| 当前入口能接收动态回环回调 | Authorization Code + PKCE S256，自动回调 | Authorization Code + PKCE S256，自动回调 |
| 当前入口不能接收任何入站回调 | Authorization Code + PKCE S256，无监听回环重定向，用户回传授权结果 | Device Authorization Grant，显示一次性 `user_code` |

Gmail 受限邮件权限不允许使用 Google Device Authorization Grant，因此无回调时使用授权码回传，而不使用设备码。Microsoft 同时支持 PKCE 与设备授权，因此无回调时自动选择不依赖入站连接的设备码。

OpenMailX 不会为了获得回调而临时开放网络端口。没有可用回调的平台只改变授权传输方式，不改变用户需要完成的邮箱登录目标，也不改变后续 IMAP/SMTP XOAUTH2 验证和加密存储。

## Authorization Code + PKCE

这条流程用于两个供应商在存在可信回调时，以及 Gmail 的无回调自动路径。

### 参数与归属

开始授权时，后端生成：

- 高熵 `state`，作为 flow ID 并防止跨请求混淆；
- 随机 PKCE verifier；
- SHA-256 verifier challenge；
- 随机身份 nonce；
- 当前供应商、账户参数、代理和同步能力。

授权 URL 只包含 `state`、challenge、`code_challenge_method=S256`、redirect URI 和所需 scope。PKCE verifier、nonce、可选客户端 Secret 与 token endpoint 请求始终留在后端。

Gmail 请求 `openid email https://mail.google.com/`，并按用户选择追加只读日历或联系人范围。Gmail 授权 URL 设置 `access_type=offline` 与 `prompt=consent`。Microsoft 请求 `offline_access openid email profile`、`IMAP.AccessAsUser.All` 与 `SMTP.Send`，并按用户选择追加只读 Graph 范围。

### 自动回调

1. 浏览器打开供应商授权页。
2. 用户登录并同意本次请求的权限。
3. 供应商把浏览器重定向到当前 flow 的回环地址或部署配置的 HTTPS 回调。
4. OpenMailX 校验 `state`、错误参数与 flow 状态，只接受仍为 `pending` 且属于当前用户的 flow。
5. 后端使用保存的 redirect URI、PKCE verifier 与 nonce 向供应商交换令牌。
6. 后端验证 ID token 的签名、签发者、受众、时效、nonce 与邮箱身份。
7. 后端使用访问令牌测试 IMAP 和 SMTP 的 XOAUTH2 登录。
8. 两项验证成功后，才创建或更新账户，并把令牌加密写入数据库。

授权回调不会在创建账户前向客户端返回访问令牌或刷新令牌。

### 无入站回调的授权码回传

当当前入口不能接收回调时，后端仍创建正常的 Authorization Code + PKCE flow，只把 redirect URI 改为不监听的固定回环地址：

- Gmail：`http://127.0.0.1:53682/oauth/callback`
- Microsoft：`http://localhost:53682/oauth/callback`

OpenMailX 不绑定、不监听该地址。用户完成供应商登录后，浏览器地址栏保留包含 `code` 与 `state` 的回调 URL；浏览器提示本地地址无法连接并不影响后续步骤。

等待面板要求用户回传完整回调 URL 或 `code` 参数。若提交的是完整 URL，前端先核对其中的 `state` 与当前 flow 一致，再提取 `code`。随后前端只把授权码提交给当前 OpenMailX 服务的 flow 接口。后端不接受客户端提供的新 redirect URI、verifier 或 nonce，只使用 flow 创建时保存的值交换令牌。

这条路径不开放任何入站网络端口，也不依赖额外的公网回调中继。没有回调时 Gmail 自动进入这条路径；Microsoft 只有在“高级”中强制选择 PKCE 时才使用它，普通自动流程仍默认设备码。

## Microsoft Device Authorization Grant

设备码是一条独立的 OAuth 授权流程，不使用 PKCE challenge，也不包含浏览器 redirect。

1. OpenMailX 后端向 Microsoft `devicecode` 端点提交客户端 ID 与本次连接所需 scope。
2. Microsoft 返回 `device_code`、`user_code`、验证页地址、有效期和轮询间隔。
3. `device_code` 只保存在服务端内存中的当前 flow；等待面板只显示 `user_code`、验证页入口、到期时间与取消操作。
4. 服务端后台 worker 按供应商间隔向 token endpoint 提交 `grant_type=urn:ietf:params:oauth:grant-type:device_code`、`device_code` 和客户端 ID。
5. 用户在普通浏览器中打开 Microsoft 验证页并输入 `user_code`。
6. Microsoft 签发令牌后，服务端执行与 PKCE 流程相同的身份、IMAP 与 SMTP 验证，再加密保存账户。

后台 worker 负责常规轮询，不要求前端请求充当计时器。状态查询仍保留同步检查路径，用于兼容较旧客户端，并在轮询已到时间时恢复一次轮询。

### 轮询结果

| Microsoft 返回 | flow 行为 |
| --- | --- |
| `authorization_pending` | 保持 `pending`，等待当前 interval 后再次轮询 |
| `temporarily_unavailable`、HTTP 429 或临时 5xx | 保持 `pending`，在当前 flow 中稍后重试 |
| `slow_down` | 将当前 flow 的 interval 增加 5 秒并用于后续轮询 |
| 令牌成功签发 | 进入身份验证、协议验证与账户保存 |
| `access_denied` 或 `authorization_declined` | 标记为失败，错误码 `OAUTH_DENIED` |
| `expired_token`、`bad_verification_code` 或已失效的 `invalid_grant` | 标记为失败，错误码 `OAUTH_STATE_INVALID` |

`slow_down` 不是用户错误。服务端保存新的间隔，客户端只根据 flow 状态中的 `pollIntervalSeconds` 调整备用状态查询。

设备授权要求 Microsoft Entra 应用允许公共客户端流程。启动设备授权失败时直接返回对应错误，不暴露 `device_code`，也不伪造本地成功状态。

## 后台状态与 SSE

每次 flow 状态变化时，服务端向该用户发布 `oauth.flow` SSE 事件。事件载荷只包含：

- `flowId`；
- `status`；
- 完成时可选 `accountId`；
- 失败时可选 `errorCode`。

事件不包含 `device_code`、`user_code`、授权码、访问令牌、刷新令牌或供应商错误正文。前端收到与当前 flow 匹配的事件后重新查询该 flow 状态；无法使用 SSE 时，低频状态查询继续作为兼容路径。

flow 状态只有：

- `pending`：仍在浏览器授权、设备授权或后端验证中；
- `completed`：身份与协议验证成功，账户已经创建或更新；
- `failed`：被拒绝、过期、配置错误或交换失败；
- `cancelled`：用户取消或受控浏览器窗口关闭。

设备码成功后，后台 worker 会直接发布终态事件，不依赖前端先发起状态查询。

## 浏览器行为

授权页优先使用操作系统正常注册的默认浏览器，使用用户日常的登录会话并避免把专用自动化窗口伪装成普通客户端。

存在自动回调时，桌面桥接可以创建受控兼容窗口。只有系统默认浏览器启动失败时才使用该回退；它不会绕过供应商安全提示，也不伪造 User-Agent。普通网页与 PWA 在当前浏览器上下文打开授权页。若弹窗被阻止，PKCE 流程可以在标记当前 flow 后回到当前标签页。

设备授权与手工授权码流程始终作为普通外部页面打开。当前 OpenMailX 窗口保留等待面板，不导航离开，因此用户能在验证期间继续查看 `user_code` 或粘贴回调结果。

## 令牌刷新与重新授权

访问令牌在到期前两分钟内刷新。刷新请求使用加密保存的刷新令牌，并绑定原供应商：

- 供应商返回新访问令牌和到期时间时更新加密凭据；
- 供应商返回新刷新令牌时替换旧刷新令牌；
- 供应商未返回新刷新令牌时保留旧值；
- 临时网络或供应商错误返回 `OAUTH_REFRESH_FAILED`，账户保留并可稍后重试；
- 刷新令牌被撤销或明确失效时返回 `OAUTH_REAUTH_REQUIRED`，账户进入需要重新授权状态。

重新授权必须匹配已有账户的供应商与 subject。另一个邮箱不能覆盖旧账户；身份不一致返回 `OAUTH_ACCOUNT_MISMATCH`。

## 取消、并发与一次性

- 用户取消等待中的 flow 时，前端停止备用查询，服务端删除 flow，并停止该 flow 的设备码 worker。
- 受控兼容浏览器窗口关闭时，该窗口持有的 flow 标记为 `cancelled`。
- 普通系统浏览器或标签页无法可靠上报关闭；用户回到 OpenMailX 后仍可取消。
- token 交换或账户写入已经开始时不允许取消，返回 `OAUTH_FLOW_IN_PROGRESS`，避免完成结果与取消事件竞争。
- 同一 flow 的并发状态查询不能启动重叠的设备轮询；任一成功或终止结果只能结算一次。
- 取消旧 flow 后再创建新 flow 时，旧 `state`、旧授权码或旧设备码都不能完成新 flow。

## 安全不变量

- Authorization Code 流程必须使用 PKCE S256；设备授权不伪装 PKCE。
- `state` 只属于一个用户和一个 flow，并具有有效期。
- token endpoint 交换只由后端执行。
- ID token 必须完成签名、issuer、audience、时效、nonce 与身份验证，不能只解析 JSON。
- OAuth 令牌、设备码和授权码不进入 SSE、普通 API 响应、MCP 或审计响应。
- 访问令牌、刷新令牌、数据库字段与客户端凭据按各自安全边界保存；数据库仍由 SQLCipher 加密。
- 没有可信回调时只使用不监听的回环重定向标识或供应商设备授权，不在网关后开放任意回调监听。
- 供应商安全提示、组织策略和 TLS 校验不得通过关闭或伪造机制绕过。

## 验收要点

1. 存在公网或回环回调时，Gmail 与 Microsoft 自动模式都启动 Authorization Code + PKCE，不请求设备码。
2. 无入站回调时，Gmail 自动进入授权码回传，Microsoft 自动请求设备授权。
3. 无回调 Gmail 完成授权后，后端使用该 flow 的 PKCE verifier、nonce 与 redirect URI 交换令牌。
4. Microsoft 设备码由后台 worker 轮询；`authorization_pending` 保持等待，`slow_down` 增加 5 秒，终态会主动发布 `oauth.flow`。
5. 状态事件不包含设备码或任何 OAuth 令牌。
6. 取消设备 flow 会停止对应 worker；成功、失败和取消不能使同一 flow 完成两次。
7. 另一个用户、过期 state、重放授权码或错误邮箱身份都不能完成账户创建。
8. OAuth 成功后仍必须通过 IMAP 与 SMTP 的 XOAUTH2 验证，才能保存账户。
