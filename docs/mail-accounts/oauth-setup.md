# Microsoft OAuth 客户端与回调配置

OpenMailX 的邮箱 OAuth 仅用于 Microsoft 365 / Outlook。应用必须使用 **Authorization Code + PKCE S256**；不要启用或配置设备码流程。

## 配置来源与优先级

Microsoft 客户端配置按以下顺序读取，先找到的非空值生效：

1. `<数据目录>/oauth.json`
2. 环境变量
3. 官方构建时内嵌的公共客户端值

`oauth.json` 只支持以下结构，未知字段会导致启动失败：

```json
{
  "callbackUrl": "https://mail.example.com/oauth/callback",
  "microsoft": {
    "clientId": "00000000-0000-0000-0000-000000000000",
    "clientSecret": "",
    "tenant": "common"
  }
}
```

对应环境变量：

- `OPENMAILX_MICROSOFT_CLIENT_ID`
- `OPENMAILX_MICROSOFT_CLIENT_SECRET`（仅机密客户端需要）
- `OPENMAILX_MICROSOFT_TENANT`，默认 `common`
- `OPENMAILX_OAUTH_CALLBACK_URL`

`callbackUrl` 可选。配置后必须使用 HTTPS，路径以 `/oauth/callback` 结尾，不能包含查询参数、片段或用户名密码。未配置时，本机带明确端口的入口使用动态回环回调；其他入口自动进入不监听端口的授权码回传流程。

客户端 ID 不是用户凭据。桌面或移动公共客户端使用 PKCE，不应内嵌客户端 Secret。只有部署者明确使用 Entra 机密客户端时才配置 Secret，并通过受控运行环境或受限权限的 `oauth.json` 提供。

## Microsoft Entra 应用

1. 在 Microsoft Entra 管理中心注册应用。
2. 按部署形态选择受支持的账户类型，并设置 `microsoft.tenant` 为 `common`、`organizations`、`consumers` 或具体租户 ID。
3. 在“身份验证”中启用公共客户端流（使用 PKCE）或为机密客户端创建 Secret。
4. 只添加实际使用的重定向 URI：
   - 外部部署：`https://mail.example.com/oauth/callback`
   - 本机入口：实际监听的 `http://127.0.0.1:<port>/oauth/callback` 或 `http://localhost:<port>/oauth/callback`
   - 无监听回传：`http://localhost:53682/oauth/callback`
5. 委托权限只需：
   - `openid`
   - `email`
   - `profile`
   - `offline_access`
   - `https://outlook.office.com/IMAP.AccessAsUser.All`
   - `https://outlook.office.com/SMTP.Send`
6. 根据组织策略由管理员授予同意，并确认邮箱允许 IMAP 与 SMTP AUTH。

OpenMailX 请求最小邮件权限，不请求日历或联系人 Graph scope。邮箱端点默认是 `outlook.office365.com:993`（IMAP TLS）与 `smtp.office365.com:587`（SMTP STARTTLS）；Outlook.com 使用 `smtp-mail.outlook.com`。

## 回调部署

### 外部 HTTPS 回调

反向代理必须把完整 `/oauth/callback` 路径转发到 OpenMailX API，并保留 `state`、`code` 与 `error` 查询参数。只代理静态页面和 `/api/*` 不足以完成登录。`callbackUrl` 对应的 Host 会被视为可接受的回调 Host，但 API 仍执行同源、跨站和会话边界检查。

### 本机动态回环回调

桌面和本机 Web 服务通常监听 `127.0.0.1:<随机端口>`。后端会保留请求实际使用的回环主机和端口生成回调地址，避免 `localhost` 与 `127.0.0.1` 解析不一致。该地址需要在 Entra 应用允许的回环回调范围内；不同端口通常需要按平台规则登记。

### 无监听授权码回传

fnOS 网关、Docker 或未配置外部回调的入口使用固定 redirect URI：

`http://localhost:53682/oauth/callback`

OpenMailX 不监听 `53682`。浏览器完成 Microsoft 登录后会停在该地址并显示连接失败，这是预期行为。用户复制地址栏完整 URL 或 `code` 参数，粘贴回 OpenMailX 等待面板。后端核对 URL 中的 `state` 与当前 flow 一致，再使用服务端保存的 PKCE verifier 与 nonce 交换令牌。

## 运行时检查

`GET /api/v1/accounts/oauth/providers` 只返回 Microsoft 一项，包含：

- `configured`：是否已提供客户端 ID
- `authorizationCodeAvailable`：授权码流程是否可用
- `authorizationModes`：固定为 `authorization_code`

该响应不返回客户端 Secret。

## 验证与排错

- 无法显示 Microsoft 登录：检查 `OPENMAILX_MICROSOFT_CLIENT_ID` 或 `oauth.json`，重启服务后重新打开连接窗口。
- `AADSTS` 配置或账户类型错误：核对应用支持的账户类型、`tenant` 与 Entra 平台设置。
- 回调显示 `state` 无效：flow 已过期、已取消或 URL 来自另一个授权请求；重新开始登录。
- 自动回调失败：核对 Entra 中登记的 scheme、Host、端口和 `/oauth/callback` 路径。
- 无监听回调页面无法访问：这是正常路径，复制完整 URL 或授权码回等待面板。
- 授权后提示 `MAIL_CONNECTION_FAILED`：OAuth 已完成，但组织仍禁止 IMAP/SMTP AUTH 或邮箱未启用对应协议。
- 重新授权提示 `OAUTH_ACCOUNT_MISMATCH`：浏览器登录了另一个 Microsoft 邮箱，请选择原账户重新登录。
