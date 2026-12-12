package main

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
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

type inMemTransport struct {
	mu       sync.RWMutex
	handlers map[string]http.Handler
}

func (m *inMemTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	m.mu.RLock()
	h := m.handlers[req.URL.Host]
	m.mu.RUnlock()
	if h == nil {
		return nil, http.ErrHandlerTimeout
	}
	clone := req.Clone(req.Context())
	clone.RemoteAddr = "127.0.0.1:54321"
	clone.RequestURI = req.URL.RequestURI()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, clone)
	resp := rec.Result()
	resp.Request = req
	return resp, nil
}

func newTestPair(t *testing.T, autoAccept bool) (senderSrv, recvSrv *Server, do func(method, rawURL string, body io.Reader, contentType string) (*http.Response, error)) {
	t.Helper()
	tr := &inMemTransport{handlers: map[string]http.Handler{}}
	client := &http.Client{Transport: tr}

	senderCfg := &Config{
		ID:          "sender-1",
		Name:        "SenderMac",
		Port:        18612,
		DownloadDir: t.TempDir(),
		AutoAccept:  false,
	}
	recvCfg := &Config{
		ID:          "recv-1",
		Name:        "RecvPC",
		Port:        18613,
		DownloadDir: t.TempDir(),
		AutoAccept:  autoAccept,
	}
	senderSrv = newServer(senderCfg, "test")
	recvSrv = newServer(recvCfg, "test")
	senderSrv.client = client
	recvSrv.client = client
	t.Cleanup(func() {
		senderSrv.stop()
		recvSrv.stop()
	})

	tr.handlers["127.0.0.1:18612"] = senderSrv.handler()
	tr.handlers["127.0.0.1:18613"] = recvSrv.handler()

	senderSrv.peers.Upsert(Peer{
		ID:     "recv-1",
		Name:   "RecvPC",
		IP:     "127.0.0.1",
		Port:   18613,
		OS:     "darwin/arm64",
		Manual: true,
	})
	recvSrv.peers.Upsert(Peer{
		ID:     "sender-1",
		Name:   "SenderMac",
		IP:     "127.0.0.1",
		Port:   18612,
		OS:     "darwin/arm64",
		Manual: true,
	})

	do = func(method, rawURL string, body io.Reader, contentType string) (*http.Response, error) {
		req, err := http.NewRequest(method, rawURL, body)
		if err != nil {
			return nil, err
		}
		if contentType != "" {
			req.Header.Set("Content-Type", contentType)
		}
		return client.Do(req)
	}
	return senderSrv, recvSrv, do
}

func TestOfferStoreAtomicTransitions(t *testing.T) {
	store := NewOfferStore()
	off := store.Create("in", PeerSummary{ID: "p1", Name: "Peer1"}, []OfferFile{{Name: "a.txt", Size: 10}}, 10, StatusPending)

	// 并发尝试 accept / reject，只有一个能成功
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
	store.Upsert(Peer{ID: "lan", Name: "LanPeer", IP: "192.168.1.50", Port: 8612})
	store.Upsert(Peer{ID: "pub", Name: "Public", IP: "8.8.8.8", Port: 8612})

	gossip := store.GossipList()
	if len(gossip) != 1 || gossip[0].ID != "lan" {
		t.Fatalf("expected only lan peer in gossip list, got %+v", gossip)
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

func TestEndToEndFileTransfer(t *testing.T) {
	senderSrv, recvSrv, do := newTestPair(t, true)
	senderBase := "http://127.0.0.1:18612"
	recvBase := "http://127.0.0.1:18613"

	// 1. Prepare
	prepBody, _ := json.Marshal(map[string]any{
		"target": "recv-1",
		"files":  []OfferFile{{Name: "folder/hello.txt", Size: 11}},
	})
	resp, err := do(http.MethodPost, senderBase+"/api/send/prepare", bytes.NewReader(prepBody), "application/json")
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

	// 2. Transfer multipart file
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, err := mw.CreateFormFile("files", "folder/hello.txt")
	if err != nil {
		t.Fatalf("CreateFormFile: %v", err)
	}
	_, _ = fw.Write([]byte("hello world"))
	_ = mw.Close()

	trResp, err := do(http.MethodPost,
		senderBase+"/api/send/transfer?offer="+url.QueryEscape(prepResp.Offer)+"&target=recv-1",
		&buf, mw.FormDataContentType())
	if err != nil {
		t.Fatalf("transfer req failed: %v", err)
	}
	defer trResp.Body.Close()
	if trResp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(trResp.Body)
		t.Fatalf("transfer status %d: %s", trResp.StatusCode, string(b))
	}

	// Verify file saved on receiver with directory structure preserved
	savedPath := filepath.Join(recvSrv.configSnapshot().DownloadDir, "folder", "hello.txt")
	got, err := os.ReadFile(savedPath)
	if err != nil {
		t.Fatalf("read saved file: %v", err)
	}
	if string(got) != "hello world" {
		t.Fatalf("unexpected content: %q", string(got))
	}

	// Verify duplicate receive on same offer is rejected
	dupResp, err := do(http.MethodPost,
		recvBase+"/api/receive?offer="+url.QueryEscape(prepResp.Offer),
		strings.NewReader(""), "")
	if err != nil {
		t.Fatalf("dup receive req failed: %v", err)
	}
	dupResp.Body.Close()
	if dupResp.StatusCode != http.StatusConflict {
		t.Fatalf("expected 409 on duplicate receive, got %d", dupResp.StatusCode)
	}

	// Verify history recorded on both sides and clear works
	if len(senderSrv.hist.List()) != 1 || len(recvSrv.hist.List()) != 1 {
		t.Fatalf("expected 1 history entry on each side, got sender=%d recv=%d",
			len(senderSrv.hist.List()), len(recvSrv.hist.List()))
	}
	clrResp, err := do(http.MethodPost, senderBase+"/api/history/clear", nil, "application/json")
	if err != nil || clrResp.StatusCode != http.StatusOK {
		t.Fatalf("clear history failed: err=%v", err)
	}
	clrResp.Body.Close()
	if len(senderSrv.hist.List()) != 0 {
		t.Fatalf("expected empty history after clear")
	}

	// Verify static Web UI assets are embedded and served
	idxResp, err := do(http.MethodGet, senderBase+"/", nil, "")
	if err != nil || idxResp.StatusCode != http.StatusOK {
		t.Fatalf("GET / failed: err=%v", err)
	}
	idxBody, _ := io.ReadAll(idxResp.Body)
	idxResp.Body.Close()
	if !strings.Contains(string(idxBody), "LanShare") {
		t.Fatalf("GET / did not return expected HTML")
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
	// Force old Updated timestamp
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

func TestTextTransferAutoAccept(t *testing.T) {
	senderSrv, recvSrv, do := newTestPair(t, true)
	senderBase := "http://127.0.0.1:18612"
	recvBase := "http://127.0.0.1:18613"

	msg := "你好 LanShare!\nhttps://example.com/path?a=1&b=2\n第三行文本"
	body, _ := json.Marshal(map[string]any{
		"target": "recv-1",
		"text":   msg,
	})
	resp, err := do(http.MethodPost, senderBase+"/api/send/text", bytes.NewReader(body), "application/json")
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

	// 验证接收端 /api/offers 包含完整文本，方便前端复制
	offResp, err := do(http.MethodGet, recvBase+"/api/offers", nil, "")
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

	// 验证双端历史都记录了文本内容
	sHist := senderSrv.hist.List()
	rHist := recvSrv.hist.List()
	if len(sHist) != 1 || sHist[0].Kind != KindText || sHist[0].Text != msg || sHist[0].Status != StatusDone {
		t.Fatalf("unexpected sender history: %+v", sHist)
	}
	if len(rHist) != 1 || rHist[0].Kind != KindText || rHist[0].Text != msg || rHist[0].Status != StatusDone {
		t.Fatalf("unexpected receiver history: %+v", rHist)
	}
}

func TestTextTransferManualAcceptAndCopy(t *testing.T) {
	_, recvSrv, do := newTestPair(t, false)
	senderBase := "http://127.0.0.1:18612"
	recvBase := "http://127.0.0.1:18613"

	msg := "验证码：849201"
	doneCh := make(chan struct {
		status string
		err    error
	}, 1)

	go func() {
		body, _ := json.Marshal(map[string]any{"target": "recv-1", "text": msg})
		resp, err := do(http.MethodPost, senderBase+"/api/send/text", bytes.NewReader(body), "application/json")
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

	// 等待接收端出现待确认文本 offer
	var pendingID string
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		for _, o := range recvSrv.offers.List() {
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

	// 接收方点击“接受并复制”，accept 接口直接返回文本内容
	accResp, err := do(http.MethodPost, recvBase+"/api/offer/"+url.PathEscape(pendingID)+"/accept", nil, "application/json")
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

	// 发送端轮询应收到 done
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
	_, recvSrv, do := newTestPair(t, false)
	senderBase := "http://127.0.0.1:18612"
	recvBase := "http://127.0.0.1:18613"

	// 空文本应返回 400
	emptyBody, _ := json.Marshal(map[string]any{"target": "recv-1", "text": "   \n\t "})
	resp, err := do(http.MethodPost, senderBase+"/api/send/text", bytes.NewReader(emptyBody), "application/json")
	if err != nil {
		t.Fatalf("empty text req: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for empty text, got %d", resp.StatusCode)
	}

	// 拒绝文本流程
	doneCh := make(chan string, 1)
	go func() {
		body, _ := json.Marshal(map[string]any{"target": "recv-1", "text": "test reject"})
		r, err := do(http.MethodPost, senderBase+"/api/send/text", bytes.NewReader(body), "application/json")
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
		for _, o := range recvSrv.offers.List() {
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

	rejResp, err := do(http.MethodPost, recvBase+"/api/offer/"+url.PathEscape(pendingID)+"/reject", nil, "application/json")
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
