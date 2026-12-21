# 主流邮箱接入总览

OpenMailX 有两条邮箱接入路径：

- **OAuth 2.0**：用于 Gmail 与 Microsoft 365 / Outlook。授权由系统浏览器完成，应用使用 XOAUTH2 登录 IMAP 与 SMTP，并自动刷新访问令牌。
- **IMAP / SMTP**：用于支持标准协议和应用专用密码的邮箱。OpenMailX 会先验证 IMAP 登录与 SMTP 认证，再写入账户。

正式桌面发行包已内置 OpenMailX 的 Gmail 与 Microsoft 公共 OAuth 客户端 ID。桌面公共客户端使用 PKCE，不需要客户端 Secret；自行部署使用机密客户端时，才需要额外配置可选的 `clientSecret`。

## 支持列表

| 邮箱 | 接入方式 | IMAP | SMTP | 主要前置条件 | 教程 |
| --- | --- | --- | --- | --- | --- |
| Gmail / Google Workspace | OAuth 2.0 | `imap.gmail.com:993`，TLS | `smtp.gmail.com:465`，TLS | 部署者配置 Google OAuth 客户端；邮箱允许 IMAP | [Gmail](gmail.md) |
| Microsoft 365 / 工作或学校账户 | OAuth 2.0 | `outlook.office365.com:993`，TLS | `smtp.office365.com:587`，STARTTLS | Entra 应用、租户策略、邮箱允许 IMAP 与 SMTP AUTH | [Microsoft 365 / Outlook](microsoft-365-outlook.md) |
| Outlook.com / Hotmail / Live / MSN | OAuth 2.0 | `outlook.office365.com:993`，TLS | `smtp-mail.outlook.com:587`，STARTTLS | 部署者配置 Microsoft OAuth 客户端 | [Microsoft 365 / Outlook](microsoft-365-outlook.md) |
| iCloud Mail | 应用专用密码 | `imap.mail.me.com:993`，TLS | `smtp.mail.me.com:587`，STARTTLS | Apple 账户启用双重认证并生成应用专用密码 | [iCloud](icloud.md) |
| Fastmail | 应用密码 | `imap.fastmail.com:993`，TLS | `smtp.fastmail.com:465`，TLS | 账户或管理员允许应用密码 | [Fastmail](fastmail.md) |
| QQ / Foxmail | 授权码 | `imap.qq.com:993`，TLS | `smtp.qq.com:465`，TLS | QQ 邮箱开启 IMAP / SMTP 服务并生成授权码 | [QQ / Foxmail](qq-foxmail.md) |
| 网易 163 | 授权码 | `imap.163.com:993`，TLS | `smtp.163.com:465`，TLS | 开启 IMAP / SMTP 服务并生成客户端授权码 | [网易 163 / 126](netease-163-126.md) |
| 网易 126 | 授权码 | `imap.126.com:993`，TLS | `smtp.126.com:465`，TLS | 开启 IMAP / SMTP 服务并生成客户端授权码 | [网易 163 / 126](netease-163-126.md) |
| 腾讯企业邮 | 客户端专用密码 | `imap.exmail.qq.com:993`，TLS | `smtp.exmail.qq.com:465`，TLS | 管理员允许客户端登录并已启用安全登录 | [腾讯企业邮](tencent-exmail.md) |
| Yahoo Mail | 应用密码 | `imap.mail.yahoo.com:993`，TLS | `smtp.mail.yahoo.com:465`，TLS | 在 Yahoo 账户安全设置中生成应用密码 | [Yahoo](yahoo.md) |
| 其他标准邮箱 | IMAP / SMTP | 以服务商为准 | 以服务商为准 | 提供主机、端口、加密方式与凭据 | [通用 IMAP / SMTP](generic-imap-smtp.md) |

界面中的预设只填写服务器、端口和加密方式。预设不会代替服务商设置，也不会自动生成密码或应用专用码。

## 选择 OAuth 还是应用专用密码

必须使用 OAuth：

- Gmail 和 Google Workspace 应选择 Gmail OAuth。
- Microsoft 365、Exchange Online、Outlook.com、Hotmail、Live 和 MSN 应选择 Microsoft OAuth。
- 不要尝试把网页密码填入通用 IMAP / SMTP 表单。

可使用应用专用密码或授权码：

- iCloud、Fastmail、QQ / Foxmail、163、126、腾讯企业邮和 Yahoo。
- 即使服务商仍允许普通密码，也建议生成只供邮件客户端使用的独立凭据。

## 共同限制

- 本应用只信任系统证书库中的 TLS 证书，最低 TLS 1.2。自签名邮件服务器证书需要先被操作系统信任。
- 首次同步只导入最近 30 天，最多 300 封；后续按 UID 增量同步。
- 服务器支持 IMAP IDLE 时会保持收件箱监听并实时触发增量同步；不支持时约 45 秒轮询回退，常规同步仍按 3 分钟节奏运行。
- 服务器不支持 IMAP MOVE 时，应用不会通过“复制后删除”自动模拟移动，以避免误删邮件。
- 断开账户只会清除本机凭据并停止同步与发信，不会删除服务商上的邮件。

连接完成后，继续阅读 [验证与排障](verification-troubleshooting.md)。
