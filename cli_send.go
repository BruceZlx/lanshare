package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/grandcat/zeroconf"
)

// sendFile 是一个待发送文件：磁盘路径 + 传输时使用的相对路径。
type sendFile struct {
	path string
	rel  string
	size int64
}

func expandHomePath(p, home string) string {
	if home == "" {
		return p
	}
	if p == "~" {
		return home
	}
	if strings.HasPrefix(p, "~/") {
		return filepath.Join(home, p[2:])
	}
	if runtime.GOOS == "windows" && strings.HasPrefix(p, `~\`) {
		return filepath.Join(home, p[2:])
	}
	return p
}

// collectSendFiles 展开路径列表（支持文件夹与 ~/ 前缀），返回待发文件与总大小。
func collectSendFiles(paths []string) ([]sendFile, int64, error) {
	home, _ := os.UserHomeDir()
	var list []sendFile
	var total int64
	for _, p := range paths {
		p = expandHomePath(p, home)
		cleanP := filepath.Clean(p)
		st, err := os.Stat(cleanP)
		if err != nil {
			return nil, 0, err
		}
		if st.IsDir() {
			root := filepath.Dir(cleanP)
			err = filepath.WalkDir(cleanP, func(path string, d fs.DirEntry, err error) error {
				if err != nil {
					return err
				}
				if d.IsDir() {
					return nil
				}
				info, err := d.Info()
				if err != nil {
					return err
				}
				rel, err := filepath.Rel(root, path)
				if err != nil {
					return err
				}
				list = append(list, sendFile{path: path, rel: rel, size: info.Size()})
				total += info.Size()
				return nil
			})
			if err != nil {
				return nil, 0, err
			}
		} else {
			list = append(list, sendFile{path: cleanP, rel: st.Name(), size: st.Size()})
			total += st.Size()
		}
	}
	if len(list) == 0 {
		return nil, 0, errors.New("没有可发送的文件")
	}
	return list, total, nil
}

// cliSend 提供 `lanshare send -to <名称|IP[:端口]> [-pin 口令] [-text 文本 | 文件...]` 的命令行加密发送能力。
func cliSend(args []string) error {
	fl := flag.NewFlagSet("send", flag.ExitOnError)
	to := fl.String("to", "", "目标设备：设备名称 或 IP[:端口]（端口默认 8612）")
	text := fl.String("text", "", "直接发送纯文本内容")
	pin := fl.String("pin", "", "对方开启口令保护时的传输口令")
	wait := fl.Int("wait", 90, "等待对方确认的最长秒数")
	fl.Usage = func() {
		fmt.Fprintf(fl.Output(), "用法: lanshare send -to <名称|IP[:端口]> [-pin 口令] [-text 文本 | 文件/文件夹...]\n\n参数:\n")
		fl.PrintDefaults()
	}
	if err := fl.Parse(args); err != nil {
		return err
	}
	files := fl.Args()
	if *to == "" || (*text == "" && len(files) == 0) {
		fl.Usage()
		return errors.New("缺少 -to 或 -text / 文件参数")
	}

	ctx, stopSig := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stopSig()

	client := newP2PClient(nil)
	targetPeer, err := resolveTarget(ctx, client, *to, 30*time.Second)
	if err != nil {
		return err
	}
	base := targetPeer.BaseURL()
	fpInfo := ""
	if targetPeer.ShortFP != "" {
		fpInfo = ", 指纹 " + targetPeer.ShortFP
	}
	fmt.Printf("目标设备: %s (%s, TLS 1.3%s)\n", targetPeer.Name, base, fpInfo)
	from := PeerSummary{ID: "cli-" + randomID(), Name: defaultName(), OS: goosArch()}

	if *text != "" {
		resp, err := client.SendText(ctx, targetPeer, from, *text, *pin)
		if err != nil {
			return fmt.Errorf("发送失败: %v", err)
		}
		status := resp.Status
		if status == StatusPending {
			fmt.Printf("已发送文本（%s），等待对方确认…\n", humanSize(int64(len(*text))))
			status = client.WaitDecision(ctx, nil, targetPeer, resp.ID, resp.Token, time.Duration(*wait)*time.Second)
		}
		switch status {
		case StatusDone, StatusAccepted:
			fmt.Println("文本发送成功")
			return nil
		case StatusRejected:
			return errors.New("对方拒绝了该文本")
		case StatusCancelled:
			return errors.New("已取消发送")
		case StatusExpired:
			return errors.New("对方长时间未确认，已超时")
		default:
			return fmt.Errorf("对方状态异常: %s", status)
		}
	}

	list, total, err := collectSendFiles(files)
	if err != nil {
		return err
	}

	offerFiles := make([]OfferFile, len(list))
	for i, f := range list {
		offerFiles[i] = OfferFile{Name: filepath.ToSlash(f.rel), Size: f.size}
	}
	resp, err := client.SendOffer(ctx, targetPeer, from, offerFiles, total, *pin)
	if err != nil {
		return fmt.Errorf("请求失败: %v", err)
	}
	status := resp.Status
	if status == StatusPending {
		fmt.Printf("已发送请求（%s，共 %s），等待对方在 LanShare 页面上确认…\n", fileSummary(offerFiles), humanSize(total))
		status = client.WaitDecision(ctx, nil, targetPeer, resp.ID, resp.Token, time.Duration(*wait)*time.Second)
	}
	switch status {
	case StatusAccepted:
		// 对方 auto-accept 或确认接受
	case StatusRejected:
		return errors.New("对方拒绝了本次传输")
	case StatusCancelled:
		return errors.New("已取消发送")
	case StatusExpired:
		return errors.New("对方长时间未确认，已超时")
	default:
		return fmt.Errorf("对方状态异常: %s", status)
	}

	fmt.Printf("对方已接受，开始加密发送 %d 个文件（%s）…\n", len(list), humanSize(total))
	lastT, lastB := time.Now(), int64(0)
	var speed int64
	isTTY := isTerminal(os.Stdout)
	savedFiles, err := client.UploadFiles(ctx, targetPeer, resp.ID, resp.Token, list, func(sent int64) {
		if !isTTY {
			return
		}
		now := time.Now()
		if d := now.Sub(lastT).Seconds(); d >= 0.25 {
			if inst := int64(float64(sent-lastB) / d); inst > 0 {
				speed = inst
			}
			lastT, lastB = now, sent
			fmt.Print(formatProgressLine("发送", sent, total, speed))
		}
	})
	if isTTY {
		if err == nil {
			fmt.Print(formatProgressLine("发送", total, total, speed))
		}
		fmt.Println()
	}
	if err != nil {
		return fmt.Errorf("传输失败: %v", err)
	}
	fmt.Println("发送成功:")
	for _, f := range savedFiles {
		fmt.Println("  → " + f)
	}
	return nil
}

func isTerminal(f *os.File) bool {
	st, err := f.Stat()
	return err == nil && st.Mode()&os.ModeCharDevice != 0
}

// resolveTarget 把 "设备名" 或 "IP[:端口]" 解析为目标 Peer（含证书指纹与局域网校验）。
func resolveTarget(ctx context.Context, client *P2PClient, target string, browseTimeout time.Duration) (Peer, error) {
	target = strings.TrimSpace(target)
	if host, portStr, err := net.SplitHostPort(target); err == nil && net.ParseIP(host) != nil {
		port, err := strconv.Atoi(portStr)
		if err != nil || port <= 0 || port > 65535 {
			return Peer{}, fmt.Errorf("端口无效: %s", portStr)
		}
		return client.Probe(ctx, net.JoinHostPort(host, strconv.Itoa(port)))
	}
	if ip := net.ParseIP(strings.Trim(target, "[]")); ip != nil {
		return client.Probe(ctx, net.JoinHostPort(ip.String(), strconv.Itoa(defaultPort)))
	}

	// 优先 UDP 广播探测（快，且不依赖 mDNS）
	lower := strings.ToLower(target)
	probeWait := min(browseTimeout, 6*time.Second)
	probeCtx, probeCancel := context.WithTimeout(ctx, probeWait)
	peers := udpProbePeers(probeCtx, probeWait)
	probeCancel()
	for _, p := range peers {
		if strings.ToLower(p.Name) == lower || p.ID == target {
			if p.CertFP != "" {
				p.ShortFP = formatShortFP(p.CertFP)
			}
			return p, nil
		}
	}

	// 回退：mDNS 浏览
	resolver, err := zeroconf.NewResolver(nil)
	if err != nil {
		return Peer{}, err
	}
	entries := make(chan *zeroconf.ServiceEntry, 32)
	browseCtx, cancel := context.WithTimeout(ctx, browseTimeout)
	defer cancel()
	if err := resolver.Browse(browseCtx, mdnsService, mdnsDomain, entries); err != nil {
		return Peer{}, err
	}
	for {
		select {
		case <-browseCtx.Done():
			return Peer{}, fmt.Errorf("在局域网内没有找到名为「%s」的设备（也可以直接用 IP:端口）", target)
		case e := <-entries:
			if e == nil {
				continue
			}
			tv := map[string]string{}
			for _, t := range e.Text {
				if i := strings.IndexByte(t, '='); i > 0 {
					tv[t[:i]] = t[i+1:]
				}
			}
			name := strings.ToLower(tv["name"])
			instance := strings.ToLower(e.Instance)
			if name != lower && !strings.HasPrefix(instance, lower+"-") && tv["id"] != target {
				continue
			}
			if e.Port <= 0 {
				continue
			}
			ip := pickIPv4(e.AddrIPv4)
			if ip == "" {
				ip = pickIPv6(e.AddrIPv6)
			}
			if ip == "" {
				continue
			}
			display := tv["name"]
			if display == "" {
				display = e.Instance
			}
			fp := normalizeCertFP(tv["fp"])
			return Peer{
				ID:          tv["id"],
				Name:        display,
				IP:          ip,
				Port:        e.Port,
				CertFP:      fp,
				ShortFP:     formatShortFP(fp),
				PinRequired: tv["pin"] == "1",
			}, nil
		}
	}
}
