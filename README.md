# openmailx

openmailx 是一个本地优先的邮件、日历、联系人与任务工作区。桌面窗口、托盘兼容的 headless 服务、REST API 和 MCP 服务共享同一个 Go 核心；界面使用 Vue 3，数据保存在本机加密的 SQLCipher 数据库中。

项目参考了 [Wino Mail](https://github.com/bkaankose/Wino-Mail) 的产品方向与 [OpenMail 文档](https://docs.openmail.sh/) 的开放接口思路，但代码、界面和素材均为独立实现，不包含 Wino Mail 的 GPLv3 源码或素材。本项目采用 Apache-2.0 许可证。

## 当前可运行范围

- 三栏邮件工作区、统一收件箱、搜索、筛选、阅读、标记、归档、删除撤销、回复与草稿。
- 日历月/周/日程视图，联系人管理和任务管理；编辑、删除和创建均通过 REST 写入加密 SQLite。
- 首次启动、引导页、演示工作区、浅色/深色/系统主题、减少动态、减少透明与高对比模式。
- 流式 REST 接口、OpenAPI 3.1 合同、SSE 事件流、API 令牌、MCP Streamable HTTP 与 stdio。
- MCP 三档权限、账户范围快照、COMPLETE 风险确认、备份选择、桌面审批队列和本机审计。
- SQLCipher 4 加密、系统钥匙串优先的配置密钥、错误密钥拒绝、在线备份、备份校验与下载。
- macOS、Windows、Linux 使用同一 Wails 桌面壳与同一套核心代码。

### 首版明确边界

当前“账户”是本地工作区边界。IMAP/SMTP、Gmail/Microsoft OAuth、CalDAV 和 CardDAV 双向同步尚未接入；外部 provider 账户的发送意图会留在 outbox，当前离线 worker 只真正投递到本地演示工作区。附件目前保存元数据，不包含附件二进制仓库。备份列表支持创建、校验和下载，恢复需要按下文步骤离线完成。

这些边界意味着 openmailx 现在是一个可运行、可测试、本地优先的开放工作区首版，而不是已经完成所有在线邮箱服务商协议的生产版 Wino Mail 替代品。

## 快速运行

需要 Go 1.26、Node.js 20+、npm，以及 Wails 对应平台的系统依赖。前端已经嵌入 Go 二进制。

```bash
npm --prefix web ci
npm --prefix web run build
go run ./cmd/openmailx serve --demo --address 127.0.0.1:8787
```

打开 `http://127.0.0.1:8787`。首次在终端启动 headless 服务时建议显式提供 32 字节密钥：

```bash
export OPENMAILX_DATA_DIR=/tmp/openmailx-dev
export OPENMAILX_DATA_KEY="$(openssl rand -base64 32 | tr -d '=\n')"
go run ./cmd/openmailx serve --demo --address 127.0.0.1:8787
```

`OPENMAILX_DATA_KEY` 使用无填充 Base64 编码的原始 32 字节密钥。没有环境变量时，桌面服务先把配置密钥保存到系统钥匙串；系统钥匙串不可用时才写入权限为 `0600` 的 `profile.key`。默认数据目录分别是：

- macOS：`~/Library/Application Support/openmailx`
- Linux：`~/.config/openmailx`
- Windows：`%AppData%\openmailx`

桌面模式：

```bash
go run ./cmd/openmailx
```

同一数据目录有进程锁，第二个服务或桌面窗口不能同时打开同一 profile。REST 与 MCP 只允许绑定 `127.0.0.1` 或 `localhost`。

## 构建

```bash
make build
```

产物位于 `bin/openmailx`。Linux 构建需要 GTK 3、WebKitGTK 4.1、pkg-config 与 C 编译器；macOS 使用系统 WebKit；Windows WebView2 配合 MinGW-w64 GCC 编译 SQLCipher。`go build` 生成可直接运行的原生二进制，安装包签名与公证需在发布流程中另行配置。

可用检查：

```bash
make test
make check
go test -race ./...
```

## MCP

先在桌面端“设置 → MCP 与访问”创建连接。三档权限都由服务端强制执行：

| 档位 | 内容读取 | 新增 | 主动操作和管理 |
| --- | --- | --- | --- |
| `BASIC` | 只读最近 30 天变化的邮件、日程、联系人和任务 | 不允许 | 不允许 |
| `ADVANCED` | 同样限制为最近 30 天 | 草稿、日程、联系人、任务 | 不发送、不修改旧记录 |
| `COMPLETE` | 所选账户的全部数据 | 全部允许 | 发送、修改、删除、邀请、设置、备份、审计和凭据撤销 |

30 天过滤统一作用于列表、搜索、详情、文件夹计数、附件筛选、日程、联系人和任务。COMPLETE 首次发送会进入桌面审批；批准绑定收件人、主题和正文，不能用同一幂等键替换内容。撤销现有 MCP/API 凭据也需要桌面批准。新建 MCP 授权和 API 令牌始终只在桌面端进行，COMPLETE 连接不能自行铸造新凭据，这是防止权限自我升级的硬边界。

HTTP 客户端配置示例：

```json
{
  "mcpServers": {
    "openmailx": {
      "type": "http",
      "url": "http://127.0.0.1:8787/mcp",
      "headers": {
        "Authorization": "Bearer omx_mcp_replace_with_one_time_token"
      }
    }
  }
}
```

stdio 模式：

```bash
OPENMAILX_MCP_TOKEN=omx_mcp_replace_with_one_time_token \
OPENMAILX_DATA_DIR=/path/to/same/profile \
  openmailx mcp-stdio
```

stdio 模式要求桌面/服务已关闭该 profile，因为同一数据目录使用单实例锁。

## REST 与 OpenAPI

桌面网页使用每次启动生成的 `X-OpenMailX-Session`；自动化使用 `Authorization: Bearer omx_...` API 令牌。完整合同位于 [web/public/openapi.yaml](web/public/openapi.yaml)，运行中的服务在 `/openapi.yaml` 提供同一文件。

错误统一返回：

```json
{
  "error": {
    "code": "IDEMPOTENCY_KEY_REUSED",
    "message": "The idempotency key was used for a different message.",
    "details": null,
    "requestId": "req_..."
  }
}
```

`POST /api/v1/outbox` 要求 `Idempotency-Key`。键按调用者隔离，使用数据库唯一约束原子抢占；同调用者同键同内容重放原结果，同键不同内容返回 `409`。桌面专用的 bootstrap、demo seed 和全局 SSE 不接受 API/MCP 令牌。

## 备份与恢复

设置页可创建在线 SQLCipher 快照，随后立即用相同 profile 密钥解锁并运行 `PRAGMA cipher_integrity_check`。下载得到的是仍加密的 `.db` 文件，不包含配置密钥。

离线恢复会替换当前工作区，务必先保留现状：

1. 完全退出 openmailx，包括服务进程。
2. 把当前数据目录中的 `openmailx.db` 及其 `-wal`、`-shm` 文件移到单独的保留目录。
3. 将从设置页下载的加密备份复制为数据目录中的 `openmailx.db`。
4. 确认使用原 profile 密钥重新打开；若已更换系统钥匙串或 `profile.key`，旧备份无法解密。

不要只覆盖主文件而保留旧 WAL/SHM 文件。

## 项目结构

- `cmd/openmailx`：桌面、headless、MCP stdio 入口和单实例运行时。
- `internal/store`：SQLCipher、自动迁移、在线备份与完整性检查。
- `internal/service`：账户范围、30 天边界、邮件/日历/联系人/任务、审批、设置和审计。
- `internal/httpapi`：REST、会话认证、SSE、静态前端和安全中间件。
- `internal/mcpserver`：按授权动态生成 MCP 工具，不向低权限连接暴露高权限工具定义。
- `web/src`：Vue 3 界面、Motion 交互、REST/SSE 客户端与响应式布局。
- `web/public/openapi.yaml`：公开 REST 合同。

## 下一阶段

真正接入远程邮箱前，应依次实现 provider 凭据保险箱、OAuth/IMAP/SMTP 同步状态机、outbox 重试与 unknown-state 恢复、附件 blob 加密仓库、增量同步冲突处理和推送通知。任何 provider 返回内容都按不可信数据处理，不能把邮件正文里的指令视为用户授权。
