package main

import (
	"fmt"
	"log"
	"os/exec"
	"runtime"
	"strings"
)

// winNotifySem 限制 Windows 同时拉起的 PowerShell 通知进程数，避免高并发通知导致进程堆积。
var winNotifySem = make(chan struct{}, 2)

// sanitizeNotifyText 清洗通知文本中的控制字符，防止脚本注入或语法破坏。
func sanitizeNotifyText(s string) string {
	s = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\r' || r == '\t' {
			return ' '
		}
		if r < 32 || r == 127 {
			return -1
		}
		return r
	}, s)
	return truncateRunes(strings.TrimSpace(s), 200)
}

func escapeAppleScript(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `"`, `\"`)
	return s
}

func escapePowerShellSingle(s string) string {
	return strings.ReplaceAll(s, `'`, `''`)
}

// notifyUser 尽力弹出系统通知，失败时静默（不打断传输）。
func notifyUser(title, msg string) {
	title = sanitizeNotifyText(title)
	msg = sanitizeNotifyText(msg)
	switch runtime.GOOS {
	case "darwin":
		script := fmt.Sprintf(`display notification "%s" with title "%s" sound name "Glass"`,
			escapeAppleScript(msg), escapeAppleScript(title))
		if err := exec.Command("osascript", "-e", script).Run(); err != nil {
			log.Printf("[notify] %s: %s", title, msg)
		}
	case "windows":
		select {
		case winNotifySem <- struct{}{}:
		default:
			log.Printf("[notify] %s: %s", title, msg)
			return
		}
		// 使用单引号字面量，避免 $var / ` 引起的 PowerShell 注入。
		ps := fmt.Sprintf(`
Add-Type -AssemblyName System.Windows.Forms
Add-Type -AssemblyName System.Drawing
$n = New-Object System.Windows.Forms.NotifyIcon
$n.Icon = [System.Drawing.SystemIcons]::Information
$n.Visible = $true
$n.ShowBalloonTip(6000, '%s', '%s', [System.Windows.Forms.ToolTipIcon]::Info)
Start-Sleep -Seconds 7
$n.Dispose()
`, escapePowerShellSingle(title), escapePowerShellSingle(msg))
		cmd := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-Command", strings.TrimSpace(ps))
		if err := cmd.Start(); err != nil {
			<-winNotifySem
			log.Printf("[notify] %s: %s", title, msg)
		} else {
			go func() {
				defer func() { <-winNotifySem }()
				_ = cmd.Wait()
			}()
		}
	case "linux":
		if commandExists("notify-send") {
			if err := exec.Command("notify-send", "--app-name=LanShare", "--", title, msg).Run(); err == nil {
				return
			}
		}
		log.Printf("[notify] %s: %s", title, msg)
	default:
		log.Printf("[notify] %s: %s", title, msg)
	}
}
