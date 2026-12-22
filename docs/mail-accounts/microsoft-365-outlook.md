# Microsoft 365 / Outlook 接入

本文演示如何通过 OAuth 2.0 连接 Microsoft 365、Exchange Online、Outlook.com、Hotmail、Live 或 MSN 邮箱。OpenMailX 使用 IMAP 收信、SMTP 发信和 XOAUTH2 认证。

## 开始之前

正式桌面发行包已内置 Microsoft 登录能力，不需要用户配置 OAuth 应用。自行构建或自行部署时，确认以下条件：

- 已按 [OAuth 客户端配置](oauth-setup.md) 提供 Microsoft Entra 应用，或使用带内嵌配置的正式构建。
- 应用的租户设置与要登录的账户类型一致。
- 组织账户已完成所需的管理员同意。
- Exchange Online 邮箱允许 IMAP，并允许 SMTP AUTH。
- 账户没有只允许交互式网页应用的策略阻止邮件客户端协议。

管理员通常需要在 Exchange 管理中心为相应邮箱启用 IMAP，并在需要时启用 SMTP AUTH。具体策略应以组织安全要求为准。

## 连接步骤

1. 打开“设置 → 账户与同步”，点击“连接邮箱”。
2. 选择 **Microsoft 365 / Outlook**。
3. 点击“使用 Microsoft 365 / Outlook 登录”，不需要填写邮箱地址或显示名称。
4. 桌面版优先使用系统默认浏览器。默认浏览器为 Chrome、Edge、Brave、Chromium 或 Firefox 时，OpenMailX 会启动隔离的 OAuth 授权窗口并保留供应商登录会话；其他默认浏览器会直接打开标准授权窗口。网页 / PWA 会在正在使用的浏览器新标签页中打开，弹窗被拦截时自动改为当前标签页。选择工作、学校或个人账户，并完成多因素认证。
5. 同意请求的登录、离线访问、IMAP 与 SMTP 权限。
6. 可受控的桌面授权窗口会在 Microsoft 重定向到 OAuth callback 时，于请求发出前直接截获授权码和 state 并关闭；本地回调地址只作为重定向标识，不会打开本地页面或访问回调端口。其他默认浏览器以及网页 / PWA 会使用标准回调，并尝试自动关闭返回 OpenMailX。应用随后交换授权码，从登录身份生成显示名，并验证 IMAP 与 SMTP。
7. 验证通过后，账户出现在设置页并开始首次同步。

如果浏览器没有自动打开，可使用授权等待面板中的“打开授权页”“备用授权链接”或“复制授权链接”；换个浏览器打开链接后，OpenMailX 仍会继续检查授权结果并完成邮箱添加。

在飞牛 NAS 的统一网关或独立 TCP 入口中，如果没有配置公网 HTTPS `callbackUrl`，OpenMailX 会使用 Microsoft 标准授权码流程与 PKCE S256。登录完成后浏览器会重定向到固定的 `http://localhost:53682/oauth/callback`，NAS 并没有监听这个端口，因此页面可能提示无法连接 localhost；这是预期结果。复制地址栏中的完整 URL，或其中 `code` 参数，粘贴到 OpenMailX 授权面板并点击“使用授权码继续”。OpenMailX 会用该 flow 保存的 PKCE verifier 与身份 nonce 直接向 Microsoft 交换令牌，不需要开放 NAS 端口。配置了 `callbackUrl` 时，Gmail 与 Microsoft 都优先使用普通自动回调。Device Code 仍保留给兼容的显式流程，但不再是飞牛版默认降级方式。

## 服务器选择

OpenMailX 会根据登录身份自动选择连接端点：

| 账户类型 | IMAP | SMTP |
| --- | --- | --- |
| Microsoft 365 / Exchange Online 自定义域 | `outlook.office365.com:993`，TLS | `smtp.office365.com:587`，STARTTLS |
| Outlook.com / Hotmail / Live / MSN 个人账户 | `outlook.office365.com:993`，TLS | `smtp-mail.outlook.com:587`，STARTTLS |

界面中先显示邮箱地址；最终身份以 Microsoft 返回的令牌为准。

## 预期结果

成功后，设置页显示 `Microsoft 365 / Outlook · OAuth 2.0`，并列出 IMAP 与 SMTP 主机。首次同步完成后，最近同步时间会更新。

请完成 [验证与排障](verification-troubleshooting.md) 中的“同步”和“发信”检查。

## 组织策略检查

如果 OAuth 授权成功但连接验证失败，管理员应检查：

- 邮箱的 IMAP 客户端访问是否启用。
- 邮箱的 SMTP AUTH 是否启用，例如 Exchange Online 中相关 CAS 邮箱属性是否允许。
- 条件访问、身份保护或应用保护策略是否阻止桌面邮件客户端。
- Entra 应用的 API 权限是否已获得管理员同意。
- 应用的受支持账户类型是否覆盖该账户。

不要通过关闭 TLS 或使用基本认证绕过策略。OpenMailX 只支持 TLS 1.2+ 与 XOAUTH2。

## 重新授权

1. 在设置页点击该账户的“重新授权”。
2. 使用同一个 Microsoft 邮箱登录并同意权限。
3. 授权成功后，OpenMailX 更新加密令牌并重新同步。

如果选择了另一个账户，服务端会返回 `OAUTH_ACCOUNT_MISMATCH`，原连接保持不变。

## 常见问题

**浏览器登录暂不可用**

正式发行包应更新或重新安装。自行构建时确认 `microsoft.clientId` 或 `OPENMAILX_MICROSOFT_CLIENT_ID` 已设置并重启服务；桌面公共客户端使用 PKCE，不需要客户端密钥，只有明确使用机密客户端时才填写 `clientSecret`。桌面版会优先调用系统默认浏览器；只有默认浏览器启动失败时才会尝试兼容 Chromium 的回退窗口。飞牛场景若授权页打不开或授权码交换失败，还需检查 NAS 能否访问 `login.microsoftonline.com`，并确认 Entra 应用已添加移动和桌面应用平台及 `http://localhost/oauth/callback` 回环回调。

**管理员同意或租户错误**

工作或学校账户不能使用只面向个人账户的租户策略。把 `microsoft.tenant` 设置为组织租户 ID 或域名，并确认 Entra 应用的账户类型允许该组织。

**授权成功但 SMTP 失败**

组织可能单独禁用了 SMTP AUTH，或邮箱许可证不包含 Exchange Online。由管理员检查邮箱策略后，再点击“重新授权”。

**刷新失败**

短暂网络故障返回 `OAUTH_REFRESH_FAILED` 时，连接不会被删除，稍后重试同步即可。刷新令牌被撤销时返回 `OAUTH_REAUTH_REQUIRED`，需要重新授权。
