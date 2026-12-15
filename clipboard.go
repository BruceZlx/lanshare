package main

import (
	"errors"
	"os/exec"
	"runtime"
	"strings"
)

// copyToClipboard 将文本写入系统剪贴板（零外部依赖，终端模式使用）。
func copyToClipboard(text string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("pbcopy")
	case "windows":
		// 显式将 PowerShell stdin 编码设为无 BOM UTF-8，确保中文/Unicode 在 GBK 代码页的 Windows 上不乱码。
		cmd = exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command",
			"[Console]::InputEncoding = [System.Text.UTF8Encoding]::new($false); Set-Clipboard -Value ([Console]::In.ReadToEnd())")
	default:
		switch {
		case commandExists("wl-copy"):
			cmd = exec.Command("wl-copy")
		case commandExists("xclip"):
			cmd = exec.Command("xclip", "-selection", "clipboard")
		case commandExists("xsel"):
			cmd = exec.Command("xsel", "--clipboard", "--input")
		default:
			return errors.New("未找到系统剪贴板工具（wl-copy/xclip/xsel）")
		}
	}
	cmd.Stdin = strings.NewReader(text)
	return cmd.Run()
}

func commandExists(name string) bool {
	_, err := exec.LookPath(name)
	return err == nil
}
