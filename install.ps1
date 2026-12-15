# LanShare 一键安装脚本（Windows）
# 用法（在 PowerShell 中执行）:
#   irm https://raw.githubusercontent.com/BruceZlx/lanshare/main/install.ps1 | iex
#
# 做了什么:
#   1. 从 GitHub Release 下载最新 Windows 版并校验 SHA-256 哈希
#   2. 安装到 %LOCALAPPDATA%\LanShare（无需管理员权限）
#   3. 自动写入用户 PATH（注册表，对新开的终端生效）
#   4. 当前会话立即可用，安装完成后自动清理临时目录
$ErrorActionPreference = "Stop"

# 老版本 PowerShell 启用 TLS 1.2
try { [Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12 } catch {}
$ProgressPreference = "SilentlyContinue"   # 大幅加快 Invoke-WebRequest 下载

$Repo = "BruceZlx/lanshare"

function Say($msg) { Write-Host "===> $msg" -ForegroundColor Green }

Say "获取最新版本..."
$rel = Invoke-RestMethod -Uri "https://api.github.com/repos/$Repo/releases/latest"
$ver = $rel.tag_name
$asset = $rel.assets | Where-Object { $_.name -like "*windows-amd64.zip" } | Select-Object -First 1
if (-not $asset) { throw "没有找到 Windows 版本的下载文件（$ver）" }
$checksumAsset = $rel.assets | Where-Object { $_.name -eq "checksums.txt" } | Select-Object -First 1

$tmp = Join-Path $env:TEMP "lanshare-install-$ver-$([guid]::NewGuid().ToString('N').Substring(0,8))"
New-Item -ItemType Directory -Path $tmp | Out-Null

try {
    $zip = Join-Path $tmp $asset.name
    Say "下载 $($asset.name) ..."
    Invoke-WebRequest -Uri $asset.browser_download_url -OutFile $zip

    if ($checksumAsset) {
        $csPath = Join-Path $tmp "checksums.txt"
        Invoke-WebRequest -Uri $checksumAsset.browser_download_url -OutFile $csPath
        $expectedLine = Get-Content $csPath | Where-Object { $_ -match ("(^|\s)\*?" + [regex]::Escape($asset.name) + "$") } | Select-Object -First 1
        if ($expectedLine) {
            $expectedHash = ($expectedLine -split '\s+')[0].ToLowerInvariant()
            $actualHash = (Get-FileHash -Path $zip -Algorithm SHA256).Hash.ToLowerInvariant()
            if ($actualHash -ne $expectedHash) {
                throw "SHA-256 校验失败（期望 $expectedHash，实际 $actualHash）"
            }
            Say "SHA-256 校验通过"
        }
    }

    Say "解压并安装..."
    Expand-Archive -Path $zip -DestinationPath $tmp -Force

    $installDir = Join-Path $env:LOCALAPPDATA "LanShare"
    New-Item -ItemType Directory -Path $installDir -Force | Out-Null
    foreach ($name in @("lanshare.exe", "lanshare-term.exe", "lanshare-web.exe")) {
        $src = Join-Path $tmp $name
        if (Test-Path $src) {
            $dst = Join-Path $installDir $name
            if (Test-Path $dst) {
                try { Remove-Item $dst -Force -ErrorAction Stop }
                catch { throw "无法覆盖 $dst（lanshare 可能正在运行），请先关闭后重试" }
            }
            Move-Item -Force $src $dst
        }
    }
    $exe = Join-Path $installDir "lanshare.exe"
    if (-not (Test-Path $exe)) { throw "解压后没有找到 lanshare.exe" }

    # 写入用户 PATH（新开终端生效）
    $userPath = [Environment]::GetEnvironmentVariable("Path", "User")
    if ($userPath -split ";" -notcontains $installDir) {
        [Environment]::SetEnvironmentVariable("Path", "$installDir;$userPath", "User")
        Say "已加入用户 PATH: $installDir"
    } else {
        Say "PATH 已包含 $installDir"
    }

    # 当前会话立即可用
    if ($env:Path -split ";" -notcontains $installDir) { $env:Path = "$installDir;$env:Path" }

    Say "安装完成: $(& $exe -version)"
    Write-Host ""
    Write-Host "现在可以直接使用（建议新开一个终端窗口）:" -ForegroundColor Yellow
    Write-Host "  lanshare          启动（交互选择 Web / 终端模式）"
    Write-Host "  lanshare-term     启动即进终端模式（免询问）"
    Write-Host "  lanshare-web      启动即进 Web 模式（免询问，自动开浏览器）"
    Write-Host "  lanshare send -to <设备名|IP[:端口]> 文件...   一次性发送"
    Write-Host ""
    Write-Host "卸载: 删除 $installDir 并从用户 PATH 中移除该目录。"
} finally {
    if (Test-Path $tmp) {
        Remove-Item $tmp -Recurse -Force -ErrorAction SilentlyContinue
    }
}
