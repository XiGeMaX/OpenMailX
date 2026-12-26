# Gmail 接入

本文说明如何把个人 Gmail 或 Google Workspace 邮箱连接到 OpenMailX。连接窗口默认使用 **应用专用密码**（16 位）通过 IMAP / SMTP 连接；也可以改用 Google 账号 OAuth 2.0 + PKCE。登录入口、授权能力与错误提示在所有运行环境中保持一致；桌面、网页、NAS 与 fnOS 用户不需要选择回调方式或授权模式。

## 开始之前

确认以下条件：

- 要连接的 Gmail 或 Google Workspace 账户允许使用 IMAP。
- Google 账户已开启两步验证；应用专用密码只能在两步验证开启后生成。
- Google Workspace 管理员没有禁用应用专用密码。管理员禁用时，请改用 Google 账号授权或联系管理员。
- OpenMailX 在连接完成前保持运行。

可在 Gmail 网页设置的“转发和 POP/IMAP”中确认 IMAP 已启用。该页面也列出 POP 设置，但连接 OpenMailX 只需要启用 IMAP。

## 使用应用专用密码连接 Gmail（默认）

1. 打开 OpenMailX 的“设置 → 账户与同步”。
2. 点击“连接邮箱”，选择 **Gmail**。
3. 在“连接 Gmail 应用专用密码”面板中，点击“打开应用专用密码”，按 Google 提示生成 16 位密码。
4. 填写显示名称与完整 Gmail 地址，粘贴 16 位应用专用密码。粘贴内容中的空格会自动移除。
5. 点击“验证并连接邮箱”。OpenMailX 会用应用专用密码分别验证 IMAP（`imap.gmail.com:993`，TLS）与 SMTP（`smtp.gmail.com:465`，TLS）。
6. 两项验证都成功后，账户出现并开始首次同步。

OpenMailX 不会保存 Google 网页密码；应用专用密码只以加密凭据保存在本机。

## 改用 Google 账号 OAuth 登录

在 Gmail 应用专用密码面板中点击“改用 Google 浏览器授权”即可切换到 OAuth：

1. 点击“使用 Gmail 登录”。
2. 在打开的浏览器页面中选择账户，并按提示允许登录、邮件访问及已选的数据范围。
3. 完成当前等待面板显示的步骤：
   - 浏览器能返回 OpenMailX 时，授权结果会自动完成后续处理。
   - 如果浏览器提示本地回调地址无法访问，复制地址栏中的完整 URL，粘贴回 OpenMailX 后点击“使用授权码继续”。OpenMailX 会核对 flow，并由后端交换授权码。
   - 如果浏览器没有自动打开，使用等待面板中的“打开授权页”或“备用授权链接”。
4. 保持等待面板打开。OpenMailX 会验证实际登录身份，再用 XOAUTH2 分别验证 IMAP 与 SMTP。
5. 两项协议验证都成功后，账户出现并开始首次同步。

复制给 OpenMailX 的回调 URL 只属于当前授权请求。不要把它粘贴到其他网站、聊天工具或无关应用。

## 预期结果

应用专用密码连接成功后，设置页会显示：

- 收信为 `imap.gmail.com:993`，使用 TLS；发信为 `smtp.gmail.com:465`，使用 TLS；
- 认证方式为应用专用密码（保存在本机加密凭据中）。

OAuth 连接成功后，设置页会显示：

- 来源为 `Gmail · OAuth 2.0`；
- IMAP 为 `imap.gmail.com:993`，使用 TLS；
- SMTP 为 `smtp.gmail.com:465`，使用 TLS；
- 认证方式为 OAuth 与 XOAUTH2；
- 状态从“正在同步”变为“已同步”。

首次同步导入最近 30 天内的邮件。请按 [验证与排障](verification-troubleshooting.md) 完成同步和发信检查。

## 重新授权

OAuth 访问令牌无法刷新、刷新令牌被撤销或管理员要求再次确认时，OpenMailX 会把账户标记为需要重新授权。

1. 在设置页找到对应 Gmail 账户。
2. 点击“重新授权”。
3. 在浏览器中登录原来的 Gmail 地址并同意所需权限。
4. 完成后，OpenMailX 更新加密令牌并恢复同步。

重新授权必须返回同一供应商和同一邮箱身份。选择另一个 Google 账户会得到 `OAUTH_ACCOUNT_MISMATCH`，原账户不会被覆盖。

应用专用密码不会过期，但重新生成后旧密码立即失效：在设置页编辑该 Gmail 连接，填写新的 16 位应用专用密码并保存即可。

## 常见问题

**应用专用密码被拒绝**

确认账户已开启两步验证、IMAP 已启用，并且粘贴的是 Google 生成的 16 位应用专用密码而不是网页密码。Google Workspace 管理员可能禁用应用专用密码；这类账户请改用 Google 账号授权或联系管理员。

**页面显示浏览器登录不可用**

`OAUTH_NOT_CONFIGURED` 表示当前构建或部署没有提供 Gmail OAuth 客户端。这不影响应用专用密码连接；如需使用 OAuth，请检查 `gmail.clientId` 或 `OPENMAILX_GMAIL_CLIENT_ID`。桌面公共客户端使用 PKCE；只有部署者明确采用机密客户端时才需要客户端 Secret。

**浏览器完成后停在无法连接本地地址的页面**

等待面板会要求粘贴完整回调 URL。复制整个地址栏内容回到 OpenMailX，由当前 flow 的后端使用 PKCE verifier 兑换授权码。无需开放入站端口，也不要手工修改地址或 `state`。

**Google 显示应用未验证、拒绝访问或管理员未批准**

Google OAuth 应用处于测试状态时，只允许加入测试用户的账户。Google Workspace 还可以限制第三方应用和邮件客户端范围；需由应用维护者或组织管理员解除相应策略后再重试。

**提示授权请求无效**

`OAUTH_STATE_INVALID` 表示授权请求已过期、被取消、已使用，或回调中的 `state` 不属于当前 flow。关闭提示后从头开始，并在 10 分钟内完成浏览器操作。

**授权成功，但 IMAP 或 SMTP 验证失败**

令牌有效不代表邮箱允许相应协议。检查 Gmail 的 IMAP 开关和 Google Workspace 的邮件客户端策略后重新授权。不要改用网页密码绕过组织策略。

**同步提示需要重新授权**

`OAUTH_REAUTH_REQUIRED` 表示刷新令牌已撤销或失效。点击“重新授权”。若采用应用专用密码，则生成新密码后编辑连接并替换加密凭据。
