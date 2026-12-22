# OAuth 登录流程

本文是 OpenMailX 当前 OAuth 登录流程的权威说明，适用于桌面版、网页 / PWA、headless 服务和飞牛 fnOS。客户端配置字段和供应商控制台设置见 [OAuth 客户端配置](oauth-setup.md)。

## 自动模式

Microsoft 的默认登录方式是“自动”。每次开始授权时，OpenMailX 根据当前请求判断环境，并只在同一次有效 flow 内保存选择：

| 当前环境 | 自动选择 | 浏览器与结果 |
| --- | --- | --- |
| 配置了公网 HTTPS `callbackUrl` | Authorization Code + PKCE S256 | 浏览器回调地址，由后端直接交换授权码 |
| 当前 API 入口支持回环回调 | Authorization Code + PKCE S256 | 浏览器回调本机 `/oauth/callback`，由后端直接交换授权码 |
| 当前入口既无公网回调也不支持回环回调，例如 fnOS 统一网关 | Device Authorization Grant | 面板显示 `user_code`，普通浏览器打开 Microsoft 验证页，后端轮询 token endpoint |
| Gmail，任意环境 | Authorization Code + PKCE S256 | 必须有回环或已配置的公网 HTTPS 回调 |

“当前 API 入口”以请求实际携带的入口能力为准。飞牛适配器会把无法暴露回环回调的请求标记出来；OpenMailX 不会为了通过环境探测而开放不安全的本机端口。

自动模式是开始授权时选择一条流程，不会在同一个 flow 中混用两种协议。运行环境判断不保留为全局配置，因此下一次请求会重新检测。

## 三种手动选择

Microsoft 连接面板提供三种方式：

- **自动**：有可用回调时优先 PKCE；无回调时自动切到设备码。这是默认值。
- **PKCE 授权**：强制使用 Authorization Code + PKCE S256。有可用回调时自动完成；没有回调时进入手工回传授权码，不自动改用设备码。
- **设备码**：强制使用 Device Authorization Grant。成功时显示 `user_code` 并由后端轮询；启动失败直接报告，不悄悄退回 PKCE。

已有等待中的 PKCE 或手工授权 flow 时，面板提供“切换至设备码授权”。该操作先取消旧 flow、关闭旧授权窗口并停止旧轮询，再用当前表单创建新的强制设备码 flow。旧回调不能完成新 flow。token 兑换或账户写入已经开始时不能取消，也不能切换。

## Authorization Code + PKCE

Gmail 始终使用 Authorization Code + PKCE。Microsoft 在自动模式检测到回调，或用户手动选择“PKCE 授权”时使用同一条流程。

OpenMailX 为每个 flow 生成高熵 `state`、随机 `nonce` 和 PKCE verifier。浏览器只收到 SHA-256 challenge 与 `code_challenge_method=S256`；verifier、nonce、可选的客户端 Secret 和 token 兑换都留在后端。标准 PKCE 流程不会预先返回 `user_code`。

有回调时：

1. OpenMailX 使用系统正常注册的默认浏览器打开供应商授权页。
2. 用户登录并同意所需权限。
3. 浏览器返回当前服务的 `/oauth/callback`，或已配置的反向代理 HTTPS 回调。
4. 后端核对 `state` 与错误参数，一次性兑换授权码，并验证 ID token 的签名、issuer、audience、时效、nonce 和邮箱身份。
5. 后端使用 XOAUTH2 验证 IMAP 与 SMTP，成功后才创建或更新本地账户。

### 无回调时的 PKCE

只有 Microsoft 允许在显式选择“PKCE 授权”后进入手工回传：

1. 后端使用固定 `http://localhost:53682/oauth/callback` 作为重定向标识，但不监听该端口。
2. 浏览器完成后，地址栏保留完整回调 URL。浏览器提示 localhost 无法连接是正常现象。
3. 用户把完整回调 URL 或其中 `code` 粘贴回 OpenMailX。前端不会接受来自其他 flow 或 `state` 的回调。
4. 后端使用该 flow 保存的 redirect URI、PKCE verifier 和身份 nonce 兑换授权码。

这条路径不开放 fnOS 网关，也不经过项目维护者搭建的 OAuth broker。自动模式在无回调环境不会进入这条路径，而是直接使用设备码。

## Microsoft 设备码

设备码对应独立的 Device Authorization Grant，不包含 PKCE：

1. OpenMailX 调用 Microsoft `devicecode` 端点，提交 `client_id` 和本次连接所需的 scope。scope 包含 `offline_access openid email profile`、IMAP 与 SMTP 权限；用户勾选日历或联系人同步时再加入对应只读权限。
2. Microsoft 返回 `device_code`、`user_code`、`verification_uri`、`expires_in` 和 `interval`。`device_code` 只保存在服务端内存中。
3. 等待面板显示 `user_code`、验证页入口、复制按钮、到期时间和取消按钮。普通系统默认浏览器打开 Microsoft 验证页。
4. 前端只轮询 OpenMailX flow 状态。后端只在供应商要求的等待时间到达后，向 token endpoint 提交 `grant_type=urn:ietf:params:oauth:grant-type:device_code`、`device_code` 和 `client_id`。
5. token 返回后，OpenMailX 验证身份以及 IMAP 和 SMTP，再加密保存账户。

轮询状态按以下规则处理：

| Microsoft 结果 | OpenMailX 行为 |
| --- | --- |
| `authorization_pending` | 保持 `pending`，按当前 interval 再轮询 |
| `temporarily_unavailable`、HTTP 429 或临时 5xx | 保持 `pending`，稍后重试 |
| `slow_down` | 将当前 flow 的 interval 永久增加 5 秒，并立即返回新间隔 |
| token 已签发 | 进入身份核对、协议验证和账户保存 |
| `access_denied` / `authorization_declined` | 标记授权被拒绝并停止轮询 |
| `expired_token` / `bad_verification_code` / 已失效的 `invalid_grant` | 以 `OAUTH_STATE_INVALID` 结束，用户需要重新开始 |

`slow_down` 不是错误弹窗。服务端保存增大后的间隔，前端只使用状态响应中的 `pollIntervalSeconds` 安排下一次请求。

设备授权要求 Microsoft Entra 应用允许公共客户端流程。无回调环境中的“自动”和显式“设备码”都会在这一步失败时直接给出配置错误，不会暴露 `device_code` 或伪造成功结果。

## 浏览器选择

授权页优先使用操作系统正常注册的默认浏览器，让 Microsoft 和 Google 看到用户日常使用的浏览器与登录会话。桌面版只有系统浏览器启动失败时，才尝试兼容 Chromium / Firefox 的受控回退窗口。该窗口只是传输兼容层，不是绕过安全检查的手段；OpenMailX 不注入 stealth 参数，也不伪造 User-Agent。

网页 / PWA 在用户当前浏览器上下文中打开授权页。弹窗被阻止时，PKCE 流程可标记 flow 后回到当前标签页；Microsoft 设备验证页则作为普通外部页面打开，当前 OpenMailX 窗口继续显示 `user_code` 并轮询。

## 取消与错误

- 用户点击“取消授权”时，OpenMailX 停止前端轮询并删除 flow。
- Chromium / Firefox 受控回退窗口被直接关闭时，flow 标记为 `cancelled`，前端回到初始状态。
- 系统普通浏览器或网页标签页无法可靠上报标签关闭；回到 OpenMailX 后仍可点击“取消授权”。
- token 兑换或账户写入已经开始时不能取消，避免成功授权被重复取消事件覆盖。
- `OAUTH_EXCHANGE_FAILED` 表示供应商拒绝了最终 token 请求，或返回了无法验证的 token。先重新开始；若只在手动 PKCE 流程出现，检查回调地址、授权码是否过期或重复使用；若只在设备码流程出现，检查 Entra 应用是否允许公共客户端流程。
- 设备轮询返回已经失效的 `invalid_grant` 时映射为 `OAUTH_STATE_INVALID`，避免把它误报成“邮箱服务商未完成授权交换”。

## 验收要点

1. 有回环回调和公网回调时，Microsoft 自动模式启动 PKCE，不请求 `devicecode`。
2. 无回调的飞牛网关中，Microsoft 自动模式请求 `devicecode`，界面显示 `user_code`，但不出现回调地址粘贴框。
3. 显式选择 PKCE 的无回调环境进入手工授权码回传，不请求 `devicecode`。
4. 显式选择设备码时始终请求 `devicecode`；失败后不回退到 PKCE。
5. 等待 PKCE flow 时点击“切换至设备码授权”，旧 flow 被取消，新 flow 显示新的 `user_code`，旧回调不能完成新 flow。
6. `authorization_pending` 保持等待，`slow_down` 后下一次轮询间隔比原值增加 5 秒，`invalid_grant` 以 `OAUTH_STATE_INVALID` 结束。
7. 正常默认浏览器的授权页不会被替换为自动化窗口；只有正常浏览器启动失败时才出现受控回退。
