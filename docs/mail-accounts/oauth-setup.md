# OAuth 客户端配置

本文面向自行构建 OpenMailX 或部署 headless 服务的维护者。正式桌面发行包已经嵌入 OpenMailX 的公共 OAuth 客户端 ID，终端用户不需要阅读或执行本文，只需选择邮箱服务并在浏览器中登录。

客户端 ID 是公开标识，不是用户凭据。Gmail 与 Microsoft 的桌面公共客户端都使用 PKCE，不需要客户端 Secret；只有自行部署使用机密客户端时，才需要额外提供可选的 `clientSecret`。自行构建可以在构建时注入客户端 ID，也可以在运行时通过数据目录中的 `oauth.json` 或环境变量提供。运行时配置的优先级依次为：`oauth.json`、环境变量、构建时内嵌值。

## 配置位置与生效时间

配置文件路径为 `<数据目录>/oauth.json`。默认数据目录如下：

- macOS：`~/Library/Application Support/openmailx`
- Linux：`~/.config/openmailx`
- Windows：`%AppData%\openmailx`

如果设置了 `OPENMAILX_DATA_DIR`，使用该目录。该文件是部署级覆盖，不是普通用户的必填项。配置只在 OpenMailX 服务启动时读取，修改后需要完全退出并重新启动桌面程序或 headless 服务。

推荐限制文件权限。macOS 与 Linux 可执行：

```bash
chmod 600 "<数据目录>/oauth.json"
```

## 配置文件格式

```json
{
  "callbackUrl": "https://mail.example.com/oauth/callback",
  "gmail": {
    "clientId": "your-google-client-id"
  },
  "microsoft": {
    "clientId": "your-microsoft-application-client-id",
    "tenant": "common"
  }
}
```

字段说明：

- `callbackUrl`：可选的反向代理 HTTPS 回调地址，路径必须以 `/oauth/callback` 结尾，且不能包含查询参数、片段或用户名密码。配置后，Gmail 与 Microsoft 都使用这个回调；反向代理必须把该路径转发到 OpenMailX API。
- `gmail.clientId`：Gmail OAuth 客户端 ID。必填。
- `gmail.clientSecret`：仅当自行部署明确使用机密客户端时填写。桌面公共客户端使用 PKCE，不需要该字段。
- `microsoft.clientId`：Microsoft Entra 应用注册的应用程序（客户端）ID。必填。
- `microsoft.clientSecret`：仅当自行部署明确使用机密客户端时填写。桌面公共客户端不需要该字段。
- `microsoft.tenant`：默认 `common`，允许组织与个人账户；`organizations` 只允许工作或学校账户；`consumers` 只允许个人账户；仅限一个组织时可填写租户域名或租户 ID。取值必须与 Entra 应用的受支持账户类型一致。
- 配置文件接受 `callbackUrl`、`gmail` 与 `microsoft`。未知字段会导致启动失败，OAuth 授权端点和令牌端点不能通过该文件改写。

## 环境变量覆盖

当 `oauth.json` 未提供某个字段时，可以使用环境变量补齐：

```bash
export OPENMAILX_OAUTH_CALLBACK_URL="https://mail.example.com/oauth/callback"
export OPENMAILX_GMAIL_CLIENT_ID="your-google-client-id"
export OPENMAILX_MICROSOFT_CLIENT_ID="your-microsoft-client-id"
export OPENMAILX_MICROSOFT_TENANT="common"
```

只有自行部署使用机密客户端时，才需要额外设置 `OPENMAILX_GMAIL_CLIENT_SECRET` 或 `OPENMAILX_MICROSOFT_CLIENT_SECRET`。客户端 Secret 不应写入版本控制、公开日志或公开发布的桌面二进制。空环境变量会继续使用 `oauth.json` 或构建时内嵌值。

## 正式发行构建

`.github/workflows/release.yml` 在 macOS、Linux 和 Windows 桌面构建中注入以下仓库 Secrets：

- 必填：`OPENMAILX_GMAIL_CLIENT_ID`、`OPENMAILX_MICROSOFT_CLIENT_ID`
- 可选：`OPENMAILX_MICROSOFT_TENANT`

这些公开标识会编译进 OpenMailX 二进制，使正式桌面包无需用户配置即可直接打开浏览器登录。官方桌面包不会嵌入 Gmail 或 Microsoft 的客户端 Secret。用户数据目录中的 `oauth.json` 仍可在需要时覆盖内嵌应用。Docker、fnOS 或自行构建的服务可使用同名环境变量或挂载 `oauth.json`。

自行构建桌面包时，可在执行 `make desktop` 的环境中设置 `OPENMAILX_GMAIL_CLIENT_ID`、`OPENMAILX_MICROSOFT_CLIENT_ID` 与可选的 `OPENMAILX_MICROSOFT_TENANT`，构建流程会把这些公开标识写入应用二进制。若只运行 headless 服务，也可直接通过同名环境变量或 `oauth.json` 提供配置。

## 回调和浏览器行为

在桌面、Vite 开发界面和直接访问本机 API 的普通网页中，OpenMailX 使用动态回环回调：

```text
http://localhost:<本地 API 端口>/oauth/callback
```

如果服务由反向代理公开到 HTTPS，可在 `oauth.json` 顶层配置 `callbackUrl`，或通过 `OPENMAILX_OAUTH_CALLBACK_URL` 提供。该地址必须把 `/oauth/callback` 转发到 OpenMailX API；在飞牛 NAS 上，只有需要公网自动回调时才需要启用可独立访问的 TCP API，或在同等的 HTTPS 反向代理后提供该 API。仅转发网页静态资源和 `/api/*` 不足以完成授权码回调；普通 Microsoft 登录不需要启用这条路径。

当前处理顺序见 [OAuth 登录流程](oauth-login-flow.md)。核心规则如下：

1. Microsoft 默认使用“自动”。当前入口有 `callbackUrl` 或可用的动态回环回调时，优先使用 Authorization Code + PKCE S256；没有可用回调时自动切到 Device Authorization Grant。
2. 设备码流程由后端取得并展示 `user_code`，用系统默认浏览器打开 Microsoft 验证页，并仅在供应商 interval 到达后轮询 token endpoint。`authorization_pending` 保持等待，`slow_down` 将后续间隔增加 5 秒并自动生效。这条流程不使用入站回调，也不需要 PKCE redirect。
3. 用户显式选择“PKCE 授权”且当前入口无回调时，Microsoft 使用固定 `http://localhost:53682/oauth/callback` 作为重定向标识。OpenMailX 不监听该端口；用户把完整回调 URL 或 `code` 粘贴回当前 flow，后端使用保存的 PKCE verifier 与身份 nonce 兑换令牌。等待中的流程也可以手动切到设备码，旧 flow 会被丢弃。
4. Gmail 始终使用 Authorization Code + PKCE S256，并要求 loopback 或可信的配置 HTTPS callback。它没有设备授权或手工授权码降级；无回调时返回 `OAUTH_CALLBACK_UNAVAILABLE`，可改用 IMAP / SMTP 与应用专用密码。
5. 桌面版优先调用正常注册的系统默认浏览器。只有系统浏览器启动失败时才使用 Chromium / Firefox 受控回退窗口。网页 / PWA 在当前浏览器上下文打开；Microsoft 设备验证页作为普通外部页面打开，原等待面板继续轮询。

桌面模式和 Vite 开发界面会自动发现实际后端端口；桌面本地 API 使用随机空闲端口，headless 模式默认使用 `8787`，端口被占用时自动回退，除非显式指定 `--strict-port`：

```text
http://localhost:8787/oauth/callback
```

桌面版首先通过操作系统打开正常注册的默认浏览器。Chrome、Edge、Brave、Chromium、Firefox、Safari 都沿用用户日常浏览器和供应商登录会话，不先启动带远程控制接口的浏览器。这样可避免供应商把专用自动化窗口识别为嵌入式或不受信任的浏览器。

只有系统默认浏览器启动失败时，OpenMailX 才尝试受控回退窗口：Chromium 使用 CDP `Fetch`，Firefox 使用 WebDriver BiDi。两者都使用应用数据目录下的独立 profile，并在回调请求发出前终止请求、返回 `204`。这些接口只承担传输兼容和回调截获，不用于伪造浏览器身份或规避供应商的安全检查。普通网页会在正在使用的浏览器中打开新标签页；安装为独立 PWA 或弹窗被拦截时，授权码流程可在当前应用窗口继续。

Microsoft 设备授权不会把当前应用窗口导航到供应商页面。OpenMailX 在等待面板显示 `user_code`，用系统默认浏览器打开普通验证页，并在原窗口轮询。用户可在连接面板的“Microsoft 登录方式”中选择“自动”“PKCE 授权”或“设备码”；已有等待中的授权 flow 时还可点击“切换至设备码授权”，取消旧 flow 后重新开始。

在供应商控制台配置客户端时：

- 若客户端类型允许动态 loopback 端口，注册 `http://localhost/oauth/callback` 对应的回环回调规则；Microsoft Entra 的移动和桌面平台按 localhost 路径匹配并忽略端口，因此同一规则覆盖桌面随机端口和手工授权码的 `53682`。
- 若供应商要求精确回调地址，使用 `--address 127.0.0.1:8787 --strict-port`，并注册上面的精确地址。
- 使用公网回调时，把 `callbackUrl` 的完整地址注册到 Google 与 Microsoft 应用；不同供应商或不同部署地址通常需要各自登记。
- 使用 CDP 或 WebDriver BiDi 的桌面授权窗口在回调请求发出前完成截获，本地不会收到回环请求；其他默认浏览器与网页的回环回调只进入本机，公网回调进入操作者自己的反向代理，均不经过项目维护者的 OAuth broker。OpenMailX 会在授权响应后继续验证并保存结果。

## 准备 Gmail 客户端

1. 在 Google Cloud 控制台创建或选择项目。
2. 配置 OAuth 同意屏幕。测试状态时可把要连接的 Gmail 地址加入测试用户。
3. 创建“桌面应用”或已安装应用类型的 OAuth 客户端，取得客户端 ID。公共客户端使用 PKCE，不需要客户端密钥；只有明确选择机密客户端时才额外填写 `clientSecret`。
4. 为邮件启用并同意 `https://mail.google.com/`；`openid` 与 `email` 用于身份校验。若要在连接邮箱时选择同步日历或联系人，还需在 Google Cloud 项目中启用 Calendar API 与 People API，并允许只读范围 `calendar.readonly` 与 `contacts.readonly`。OpenMailX 只会请求用户在连接窗口中选中的数据域。
5. 把客户端 ID 写入 `oauth.json` 或环境变量，重启 OpenMailX。
6. 进入“连接邮箱账户 → Gmail”，确认页面不再显示未配置提示。

如果 Gmail 账户属于 Google Workspace，管理员还可能需要允许第三方应用访问或批准相应范围。

## 准备 Microsoft 客户端

1. 在 Microsoft Entra 管理中心注册应用。
2. 根据使用范围选择受支持账户类型：仅组织、仅个人或组织与个人。
3. 在 Entra 应用的认证设置中允许公共客户端流程，以支持桌面 PKCE 和设备授权。
4. PKCE 自动回调需要移动和桌面应用平台以及 `http://localhost/oauth/callback` 回环回调。Entra 对 localhost 忽略端口，因此同一规则覆盖动态回环和手工回退的 `http://localhost:53682/oauth/callback`。若部署配置了公网 `callbackUrl`，还要登记该完整 HTTPS 地址。
5. 添加委托权限 `IMAP.AccessAsUser.All` 与 `SMTP.Send`。`offline_access`、`openid`、`email`、`profile` 由 OpenMailX 按当前流程请求。若启用日历或联系人同步，请在应用中允许 `Calendars.Read` 与 `Contacts.Read`；OpenMailX 仅在用户勾选对应数据域时请求这些只读权限。
6. 不要启用密码授予。若组织要求管理员同意，先由管理员批准。
7. 把 `clientId` 与租户写入配置。只有应用注册为机密客户端时才增加 `clientSecret`；设备授权需要公共客户端，出现配置冲突时不要把桌面公共客户端改成机密客户端。
8. 重启 OpenMailX，进入“连接邮箱账户 → Microsoft 365 / Outlook”，确认状态为已配置，并分别验证有回调时的自动 PKCE、手动设备码，以及无回调时的自动设备码。

OpenMailX 根据登录身份所在地址选择 SMTP 主机：`outlook.com`、`hotmail.com`、`live.com`、`msn.com` 使用 `smtp-mail.outlook.com`，Microsoft 365 自定义域使用 `smtp.office365.com`。IMAP 始终为 `outlook.office365.com:993`。

## 检查配置

重启后：

1. 打开“设置 → 账户与同步 → 连接邮箱”。
2. Gmail 与 Microsoft 365 / Outlook 应能直接进入浏览器登录流程。
3. 若显示不可用，检查配置文件 JSON 语法、字段名、空值、数据目录位置和服务日志。

维护者也可在已登录的桌面会话中调用 `GET /api/v1/accounts/oauth/providers`。该端点只返回供应商 ID、显示名称、同步能力和 `configured` 布尔值，不会返回客户端密钥。

## 安全边界

- 设备授权由 Microsoft 签发一次性 `user_code` 和短时 `device_code`。`device_code` 只保存在后端，前端只看到 `user_code`、验证页和轮询间隔；`slow_down` 会永久增加当前 flow 的 5 秒等待时间。
- Authorization Code 流程使用一次性 state、随机 nonce 和 PKCE S256。设备授权没有浏览器 callback，不把 PKCE challenge 伪装成设备授权参数。
- 手工授权码回退只把固定回环 URL 用作浏览器重定向，不创建监听器，也不开放 fnOS 网关路径。客户端只向当前服务的授权 flow 提交授权码；flow 绑定当前用户、10 分钟过期且只能完成一次，后端不会接受客户端指定的 redirect URI。
- 桌面公共客户端只使用客户端 ID，不保存或内嵌客户端 Secret；PKCE 流程使用客户端 ID 与 S256，机密客户端部署可通过运行时配置提供 Secret。
- 授权码由 OpenMailX 本地服务交换，浏览器 URL 不包含客户端密钥或 PKCE verifier；授权码和粘贴的完整回调 URL 不写入日志或审计响应。
- 访问令牌和刷新令牌使用账户凭据密钥加密后写入 SQLCipher。
- REST、MCP 与审计响应只暴露认证类型和到期时间，不返回 OAuth 令牌。
- 重新授权必须匹配已有账户的供应商与 subject；把另一个邮箱授权到旧账户会被拒绝。
