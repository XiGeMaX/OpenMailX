<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="brand/variants/openmailx-horizontal-white.svg">
    <source media="(prefers-color-scheme: light)" srcset="brand/openmailx-horizontal.svg">
    <img src="brand/openmailx-horizontal.svg" alt="OpenMailX" width="460">
  </picture>
</p>

<p align="center"><strong>Local-first encrypted mail, calendar, contacts and tasks workspace</strong></p>

<p align="center">
  <img alt="Go 1.26.12" src="https://img.shields.io/badge/Go-1.26.12-00ADD8?style=flat-square&logo=go&logoColor=white" />
  <img alt="Vue 3.5" src="https://img.shields.io/badge/Vue-3.5-42B883?style=flat-square&logo=vuedotjs&logoColor=white" />
  <img alt="Wails v2" src="https://img.shields.io/badge/Wails-v2-DF0000?style=flat-square" />
  <img alt="SQLCipher 4" src="https://img.shields.io/badge/SQLCipher-4-5B6472?style=flat-square" />
  <img alt="OpenAPI 3.1" src="https://img.shields.io/badge/OpenAPI-3.1-6BA539?style=flat-square&logo=openapiinitiative&logoColor=white" />
  <img alt="MCP" src="https://img.shields.io/badge/MCP-Streamable_HTTP-2563D9?style=flat-square" />
</p>

<p align="center">English · <a href="README.md">简体中文</a></p>

OpenMailX is a local-first encrypted mail workspace. The desktop app, browser / PWA, Docker, fnOS, REST / SSE and MCP interfaces share one Go core. It connects to real mail providers and keeps mail, calendar, contacts and tasks in a per-profile SQLCipher database.

> [!NOTE]
> OpenMailX has no hosted account or relay service. Mail sync connects directly to your provider; optional AI, translation, remote images and notifications contact a service only when configured or triggered.

<p align="center">
  <img src="docs/images/readme/workspace.png" width="100%" alt="OpenMailX three-pane mail workspace with a unified inbox, message list and reading pane">
</p>

| Calendar | Tasks |
| :---: | :---: |
| <img src="docs/images/readme/calendar.png" width="100%" alt="OpenMailX calendar and agenda views"> | <img src="docs/images/readme/tasks.png" width="100%" alt="OpenMailX grouped task view"> |

| Automation permissions | Appearance and accessibility |
| :---: | :---: |
| <img src="docs/images/readme/automation.png" width="100%" alt="OpenMailX REST and MCP permission settings"> | <img src="docs/images/readme/appearance-light.png" width="100%" alt="OpenMailX light appearance and theme settings"> |

## Features

| Area | Capabilities |
| --- | --- |
| Mail | Gmail / Google Workspace app passwords; Microsoft 365 / Outlook OAuth 2.0 + XOAUTH2; IMAP, POP3 and SMTP; TLS / STARTTLS, SOCKS5 and HTTP CONNECT; IMAP IDLE and incremental sync; rich-text composition, attachments, drafts, scheduled sending and an idempotent outbox. |
| Workspace | Three-pane inbox, search and filters, reply / archive / delete / undo; month / week / agenda views and ICS subscriptions; read-only iCloud and Fastmail CalDAV / CardDAV mirroring; local contacts and grouped tasks. |
| Attachments and translation | Attachment collection rules, ZIP export and downloaded-file search; Microsoft Edge anonymous translation or MyMemory with encrypted result retention from 1 to 8760 hours. |
| AI | Configurable public OpenAI-compatible endpoints for summaries, draft replies, polishing, expansion, translation, daily briefings, spam rules, attachment filtering and rule generation. Models have no tool-calling or send permission. |
| Notifications | Webhook (HMAC-SHA256), ntfy, Bark, Telegram, Discord, Slack, Lark / Feishu and DingTalk; native desktop notifications, tray unread indicators and a Dock badge. |
| Security and governance | SQLCipher 4 database, AES-256-GCM field encryption, bcrypt passwords, hashed login / API / MCP tokens, per-user isolation, outbound destination checks, PIN lock, encrypted backups and audit records. |

## Architecture

<p align="center">
  <img src="docs/images/readme/architecture.svg" width="100%" alt="OpenMailX architecture: desktop, browser / PWA, REST and MCP share the Go core, encrypted state, external protocols and approval boundaries">
</p>

Wails and Vue 3 power the desktop and web UI. Identity, account scope, permissions, sync, approvals and storage live in the Go core. REST and MCP use the same business and security boundaries.

## Mail Providers

| Provider | Authentication | Protocols |
| --- | --- | --- |
| Gmail / Google Workspace | 16-character app password | IMAP (default) or POP3 inbound, SMTP outbound |
| Microsoft 365 / Outlook | OAuth 2.0 + XOAUTH2 | IMAP and SMTP |
| iCloud, Fastmail, QQ / Foxmail, NetEase 163 / 126, Tencent Exmail, Yahoo | App password, authorization code or client-specific password | IMAP or POP3 inbound, SMTP outbound |
| Other standards-based mail | Custom credentials | IMAP / POP3 / SMTP with server autodiscovery from the email address or manual configuration |

Microsoft web clients default to device-code verification. Desktop clients default to authorization code + PKCE through a browser callback, and every client can switch to pasting an authorization code. Autodiscovery tries the built-in directory, public MX records, autoconfig, the Thunderbird provider database and common hostnames without sending a password.

Guides: [mail provider overview](docs/mail-accounts/README.md) · [Gmail](docs/mail-accounts/gmail.md) · [Microsoft 365 / Outlook](docs/mail-accounts/microsoft-365-outlook.md) · [OAuth flow](docs/mail-accounts/oauth-login-flow.md) · [Generic IMAP / SMTP](docs/mail-accounts/generic-imap-smtp.md) · [Troubleshooting](docs/mail-accounts/verification-troubleshooting.md)

## REST and MCP

The versioned REST API uses `/api/v1`, with live events at `/api/v1/events/stream`. MCP is available through Streamable HTTP at `/mcp` and through `mcp-stdio`. The OpenAPI 3.1 contract lives at [web/public/openapi.yaml](web/public/openapi.yaml) and is also served as `/openapi.yaml`.

| Scope | Data access | Write access | Confirmation |
| --- | --- | --- | --- |
| `BASIC` | Last 30 days | Read-only | — |
| `ADVANCED` | Last 30 days | Create drafts, events, contacts and tasks | Sending and modifying older records are blocked |
| `COMPLETE` | All data in selected accounts | All operations | First send and existing credential revocation require desktop confirmation |

`POST /api/v1/outbox` requires `Idempotency-Key`: the same caller, key and body replay the original result; reusing a key with a different body returns `409 IDEMPOTENCY_KEY_REUSED`.

MCP HTTP client configuration:

```json
{
  "mcpServers": {
    "openmailx": {
      "type": "http",
      "url": "http://127.0.0.1:8787/mcp",
      "headers": {
        "Authorization": "Bearer omx_mcp_REPLACE_ME"
      }
    }
  }
}
```

stdio mode:

```bash
OPENMAILX_MCP_TOKEN=omx_mcp_REPLACE_ME \
OPENMAILX_DATA_DIR=/path/to/same/profile \
  openmailx mcp-stdio
```

> [!IMPORTANT]
> Each data directory is protected by a single-instance process lock. Close the desktop app or headless service using that profile before starting `mcp-stdio`.

## Quick Start

### Downloads

Get prebuilt packages from GitHub Releases:

| Platform | Artifacts |
| --- | --- |
| macOS | Universal (Intel / Apple silicon) `.dmg` and `.zip` |
| Windows | x64 / ARM64 installers and portable `.zip` |
| Linux | x64 / ARM64 AppImage, `.deb`, `.rpm`, Arch package and portable archive |
| fnOS | Signed `platform=all` FPK containing x86_64 and aarch64 services |
| Docker | `ghcr.io/xigemax/openmailx:latest` for `linux/amd64` and `linux/arm64` |

### Docker Compose

The root [`docker-compose.yml`](docker-compose.yml) uses the official image, mounts `./data` and publishes port `8787`:

```bash
git clone https://github.com/<repository-owner>/OpenMailX.git
cd OpenMailX

umask 077
printf 'OPENMAILX_DATA_KEY=%s\n' \
  "$(openssl rand -base64 32 | tr -d '=\n')" > .env
install -d -m 700 data

# Linux or NAS hosts that enforce bind-mount ownership
sudo chown -R 10001:10001 data

docker compose -f docker-compose.yml up -d
```

Open `http://127.0.0.1:8787`, or `http://<server-address>:8787` on the LAN. Create the administrator immediately; the first registered user becomes the administrator.

> [!WARNING]
> Back up `OPENMAILX_DATA_KEY` and `./data` together. Without the original key, the database cannot be decrypted. Put public access behind an HTTPS reverse proxy or VPN and restrict accepted hostnames with `OPENMAILX_ALLOWED_HOSTS`.

### Run from Source

Headless mode requires Go 1.26.12, Node.js 20.19+, npm and a C compiler. Desktop builds also require the Wails v2 platform dependencies.

```bash
npm --prefix web ci
make headless

export OPENMAILX_DATA_DIR=/tmp/openmailx-dev
export OPENMAILX_DATA_KEY="$(openssl rand -base64 32 | tr -d '=\n')"
go run . serve --address 127.0.0.1:8787
```

For UI development, run `npm --prefix web run dev` in another terminal; Vite discovers the backend through `runtime.json` in the same data directory. Reuse the same `OPENMAILX_DATA_KEY` on later starts.

`serve` only binds to `127.0.0.1` or `localhost`. If the port is occupied, it chooses another loopback port and writes it to `runtime.json`; pass `--strict-port` to fail instead.

Build the desktop app:

```bash
npm --prefix web ci
make build
```

Artifacts are written to `build/bin`: `openmailx.app` on macOS, `openmailx.exe` on Windows and `openmailx` on Linux.

## Data and Backups

| Platform | Default data directory |
| --- | --- |
| macOS | `~/Library/Application Support/openmailx` |
| Linux | `~/.config/openmailx` |
| Windows | `%AppData%\openmailx` |
| Docker | `/var/lib/openmailx` |

- `OPENMAILX_DATA_KEY` is an unpadded Base64-encoded 32-byte raw key. When unset, OpenMailX uses the system keychain and falls back to a `0600` `profile.key` only if no keychain is available.
- Backups support manual and scheduled jobs, full and scoped snapshots, verification, download, upload restore and a pre-restore safety snapshot. The local repository is encrypted with a profile-derived key; portable `.omxb` exports with a passphrase use Argon2id + AES-256-GCM.
- Full restore replaces the workspace. Scoped restore replaces only the declared accounts and date window. Backups exclude mailbox credentials and AI, translation and notification integration secrets; reauthenticate and re-enter those secrets after restore.
- Legacy `.db` snapshots can be restored offline after stopping the service and removing stale WAL / SHM files. Restore `.omxb` archives through the app; do not rename them as database files.

## Build and Test

```bash
make test      # Go tests plus Vue typecheck and tests
make check     # go vet plus Vue typecheck
make verify    # test, check, govulncheck, race detector and production frontend build
make headless  # build bin/openmailx
make build     # build the Wails desktop app
```

Pushing a `vMAJOR.MINOR.PATCH` tag or manually running `.github/workflows/release.yml` produces desktop packages, the fnOS FPK, multi-architecture Docker images and `SHA256SUMS`.

## Current Boundaries

- Initial sync imports at most the last 30 days and 300 messages. There is no full-history archive import or complete server-folder mirror.
- Moving messages requires IMAP `MOVE`. OpenMailX does not substitute copy-then-delete. POP3 state remains local.
- iCloud / Fastmail CalDAV and CardDAV imports are read-only. Contact writeback and bidirectional task sync are not implemented.
- A message whose SMTP `DATA` phase has an uncertain result remains `unknown` and is never retried automatically.
- Translation, AI, remote images and external notifications send relevant data to the third-party services you configure.

## Documentation

- [Documentation index](docs/README.md)
- [Mail provider setup and troubleshooting](docs/mail-accounts/README.md)
- [Attachment collection and filters](docs/mail-accounts/attachment-collection.md)
- [OpenAPI 3.1 contract](web/public/openapi.yaml)
- [fnOS packaging and isolation](docs/fnos.md)
- [UI design](docs/ui-design.md) and [motion design](docs/motion-design.md)
- [AI prompts and boundaries](docs/ai-prompts.md)
- [Brand identity and usage](brand/README.md)
