# Gmail 接入

本文说明如何把个人 Gmail 或 Google Workspace 邮箱接入 OpenMailX。桌面用户优先使用 OAuth 2.0；fnOS、NAS、局域网服务或无法提供公网回调的部署可以选择 Google 应用专用密码。两种方式都会登录 IMAP 与 SMTP，不会要求用户把 Google 网页密码交给 OpenMailX。

## 使用 OAuth 2.0

### 开始之前

正式桌面发行包已内置 Gmail 登录能力，不需要用户配置 OAuth 应用。自行构建或自行部署时，确认以下条件：

- 已按 [OAuth 客户端配置](oauth-setup.md) 提供 Google 客户端，或使用带内嵌配置的正式构建。
- 若服务运行在飞牛 NAS 或其他非本机入口后面，已配置并转发公网 HTTPS `callbackUrl`；Gmail 没有 Device Code 降级。
- 该 Gmail 或 Google Workspace 邮箱允许 IMAP 访问。
- 如果是组织账户，管理员允许应用使用 `https://mail.google.com/` 范围。
- OpenMailX 桌面程序或 headless 服务保持运行，直到授权流程完成。

在 Gmail 网页设置中打开“转发和 POP/IMAP”，确认“IMAP 访问”已启用。关闭该选项时，OAuth 本身成功，但收信验证会失败。

### 连接步骤

1. 打开 OpenMailX 的“设置 → 账户与同步”。
2. 点击“连接邮箱”。
3. 选择 **Gmail**。
4. 点击“使用 Gmail 登录”，不需要填写邮箱地址或显示名称。
5. 桌面版优先使用系统默认浏览器。默认浏览器为 Chrome、Edge、Brave、Chromium 或 Firefox 时，OpenMailX 会启动隔离的 OAuth 授权窗口；其他默认浏览器会直接打开标准授权窗口。网页 / PWA 会在正在使用的浏览器新标签页中打开，弹窗被拦截时自动改为当前标签页。选择正确账户并允许 OpenMailX 请求的邮件权限。
6. 可受控的桌面授权窗口会在 Google 重定向到 OAuth callback 时，于请求发出前直接截获授权码和 state 并关闭；本地回调地址只作为重定向标识，不会打开本地页面或访问回调端口。其他默认浏览器以及网页 / PWA 会使用标准回调，并在完成后尝试自动关闭，应用会自动读取授权结果。
7. OpenMailX 会从 Google 返回的身份生成显示名，依次验证 IMAP 登录、SMTP 认证、保存加密令牌并开始首次同步。

如果浏览器没有自动打开，在等待面板中点击“打开授权页”；也可以直接打开“备用授权链接”，或复制授权链接到任意浏览器，OpenMailX 会继续检查授权结果。

### 预期结果

成功后，设置页会出现 Gmail 账户：

- 来源显示为 `Gmail · OAuth 2.0`。
- 收信服务器显示 `imap.gmail.com:993` 与 TLS。
- 发信服务器显示 `smtp.gmail.com:465` 与 TLS。
- 状态先显示正在同步，随后显示已同步。
- 最近同步时间更新，首次同步导入最近 30 天邮件。

按 [验证与排障](verification-troubleshooting.md) 向自己发送一封测试邮件，并确认它进入“已发送”和收件箱。

## 使用应用专用密码

这种方式不依赖 `callbackUrl`、项目方 OAuth Broker 或公网 HTTPS 服务，适合运行在 fnOS 和局域网里的 OpenMailX。OpenMailX 固定使用 Gmail 的 IMAP 与 SMTP 服务器，不采用 POP3，因此邮件读取、已读状态、文件夹和发送记录可以和服务器正常同步。

1. 打开 Google 账号的安全设置，为邮箱开启两步验证。
2. 在 Gmail 的“设置 → 转发和 POP/IMAP”中启用 IMAP。
3. 在 Google 账号的“安全性 → 应用专用密码”中生成密码。Google 通常会显示 16 个字符，并分成四组；复制整段即可，OpenMailX 会自动移除空格。
4. 回到 OpenMailX 的“连接邮箱 → Gmail”。
5. 在登录方式中选择“应用专用密码”。
6. 填写显示名称和完整 Gmail 地址，粘贴应用专用密码，然后点击“连接邮箱”。
7. OpenMailX 会使用 `imap.gmail.com:993` 与 `smtp.gmail.com:465` 验证连接，成功后加密保存密码并开始同步。

部分 Google Workspace 管理员会禁用应用专用密码，或启用高级保护策略。此时应使用浏览器授权，或联系管理员启用相应的邮件客户端访问策略。用户创建的应用专用密码只应粘贴到自己的 OpenMailX 实例中。

## 重新授权

当访问令牌无法自动刷新，或管理策略要求重新确认时：

1. 在设置页找到该 Gmail 账户。
2. 点击“重新授权”。
3. 在浏览器中授权同一个 Gmail 地址。
4. 完成后，OpenMailX 恢复连接并重新同步。

授权另一个 Gmail 地址会得到 `OAUTH_ACCOUNT_MISMATCH`，已有账户不会被覆盖。

## 常见问题

**浏览器登录暂不可用**

自行构建出现 `OAUTH_NOT_CONFIGURED` 时，由维护者提供 `gmail.clientId` 或 `OPENMAILX_GMAIL_CLIENT_ID` 后重启 OpenMailX。桌面公共客户端使用 PKCE，不需要客户端密钥；只有明确使用机密客户端时才额外配置 `clientSecret`。正式发行包遇到此错误时应更新或重新安装。桌面版会优先调用系统默认浏览器；只有默认浏览器启动失败时才会尝试兼容 Chromium 的回退窗口。

在飞牛 LAN 页面出现 `OAUTH_CALLBACK_UNAVAILABLE`，表示当前没有可接收 Gmail 授权码的 HTTPS 回调。用户可以在 Gmail 登录方式中改选“应用专用密码”。维护者也可以按 [OAuth 客户端配置](oauth-setup.md) 设置 `callbackUrl`，并确保反向代理把 `/oauth/callback` 转发到 OpenMailX API。

**Google 显示应用未验证或拒绝访问**

应用处于测试模式时，只能使用已加入测试用户的账户。Google Workspace 还可能由管理员限制第三方应用。由项目或组织管理员处理相应策略后再试。

**浏览器完成，但 OpenMailX 提示回调无效**

`OAUTH_STATE_INVALID` 表示授权请求已过期、被取消或已使用。重新点击“使用 Gmail 登录”，并在 10 分钟内完成。

**授权成功，IMAP 或 SMTP 验证失败**

检查 Gmail 是否启用 IMAP，以及 Google Workspace 是否允许邮件客户端访问。错误提示来自本机验证，Google 令牌本身可能已经有效。

**同步返回授权已过期**

刷新令牌被撤销或失效时会出现 `OAUTH_REAUTH_REQUIRED`。点击“重新授权”，不要在 IMAP 表单中填写网页密码。应用专用密码被撤销或账户密码变更时，需要重新生成应用专用密码，再编辑该 IMAP/SMTP 连接并更新密码。
