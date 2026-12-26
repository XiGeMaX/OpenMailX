# Microsoft 365 / Outlook 接入

本文说明如何连接 Microsoft 365、Exchange Online、Outlook.com、Hotmail、Live 或 MSN 邮箱。OpenMailX 在所有入口统一使用 **Microsoft Authorization Code + PKCE**：能够接收回调时（桌面、本机 Web、配置了 HTTPS `callbackUrl` 的反向代理）浏览器完成授权后自动返回；无法接收回调时（Docker、fnOS 等）等待面板会要求回传授权码。取得令牌后通过 XOAUTH2 登录 IMAP 与 SMTP。

## 开始之前

确认以下条件：

- Microsoft 账户、租户和组织策略允许邮件客户端访问。
- Microsoft 365 / Exchange Online 邮箱允许 IMAP，并按需要允许 SMTP AUTH。
- 组织账户已完成必要的管理员同意，且 Entra 应用允许 OpenMailX 使用的授权流程与重定向 URI。
- 浏览器使用你平时登录 Microsoft 的账户，并允许访问 Microsoft 登录页面。
- OpenMailX 在授权完成前保持运行。

管理员通常需要在 Exchange 管理中心为账户启用 IMAP，并在需要时启用 SMTP AUTH。不要通过关闭 TLS 或启用基本认证绕过组织策略。

## 连接 Microsoft 邮箱

1. 打开 OpenMailX 的“设置 → 账户与同步”。
2. 点击“连接邮箱”，选择 **Microsoft 365 / Outlook**。
3. 点击“使用 Microsoft 365 / Outlook 登录”。OpenMailX 根据当前入口自动选择自动回调或授权码回传，不需要手动选择模式。
4. 若当前入口能够接收回调，浏览器会在完成 Microsoft 登录和授权后回到 OpenMailX。
5. 若无法接收回调（Docker、fnOS 等），浏览器会停在无法访问的本地回调地址上；复制地址栏中的完整 URL（或其中的授权码）粘贴回 OpenMailX 的等待面板，点击“使用授权码继续”。
6. Microsoft 返回令牌后，OpenMailX 核对实际登录身份，并使用 XOAUTH2 验证 IMAP 与 SMTP。
7. 两项协议验证都成功后，账户出现并开始首次同步。

Docker 或反向代理部署如果设置了外部 HTTPS 回调（`callbackUrl`），浏览器会在授权后直接回到 OpenMailX，无需粘贴授权码。REST API 仍可通过 `authorizationMode=device_code` 显式使用设备码验证（`authorization_pending` 与临时不可用表示继续等待，`slow_down` 自动增加轮询间隔）；`authorizationMode=authorization_code` 在没有回调时使用授权码回传；`auto`（默认）在回调可用时自动回调，否则使用授权码回传。

> [!NOTE]
> “高级”中只保留网络代理配置。普通用户不需要选择 Microsoft 授权模式；当前入口与部署回调能力决定默认路径。

## 自动识别服务商

OpenMailX 允许在通用 IMAP 表单中输入邮箱地址后自动检测服务器。检测到 Microsoft 托管邮箱（例如 `@outlook.com`，或 MX 指向 Microsoft 的自定义域）时，会切换到 Microsoft 登录。不能使用网页密码或应用密码连接 Microsoft 的 IMAP / SMTP 地址；服务端会以 `MICROSOFT_DEVICE_CODE_ONLY` 拒绝此类连接。

自动检测只读取公开服务商信息和公开配置，不会发送密码，也不会探测或登录你的邮箱。

## 服务器选择

OpenMailX 根据登录身份选择服务器：

| 账户类型 | IMAP | SMTP |
| --- | --- | --- |
| Microsoft 365 / Exchange Online 自定义域 | `outlook.office365.com:993`，TLS | `smtp.office365.com:587`，STARTTLS |
| Outlook.com / Hotmail / Live / MSN | `outlook.office365.com:993`，TLS | `smtp-mail.outlook.com:587`，STARTTLS |

最终邮箱身份以 Microsoft 返回并验证的令牌为准。界面填入的显示名称不会改变供应商身份。

## 预期结果

连接成功后，账户会显示 Microsoft OAuth 授权与 XOAUTH2 认证结果，并使用自动选择的 IMAP 与 SMTP 主机。请按 [验证与排障](verification-troubleshooting.md) 完成同步和发信检查。

## 组织策略

授权成功但协议验证失败时，由管理员检查：

- 邮箱的 IMAP 客户端访问是否启用；
- 邮箱和租户是否允许 SMTP AUTH；
- 条件访问、身份保护或应用保护策略是否阻止邮件客户端；
- Entra 应用的委托权限是否已获管理员同意；
- 应用的受支持账户类型和租户配置是否覆盖当前账户；
- 使用自动回调时，Entra 应用是否登记了对应的回环地址或 HTTPS 回调；
- 使用授权码回传时，Entra 应用是否登记了 `http://localhost:53682/oauth/callback`；
- 使用显式设备码时，租户是否禁用了设备授权、应用是否启用了公共客户端流程。

应用租户可通过 `microsoft.tenant` 指定 `common`、`organizations`、`consumers`、租户域名或租户 ID，但必须与 Entra 应用允许的账户类型一致。OpenMailX 默认使用 `common`。

## 重新授权

1. 在设置页找到该 Microsoft 账户。
2. 点击“重新授权”。
3. 按当前入口完成浏览器授权：能接收回调时自动返回；否则把浏览器地址栏中的回调地址或授权码粘贴回等待面板。
4. 使用原来的 Microsoft 地址登录。OpenMailX 更新加密令牌并恢复同步。

选择另一个账户会得到 `OAUTH_ACCOUNT_MISMATCH`，原连接保持不变。

## 常见问题

**页面显示 OAuth 配置不可用**

`OAUTH_NOT_CONFIGURED` 表示当前构建或部署没有提供 Microsoft OAuth 客户端；`OAUTH_CLIENT_CONFIGURATION` 表示 Entra 应用拒绝当前授权模式、账户类型或 scope。正式发行包应重新安装或更新；自行构建和部署应检查 `microsoft.clientId`、`microsoft.tenant`、回调地址（回环或 HTTPS `callbackUrl`）与重定向 URI 登记。公共客户端不需要 Secret；受控的自建部署也可以配置机密客户端 Secret。

**浏览器显示应用或环境不安全**

不要伪造 User-Agent 或关闭供应商安全检查。OpenMailX 使用正常注册的系统默认浏览器打开验证页。

**浏览器停在无法访问的本地地址**

这是无回调环境使用授权码回传的正常现象。复制浏览器地址栏中的完整 URL 回到 OpenMailX，粘贴到等待面板并点击“使用授权码继续”。不要手工修改地址或 `state`。

**显示 `user_code` 后没有完成**

这只会出现在 REST 显式指定 `authorizationMode=device_code` 时。确认已打开 Microsoft 验证页并输入当前面板中的代码；代码过期后重新开始授权。

**管理员同意或租户错误**

确认登录账户属于 Entra 应用允许的租户。组织管理员需检查委托权限、租户限制、条件访问以及邮箱许可证。

**授权成功但 SMTP 失败**

组织可能单独禁用 SMTP AUTH，或邮箱许可证不包含 Exchange Online 邮件提交能力。由管理员检查邮箱策略后重新授权。

**刷新失败**

`OAUTH_REFRESH_FAILED` 表示供应商暂时未能刷新令牌，连接会保留，可稍后重试同步。`OAUTH_REAUTH_REQUIRED` 表示刷新令牌已撤销或失效，需要重新授权。
