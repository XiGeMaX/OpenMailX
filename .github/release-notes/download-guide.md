## 先下载适配你机器的版本

文件名中的 `amd64` 对应 Intel/AMD 64 位处理器，`arm64` 对应 ARM 64 位处理器；macOS 的 `universal` 同时包含 Intel 与 Apple Silicon。

| 系统 | 如何确认架构 | 首选下载 |
| --- | --- | --- |
| macOS 12+，Intel 或 Apple Silicon | 运行 `uname -m`，看到 `x86_64` 或 `arm64` 均下载同一个通用包 | `OpenMailX-{{VERSION}}-macos-universal.dmg`，备用 `OpenMailX-{{VERSION}}-macos-universal.zip` |
| Windows 10/11，Intel/AMD 64 位 | PowerShell 运行 `$env:PROCESSOR_ARCHITECTURE`，结果为 `AMD64` | `OpenMailX-{{VERSION}}-windows-amd64-installer.exe`，便携包为 `OpenMailX-{{VERSION}}-windows-amd64-portable.zip` |
| Windows 11，ARM 64 位 | PowerShell 运行 `$env:PROCESSOR_ARCHITECTURE`，结果为 `ARM64` | `OpenMailX-{{VERSION}}-windows-arm64-installer.exe`，便携包为 `OpenMailX-{{VERSION}}-windows-arm64-portable.zip` |
| Linux，Intel/AMD 64 位 | 运行 `uname -m`，结果为 `x86_64` | 按下方发行版格式选择文件名含 `linux-amd64` 的包 |
| Linux，ARM 64 位 | 运行 `uname -m`，结果为 `aarch64` 或 `arm64` | 按下方发行版格式选择文件名含 `linux-arm64` 的包 |
| 飞牛 fnOS，x86 或 ARM 设备 | 在 NAS 的“系统信息”查看处理器架构，或连接 SSH 后运行 `uname -m`；`x86_64` 与 `aarch64`/`arm64` 都使用同一个包 | `OpenMailX-{{FNOS_VERSION}}-fnos-all.fpk`，同目录提供 `OpenMailX-{{FNOS_VERSION}}-fnos-all.fpk.sha256` |

### 飞牛 fnOS 安装

在 fnOS 应用中心选择手动安装本地 FPK。`fnos-all` 同时包含 x86 与 ARM 原生服务，安装后由生命周期脚本按 NAS 的真实处理器架构启动对应二进制。包默认只开放统一网关入口 `/app/openmailx`，不创建应用 TCP 监听；应用可在 fnOS 桌面窗口内打开，并复用 NAS 登录身份。

需要独立 REST API 或 MCP 时，管理员可在应用配置目录的 `network.json` 中同时填写 `bind_address` 与 `service_port`，然后重启应用；只有 TCP 监听实际绑定成功才会开放这两类入口，独立客户端仍须使用 OpenMailX 自己的令牌。默认保留卸载数据，只有卸载向导明确选择删除且服务成功停止时才会清理应用自有数据。

Release 中的 FPK 始终是使用 fnOS 开发者证书签名的正式包；签名任务运行在受保护的 GitHub Environment `fnos-signing` 中，签名材料来自该环境的环境级 Secrets `FNOS_SIGNING_KEY_B64` 与 `FNOS_SIGNING_CERT_B64`。缺少任一 Secret 时发布工作流会直接失败，不会用未签名包代替正式包。

文件名带 `-unsigned` 的 FPK 只由 PR、主分支或手动触发的调试工作流生成，作为 Actions 调试产物提供，不读取签名材料，也不会上传到 GitHub Release 或用于应用商店上架。

### Docker 镜像

每个正式标签还会发布同时包含 `linux/amd64` 与 `linux/arm64` 的多架构镜像，Docker 会自动选择与运行机器匹配的架构：

- GHCR：`{{GHCR_IMAGE}}:{{VERSION}}`
- Docker Hub：仓库配置发布凭据后同步到 `<Docker Hub 用户名>/<仓库名>:{{VERSION}}`

版本标签始终按当前 Release 精确发布；稳定版还会更新同主版本、次版本和 `latest` 别名。主版本为 `0` 时不会生成仅含 `0` 的别名，预发布版也不会覆盖这些别名。示例：

```bash
docker volume create openmailx-data
docker run --rm --init --name openmailx \
  --publish 127.0.0.1:8787:8787 \
  --volume openmailx-data:/var/lib/openmailx \
  {{GHCR_IMAGE}}:{{VERSION}}
```

随后打开 `http://127.0.0.1:8787`。数据保存在 `openmailx-data` 卷中；生产部署可通过 `--env-file` 设置 `OPENMAILX_DATA_KEY`，未设置时应用会在数据卷中生成受权限保护的本地密钥文件。

Linux 文件按发行版选择：

| 你的 Linux 发行版 | 推荐文件后缀 | 安装方式 |
| --- | --- | --- |
| Debian、Ubuntu、Linux Mint、Pop!_OS | `.deb` | `sudo apt install ./OpenMailX-{{VERSION}}-linux-<架构>.deb` |
| Fedora、RHEL、Rocky Linux、AlmaLinux、openSUSE | `.rpm` | Fedora/RHEL 系使用 `sudo dnf install ./OpenMailX-{{VERSION}}-linux-<架构>.rpm`；openSUSE 使用 `sudo zypper install ./OpenMailX-{{VERSION}}-linux-<架构>.rpm` |
| Arch Linux、Manjaro、EndeavourOS | `.pkg.tar.zst` | `sudo pacman -U ./OpenMailX-{{VERSION}}-linux-<架构>.pkg.tar.zst` |
| 其他现代 glibc 发行版 | `.AppImage` | 首选 AppImage；它便于携带，但仍使用系统 GTK 3 与 WebKitGTK 4.1 |
| 无法使用包管理器 | `-portable.tar.gz` | 解压后运行 `OpenMailX/openmailx`，同样需要系统中的 GTK 3 与 WebKitGTK 4.1 |

Linux 包在 Debian 12 构建，最低使用 glibc 2.36，并依赖 GTK 3 与 WebKitGTK 4.1。对应当前受支持版本包括 Debian 12+、Ubuntu 24.04+、Fedora 当前版本、RHEL 10+ 与 Arch Linux。`.deb`、`.rpm` 和 Arch 包会声明依赖；直接运行 AppImage 或便携包前，请先用发行版包管理器安装这些运行库。

## 校验与首次启动

每个文件都应出现在同一 Release 的 `SHA256SUMS` 中；飞牛 FPK 还附带同名的 `.fpk.sha256` 文件，可在下载目录运行 `sha256sum --check OpenMailX-{{FNOS_VERSION}}-fnos-all.fpk.sha256`。Linux 可运行 `sha256sum --check SHA256SUMS`，macOS 可运行 `shasum --algorithm 256 --check SHA256SUMS`。Windows 请对单个文件运行 `Get-FileHash <文件> -Algorithm SHA256` 后与 `SHA256SUMS` 中的值比较。

macOS 构建使用 ad-hoc 临时签名：它能检查应用包是否在下载后损坏，但不是 Apple Developer ID 签名，也没有经过公证。首次启动时，如果 Finder 阻止打开，请在“应用程序”中右键 `OpenMailX`，选择“打开”后再确认。若仍被隔离属性阻止，并且校验和与 `SHA256SUMS` 一致，可只对该应用运行：

```bash
xattr -dr com.apple.quarantine /Applications/OpenMailX.app
open /Applications/OpenMailX.app
```

Windows 构建没有 Authenticode 发布证书。如果 SmartScreen 提示未知发布者，请先确认文件哈希与 `SHA256SUMS` 一致，再选择“更多信息”并运行。Linux 的 AppImage 需要先执行 `chmod +x`；系统没有 FUSE 时可运行 `./OpenMailX-{{VERSION}}-linux-<架构>.AppImage --appimage-extract-and-run`。
