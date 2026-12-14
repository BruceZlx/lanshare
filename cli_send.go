package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"mime/multipart"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/grandcat/zeroconf"
)

// sendFile 是一个待发送文件：磁盘路径 + 传输时使用的相对路径。
type sendFile struct {
	path string
	rel  string
	size int64
}

// collectSendFiles 展开路径列表（支持文件夹与 ~ 前缀），返回待发文件与总大小。
func collectSendFiles(paths []string) ([]sendFile, int64, error) {
	home, _ := os.UserHomeDir()
	var list []sendFile
	var total int64
	for _, p := range paths {
		if home != "" && strings.HasPrefix(p, "~") {
			p = filepath.Join(home, strings.TrimPrefix(p, "~"))
		}
		st, err := os.Stat(p)
		if err != nil {
			return nil, 0, err
		}
		if st.IsDir() {
			root := filepath.Dir(p)
			err = filepath.WalkDir(p, func(path string, d fs.DirEntry, err error) error {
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
			list = append(list, sendFile{path: p, rel: st.Name(), size: st.Size()})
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

	targetPeer, err := resolveTarget(*to, 30*time.Second)
	if err != nil {
		return err
	}
	base := targetPeer.BaseURL()
	fmt.Printf("目标设备: %s (%s, TLS 1.3)\n", targetPeer.Name, base)
	client := newP2PHTTPClient(nil)

	if *text != "" {
		payload, _ := json.Marshal(map[string]any{
			"from": PeerSummary{ID: "cli-" + randomID(), Name: defaultName(), OS: runtime.GOOS + "/" + runtime.GOARCH},
			"text": *text,
		})
		var resp struct {
			ID     string `json:"id"`
			Status string `json:"status"`
			Token  string `json:"token"`
		}
		if err := doSecureJSON(client, targetPeer.CertFP, "POST", base+"/api/p2p/text", payload, pinHeaders(*pin), &resp); err != nil {
			return fmt.Errorf("发送失败: %v", err)
		}
		if resp.Status == StatusPending {
			fmt.Printf("已发送文本（%s），等待对方确认…\n", humanSize(int64(len(*text))))
			deadline := time.Now().Add(time.Duration(*wait) * time.Second)
			tokHdr := map[string]string{headerOfferToken: resp.Token}
			for resp.Status == StatusPending && time.Now().Before(deadline) {
				time.Sleep(time.Second)
				var off struct {
					Status string `json:"status"`
				}
				if err := doSecureJSON(client, targetPeer.CertFP, "GET", base+"/api/p2p/offer/"+url.PathEscape(resp.ID), nil, tokHdr, &off); err == nil && off.Status != "" {
					resp.Status = off.Status
				}
			}
		}
		switch resp.Status {
		case StatusDone, StatusAccepted:
			fmt.Println("文本发送成功")
			return nil
		case StatusRejected:
			return errors.New("对方拒绝了该文本")
		case StatusExpired:
			return errors.New("对方长时间未确认，已超时")
		default:
			return fmt.Errorf("对方状态异常: %s", resp.Status)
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
	payload, _ := json.Marshal(map[string]any{
		"from":  PeerSummary{ID: "cli-" + randomID(), Name: defaultName(), OS: runtime.GOOS + "/" + runtime.GOARCH},
		"files": offerFiles,
		"total": total,
	})
	var resp struct {
		ID     string `json:"id"`
		Status string `json:"status"`
		Token  string `json:"token"`
	}
	if err := doSecureJSON(client, targetPeer.CertFP, "POST", base+"/api/p2p/offer", payload, pinHeaders(*pin), &resp); err != nil {
		return fmt.Errorf("请求失败: %v", err)
	}
	if resp.Status == StatusPending {
		fmt.Printf("已发送请求（%s，共 %s），等待对方在 LanShare 页面上确认…\n", fileSummary(offerFiles), humanSize(total))
		deadline := time.Now().Add(time.Duration(*wait) * time.Second)
		tokHdr := map[string]string{headerOfferToken: resp.Token}
		for resp.Status == StatusPending && time.Now().Before(deadline) {
			time.Sleep(time.Second)
			var off struct {
				Status string `json:"status"`
			}
			if err := doSecureJSON(client, targetPeer.CertFP, "GET", base+"/api/p2p/offer/"+url.PathEscape(resp.ID), nil, tokHdr, &off); err == nil && off.Status != "" {
				resp.Status = off.Status
			}
		}
	}
	switch resp.Status {
	case StatusAccepted:
		// 对方 auto-accept 或确认接受
	case StatusRejected:
		return errors.New("对方拒绝了本次传输")
	case StatusExpired:
		return errors.New("对方长时间未确认，已超时")
	default:
		return fmt.Errorf("对方状态异常: %s", resp.Status)
	}

	fmt.Printf("对方已接受，开始加密发送 %d 个文件（%s）…\n", len(list), humanSize(total))
	pr, pw := io.Pipe()
	mw := multipart.NewWriter(pw)
	go func() {
		var sendErr error
		defer func() {
			if sendErr != nil {
				pw.CloseWithError(sendErr)
				return
			}
			mw.Close()
			pw.Close()
		}()
		for _, f := range list {
			fw, err := mw.CreateFormFile("files", filepath.ToSlash(f.rel))
			if err != nil {
				sendErr = err
				return
			}
			src, err := os.Open(f.path)
			if err != nil {
				sendErr = err
				return
			}
			_, err = io.Copy(fw, src)
			src.Close()
			if err != nil {
				sendErr = err
				return
			}
		}
	}()

	reqCtx := withExpectedFP(context.Background(), targetPeer.CertFP)
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, base+"/api/p2p/receive?offer="+url.QueryEscape(resp.ID), pr)
	if err != nil {
		_ = pr.Close()
		return err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set(headerOfferToken, resp.Token)
	httpResp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("传输失败: %v", err)
	}
	defer httpResp.Body.Close()
	if _, err := verifyResponsePeerFP(httpResp, targetPeer.CertFP); err != nil {
		return err
	}
	if httpResp.StatusCode != http.StatusOK {
		return fmt.Errorf("对方接收失败: %s", extractErrorMessage(httpResp.Body, httpResp.Status))
	}
	var done struct {
		Files []string `json:"files"`
	}
	_ = json.NewDecoder(httpResp.Body).Decode(&done)
	fmt.Println("发送成功:")
	for _, f := range done.Files {
		fmt.Println("  → " + f)
	}
	return nil
}

func doSecureJSON(client *http.Client, expectedFP, method, rawURL string, payload []byte, headers map[string]string, out any) error {
	var body io.Reader
	if payload != nil {
		body = strings.NewReader(string(payload))
	}
	ctx, cancel := context.WithTimeout(withExpectedFP(context.Background(), expectedFP), 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, rawURL, body)
	if err != nil {
		return err
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if _, err := verifyResponsePeerFP(resp, expectedFP); err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return errors.New(extractErrorMessage(resp.Body, "HTTP "+resp.Status))
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(out)
}

// resolveTarget 把 "设备名" 或 "IP[:端口]" 解析为目标 Peer（含证书指纹）。
func resolveTarget(target string, browseTimeout time.Duration) (Peer, error) {
	target = strings.TrimSpace(target)
	if host, portStr, err := net.SplitHostPort(target); err == nil && net.ParseIP(host) != nil {
		port, err := strconv.Atoi(portStr)
		if err != nil || port <= 0 || port > 65535 {
			return Peer{}, fmt.Errorf("端口无效: %s", portStr)
		}
		return Peer{Name: host, IP: host, Port: port}, nil
	}
	if net.ParseIP(target) != nil {
		return Peer{Name: target, IP: target, Port: defaultPort}, nil
	}

	// 优先 UDP 广播探测（快，且不依赖 mDNS）
	lower := strings.ToLower(target)
	probeWait := min(browseTimeout, 6*time.Second)
	probeCtx, probeCancel := context.WithTimeout(context.Background(), probeWait)
	peers := udpProbePeers(probeCtx, probeWait)
	probeCancel()
	for _, p := range peers {
		if strings.ToLower(p.Name) == lower || p.ID == target {
			return p, nil
		}
	}

	// 回退：mDNS 浏览
	resolver, err := zeroconf.NewResolver(nil)
	if err != nil {
		return Peer{}, err
	}
	entries := make(chan *zeroconf.ServiceEntry, 32)
	ctx, cancel := context.WithTimeout(context.Background(), browseTimeout)
	defer cancel()
	if err := resolver.Browse(ctx, mdnsService, mdnsDomain, entries); err != nil {
		return Peer{}, err
	}
	for {
		select {
		case <-ctx.Done():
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
			if len(e.AddrIPv4) == 0 || e.Port <= 0 {
				continue
			}
			ip := pickIPv4(e.AddrIPv4)
			if ip == "" {
				continue
			}
			display := tv["name"]
			if display == "" {
				display = e.Instance
			}
			return Peer{
				ID:          tv["id"],
				Name:        display,
				IP:          ip,
				Port:        e.Port,
				CertFP:      strings.ToLower(strings.TrimSpace(tv["fp"])),
				PinRequired: tv["pin"] == "1",
			}, nil
		}
	}
}
