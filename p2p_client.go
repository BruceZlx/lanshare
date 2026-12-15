package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// P2PClient 封装所有设备间 TLS 1.3 加密信令与文件传输请求，
// 供 Web 后端（Server）、终端交互模式（termUI）与命令行一次性发送（cliSend）复用。
type P2PClient struct {
	http *http.Client
}

type p2pOfferResponse struct {
	ID     string `json:"id"`
	Status string `json:"status"`
	Token  string `json:"token"`
}

func newP2PClient(dialFn func(ctx context.Context, network, addr string) (net.Conn, error)) *P2PClient {
	return &P2PClient{http: newP2PHTTPClient(dialFn)}
}

// Probe 通过 TLS 1.3 访问 ip:port 的 /api/p2p/info，验证并返回带证书指纹的 Peer。
func (c *P2PClient) Probe(ctx context.Context, address string) (Peer, error) {
	address = strings.TrimSpace(address)
	address = strings.TrimPrefix(address, "http://")
	address = strings.TrimPrefix(address, "https://")
	address = strings.TrimRight(address, "/")
	host, portStr, err := net.SplitHostPort(address)
	if err != nil {
		host = strings.Trim(address, "[]")
		portStr = strconv.Itoa(defaultPort)
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return Peer{}, fmt.Errorf("请输入 IP 地址，当前: %s", host)
	}
	if !isLanAddr(ip) {
		return Peer{}, fmt.Errorf("仅允许连接局域网地址: %s", host)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port <= 0 || port > 65535 {
		return Peer{}, fmt.Errorf("端口无效: %s", portStr)
	}
	reqCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	targetURL := "https://" + net.JoinHostPort(ip.String(), strconv.Itoa(port)) + "/api/p2p/info"
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, targetURL, nil)
	if err != nil {
		return Peer{}, err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return Peer{}, fmt.Errorf("无法建立 TLS 1.3 连接 %s:%d（请确认对方已升级至支持加密的 LanShare）", host, port)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Peer{}, fmt.Errorf("对方返回 %d，可能不是新版 LanShare 服务", resp.StatusCode)
	}
	actualFP, err := verifyResponsePeerFP(resp, "")
	if err != nil {
		return Peer{}, err
	}
	var info struct {
		ID          string `json:"id"`
		Name        string `json:"name"`
		OS          string `json:"os"`
		CertFP      string `json:"cert_fp"`
		PinRequired bool   `json:"pin_required"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&info); err != nil {
		return Peer{}, fmt.Errorf("对方响应异常: %v", err)
	}
	if info.ID == "" {
		return Peer{}, fmt.Errorf("对方响应异常：缺少设备 ID")
	}
	if info.CertFP != "" && !constantTimeEqualStr(strings.ToLower(info.CertFP), actualFP) {
		return Peer{}, fmt.Errorf("对方声明的证书指纹与 TLS 握手证书不一致")
	}
	return Peer{
		ID:          info.ID,
		Name:        info.Name,
		IP:          ip.String(),
		Port:        port,
		OS:          info.OS,
		CertFP:      actualFP,
		ShortFP:     formatShortFP(actualFP),
		PinRequired: info.PinRequired,
	}, nil
}

func (c *P2PClient) SendOffer(ctx context.Context, peer Peer, from PeerSummary, files []OfferFile, total int64, pin string) (p2pOfferResponse, error) {
	if peer.CertFPChanged {
		return p2pOfferResponse{}, errors.New("目标设备证书指纹发生变更，请先核对并确认信任后再发送")
	}
	payload, _ := json.Marshal(map[string]any{
		"from":  from,
		"files": files,
		"total": total,
	})
	var resp p2pOfferResponse
	err := c.postJSON(ctx, peer, "/api/p2p/offer", payload, pinHeaders(pin), &resp, 15*time.Second)
	if err != nil {
		return p2pOfferResponse{}, err
	}
	if resp.ID == "" || resp.Token == "" {
		return p2pOfferResponse{}, errors.New("对方响应异常")
	}
	return resp, nil
}

func (c *P2PClient) SendText(ctx context.Context, peer Peer, from PeerSummary, text, pin string) (p2pOfferResponse, error) {
	if peer.CertFPChanged {
		return p2pOfferResponse{}, errors.New("目标设备证书指纹发生变更，请先核对并确认信任后再发送")
	}
	payload, _ := json.Marshal(map[string]any{
		"from": from,
		"text": text,
	})
	var resp p2pOfferResponse
	err := c.postJSON(ctx, peer, "/api/p2p/text", payload, pinHeaders(pin), &resp, 15*time.Second)
	if err != nil {
		return p2pOfferResponse{}, err
	}
	if resp.ID == "" {
		return p2pOfferResponse{}, errors.New("对方响应异常")
	}
	return resp, nil
}

// CancelOffer 尽力通知接收端取消尚未开始的待确认传输单（短超时，不阻塞调用方）。
func (c *P2PClient) CancelOffer(peer Peer, id, token string) {
	if id == "" || token == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = c.postJSON(ctx, peer, "/api/p2p/offer/"+url.PathEscape(id)+"/cancel", []byte("{}"),
		map[string]string{headerOfferToken: token}, nil, 2*time.Second)
}

// WaitDecision 通过长轮询（?wait=1）等待对端确认或拒绝；若本地上下文取消，会自动向对端发送取消通知。
func (c *P2PClient) WaitDecision(ctx context.Context, doneCh <-chan struct{}, peer Peer, id, token string, maxWait time.Duration) string {
	deadline := time.Now().Add(maxWait)
	headers := map[string]string{headerOfferToken: token}
	path := "/api/p2p/offer/" + url.PathEscape(id) + "?wait=1"

	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			go c.CancelOffer(peer, id, token)
			return StatusCancelled
		case <-doneCh:
			go c.CancelOffer(peer, id, token)
			return StatusCancelled
		default:
		}

		rem := time.Until(deadline)
		if rem <= 0 {
			break
		}
		pollTimeout := min(rem+2*time.Second, 25*time.Second)
		reqCtx, cancel := context.WithTimeout(ctx, pollTimeout)
		var off struct {
			Status string `json:"status"`
		}
		err := c.getJSON(reqCtx, peer, path, headers, &off)
		cancel()

		if ctx.Err() != nil {
			go c.CancelOffer(peer, id, token)
			return StatusCancelled
		}
		if err == nil {
			switch off.Status {
			case StatusPending, "":
			default:
				return off.Status
			}
		} else {
			// 短暂退避，兼容不支持长轮询的旧节点或瞬断
			select {
			case <-ctx.Done():
				go c.CancelOffer(peer, id, token)
				return StatusCancelled
			case <-doneCh:
				go c.CancelOffer(peer, id, token)
				return StatusCancelled
			case <-time.After(800 * time.Millisecond):
			}
		}
	}
	return StatusExpired
}

// StreamTransfer 将现成的 multipart 流（如浏览器上传流）经 TLS 1.3 转发给目标设备。
func (c *P2PClient) StreamTransfer(ctx context.Context, peer Peer, offerID, offerToken, contentType string, contentLength int64, body io.Reader) (*http.Response, error) {
	reqCtx := withExpectedFP(ctx, peer.CertFP)
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost,
		peer.BaseURL()+"/api/p2p/receive?offer="+url.QueryEscape(offerID), body)
	if err != nil {
		return nil, err
	}
	req.ContentLength = contentLength
	req.Header.Set("Content-Type", contentType)
	req.Header.Set(headerOfferToken, offerToken)
	return c.http.Do(req)
}

// UploadFiles 以流式 multipart 将本地文件列表经 TLS 1.3 上传给目标设备，并按回调汇报字节进度。
func (c *P2PClient) UploadFiles(ctx context.Context, peer Peer, offerID, offerToken string, files []sendFile, onBytes func(sent int64)) ([]string, error) {
	pr, pw := io.Pipe()
	var w io.Writer = pw
	if onBytes != nil {
		w = &countWriter{w: pw, fn: onBytes}
	}
	mw := multipart.NewWriter(w)
	go func() {
		var err error
		defer func() {
			if err != nil {
				_ = pw.CloseWithError(err)
				return
			}
			_ = pw.Close()
		}()
		for _, f := range files {
			var fw io.Writer
			fw, err = mw.CreateFormFile("files", filepath.ToSlash(f.rel))
			if err != nil {
				return
			}
			var src *os.File
			src, err = os.Open(f.path)
			if err != nil {
				return
			}
			_, err = io.Copy(fw, src)
			_ = src.Close()
			if err != nil {
				return
			}
		}
		err = mw.Close()
	}()

	reqCtx := withExpectedFP(ctx, peer.CertFP)
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost,
		peer.BaseURL()+"/api/p2p/receive?offer="+url.QueryEscape(offerID), pr)
	if err != nil {
		_ = pr.Close()
		return nil, err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set(headerOfferToken, offerToken)

	resp, err := c.http.Do(req)
	if err != nil {
		_ = pr.Close()
		return nil, err
	}
	defer resp.Body.Close()
	if _, err := verifyResponsePeerFP(resp, peer.CertFP); err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, &httpStatusError{
			Code: resp.StatusCode,
			Msg:  extractErrorMessage(resp.Body, resp.Status),
		}
	}
	var done struct {
		Files []string `json:"files"`
	}
	_ = json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&done)
	return done.Files, nil
}

func (c *P2PClient) postJSON(parent context.Context, peer Peer, path string, payload []byte, headers map[string]string, out any, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(withExpectedFP(parent, peer.CertFP), timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, peer.BaseURL()+path, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if _, err := verifyResponsePeerFP(resp, peer.CertFP); err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return &httpStatusError{
			Code: resp.StatusCode,
			Msg:  extractErrorMessage(resp.Body, "对方返回 "+resp.Status),
		}
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(out)
}

func (c *P2PClient) getJSON(parent context.Context, peer Peer, path string, headers map[string]string, out any) error {
	ctx := withExpectedFP(parent, peer.CertFP)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, peer.BaseURL()+path, nil)
	if err != nil {
		return err
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if _, err := verifyResponsePeerFP(resp, peer.CertFP); err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return &httpStatusError{
			Code: resp.StatusCode,
			Msg:  extractErrorMessage(resp.Body, "对方返回 "+resp.Status),
		}
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(out)
}
