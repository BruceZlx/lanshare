package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// runTerminalMode 在当前终端里交互收发文件（HTTP/发现服务照常在后台运行）。
func runTerminalMode(s *Server) {
	t := &termUI{
		srv:     s,
		in:      bufio.NewScanner(os.Stdin),
		noticed: map[string]bool{},
		tracked: map[string]bool{},
	}
	t.in.Buffer(make([]byte, 64*1024), 1<<20)

	cfg := s.configSnapshot()
	line := strings.Repeat("─", 50)
	t.printf("%s\n LanShare 终端模式 · 本机「%s」\n", line, cfg.Name)
	t.printf(" 接收目录: %s\n", cfg.DownloadDir)
	t.printf(" 输入 help 查看命令，q 退出\n%s\n\n", line)

	go t.watchIncoming()
	t.run()
}

// termUI 拥有唯一的 stdin 读取者（run 循环）；其他 goroutine 只打印。
type termUI struct {
	srv *Server
	in  *bufio.Scanner
	mu  sync.Mutex // 序列化输出，避免进度条与提示交叉

	inPrompt    atomic.Bool // 当前是否停留在 lanshare> 输入提示符
	sendingFlag atomic.Bool // 当前是否正在发送进度条（防止与接收进度条抢同一行）

	stateMu sync.Mutex
	noticed map[string]bool // 已提示过的待收请求
	tracked map[string]bool // 已启动进度跟踪的传输
}

func (t *termUI) markNoticed(id string) bool {
	t.stateMu.Lock()
	defer t.stateMu.Unlock()
	if t.noticed[id] {
		return false
	}
	t.noticed[id] = true
	return true
}

func (t *termUI) markTracked(id string) bool {
	t.stateMu.Lock()
	defer t.stateMu.Unlock()
	if t.tracked[id] {
		return false
	}
	t.tracked[id] = true
	return true
}

func (t *termUI) printf(format string, a ...any) {
	t.mu.Lock()
	defer t.mu.Unlock()
	fmt.Printf(format, a...)
}

// notifyAsync 在后台协程输出异步提示；若主线程停留在命令提示符，则自动重绘提示符。
func (t *termUI) notifyAsync(format string, a ...any) {
	t.mu.Lock()
	defer t.mu.Unlock()
	fmt.Printf(format, a...)
	if t.inPrompt.Load() {
		fmt.Print("lanshare> ")
	}
}

// readLine 是唯一的 stdin 读取入口。
func (t *termUI) readLine(prompt string) (string, bool) {
	isMain := prompt == "lanshare>"
	t.mu.Lock()
	fmt.Printf("%s ", prompt)
	if isMain {
		t.inPrompt.Store(true)
	}
	t.mu.Unlock()

	ok := t.in.Scan()
	if isMain {
		t.inPrompt.Store(false)
	}
	if !ok {
		return "", false
	}
	return strings.TrimSpace(t.in.Text()), true
}

func (t *termUI) run() {
	for {
		line, ok := t.readLine("lanshare>")
		if !ok {
			return
		}
		fields := splitShellArgs(line)
		if len(fields) == 0 {
			continue
		}
		cmd := strings.ToLower(fields[0])
		args := fields[1:]
		var err error
		switch cmd {
		case "list", "ls", "l":
			t.cmdList()
		case "send", "s":
			err = t.cmdSend(args)
		case "text", "t":
			err = t.cmdText(args)
		case "add":
			err = t.cmdAdd(args)
		case "trust":
			err = t.cmdTrust(args)
		case "y", "yes":
			t.cmdDecide(true, false, "")
		case "c", "copy":
			t.cmdCopy()
		case "n", "no":
			t.cmdDecide(false, false, "")
		case "hist", "h":
			t.cmdHist()
		case "info", "i":
			t.cmdInfo()
		case "help", "?":
			t.help()
		case "q", "quit", "exit":
			return
		default:
			t.printf("未知命令 %q，输入 help 查看帮助\n", cmd)
		}
		if err != nil {
			t.printf("✗ %v\n", err)
		}
	}
}

func (t *termUI) help() {
	t.printf(`命令列表:
  list          附近设备列表
  send / s      发送文件（交互向导，或 send <序号|名称|IP> <路径...>）
  text / t      发送文本（交互向导，或 text <序号|名称|IP> <文本内容>）
  add <ip:端口> 手动连接设备（搜索不到时使用）
  trust <设备>  核对后信任指纹发生变更的设备
  y / n         接收 / 拒绝待收请求
  c / copy      接收并复制待收文本，或复制最近收到的文本到剪贴板
  hist          传输历史
  info          本机信息
  q             退出
`)
}

func (t *termUI) onlinePeers() []Peer {
	var out []Peer
	for _, p := range t.srv.peers.List() {
		if !p.Self && p.Online {
			out = append(out, p)
		}
	}
	return out
}

func (t *termUI) cmdList() {
	peers := t.onlinePeers()
	if len(peers) == 0 {
		t.printf("附近设备:（暂未发现，等待中…可 add <ip:端口> 手动连接）\n")
		return
	}
	t.printf("附近设备:\n")
	for i, p := range peers {
		var tags []string
		if p.PinRequired {
			tags = append(tags, "需口令")
		}
		if p.ShortFP != "" {
			tags = append(tags, p.ShortFP)
		}
		if p.CertFPChanged {
			tags = append(tags, "⚠指纹变更->"+p.PendingShortFP)
		}
		extra := ""
		if len(tags) > 0 {
			extra = " [" + strings.Join(tags, " · ") + "]"
		}
		t.printf("  %d. %s  %s  (%s)%s\n", i+1, p.Name, net.JoinHostPort(p.IP, strconv.Itoa(p.Port)), p.OS, extra)
	}
}

// matchPeer 把用户输入（序号/名称/IP[:端口]）匹配到在线设备。
func (t *termUI) matchPeer(input string, peers []Peer) (Peer, error) {
	if n, err := strconv.Atoi(input); err == nil && n >= 1 && n <= len(peers) {
		return peers[n-1], nil
	}
	lower := strings.ToLower(input)
	host, _, err := splitHostPort(input)
	trimmed := strings.Trim(input, "[]")
	for _, p := range peers {
		if strings.ToLower(p.Name) == lower || p.ID == input || p.IP == trimmed || (err == nil && host == p.IP) {
			return p, nil
		}
	}
	return Peer{}, fmt.Errorf("没有匹配的设备 %q（list 查看序号）", input)
}

func splitHostPort(s string) (string, string, error) {
	return net.SplitHostPort(s)
}

func (t *termUI) cmdTrust(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("用法: trust <序号|名称|IP>")
	}
	peers := t.onlinePeers()
	p, err := t.matchPeer(args[0], peers)
	if err != nil {
		return err
	}
	updated, ok := t.srv.peers.TrustPending(p.ID)
	if !ok {
		return fmt.Errorf("无法更新设备 %s 的信任指纹", p.Name)
	}
	t.printf("✓ 已信任 %s 的新证书指纹：%s\n", updated.Name, updated.ShortFP)
	return nil
}

func (t *termUI) cmdSend(args []string) error {
	peers := t.onlinePeers()
	if len(peers) == 0 {
		return fmt.Errorf("暂未发现在线设备，可先 add <ip:端口> 手动连接")
	}
	var peer Peer
	var paths []string
	if len(args) >= 2 { // send <目标> <路径...>
		p, err := t.matchPeer(args[0], peers)
		if err != nil {
			return err
		}
		peer, paths = p, args[1:]
	} else { // 交互向导
		t.printf("选择目标设备:\n")
		for i, p := range peers {
			t.printf("  %d. %s  %s\n", i+1, p.Name, net.JoinHostPort(p.IP, strconv.Itoa(p.Port)))
		}
		sel, ok := t.readLine("设备序号（回车取消）:")
		if !ok || sel == "" {
			return fmt.Errorf("已取消")
		}
		p, err := t.matchPeer(sel, peers)
		if err != nil {
			return err
		}
		peer = p
		line, ok := t.readLine("文件/文件夹路径（空格分隔，回车取消）:")
		if !ok || line == "" {
			return fmt.Errorf("已取消")
		}
		paths = splitShellArgs(line)
	}
	files, total, err := collectSendFiles(paths)
	if err != nil {
		return err
	}
	return t.sendTo(peer, files, total)
}

func (t *termUI) cmdText(args []string) error {
	peers := t.onlinePeers()
	if len(peers) == 0 {
		return fmt.Errorf("暂未发现在线设备，可先 add <ip:端口> 手动连接")
	}
	var peer Peer
	var content string
	if len(args) >= 2 {
		p, err := t.matchPeer(args[0], peers)
		if err != nil {
			return err
		}
		peer = p
		content = strings.Join(args[1:], " ")
	} else {
		t.printf("选择目标设备:\n")
		for i, p := range peers {
			t.printf("  %d. %s  %s\n", i+1, p.Name, net.JoinHostPort(p.IP, strconv.Itoa(p.Port)))
		}
		sel, ok := t.readLine("设备序号（回车取消）:")
		if !ok || sel == "" {
			return fmt.Errorf("已取消")
		}
		p, err := t.matchPeer(sel, peers)
		if err != nil {
			return err
		}
		peer = p
		line, ok := t.readLine("输入要发送的文本（回车取消）:")
		if !ok || line == "" {
			return fmt.Errorf("已取消")
		}
		content = line
	}
	return t.sendTextTo(peer, content)
}

func (t *termUI) sendTextTo(peer Peer, text string) error {
	if peer.CertFPChanged {
		return fmt.Errorf("设备 %s 证书指纹发生变更（新指纹 %s），请核对后执行 trust %s", peer.Name, peer.PendingShortFP, peer.Name)
	}
	var pin string
	if peer.PinRequired {
		var ok bool
		pin, ok = t.readLine("对方开启了口令保护，请输入传输口令（回车取消）:")
		if !ok || pin == "" {
			return fmt.Errorf("已取消")
		}
	}
	cfg := t.srv.configSnapshot()
	from := PeerSummary{ID: cfg.ID, Name: cfg.Name, OS: goosArch()}
	t.printf("正在通过 TLS 1.3 发送文本到 %s（%s）…\n", peer.Name, net.JoinHostPort(peer.IP, strconv.Itoa(peer.Port)))
	resp, err := t.srv.p2p.SendText(context.Background(), peer, from, text, pin)
	if err != nil {
		return fmt.Errorf("发送失败: %v", err)
	}
	status := resp.Status
	if status == StatusPending {
		t.printf("已发送文本（%s），等待 %s 确认…\n", humanSize(int64(len(text))), peer.Name)
		status = t.srv.p2p.WaitDecision(context.Background(), t.srv.done, peer, resp.ID, resp.Token, 130*time.Second)
	}
	switch status {
	case StatusDone, StatusAccepted:
		if peer.CertFP != "" {
			t.srv.peers.MarkTrusted(peer.ID, peer.CertFP, peer.Name)
		}
		t.srv.hist.Add(HistoryEntry{Kind: KindText, Dir: "out", Peer: peer.Name, Text: text, Total: int64(len(text)), Status: StatusDone})
		t.printf("✓ 文本已发送 → %s\n", peer.Name)
		return nil
	case StatusRejected:
		t.srv.hist.Add(HistoryEntry{Kind: KindText, Dir: "out", Peer: peer.Name, Text: text, Total: int64(len(text)), Status: StatusRejected})
		return fmt.Errorf("对方拒绝了该文本")
	case StatusCancelled:
		return fmt.Errorf("已取消发送")
	case StatusExpired, "":
		return fmt.Errorf("对方长时间未确认，已超时")
	default:
		return fmt.Errorf("对方状态异常: %s", status)
	}
}

func (t *termUI) cmdCopy() {
	// 优先处理待确认的文本请求（严格限定 KindText，避免误接受文件请求）
	for _, o := range t.srv.offers.List() {
		if o.Dir == "in" && o.Kind == KindText && o.Status == StatusPending {
			t.cmdDecide(true, true, KindText)
			return
		}
	}
	// 否则复制最近一条已接收的文本
	for _, o := range t.srv.offers.List() {
		if o.Dir == "in" && o.Kind == KindText && o.Status == StatusDone && o.Text != "" {
			if err := copyToClipboard(o.Text); err != nil {
				t.printf("✗ 复制失败: %v\n", err)
			} else {
				t.printf("✓ 已复制来自「%s」的文本到剪贴板（%s）\n", o.Peer.Name, humanSize(o.Total))
			}
			return
		}
	}
	for _, h := range t.srv.hist.List() {
		if h.Kind == KindText && h.Dir == "in" && h.Text != "" {
			if err := copyToClipboard(h.Text); err != nil {
				t.printf("✗ 复制失败: %v\n", err)
			} else {
				t.printf("✓ 已复制来自「%s」的文本到剪贴板\n", h.Peer)
			}
			return
		}
	}
	t.printf("当前没有可复制的文本\n")
}

func (t *termUI) cmdAdd(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("用法: add <ip[:端口]>")
	}
	p, err := t.srv.probeAddress(args[0])
	if err != nil {
		return err
	}
	if p.ID == t.srv.configSnapshot().ID {
		return fmt.Errorf("这是本机")
	}
	p.Manual = true
	t.srv.peers.Upsert(p)
	if latest, ok := t.srv.peers.Get(p.ID); ok && !latest.CertFPChanged {
		t.srv.peers.MarkTrusted(latest.ID, latest.CertFP, latest.Name)
	}
	t.printf("✓ 已连接 %s（%s，指纹 %s）\n", p.Name, net.JoinHostPort(p.IP, strconv.Itoa(p.Port)), p.ShortFP)
	return nil
}

// cmdDecide 处理最早一条待确认请求；若 filterKind 非空（如 KindText），仅匹配对应类型。
func (t *termUI) cmdDecide(accept bool, copyAfter bool, filterKind string) {
	var target *Offer
	for _, o := range t.srv.offers.List() {
		if o.Dir != "in" || o.Status != StatusPending {
			continue
		}
		if filterKind != "" && o.Kind != filterKind {
			continue
		}
		c := o
		if target == nil || c.Created < target.Created {
			target = &c
		}
	}
	if target == nil {
		t.printf("当前没有待接收的请求\n")
		return
	}
	if accept {
		off, _, swapped := t.srv.offers.AcceptPending(target.ID)
		if !swapped {
			t.printf("该请求已被处理或已过期\n")
			return
		}
		if off.Kind == KindText {
			t.srv.hist.Add(HistoryEntry{
				Kind: KindText, Dir: "in", Peer: off.Peer.Name,
				Text: off.Text, Total: off.Total, Status: StatusDone,
			})
			t.printf("✓ 已接收来自「%s」的文本:\n%s\n", off.Peer.Name, off.Text)
			if copyAfter {
				if err := copyToClipboard(off.Text); err != nil {
					t.printf("✗ 复制到剪贴板失败: %v\n", err)
				} else {
					t.printf("✓ 已复制到系统剪贴板\n")
				}
			} else {
				t.printf("  （提示：输入 copy 可复制到剪贴板）\n")
			}
			return
		}
		t.printf("✓ 已接受「%s」的传输（%s），等待对方开始发送…\n", target.Peer.Name, humanSize(target.Total))
		if t.markTracked(target.ID) {
			go t.trackReceive(target.ID)
		}
	} else {
		_, _, swapped := t.srv.offers.CompareAndSwapStatus(target.ID, StatusPending, StatusRejected, "")
		if !swapped {
			t.printf("该请求已被处理或已过期\n")
			return
		}
		t.printf("已拒绝「%s」的传输请求\n", target.Peer.Name)
	}
}

func (t *termUI) cmdHist() {
	list := t.srv.hist.List()
	if len(list) == 0 {
		t.printf("暂无传输记录\n")
		return
	}
	t.printf("传输历史（最近 %d 条）:\n", len(list))
	for _, h := range list {
		arrow := "→"
		if h.Dir == "in" {
			arrow = "←"
		}
		name := "(无文件)"
		if h.Kind == KindText {
			name = "[文本] " + textPreview(h.Text, 40)
		} else if len(h.Files) > 0 {
			name = filepath.Base(h.Files[0])
			if len(h.Files) > 1 {
				name = fmt.Sprintf("%s 等 %d 个文件", name, len(h.Files))
			}
		}
		t.printf("  %s %s %s(%s) %s\n", arrow, name, h.Peer, humanSize(h.Total), statusText(h.Status))
	}
}

func (t *termUI) cmdInfo() {
	cfg := t.srv.configSnapshot()
	t.printf("设备名称: %s\n", cfg.Name)
	t.printf("设备 ID:  %s\n", cfg.ID)
	t.printf("服务端口: %d\n", cfg.Port)
	t.printf("传输加密: TLS 1.3\n")
	t.printf("安全指纹: %s\n", t.srv.identity.ShortFP)
	t.printf("口令保护: %v\n", cfg.Pin != "")
	t.printf("接收目录: %s\n", cfg.DownloadDir)
	t.printf("自动接收: %v\n", cfg.AutoAccept)
	if addrs := lanIPs(); len(addrs) > 0 {
		t.printf("本机地址: %s\n", strings.Join(addrs, ", "))
	}
}

func statusText(s string) string {
	switch s {
	case StatusDone:
		return "✓ 完成"
	case StatusFailed:
		return "✗ 失败"
	case StatusRejected:
		return "已拒绝"
	case StatusCancelled:
		return "已取消"
	default:
		return s
	}
}

// ---------- 发送 ----------

func (t *termUI) sendTo(peer Peer, files []sendFile, total int64) error {
	if peer.CertFPChanged {
		return fmt.Errorf("设备 %s 证书指纹发生变更（新指纹 %s），请核对后执行 trust %s", peer.Name, peer.PendingShortFP, peer.Name)
	}
	var pin string
	if peer.PinRequired {
		var ok bool
		pin, ok = t.readLine("对方开启了口令保护，请输入传输口令（回车取消）:")
		if !ok || pin == "" {
			return fmt.Errorf("已取消")
		}
	}
	offerFiles := make([]OfferFile, len(files))
	rels := make([]string, len(files))
	for i, f := range files {
		offerFiles[i] = OfferFile{Name: filepath.ToSlash(f.rel), Size: f.size}
		rels[i] = f.rel
	}
	cfg := t.srv.configSnapshot()
	from := PeerSummary{ID: cfg.ID, Name: cfg.Name, OS: goosArch()}
	t.printf("正在通过 TLS 1.3 连接 %s（%s）…\n", peer.Name, net.JoinHostPort(peer.IP, strconv.Itoa(peer.Port)))
	resp, err := t.srv.p2p.SendOffer(context.Background(), peer, from, offerFiles, total, pin)
	if err != nil {
		return fmt.Errorf("连接失败: %v", err)
	}
	status := resp.Status
	if status == StatusPending {
		t.printf("已发送请求（%s，%s），等待 %s 确认…\n", fileSummary(offerFiles), humanSize(total), peer.Name)
		status = t.srv.p2p.WaitDecision(context.Background(), t.srv.done, peer, resp.ID, resp.Token, 130*time.Second)
	}
	switch status {
	case StatusAccepted:
	case StatusRejected:
		return fmt.Errorf("对方拒绝了本次传输")
	case StatusCancelled:
		return fmt.Errorf("已取消发送")
	case StatusExpired, "":
		return fmt.Errorf("对方长时间未确认，已超时")
	default:
		return fmt.Errorf("对方状态异常: %s", status)
	}
	return t.uploadTo(peer, resp.ID, resp.Token, files, rels, total)
}

func (t *termUI) uploadTo(peer Peer, offerID, offerToken string, files []sendFile, rels []string, total int64) error {
	t.sendingFlag.Store(true)
	defer t.sendingFlag.Store(false)

	lastT, lastB := time.Now(), int64(0)
	var speed int64
	_, err := t.srv.p2p.UploadFiles(context.Background(), peer, offerID, offerToken, files, func(sent int64) {
		now := time.Now()
		if d := now.Sub(lastT).Seconds(); d >= 0.3 {
			if inst := int64(float64(sent-lastB) / d); inst > 0 {
				speed = inst
			}
			lastT, lastB = now, sent
			t.progress("发送", sent, total, speed)
		}
	})
	if err == nil {
		t.progress("发送", total, total, speed)
	}
	t.printf("\n")
	if err != nil {
		t.srv.hist.Add(HistoryEntry{Dir: "out", Peer: peer.Name, Files: rels, Total: total, Status: StatusFailed})
		return fmt.Errorf("传输失败: %v", err)
	}
	if peer.CertFP != "" {
		t.srv.peers.MarkTrusted(peer.ID, peer.CertFP, peer.Name)
	}
	t.srv.hist.Add(HistoryEntry{Dir: "out", Peer: peer.Name, Files: rels, Total: total, Status: StatusDone})
	summary := fileSummary(func() []OfferFile {
		out := make([]OfferFile, len(rels))
		for i, r := range rels {
			out[i] = OfferFile{Name: r}
		}
		return out
	}())
	t.printf("✓ 发送完成：%s（%s）→ %s\n", summary, humanSize(total), peer.Name)
	return nil
}

type countWriter struct {
	w  io.Writer
	n  int64
	fn func(int64)
}

func (c *countWriter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.n += int64(n)
	if c.fn != nil {
		c.fn(c.n)
	}
	return n, err
}

// ---------- 接收 ----------

// watchIncoming 只负责打印提醒与启动进度跟踪，绝不读 stdin。
func (t *termUI) watchIncoming() {
	ticker := time.NewTicker(400 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-t.srv.done:
			return
		case <-ticker.C:
		}
		for _, o := range t.srv.offers.List() {
			switch {
			case o.Dir == "in" && o.Kind == KindText && o.Status == StatusPending && t.markNoticed(o.ID):
				t.notifyAsync("\n💬 收到来自「%s」的文本（%s）：%s\n   输入 y 接收 / c 接收并复制 / n 拒绝\n\n", o.Peer.Name, humanSize(o.Total), textPreview(o.Text, 80))
			case o.Dir == "in" && o.Kind == KindText && o.Status == StatusDone && t.markNoticed(o.ID):
				t.notifyAsync("\n💬 已自动接收来自「%s」的文本:\n%s\n   （输入 copy 可复制到剪贴板）\n\n", o.Peer.Name, o.Text)
			case o.Dir == "in" && o.Status == StatusPending && t.markNoticed(o.ID):
				t.notifyAsync("\n📥 收到来自「%s」的传输请求：%s（%s）\n   输入 y 接收 / n 拒绝\n\n", o.Peer.Name, fileSummary(o.Files), humanSize(o.Total))
			case o.Dir == "in" && o.Kind != KindText && (o.Status == StatusAccepted || o.Status == StatusReceiving) && t.markTracked(o.ID):
				go t.trackReceive(o.ID)
			}
		}
	}
}

func (t *termUI) trackReceive(id string) {
	lastT, lastB := time.Now(), int64(0)
	ticker := time.NewTicker(300 * time.Millisecond)
	defer ticker.Stop()
	for {
		o, ok := t.srv.offers.Snapshot(id)
		if !ok {
			return
		}
		if o.Status == StatusReceiving && !t.sendingFlag.Load() {
			now := time.Now()
			var speed int64
			if d := now.Sub(lastT).Seconds(); d >= 0.4 {
				if inst := int64(float64(o.Received-lastB) / d); inst > 0 {
					speed = inst
				}
				lastT, lastB = now, o.Received
			}
			t.progress("接收", o.Received, o.Total, speed)
		}
		switch o.Status {
		case StatusDone:
			t.notifyAsync("\n✓ 已接收「%s」发来的 %s（%s），保存在 %s\n", o.Peer.Name, fileSummary(o.Files), humanSize(o.Total), t.srv.configSnapshot().DownloadDir)
			return
		case StatusFailed:
			t.notifyAsync("\n✗ 接收失败: %s\n", o.Error)
			return
		case StatusRejected, StatusExpired, StatusCancelled:
			return
		}
		select {
		case <-t.srv.done:
			return
		case <-ticker.C:
		}
	}
}

// splitShellArgs 支持引号与反斜杠转义（用于包含空格的文件路径）。
func splitShellArgs(line string) []string {
	var args []string
	var cur strings.Builder
	var quote rune
	escaped := false
	inToken := false
	for _, r := range line {
		if escaped {
			cur.WriteRune(r)
			escaped = false
			inToken = true
			continue
		}
		if r == '\\' && quote != '\'' {
			escaped = true
			inToken = true
			continue
		}
		if quote != 0 {
			if r == quote {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
			continue
		}
		switch r {
		case '\'', '"':
			quote = r
			inToken = true
		case ' ', '\t':
			if inToken {
				args = append(args, cur.String())
				cur.Reset()
				inToken = false
			}
		default:
			cur.WriteRune(r)
			inToken = true
		}
	}
	if inToken {
		args = append(args, cur.String())
	}
	return args
}

// ---------- 进度条 ----------

func formatProgressLine(label string, sent, total int64, speed int64) string {
	if total <= 0 {
		total = 1
	}
	if sent > total {
		sent = total
	}
	const width = 24
	pct := float64(sent) * 100 / float64(total)
	filled := int(pct / 100 * width)
	bar := strings.Repeat("█", filled) + strings.Repeat("░", width-filled)
	sp := ""
	if speed > 0 {
		sp = " " + humanSize(speed) + "/s"
	}
	return fmt.Sprintf("\r%s [%s] %5.1f%% %s/%s%s   ", label, bar, pct, humanSize(sent), humanSize(total), sp)
}

func (t *termUI) progress(label string, sent, total int64, speed int64) {
	t.printf("%s", formatProgressLine(label, sent, total, speed))
}
