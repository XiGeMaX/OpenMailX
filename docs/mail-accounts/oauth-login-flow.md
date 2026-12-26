# OAuth 登录流程

本文说明 OpenMailX 的 OAuth 邮箱登录边界。Gmail 与 Microsoft 365 / Outlook 都根据入口能力使用 Authorization Code + PKCE：能接收回调时自动回调，没有可用回调时使用不监听的授权码回传（用户把浏览器地址栏中的回调地址或授权码粘贴回等待面板）。Microsoft 设备码验证（Device Authorization Grant）仅在 REST 显式指定 `authorizationMode=device_code` 时使用。维护者配置客户端和回调时参阅 [OAuth 客户端与回调配置](oauth-setup.md)。

## 流程边界

OpenMailX 使用 OAuth 取得邮箱访问令牌，再通过 XOAUTH2 登录 IMAP 与 SMTP。OAuth 本身不传输邮件，具体协议职责见 [邮件协议与 OAuth 边界](mail-protocols.md)。

一次 OAuth 登录由后端创建的 flow 表示。flow 绑定当前用户、待创建或重新授权的账户以及本次表单参数，默认在 10 分钟后过期。一个 flow 只完成一次，授权码、设备码、PKCE verifier 和身份 nonce 只在服务端使用。

## 供应商流程选择

流程由后端和供应商决定，用户不需要选择授权模式。

| 当前入口 | Gmail | Microsoft 365 / Outlook |
| --- | --- | --- |
| 配置了可访问的公网 HTTPS `callbackUrl` | Authorization Code + PKCE S256，自动回调 | Authorization Code + PKCE S256，自动回调 |
| 当前入口能接收动态回环回调 | Authorization Code + PKCE S256，自动回调；回调地址保留请求实际使用的回环主机 | Authorization Code + PKCE S256，自动回调 |
| 当前入口不能接收任何入站回调 | Authorization Code + PKCE S256，无监听回环重定向，用户回传授权结果 | Authorization Code + PKCE S256，无监听回环重定向，用户回传授权结果（REST 显式 `device_code` 时使用设备码） |

Gmail 受限邮件权限不支持 Google Device Authorization Grant，因此使用授权码流程。Microsoft 在自动模式下同样使用授权码流程：有回调时自动回调，无回调时与 Gmail 一样回传授权码，因此桌面、Web、Docker 与 fnOS 的等待面板体验一致。REST API 可用 `authorizationMode=authorization_code` 或 `device_code` 明确指定 Microsoft 模式，其他值返回 `VALIDATION_ERROR`；`device_code` 是显式选择，自动模式不会回退到设备码。

OpenMailX 不会为了获得回调而临时开放网络端口。没有可用回调的 Gmail 只改变授权传输方式，不改变后续 IMAP/SMTP XOAUTH2 验证和加密存储。

## Gmail Authorization Code + PKCE

### 参数与归属

开始授权时，后端生成：

- 高熵 `state`，作为 flow ID 并防止跨请求混淆；
- 随机 PKCE verifier 与 SHA-256 challenge；
- 随机身份 nonce；
- 当前账户参数、代理和同步能力。

授权 URL 只包含 `state`、challenge、`code_challenge_method=S256`、redirect URI 和所需 scope。PKCE verifier、nonce、可选客户端 Secret 与 token endpoint 请求始终留在后端。Gmail 请求 `openid email https://mail.google.com/`，并按用户选择追加只读日历或联系人范围，设置 `access_type=offline` 与 `prompt=consent`。

### 自动回调

1. 浏览器打开 Google 授权页，用户登录并同意本次请求的权限。
2. Google 把浏览器重定向到当前 flow 的回环地址或部署配置的 HTTPS 回调。
3. OpenMailX 校验 `state`、错误参数与 flow 状态，只接受仍为 `pending` 且属于当前用户的 flow。
4. 后端使用保存的 redirect URI、PKCE verifier 与 nonce 向 Google 交换令牌。
5. 后端验证 ID token 的签名、签发者、受众、时效、nonce 与邮箱身份。
6. 后端使用访问令牌测试 IMAP 与 SMTP 的 XOAUTH2 登录；两项都成功后才创建或更新账户并加密保存令牌。

授权回调不会在创建账户前向客户端返回访问令牌或刷新令牌。

### 无入站回调的授权码回传

没有可用回调时，Gmail 使用不监听的回环重定向：

`http://127.0.0.1:53682/oauth/callback`

OpenMailX 不绑定、不监听该地址。用户完成 Google 登录后，浏览器地址栏保留包含 `code` 与 `state` 的回调 URL；浏览器提示本地地址无法连接属于正常现象。

等待面板要求用户回传完整回调 URL 或 `code` 参数。若提交完整 URL，前端先核对其中 `state` 与当前 flow 一致，再提取 `code`。随后前端只把授权码提交给当前 flow 接口。后端不接受客户端提供的新 redirect URI、verifier 或 nonce，只使用 flow 创建时保存的值交换令牌。这条路径不开放入站端口，也不依赖额外回调中继。

## Microsoft Authorization Code 与设备码

存在可用回调时，Microsoft 与 Gmail 一样创建 Authorization Code + PKCE flow：后端生成 state、PKCE verifier 与身份 nonce，只把 challenge 和 redirect URI 放进授权 URL；回调返回后由后端交换令牌并验证 ID token。这样桌面发行包可继续使用已登记的回环重定向，而不要求 Entra 应用开启公共客户端设备流。

没有可用回调时，自动模式（以及显式 `authorizationMode=authorization_code`）使用与 Gmail 相同的授权码回传：redirect URI 为不监听的 `http://localhost:53682/oauth/callback`，OpenMailX 不绑定、不监听该地址。用户完成 Microsoft 登录后，浏览器地址栏保留包含 `code` 与 `state` 的回调 URL；把完整 URL 或授权码粘贴回等待面板，前端先核对 `state` 与当前 flow 一致，再把授权码提交给当前 flow 接口。后端只使用 flow 创建时保存的 redirect URI、PKCE verifier 与 nonce 交换令牌。

显式设备码（REST 请求 `authorizationMode=device_code`）仍然可用：

1. OpenMailX 后端向 Microsoft `devicecode` 端点提交客户端 ID、`common`（或配置的租户）与本次连接所需 scope。若用户填写了邮箱地址，会作为 `login_hint` 预填登录页。
2. Microsoft 返回 `device_code`、`user_code`、验证页地址、有效期和轮询间隔。
3. `device_code` 只保存在服务端内存中的当前 flow；等待面板只显示 `user_code`、验证页入口、到期时间与取消操作。
4. 服务端后台 worker 按供应商间隔向 token endpoint 提交 `grant_type=urn:ietf:params:oauth:grant-type:device_code`、`device_code` 和客户端 ID。公共客户端不发送 Secret；受控的自建部署可配置机密客户端 Secret。
5. 用户在普通浏览器打开 Microsoft 验证页并输入 `user_code`。
6. Microsoft 签发令牌后，服务端验证身份（ID token 签名、issuer、audience、时效与邮箱）、IMAP 与 SMTP，再加密保存账户。

Microsoft scope 为 `https://outlook.office.com/IMAP.AccessAsUser.All`、`https://outlook.office.com/SMTP.Send`、`offline_access`、`openid`、`email`，并按用户选择追加只读 Graph 日历或联系人范围。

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

`slow_down` 不是用户错误。设备授权要求 Microsoft Entra 应用允许公共客户端流程；配置或同意问题会返回 `OAUTH_CLIENT_CONFIGURATION` 或 `OAUTH_CONSENT_REQUIRED`，不暴露 `device_code`，也不伪造本地成功状态。

## 后台状态与 SSE

每次 flow 状态变化时，服务端向该用户发布 `oauth.flow` SSE 事件。事件载荷只包含 `flowId`、`status`、完成时可选 `accountId` 与失败时可选 `errorCode`。事件不包含 `device_code`、`user_code`、授权码、访问令牌、刷新令牌或供应商错误正文。

flow 状态只有：`pending`、`completed`、`failed`、`cancelled`。设备码成功后，后台 worker 会直接发布终态事件，不依赖前端先发起状态查询。

## 浏览器行为

Gmail 与 Microsoft 的回调授权优先使用操作系统正常注册的默认浏览器。存在自动回调时，桌面桥接可以创建受控兼容窗口；只有系统默认浏览器启动失败时才使用该回退。设备授权与无监听授权码流程始终作为普通外部页面打开，当前 OpenMailX 窗口保留等待面板，因此用户能在验证期间继续查看 `user_code` 或粘贴回调结果。微软设备验证页不依赖 OpenMailX 回调窗口。

## 令牌刷新与重新授权

访问令牌在到期前两分钟内刷新。刷新请求使用加密保存的刷新令牌，并绑定原供应商：

- 更新新的访问令牌与到期时间；供应商返回新刷新令牌时替换旧值，否则保留旧值；
- 临时网络或供应商错误返回 `OAUTH_REFRESH_FAILED`，账户保留并可稍后重试；
- 刷新令牌被撤销或明确失效时返回 `OAUTH_REAUTH_REQUIRED`，账户需要重新授权。

重新授权必须匹配已有账户的供应商与 subject。另一个邮箱不能覆盖旧账户；身份不一致返回 `OAUTH_ACCOUNT_MISMATCH`。普通界面的 Microsoft 重新授权按当前入口使用回调 PKCE，或在无回调时使用设备码；REST 仍可显式指定授权模式。

## 取消、并发与一次性

- 取消等待中的 flow 会删除 flow，并停止对应设备码 worker。
- 受控兼容浏览器窗口关闭时，该窗口持有的 flow 标记为 `cancelled`。
- token 交换或账户写入已经开始时不允许取消，返回 `OAUTH_FLOW_IN_PROGRESS`。
- 同一 flow 的并发状态查询不能启动重叠的设备轮询；任一成功或终止结果只能结算一次。
- 取消旧 flow 后再创建新 flow 时，旧 `state`、旧授权码或旧设备码都不能完成新 flow。

## 安全不变量

- Gmail 与 Microsoft Authorization Code 流程必须使用 PKCE S256；Microsoft 设备授权不伪装 PKCE。
- `state` 只属于一个用户和一个 flow，并具有有效期。
- token endpoint 交换只由后端执行。
- ID token 必须完成签名、issuer、audience、时效、nonce 与身份验证，不能只解析 JSON。
- OAuth 令牌、设备码和授权码不进入 SSE、普通 API 响应、MCP 或审计响应。
- 没有可信回调时，Gmail 与 Microsoft 都使用不监听的回环重定向标识并由用户回传授权码；不在网关后开放任意回调监听。
- 供应商安全提示、组织策略和 TLS 校验不得通过关闭或伪造机制绕过。

## 验收要点

0. Gmail 与 Microsoft 启动入口的回调地址保留请求实际使用的回环主机；同一用户开始新的授权时，旧的未完成 pending flow 被取消并停止轮询，正在完成中的 flow 不会被覆盖。
1. Gmail 存在公网或回环回调时使用自动回调；无入站回调时进入授权码回传。
2. Microsoft 存在公网或回环回调时使用 PKCE 自动回调；无入站回调时（`auto` 或 `authorization_code`）进入授权码回传，显式指定 `device_code` 时使用设备码。
3. Gmail 或 Microsoft 无回调完成授权后，后端使用该 flow 的 PKCE verifier、nonce 与 redirect URI 交换令牌。
4. Microsoft 设备码由后台 worker 轮询；`authorization_pending` 保持等待，`slow_down` 增加 5 秒，终态会主动发布 `oauth.flow`。
5. 状态事件不包含设备码或任何 OAuth 令牌。
6. 取消设备 flow 会停止对应 worker；成功、失败和取消不能使同一 flow 完成两次。
7. 另一个用户、过期 state、重放授权码或错误邮箱身份都不能完成账户创建。
8. OAuth 成功后仍必须通过 IMAP 与 SMTP 的 XOAUTH2 验证，才能保存账户。
9. HTTP 回调成功路径完成令牌交换、IMAP/SMTP 验证、账户保存、flow 终态发布与重复回调拒绝；回调失败会返回可读错误页或跳转 `?oauth=failed`。
