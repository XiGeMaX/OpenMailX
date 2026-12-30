# Gmail 接入

OpenMailX 使用 **16 位 Google 应用专用密码**连接个人 Gmail 与 Google Workspace 邮箱，收信可选 **IMAP（默认）** 或 **POP3**，发信使用 SMTP。Gmail 不使用 OAuth；浏览器 OAuth 仅用于 Microsoft 邮箱。

## 开始之前

- Google 账户已开启两步验证。
- 按所选收信协议，在 Gmail 中启用 IMAP 或 POP。
- Google Workspace 管理员没有禁用应用专用密码。
- 浏览器中可访问 Google 账号的安全设置。

## 连接步骤

1. 打开 OpenMailX 的“设置 → 账户与同步”。
2. 点击“连接邮箱”，选择 **Gmail**。
3. 在 Google 账号 → 安全性中开启两步验证；如尚未开启，请先完成这一步。
4. 点击“打开 IMAP/POP 设置”，在 Gmail「设置 → 转发和 POP/IMAP」中启用 IMAP；如果使用 POP3 收信，则改为启用 POP。
5. 点击“打开应用专用密码”，按 Google 提示生成 16 位应用专用密码。
6. 填写显示名称与完整 Gmail 地址，选择收信协议（默认 IMAP），粘贴应用专用密码。输入中的空格会自动移除。
7. 点击“验证并连接邮箱”。OpenMailX 会使用该密码验证：
   - IMAP：`imap.gmail.com:993`，TLS（默认）
   - POP3：`pop.gmail.com:995`，TLS
   - SMTP：`smtp.gmail.com:465`，TLS
8. 收信协议与 SMTP 验证都成功后，账户创建并开始同步。

OpenMailX 不保存 Google 网页密码。应用专用密码只写入本机加密凭据库，不会出现在 API 响应、MCP 或页面存储中。

## 更新密码

应用专用密码重新生成后，旧密码立即失效：

1. 在设置页编辑该 Gmail 连接。
2. 输入新的 16 位应用专用密码。
3. 保存后 OpenMailX 会重新验证当前收信协议（IMAP 或 POP3）与 SMTP，再替换加密凭据。

## 常见问题

**应用专用密码被拒绝**

确认账户已开启两步验证、IMAP 或 POP 状态与所选收信协议一致，并粘贴 Google 生成的 16 位应用专用密码而不是网页密码。若 Google Workspace 管理员禁用了应用专用密码，需要管理员调整策略。

**没有应用专用密码入口**

应用专用密码依赖两步验证。请先为 Google 账户启用两步验证，再回到 Google 账号安全设置生成密码。

**IMAP、POP3 或 SMTP 验证失败**

确认 Gmail 设置中允许 IMAP 或 POP，且网络可以访问 `imap.gmail.com:993`、`pop.gmail.com:995` 与 `smtp.gmail.com:465`。保存时会先验证所选的收信协议与 SMTP，不会在失败时覆盖旧凭据。
