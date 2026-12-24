# 邮箱接入总览

OpenMailX 用统一入口连接不同类型的邮箱。普通用户只需选择邮箱服务并登录；桌面、网页、NAS 与 fnOS 不会暴露不同的登录方式选择。

## 协议与认证

OpenMailX 当前使用 IMAP 收信和 SMTP 发信，不实现 POP3。认证方式有两种：

- **OAuth 2.0 + XOAUTH2**：Gmail 使用 Authorization Code + PKCE；Microsoft 365 / Outlook 在可接收回调时优先使用 Authorization Code + PKCE，无回调时自动回退设备码验证。授权完成后，后端使用访问令牌登录 IMAP 与 SMTP，并自动刷新令牌。
- **密码或应用专用凭据**：用于支持应用专用密码、授权码或客户端专用密码的服务商，同样通过 IMAP 与 SMTP 连接。

OAuth 是授权协议，XOAUTH2 是认证机制，IMAP 与 SMTP 才是邮件操作协议。完整差异见 [邮件协议与 OAuth 边界](mail-protocols.md)。

## 支持范围

| 邮箱 | 默认认证 | IMAP | SMTP | 主要前置条件 | 指南 |
| --- | --- | --- | --- | --- | --- |
| Gmail / Google Workspace | OAuth 2.0 + XOAUTH2 | `imap.gmail.com:993`，TLS | `smtp.gmail.com:465`，TLS | 构建或部署提供 Google OAuth 客户端；账户允许 IMAP | [Gmail](gmail.md) |
| Microsoft 365 / 工作或学校账户 | OAuth 2.0（PKCE / 设备码回退）+ XOAUTH2 | `outlook.office365.com:993`，TLS | `smtp.office365.com:587`，STARTTLS | Entra 应用与租户策略允许；邮箱允许 IMAP 与 SMTP AUTH | [Microsoft 365 / Outlook](microsoft-365-outlook.md) |
| Outlook.com / Hotmail / Live / MSN | OAuth 2.0（PKCE / 设备码回退）+ XOAUTH2 | `outlook.office365.com:993`，TLS | `smtp-mail.outlook.com:587`，STARTTLS | 构建或部署提供 Microsoft OAuth 客户端 | [Microsoft 365 / Outlook](microsoft-365-outlook.md) |
| iCloud Mail | 应用专用密码 | `imap.mail.me.com:993`，TLS | `smtp.mail.me.com:587`，STARTTLS | Apple 账户启用双重认证并生成应用专用密码 | [iCloud](icloud.md) |
| Fastmail | 应用密码 | `imap.fastmail.com:993`，TLS | `smtp.fastmail.com:465`，TLS | 账户或管理员允许应用密码 | [Fastmail](fastmail.md) |
| QQ / Foxmail | 授权码 | `imap.qq.com:993`，TLS | `smtp.qq.com:465`，TLS | 启用 IMAP / SMTP 并生成授权码 | [QQ / Foxmail](qq-foxmail.md) |
| 网易 163 / 126 | 客户端授权码 | `imap.163.com:993` / `imap.126.com:993`，TLS | `smtp.163.com:465` / `smtp.126.com:465`，TLS | 启用 IMAP / SMTP 并生成客户端授权码 | [网易 163 / 126](netease-163-126.md) |
| 腾讯企业邮 | 客户端专用密码 | `imap.exmail.qq.com:993`，TLS | `smtp.exmail.qq.com:465`，TLS | 管理员允许客户端登录 | [腾讯企业邮](tencent-exmail.md) |
| Yahoo Mail | 应用密码 | `imap.mail.yahoo.com:993`，TLS | `smtp.mail.yahoo.com:465`，TLS | 在 Yahoo 安全设置中生成应用密码 | [Yahoo](yahoo.md) |
| 其他标准邮箱 | IMAP / SMTP 凭据 | 服务商指定 | 服务商指定 | 提供主机、端口、TLS 与凭据 | [通用 IMAP / SMTP](generic-imap-smtp.md) |

界面中的邮箱预设只填写服务器、端口和加密方式，不会代替服务商开启 IMAP、SMTP AUTH 或应用专用凭据。

## 选择登录方式

Gmail、Microsoft 365、Exchange Online、Outlook.com、Hotmail、Live 与 MSN 默认使用 OAuth：

1. 在连接窗口选择对应供应商。
2. 点击登录。
3. 入口可接收回调时，在浏览器完成授权并自动返回；Gmail 无回调时回传授权码，Microsoft 无回调时打开设备验证页并输入一次性 `user_code`。

授权路径由 OpenMailX 根据当前运行入口自动选择。Microsoft 在桌面或可访问回调的部署中使用 PKCE；没有回调时回退设备码。普通用户不需要选择模式。使用 Microsoft 邮件主机或密码连接仍会被服务端拒绝，必须完成 OAuth 授权。

在通用 IMAP 表单输入邮箱地址后，可以使用“自动检测服务器”。OpenMailX 会依次查询内置服务商目录、公开 MX 记录、服务商 autoconfig、Thunderbird 服务商数据库，最后才使用常见主机名推测；检测过程不会发送密码。只使用公开 HTTPS 地址，并拒绝私有、回环和链路本地目标。

Gmail 应用专用密码属于 Gmail 登录中的显式兼容回退，只有账户或组织策略明确要求时才使用。不要把 Google 网页密码、Microsoft 网页密码或其他服务商的网页登录密码直接填入通用 IMAP / SMTP 表单。

Gmail 应用专用密码属于“高级”中的显式回退，只有账户或组织策略明确要求时才使用。不要把 Google 网页密码、Microsoft 网页密码或其他服务商的网页登录密码直接填入通用 IMAP / SMTP 表单。

其他服务商可在支持应用专用密码或客户端授权码时使用 IMAP / SMTP：

- 使用只供邮件客户端使用的独立凭据；
- 先开启服务商要求的 IMAP 与 SMTP 服务；
- 确认管理员策略允许传统邮件协议；
- 网络需要代理时选择 SOCKS5 或 HTTP CONNECT。

## 共同行为

- 邮箱连接和 OAuth 网络请求都要求 TLS 1.2 或更高版本，并验证系统信任的证书。
- OAuth 成功后仍要分别验证 IMAP 与 SMTP；两项都成功才保存新账户。
- 存在可用回调时，Gmail 与 Microsoft 都使用 PKCE 授权码流程；Gmail 无回调时回传授权码，Microsoft 无回调时自动回退设备码。
- 首次同步导入最近 30 天、最多 300 封邮件，后续按 UID 增量同步。
- 服务器宣告 IMAP IDLE 时接收实时更新；否则使用周期同步。
- 移动邮件要求服务器支持 IMAP `MOVE`，OpenMailX 不自动以复制后删除代替。
- SMTP `DATA` 阶段结果不确定时标为 `unknown`，不会无条件重试发送。
- 断开账户只移除本机凭据并停止同步与发信，不删除服务商上的邮件。

## 相关文档

- [OAuth 登录流程](oauth-login-flow.md)：Gmail 与 Microsoft 的 PKCE 回调、授权码回传、设备码回退、轮询与安全边界。
- [OAuth 客户端与回调配置](oauth-setup.md)：面向构建者和部署者的 Gmail 与 Microsoft 客户端、回调、环境配置及运行时选择。
- [附件收集与筛选](attachment-collection.md)：按文件名与来源渠道从本地已同步邮件中收集附件并下载 ZIP。
- [验证与排障](verification-troubleshooting.md)：连接、同步、发信、刷新与错误定位。
- [邮件协议与 OAuth 边界](mail-protocols.md)：OAuth、XOAUTH2、IMAP、SMTP 与 POP3 的职责和限制。
