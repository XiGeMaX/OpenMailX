# 飞牛 fnOS 打包与隔离设计

发布工作流把飞牛 fnOS 作为独立构建目标：可复用的 `reusable-fnos-build.yml` 在原生 x86_64 与 aarch64 runner 上构建网关前端、运行带 `fnos` 标签的测试并编译两个服务二进制；`fnos-debug.yml` 只生成无签名调试包，`release.yml` 的 `package-fnos` 在受保护环境中用官方 `fnpack` 合成并签名一个 `platform=all` 的正式 FPK。macOS、Windows、Linux 桌面版、Docker 与普通 Web 构建仍使用原有的默认构建路径。

## 产物与架构

- 正式签名版（GitHub Release）：`OpenMailX-<version>-fnos-all.fpk` 与配套的 `OpenMailX-<version>-fnos-all.fpk.sha256`
- 无签名调试版（仅 Actions 调试产物）：`OpenMailX-<version>-fnos-all-unsigned.fpk` 与配套的 `.fpk.sha256`
- 版本号规则：fnpack 只接受 `x.y.z` 或 `x.y.z-<整数>`，因此正式标签直接使用 `x.y.z`，手动触发与预发布构建映射为 `x.y.z-<run_number>`。
- 单个 FPK 同时携带 `app/openmailx-fnos-x86`（x86_64）与 `app/openmailx-fnos-arm`（aarch64），manifest 的 `platform=all`。打包脚本会用 `file` 检查 ELF 架构，生命周期脚本按 `uname -m` 选择实际启动的二进制。
- 两个服务二进制都在 Debian 12 容器中原生编译，动态依赖最高只允许 `GLIBC_2.36`。打包脚本通过 `objdump -T` 检查符号版本；在 Ubuntu 24.04 上编译出的 `GLIBC_2.38` 依赖会被明确拒绝，避免 FPK 安装后服务无法启动。
- 作者与发布者统一为 `XiGeMaX`，链接统一为 `https://github.com/XiGeMaX/OpenMailX`：fnOS manifest 写入 `maintainer` / `maintainer_url` 与 `distributor` / `distributor_url`，桌面与 Linux 包、Docker OCI 标签同步使用同一署名和链接。

## 构建隔离

飞牛运行时全部位于 `//go:build fnos` 文件中，默认 `go build` / `go test ./...` 不会编译它们：

- `cmd/openmailx-fnos`：独立服务入口，不依赖 Wails 或 GTK。
- `internal/fnos`：路径解析、网关处理器、可选 TCP 监听、生命周期与卸载清理。
- `internal/service/fnos_gateway.go`：fnOS 身份到 OpenMailX 用户的映射与当前用户改密。
- `internal/httpapi/pwa_assets_fnos.go` / `pwa_assets_default.go`：按构建标签决定是否期望 PWA 产物。

前端只在 `VITE_OPENMAILX_GATEWAY_PREFIX=/app/openmailx` 时切换到网关 API 前缀并关闭 PWA；未设置该变量时行为与原来一致。`reusable-fnos-build.yml` 的 `frontend` 任务用该变量构建专用前端并执行 `go test -tags fnos ./internal/fnos ./internal/service ./internal/httpapi ./cmd/openmailx-fnos`，随后 `binary` 矩阵在原生 x86_64 / aarch64 runner 上编译；普通发布 `verify` 仍只构建默认前端并运行默认测试，两条产物互不覆盖。

## 统一网关

- 默认且始终创建 Unix Socket `${TRIM_APPDEST}/app.sock`，`app/ui/config` 声明 `gatewayPrefix=/app/openmailx`、`gatewaySocket=app.sock`，入口为 iframe 桌面窗口。入口同时设置 `feature.app.navigationStyle=custom`：飞牛 App 1.36.0 及以上版本的 WebUI 容器会隐藏原生导航栏，改用 OpenMailX 自绘的移动顶栏；桌面宿主与更早的 App 会忽略该字段并保留默认导航栏。
- manifest 声明 `os_min_version=1.1.3100`，满足统一网关的最低系统要求。桌面入口图标使用文档约定的 `images/icon_{0}.png`，包内保留 `icon_64.png` 与 `icon_256.png` 两个命名槽位，但根据本项目移动版要求，两个文件以及包根目录的 `ICON.PNG`、`ICON_256.PNG` 均使用同一份 256 x 256 px 图标。
- 网关路径：`/app/openmailx/` 静态页面与资源、`/app/openmailx/healthz`、`/app/openmailx/session-config.js`、`/app/openmailx/ui-api/...` 页面接口。
- 非 `/app/openmailx` 前缀的请求，以及网关 Socket 上的 `/api`、`/api/v1`、`/mcp`、`/oauth`，一律返回 404。网关不会把独立 REST API、MCP 或 OAuth 回调暴露到 fnOS 统一网关。
- 页面接口只信任 Unix Socket 上由 fnOS 注入的 `X-Trim-Userid`、`X-Trim-Username`、`X-Trim-Isadmin`。fnOS 已认证身份不等于已进入 OpenMailX：`GET /app/openmailx/ui-api/fnos/entry` 只返回当前飞牛账户与可用能力，页面先显示登录方式选择，不会加载邮件或工作区数据。
- “通过统一网关登录”调用 `POST /app/openmailx/ui-api/fnos/login`，再由 `GatewayLogin` 将身份映射到 `fnos_identities` 中的本地账户：fnOS 用户名同时作为本地账户的登录用户名和显示名（两者始终一致），fnOS 侧改名后下一次登录会把登录用户名与显示名一起同步，角色跟随 fnOS 管理员标记。`fnos_<哈希>` 只是识别账户的内部标识，不作为登录用户名；只有 fnOS 用户名不能作为 OpenMailX 用户名（例如过短、含空格）或已被其它本地账户占用时，才退回用它当备用登录名。浏览器获得的是 OpenMailX 用户会话，fnOS 密码不写入 OpenMailX。网关不会在普通接口转发时隐式创建该会话。每次显式登录都签发独立的浏览器会话，所以同一 fnOS 账户在多台设备（桌面窗口、手机 App、不同地址或远程访问）上登录时互不影响，也不需要注销其它设备。
- “登录其它用户”仍经过同一个 fnOS 网关，但使用已有的 OpenMailX 用户名和密码调用共享登录接口。注册入口在网关下保持禁用。后续页面接口会转发本地用户会话，未显式登录时返回 `GATEWAY_LOGIN_REQUIRED`。
- 写操作要求同源。最先校验的是 `X-OpenMailX-Session` 携带的进程级 bootstrap 令牌：它只由网关前缀下的 `session-config.js` 下发给 OpenMailX 页面，其它来源的页面读不到这个响应，因此带令牌的写请求可以认定来自 OpenMailX 自身页面。飞牛移动 App 的 WebView 不一定会如实描述这个页面：可能不发送 `Origin`、发送 `Origin: null`，或者把页面自己的写请求标成 `Sec-Fetch-Site: cross-site`，所以令牌判断必须排在 fetch metadata 之前；带有效令牌的移动端登录因此可以通过，缺少或伪造令牌的请求仍会被拒绝。没有令牌的请求继续按浏览器同源规则判断：`Sec-Fetch-Site` 只接受 `same-origin` / `none`，显式 `Origin` 必须与浏览器可见的 authority 一致。飞牛统一网关转发到 Unix Socket 时 `Host` 是网关自己的值（例如 `gateway`），浏览器实际打开的地址由网关写在 `X-Forwarded-Host` / `X-Forwarded-Proto` / `X-Forwarded-Port` 中，因此同源判断同时接受这三个转发头给出的 authority；它们只可能来自可信的网关 Socket 处理链，独立 TCP 监听不读取这些头，伪造的 `X-Forwarded-*` 不会放宽同源判断。转发给内部处理器前会移除所有 `X-Trim-*` 头。
- 设置页在网关模式下提供当前用户改密：`POST /app/openmailx/ui-api/fnos/password` 只修改当前映射账户的本地密码并吊销该账户的其它会话，按 fnOS 用户限速。
- PIN 锁主要保护没有经过飞牛鉴权的入口（独立 TCP 监听等）。网关模式下 PIN 锁屏提供“通过飞牛身份解锁”：`POST /app/openmailx/ui-api/fnos/pin/unlock` 先同时校验可信飞牛身份和当前 OpenMailX 用户会话，只有两者绑定到同一个本地账户时才解除该会话的空闲锁定，不再要求重复输入 PIN；其它账户的会话不能借一个飞牛身份解锁。忘记 PIN 时还可以调用 `POST /app/openmailx/ui-api/fnos/pin/reset` 直接设置新 PIN 并解锁，校验规则相同。这两条路径都由 `auth.gateway_pin_reset` 能力声明，普通桌面、Web 与独立 TCP 入口不提供，仍使用 PIN 或当前账户密码。网关模式的 PIN 设置页会提示：PIN 主要用于锁定 TCP 访问，通过 NAS 统一网关访问时飞牛已提供鉴权，PIN 不再重复鉴权。

## 可选独立 TCP 监听

默认是纯网关模式，不创建任何 TCP Listener。只有 `${TRIM_PKGETC}/network.json` 同时配置了非空 `bind_address`（IP 地址）与 `1..65535` 的 `service_port`，并且 `net.Listen` 实际绑定成功，才在该地址上挂载独立入口：

- 浏览器 Web 应用：打开 `http://<bind_address>:<service_port>/` 即进入与网关相同的页面，静态资源与页面接口继续使用 `/app/openmailx/` 前缀。页面没有 fnOS 身份，改用 OpenMailX 自己的账户注册 / 登录（首个账户成为管理员），不需要飞牛网关的 `X-Trim-*` 头。直接打开 `http://<bind_address>:<service_port>/` 时页面返回 `200` 与前端入口文档，不再返回 `404 page not found`。
- 独立 REST：`/api/v1/...`（不含 `/api/v1/auth/...`），使用 OpenMailX API 令牌（`Authorization: Bearer omx_...`）。
- MCP：`/mcp`，使用 MCP 令牌。
- TCP 入口会剥离所有 `X-Trim-*` 头，不接受网关身份；`/app/openmailx/ui-api/fnos/*`（包括改密、PIN 重置与监听配置）不会在 TCP 上暴露，未认证的 `/api/v1/auth/*` REST 路径也保持 404。
- TCP 浏览器入口使用独立的 `fnos-standalone-web` 能力配置：只声明本入口支持的操作（不声明网关注入身份、改密、PIN 重置、`api.standalone_tcp` 或 PWA 安装），所以设置页不会出现只有网关才有的功能。
- 浏览器连接 Microsoft 邮箱默认使用设备码验证码登录：页面显示并自动复制一次性验证码，打开微软授权页输入验证码即可完成授权，不需要任何回调地址。也可手动切换为“粘贴授权码”：页面请求带有无回环回调标记，后端使用 `http://localhost:53682/oauth/callback`，用户把地址栏完整 URL 或授权码粘贴回等待面板。正式 fnOS 构建内嵌官方公共客户端 ID，用户不需要再配置 `oauth.json`。

fnOS 管理员可以在设置页“独立 TCP 监听”中配置或禁用独立 TCP 监听。页面只通过 fnOS 身份头确认管理员权限，再调用 `GET/PUT /app/openmailx/ui-api/fnos/standalone-tcp`；非管理员不能读取绑定参数或修改监听配置。接口只接受 IP 地址与 `1..65535` 端口，禁用请求使用空地址和端口 `0`。

运行中更新不要求重启。启用或切换地址时先尝试新的 `net.Listen`，成功后再以临时文件、`fsync` 和同目录原子重命名写入 `network.json`（权限 `0600`，替换目标本身而不跟随符号链接），最后切换流量并关闭旧监听。新地址绑定或写盘失败时，原配置、原监听能力和原入口保持不变。禁用时先成功写入禁用配置，再关闭监听并把 `api.standalone_tcp` 更新为 `enabled=false`、`available=false`、`config.missing`，Web 界面、MCP 与 REST 随即不可用。

配置缺失、格式错误、只设置一项、地址无效或端口被占用时都保持纯网关模式，统一网关继续可用；日志与 bootstrap 能力原因记录禁用原因。`install_callback` 与 `upgrade_callback` 只会在文件不存在时写入一个禁用的默认配置，不会覆盖已有配置。

## 生命周期与卸载

- `cmd/main` 按 `uname -m` 找到对应架构的二进制并把 `start` / `stop` / `status` 交给 `lifecycle` 子命令；状态查询运行中返回 `0`，未运行返回 `3`。
- 启动使用 PID 文件与 `/proc/<pid>/exe`、命令行校验，避免误判或误杀其它进程；重复 `start` / `stop` 幂等。
- `config_init` 调用 `validate-config` 校验现有配置；`config_callback` 目前不做额外写入。独立 TCP 监听可在设置页或配置端点中即时更新，无需重启应用。
- 卸载向导默认“保留数据”。`uninstall_init` 先停止服务，读取向导选择并写入策略；`uninstall_callback` 只有在明确选择删除、服务确实停止时才清理 OpenMailX 自有目录，并忽略 `TRIM_DATA_ACCESSIBLE_PATHS`。清理使用 Go `os.Root` 与不跟随符号链接的遍历，避免借共享目录或符号链接越界删除。

## OAuth 与回调

正式 fnOS 构建在编译时通过 `OPENMAILX_MICROSOFT_CLIENT_ID`（可选 `OPENMAILX_MICROSOFT_TENANT`）嵌入官方 Microsoft 公共客户端 ID，所以安装后即可从连接窗口完成 Microsoft 登录，不需要用户创建或修改 `oauth.json`，也不会再提示“当前服务尚未配置 Microsoft OAuth”。`oauth.json` 与环境变量仍然优先，可用于覆盖内嵌值。PR 调试包不读取该 Secret，保持未配置状态；本地 `oauth.json` 损坏或带有旧版 `gmail` 字段时会记录警告并继续启动服务，跳过这个文件并继续使用环境变量与构建时内嵌值，不再因为一个坏掉的配置文件让整个服务无法启动或让 Microsoft 登录失效。

飞牛统一网关不暴露 `/oauth/callback`，但这不影响 fnOS 用户连接邮箱：Web 界面默认的验证码登录（设备授权码）不需要任何回调地址；需要时也可以手动切换到“粘贴授权码”。

如果部署通过独立 HTTPS 代理提供可访问的 `callbackUrl`，Microsoft 使用 Authorization Code + PKCE S256，并由后端接收回调、交换令牌、验证 IMAP/SMTP，再加密保存账户。

没有可用入站回调时：

- Microsoft 默认使用设备授权码（验证码登录），不需要 redirect URI；手动切换为“粘贴授权码”时使用 Authorization Code + PKCE S256，重定向标识为不监听的 `http://localhost:53682/oauth/callback`，用户在等待面板回传地址栏完整 URL 或授权码。服务端使用该 flow 的 PKCE verifier 与 nonce 完成令牌交换和身份校验。

授权结果只发送给运行在 fnOS 上的 OpenMailX 后端，不开放网关回调路由或端口 `53682`。Gmail 继续使用应用专用密码，不参与 OAuth。

## 签名与发布

### 工作流拆分

| 工作流 | 触发范围 | 权限与密钥 | 产物 |
| --- | --- | --- | --- |
| `.github/workflows/fnos-debug.yml` | `pull_request`、`push` 到 `main`、`workflow_dispatch` | `contents: read`，不引用任何签名 Secret | 复用构建后调用 `package-fnos.sh --unsigned`，上传 `fnos-debug-unsigned-<run_id>` 调试 artifact |
| `.github/workflows/release.yml` | `v*` 版本标签与受保护环境允许的 `workflow_dispatch` | 普通任务只读；`package-fnos` 使用 `environment: fnos-signing` 的环境级 Secrets；构建任务读取 `OPENMAILX_MICROSOFT_CLIENT_ID` 并强制非空 | 签名 FPK 与 `.fpk.sha256`，随后由独立 `release` 任务发布 GitHub Release |
| `.github/workflows/reusable-fnos-build.yml` | 上述两个工作流通过 `workflow_call` 调用 | `contents: read`，不接触签名材料；仅接收可选的 Microsoft OAuth 公共客户端 Secret | 专用网关前端、内嵌公开 OAuth 客户端 ID 的 x86/ARM 服务二进制与带 `fnos` 标签的测试结果 |

PR 与分支调试包不会读取签名材料，不会上传到 GitHub Release，也不会用于应用商店上架；Release 工作流只接受带证书签名的正式 FPK，缺少签名材料时直接失败，不会退回未签名包。正式签名任务会重新 checkout 受信任的标签提交，只下载同一工作流运行中由该提交构建出的二进制，不在 PR 产物上执行签名。GitHub Release 由单独的 `release` 任务创建，签名任务只有 `contents: read` 权限，也不会自动提交到 fnOS 开发者中心。

### 环境与 Secrets

在 GitHub 仓库中创建 Environment `fnos-signing`，为它配置必需评审与部署分支/标签规则（至少限制到 `v*` 标签；需要手动签名演练时再明确放行指定分支），然后在该 Environment 中添加环境级 Secrets：

- `FNOS_SIGNING_KEY_B64`：fnpack 开发者私钥 `developer.key` 的 Base64 文本。
- `FNOS_SIGNING_CERT_B64`：对应开发者证书 `developer.crt` 的 Base64 文本。

两个 Secret 必须成套配置在 Environment Secrets 中，不要放到仓库变量或普通仓库 Secrets。可用 `base64 < developer.key` 与 `base64 < developer.crt` 生成文本；换行不影响工作流解码。签名步骤会：

1. 以 `umask 077` 在 `${RUNNER_TEMP}` 下创建随机临时目录，使用 `base64 --decode` 写入 `developer.key` 与 `developer.crt`，权限设为 `0600`。
2. 立即 `unset` 两个 Base64 环境变量，只把受保护的临时文件路径交给 `package-fnos.sh`。
3. 用 `trap` 在步骤结束时删除整个临时目录；脚本调用 `fnpack` 时也会移除相关环境变量。

私钥、证书 Secret、Base64 原文与完整环境变量不会被打印或归档。若私钥或证书泄露、失效或注销，应立即停用签名工作流，在 fnOS 开发者中心注销旧证书，重新签发并更新 Environment Secrets。

### fnpack 与产物规则

- `fnos-debug.yml` 与 `release.yml` 都从官方地址下载固定版本的 `fnpack 1.3.4`（Linux amd64），并用工作流中固定的 SHA-256 校验；不使用 `latest`。
- `.github/scripts/package-fnos.sh` 会执行 `fnpack --help`、`fnpack cert --help`、`fnpack build --help` 兼容检查，再校验两个 ELF、`GLIBC_2.36` 上限、模板 JSON、统一网关最低版本、入口图标模板和全部图标尺寸。
- 无签名模式显式使用 `--unsigned` 并调用 `fnpack build --nosign`；签名模式必须同时提供 `--key-file` 与 `--cert-file`，调用 `fnpack build --key ... --cert ...`，不会隐式切换模式。
- 脚本只接受唯一一个 FPK 输出，生成 `<fpk>.sha256`（内容为最终 FPK 原始字节的 SHA-256），并在目标文件或校验和文件已存在时直接失败，不静默覆盖。
- fnpack 签名为 FPK 自动写入的 `META-INF/signature.json`、`META-INF/checksums.json` 与 `META-INF/developer.crt` 不会被脚本手工创建或修改。
- `release.yml` 的 `assemble` 任务会拒绝包含 `-unsigned` FPK 的发布包，校验 fnOS 的 `.fpk.sha256`，再为 17 个平台包生成汇总 `SHA256SUMS`；汇总文件不包含 `.fpk.sha256` 本身。
- 同一已发布版本不会用新构建覆盖：GitHub Release 创建遇到已存在的标签 release 会失败；需要修正代码或签名材料时应发布新版本。最终签名 FPK 仍必须在目标 fnOS 版本与架构上重新安装复测，构建成功不能替代真机验证。

## 验证状态

已在本地使用官方 `fnpack 1.3.4` 完成未签名调试包重新打包：manifest 为 `platform=all`，包内同时存在 x86 与 ARM 可执行文件且权限正确，`--unsigned` 会生成对应的 `.fpk.sha256` 并拒绝覆盖同名产物。带 `fnos` 标签的 Go 测试、默认 Go 测试与 vet、普通前端与网关前端构建、脚本语法检查、shellcheck 与工作流校验均已通过。修复检查还用 `v0.3.3` 的已发布二进制确认全新门禁会拒绝 `GLIBC_2.38`，并验证新模板生成的 FPK 包含 `os_min_version=1.1.3100`、按尺寸解析的入口图标和 64/256 px 两个 UI 图标。

以下项目仍需在真实环境补验：

- 真实飞牛设备上的安装、启动、停止、升级、卸载，以及保留 / 删除两种卸载向导路径。
- 配置真实开发者证书后，验证签名 FPK 的安装与 fnOS 应用中心验收（当前环境没有设备与证书）。
