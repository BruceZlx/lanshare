# LanShare · 局域网互传

[![Release](https://img.shields.io/github/v/release/BruceZlx/lanshare?label=%E4%B8%8B%E8%BD%BD&color=4f8cff)](https://github.com/BruceZlx/lanshare/releases/latest)
[![Platform](https://img.shields.io/badge/platform-Windows%20%7C%20macOS%20%7C%20Linux-8b5cf6)](https://github.com/BruceZlx/lanshare/releases)

**LanShare** 是一个纯局域网（LAN）点对点文件互传工具，专为 Windows / macOS 双持或多设备用户设计：
同一 Wi-Fi / 网线下的设备**自动互相发现**，网页里拖入文件即可秒传到另一台设备，**不经过任何云服务器、不上传互联网**。

- ✅ **自动发现**：基于 mDNS（Bonjour）广播，无需输入 IP
- ✅ **跨平台**：Windows、macOS、Linux 单文件可执行程序，无任何依赖
- ✅ **高速传输**：点对点直连，速度上限即局域网带宽（千兆有线约 110 MB/s）
- ✅ **文件夹整体发送**：保留目录结构
- ✅ **文本直传与一键复制**：可直接发送文本/链接/代码片段，接收方支持"接受并复制"或随时一键复制到剪贴板
- ✅ **接收确认**：默认需对方点击"接受"（类似 AirDrop），也可开启自动接收
- ✅ **传输进度、历史持久化与快捷定位**：SSE 实时推送 + P2P 长轮询秒级响应、`.part` 临时文件原子落盘、重名保护、历史持久化以及一键在访达/资源管理器中定位已收文件
- ✅ **端到端 TLS 1.3 加密与 TOFU 信任校验**：设备间所有信令、文件流与文本均走 TLS 1.3 + Ed25519 证书指纹钉扎（按指纹隔离连接池 + 本地持久化信任表防伪造广播），支持可选传输口令（PIN），本机 Web 界面仍走 `127.0.0.1` 免证书警告
- ✅ **本机管理面与局域网隔离**：设置、历史、确认、文件定位等管理接口严格仅限本机访问并防 CSRF（Origin / Sec-Fetch-Site）/ DNS Rebinding，接收目录由 `os.OpenRoot` 内核级防目录逃逸
- ✅ **终端模式**：启动时可选，全程在终端收发文件（向导发送、y/n 接收、实时进度条）
- ✅ **命令行发送**：`lanshare send -to 设备名 文件...` 方便脚本调用

## 快速开始

### 1. 一键安装（推荐）

自动下载最新版、安装到本地并配置好 PATH，装完直接敲 `lanshare` 即可使用：

**macOS / Linux**（Terminal 里执行）：

```bash
curl -fsSL https://raw.githubusercontent.com/BruceZlx/lanshare/main/install.sh | bash
```

**Windows**（PowerShell 里执行）：

```powershell
irm https://raw.githubusercontent.com/BruceZlx/lanshare/main/install.ps1 | iex
```

安装明细：

| | 安装位置 | PATH 配置 |
|---|---|---|
| macOS / Linux | `~/.local/bin/lanshare` | 自动写入 `.zshrc` / `.bashrc` / `.profile` |
| Windows | `%LOCALAPPDATA%\LanShare\lanshare.exe` | 自动写入用户 PATH（注册表） |

安装完成后**新开一个终端窗口**，运行 `lanshare` 即可（macOS 上脚本已自动解除 quarantine，不会再被 Gatekeeper 拦截）。

### 2. 手动下载运行

到 [Releases](https://github.com/BruceZlx/lanshare/releases/latest) 下载对应平台的压缩包：

| 平台 | 文件 |
|---|---|
| Apple Silicon (M1/M2/M3/M4) | `lanshare-*-darwin-arm64.tar.gz` |
| Intel Mac | `lanshare-*-darwin-amd64.tar.gz` |
| Windows 64 位 | `lanshare-*-windows-amd64.zip` |
| Linux 64 位 | `lanshare-*-linux-amd64.tar.gz` |
| Linux ARM64（树莓派等） | `lanshare-*-linux-arm64.tar.gz` |

解压后运行 `lanshare`（Windows 为 `lanshare.exe`），会自动打开浏览器进入传输页面。

> **macOS 首次运行**：如果下载的二进制被 Gatekeeper 拦截，执行
> `xattr -d com.apple.quarantine lanshare` 后再运行。
> **Windows 首次运行**：Windows 防火墙弹窗请勾选"专用网络"并允许访问。

### 3. 用 Go 自行编译

```bash
go install github.com/BruceZlx/lanshare@latest
lanshare
```

或从源码构建：

```bash
git clone https://github.com/BruceZlx/lanshare.git
cd lanshare
go build -o lanshare .
```

## 使用方法

1. **两台设备都运行 LanShare**（确保连的是同一个局域网）
2. 启动时选择使用方式：**[1] Web 页面**（浏览器拖拽传输）或 **[2] 终端模式**（在当前终端直接收发）
3. 各自浏览器会打开 `http://127.0.0.1:8612`
4. 在"附近设备"列表点击要发送到的设备
5. 把文件/文件夹拖进发送区，点击发送
6. 对方页面会弹出传输请求 → 点"接受"，文件即保存到对方 `下载/LanShare` 目录

也可以用子命令跳过询问：`lanshare web` 直接进 Web 模式，`lanshare term` 直接进终端模式。

从 v1.3.1 起，Release 压缩包内含三个可执行文件，按习惯取用（一键安装会全部装好）：

| 文件 | 行为 |
|---|---|
| `lanshare` | 启动时询问 Web / 终端模式 |
| `lanshare-term` | 启动即进终端模式（免询问） |
| `lanshare-web` | 启动即进 Web 模式（免询问，自动开浏览器） |

找不到设备时（部分路由器开启 AP 隔离会屏蔽 mDNS 广播）：在"附近设备"卡片底部输入对方 `IP:端口` 手动连接。
本机地址可在"设置"里查看。

### 终端模式

不习惯浏览器？启动时选 `2`（或运行 `lanshare term`）即可全程在终端收发：

```
──────────────────────────────────────────────────
 LanShare 终端模式 · 本机「Bruces-Mac」
 接收目录: /Users/bruce/Downloads/LanShare
 输入 help 查看命令，q 退出
──────────────────────────────────────────────────
lanshare> list
附近设备:
  1. Windows-PC  192.168.0.5:8612  (windows/amd64)
lanshare> send
选择目标设备: … 文件/文件夹路径: …
发送 [████████████████░░░░░░░░] 68.3% 75.1 MB/110 MB 42 MB/s

📥 收到来自「Windows-PC」的传输请求：report.pdf（2.4 MB）
   输入 y 接收 / n 拒绝
```

命令：`list` 设备列表 · `send` 发送文件 · `text` 发送文本 ·
`y`/`n` 接收/拒绝 · `c`/`copy` 接收并复制或复制最近收到的文本 · `add <ip:端口>` 手动连接 · `trust <设备>` 确认新指纹 · `hist` 历史 · `info` 本机信息 · `q` 退出。
传输带实时进度条与速度显示，接收同样有进度。

### 命令行一次性发送（可选）

```bash
# 按设备名发送文件
lanshare send -to "Bruce的Mac" 报告.pdf 照片/

# 直接发送纯文本（支持 -pin 指定口令）
lanshare send -to "Bruce的Mac" -pin 1234 -text "https://example.com"

# 按 IP 发送
lanshare send -to 192.168.1.5 movie.mkv
```

## 端口与防火墙

| 用途 | 协议/端口 |
|---|---|
| 网页与文件传输（TCP） | `8612`（被占用时自动顺延，可在设置/启动参数修改） |
| 设备发现 mDNS（UDP） | `5353`（系统标准端口） |

Windows 首次运行允许"专用网络"访问即可；macOS 首次运行会在"允许传入连接"弹窗中点允许。

## 常见问题

**搜索不到对方设备？**
- 确认两台设备在同一局域网（同一 Wi-Fi / 路由器），且未开启路由器 AP 隔离
- 公司/校园网常屏蔽组播，改用"IP:端口 手动连接"
- 确认双方程序都在运行

**传输速度是多少？**

LanShare 是设备间点对点直传，没有中转服务器，速度上限就是局域网带宽本身（软件开销很小，千兆有线可跑满）。常见环境实测参考：

| 网络环境 | 参考速度 |
|---|---|
| 千兆有线（网线直连路由器） | 105–112 MB/s（跑满） |
| Wi-Fi 6（5 GHz，近距离信号好） | 60–90 MB/s |
| Wi-Fi 5（5 GHz） | 30–60 MB/s |
| Wi-Fi（2.4 GHz） | 5–15 MB/s |

想跑更快：优先用网线或 5 GHz Wi-Fi；两台设备离路由器近一点；传输时避免同时进行视频会议等大流量任务。

**传输的数据加密吗？**
**全程加密。** 设备间所有传输（文件、文本、控制信令）均强制使用 **TLS 1.3** 加密，并为每台设备自动生成持久化 Ed25519 证书与安全指纹（可在设置和设备列表中核对防中间人），支持按需设置**传输口令（PIN）**保护。同时，Web 管理界面和配置/历史接口严格隔离在 `127.0.0.1` 本机回环并校验 Host/Origin，防止同网段其他主机或恶意网页越权访问。

**配置和接收的文件在哪里？**
- 配置：`%AppData%/lanshare/config.json`（Windows）、`~/Library/Application Support/lanshare/config.json`（macOS）
- 接收目录：默认 `下载/LanShare`，可在"设置"中修改

## 技术实现

- 单个 Go 二进制：单端口协议分流（本机 HTTP + P2P TLS 1.3）+ mDNS 广播/发现（[grandcat/zeroconf](https://github.com/grandcat/zeroconf)）+ 自有 UDP 广播发现（双通道，互为备份，兼容 IPv6 与 `100.64.0.0/10` 虚拟局域网）
- Web UI 内嵌于二进制（`go:embed`），通过 SSE（`/api/events`）实时更新状态，P2P 确认支持长轮询秒级响应
- 发送端浏览器 → 本机服务 → 对方服务，multipart 流式转发，不落临时盘
- 接收端严格校验已确认的文件清单与总大小，基于 `os.OpenRoot` 先写 `.part` 临时文件再原子落盘，失败自动清理残留

```
浏览器(拖文件) ──multipart──▶ 本机 LanShare ──TLS 1.3 流式转发──▶ 对方 LanShare ──▶ .part 原子落盘 + 通知
        ▲                  │  mDNS: _lanshare._tcp + UDP 广播(:8612)            │
        └──────── Web UI(设备列表/进度/历史/设置) ◀──────── SSE 实时推送 ──────────┘
```

## 开发与发布

本地交叉编译所有平台（产物在 `dist/`）：

```bash
scripts/build-release.sh v1.x.x
```

打 tag 发布：`git tag v1.x.x && git push origin v1.x.x`。

如需 GitHub Actions 自动构建发布，把 `scripts/release.yml` 复制到
`.github/workflows/release.yml`（要求登录令牌具有 `workflow` 权限）：

```bash
mkdir -p .github/workflows && cp scripts/release.yml .github/workflows/release.yml
```

## License

[MIT](LICENSE)
