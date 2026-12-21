# Gmail 接入

本文演示如何把个人 Gmail 或 Google Workspace 邮箱通过 OAuth 2.0 接入 OpenMailX。OpenMailX 会用 XOAUTH2 登录 IMAP 和 SMTP，不会要求你输入 Google 网页密码。

## 开始之前

正式桌面发行包已内置 Gmail 登录能力，不需要用户配置 OAuth 应用。自行构建或自行部署时，确认以下条件：

- 已按 [OAuth 客户端配置](oauth-setup.md) 提供 Google 客户端，或使用带内嵌配置的正式构建。
- 该 Gmail 或 Google Workspace 邮箱允许 IMAP 访问。
- 如果是组织账户，管理员允许应用使用 `https://mail.google.com/` 范围。
- OpenMailX 桌面程序或 headless 服务保持运行，直到授权流程完成。

在 Gmail 网页设置中打开“转发和 POP/IMAP”，确认“IMAP 访问”已启用。关闭该选项时，OAuth 本身成功，但收信验证会失败。

## 连接步骤

1. 打开 OpenMailX 的“设置 → 账户与同步”。
2. 点击“连接邮箱”。
3. 选择 **Gmail**。
4. 点击“使用 Gmail 登录”，不需要填写邮箱地址或显示名称。
5. 桌面版会先用系统默认浏览器打开 Google 官方授权页；只有默认浏览器启动失败时才回退到 Chromium 系浏览器的独立窗口。网页 / PWA 会优先在正在使用的浏览器新标签页中打开，弹窗被拦截时自动改为当前标签页。选择正确账户并允许 OpenMailX 请求的邮件权限。
6. 完成授权后，回调页会尝试自动关闭，应用会自动读取授权结果。若浏览器不允许脚本关闭窗口，页面会显示完成提示。
7. OpenMailX 会从 Google 返回的身份生成显示名，依次验证 IMAP 登录、SMTP 认证、保存加密令牌并开始首次同步。

如果浏览器没有自动打开，在等待面板中点击“打开授权页”；也可以直接打开“备用授权链接”，或复制授权链接到任意浏览器，OpenMailX 会继续检查授权结果。

## 预期结果

成功后，设置页会出现 Gmail 账户：

- 来源显示为 `Gmail · OAuth 2.0`。
- 收信服务器显示 `imap.gmail.com:993` 与 TLS。
- 发信服务器显示 `smtp.gmail.com:465` 与 TLS。
- 状态先显示正在同步，随后显示已同步。
- 最近同步时间更新，首次同步导入最近 30 天邮件。

按 [验证与排障](verification-troubleshooting.md) 向自己发送一封测试邮件，并确认它进入“已发送”和收件箱。

## 重新授权

当访问令牌无法自动刷新，或管理策略要求重新确认时：

1. 在设置页找到该 Gmail 账户。
2. 点击“重新授权”。
3. 在浏览器中授权同一个 Gmail 地址。
4. 完成后，OpenMailX 恢复连接并重新同步。

授权另一个 Gmail 地址会得到 `OAUTH_ACCOUNT_MISMATCH`，已有账户不会被覆盖。

## 常见问题

**浏览器登录暂不可用**

自行构建出现 `OAUTH_NOT_CONFIGURED` 时，由维护者提供 `gmail.clientId` 或 `OPENMAILX_GMAIL_CLIENT_ID` 后重启 OpenMailX。桌面公共客户端使用 PKCE，不需要客户端密钥；只有明确使用机密客户端时才额外配置 `clientSecret`。正式发行包遇到此错误时应更新或重新安装。

**Google 显示应用未验证或拒绝访问**

应用处于测试模式时，只能使用已加入测试用户的账户。Google Workspace 还可能由管理员限制第三方应用。由项目或组织管理员处理相应策略后再试。

**浏览器完成，但 OpenMailX 提示回调无效**

`OAUTH_STATE_INVALID` 表示授权请求已过期、被取消或已使用。重新点击“使用 Gmail 登录”，并在 10 分钟内完成。

**授权成功，IMAP 或 SMTP 验证失败**

检查 Gmail 是否启用 IMAP，以及 Google Workspace 是否允许邮件客户端访问。错误提示来自本机验证，Google 令牌本身可能已经有效。

**同步返回授权已过期**

刷新令牌被撤销或失效时会出现 `OAUTH_REAUTH_REQUIRED`。点击“重新授权”，不要在 IMAP 表单中填写网页密码。
