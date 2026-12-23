# OAuth 客户端与回调配置

本文面向自行构建 OpenMailX 或部署共享实例的维护者。普通用户只需在连接窗口中登录邮箱，不需要配置客户端、回调或授权模式。

## 部署职责

构建或部署方提供公开的 OAuth 客户端标识：

- Gmail 使用 Google OAuth 客户端；
- Microsoft 365 / Outlook 使用 Microsoft Entra 应用；
- Gmail 的授权码流程是否使用外部回调或回环回调，由 OpenMailX 服务根据请求和环境能力判断；
- Microsoft 只使用设备码验证，不依赖回调地址，也不使用 PKCE。

客户端 ID 是公开标识，不是用户凭据。Gmail 公共客户端使用 PKCE，不需要客户端 Secret；只有部署明确采用机密客户端时才配置 `gmail.clientSecret`。Microsoft 设备码使用公共客户端，不需要客户端 Secret，配置中的 `microsoft.clientSecret` 不会发送给 Microsoft。

## 配置来源

OAuth 配置按以下优先级读取：

1. `<数据目录>/oauth.json`；
2. 环境变量；
3. 构建时嵌入的公共客户端 ID。

配置在服务启动时读取，修改后需要完全退出并重新启动服务。默认数据目录：

| 系统 | 数据目录 |
| --- | --- |
| macOS | `~/Library/Application Support/openmailx` |
| Linux | `~/.config/openmailx` |
| Windows | `%AppData%\openmailx` |

设置 `OPENMAILX_DATA_DIR` 时使用该目录。

## 配置文件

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

字段：

- `callbackUrl`：可选的外部 HTTPS 回调，仅用于 Gmail。路径必须以 `/oauth/callback` 结尾，且不能包含查询参数、片段或用户名密码。Microsoft 始终使用设备码，忽略该字段。
- `gmail.clientId`：参与 Gmail 授权的 Google OAuth 客户端 ID。
- `gmail.clientSecret`：仅机密客户端需要；公共 PKCE 客户端留空。
- `microsoft.clientId`：Microsoft Entra 应用的应用程序（客户端）ID。
- `microsoft.tenant`：设备码与令牌端点使用的租户。默认 `common`；其他常用值为 `organizations`、`consumers`，或一个明确的租户域名 / ID。必须与 Entra 应用允许的账户类型一致。
- `microsoft.clientSecret`：为兼容旧配置保留读取，但不会用于设备码、令牌轮询或刷新；Microsoft 公共客户端不需要它。

配置文件不接受自定义供应商端点。未知字段、无效租户和不符合规则的回调地址会导致启动配置校验失败。建议在 macOS 与 Linux 上限制权限：

```bash
chmod 600 "<数据目录>/oauth.json"
```

## 环境变量

当 `oauth.json` 未提供字段或该字段为空时，可使用：

```bash
export OPENMAILX_OAUTH_CALLBACK_URL="https://mail.example.com/oauth/callback"
export OPENMAILX_GMAIL_CLIENT_ID="your-google-client-id"
export OPENMAILX_MICROSOFT_CLIENT_ID="your-microsoft-client-id"
export OPENMAILX_MICROSOFT_TENANT="common"
```

Gmail 机密客户端额外使用：

```bash
export OPENMAILX_GMAIL_CLIENT_SECRET="your-secret"
```

环境变量的空值不会覆盖文件或构建内嵌配置。公共客户端不应设置客户端 Secret。

## 构建时内嵌

构建时可把以下公开值写入二进制：

- `OPENMAILX_GMAIL_CLIENT_ID`；
- `OPENMAILX_MICROSOFT_CLIENT_ID`；
- 可选的 `OPENMAILX_MICROSOFT_TENANT`。

这样发行产物无需终端用户提供客户端标识。运行时 `oauth.json` 和环境变量仍可覆盖或补齐内嵌值。不要在桌面发行二进制中嵌入客户端 Secret。

## 运行时选择

Gmail 的每个新 flow 根据当前入口使用下表中的第一条可用路径；Microsoft **始终**使用设备码：

| 条件 | Gmail | Microsoft |
| --- | --- | --- |
| 服务配置了可访问的外部 HTTPS `callbackUrl` | Authorization Code + PKCE S256 | 设备码 |
| 请求入口可提供动态回环回调 | Authorization Code + PKCE S256 | 设备码 |
| 没有上述回调 | Authorization Code + PKCE S256，固定无监听回环重定向并回传授权结果 | 设备码 |

`authorizationMode` 仅对 Microsoft 有意义：`auto` 与 `device_code` 都启动设备码；`authorization_code` 返回 `MICROSOFT_DEVICE_CODE_ONLY`。Microsoft 的 flow 不接收 redirect URI、PKCE verifier、身份 nonce 或手工授权码。

Gmail 路径最终由服务端交换令牌，Microsoft 路径由服务端轮询设备码换取令牌；随后都验证 IMAP 与 SMTP 的 XOAUTH2 登录，并加密保存凭据。

## Gmail 回调类型

### 动态回环回调

桌面 API 与可直接访问的本机 Web API 使用当前监听端口和请求实际使用的回环主机：

```text
http://127.0.0.1:<api-port>/oauth/callback
http://localhost:<api-port>/oauth/callback
```

桌面和 headless 服务可能使用随机空闲端口；headless 默认端口为 `8787`，除非在端口冲突时改选其他端口。回调地址保留请求实际使用的回环主机，不会跨 `127.0.0.1` 与 `localhost` 改写，避免浏览器解析到不一致的地址族后回调失败。回环回调只接受 loopback 主机、明确端口和 `/oauth/callback` 路径，不会扩大为任意主机监听。

### 外部 HTTPS 回调

共享或反向代理部署可把 `callbackUrl` 设置为公开 HTTPS 地址。代理必须把完整 `/oauth/callback` 路径转发到 OpenMailX API，并保留查询参数。只转发静态页面与 `/api/*` 不足以完成 OAuth。外部回调只影响 Gmail。

### 无监听回环重定向

Gmail 没有入站回调时使用：

```text
http://127.0.0.1:53682/oauth/callback
```

OpenMailX 不监听端口 `53682`。浏览器完成授权后会停在该地址，用户把地址栏中的完整 URL 或 `code` 参数交给等待面板。前端核对完整 URL 中的 `state` 后，仅把授权码提交给当前用户的 flow；后端使用 flow 保存的 PKCE verifier、nonce 与原 redirect URI 交换令牌。这条路径不创建监听器，不需要独立 TCP API，也不把回调路径暴露给 fnOS 统一网关。

## 准备 Gmail 客户端

1. 在 Google Cloud 中创建或选择项目。
2. 配置 OAuth 同意屏幕。测试状态时，只允许已加入测试用户的账户完成授权。
3. 创建桌面 / 已安装应用类型的 OAuth 客户端，取得客户端 ID。公共客户端配合 PKCE，不需要客户端 Secret。
4. 允许邮件范围 `https://mail.google.com/`；`openid` 与 `email` 用于身份验证。
5. 如需日历或联系人只读同步，在项目中启用对应 API，并允许 OpenMailX 使用的只读范围。
6. 无入站回调时，安装应用客户端必须允许 RFC 8252 回环重定向；OpenMailX 使用 `http://127.0.0.1:53682/oauth/callback`。
7. 使用外部 `callbackUrl` 时登记完整 HTTPS 地址；若改用 Web 类型客户端，按 Google 对 Web 客户端的要求登记精确 redirect URI 和受控来源。
8. 把客户端 ID 写入构建配置、`oauth.json` 或环境变量并重启 OpenMailX。

Google Workspace 还可要求管理员批准第三方应用或相应 scope。

## 准备 Microsoft 客户端

1. 在 Microsoft Entra 管理中心注册应用。
2. 选择与目标账户相符的受支持账户类型，并让 `microsoft.tenant` 与其一致；默认 `common` 同时覆盖个人与工作/学校账户。
3. 对公共客户端启用公共客户端流程。设备授权使用公共客户端，不需要、也不发送客户端 Secret。
4. 确认租户未禁用设备授权流程。
5. **不需要**为 Microsoft 登记动态回环或外部 HTTPS 回调；OpenMailX 不会使用它们。配置 `callbackUrl`、`http://localhost:53682/oauth/callback` 或 Web 平台回调不会改变 Microsoft 流程。
6. 添加委托权限 `IMAP.AccessAsUser.All` 与 `SMTP.Send`。OpenMailX 同时请求 `offline_access openid email profile`；启用日历或联系人同步时，仅追加相应只读权限。
7. 如果组织要求管理员同意，先完成批准。不要启用资源所有者密码授予。
8. 把客户端 ID、租户写入配置或环境变量并重启 OpenMailX。

OpenMailX 根据已验证的邮箱身份选择 SMTP 主机：Outlook.com / Hotmail / Live / MSN 使用 `smtp-mail.outlook.com`，Microsoft 365 自定义域使用 `smtp.office365.com`；IMAP 始终使用 `outlook.office365.com:993`。服务端会拒绝使用密码连接 Microsoft 邮件主机，返回 `MICROSOFT_DEVICE_CODE_ONLY`。

## 浏览器启动

Gmail 系统默认浏览器是首选授权入口，供应商可以看到用户正常使用的浏览器及其登录会话。桌面应用只有在系统浏览器启动失败时，才尝试兼容 Chromium 或 Firefox 的受控窗口；受控窗口只用于传输兼容，不伪造 User-Agent，也不绕过供应商安全提示。

Microsoft 设备验证页始终作为普通外部页面打开。当前 OpenMailX 窗口保留等待面板，显示一次性代码并等待后台轮询完成。

## 配置检查

重启后进入“设置 → 账户与同步 → 连接邮箱”：

1. Gmail 与 Microsoft 卡片应显示为已配置。
2. 普通用户只需选择供应商并点击登录，不需要选择回调或授权模式。
3. Gmail 在共享实例无回调时应自动进入授权码回传。回环入口的回调地址应保留实际请求的回环主机（例如 `127.0.0.1`），以匹配监听地址。
4. Microsoft 无论是否有回调，都应进入设备授权并显示 `user_code`。
5. 连接时间过长时，可在通用 IMAP 表单输入邮箱地址，使用“自动检测服务器”查看公开服务商配置；检测不会发送密码。

维护者可调用 `GET /api/v1/accounts/oauth/providers`。响应只包含供应商状态、授权模式、授权码流程可用性和同步能力，不返回客户端 Secret。

## 安全要求

- 每个 Gmail Authorization Code flow 都有独立 `state`、PKCE verifier 与身份 nonce，10 分钟过期且只能完成一次。
- 同一用户开始新授权时，旧的未完成 pending flow 会被取消并停止其设备码轮询；正在写入的 flow 不会被覆盖。
- token endpoint 和 ID token 验证只在后端执行；客户端不接收 verifier、nonce、设备码或令牌。
- 外部回调必须使用 HTTPS；本机 HTTP 只允许 loopback 主机。
- 已配置外部回调时，服务只接受与配置地址 authority 相符的回调请求。
- Gmail 用户回传的完整回调 URL 或授权码只属于当前 flow，不能指定新 redirect URI。
- Microsoft 设备码只在服务端保存，并按供应商 interval 轮询；`slow_down` 会增加当前 flow 的等待时间。
- Microsoft 设备授权与刷新请求不发送客户端 Secret。
- OAuth 状态事件只发布 `flowId`、`status`、可选 `accountId` 和错误码，不携带凭据。
- 访问令牌与刷新令牌通过账户凭据密钥加密后写入 SQLCipher；REST、MCP 与审计响应不返回这些值。
- 重新授权必须匹配原供应商与 subject，不能把另一邮箱写入旧账户。
