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
		// 使用 PowerShell Set-Clipboard 支持完整的 Unicode/中文文本（clip.exe 在非 UTF-8 代码页下可能乱码）
		cmd = exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command", "Set-Clipboard -Value ([Console]::In.ReadToEnd())")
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
