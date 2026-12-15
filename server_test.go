package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// pipeAddr 为内存 net.Pipe 提供自定义远端 IP（用于模拟本机回环或局域网其他主机）。
type pipeAddr string

func (a pipeAddr) Network() string { return "tcp" }
func (a pipeAddr) String() string  { return string(a) }

type customAddrConn struct {
	net.Conn
	localAddr  net.Addr
	remoteAddr net.Addr
}

func (c *customAddrConn) LocalAddr() net.Addr  { return c.localAddr }
func (c *customAddrConn) RemoteAddr() net.Addr { return c.remoteAddr }

// pipeListener 完全基于内存 net.Pipe 实现 net.Listener，无需绑定真实 TCP 端口（沙箱与 CI 均可用），
// 且能够跑真实的 crypto/tls TLS 1.3 握手和 protocolDemux 分流！
type pipeListener struct {
	addr   net.Addr
	ch     chan net.Conn
	closed chan struct{}
	once   sync.Once
}

func newPipeListener(addr string) *pipeListener {
	return &pipeListener{
		addr:   pipeAddr(addr),
		ch:     make(chan net.Conn, 64),
		closed: make(chan struct{}),
	}
}

func (l *pipeListener) Dial(remoteAddr string) (net.Conn, error) {
	c1, c2 := net.Pipe()
	clientConn := &customAddrConn{Conn: c1, localAddr: pipeAddr(remoteAddr), remoteAddr: l.addr}
	serverConn := &customAddrConn{Conn: c2, localAddr: l.addr, remoteAddr: pipeAddr(remoteAddr)}
	select {
	case <-l.closed:
		_ = c1.Close()
		_ = c2.Close()
		return nil, net.ErrClosed
	case l.ch <- serverConn:
		return clientConn, nil
	}
}

func (l *pipeListener) Accept() (net.Conn, error) {
	select {
	case <-l.closed:
		return nil, net.ErrClosed
	case c := <-l.ch:
		return c, nil
	}
}

func (l *pipeListener) Close() error {
	l.once.Do(func() { close(l.closed) })
	return nil
}

func (l *pipeListener) Addr() net.Addr { return l.addr }

type testNode struct {
	srv      *Server
	addr     string
	listener *pipeListener
	localSrv *http.Server
	p2pSrv   *http.Server
	stopMux  func()
}

func newSecureTestPair(t *testing.T, autoAccept bool, recvPin string) (sender, recv *testNode, localDo func(node *testNode, method, path string, body io.Reader, contentType string) (*http.Response, error)) {
	t.Helper()

	senderID, err := newEphemeralIdentity()
	if err != nil {
		t.Fatalf("sender identity: %v", err)
	}
	recvID, err := newEphemeralIdentity()
	if err != nil {
		t.Fatalf("recv identity: %v", err)
	}

	listeners := map[string]*pipeListener{}
	var mu sync.RWMutex
	dialPipe := func(ctx context.Context, _, addr string) (net.Conn, error) {
		mu.RLock()
		ln := listeners[addr]
		mu.RUnlock()
		if ln == nil {
			return nil, net.ErrClosed
		}
		// 模拟来自局域网内另一台设备的源地址
		return ln.Dial("192.168.10.20:54321")
	}

	startNode := func(id, name, addr string, port int, auto bool, pin string, ident *DeviceIdentity) *testNode {
		cfg := &Config{
			ID:          id,
			Name:        name,
			Port:        port,
			DownloadDir: t.TempDir(),
			AutoAccept:  auto,
			Pin:         pin,
		}
		srv := newServer(cfg, "test", ident)
		srv.setP2PDialer(dialPipe)

		pl := newPipeListener(addr)
		mu.Lock()
		listeners[addr] = pl
		mu.Unlock()

		localLn, tlsLn, stopMux := newProtocolDemux(pl, ident.serverTLSConfig())
		localSrv := &http.Server{Handler: srv.localHandler()}
		p2pSrv := &http.Server{Handler: srv.p2pHandler()}
		go func() { _ = localSrv.Serve(localLn) }()
		go func() { _ = p2pSrv.Serve(tlsLn) }()

		node := &testNode{
			srv: srv, addr: addr, listener: pl,
			localSrv: localSrv, p2pSrv: p2pSrv, stopMux: stopMux,
		}
		t.Cleanup(func() {
			_ = localSrv.Close()
			_ = p2pSrv.Close()
			stopMux()
			srv.stop()
		})
		return node
	}

	sender = startNode("sender-1", "SenderMac", "127.0.0.1:18612", 18612, false, "", senderID)
	recv = startNode("recv-1", "RecvPC", "127.0.0.1:18613", 18613, autoAccept, recvPin, recvID)

	sender.srv.peers.Upsert(Peer{
		ID:          "recv-1",
		Name:        "RecvPC",
		IP:          "127.0.0.1",
		Port:        18613,
		OS:          "darwin/arm64",
		CertFP:      recvID.CertSHA256,
		PinRequired: recvPin != "",
		Manual:      true,
	})
	recv.srv.peers.Upsert(Peer{
		ID:     "sender-1",
		Name:   "SenderMac",
		IP:     "127.0.0.1",
		Port:   18612,
		OS:     "darwin/arm64",
		CertFP: senderID.CertSHA256,
		Manual: true,
	})

	// 模拟本机浏览器访问 127.0.0.1:<port> 的明文 HTTP 客户端
	localClient := &http.Client{
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, addr string) (net.Conn, error) {
				mu.RLock()
				ln := listeners[addr]
				mu.RUnlock()
				if ln == nil {
					return nil, net.ErrClosed
				}
				return ln.Dial("127.0.0.1:61000")
			},
		},
	}

	localDo = func(node *testNode, method, path string, body io.Reader, contentType string) (*http.Response, error) {
		req, err := http.NewRequest(method, "http://"+node.addr+path, body)
		if err != nil {
			return nil, err
		}
		if contentType != "" {
			req.Header.Set("Content-Type", contentType)
		}
		return localClient.Do(req)
	}
	return sender, recv, localDo
}

func TestOfferStoreAtomicTransitions(t *testing.T) {
	store := NewOfferStore()
	off := store.Create("in", PeerSummary{ID: "p1", Name: "Peer1"}, []OfferFile{{Name: "a.txt", Size: 10}}, 10, StatusPending)

	var wg sync.WaitGroup
	var mu sync.Mutex
	wins := 0
	for i := 0; i < 16; i++ {
		wg.Add(1)
		target := StatusAccepted
		if i%2 == 1 {
			target = StatusRejected
		}
		go func(tgt string) {
			defer wg.Done()
			if _, ok, swapped := store.CompareAndSwapStatus(off.ID, StatusPending, tgt, ""); ok && swapped {
				mu.Lock()
				wins++
				mu.Unlock()
			}
		}(target)
	}
	wg.Wait()
	if wins != 1 {
		t.Fatalf("expected exactly 1 atomic transition, got %d", wins)
	}
}

func TestPeerStoreGossipExcludesSelfAndLoopback(t *testing.T) {
	store := NewPeerStore(Peer{ID: "self-1", Name: "Me", IP: "127.0.0.1", Port: 8612})
	store.Upsert(Peer{ID: "loop", Name: "Loop", IP: "127.0.0.1", Port: 8613})
	store.Upsert(Peer{ID: "lan", Name: "LanPeer", IP: "192.168.1.50", Port: 8612, CertFP: "abcdef0123456789"})
	store.Upsert(Peer{ID: "pub", Name: "Public", IP: "8.8.8.8", Port: 8612})

	gossip := store.GossipList()
	if len(gossip) != 1 || gossip[0].ID != "lan" {
		t.Fatalf("expected only lan peer in gossip list, got %+v", gossip)
	}
	// 不允许空 CertFP 覆盖已钉扎的 CertFP
	store.Upsert(Peer{ID: "lan", Name: "LanPeer", IP: "192.168.1.50", Port: 8612})
	got, _ := store.Get("lan")
	if got.CertFP != "abcdef0123456789" {
		t.Fatalf("expected pinned CertFP to be preserved, got %q", got.CertFP)
	}
	if !store.Remove("lan") {
		t.Fatalf("expected Remove(lan) to succeed")
	}
	if store.Remove("self-1") {
		t.Fatalf("expected Remove(self) to fail")
	}
}

func TestCreateUniqueFileConcurrent(t *testing.T) {
	dir := t.TempDir()
	base := filepath.Join(dir, "dup.txt")
	const n = 20
	paths := make(chan string, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			f, p, err := createUniqueFile(base)
			if err != nil {
				t.Errorf("createUniqueFile failed: %v", err)
				return
			}
			_ = f.Close()
			paths <- p
		}()
	}
	wg.Wait()
	close(paths)
	seen := map[string]bool{}
	for p := range paths {
		if seen[p] {
			t.Fatalf("duplicate path allocated: %s", p)
		}
		seen[p] = true
	}
	if len(seen) != n {
		t.Fatalf("expected %d unique files, got %d", n, len(seen))
	}
}

func TestEndToEndTLS13FileTransfer(t *testing.T) {
	sender, recv, localDo := newSecureTestPair(t, true, "")

	// 1. Prepare over TLS 1.3
	prepBody, _ := json.Marshal(map[string]any{
		"target": "recv-1",
		"files":  []OfferFile{{Name: "folder/hello.txt", Size: 11}},
	})
	resp, err := localDo(sender, http.MethodPost, "/api/send/prepare", bytes.NewReader(prepBody), "application/json")
	if err != nil {
		t.Fatalf("prepare req failed: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("prepare status %d: %s", resp.StatusCode, string(b))
	}
	var prepResp struct {
		Offer  string `json:"offer"`
		Status string `json:"status"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&prepResp); err != nil {
		t.Fatalf("decode prepare: %v", err)
	}
	if prepResp.Status != StatusAccepted || prepResp.Offer == "" {
		t.Fatalf("unexpected prepare response: %+v", prepResp)
	}

	// 2. Transfer multipart file over TLS 1.3
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, err := mw.CreateFormFile("files", "folder/hello.txt")
	if err != nil {
		t.Fatalf("CreateFormFile: %v", err)
	}
	_, _ = fw.Write([]byte("hello world"))
	_ = mw.Close()

	trResp, err := localDo(sender, http.MethodPost,
		"/api/send/transfer?offer="+url.QueryEscape(prepResp.Offer)+"&target=recv-1",
		&buf, mw.FormDataContentType())
	if err != nil {
		t.Fatalf("transfer req failed: %v", err)
	}
	defer trResp.Body.Close()
	if trResp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(trResp.Body)
		t.Fatalf("transfer status %d: %s", trResp.StatusCode, string(b))
	}

	savedPath := filepath.Join(recv.srv.configSnapshot().DownloadDir, "folder", "hello.txt")
	got, err := os.ReadFile(savedPath)
	if err != nil {
		t.Fatalf("read saved file: %v", err)
	}
	if string(got) != "hello world" {
		t.Fatalf("unexpected content: %q", string(got))
	}

	// Verify history recorded on both sides and clear works
	if len(sender.srv.hist.List()) != 1 || len(recv.srv.hist.List()) != 1 {
		t.Fatalf("expected 1 history entry on each side, got sender=%d recv=%d",
			len(sender.srv.hist.List()), len(recv.srv.hist.List()))
	}
	clrResp, err := localDo(sender, http.MethodPost, "/api/history/clear", nil, "application/json")
	if err != nil || clrResp.StatusCode != http.StatusOK {
		t.Fatalf("clear history failed: err=%v", err)
	}
	clrResp.Body.Close()
	if len(sender.srv.hist.List()) != 0 {
		t.Fatalf("expected empty history after clear")
	}

	// Verify static Web UI assets are embedded and served on local loopback
	idxResp, err := localDo(sender, http.MethodGet, "/", nil, "")
	if err != nil || idxResp.StatusCode != http.StatusOK {
		t.Fatalf("GET / failed: err=%v", err)
	}
	idxBody, _ := io.ReadAll(idxResp.Body)
	idxResp.Body.Close()
	if !strings.Contains(string(idxBody), "LanShare") {
		t.Fatalf("GET / did not return expected HTML")
	}
}

func TestSecurityIsolationAndGuards(t *testing.T) {
	sender, recv, _ := newSecureTestPair(t, true, "")

	// 1. 局域网非回环明文访问单端口 -> 必须被 protocolDemux 拒绝并返回 426 Upgrade Required
	plainConn, err := recv.listener.Dial("192.168.1.99:55555")
	if err != nil {
		t.Fatalf("dial plain: %v", err)
	}
	go func() {
		_, _ = io.WriteString(plainConn, "GET /api/settings HTTP/1.1\r\nHost: 192.168.1.5:8612\r\n\r\n")
	}()
	rawResp, _ := io.ReadAll(plainConn)
	_ = plainConn.Close()
	if !strings.Contains(string(rawResp), "426 Upgrade Required") {
		t.Fatalf("expected 426 for non-loopback plaintext HTTP, got: %q", string(rawResp))
	}

	// 2. 即使通过 TLS 1.3，局域网对端也绝对无法访问管理面路由（/api/settings, /api/history, /api/offers）
	for _, forbiddenPath := range []string{"/api/settings", "/api/history", "/api/offers", "/api/send/text"} {
		ctx := withExpectedFP(context.Background(), recv.srv.identity.CertSHA256)
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+recv.addr+forbiddenPath, nil)
		resp, err := sender.srv.client.Do(req)
		if err != nil {
			t.Fatalf("p2p req %s failed: %v", forbiddenPath, err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusNotFound && resp.StatusCode != http.StatusMethodNotAllowed {
			t.Fatalf("expected 404/405 for management route %s on P2P TLS listener, got %d", forbiddenPath, resp.StatusCode)
		}
	}

	// 3. 验证 P2P 握手确实是 TLS 1.3 且 /api/p2p/info 不泄露本地敏感配置
	ctx := withExpectedFP(context.Background(), recv.srv.identity.CertSHA256)
	infoReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+recv.addr+"/api/p2p/info", nil)
	infoResp, err := sender.srv.client.Do(infoReq)
	if err != nil {
		t.Fatalf("p2p info failed: %v", err)
	}
	defer infoResp.Body.Close()
	if infoResp.TLS == nil || infoResp.TLS.Version != tls.VersionTLS13 {
		t.Fatalf("expected TLS 1.3, got %+v", infoResp.TLS)
	}
	bodyBytes, _ := io.ReadAll(infoResp.Body)
	if strings.Contains(string(bodyBytes), "download_dir") || strings.Contains(string(bodyBytes), "auto_accept") {
		t.Fatalf("p2p info leaked local settings: %s", string(bodyBytes))
	}

	// 4. 证书指纹钉扎防 MITM：传入错误指纹时 TLS 握手必须失败
	wrongCtx := withExpectedFP(context.Background(), strings.Repeat("0", 64))
	mitmReq, _ := http.NewRequestWithContext(wrongCtx, http.MethodGet, "https://"+recv.addr+"/api/p2p/info", nil)
	if resp, err := sender.srv.client.Do(mitmReq); err == nil {
		resp.Body.Close()
		t.Fatal("expected TLS handshake to fail on mismatched certificate fingerprint")
	}

	// 5. 本机管理面防 DNS Rebinding（伪造 Host）与防 CSRF（跨站 Origin）
	rec := httptest.NewRecorder()
	rebindingReq := httptest.NewRequest(http.MethodGet, "http://evil.example:18612/api/info", nil)
	rebindingReq.RemoteAddr = "127.0.0.1:50000"
	rebindingReq.Host = "evil.example:18612"
	sender.srv.localHandler().ServeHTTP(rec, rebindingReq)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for DNS rebinding Host, got %d", rec.Code)
	}

	rec2 := httptest.NewRecorder()
	csrfReq := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:18612/api/settings", strings.NewReader(`{"auto_accept":true}`))
	csrfReq.RemoteAddr = "127.0.0.1:50000"
	csrfReq.Host = "127.0.0.1:18612"
	csrfReq.Header.Set("Origin", "https://evil.example")
	sender.srv.localHandler().ServeHTTP(rec2, csrfReq)
	if rec2.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for cross-origin CSRF POST, got %d", rec2.Code)
	}

	// 6. 单次 Offer Token 防偷窥/劫持：无 Token 或错 Token 访问 /api/p2p/offer/{id} 和 /api/p2p/receive 返回 403
	off := recv.srv.offers.Create("in", PeerSummary{ID: "sender-1", Name: "SenderMac"}, []OfferFile{{Name: "secret.txt", Size: 5}}, 5, StatusAccepted)
	badTokReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+recv.addr+"/api/p2p/offer/"+off.ID, nil)
	badTokReq.Header.Set(headerOfferToken, "wrong-token")
	badTokResp, err := sender.srv.client.Do(badTokReq)
	if err != nil {
		t.Fatalf("offer status req: %v", err)
	}
	badTokResp.Body.Close()
	if badTokResp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for wrong offer token, got %d", badTokResp.StatusCode)
	}

	badRecvReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, "https://"+recv.addr+"/api/p2p/receive?offer="+off.ID, strings.NewReader(""))
	badRecvResp, err := sender.srv.client.Do(badRecvReq)
	if err != nil {
		t.Fatalf("receive without token req: %v", err)
	}
	badRecvResp.Body.Close()
	if badRecvResp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for missing upload token, got %d", badRecvResp.StatusCode)
	}
}

func TestTransferPinProtectionAndRateLimit(t *testing.T) {
	sender, recv, localDo := newSecureTestPair(t, true, "8492")

	// 1. 不带口令发送文本 -> 401 且接收方不生成任何 offer
	noPinBody, _ := json.Marshal(map[string]any{"target": "recv-1", "text": "secret"})
	r1, err := localDo(sender, http.MethodPost, "/api/send/text", bytes.NewReader(noPinBody), "application/json")
	if err != nil {
		t.Fatalf("no-pin req: %v", err)
	}
	r1.Body.Close()
	if r1.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 without PIN, got %d", r1.StatusCode)
	}
	if len(recv.srv.offers.List()) != 0 {
		t.Fatalf("expected 0 offers created when PIN missing")
	}

	// 2. 错误口令 -> 401
	badPinBody, _ := json.Marshal(map[string]any{"target": "recv-1", "text": "secret", "pin": "0000"})
	r2, err := localDo(sender, http.MethodPost, "/api/send/text", bytes.NewReader(badPinBody), "application/json")
	if err != nil {
		t.Fatalf("bad-pin req: %v", err)
	}
	r2.Body.Close()
	if r2.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for wrong PIN, got %d", r2.StatusCode)
	}

	// 3. 正确口令 -> 200 且文本送达
	okPinBody, _ := json.Marshal(map[string]any{"target": "recv-1", "text": "verified secret", "pin": "8492"})
	r3, err := localDo(sender, http.MethodPost, "/api/send/text", bytes.NewReader(okPinBody), "application/json")
	if err != nil {
		t.Fatalf("ok-pin req: %v", err)
	}
	defer r3.Body.Close()
	if r3.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(r3.Body)
		t.Fatalf("expected 200 with correct PIN, got %d: %s", r3.StatusCode, string(b))
	}
	if len(recv.srv.offers.List()) != 1 || recv.srv.offers.List()[0].Text != "verified secret" {
		t.Fatalf("expected text delivered with PIN, got %+v", recv.srv.offers.List())
	}

	// 4. 连续错误口令触发防爆破限流 -> 429 Too Many Requests
	got429 := false
	for i := 0; i < 10; i++ {
		rr, err := localDo(sender, http.MethodPost, "/api/send/text", bytes.NewReader(badPinBody), "application/json")
		if err != nil {
			t.Fatalf("rate limit probe %d: %v", i, err)
		}
		rr.Body.Close()
		if rr.StatusCode == http.StatusTooManyRequests {
			got429 = true
			break
		}
	}
	if !got429 {
		t.Fatal("expected 429 rate limit after repeated wrong PIN attempts")
	}
}

func TestTextTransferAutoAccept(t *testing.T) {
	sender, recv, localDo := newSecureTestPair(t, true, "")

	msg := "你好 LanShare!\nhttps://example.com/path?a=1&b=2\n第三行文本"
	body, _ := json.Marshal(map[string]any{
		"target": "recv-1",
		"text":   msg,
	})
	resp, err := localDo(sender, http.MethodPost, "/api/send/text", bytes.NewReader(body), "application/json")
	if err != nil {
		t.Fatalf("send text failed: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("expected 200, got %d: %s", resp.StatusCode, string(b))
	}
	var res struct {
		Offer  string `json:"offer"`
		Status string `json:"status"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		t.Fatalf("decode resp: %v", err)
	}
	if res.Status != StatusDone || res.Offer == "" {
		t.Fatalf("expected done status, got %+v", res)
	}

	offResp, err := localDo(recv, http.MethodGet, "/api/offers", nil, "")
	if err != nil {
		t.Fatalf("get offers: %v", err)
	}
	defer offResp.Body.Close()
	var offers []Offer
	if err := json.NewDecoder(offResp.Body).Decode(&offers); err != nil {
		t.Fatalf("decode offers: %v", err)
	}
	if len(offers) != 1 || offers[0].Kind != KindText || offers[0].Text != msg || offers[0].Status != StatusDone {
		t.Fatalf("unexpected receiver offers: %+v", offers)
	}

	sHist := sender.srv.hist.List()
	rHist := recv.srv.hist.List()
	if len(sHist) != 1 || sHist[0].Kind != KindText || sHist[0].Text != msg || sHist[0].Status != StatusDone {
		t.Fatalf("unexpected sender history: %+v", sHist)
	}
	if len(rHist) != 1 || rHist[0].Kind != KindText || rHist[0].Text != msg || rHist[0].Status != StatusDone {
		t.Fatalf("unexpected receiver history: %+v", rHist)
	}
}

func TestTextTransferManualAcceptAndCopy(t *testing.T) {
	sender, recv, localDo := newSecureTestPair(t, false, "")

	msg := "验证码：849201"
	doneCh := make(chan struct {
		status string
		err    error
	}, 1)

	go func() {
		body, _ := json.Marshal(map[string]any{"target": "recv-1", "text": msg})
		resp, err := localDo(sender, http.MethodPost, "/api/send/text", bytes.NewReader(body), "application/json")
		if err != nil {
			doneCh <- struct {
				status string
				err    error
			}{"", err}
			return
		}
		defer resp.Body.Close()
		var out struct {
			Status string `json:"status"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&out)
		doneCh <- struct {
			status string
			err    error
		}{out.Status, nil}
	}()

	var pendingID string
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		for _, o := range recv.srv.offers.List() {
			if o.Kind == KindText && o.Status == StatusPending {
				pendingID = o.ID
				break
			}
		}
		if pendingID != "" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if pendingID == "" {
		t.Fatal("timed out waiting for pending text offer")
	}

	accResp, err := localDo(recv, http.MethodPost, "/api/offer/"+url.PathEscape(pendingID)+"/accept", nil, "application/json")
	if err != nil {
		t.Fatalf("accept failed: %v", err)
	}
	defer accResp.Body.Close()
	if accResp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(accResp.Body)
		t.Fatalf("accept status %d: %s", accResp.StatusCode, string(b))
	}
	var accOut struct {
		OK     bool   `json:"ok"`
		Status string `json:"status"`
		Text   string `json:"text"`
	}
	if err := json.NewDecoder(accResp.Body).Decode(&accOut); err != nil {
		t.Fatalf("decode accept: %v", err)
	}
	if !accOut.OK || accOut.Status != StatusDone || accOut.Text != msg {
		t.Fatalf("unexpected accept payload: %+v", accOut)
	}

	select {
	case r := <-doneCh:
		if r.err != nil || r.status != StatusDone {
			t.Fatalf("sender expected done, got status=%q err=%v", r.status, r.err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for sender completion")
	}
}

func TestTextTransferValidationAndReject(t *testing.T) {
	sender, recv, localDo := newSecureTestPair(t, false, "")

	emptyBody, _ := json.Marshal(map[string]any{"target": "recv-1", "text": "   \n\t "})
	resp, err := localDo(sender, http.MethodPost, "/api/send/text", bytes.NewReader(emptyBody), "application/json")
	if err != nil {
		t.Fatalf("empty text req: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for empty text, got %d", resp.StatusCode)
	}

	doneCh := make(chan string, 1)
	go func() {
		body, _ := json.Marshal(map[string]any{"target": "recv-1", "text": "test reject"})
		r, err := localDo(sender, http.MethodPost, "/api/send/text", bytes.NewReader(body), "application/json")
		if err != nil {
			doneCh <- "err:" + err.Error()
			return
		}
		defer r.Body.Close()
		var out struct {
			Status string `json:"status"`
		}
		_ = json.NewDecoder(r.Body).Decode(&out)
		doneCh <- out.Status
	}()

	var pendingID string
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		for _, o := range recv.srv.offers.List() {
			if o.Kind == KindText && o.Status == StatusPending {
				pendingID = o.ID
				break
			}
		}
		if pendingID != "" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if pendingID == "" {
		t.Fatal("timed out waiting for pending reject offer")
	}

	rejResp, err := localDo(recv, http.MethodPost, "/api/offer/"+url.PathEscape(pendingID)+"/reject", nil, "application/json")
	if err != nil {
		t.Fatalf("reject failed: %v", err)
	}
	rejResp.Body.Close()
	if rejResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on reject, got %d", rejResp.StatusCode)
	}

	select {
	case st := <-doneCh:
		if st != StatusRejected {
			t.Fatalf("expected sender status rejected, got %q", st)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for rejected status")
	}
}

func TestSplitShellArgs(t *testing.T) {
	got := splitShellArgs(`send 1 "/Users/a b/file.txt" 'my folder/doc.pdf' plain\ path.txt`)
	want := []string{"send", "1", "/Users/a b/file.txt", "my folder/doc.pdf", "plain path.txt"}
	if len(got) != len(want) {
		t.Fatalf("got %q, want %q", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("arg[%d]=%q, want %q", i, got[i], want[i])
		}
	}
}

func TestSanitizeAndNotifyHelpers(t *testing.T) {
	if _, err := sanitizeRelPath("../../etc/passwd"); err == nil {
		t.Fatal("expected traversal path to be rejected")
	}
	clean, err := sanitizeRelPath(`dir\sub/file:name?.txt`)
	if err != nil || !strings.Contains(clean, "file_name_.txt") {
		t.Fatalf("unexpected sanitized path: %q, err=%v", clean, err)
	}
	ps := escapePowerShellSingle("hi 'world' $(calc)")
	if ps != "hi ''world'' $(calc)" {
		t.Fatalf("unexpected powershell escape: %q", ps)
	}
	if truncateRunes("你好世界测试", 4) != "你好世界" {
		t.Fatalf("truncateRunes broke UTF-8")
	}
}

func TestExpireStaleActiveOffers(t *testing.T) {
	store := NewOfferStore()
	off := store.Create("in", PeerSummary{ID: "p1", Name: "P1"}, []OfferFile{{Name: "a.bin", Size: 100}}, 100, StatusAccepted)
	store.mu.Lock()
	store.byID[off.ID].Updated = time.Now().Add(-5 * time.Minute).Unix()
	store.mu.Unlock()

	store.ExpireStaleActive(2*time.Minute, 3*time.Minute)
	snap, ok := store.Snapshot(off.ID)
	if !ok || snap.Status != StatusExpired {
		t.Fatalf("expected stale accepted offer to expire, got %+v", snap)
	}
	if !store.Dismiss(off.ID) {
		t.Fatalf("expected finished offer to be dismissable")
	}
}

func TestCollectSendFilesTrailingSlashAndHome(t *testing.T) {
	dir := t.TempDir()
	photosDir := filepath.Join(dir, "photos")
	if err := os.MkdirAll(filepath.Join(photosDir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(photosDir, "sub", "a.jpg"), []byte("img"), 0o644); err != nil {
		t.Fatal(err)
	}
	// 带尾部斜杠的目录必须保留顶层目录名 photos/
	withSlash := photosDir + string(filepath.Separator)
	files, total, err := collectSendFiles([]string{withSlash})
	if err != nil {
		t.Fatalf("collectSendFiles failed: %v", err)
	}
	if len(files) != 1 || total != 3 {
		t.Fatalf("unexpected files/total: %+v %d", files, total)
	}
	if got := filepath.ToSlash(files[0].rel); got != "photos/sub/a.jpg" {
		t.Fatalf("expected top-level folder preserved as photos/sub/a.jpg, got %q", got)
	}

	// 文件名以 ~ 开头（非 ~/）不应被误展开到 HOME
	if got := expandHomePath("~backup.txt", "/home/test"); got != "~backup.txt" {
		t.Fatalf("expected ~backup.txt untouched, got %q", got)
	}
	if got := expandHomePath("~/docs/a.txt", "/home/test"); got != filepath.Join("/home/test", "docs/a.txt") {
		t.Fatalf("expected ~/docs/a.txt expanded, got %q", got)
	}
}

func TestPinnedTransportNoPoolReuseAcrossFingerprints(t *testing.T) {
	sender, recv, _ := newSecureTestPair(t, true, "secret-pin")

	// 1. 先做一次无预期指纹的探测（类似 probeAddress），确认其不会把连接放进 pinned 池
	p, err := sender.srv.p2p.Probe(context.Background(), recv.addr)
	if err != nil || p.CertFP != recv.srv.identity.CertSHA256 {
		t.Fatalf("probe failed: peer=%+v err=%v", p, err)
	}

	// 2. 紧接着以错误指纹发送带 PIN 的请求：必须在 TLS 握手阶段即阻断，绝不把 PIN 发给对端
	wrongPeer := Peer{
		ID:     "recv-1",
		Name:   "RecvPC",
		IP:     "127.0.0.1",
		Port:   18613,
		CertFP: strings.Repeat("a", 64),
	}
	_, err = sender.srv.p2p.SendText(context.Background(), wrongPeer, PeerSummary{ID: "sender-1", Name: "SenderMac"}, "top-secret", "secret-pin")
	if err == nil {
		t.Fatal("expected TLS pinning failure before sending request")
	}
	if len(recv.srv.offers.List()) != 0 {
		t.Fatalf("expected 0 offers on receiver when pinned handshake failed, got %d", len(recv.srv.offers.List()))
	}
}

func TestPeerStoreTOFUAndAntiSpoofing(t *testing.T) {
	dataDir := t.TempDir()
	fpA := strings.Repeat("a", 64)
	fpEvil := strings.Repeat("e", 64)

	self := Peer{ID: "self-1", Name: "Me", IP: "127.0.0.1", Port: 8612}
	store := NewPeerStoreWithDir(self, dataDir)
	store.Upsert(Peer{ID: "peer-1", Name: "Mac", IP: "192.168.1.10", Port: 8612, CertFP: fpA, Manual: true})
	store.MarkTrusted("peer-1", fpA, "Mac")

	// 1. 局域网伪造 UDP/mDNS 广播试图劫持手动设备的 IP 与指纹 -> 必须被忽略
	store.UpsertDiscovery(Peer{ID: "peer-1", Name: "EvilMac", IP: "192.168.1.99", Port: 8612, CertFP: fpEvil})
	got, ok := store.Get("peer-1")
	if !ok || got.IP != "192.168.1.10" || got.CertFP != fpA {
		t.Fatalf("spoofed discovery overwrote manual peer: %+v", got)
	}

	// 2. 重启后加载持久化 trusted_peers.json：收到同一设备 ID 的新指纹广播 -> 标记 CertFPChanged，不静默替换
	store2 := NewPeerStoreWithDir(self, dataDir)
	store2.UpsertDiscovery(Peer{ID: "peer-1", Name: "Mac", IP: "192.168.1.10", Port: 8612, CertFP: fpEvil})
	got2, ok := store2.Get("peer-1")
	if !ok || !got2.CertFPChanged || got2.CertFP != fpA || got2.PendingCertFP != fpEvil {
		t.Fatalf("expected TOFU CertFPChanged flag, got %+v", got2)
	}

	// 3. 用户显式信任新指纹后恢复正常并持久化
	trustedPeer, ok := store2.TrustPending("peer-1")
	if !ok || trustedPeer.CertFPChanged || trustedPeer.CertFP != fpEvil {
		t.Fatalf("expected TrustPending to accept new FP, got %+v", trustedPeer)
	}
}

func TestReceiveOfferIntegrityAndPartCleanup(t *testing.T) {
	sender, recv, localDo := newSecureTestPair(t, true, "")

	// 1. 声明 5 字节文件，实际上传 100 字节 -> 拒绝且不留残留文件与 .part
	prepBody, _ := json.Marshal(map[string]any{
		"target": "recv-1",
		"files":  []OfferFile{{Name: "tiny.txt", Size: 5}},
	})
	resp, err := localDo(sender, http.MethodPost, "/api/send/prepare", bytes.NewReader(prepBody), "application/json")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("prepare failed: err=%v resp=%v", err, resp)
	}
	var prep struct {
		Offer string `json:"offer"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&prep)
	resp.Body.Close()

	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, _ := mw.CreateFormFile("files", "tiny.txt")
	_, _ = fw.Write(bytes.Repeat([]byte("X"), 100))
	_ = mw.Close()

	trResp, err := localDo(sender, http.MethodPost,
		"/api/send/transfer?offer="+url.QueryEscape(prep.Offer)+"&target=recv-1",
		&buf, mw.FormDataContentType())
	if err != nil {
		t.Fatalf("transfer req err: %v", err)
	}
	trResp.Body.Close()
	if trResp.StatusCode == http.StatusOK {
		t.Fatal("expected oversized upload to be rejected")
	}

	entries, _ := os.ReadDir(recv.srv.configSnapshot().DownloadDir)
	if len(entries) != 0 {
		t.Fatalf("expected 0 residual files in download dir after failed upload, got %d", len(entries))
	}

	// 2. 上传未在 Offer 中声明的文件名 -> 拒绝
	prepBody2, _ := json.Marshal(map[string]any{
		"target": "recv-1",
		"files":  []OfferFile{{Name: "approved.txt", Size: 5}},
	})
	resp2, _ := localDo(sender, http.MethodPost, "/api/send/prepare", bytes.NewReader(prepBody2), "application/json")
	var prep2 struct {
		Offer string `json:"offer"`
	}
	_ = json.NewDecoder(resp2.Body).Decode(&prep2)
	resp2.Body.Close()

	var buf2 bytes.Buffer
	mw2 := multipart.NewWriter(&buf2)
	fw2, _ := mw2.CreateFormFile("files", "evil.exe")
	_, _ = fw2.Write([]byte("12345"))
	_ = mw2.Close()

	trResp2, _ := localDo(sender, http.MethodPost,
		"/api/send/transfer?offer="+url.QueryEscape(prep2.Offer)+"&target=recv-1",
		&buf2, mw2.FormDataContentType())
	trResp2.Body.Close()
	if trResp2.StatusCode == http.StatusOK {
		t.Fatal("expected unapproved filename to be rejected")
	}
}

func TestSenderCancelNotifiesReceiver(t *testing.T) {
	sender, recv, _ := newSecureTestPair(t, false, "")

	ctx, cancel := context.WithCancel(context.Background())
	from := PeerSummary{ID: "sender-1", Name: "SenderMac", OS: "darwin/arm64"}
	peer, _ := sender.srv.peers.Get("recv-1")
	resp, err := sender.srv.p2p.SendOffer(ctx, peer, from, []OfferFile{{Name: "a.txt", Size: 3}}, 3, "")
	if err != nil || resp.Status != StatusPending {
		t.Fatalf("SendOffer failed: resp=%+v err=%v", resp, err)
	}

	doneCh := make(chan string, 1)
	go func() {
		doneCh <- sender.srv.p2p.WaitDecision(ctx, sender.srv.done, peer, resp.ID, resp.Token, 10*time.Second)
	}()

	time.Sleep(50 * time.Millisecond)
	cancel()

	if st := <-doneCh; st != StatusCancelled {
		t.Fatalf("expected sender status cancelled, got %q", st)
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if snap, ok := recv.srv.offers.Snapshot(resp.ID); ok && snap.Status == StatusCancelled {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	snap, _ := recv.srv.offers.Snapshot(resp.ID)
	t.Fatalf("expected receiver offer to become cancelled, got %+v", snap)
}

func TestTermCopyTargetsPendingTextNotFile(t *testing.T) {
	_, recv, _ := newSecureTestPair(t, false, "")
	fileOff := recv.srv.offers.Create("in", PeerSummary{ID: "p1", Name: "P1"}, []OfferFile{{Name: "a.bin", Size: 10}}, 10, StatusPending)
	textOff := recv.srv.offers.CreateText("in", PeerSummary{ID: "p1", Name: "P1"}, "hello text", StatusPending)

	ui := &termUI{srv: recv.srv, noticed: map[string]bool{}, tracked: map[string]bool{}}
	ui.cmdDecide(true, false, KindText)

	fSnap, _ := recv.srv.offers.Snapshot(fileOff.ID)
	tSnap, _ := recv.srv.offers.Snapshot(textOff.ID)
	if fSnap.Status != StatusPending {
		t.Fatalf("expected file offer to stay pending, got %q", fSnap.Status)
	}
	if tSnap.Status != StatusDone {
		t.Fatalf("expected text offer to be accepted/done, got %q", tSnap.Status)
	}
}

func TestSecFetchSiteCSRFAndOpenPathGuard(t *testing.T) {
	sender, _, _ := newSecureTestPair(t, true, "")

	// 1. Sec-Fetch-Site: cross-site 无 Origin 也必须被拦截
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:18612/api/settings", strings.NewReader(`{"auto_accept":true}`))
	req.RemoteAddr = "127.0.0.1:50000"
	req.Host = "127.0.0.1:18612"
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	sender.srv.localHandler().ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for Sec-Fetch-Site cross-site, got %d", rec.Code)
	}

	// 2. /api/open 禁止访问接收目录之外的任意系统路径
	rec2 := httptest.NewRecorder()
	openReq := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:18612/api/open", strings.NewReader(`{"path":"/etc/passwd"}`))
	openReq.RemoteAddr = "127.0.0.1:50000"
	openReq.Host = "127.0.0.1:18612"
	sender.srv.localHandler().ServeHTTP(rec2, openReq)
	if rec2.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for /api/open outside download dir, got %d", rec2.Code)
	}
}

func TestHistoryPersistenceAndDetectBinaryMode(t *testing.T) {
	dir := t.TempDir()
	h := NewHistoryWithDir(dir)
	h.Add(HistoryEntry{Kind: KindText, Dir: "in", Peer: "Mac", Text: "saved msg", Total: 9, Status: StatusDone})

	h2 := NewHistoryWithDir(dir)
	list := h2.List()
	if len(list) != 1 || list[0].Text != "saved msg" {
		t.Fatalf("expected persisted history entry, got %+v", list)
	}

	cases := map[string]string{
		"lanshare":                    "",
		"/usr/local/bin/lanshare-term": "term",
		"/usr/local/bin/lanshare-web":  "web",
		"lanshare-term.exe":            "term",
		"lanshare-web.exe":             "web",
	}
	for arg0, want := range cases {
		if got := detectBinaryMode(arg0); got != want {
			t.Fatalf("detectBinaryMode(%q)=%q, want %q", arg0, got, want)
		}
	}
}

func TestSSEEventsStream(t *testing.T) {
	sender, _, localDo := newSecureTestPair(t, true, "")
	resp, err := localDo(sender, http.MethodGet, "/api/events", nil, "")
	if err != nil {
		t.Fatalf("sse connect failed: %v", err)
	}
	defer resp.Body.Close()
	if !strings.Contains(resp.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("unexpected content type: %s", resp.Header.Get("Content-Type"))
	}

	gotCh := make(chan string, 1)
	go func() {
		buf := make([]byte, 512)
		var out strings.Builder
		for {
			n, err := resp.Body.Read(buf)
			if n > 0 {
				out.Write(buf[:n])
				if strings.Contains(out.String(), "event: update") {
					gotCh <- out.String()
					return
				}
			}
			if err != nil {
				return
			}
		}
	}()

	time.Sleep(30 * time.Millisecond)
	sender.srv.hist.Add(HistoryEntry{Kind: KindText, Dir: "out", Peer: "P", Text: "hi", Total: 2, Status: StatusDone})

	select {
	case data := <-gotCh:
		if !strings.Contains(data, "event: ready") || !strings.Contains(data, "history") {
			t.Fatalf("unexpected SSE payload: %q", data)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for SSE update event")
	}
}
