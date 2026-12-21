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
4. 桌面版会先用系统默认浏览器打开 Microsoft 官方登录页，以复用已有登录、通行密钥和多因素验证会话；只有默认浏览器启动失败时才回退到 Chromium 系浏览器的独立窗口。网页 / PWA 会优先在正在使用的浏览器新标签页中打开，弹窗被拦截时自动改为当前标签页。选择工作、学校或个人账户，并完成多因素认证。
5. 同意请求的登录、离线访问、IMAP 与 SMTP 权限。
6. 回调页会尝试自动关闭并返回 OpenMailX。应用会交换授权码，从登录身份生成显示名，并验证 IMAP 与 SMTP。
7. 验证通过后，账户出现在设置页并开始首次同步。

如果浏览器没有自动打开，可使用授权等待面板中的“打开授权页”“备用授权链接”或“复制授权链接”；换个浏览器打开链接后，OpenMailX 仍会继续检查授权结果并完成邮箱添加。

在飞牛 NAS 的 LAN 页面或独立 TCP 入口中，如果没有配置公网 HTTPS `callbackUrl`，OpenMailX 会自动改用 Microsoft Device Code。等待面板会显示一次性的用户代码，并打开 `https://microsoft.com/devicelogin`。输入代码并完成登录后，原页面会按 Microsoft 返回的轮询间隔自动完成账户验证，不需要把当前应用窗口跳转到 Microsoft。配置了 `callbackUrl` 时，Gmail 与 Microsoft 都优先使用标准授权码回调。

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

正式发行包应更新或重新安装。自行构建时确认 `microsoft.clientId` 或 `OPENMAILX_MICROSOFT_CLIENT_ID` 已设置并重启服务；桌面公共客户端使用 PKCE，不需要客户端密钥，只有明确使用机密客户端时才填写 `clientSecret`。飞牛 LAN 场景若启动设备码请求失败，还需检查 NAS 能否访问 `login.microsoftonline.com`。

**管理员同意或租户错误**

工作或学校账户不能使用只面向个人账户的租户策略。把 `microsoft.tenant` 设置为组织租户 ID 或域名，并确认 Entra 应用的账户类型允许该组织。

**授权成功但 SMTP 失败**

组织可能单独禁用了 SMTP AUTH，或邮箱许可证不包含 Exchange Online。由管理员检查邮箱策略后，再点击“重新授权”。

**刷新失败**

短暂网络故障返回 `OAUTH_REFRESH_FAILED` 时，连接不会被删除，稍后重试同步即可。刷新令牌被撤销时返回 `OAUTH_REAUTH_REQUIRED`，需要重新授权。
