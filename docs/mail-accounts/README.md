# 邮箱接入总览

OpenMailX 用统一入口连接不同类型的邮箱。普通用户只需选择邮箱服务并登录；桌面、网页、NAS 与 fnOS 不会暴露不同的登录方式选择。

## 协议与认证

OpenMailX 支持 IMAP 或 POP3 收信、SMTP 发信。认证方式有两种：

- **应用专用密码 / 授权码**：Gmail 默认使用 16 位应用专用密码，QQ、网易、腾讯企业邮、iCloud、Fastmail、Yahoo 等服务商使用授权码、客户端专用密码或应用密码；收信可选 IMAP（默认）或 POP3，发信使用 SMTP。
- **Microsoft OAuth 2.0 + XOAUTH2**：Microsoft 365 / Outlook 在 Web 端默认使用设备授权码（验证码登录）：显示并自动复制一次性验证码，打开微软授权页输入验证码完成授权；桌面端默认使用 Authorization Code + PKCE 浏览器跳转回调；所有入口都可手动切换“粘贴授权码”（复制授权链接，登录后回传地址栏网址或授权码）。授权完成后，后端使用访问令牌登录 IMAP 与 SMTP，并自动刷新令牌。

OAuth 是授权协议，XOAUTH2 是认证机制，IMAP、POP3 与 SMTP 才是邮件操作协议。完整差异见 [邮件协议与 OAuth 边界](mail-protocols.md)。

## 支持范围

| 邮箱 | 默认认证 | 收信服务器 | SMTP | 主要前置条件 | 指南 |
| --- | --- | --- | --- | --- | --- |
| Gmail / Google Workspace | 16 位应用专用密码 | `imap.gmail.com:993`，TLS（默认）或 `pop.gmail.com:995`，TLS | `smtp.gmail.com:465`，TLS | 账户开启两步验证并生成应用专用密码；允许 IMAP 或 POP | [Gmail](gmail.md) |
| Microsoft 365 / 工作或学校账户 | OAuth 2.0（Web 默认设备码验证码登录；桌面默认授权码 + PKCE 回调；可粘贴授权码）+ XOAUTH2 | `outlook.office365.com:993`，TLS | `smtp.office365.com:587`，STARTTLS | Entra 应用与租户策略允许；邮箱允许 IMAP 与 SMTP AUTH | [Microsoft 365 / Outlook](microsoft-365-outlook.md) |
| Outlook.com / Hotmail / Live / MSN | OAuth 2.0（Web 默认设备码验证码登录；桌面默认授权码 + PKCE 回调；可粘贴授权码）+ XOAUTH2 | `outlook.office365.com:993`，TLS | `smtp-mail.outlook.com:587`，STARTTLS | 构建或部署提供 Microsoft OAuth 客户端 | [Microsoft 365 / Outlook](microsoft-365-outlook.md) |
| iCloud Mail | 应用专用密码 | `imap.mail.me.com:993`，TLS | `smtp.mail.me.com:587`，STARTTLS | Apple 账户启用双重认证并生成应用专用密码 | [iCloud](icloud.md) |
| Fastmail | 应用密码 | `imap.fastmail.com:993`，TLS | `smtp.fastmail.com:465`，TLS | 账户或管理员允许应用密码 | [Fastmail](fastmail.md) |
| QQ / Foxmail | 授权码 | `imap.qq.com:993`，TLS | `smtp.qq.com:465`，TLS | 启用 IMAP / SMTP 并生成授权码 | [QQ / Foxmail](qq-foxmail.md) |
| 网易 163 / 126 | 客户端授权码 | `imap.163.com:993` / `imap.126.com:993`，TLS | `smtp.163.com:465` / `smtp.126.com:465`，TLS | 启用 IMAP / SMTP 并生成客户端授权码 | [网易 163 / 126](netease-163-126.md) |
| 腾讯企业邮 | 客户端专用密码 | `imap.exmail.qq.com:993`，TLS | `smtp.exmail.qq.com:465`，TLS | 管理员允许客户端登录 | [腾讯企业邮](tencent-exmail.md) |
| Yahoo Mail | 应用密码 | `imap.mail.yahoo.com:993`，TLS | `smtp.mail.yahoo.com:465`，TLS | 在 Yahoo 安全设置中生成应用密码 | [Yahoo](yahoo.md) |
| 其他标准邮箱 | IMAP / SMTP 凭据 | 服务商指定 | 服务商指定 | 提供主机、端口、TLS 与凭据 | [通用 IMAP / SMTP](generic-imap-smtp.md) |

界面中的邮箱预设只填写服务器、端口和加密方式，不会代替服务商开启 IMAP、SMTP AUTH 或应用专用凭据。

## 选择登录方式

- **Gmail / Google Workspace**：连接窗口显示应用专用密码面板，收信可选 IMAP（默认）或 POP3，填写 Google 生成的 16 位应用专用密码即可通过 IMAP 或 POP3 / SMTP 连接。
- **Microsoft 365 / Exchange Online / Outlook.com / Hotmail / Live / MSN**：只支持 OAuth。Web 端默认“验证码登录”（设备授权码）：界面显示一次性验证码并自动复制，打开微软授权页输入验证码并同意后，OpenMailX 立即同步邮件。桌面端默认“浏览器跳转”（授权码 + PKCE 回环回调）。任意入口都可在连接窗口的“登录方式”里切换为“粘贴授权码”：复制授权链接，在浏览器登录后把地址栏网址或授权码粘回等待面板。
- **其他服务商**：在连接窗口选择 IMAP / SMTP，填写应用专用密码或客户端授权码；收信协议可在 IMAP 与 POP3 之间切换。

授权路径由 OpenMailX 根据当前运行入口自动选择默认值（Web 验证码登录，桌面浏览器跳转），需要时可在连接窗口手动切换。使用 Microsoft 邮件主机或密码连接会被服务端拒绝，必须完成 OAuth 授权。

在通用 IMAP 表单输入邮箱地址后，可以使用“自动检测服务器”。OpenMailX 会依次查询内置服务商目录、公开 MX 记录、服务商 autoconfig、Thunderbird 服务商数据库，最后才使用常见主机名推测；检测过程不会发送密码。只使用公开 HTTPS 地址，并拒绝私有、回环和链路本地目标。

不要把 Google 网页密码、Microsoft 网页密码或其他服务商的网页登录密码直接填入连接表单；请使用只供邮件客户端使用的应用专用密码或授权码。

其他服务商可在支持应用专用密码或客户端授权码时使用 IMAP / POP3 + SMTP：

- 使用只供邮件客户端使用的独立凭据；
- 先开启服务商要求的 IMAP / POP3 与 SMTP 服务；
- 确认管理员策略允许传统邮件协议；
- 网络需要代理时选择 SOCKS5 或 HTTP CONNECT。

## 共同行为

- 邮箱连接和 OAuth 网络请求都要求 TLS 1.2 或更高版本，并验证系统信任的证书。
- 连接验证成功后才会保存账户；OAuth 账户还会分别验证 IMAP 与 SMTP 的 XOAUTH2 登录。
- Microsoft 在 Web 端默认使用设备授权码（验证码登录），桌面端默认使用 PKCE 回调；两种方式都可手动切换为粘贴授权码：由用户在等待面板粘贴浏览器地址栏中的回调地址或授权码。
- 首次同步导入最近 30 天内的邮件，后续按 UID 增量同步；POP3 按 UIDL 增量下载收件箱，已读、移动等状态只保存在本地。
- 服务器宣告 IMAP IDLE 时接收实时更新；否则使用周期同步（POP3 始终使用周期同步）。
- 移动邮件要求服务器支持 IMAP `MOVE`，OpenMailX 不自动以复制后删除代替；POP3 账户不提供远端移动。
- SMTP `DATA` 阶段结果不确定时标为 `unknown`，不会无条件重试发送。
- 断开账户只移除本机凭据并停止同步与发信，不删除服务商上的邮件。

## 相关文档

- [Microsoft OAuth 登录流程](oauth-login-flow.md)：设备码验证码登录、PKCE 回调、粘贴授权码、ID Token 验证与安全边界。
- [Microsoft OAuth 客户端与回调配置](oauth-setup.md)：面向构建者和部署者的 Microsoft Entra 客户端、回调与环境配置。
- [附件收集与筛选](attachment-collection.md)：按关键词、来源邮箱与来源渠道从本地已同步邮件中收集附件，选择 ZIP 或逐个下载，支持筛选规则与已下载搜索。
- [验证与排障](verification-troubleshooting.md)：连接、同步、发信、刷新与错误定位。
- [邮件协议与 OAuth 边界](mail-protocols.md)：OAuth、XOAUTH2、IMAP、SMTP 与 POP3 的职责和限制。
