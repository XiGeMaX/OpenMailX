# Microsoft 365 / Outlook 接入

本文说明如何通过 OAuth 2.0 连接 Microsoft 365、Exchange Online、Outlook.com、Hotmail、Live 或 MSN 邮箱。OpenMailX 使用 IMAP 收信、SMTP 发信，并通过 XOAUTH2 使用 OAuth 访问令牌认证。

## 开始之前

确认以下条件：

- Microsoft 账户、租户和组织策略允许邮件客户端访问。
- Microsoft 365 / Exchange Online 邮箱允许 IMAP，并按需要允许 SMTP AUTH。
- 组织账户已完成必要的管理员同意。
- OpenMailX 在授权完成前保持运行。
- 浏览器使用你平时登录 Microsoft 的账户，并允许访问 Microsoft 登录页面。

管理员通常需要在 Exchange 管理中心为账户启用 IMAP，并在需要时启用 SMTP AUTH。不要通过关闭 TLS 或启用基本认证绕过组织策略。

## 连接 Microsoft 邮箱

1. 打开 OpenMailX 的“设置 → 账户与同步”。
2. 点击“连接邮箱”，选择 **Microsoft 365 / Outlook**。
3. 点击“使用 Microsoft 365 / Outlook 登录”。保持默认的自动流程，不需要选择授权模式。
4. 按 OpenMailX 根据当前环境自动打开的流程完成登录：
   - 等待回调时，在浏览器中登录并同意所需权限，完成后 OpenMailX 自动继续。
   - 显示一次性 `user_code` 时，把该代码输入打开的 Microsoft 验证页。等待面板保持打开，后端会按供应商要求轮询结果。
5. 按页面提示允许登录、离线访问、IMAP 与 SMTP 所需权限。
6. Microsoft 返回令牌后，OpenMailX 核对实际登录身份，并使用 XOAUTH2 验证 IMAP 与 SMTP。
7. 两项协议验证都成功后，账户出现并开始首次同步。

设备码流程中不要关闭等待面板。`authorization_pending` 和临时不可用表示仍可继续等待；`slow_down` 会自动增加后续轮询间隔，不需要用户重试。

“高级”中保留强制 PKCE 与强制设备码入口，仅供排障或受控客户端使用。普通连接不需要更改默认设置。若强制 PKCE 时当前环境没有自动回调，复制浏览器地址栏中的完整 URL 或其中 `code` 参数到等待面板；后端使用当前 flow 的 PKCE verifier 与身份 nonce 兑换令牌。

## 服务器选择

OpenMailX 根据登录身份选择服务器：

| 账户类型 | IMAP | SMTP |
| --- | --- | --- |
| Microsoft 365 / Exchange Online 自定义域 | `outlook.office365.com:993`，TLS | `smtp.office365.com:587`，STARTTLS |
| Outlook.com / Hotmail / Live / MSN | `outlook.office365.com:993`，TLS | `smtp-mail.outlook.com:587`，STARTTLS |

最终邮箱身份以 Microsoft 返回并验证的令牌为准。界面填入的显示名称不会改变供应商身份。

## 预期结果

连接成功后，设置页会显示：

- 来源为 `Microsoft 365 / Outlook · OAuth 2.0`；
- 自动选择的 IMAP 与 SMTP 主机；
- OAuth 与 XOAUTH2 认证状态；
- 首次同步状态及最近同步时间。

请按 [验证与排障](verification-troubleshooting.md) 完成同步和发信检查。

## 组织策略

OAuth 成功但协议验证失败时，由管理员检查：

- 邮箱的 IMAP 客户端访问是否启用；
- 邮箱和租户是否允许 SMTP AUTH；
- 条件访问、身份保护或应用保护策略是否阻止邮件客户端；
- Entra 应用的委托权限是否已获管理员同意；
- 应用的受支持账户类型和租户配置是否覆盖当前账户。

应用租户可通过 `microsoft.tenant` 指定 `common`、`organizations`、`consumers`、租户域名或租户 ID，但必须与 Entra 应用允许的账户类型一致。组织账户不能使用只面向个人账户的租户。

## 重新授权

1. 在设置页找到该 Microsoft 账户。
2. 点击“重新授权”。
3. 使用原来的 Microsoft 地址登录并同意所需权限。
4. OpenMailX 更新加密令牌并恢复同步。

选择另一个账户会得到 `OAUTH_ACCOUNT_MISMATCH`，原连接保持不变。

## 常见问题

**页面显示浏览器登录不可用**

`OAUTH_NOT_CONFIGURED` 表示当前构建或部署没有提供 Microsoft OAuth 客户端。正式发行包应重新安装或更新；自行构建和部署应检查 `microsoft.clientId` 或 `OPENMAILX_MICROSOFT_CLIENT_ID`。桌面公共客户端使用 PKCE；只有部署者明确采用机密客户端时才需要客户端 Secret。

设备授权要求 Entra 应用允许公共客户端流程。无入站回调时，自动流程使用设备码；强制 PKCE 可改走不监听的固定回环回调并由用户回传授权结果。

**浏览器显示应用或环境不安全**

不要伪造 User-Agent 或关闭供应商安全检查。OpenMailX 优先使用正常注册的系统默认浏览器。若受控兼容窗口被拒绝，确认默认浏览器可用，或恢复“高级”中的自动模式。

**显示 `user_code` 后没有完成**

确认已打开 Microsoft 验证页并输入当前面板中的代码。等待期间不要关闭 OpenMailX，也不要启动另一个 flow 覆盖旧请求。代码过期后重新开始授权。

**管理员同意或租户错误**

确认登录账户属于 Entra 应用允许的租户。组织管理员需检查委托权限、租户限制、条件访问以及邮箱许可证。

**授权成功但 SMTP 失败**

组织可能单独禁用 SMTP AUTH，或邮箱许可证不包含 Exchange Online 邮件提交能力。由管理员检查邮箱策略后重新授权。

**刷新失败**

`OAUTH_REFRESH_FAILED` 表示供应商暂时未能刷新令牌，连接会保留，可稍后重试同步。`OAUTH_REAUTH_REQUIRED` 表示刷新令牌已撤销或失效，需要重新授权。
