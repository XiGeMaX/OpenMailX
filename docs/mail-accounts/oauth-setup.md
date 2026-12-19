# OAuth 客户端配置

本文面向部署 OpenMailX 的桌面用户或管理员，说明如何为 Gmail 与 Microsoft 365 / Outlook 提供 OAuth 客户端。终端用户完成教程中的“连接邮箱”步骤前，对应供应商必须显示“已配置”。

OpenMailX 不内置 Gmail 或 Microsoft 的共享客户端凭据。客户端配置来自数据目录中的 `oauth.json`，并可由环境变量覆盖。

## 配置位置与生效时间

配置文件路径为 `<数据目录>/oauth.json`。默认数据目录如下：

- macOS：`~/Library/Application Support/openmailx`
- Linux：`~/.config/openmailx`
- Windows：`%AppData%\openmailx`

如果设置了 `OPENMAILX_DATA_DIR`，使用该目录。配置只在 OpenMailX 服务启动时读取，修改后需要完全退出并重新启动桌面程序或 headless 服务。

推荐限制文件权限。macOS 与 Linux 可执行：

```bash
chmod 600 "<数据目录>/oauth.json"
```

## 配置文件格式

```json
{
  "gmail": {
    "clientId": "your-google-client-id",
    "clientSecret": "your-google-client-secret"
  },
  "microsoft": {
    "clientId": "your-microsoft-application-client-id",
    "clientSecret": "optional-for-public-client",
    "tenant": "common"
  }
}
```

字段说明：

- `gmail.clientId`、`gmail.clientSecret`：Gmail OAuth 客户端。两者都必须填写。
- `microsoft.clientId`：Microsoft Entra 应用注册的应用程序（客户端）ID。必填。
- `microsoft.clientSecret`：仅当应用注册要求机密客户端时填写。移动和桌面公共客户端可不填写。
- `microsoft.tenant`：默认 `common`，允许组织与个人账户；`organizations` 只允许工作或学校账户；`consumers` 只允许个人账户；仅限一个组织时可填写租户域名或租户 ID。取值必须与 Entra 应用的受支持账户类型一致。
- 配置文件接受 `gmail` 与 `microsoft` 两个顶层对象。未知字段会导致启动失败，OAuth 授权端点和令牌端点不能通过该文件改写。

## 环境变量覆盖

环境变量优先级高于 `oauth.json` 中同名字段：

```bash
export OPENMAILX_GMAIL_CLIENT_ID="your-google-client-id"
export OPENMAILX_GMAIL_CLIENT_SECRET="your-google-client-secret"
export OPENMAILX_MICROSOFT_CLIENT_ID="your-microsoft-client-id"
export OPENMAILX_MICROSOFT_CLIENT_SECRET="optional-for-public-client"
export OPENMAILX_MICROSOFT_TENANT="common"
```

不要把这些值写入版本控制或公开日志。空环境变量会回退到文件值。

## 回调和浏览器行为

OpenMailX 只接受回环回调：

```text
http://localhost:<本地 API 端口>/oauth/callback
```

授权 URL 会在系统浏览器中打开。桌面模式下本地 API 使用随机空闲端口，headless 模式通常为 `8787`：

```text
http://localhost:8787/oauth/callback
```

在供应商控制台配置客户端时：

- 若客户端类型允许动态 loopback 端口，注册 `http://localhost/oauth/callback` 对应的回环回调规则。
- 若供应商要求精确回调地址，使用固定端口的 headless 服务，并注册上面的精确地址。
- 回调只进入本机，不经过 OpenMailX 云端。浏览器完成授权后可以关闭回调页，桌面程序会继续轮询结果。

## 准备 Gmail 客户端

1. 在 Google Cloud 控制台创建或选择项目。
2. 配置 OAuth 同意屏幕。测试状态时可把要连接的 Gmail 地址加入测试用户。
3. 创建“桌面应用”或已安装应用类型的 OAuth 客户端，取得客户端 ID 与客户端密钥。
4. 为邮件启用并同意 `https://mail.google.com/`；`openid` 与 `email` 用于身份校验。若要在连接邮箱时选择同步日历或联系人，还需在 Google Cloud 项目中启用 Calendar API 与 People API，并允许只读范围 `calendar.readonly` 与 `contacts.readonly`。OpenMailX 只会请求用户在连接窗口中选中的数据域。
5. 把值写入 `oauth.json` 或环境变量，重启 OpenMailX。
6. 进入“连接邮箱账户 → Gmail”，确认页面不再显示未配置提示。

如果 Gmail 账户属于 Google Workspace，管理员还可能需要允许第三方应用访问或批准相应范围。

## 准备 Microsoft 客户端

1. 在 Microsoft Entra 管理中心注册应用。
2. 根据使用范围选择受支持账户类型：仅组织、仅个人或组织与个人。
3. 为系统浏览器授权添加移动和桌面应用平台，并配置 `http://localhost/oauth/callback` 回环回调；固定端口服务可填写精确地址。
4. 对公共桌面客户端启用公共客户端/系统浏览器流程；不要让应用使用密码授予。
5. 添加委托权限 `IMAP.AccessAsUser.All` 与 `SMTP.Send`。`offline_access`、`openid`、`email`、`profile` 由 OpenMailX 在授权请求中一并请求。若启用日历或联系人同步，请在应用中允许 `Calendars.Read` 与 `Contacts.Read`；OpenMailX 仅在用户勾选对应数据域时请求这些只读权限。
6. 若组织要求管理员同意，先由管理员批准。
7. 把 `clientId` 与租户写入配置。只有应用注册为机密客户端时才增加 `clientSecret`。
8. 重启 OpenMailX，进入“连接邮箱账户 → Microsoft 365 / Outlook”，确认状态为已配置。

OpenMailX 根据登录身份所在地址选择 SMTP 主机：`outlook.com`、`hotmail.com`、`live.com`、`msn.com` 使用 `smtp-mail.outlook.com`，Microsoft 365 自定义域使用 `smtp.office365.com`。IMAP 始终为 `outlook.office365.com:993`。

## 检查配置

重启后：

1. 打开“设置 → 账户与同步 → 连接邮箱”。
2. Gmail 与 Microsoft 365 / Outlook 卡片应显示“已配置”，而不是“需完成 OAuth 配置”。
3. 若显示不可用，检查配置文件 JSON 语法、字段名、空值、数据目录位置和服务日志。

维护者也可在已登录的桌面会话中调用 `GET /api/v1/accounts/oauth/providers`。该端点只返回供应商 ID、显示名称和 `configured` 布尔值，不会返回客户端密钥。

## 安全边界

- 授权流程使用一次性 state、随机 nonce 和 PKCE S256。
- 授权码由 OpenMailX 本地服务交换，浏览器 URL 不包含客户端密钥或 PKCE verifier。
- 访问令牌和刷新令牌使用账户凭据密钥加密后写入 SQLCipher。
- REST、MCP 与审计响应只暴露认证类型和到期时间，不返回 OAuth 令牌。
- 重新授权必须匹配已有账户的供应商与 subject；把另一个邮箱授权到旧账户会被拒绝。
