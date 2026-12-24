# 邮件协议与 OAuth 边界

本文说明 OpenMailX 中 OAuth、XOAUTH2、IMAP、SMTP 与 POP3 各自承担的职责。连接 Gmail、Microsoft 365 或其他邮箱时，这几个概念不属于同一层：OAuth 决定客户端能否代表用户取得访问权限，XOAUTH2 用访问令牌完成 SMTP 或 IMAP 认证，而具体邮件能力由邮件协议决定。

## 职责划分

| 层次 | 作用 | OpenMailX 中的使用方式 |
| --- | --- | --- |
| OAuth 2.0 | 用户授权、令牌签发与刷新 | Gmail 与 Microsoft 通过浏览器授权或设备码验证，取得短时访问令牌与加密保存的刷新令牌 |
| XOAUTH2 | 使用 OAuth 访问令牌认证传统邮件协议 | 作为 SASL 认证机制登录 IMAP 与 SMTP |
| IMAP | 读取邮箱、文件夹和状态 | 收信、增量同步、文件夹浏览、标记写回、移动邮件与 IDLE 更新 |
| SMTP | 提交待发送邮件 | 发信、认证、MAIL/RCPT/DATA 交付与服务器“已发送”副本处理 |
| POP3 | 从单个邮箱下载邮件 | OpenMailX 当前没有 POP3 客户端，也不创建 POP3 连接 |

OAuth 不替代 IMAP 或 SMTP。以 Gmail 或 Microsoft 365 为例，OAuth 流程先完成授权并证明登录身份，随后 OpenMailX 使用同一个访问令牌，通过 XOAUTH2 分别登录 IMAP 收信服务器和 SMTP 发信服务器。令牌失效时只刷新 OAuth 令牌，不改变邮件连接使用的协议。

## 当前连接路径

OpenMailX 当前有两条邮箱认证路径：

1. **OAuth + XOAUTH2**
   - Gmail 与 Microsoft 365 / Outlook 默认使用这条路径。
   - Gmail 与 Microsoft 优先使用可用的 PKCE 回调；Gmail 无回调时回传授权码，Microsoft 无回调时自动回退设备码。
   - 后端验证 IMAP 与 SMTP 的 XOAUTH2 登录后，才保存账户。
   - 访问令牌在到期前刷新；供应商返回新刷新令牌时替换旧值，未返回时保留原刷新令牌并继续加密保存。
2. **密码或应用专用凭据 + IMAP / SMTP**
   - 用于支持应用专用密码、授权码或客户端专用密码的服务商。
   - OpenMailX 不保存用户的网页登录密码作为 Gmail 或 Microsoft 的默认方案。
   - Gmail 应用专用密码仅作为“高级”中的显式兼容回退，不会因为运行在 NAS、fnOS 或局域网环境而自动启用。

## IMAP

IMAP 是 OpenMailX 的收信和工作区同步协议。它把邮箱表示为服务端上的文件夹集合，并为邮件保存 UID、标志与文件夹关系。OpenMailX 依赖这些语义提供：

- 收件箱及各文件夹的增量同步；
- 已读、已标星等标志写回；
- 服务器支持 `MOVE` 时移动邮件；
- 服务器宣告 IDLE 时接收新邮件更新；
- 与网页邮箱和其他客户端共享同一份服务器状态。

首次同步只导入最近 30 天、最多 300 封邮件。后续同步使用 UID 与服务端状态增量更新。服务器不支持某个写回能力时，OpenMailX 不应用有损的替代操作。

## SMTP

SMTP 只负责提交待发送邮件。OAuth 账户通过 XOAUTH2 登录 SMTP；普通 IMAP 账户使用其配置的 SMTP 用户名与密码或应用专用凭据。

成功提交取决于 SMTP 服务器允许认证、发件身份和账户发信权限。IMAP 可以登录而 SMTP AUTH 被组织禁用，反之亦然。连接验证因此分别检查 IMAP 与 SMTP，两项都成功才保存新的 OAuth 账户。

SMTP `DATA` 阶段可能返回结果不确定：服务器可能已经接收邮件，但连接在最终响应前中断。OpenMailX 会把对应发送记录标为 `unknown` 并要求人工核对，而不会自动重发，避免产生重复邮件。

## POP3

POP3 是另一套邮件访问协议，通常围绕单个收件箱下载邮件，并可通过 `UIDL` 等命令识别已下载消息。它不提供 IMAP 式的文件夹层级与服务器端消息状态模型；常见 POP3 部署也不具备文件夹同步、服务器端移动、标志写回和 IDLE 能力。部分扩展命令可以增加能力，但不能替代 IMAP 的通用工作区语义。

OpenMailX 当前不实现 POP3，因此不会：

- 建立 POP3 连接或下载 POP3 收件箱；
- 为 POP3 申请独立授权；
- 把 IMAP 文件夹映射成 POP3 下载结果；
- 在 IMAP 连接失败时自动改用 POP3。

Microsoft 的当前 OAuth scope 明确面向 IMAP 与 SMTP：`IMAP.AccessAsUser.All` 和 `SMTP.Send`。Gmail 使用的 `https://mail.google.com/` 是 Google 的邮件客户端授权范围，不区分具体邮件协议；OpenMailX 的 Gmail 实现只使用该授权访问其 IMAP 与 SMTP 服务，不包含 POP3 客户端路径。

## 认证与授权不可混用

以下组合不属于可互换的配置：

- OAuth 访问令牌不能填入普通密码框。令牌必须通过 XOAUTH2 SASL 交换完成协议认证。
- 应用专用密码不能代替 OAuth 访问令牌；
- IMAP 成功不证明 SMTP 已获授权；
- OAuth 授权成功不证明邮箱已开启 IMAP 或 SMTP AUTH；
- 邮箱网页可以登录，不代表服务商仍允许传统邮件协议或当前凭据。

OpenMailX 始终要求 TLS 1.2 或更高版本，不接受明文认证。SMTP 可使用隐式 TLS 或 STARTTLS；IMAP 可使用隐式 TLS 或 STARTTLS。邮箱协议、加密方式和认证方式是三个独立维度。

## 选择路径

| 服务商与账户状态 | 默认路径 | 说明 |
| --- | --- | --- |
| Gmail / Google Workspace | OAuth + IMAP/SMTP XOAUTH2 | 浏览器授权；无入站回调时自动使用 PKCE 授权码回传 |
| Microsoft 365 / Outlook | OAuth + IMAP/SMTP XOAUTH2 | 有回调时使用 PKCE；无回调时自动回退设备码 |
| 支持应用专用密码的其他服务商 | IMAP / SMTP | 使用服务商提供的独立凭据 |
| 只允许网页访问的服务商 | 当前不支持 | OpenMailX 不通过网页自动化代替邮件协议 |

## 安全结果

OAuth 授权成功后，OpenMailX 会校验令牌身份、非空访问能力、签发者、受众、时效与 nonce，再用访问令牌实际验证 IMAP 与 SMTP。验证通过后才创建或更新账户，并把访问令牌、刷新令牌和到期时间加密保存。

IMAP、SMTP 与 OAuth 网络请求都使用系统信任的 TLS 证书。部署者不能通过关闭证书校验或伪造浏览器身份来绕过供应商安全策略。
