<p align="center">
  <img src="docs/images/lanvia-icon.png" alt="Lanvia 应用图标" width="128">
</p>

<h1 align="center">Lanvia</h1>

<p align="center">自托管的私有设备网络，支持 macOS、Windows、Linux 和 Linux 命令行客户端。</p>

<p align="center">
  <a href="https://github.com/chenyuntaot/Lanvia/actions/workflows/release.yml"><img src="https://github.com/chenyuntaot/Lanvia/actions/workflows/release.yml/badge.svg" alt="Build and release"></a>
  <img src="https://img.shields.io/github/license/chenyuntaot/Lanvia" alt="MIT License">
  <img src="https://img.shields.io/github/v/release/chenyuntaot/Lanvia" alt="Latest release">
  <img src="https://img.shields.io/badge/platform-macOS%20%7C%20Windows%20%7C%20Linux-6d5dfc" alt="Platforms">
  <img src="https://img.shields.io/badge/self--hosted-private%20network-20b486" alt="Self hosted private network">
</p>

<p align="center">
  <a href="https://github.com/chenyuntaot/Lanvia/releases">下载最新版本</a> ·
  <a href="https://github.com/chenyuntaot/Lanvia#快速开始">快速开始</a> ·
  <a href="https://github.com/chenyuntaot/Lanvia/blob/main/internal/dashboard/ui/guide.md">使用文档</a>
</p>

Lanvia 是一个私有设备网络，提供局域网直连与自托管服务器两种连接方式，支持 macOS、Windows、Linux 桌面和 Linux 命令行客户端。

Lanvia 为每台已配对设备分配固定的私有 IPv4 地址。设备之间优先尝试 UDP 直连，直连失败时通过同一台 VPS 中继加密流量。加入网络后，可以使用设备的 Lanvia IP 进行 SSH、远程开发和其他 TCP 连接。

项目不依赖 Tailscale 或其他第三方组网控制面。服务端、管理后台、设备配对、直连探测和中继都包含在本项目中。

## 界面预览

<p align="center">
  <img src="docs/images/lanvia-client-topology.png" alt="Lanvia 客户端网络拓扑和设备详情" width="960">
</p>

<p align="center">
  <img src="docs/images/lanvia-admin-devices.png" alt="Lanvia 管理后台设备列表" width="960">
</p>

## 功能

- 自托管 Docker 服务端
- 管理后台登录、设备配对、恢复配对和设备删除
- 固定私有 IPv4 地址
- UDP 直连探测和 HTTPS WebSocket 中继
- 同一局域网内自动发现、配对和直接连接，无需中继服务器
- macOS 菜单栏应用
- Windows 通知区域应用
- Linux 桌面应用
- Linux 命令行客户端和 systemd 开机自启
- 客户端与管理后台统一展示拓扑、延迟、连接路径、版本和最后在线时间
- 断网恢复后继续使用原有配对凭据和固定 IP
- amd64 和 arm64 Linux 客户端与服务端镜像

## 工作方式

设备可以选择局域网直连，也可以与 Lanvia 服务端建立控制连接。服务端负责设备登记、固定地址分配、端点发现和状态同步。两台设备能互相访问时，业务流量走 UDP 直连。无法直连时，客户端通过服务端转发加密数据包。

服务端默认使用 `10.231.240.0/24` 作为 Lanvia 网络，最多支持 64 台设备。公网服务器只承载控制流量、发现流量和无法直连时的中继流量。

## 快速开始

### 局域网直连

两台设备在同一个 Wi-Fi 或交换网络时，可以直接使用客户端配对，不需要先配置公网服务器。

1. 在两台设备上启动 Lanvia，打开「局域网直连」。
2. 在接收连接的设备上点击「生成配对码」。
3. 在另一台设备的「发现的设备」列表中选择目标设备，输入对方显示的配对码并点击「配对并连接」。
4. 配对成功后，Lanvia 会保存设备身份。再次进入同一局域网时会自动发现设备并恢复直连。

局域网和服务器分别保存配对。要换回服务器，在「设置」点击「切换到已配对服务器」。要恢复局域网连接，在「局域网直连」点击「切换到局域网」。

局域网直连需要两台设备处于同一 IPv4 网段。若防火墙限制入站，允许当前局域网访问 TCP 3479（加密配对）、UDP 3479（发现）和 UDP 3480（隧道）。局域网固定 IP 使用 `10.232.0.0/16`，配对码 15 分钟后失效。Linux 命令行用法见[使用文档](internal/dashboard/ui/guide.md#linux-命令行局域网直连)。

### 通过自托管服务器连接



### 1. 准备公网 Linux 服务器

准备一台可以从公网访问并安装 Docker Engine 的 Linux 服务器。建议使用域名，示例域名使用 `lanvia.example.com`，请替换成你自己的域名。

开放以下入站端口：

| 端口 | 用途 |
| --- | --- |
| TCP 80 | HTTP 跳转和证书签发验证。显式使用 HTTPS 80 端口时也承载后台和中继。 |
| TCP 443 | 默认 HTTPS 入口。 |
| UDP 3478 | UDP 端点发现和直连探测。 |

确认服务器架构：

```sh
uname -m
sudo docker version
```

### 2. 获取服务端镜像

你可以从 [GitHub Releases](https://github.com/chenyuntaot/Lanvia/releases/latest) 下载 `lanvia-image-linux-amd64.tar.gz` 或 `lanvia-image-linux-arm64.tar.gz`，也可以在源码环境中自行构建。

源码构建需要 Go 1.26、Docker、curl、shasum、tar、unzip、zstd 和 NSIS（`makensis`）。运行下面的命令生成客户端安装包、服务端和 Docker 镜像构建目录。

```sh
sh scripts/release.sh
sh scripts/image.sh amd64
```

ARM64 服务器使用：

```sh
sh scripts/image.sh arm64
```

构建产物位于 `dist/`。将对应的 `lanvia-image-linux-*.tar.gz` 上传到服务器，然后导入：

```sh
sudo docker load -i lanvia-image-linux-amd64.tar.gz
sudo docker image ls lanvia-server
```

### 3. 设置管理员密码

服务端初始用户名是 `admin`。密码由部署者自行设置，不要把密码写入仓库或镜像。

```sh
mkdir -p "$HOME/lanvia"
cd "$HOME/lanvia"
sudo -v
read -rsp '设置初始管理员密码：' lanvia_password
printf '\n'
printf '%s\n' "$lanvia_password" | sudo sh -c 'umask 077; cat > .admin-password'
unset lanvia_password
sudo chmod 600 .admin-password
```

### 4. 启动服务端

下面的命令适用于默认 HTTPS 端口 443。将 `lanvia.example.com` 替换为你的域名或公网 IPv4 地址，将镜像标签替换为实际导入的版本。

```sh
sudo docker run -d \
  --name lanvia \
  --restart unless-stopped \
  --read-only \
  --cap-drop ALL \
  --security-opt no-new-privileges \
  -e ABILO_DOMAIN=lanvia.example.com \
  -p 80:8081 \
  -p 443:8443 \
  -p 3478:3478/udp \
  -v lanvia-data:/data \
  -v lanvia-certificates:/certificates \
  --mount type=bind,src="$PWD/.admin-password",dst=/run/secrets/lanvia-admin,readonly \
  lanvia-server:0.7.0
```

如果你希望使用 HTTPS 80 端口，使用项目中的 `deploy/compose.port80.yml` 作为参考，并将外部 TCP 80 映射到容器的 8082 端口。服务端会根据 `ABILO_DOMAIN` 申请和续签证书。

检查服务状态：

```sh
sudo docker ps --filter name=lanvia
sudo docker logs --tail 100 lanvia
curl --fail --silent --show-error -o /dev/null -w '%{http_code}\n' https://lanvia.example.com/healthz
```

健康检查成功时输出 `204`。登录 `https://lanvia.example.com/`，使用 `admin` 和刚设置的密码进入管理后台。登录后可以修改管理员账号和密码。

### 5. 生成配对码

在管理后台打开「设备配对」，复制服务器地址和配对码。每台设备单独生成配对码。配对码只能使用一次，过期后需要重新生成。

配对成功后，客户端会保存设备凭据。断网恢复、应用重启或系统重启时会继续使用原配对凭据，不会创建新的设备记录。

## 客户端使用

在管理后台的「客户端下载」按系统和架构下载安装包，文件由 [GitHub Releases](https://github.com/chenyuntaot/Lanvia/releases/latest) 提供。客户端首次启动时服务器地址为空。请从自己的管理后台复制地址和配对码。

### macOS

1. 下载 `Lanvia-macOS.dmg`，打开后将 `Lanvia.app` 拖到「应用程序」。也可以使用 `Lanvia-macOS.zip` 解压安装。
2. 从「应用程序」打开 `Lanvia.app`。
3. 按「网络权限」引导打开 macOS 设置，完成系统授权。
4. 在「配对设备」中填写服务器地址和配对码。配对码输入框支持 `⌘V`，也可以点击「粘贴」。
5. 连接成功后，设备列表会显示固定 IP、路径、延迟和最后在线时间。

关闭窗口不会退出应用。Lanvia 会继续运行在菜单栏。要结束连接，请从菜单栏选择「退出 Lanvia」。

如果两台 Mac 位于同一局域网，可以在「局域网直连」页面完成配对，无需填写服务器地址。

如果希望通过 SSH 连接到这台 Mac，请在「系统设置 → 通用 → 共享」中打开「远程登录」。

### Windows

1. 根据系统架构下载 `Lanvia-windows-amd64-setup.exe`（x64）或 `Lanvia-windows-arm64-setup.exe`（ARM64）。
2. 运行安装器，完成后从开始菜单打开 Lanvia。
3. 按「网络权限」引导完成 Windows 用户账户控制授权。
4. 输入服务器地址和配对码完成配对。

关闭窗口后，Lanvia 会继续运行在通知区域。需要退出时，从通知区域菜单选择「退出 Lanvia」。Windows 桌面版需要 Microsoft Edge WebView2 Runtime。

如果两台 Windows 设备位于同一局域网，可以在「局域网直连」页面完成配对，无需填写服务器地址。

如果希望通过 SSH 连接到 Windows，请以管理员身份打开 PowerShell：

```powershell
Start-Service sshd
Set-Service -Name sshd -StartupType Automatic
```

### Linux 桌面版

Linux 桌面版提供 Debian 系 DEB、RPM 和 Arch PKG.TAR.ZST 包。DEB 与 RPM 同时提供 amd64 和 arm64，Arch 包提供 amd64。

```sh
# Debian / Ubuntu
sudo apt install ./lanvia-desktop-linux-amd64.deb

# Fedora
sudo dnf install ./lanvia-desktop-linux-amd64.rpm

# openSUSE
sudo zypper install ./lanvia-desktop-linux-amd64.rpm

# Arch Linux
sudo pacman -U ./lanvia-desktop-linux-amd64.pkg.tar.zst
```

从应用启动器打开 Lanvia，按权限引导授权。桌面包会安装 `lanvia-agent` 并配置开机自启。常用检查命令：

```sh
systemctl status lanvia-agent
sudo systemctl enable --now lanvia-agent
```

关闭窗口后应用继续在后台运行。已配对的设备会沿用原来的凭据和固定 IP。

局域网直连可在「局域网直连」页面使用。桌面版会自动搜索同一局域网内打开 Lanvia 的设备。

### Linux 命令行

Linux 命令行版适合服务器、无桌面环境和远程开发主机。先安装 `iproute2`、CA 证书和 SSH 客户端：

```sh
# Debian / Ubuntu
sudo apt install iproute2 openssh-client ca-certificates

# Fedora
sudo dnf install iproute openssh-clients ca-certificates

# openSUSE
sudo zypper install iproute2 openssh-clients ca-certificates

# Arch Linux
sudo pacman -S iproute2 openssh ca-certificates
```

下载并安装客户端。ARM64 主机将 `amd64` 换成 `arm64`。

```sh
arch=amd64
curl -fLO "https://github.com/chenyuntaot/Lanvia/releases/latest/download/lanvia-linux-$arch.tar.gz" &&
tar -xzf "lanvia-linux-$arch.tar.gz" &&
cd "lanvia-linux-$arch" &&
sudo install -m 0755 lanvia /usr/local/bin/lanvia
```

进入解压目录后可以继续安装随包附带的 systemd 服务。

在管理后台生成配对码，再执行：

```sh
sudo lanvia join "https://lanvia.example.com" -
```

看到提示后粘贴配对码并按回车。配对凭据默认保存在 `/var/lib/abilo/standalone.json`。如果你使用自定义配置路径，可以设置 `LANVIA_CONFIG`，命令行和 systemd 服务必须使用同一个路径。

安装开机自启服务：

```sh
sudo install -m 0644 lanvia-agent.service /etc/systemd/system/lanvia-agent.service
sudo systemctl daemon-reload
sudo systemctl enable --now lanvia-agent.service
systemctl is-enabled lanvia-agent.service
systemctl is-active lanvia-agent.service
sudo lanvia status
```

常用命令：

| 命令 | 用途 |
| --- | --- |
| `sudo lanvia status` | 查看本机固定 IP、在线状态和设备信息 |
| `sudo lanvia connect` | 使用已保存凭据重新连接 |
| `sudo lanvia disconnect` | 断开连接但保留配对凭据 |
| `sudo systemctl restart lanvia-agent` | 重启后台服务 |
| `sudo journalctl -u lanvia-agent -n 50 --no-pager` | 查看服务日志 |

如果要让其他设备 SSH 进入这台 Linux：

```sh
sudo apt install openssh-server
sudo systemctl enable --now ssh.service
sudo ss -lntp
```

默认 SSH 端口是 22。如果使用其他端口，在客户端执行：

```sh
sudo lanvia ssh-port 2222
```

如果启用了 UFW，请允许 Lanvia 私有网段访问 SSH 端口：

```sh
sudo ufw allow in on <lanvia-interface> from 10.231.240.0/24 to any port 22 proto tcp
```

## 通过 SSH 连接设备

先在目标设备上启用 SSH，然后在发起连接的设备上执行：

```sh
ssh -p <ssh-port> <system-user>@<lanvia-ip>
```

`<lanvia-ip>` 从管理后台或客户端设备列表复制，例如 `10.231.240.12`。目标设备的 SSH 服务、防火墙和登录账号仍由操作系统负责管理。

Windows PowerShell 示例：

```powershell
ssh -p 22 user@10.231.240.12
```

完成 SSH 连接后，可以将同一组主机地址、端口和用户名配置到 VS Code Remote SSH 或其他远程开发工具。

## 断网恢复和设备恢复

客户端会在本地保存配对凭据。网络恢复后，客户端会自动重新连接，并继续使用原固定 IP。手动执行 `disconnect` 后，需要使用 `connect` 恢复连接。

如果本地凭据丢失，在管理后台「设备」页找到原设备记录，选择「恢复配对」，再使用生成的恢复配对码。恢复后原设备记录和固定 IP 会保留，旧凭据会失效。

## 升级和备份

升级前备份以下内容：

- 管理员密码文件
- `/data` 数据卷
- `/certificates` 证书卷

导入新镜像后，停止并删除旧容器，再使用相同的卷和密码文件启动新容器。不要删除数据卷，否则设备记录、管理员账号和固定 IP 会丢失。

## 从源码构建

本地构建完整发布包：

```sh
sh scripts/release.sh
```

生成服务端 Docker 镜像：

```sh
sh scripts/image.sh amd64
sh scripts/image.sh arm64
```

运行测试：

```sh
node --test internal/topology/map.test.mjs
go test ./...
```

## GitHub Actions 构建

仓库内的 `.github/workflows/release.yml` 会在推送 `v*` 标签或手动触发时构建发布产物。新客户端在配对时才保存用户填写的服务器地址。

发布流程会构建：

- Linux amd64 和 arm64 命令行包
- Linux amd64 和 arm64 桌面包
- Windows x64 和 ARM64 的 EXE 安装器
- macOS `.dmg` 安装包和 `.zip` 应用包
- Linux amd64 和 arm64 服务端镜像归档

macOS 工作流支持以下 GitHub Actions Secrets：

| Secret | 用途 |
| --- | --- |
| `LANVIA_MAC_CERTIFICATE_P12_BASE64` | Base64 编码的 Developer ID `.p12` 证书 |
| `LANVIA_MAC_CERTIFICATE_PASSWORD` | `.p12` 证书密码 |
| `LANVIA_MAC_SIGN_IDENTITY` | `codesign` 使用的证书名称 |
| `LANVIA_MAC_KEYCHAIN_PASSWORD` | CI 临时钥匙串密码，可选 |
| `LANVIA_APPLE_ID` | Apple Developer 账号 |
| `LANVIA_APPLE_TEAM_ID` | Apple Team ID |
| `LANVIA_APPLE_APP_PASSWORD` | App-specific password |

官方标签发布需要配置 Developer ID 签名和 Apple 公证 Secrets。流水线会验证应用和磁盘镜像的公证票据。未配置 Secrets 的手动测试构建可以生成 ad-hoc 签名包。

创建发布版本：

```sh
git tag v0.7.0
git push origin v0.7.0
```

也可以在 GitHub Actions 页面手动运行工作流。构建产物会上传到 Actions artifact。推送标签时，工作流会创建 GitHub Release 并附加产物。

## 项目结构

```text
cmd/lanvia-server/       服务端、管理后台 API、配对和中继
cmd/lanvia/              macOS、Windows、Linux 客户端和 CLI
internal/topology/       客户端与后台共用的拓扑图
internal/dashboard/      管理后台页面和 Markdown 文档
internal/tunnel/         UDP 直连、探测和数据通道
deploy/                  Docker、Caddy 和 Compose 配置
packaging/               Linux、macOS 和 Windows 打包资源
scripts/                 发布包和镜像构建脚本
```

## 许可证

Lanvia 使用 MIT License 发布，详见 [LICENSE](LICENSE)。Caddy、WireGuard 相关组件和其他依赖分别遵循各自的许可证。
