# OpenMailX 文档

这里提供面向使用者和部署者的操作文档。品牌与标识说明见 [OpenMailX 标识](open-fold.md)。

## 界面规范

- [界面设计规范](ui-design.md)：共享设计令牌、组件尺寸、对齐规则、响应式断点、国际化与 RTL 验收方式。
- [动效设计规范](motion-design.md)：Motion 运行时、时长与缓动令牌、共享滑块、设置页融化展开、无障碍和性能验收。

## 工程规范

- [跨平台功能隔离与兼容标准](cross-platform-isolation.md)：平台配置边界、能力声明、数据与接口兼容、验证矩阵和平台功能评审清单。

## 邮箱接入

- [邮箱接入总览](mail-accounts/README.md)：查看供应商、服务器、认证方式与前置条件。
- [Microsoft OAuth 登录流程](mail-accounts/oauth-login-flow.md)：设备码验证码登录、授权码 + PKCE 自动回调、粘贴授权码、ID Token 验证与安全边界。
- [Microsoft OAuth 客户端与回调配置](mail-accounts/oauth-setup.md)：面向构建者和部署者的 Microsoft Entra 回调、机密或公共客户端与环境配置。
- [Gmail 接入](mail-accounts/gmail.md)：使用 16 位应用专用密码通过 IMAP（默认）或 POP3 与 SMTP 连接个人 Gmail 或 Google Workspace。
- [Microsoft 365 / Outlook 接入](mail-accounts/microsoft-365-outlook.md)：使用设备码验证码登录（Web 默认）、PKCE 自动回调（桌面默认）或粘贴授权码连接工作账户、学校账户与个人 Outlook.com。
- [邮件协议与 OAuth 边界](mail-accounts/mail-protocols.md)：比较 OAuth/XOAUTH2、IMAP、POP3 与 SMTP 的职责、能力和当前实现边界。
- [iCloud Mail 接入](mail-accounts/icloud.md)：使用应用专用密码连接。
- [QQ / Foxmail 接入](mail-accounts/qq-foxmail.md)：开启 IMAP / SMTP 并使用授权码。
- [网易 163 / 126 接入](mail-accounts/netease-163-126.md)：开启客户端服务并生成授权码。
- [Fastmail 接入](mail-accounts/fastmail.md)：使用应用密码连接 IMAP / SMTP。
- [Yahoo Mail 接入](mail-accounts/yahoo.md)：使用应用密码连接 IMAP / SMTP。
- [腾讯企业邮接入](mail-accounts/tencent-exmail.md)：使用客户端专用密码连接企业域名邮箱。
- [通用 IMAP / SMTP](mail-accounts/generic-imap-smtp.md)：接入其他标准邮箱或企业邮箱。
- [附件收集与筛选](mail-accounts/attachment-collection.md)：在“辅助功能”设置中按关键词、来源邮箱与来源渠道收集附件，支持三档 AI 条件生成、筛选规则与已下载搜索，并选择 ZIP 或逐个下载。
- [验证与排障](mail-accounts/verification-troubleshooting.md)：验证 OAuth、IMAP/SMTP、同步、发信、令牌刷新与错误处理。

## 部署与打包

- [飞牛 fnOS 打包与隔离设计](fnos.md)：`platform=all` FPK、统一网关、可选独立 TCP、生命周期、卸载策略与签名约定。

## 文档范围

这些教程以当前仓库中的协议实现、服务器预设和错误合同为准。供应商控制台与账户安全页面可能更新名称或布局；遇到差异时，以当前实现列出的服务器、端口、加密方式和权限范围作为配置依据。
