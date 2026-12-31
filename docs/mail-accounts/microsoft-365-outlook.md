# Microsoft 365 / Outlook 接入

本文说明如何连接 Microsoft 365、Exchange Online、Outlook.com、Hotmail、Live 或 MSN 邮箱。OpenMailX 支持三种 Microsoft 登录方式：**验证码登录（设备授权码）**、**授权码 + PKCE 回调（浏览器跳转）**和**粘贴授权码**。Web 界面默认使用验证码登录，桌面端默认使用浏览器跳转；两者都可以在连接窗口里手动切换。取得令牌后通过 XOAUTH2 登录 IMAP 与 SMTP。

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
3. 在“登录方式”里保持默认即可：Web 界面默认 **验证码登录**，桌面端默认 **浏览器跳转**。
4. 验证码登录：对话框显示并按一次性验证码自动尝试复制，同时打开微软授权页；在微软页面输入验证码并点击“继续 / 接受”，授权成功后对话框自动继续。没有自动复制时，点“复制验证码”再粘贴。
5. 浏览器跳转：浏览器打开 Microsoft 登录页，完成登录和授权后自动回到 OpenMailX。
6. 需要时可在“登录方式”里手动切换为“粘贴授权码”：复制授权链接并在浏览器里登录，再把地址栏中的完整 URL（或其中的授权码）粘贴回等待面板。
7. Microsoft 返回令牌后，OpenMailX 核对实际登录身份，并使用 XOAUTH2 验证 IMAP 与 SMTP。
8. 两项协议验证都成功后，账户出现并开始首次同步。

REST API 的 `authorizationMode` 接受 `device_code`、`authorization_code` 与 `auto`（缺省）：`device_code` 返回一次性 `userCode` 与微软验证页，随后轮询 flow 状态即可；`authorization_code` 返回授权链接并由调用方回传回调 URL 或授权码；`auto` 在能接收回调的入口（配置的 `callbackUrl` 或带明确回环端口的本机 Host）自动回调，否则回退到 `authorization_code`。其他值返回 `VALIDATION_ERROR`。

> [!NOTE]
> “高级”中只保留网络代理配置。登录方式默认值取决于当前入口（Web 为验证码登录，桌面为浏览器跳转），需要时可在连接窗口手动切换。

## 自动识别服务商

OpenMailX 允许在通用 IMAP 表单中输入邮箱地址后自动检测服务器。检测到 Microsoft 托管邮箱（例如 `@outlook.com`，或 MX 指向 Microsoft 的自定义域）时，会切换到 Microsoft 登录。不能使用网页密码或应用密码连接 Microsoft 的 IMAP / SMTP 地址；服务端会以 `MICROSOFT_OAUTH_REQUIRED` 拒绝此类连接。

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
- 使用自动回调时，Entra 应用是否登记了 `http://localhost/oauth/callback`（Entra 对 `localhost` 忽略端口，桌面端随机回环端口也匹配）或 HTTPS `callbackUrl`；
- 使用粘贴授权码时，Entra 应用是否登记了 `http://localhost:53682/oauth/callback`；

应用租户可通过 `microsoft.tenant` 指定 `common`、`organizations`、`consumers`、租户域名或租户 ID，但必须与 Entra 应用允许的账户类型一致。OpenMailX 默认使用 `common`。

## 重新授权

1. 在设置页找到该 Microsoft 账户。
2. 点击“重新授权”。
3. 按当前登录方式完成授权：验证码登录在微软页面输入验证码；浏览器跳转自动返回；粘贴授权码把地址栏中的回调地址或授权码粘贴回等待面板。
4. 使用原来的 Microsoft 地址登录。OpenMailX 更新加密令牌并恢复同步。

选择另一个账户会得到 `OAUTH_ACCOUNT_MISMATCH`，原连接保持不变。

## 常见问题

**页面显示 OAuth 配置不可用**

`OAUTH_NOT_CONFIGURED` 表示当前构建或部署没有提供 Microsoft OAuth 客户端；`OAUTH_CLIENT_CONFIGURATION` 表示 Entra 应用拒绝当前授权模式、账户类型或 scope。正式发行包应重新安装或更新；自行构建和部署应检查 `microsoft.clientId`、`microsoft.tenant`、回调地址（回环或 HTTPS `callbackUrl`）与重定向 URI 登记。公共客户端不需要 Secret；受控的自建部署也可以配置机密客户端 Secret。

**浏览器显示应用或环境不安全**

不要伪造 User-Agent 或关闭供应商安全检查。OpenMailX 使用正常注册的系统默认浏览器打开验证页。

**浏览器停在无法访问的本地地址**

这是“粘贴授权码”方式的正常现象。复制浏览器地址栏中的完整 URL 回到 OpenMailX，粘贴到等待面板并点击“完成授权”。不要手工修改地址或 `state`。

**验证码输错了或提示已过期**

验证码有效期 15 分钟且只能用一次。关闭当前等待面板后重新点击连接，会生成新的验证码；旧验证码立即失效。

**管理员同意或租户错误**

确认登录账户属于 Entra 应用允许的租户。组织管理员需检查委托权限、租户限制、条件访问以及邮箱许可证。

**授权成功但 SMTP 失败**

组织可能单独禁用 SMTP AUTH，或邮箱许可证不包含 Exchange Online 邮件提交能力。由管理员检查邮箱策略后重新授权。

**刷新失败**

`OAUTH_REFRESH_FAILED` 表示供应商暂时未能刷新令牌，连接会保留，可稍后重试同步。`OAUTH_REAUTH_REQUIRED` 表示刷新令牌已撤销或失效，需要重新授权。
