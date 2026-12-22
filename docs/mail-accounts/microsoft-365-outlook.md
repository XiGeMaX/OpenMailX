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
3. 保持默认登录方式“自动”，点击“使用 Microsoft 365 / Outlook 登录”。不需要填写邮箱地址或显示名称。
4. OpenMailX 会检测当前环境。配置了 `callbackUrl` 或当前入口可以接收回环回调时，自动使用 Authorization Code + PKCE S256。飞牛网关等无法接收回调的环境会自动使用设备码。
5. PKCE 流程会用操作系统正常注册的默认浏览器打开 Microsoft 授权页；设备码流程会在等待面板显示一次性 `user_code`、验证页入口、复制按钮和到期时间，并用普通默认浏览器打开验证页。
6. 按页面提示登录并同意登录、离线访问、IMAP 与 SMTP 权限。设备码流程需要把 `user_code` 输入 Microsoft 验证页。
7. 等待面板保持打开。PKCE 流程等待回调并由后端一次性交换授权码；设备码流程只轮询 OpenMailX，由后端按 Microsoft 返回的 interval 查询 token endpoint。`authorization_pending` 和临时不可用会继续等待，`slow_down` 会把后续间隔增加 5 秒并自动采用新间隔。
8. Microsoft 返回 token 后，OpenMailX 核对登录身份并验证 IMAP 与 SMTP。两项都通过后，账户出现在设置页并开始首次同步。

用户也可以打开“Microsoft 登录方式”，手动选择“PKCE 授权”或“设备码”。默认“自动”在能接收回调时优先 PKCE，无回调时才使用设备码。手动选择“PKCE 授权”且当前入口无回调时，浏览器会重定向到 `http://localhost:53682/oauth/callback`；OpenMailX 不监听该端口，用户需要复制完整回调 URL 或 `code` 参数并粘贴回面板。已有等待中的授权 flow 时还可点击“切换至设备码授权”，取消旧 flow 后重新显示 `user_code`。完整顺序和状态规则见 [OAuth 登录流程](oauth-login-flow.md)。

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

正式发行包应更新或重新安装。自行构建时确认 `microsoft.clientId` 或 `OPENMAILX_MICROSOFT_CLIENT_ID` 已设置并重启服务；桌面公共客户端不需要客户端密钥，只有明确使用机密客户端时才填写 `clientSecret`。PKCE 自动回调需要在 Entra 应用登记回环或 HTTPS 回调；设备码需要允许公共客户端流程。若自动流程不可用，可手动选择“设备码”或“PKCE 授权”。NAS 还必须能够访问 `login.microsoftonline.com`。

**出现“浏览器或应用不安全”提示**

不要通过伪造 User-Agent 或关闭供应商安全检查来绕过提示。OpenMailX 已优先使用正常系统默认浏览器；只有系统默认浏览器启动失败时才会使用受控回退窗口。遇到受控窗口被拒绝时，确保系统默认浏览器可用，或选择“设备码”，让验证页始终在普通默认浏览器中打开。

**提示“邮箱服务商未完成授权交换”**

设备码流程不会进入浏览器授权码交换。自动模式在可回调环境会优先使用 PKCE，因此错误通常来自授权码已过期、重复使用、回调 URL 不属于当前 flow，或 Entra 应用没有登记正确的回环或 HTTPS 回调地址。可重新开始，或点击“切换至设备码授权”改用不依赖回调的流程。

**管理员同意或租户错误**

工作或学校账户不能使用只面向个人账户的租户策略。把 `microsoft.tenant` 设置为组织租户 ID 或域名，并确认 Entra 应用的账户类型允许该组织。

**授权成功但 SMTP 失败**

组织可能单独禁用了 SMTP AUTH，或邮箱许可证不包含 Exchange Online。由管理员检查邮箱策略后，再点击“重新授权”。

**刷新失败**

短暂网络故障返回 `OAUTH_REFRESH_FAILED` 时，连接不会被删除，稍后重试同步即可。刷新令牌被撤销时返回 `OAUTH_REAUTH_REQUIRED`，需要重新授权。
