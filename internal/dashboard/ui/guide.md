# Lanvia 使用文档

Lanvia 支持局域网直连和自托管私有网络。服务器模式通过服务器地址和 6 位数字配对码加入网络。

服务器地址为 `$LANVIA_SERVER_URL`。从管理后台打开本教程或下载 Markdown 时，地址和端口由运行中的服务自动填入。随安装包附带的通用文档使用环境变量，按实际情况设置后再执行涉及服务器地址的命令。

## 在公网 Linux 服务器自托管

Lanvia 的服务端镜像包含管理后台、HTTPS 入口、UDP 发现和中继。每台 VPS 运行一个容器。管理后台的客户端下载链接指向 [GitHub Releases](https://github.com/chenyuntaot/Lanvia/releases/latest)。

### 1. 准备 VPS、域名和端口

准备一台能从公网访问、装有 Docker Engine 的 Linux VPS。在 VPS 上运行 **`uname -m`** 查看架构，运行 **`sudo docker version`** 检查 Docker。安装步骤可参考 [Docker 官方文档](https://docs.docker.com/engine/install/)。

可使用域名或公网 IPv4。使用域名时，将 DNS `A` 记录指向 VPS 的公网 IPv4。如果已有 `AAAA` 记录，也要确认它指向可访问这台 VPS 的 IPv6 地址。

下面的部署和上传命令默认使用教程顶部的服务器地址。为另一台 VPS 部署时，可在执行命令的终端设置 `LANVIA_DEPLOY_URL` 为新服务器的完整 HTTPS 地址。首次部署可直接使用离线文档，并在本地和 VPS 上各自设置该变量。

在云安全组和服务器防火墙上放行相应端口，保留你用来管理 VPS 的 SSH 规则。

| 入站端口 | 用途 |
| --- | --- |
| TCP 80 | HTTP 跳转和证书签发验证。HTTPS 使用 80 时也通过此端口访问后台和中继。 |
| TCP 443 | HTTPS 使用默认端口时，通过此端口访问后台、客户端 API 和中继。 |
| UDP 3478 | 发现设备的公网 UDP 端点，帮助建立直连。不可用时仍可走 HTTPS 中继。 |

### 2. 上传并导入镜像

选择 `lanvia-image-linux-amd64.tar.gz`（`x86_64`）或 `lanvia-image-linux-arm64.tar.gz`（`aarch64`）。在本机的镜像下载目录执行，按提示输入 VPS 的 SSH 用户名和架构。地址会自动取自上面的 HTTPS 配置。

```sh
(
    lanvia_url="$LANVIA_DEPLOY_URL"
    if [ -z "$lanvia_url" ]; then
        lanvia_url="${LANVIA_SERVER_URL:?请设置 LANVIA_SERVER_URL}"
    fi
    lanvia_host=${lanvia_url#https://}
    lanvia_host=${lanvia_host%/}
    case "$lanvia_host" in
        *:[0-9]|*:[0-9]*[0-9]) lanvia_host=${lanvia_host%:*} ;;
    esac

    printf 'VPS 的 SSH 用户名：'
    IFS= read -r lanvia_user
    printf 'VPS 架构（amd64 / arm64）：'
    IFS= read -r lanvia_arch
    case "$lanvia_arch" in amd64|arm64) ;; *) exit 1 ;; esac

    lanvia_ssh_host=${lanvia_host#\[}
    lanvia_ssh_host=${lanvia_ssh_host%\]}
    scp "lanvia-image-linux-$lanvia_arch.tar.gz" "$lanvia_user@$lanvia_host:~/" &&
        ssh -l "$lanvia_user" -- "$lanvia_ssh_host"
)
```

在 VPS 上导入镜像，命令会按当前 VPS 的架构选择文件。

```sh
(
    case "$(uname -m)" in
        x86_64) lanvia_arch=amd64 ;;
        aarch64) lanvia_arch=arm64 ;;
        *) printf '%s\n' '此架构没有对应的服务端镜像。' >&2; exit 1 ;;
    esac
    sudo docker load -i "$HOME/lanvia-image-linux-$lanvia_arch.tar.gz" &&
        sudo docker image ls lanvia-server
)
```

如果从源码制作镜像，在源码根目录运行 **`sh scripts/release.sh`**，再运行适合服务器架构的 **`sh scripts/image.sh amd64`** 或 **`sh scripts/image.sh arm64`**。构建需要 Docker、Go 1.26，以及 curl、shasum、tar、unzip、zstd 和 NSIS（`makensis`）。装有新版 Xcode 的 Mac 还会构建 macOS 应用包。生成的镜像文件在 `dist/`。

### 3. 设置初始管理员密码

在 VPS 上用 Bash 执行下面的命令。输入隐藏，密码保存在由 root 持有的文件中。初始用户名是 `admin`。

```bash
mkdir -p ~/lanvia
cd ~/lanvia
sudo -v
read -rsp '设置初始管理员密码：' lanvia_password
printf '\n'
if [ -n "$lanvia_password" ]; then
    printf '%s\n' "$lanvia_password" | sudo sh -c 'umask 077; cat > .admin-password'
fi
unset lanvia_password
sudo test -s .admin-password && sudo chmod 600 .admin-password
```

### 4. 启动容器并验证 HTTPS

在 `~/lanvia` 中执行。命令根据 HTTPS 地址设置容器的域名和端口映射。单容器入口支持默认的 443 和显式的 80。若使用其他外部端口，请在你自己的 HTTPS 反向代理中配置入口，并给 Lanvia 配置相同的公开 URL。镜像标签以导入时显示的版本为准。

```sh
(
    lanvia_url="$LANVIA_DEPLOY_URL"
    if [ -z "$lanvia_url" ]; then
        lanvia_url="${LANVIA_SERVER_URL:?请设置 LANVIA_SERVER_URL}"
    fi

    case "$lanvia_url" in
        https://*) lanvia_host=${lanvia_url#https://} ;;
        *) printf '%s\n' '请使用完整的 HTTPS 地址。' >&2; exit 1 ;;
    esac
    lanvia_host=${lanvia_host%/}
    case "$lanvia_host" in
        *:80) set -- -e ABILO_URL_PORT=:80 -p 80:8082 ;;
        *:443) set -- -p 80:8081 -p 443:8443 ;;
        *:*) printf '%s\n' '内置 HTTPS 入口支持域名或 IPv4，端口为 443 或 80。' >&2; exit 1 ;;
        *) set -- -p 80:8081 -p 443:8443 ;;
    esac

    sudo docker run -d --name lanvia --restart unless-stopped \
        --read-only --cap-drop ALL --security-opt no-new-privileges \
        -e "ABILO_DOMAIN=${lanvia_host%%:*}" "$@" -p 3478:3478/udp \
        -v lanvia-data:/data -v lanvia-certificates:/certificates \
        --mount "type=bind,src=$PWD/.admin-password,dst=/run/secrets/lanvia-admin,readonly" \
        lanvia-server:0.7.0
)
```

Caddy 会在容器中申请和续签证书。用 **`sudo docker logs --tail 100 lanvia`** 查看 Lanvia 和证书日志。在另一台能上网的设备上执行以下命令，成功时应输出 `204`。验证新 VPS 时，也可以在执行命令的终端设置 `LANVIA_DEPLOY_URL`。

```sh
(
    lanvia_url="$LANVIA_DEPLOY_URL"
    if [ -z "$lanvia_url" ]; then
        lanvia_url="${LANVIA_SERVER_URL:?请设置 LANVIA_SERVER_URL}"
    fi
    curl --fail --silent --show-error -o /dev/null -w '%{http_code}\n' \
        "${lanvia_url%/}/healthz"
)
```

打开教程顶部的服务器地址，用 `admin` 和刚设置的密码登录。可在「账号设置」修改用户名和密码，再从「客户端下载」安装客户端，从「设备配对」生成配对码。

证书暂不可用时，检查域名解析、端口占用和云安全组，再查看 **`sudo docker logs lanvia`**。容器出现重启循环时，检查密码文件和 `ABILO_DOMAIN`。

### 开机恢复与版本升级

在使用 systemd 的 VPS 上运行 **`sudo systemctl enable --now docker`**。使用 `unless-stopped` 启动的容器会随 Docker 恢复运行，手动停止的容器可用 **`sudo docker start lanvia`** 恢复。

升级前备份 `.admin-password` 和两个数据卷。账号、设备记录和固定 IP 保存在 `lanvia-data`，HTTPS 证书保存在 `lanvia-certificates`。按上面的导入步骤加载新版镜像，执行 **`sudo docker stop lanvia`** 和 **`sudo docker rm lanvia`**，然后使用原启动命令和数据卷，只把镜像标签换成新版。

从旧版多容器 Compose 部署迁移时，可将原来的 `abilo_dashboard_state` 挂到 `/data`，`abilo_caddy_data` 挂到 `/certificates`。先备份数据并停止旧 Lanvia 服务以释放端口，再用同一域名和密码文件启动新容器。

## 快速开始

1. **安装客户端。** 在发起连接和接收连接的两台电脑上，从管理后台的[客户端下载](#downloads)选择对应的系统和架构。
2. **分别配对。** 在[设备配对](#pairing)页复制服务器地址，并为每台电脑分别生成配对码。将地址和配对码填入客户端。每个配对码可用一次，15 分钟后失效。
3. **确认在线。** 在[设备](#devices)页找到两台电脑。确认它们在线，复制目标电脑的 Lanvia 固定 IP，并记下它的 SSH 端口。

### 局域网直连

两台设备位于同一个局域网时，可以跳过公网服务器，直接通过客户端完成配对。

1. 在两台设备上启动 Lanvia，并打开「局域网直连」。
2. 在接收连接的设备上点击「生成配对码」。
3. 在发起连接的设备中选择发现的目标设备，输入对方生成的配对码。
4. 点击「配对并连接」。成功后，两台设备会保存彼此的身份，之后在同一局域网中自动恢复连接。

两种模式分别保存配对。已配对服务器可在「设置」中切回，局域网配对可从「局域网直连」中恢复。

局域网直连需要同一 IPv4 网段。如果系统防火墙限制入站，允许当前局域网访问 TCP 3479（加密配对）、UDP 3479（发现）和 UDP 3480（隧道）。部分访客 Wi-Fi 会隔离设备，同一 Wi-Fi 名称下也可能无法发现。

## macOS

1. 下载并打开通用版 `Lanvia-macOS.dmg`，将 `Lanvia.app` 拖到「应用程序」再打开。
2. 在「网络权限」引导里点「继续授权」，按系统提示完成验证。
3. 点「配对设备」，填入服务器地址和配对码。可用 `⌘V` 或点「粘贴」。等本机显示「已连接」后，从设备列表复制目标 IP。
4. 关闭窗口后连接会继续运行。点菜单栏的 Lanvia 图标可再次打开窗口，选择「退出 Lanvia」结束连接。

如果两台 Mac 在同一局域网，可以从「局域网直连」页面配对，不需要填写服务器地址。

如果要连进这台 Mac，打开「系统设置 → 通用 → 共享 → 远程登录」，设置哪些用户可以登录。参见 [Apple 远程登录指南](https://support.apple.com/zh-cn/guide/mac-help/mchlp1066/mac)。

## Windows

1. 在「设置 → 系统 → 系统信息」查看系统类型，下载 x64 或 ARM64 版 EXE 安装器。运行安装器，完成后从开始菜单打开 Lanvia。
2. 在「网络权限」引导里点「继续授权」，再在 Windows 用户账户控制弹窗中授权。Windows 桌面版需要 Microsoft Edge WebView2 Runtime。
3. 点「配对设备」，填入服务器地址和配对码。等本机显示「已连接」后，从设备列表复制目标 IP。
4. 关闭窗口后连接会继续运行。点任务栏通知区域的 Lanvia 图标可再次打开窗口。

如果两台 Windows 设备在同一局域网，可以从「局域网直连」页面配对，不需要填写服务器地址。

如果要连进这台电脑，从 Windows 的「可选功能」安装 OpenSSH 服务器，再以管理员身份打开 PowerShell，启动 SSH 服务并设为自动启动。

```powershell
Start-Service sshd
Set-Service -Name sshd -StartupType Automatic
```

若 Windows 终端找不到 `ssh` 命令，在「可选功能」中安装 OpenSSH 客户端。参见 [Microsoft OpenSSH 配置指南](https://learn.microsoft.com/zh-cn/windows-server/administration/openssh/openssh_install_firstuse)。

## Linux 桌面版

1. 在管理后台的[客户端下载](#downloads)选择发行版和架构，进入下载目录执行对应的安装命令。

   | 发行版 | 桌面包 | x86_64 安装命令 |
   | --- | --- | --- |
   | Ubuntu 24.04 / 提供 GTK 4 和 WebKitGTK 6 的 Debian 系统 | DEB | **`sudo apt install ./lanvia-desktop-linux-amd64.deb`** |
   | Fedora 44 | RPM | **`sudo dnf install ./lanvia-desktop-linux-amd64.rpm`** |
   | openSUSE Tumbleweed | RPM | **`sudo zypper install ./lanvia-desktop-linux-amd64.rpm`** |
   | Arch Linux | PKG.TAR.ZST | **`sudo pacman -U ./lanvia-desktop-linux-amd64.pkg.tar.zst`** |

   DEB 和 RPM 同时提供 ARM64 版本，把文件名里的 `amd64` 换成 `arm64`。Arch Linux 桌面包提供 x86_64 版本。桌面环境需要 GTK 4、WebKitGTK 6 和 Polkit 授权代理。其他发行版可使用下方的命令行包。

2. 从应用启动器打开 Lanvia。在「网络权限」引导里点「继续授权」，在系统弹窗输入管理员凭据，然后注销并重新登录桌面。系统会将当前用户加入 `lanvia` 组。如果桌面没有提供授权弹窗，可以从本机终端运行 **`sudo usermod -aG lanvia "$USER"`**，再重新登录。
3. 从「设置」输入服务器地址和配对码，点击「配对并连接」。如果这台机器已按命令行教程完成配对，桌面版会读取同一台机器的后台服务状态与固定 IP。
4. 关闭窗口后，后台继续连接。可以从系统托盘或应用启动器重新打开 Lanvia。应用中的「断开连接」会停止连接并保留配对。

Linux 桌面版也支持「局域网直连」，会自动搜索同一局域网内打开 Lanvia 的设备。

桌面包安装时会启用 `lanvia-agent` 开机自启。如果应用提示后台服务不可用，可以运行 **`systemctl status lanvia-agent`** 查看状态，或用 **`sudo systemctl enable --now lanvia-agent`** 启动。使用新版桌面包后，CLI 也可继续操作同一个服务。

## Linux 命令行

Linux 客户端可在无图形界面的机器上运行。以下使用 systemd，命令行包支持 x86_64 和 ARM64。Linux 客户端可以安装在发起连接的电脑上，也可以安装在准备通过 SSH 访问的目标机上。

### 1. 选择架构并安装

先确认系统架构、PID 1 是否为 systemd，以及 TUN 设备是否存在。若缺少 `/dev/net/tun`，可在支持 TUN 的 Linux 主机上尝试 **`sudo modprobe tun`**。如果运行在容器里，由宿主机提供 TUN 设备和 `CAP_NET_ADMIN`。

```sh
uname -m
ps -p 1 -o comm=
ls -l /dev/net/tun
```

可以从终端直接下载并安装。ARM64 主机将下方的 `amd64` 换成 `arm64`。

先用系统的软件包管理器安装 `ip`、CA 证书和 SSH 客户端。

| 发行版 | 命令 |
| --- | --- |
| Debian / Ubuntu | **`sudo apt install iproute2 openssh-client ca-certificates`** |
| Fedora | **`sudo dnf install iproute openssh-clients ca-certificates`** |
| openSUSE Tumbleweed | **`sudo zypper install iproute2 openssh-clients ca-certificates`** |
| Arch Linux | **`sudo pacman -S iproute2 openssh ca-certificates`** |

```sh
arch=amd64
curl -fLO "https://github.com/chenyuntaot/Lanvia/releases/latest/download/lanvia-linux-$arch.tar.gz" &&
tar -xzf "lanvia-linux-$arch.tar.gz" &&
cd "lanvia-linux-$arch" &&
sudo install -m 0755 lanvia /usr/local/bin/lanvia
```

### 2. 首次配对

在管理后台的「设备配对」页为这台机器生成一个配对码，再运行下面的命令。命令已使用教程顶部的服务器地址。配对码有效期为 15 分钟，每台机器分别生成。

```sh
sudo lanvia join "${LANVIA_SERVER_URL:?请设置 LANVIA_SERVER_URL}" -
```

如果 sudo 要求验证，先输入本机密码。看到 Lanvia 的提示后，粘贴配对码并按回车提交。输入时配对码保持隐藏，按 `Ctrl+C` 可取消。使用 `sudo` 配对可让命令和系统服务共用 `/var/lib/abilo/standalone.json`。此文件包含设备凭据，备份时应妥善保管。

### 3. 启动后台服务并设为开机自启

在解压后的目录执行。服务会在后台保持连接，退出 SSH 终端后仍运行。联网后会自动使用已保存的配对凭据。

```sh
sudo install -m 0644 lanvia-agent.service /etc/systemd/system/lanvia-agent.service
sudo systemctl daemon-reload
sudo systemctl enable --now lanvia-agent.service
systemctl is-enabled lanvia-agent.service
systemctl is-active lanvia-agent.service
sudo lanvia status
```

看到 `enabled` 和 `active` 后，在 **`sudo lanvia status`** 中核对本机固定 IP 和设备表中的「在线」状态。设备表也会显示 SSH 端口、路径、延迟、客户端版本和最后在线时间。首次同步需要稍等片刻。以后重启 Linux，运行同样的检查即可验证自动恢复。

如果系统使用其他 init，配对后可先用 **`sudo lanvia agent`** 在前台运行，按 `Ctrl+C` 退出。需要后台运行和开机自启时，将 `/usr/local/bin/lanvia agent` 配置为该系统的服务，并赋予创建 TUN 网卡所需的权限。

### 日常操作

| 命令 | 用途 |
| --- | --- |
| **`sudo lanvia status`** | 查看本机固定 IP、服务和其他设备的状态 |
| **`sudo lanvia disconnect`** | 断开连接并记住断开状态，配对凭据保留 |
| **`sudo lanvia connect`** | 使用已保存的配对凭据重新连接 |
| **`sudo systemctl stop lanvia-agent.service`** | 停止后台服务，保留开机自启设置 |
| **`sudo systemctl start lanvia-agent.service`** | 立即启动后台服务 |
| **`sudo systemctl restart lanvia-agent.service`** | 重启后台服务，例如更新客户端之后 |
| **`sudo systemctl disable --now lanvia-agent.service`** | 停止服务并取消开机自启 |
| **`sudo journalctl -u lanvia-agent.service -n 50 --no-pager`** | 查看最近 50 条服务日志 |

服务显示 `active` 但设备离线时，先看日志。如果提示待配对，按「首次配对」运行对应命令。如果曾手动断开，运行 **`sudo lanvia connect`**。若日志提示 TUN、配置网卡或权限错误，检查 `/dev/net/tun` 和 `iproute2`，修复后重启服务。

### Linux 命令行局域网直连

Linux 命令行客户端也可以跳过公网服务器。目标设备需要先启动 `lanvia-agent`，再生成局域网配对码：

```sh
sudo lanvia local-code
```

在发起连接的设备上，使用目标设备的局域网 IPv4 地址和配对码：

```sh
printf '目标设备的局域网 IPv4：'
IFS= read -r lanvia_peer
sudo lanvia local-pair "$lanvia_peer" -
sudo lanvia status
```

在终端提示中粘贴配对码。配对记录保存在 `/var/lib/abilo/standalone.json.lan`，原有服务器配对保留。两端的 `lanvia-agent` 保持运行时，回到同一局域网会自动尝试恢复连接。用 **`sudo lanvia server-connect`** 切回已配对的服务器，用 **`sudo lanvia local-connect`** 切回局域网。

### 4. 允许其他设备通过 SSH 连进这台 Linux

在目标 Linux 上安装并启用 OpenSSH 服务。在 Debian 和 Ubuntu 上服务名是 `ssh.service`。

```sh
sudo apt install openssh-server
sudo systemctl enable --now ssh.service
systemctl is-active ssh.service
sudo ss -lntp
```

用上一段命令的输出核对 SSH 端口是否在监听。默认使用 22。如果使用其他端口，执行下面的命令，按提示输入实际端口以同步设备列表。实际监听配置由 OpenSSH 管理。参见 [Ubuntu OpenSSH 配置指南](https://ubuntu.com/server/docs/how-to/security/openssh-server/)。

```sh
printf '本机 SSH 端口：'
IFS= read -r lanvia_ssh_port
sudo lanvia ssh-port "$lanvia_ssh_port"
```

如果目标机使用 UFW 并限制入站，先运行 **`ip -brief addr`** 查看 Lanvia 网卡名。下面的命令会询问网卡和 SSH 端口，并放行来自 Lanvia 私有网络的 SSH 流量。

```sh
printf 'Lanvia 网卡名：'
IFS= read -r lanvia_interface
printf '本机 SSH 端口：'
IFS= read -r lanvia_ssh_port
# 服务器组网
sudo ufw allow in on "$lanvia_interface" from 10.231.240.0/24 to any port "$lanvia_ssh_port" proto tcp
# 局域网直连
sudo ufw allow in on "$lanvia_interface" from 10.232.0.0/16 to any port "$lanvia_ssh_port" proto tcp
```

## 通过 SSH 连接

先在目标电脑上启用 SSH 服务。若防火墙启用了入站限制，允许来自 Lanvia 私有网络的流量访问 SSH 端口。

在发起连接的设备上打开终端。输入目标电脑的系统用户名，以及「设备」页上该电脑的固定 IP 和 SSH 端口。

macOS 或 Linux 终端

```sh
printf '目标用户名：'
IFS= read -r lanvia_ssh_user
printf '目标 Lanvia IP：'
IFS= read -r lanvia_ssh_ip
printf '目标 SSH 端口：'
IFS= read -r lanvia_ssh_port
ssh -p "$lanvia_ssh_port" -l "$lanvia_ssh_user" -- "$lanvia_ssh_ip"
```

Windows PowerShell

```powershell
$lanviaUser = Read-Host '目标用户名'
$lanviaIP = Read-Host '目标 Lanvia IP'
$lanviaPort = Read-Host '目标 SSH 端口'
ssh -p $lanviaPort -l $lanviaUser -- $lanviaIP
```

首次连接时，核对目标电脑的 SSH 主机指纹后再确认。完成 SSH 验证后，也可用同一组主机、端口和用户名配置编辑器的远程开发功能。

## 常见问题

### 断网后需要重新配对吗？

客户端会保存配对凭据。网络恢复后，连接会沿用原来的固定 IP。若本机处于手动断开状态，在客户端点「重新连接」，或在 Linux 运行 **`sudo lanvia connect`**。

### 设备在线，但 SSH 连不上

- 连接超时：核对目标固定 IP、SSH 端口和防火墙规则。
- 连接被拒绝：检查目标电脑的 SSH 服务是否运行，以及是否在所填端口监听。
- SSH 拒绝登录：核对目标电脑的系统用户名，以及用于 SSH 登录的密码或密钥。

### 直连和 VPS 中继有什么区别？

直连时，两台电脑直接传输数据。无法直连时，Lanvia 会通过公网服务器转发加密流量。两种路径都用同一个固定 IP 和 SSH 命令。

### 重装后怎么保留原来的固定 IP？

若本地凭据已丢失，到[设备](#devices)页找到原记录，点「恢复配对」，再在客户端使用生成的恢复配对码。恢复成功后，原凭据会失效。
