# OAuth 客户端与回调配置

本文面向自行构建 OpenMailX 或部署共享实例的维护者。普通用户只需在连接窗口中登录邮箱，不需要配置客户端、回调或授权模式。

## 部署职责

构建或部署方提供公开的 OAuth 客户端标识：

- Gmail 使用 Google OAuth 客户端；
- Microsoft 365 / Outlook 使用 Microsoft Entra 应用；
- 当前入口是否能接收回调，由 OpenMailX 服务根据请求和环境能力判断；
- 无回调时使用哪种 OAuth 流程，由 OpenMailX 自动选择。

客户端 ID 是公开标识，不是用户凭据。公共客户端使用 PKCE，不需要客户端 Secret。只有部署明确采用机密客户端时才配置 `clientSecret`；敏感值不得写入版本控制、日志、客户端响应或普通发行包。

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

- `callbackUrl`：可选的外部 HTTPS 回调。路径必须以 `/oauth/callback` 结尾，且不能包含查询参数、片段或用户名密码。配置后，Gmail 与 Microsoft 都优先使用该回调。
- `gmail.clientId`：必须为参与 Gmail 授权的 Google OAuth 客户端 ID。
- `gmail.clientSecret`：仅机密客户端需要；公共 PKCE 客户端留空。
- `microsoft.clientId`：Microsoft Entra 应用的应用程序（客户端）ID。
- `microsoft.clientSecret`：仅机密客户端需要；公共 PKCE 客户端留空。
- `microsoft.tenant`：授权与令牌端点使用的租户。默认 `common`；其他常用值为 `organizations`、`consumers`，或一个明确的租户域名 / ID。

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

机密客户端额外使用：

```bash
export OPENMAILX_GMAIL_CLIENT_SECRET="your-secret"
export OPENMAILX_MICROSOFT_CLIENT_SECRET="your-secret"
```

环境变量的空值不会覆盖文件或构建内嵌配置。公共客户端不应设置客户端 Secret。

## 构建时内嵌

构建时可把以下公开值写入二进制：

- `OPENMAILX_GMAIL_CLIENT_ID`；
- `OPENMAILX_MICROSOFT_CLIENT_ID`；
- 可选的 `OPENMAILX_MICROSOFT_TENANT`。

这样发行产物无需终端用户提供客户端标识。运行时 `oauth.json` 和环境变量仍可覆盖或补齐内嵌值。不要在桌面发行二进制中嵌入客户端 Secret；需要机密客户端的部署应在受控服务环境中运行时提供。

## 运行时选择

OpenMailX 不要求用户选择环境。每个新 flow 根据当前入口使用下表中的第一条可用路径：

| 条件 | Gmail | Microsoft |
| --- | --- | --- |
| 服务配置了可访问的外部 HTTPS `callbackUrl` | Authorization Code + PKCE S256 | Authorization Code + PKCE S256 |
| 请求入口可提供动态回环回调 | Authorization Code + PKCE S256 | Authorization Code + PKCE S256 |
| 没有上述回调 | Authorization Code + PKCE S256，固定无监听回环重定向并回传授权结果 | Device Authorization Grant |

这个选择只影响 OAuth 授权步骤。两条路径最终都由服务端交换或轮询令牌，随后验证 IMAP 与 SMTP 的 XOAUTH2 登录，并加密保存凭据。

## 回调类型

### 动态回环回调

桌面 API 与可直接访问的本机 Web API 使用当前监听端口：

```text
http://localhost:<api-port>/oauth/callback
```

桌面和 headless 服务可能使用随机空闲端口；headless 默认端口为 `8787`，除非在端口冲突时改选其他端口。Vite 开发界面会把回调代理到已验证的本地后端。

回环回调只接受 loopback 主机、明确端口和 `/oauth/callback` 路径。它不会被扩大为任意主机监听。

### 外部 HTTPS 回调

共享或反向代理部署可把 `callbackUrl` 设置为公开 HTTPS 地址。代理必须把完整 `/oauth/callback` 路径转发到 OpenMailX API，并保留查询参数。只转发静态页面与 `/api/*` 不足以完成 OAuth。

不同部署地址通常需要在 Google Cloud 与 Microsoft Entra 中分别登记。仅设置 `callbackUrl` 而不登记对应 redirect URI，或在供应商登记了地址而反向代理未转发，都会导致授权页或 token 交换失败。

### 无监听回环重定向

没有入站回调时使用：

| 供应商 | redirect URI |
| --- | --- |
| Gmail | `http://127.0.0.1:53682/oauth/callback` |
| Microsoft | `http://localhost:53682/oauth/callback` |

OpenMailX 不监听端口 `53682`。浏览器完成授权后会停在该地址，用户把地址栏中的完整 URL 或 `code` 参数交给等待面板。前端核对完整 URL 中的 `state` 后，仅把授权码提交给当前用户的 flow；后端使用 flow 保存的 PKCE verifier、nonce 与原 redirect URI 交换令牌。

这条路径不创建监听器，不需要独立 TCP API，也不把回调路径暴露给 fnOS 统一网关。

## 准备 Gmail 客户端

1. 在 Google Cloud 中创建或选择项目。
2. 配置 OAuth 同意屏幕。测试状态时，只允许已加入测试用户的账户完成授权。
3. 创建桌面 / 已安装应用类型的 OAuth 客户端，取得客户端 ID。公共客户端配合 PKCE，不需要客户端 Secret。
4. 允许邮件范围 `https://mail.google.com/`；`openid` 与 `email` 用于身份验证。
5. 如需日历或联系人只读同步，在项目中启用对应 API，并允许 OpenMailX 使用的只读范围。客户端只会请求用户在连接窗口中选择的数据域。
6. 无入站回调时，安装应用客户端必须允许 RFC 8252 回环重定向；OpenMailX 使用 `http://127.0.0.1:53682/oauth/callback`。
7. 使用外部 `callbackUrl` 时，登记完整 HTTPS 地址；若改用 Web 类型客户端，按 Google 对 Web 客户端的要求登记精确 redirect URI 和受控来源。
8. 把客户端 ID 写入构建配置、`oauth.json` 或环境变量并重启 OpenMailX。

Google Workspace 还可要求管理员批准第三方应用或相应 scope。

## 准备 Microsoft 客户端

1. 在 Microsoft Entra 管理中心注册应用。
2. 选择与目标账户相符的受支持账户类型，并让 `microsoft.tenant` 与其一致。
3. 对公共客户端启用公共客户端流程；设备授权与无 Secret 的 PKCE 流程需要该设置。
4. 为动态回环回调配置移动和桌面平台以及 `http://localhost/oauth/callback` 规则。Entra 对 localhost 规则忽略端口，因此可覆盖动态 API 端口与无回调 PKCE 使用的 `53682`。
5. 若当前环境不能接收回调并自动使用设备码，确认租户没有禁用设备授权。
6. 若使用外部 `callbackUrl`，在 Web 平台登记完整 HTTPS 回调，并确保代理把 `/oauth/callback` 转发到 OpenMailX API。
7. 添加委托权限 `IMAP.AccessAsUser.All` 与 `SMTP.Send`。OpenMailX 同时请求 `offline_access openid email profile`；启用日历或联系人同步时，仅追加相应只读权限。
8. 如果组织要求管理员同意，先完成批准。不要启用资源所有者密码授予。
9. 把客户端 ID、租户与可选机密客户端 Secret 写入配置或环境变量，并重启 OpenMailX。

OpenMailX 根据已验证的邮箱身份选择 SMTP 主机：Outlook.com / Hotmail / Live / MSN 使用 `smtp-mail.outlook.com`，Microsoft 365 自定义域使用 `smtp.office365.com`；IMAP 始终使用 `outlook.office365.com:993`。

## 浏览器启动

系统默认浏览器是首选的授权入口，供应商可以看到用户正常使用的浏览器及其登录会话。桌面应用只有在系统浏览器启动失败时，才尝试兼容 Chromium 或 Firefox 的受控窗口。

受控窗口使用独立 profile；Chromium 通过 CDP `Fetch`、Firefox 通过 WebDriver BiDi 在回调请求离开发送前截获，并返回本地 `204`。该机制只用于传输兼容，不伪造 User-Agent，也不绕过供应商安全提示。

网页与 PWA 在当前浏览器上下文打开授权页；弹窗受阻时可回到当前标签页。设备授权与手工授权码流程始终打开普通外部页面，OpenMailX 等待面板保持在原窗口。

## 配置检查

重启后进入“设置 → 账户与同步 → 连接邮箱”：

1. Gmail 与 Microsoft 卡片应显示为已配置。
2. 普通用户只需选择供应商并点击浏览器登录，不需要选择回调或授权模式。
3. Gmail 在共享实例无回调时应自动进入授权码回传。
4. Microsoft 在共享实例无回调时应自动进入设备授权并显示 `user_code`。
5. 有公网或回环回调时，两者都应优先使用 Authorization Code + PKCE。

维护者可调用 `GET /api/v1/accounts/oauth/providers`。响应只包含供应商状态、授权码流程可用性和同步能力，不返回客户端 Secret。

## 安全要求

- 每个 Authorization Code flow 都有独立 `state`、PKCE verifier 与身份 nonce，10 分钟过期且只能完成一次。
- token endpoint 和 ID token 验证只在后端执行；客户端不接收 verifier、nonce、设备码或令牌。
- 外部回调必须使用 HTTPS；本机 HTTP 只允许 loopback 主机。
- 已配置外部回调时，服务只接受与配置地址 authority 相符的回调请求。
- 用户回传的完整回调 URL 或授权码只属于当前 flow，不能指定新 redirect URI。
- Microsoft 设备码只在服务端保存，并按供应商 interval 轮询；`slow_down` 会增加当前 flow 的等待时间。
- OAuth 状态事件只发布 `flowId`、`status`、可选 `accountId` 和错误码，不携带凭据。
- 访问令牌与刷新令牌通过账户凭据密钥加密后写入 SQLCipher；REST、MCP 与审计响应不返回这些值。
- 重新授权必须匹配原供应商与 subject，不能把另一邮箱写入旧账户。
