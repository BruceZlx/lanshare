package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/grandcat/zeroconf"
)

// EventBroker 向本机 Web UI 的 SSE 连接广播轻量变更通知（peers / offers / history / info）。
type EventBroker struct {
	mu   sync.Mutex
	subs map[chan string]struct{}
}

func newEventBroker() *EventBroker {
	return &EventBroker{subs: map[chan string]struct{}{}}
}

func (b *EventBroker) Subscribe() (chan string, func()) {
	ch := make(chan string, 16)
	b.mu.Lock()
	b.subs[ch] = struct{}{}
	b.mu.Unlock()
	return ch, func() {
		b.mu.Lock()
		delete(b.subs, ch)
		b.mu.Unlock()
	}
}

func (b *EventBroker) Publish(kind string) {
	b.mu.Lock()
	for ch := range b.subs {
		select {
		case ch <- kind:
		default:
			// 队列已满说明客户端尚未消费前一条更新，跳过以避免阻塞服务端
		}
	}
	b.mu.Unlock()
}

// Server 是每台设备上运行的本地服务：
//   - localHandler: 仅限本机回环访问的 Web UI 与管理控制面（防局域网越权 / DNS Rebinding / CSRF）
//   - p2pHandler:   强制 TLS 1.3 加密的局域网设备间数据与信令面（含证书指纹校验、可选口令与单次令牌）
type Server struct {
	cfg       *Config
	savedPort int // 配置文件里记录的默认端口（避免临时顺延端口污染配置）
	version   string
	identity  *DeviceIdentity
	pinLimit  *pinLimiter

	peers  *PeerStore
	offers *OfferStore
	hist   *History
	events *EventBroker

	p2p    *P2PClient   // 设备间互访用的 TLS 1.3 客户端
	client *http.Client // 指向 p2p.http（供测试与直连调用）

	mdns   *zeroconf.Server
	mdnsMu sync.Mutex

	cfgMu    sync.Mutex
	done     chan struct{}
	stopOnce sync.Once
}

func newServer(cfg *Config, version string, identity *DeviceIdentity) *Server {
	return newServerWithDir(cfg, version, identity, "", cfg.Port)
}

func newServerWithDir(cfg *Config, version string, identity *DeviceIdentity, dataDir string, savedPort int) *Server {
	if identity == nil {
		var err error
		identity, err = newEphemeralIdentity()
		if err != nil {
			panic("生成 TLS 身份证书失败: " + err.Error())
		}
	}
	if savedPort <= 0 || savedPort > 65535 {
		savedPort = cfg.Port
	}
	selfPeer := Peer{
		ID:          cfg.ID,
		Name:        cfg.Name,
		IP:          "127.0.0.1",
		Port:        cfg.Port,
		OS:          goosArch(),
		CertFP:      identity.CertSHA256,
		ShortFP:     identity.ShortFP,
		PinRequired: cfg.Pin != "",
	}
	p2p := newP2PClient(nil)
	events := newEventBroker()
	peers := NewPeerStoreWithDir(selfPeer, dataDir)
	offers := NewOfferStore()
	hist := NewHistoryWithDir(dataDir)

	peers.SetOnChange(func() { events.Publish("peers") })
	offers.SetOnChange(func() { events.Publish("offers") })
	hist.SetOnChange(func() { events.Publish("history") })

	return &Server{
		cfg:       cfg,
		savedPort: savedPort,
		version:   version,
		identity:  identity,
		pinLimit:  newPinLimiter(),
		peers:     peers,
		offers:    offers,
		hist:      hist,
		events:    events,
		p2p:       p2p,
		client:    p2p.http,
		done:      make(chan struct{}),
	}
}

func (s *Server) setP2PDialer(dialFn func(ctx context.Context, network, addr string) (net.Conn, error)) {
	s.p2p = newP2PClient(dialFn)
	s.client = s.p2p.http
}

func (s *Server) configSnapshot() Config {
	s.cfgMu.Lock()
	defer s.cfgMu.Unlock()
	return *s.cfg
}

func (s *Server) stop() {
	s.stopOnce.Do(func() {
		s.stopAnnounce()
		close(s.done)
	})
}

func goosArch() string { return runtime.GOOS + "/" + runtime.GOARCH }

// isCGNAT 判断是否为 RFC 6598 共享地址段（100.64.0.0/10，常见于 Tailscale / ZeroTier 等虚拟局域网）。
func isCGNAT(ip net.IP) bool {
	ip4 := ip.To4()
	return ip4 != nil && ip4[0] == 100 && ip4[1] >= 64 && ip4[1] <= 127
}

func isLanAddr(ip net.IP) bool {
	return ip != nil && (ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || isCGNAT(ip))
}

func requestRemoteIP(r *http.Request) net.IP {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	return net.ParseIP(strings.Trim(host, "[]"))
}

func isAllowedLocalHost(hostHeader string) bool {
	host := strings.TrimSpace(hostHeader)
	if host == "" {
		return false
	}
	h, _, err := net.SplitHostPort(host)
	if err != nil {
		h = host
	}
	h = strings.ToLower(strings.Trim(h, "[]"))
	return h == "127.0.0.1" || h == "localhost" || h == "::1"
}

func isAllowedLocalOrigin(origin string) bool {
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return false
	}
	return isAllowedLocalHost(u.Host)
}

// localGuard 严格限定本机管理界面与控制 API 只能由本机回环访问，同时防范 DNS Rebinding 与 CSRF。
func (s *Server) localGuard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip := requestRemoteIP(r)
		if ip == nil || !ip.IsLoopback() {
			writeErr(w, http.StatusForbidden, "管理界面仅允许本机访问")
			return
		}
		if !isAllowedLocalHost(r.Host) {
			writeErr(w, http.StatusForbidden, "无效的本地 Host 头")
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions {
			if sfs := strings.ToLower(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site"))); sfs != "" && sfs != "same-origin" && sfs != "none" {
				writeErr(w, http.StatusForbidden, "拒绝跨站请求")
				return
			}
			if origin := r.Header.Get("Origin"); origin != "" && !isAllowedLocalOrigin(origin) {
				writeErr(w, http.StatusForbidden, "拒绝跨站请求")
				return
			}
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}

// p2pGuard 限制局域网设备间协议面必须通过 TLS 1.3 且来源为局域网或本机。
func (s *Server) p2pGuard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !isLanAddr(requestRemoteIP(r)) {
			writeErr(w, http.StatusForbidden, "LanShare 仅允许局域网内访问")
			return
		}
		if r.TLS == nil || r.TLS.Version < tls.VersionTLS13 {
			writeErr(w, http.StatusUpgradeRequired, "需要 TLS 1.3 加密连接")
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		next.ServeHTTP(w, r)
	})
}

// localHandler 仅暴露给本机浏览器（http://127.0.0.1:<port>）的 Web UI 与本机控制 API。
func (s *Server) localHandler() http.Handler {
	mux := http.NewServeMux()

	static := http.FileServerFS(mustSub(webFS, "web"))
	mux.Handle("GET /", noStore(static))

	mux.HandleFunc("GET /api/events", s.handleEvents)
	mux.HandleFunc("GET /api/info", s.handleInfo)
	mux.HandleFunc("POST /api/settings", s.handleSettings)
	mux.HandleFunc("POST /api/open", s.handleOpenPath)

	mux.HandleFunc("GET /api/peers", s.handlePeers)
	mux.HandleFunc("POST /api/peers/add", s.handlePeerAdd)
	mux.HandleFunc("POST /api/peers/{id}/trust", s.handlePeerTrust)
	mux.HandleFunc("DELETE /api/peers/{id}", s.handlePeerRemove)

	mux.HandleFunc("POST /api/send/prepare", s.handleSendPrepare)
	mux.HandleFunc("POST /api/send/transfer", s.handleSendTransfer)
	mux.HandleFunc("POST /api/send/text", s.handleSendText)

	mux.HandleFunc("GET /api/offers", s.handleOffers)
	mux.HandleFunc("DELETE /api/offer/{id}", s.handleOfferDismiss)
	mux.HandleFunc("POST /api/offer/{id}/accept", s.handleOfferAccept)
	mux.HandleFunc("POST /api/offer/{id}/reject", s.handleOfferReject)

	mux.HandleFunc("GET /api/history", s.handleHistory)
	mux.HandleFunc("POST /api/history/clear", s.handleHistoryClear)

	return s.localGuard(mux)
}

// p2pHandler 仅暴露给局域网对端设备（强制 TLS 1.3）的最小化传输协议面。
// 严禁在此暴露 /api/settings、/api/history、/api/offers、/api/send/*、/api/open 或 Web UI。
func (s *Server) p2pHandler() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /api/p2p/info", s.handleP2PInfo)
	mux.HandleFunc("POST /api/p2p/offer", s.handleP2POffer)
	mux.HandleFunc("GET /api/p2p/offer/{id}", s.handleP2POfferStatus)
	mux.HandleFunc("POST /api/p2p/offer/{id}/cancel", s.handleP2POfferCancel)
	mux.HandleFunc("POST /api/p2p/receive", s.handleP2PReceive)
	mux.HandleFunc("POST /api/p2p/text", s.handleP2PTextReceive)

	return s.p2pGuard(mux)
}

func mustSub(f fs.FS, name string) fs.FS {
	sub, err := fs.Sub(f, name)
	if err != nil {
		panic(err)
	}
	return sub
}

func noStore(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

// ---------- JSON 工具 ----------

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

func readJSON(w http.ResponseWriter, r *http.Request, v any, maxBytes int64) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		writeErr(w, http.StatusBadRequest, "无效的请求数据: "+err.Error())
		return false
	}
	return true
}

// ---------- 本机 SSE 实时事件流 ----------

func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeErr(w, http.StatusInternalServerError, "不支持流式推送")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	ch, unsub := s.events.Subscribe()
	defer unsub()

	_, _ = fmt.Fprint(w, "event: ready\ndata: {}\n\n")
	flusher.Flush()

	ping := time.NewTicker(20 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-s.done:
			return
		case kind := <-ch:
			_, _ = fmt.Fprintf(w, "event: update\ndata: %q\n\n", kind)
			flusher.Flush()
		case <-ping.C:
			_, _ = fmt.Fprint(w, ": ping\n\n")
			flusher.Flush()
		}
	}
}

// ---------- 基础 API ----------

// handleInfo 仅对本机返回完整配置与安全状态（不返回明文口令）。
func (s *Server) handleInfo(w http.ResponseWriter, r *http.Request) {
	cfg := s.configSnapshot()
	writeJSON(w, http.StatusOK, map[string]any{
		"id":           cfg.ID,
		"name":         cfg.Name,
		"os":           goosArch(),
		"version":      s.version,
		"port":         cfg.Port,
		"download_dir": cfg.DownloadDir,
		"auto_accept":  cfg.AutoAccept,
		"pin_enabled":  cfg.Pin != "",
		"cert_fp":      s.identity.CertSHA256,
		"short_fp":     s.identity.ShortFP,
		"tls":          "TLS 1.3",
		"addrs":        lanIPs(),
	})
}

// handleP2PInfo 对局域网其他设备返回最小化的身份与安全参数（绝不泄露保存目录或自动接收状态）。
func (s *Server) handleP2PInfo(w http.ResponseWriter, r *http.Request) {
	cfg := s.configSnapshot()
	writeJSON(w, http.StatusOK, map[string]any{
		"id":           cfg.ID,
		"name":         cfg.Name,
		"os":           goosArch(),
		"version":      s.version,
		"cert_fp":      s.identity.CertSHA256,
		"pin_required": cfg.Pin != "",
	})
}

func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name        string  `json:"name"`
		DownloadDir string  `json:"download_dir"`
		AutoAccept  *bool   `json:"auto_accept"`
		Pin         *string `json:"pin"` // nil=保持不变；""=关闭口令；非空=设置新口令
	}
	if !readJSON(w, r, &req, 64<<10) {
		return
	}
	announceChanged := false
	s.cfgMu.Lock()
	if n := strings.TrimSpace(req.Name); n != "" {
		n = truncateRunes(n, 64)
		if n != s.cfg.Name {
			s.cfg.Name = n
			announceChanged = true
		}
	}
	if d := strings.TrimSpace(req.DownloadDir); d != "" && d != s.cfg.DownloadDir {
		if err := osMkdirAll(d); err != nil {
			s.cfgMu.Unlock()
			writeErr(w, http.StatusBadRequest, "目录不可用: "+err.Error())
			return
		}
		s.cfg.DownloadDir = d
	}
	if req.AutoAccept != nil {
		s.cfg.AutoAccept = *req.AutoAccept
	}
	if req.Pin != nil {
		pin := truncateRunes(strings.TrimSpace(*req.Pin), 64)
		if (pin != "") != (s.cfg.Pin != "") {
			announceChanged = true
		}
		s.cfg.Pin = pin
	}
	toSave := *s.cfg
	toSave.Port = s.savedPort
	err := toSave.Save()
	name := s.cfg.Name
	port := s.cfg.Port
	dir := s.cfg.DownloadDir
	auto := s.cfg.AutoAccept
	pinEnabled := s.cfg.Pin != ""
	s.cfgMu.Unlock()

	if err != nil {
		writeErr(w, http.StatusInternalServerError, "保存配置失败: "+err.Error())
		return
	}
	s.peers.UpdateSelf(name, port)
	s.peers.UpdateSelfSecurity(s.identity.CertSHA256, pinEnabled)
	s.events.Publish("info")
	if announceChanged {
		go func() {
			if err := s.startAnnounce(); err != nil {
				log.Printf("[discovery] 重新广播失败: %v", err)
			}
		}()
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": true, "name": name, "download_dir": dir, "auto_accept": auto, "pin_enabled": pinEnabled,
	})
}

func osMkdirAll(dir string) error {
	if !filepath.IsAbs(filepath.Clean(dir)) {
		return fmt.Errorf("请使用绝对路径")
	}
	return os.MkdirAll(dir, 0o755)
}

// handleOpenPath 在系统文件管理器中打开接收目录或定位已接收的文件（严格限定在 DownloadDir 内）。
func (s *Server) handleOpenPath(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Path string `json:"path"`
	}
	if r.Body != nil && r.ContentLength != 0 {
		if !readJSON(w, r, &req, 16<<10) {
			return
		}
	}
	baseDir := filepath.Clean(s.configSnapshot().DownloadDir)
	target := strings.TrimSpace(req.Path)
	if target == "" {
		target = baseDir
	} else {
		target = filepath.Clean(target)
	}
	rel, err := filepath.Rel(baseDir, target)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		writeErr(w, http.StatusForbidden, "仅允许打开接收目录内的文件")
		return
	}
	st, err := os.Stat(target)
	if err != nil {
		// 文件若已被移动/删除，回退打开其所在目录或接收根目录
		if os.IsNotExist(err) {
			parent := filepath.Dir(target)
			if pRel, pErr := filepath.Rel(baseDir, parent); pErr == nil && pRel != ".." && !strings.HasPrefix(pRel, ".."+string(filepath.Separator)) {
				if pSt, pStatErr := os.Stat(parent); pStatErr == nil && pSt.IsDir() {
					target = parent
					st = pSt
					err = nil
				}
			}
		}
		if err != nil {
			if err2 := os.MkdirAll(baseDir, 0o755); err2 == nil {
				target = baseDir
				st, err = os.Stat(baseDir)
			}
		}
		if err != nil {
			writeErr(w, http.StatusNotFound, "文件或目录不存在")
			return
		}
	}
	if err := openInFileManager(target, !st.IsDir()); err != nil {
		writeErr(w, http.StatusInternalServerError, "无法打开文件管理器: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func openInFileManager(target string, revealFile bool) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		if revealFile {
			cmd = exec.Command("open", "-R", target)
		} else {
			cmd = exec.Command("open", target)
		}
	case "windows":
		if revealFile {
			cmd = exec.Command("explorer", "/select,"+target)
		} else {
			cmd = exec.Command("explorer", target)
		}
	default:
		dir := target
		if revealFile {
			dir = filepath.Dir(target)
		}
		cmd = exec.Command("xdg-open", dir)
	}
	return cmd.Start()
}

func (s *Server) handlePeers(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.peers.List())
}

func (s *Server) handlePeerAdd(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Address string `json:"address"`
	}
	if !readJSON(w, r, &req, 4<<10) {
		return
	}
	peer, err := s.probeAddress(strings.TrimSpace(req.Address))
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	cfg := s.configSnapshot()
	if peer.ID == cfg.ID {
		writeErr(w, http.StatusBadRequest, "这是本机")
		return
	}
	peer.Manual = true
	s.peers.Upsert(peer)
	if latest, ok := s.peers.Get(peer.ID); ok {
		peer = latest
		if !peer.CertFPChanged {
			s.peers.MarkTrusted(peer.ID, peer.CertFP, peer.Name)
			peer, _ = s.peers.Get(peer.ID)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "peer": peer})
}

func (s *Server) handlePeerTrust(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	peer, ok := s.peers.TrustPending(id)
	if !ok {
		writeErr(w, http.StatusNotFound, "设备不存在或缺少证书指纹")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "peer": peer})
}

func (s *Server) handlePeerRemove(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !s.peers.Remove(id) {
		writeErr(w, http.StatusNotFound, "设备不存在")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// probeAddress 通过 TLS 1.3 访问 ip:port 的 /api/p2p/info，验证并钉扎对端证书指纹。
func (s *Server) probeAddress(address string) (Peer, error) {
	return s.p2p.Probe(context.Background(), address)
}

// maintainLoop 周期清理过期设备/传输单，并重探手动添加的设备。
func (s *Server) maintainLoop() {
	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()
	nextProbe := time.Now()
	for {
		select {
		case <-s.done:
			return
		case <-ticker.C:
		}
		s.peers.RemoveStale(30 * time.Second)
		s.offers.ExpirePending(120 * time.Second)
		s.offers.ExpireStaleActive(120*time.Second, 180*time.Second)
		s.offers.PruneFinished(30 * time.Minute)

		if time.Now().Before(nextProbe) {
			continue
		}
		nextProbe = time.Now().Add(15 * time.Second)
		for _, p := range s.peers.ManualPeers() {
			if p.IsOnline() {
				continue
			}
			go func(p Peer) {
				if np, err := s.probeAddress(net.JoinHostPort(p.IP, strconv.Itoa(p.Port))); err == nil {
					if p.CertFP != "" && !constantTimeEqualStr(p.CertFP, np.CertFP) {
						log.Printf("[security] 手动设备 %s（%s:%d）证书指纹发生变化，已跳过自动恢复", p.Name, p.IP, p.Port)
						return
					}
					np.Manual = true
					s.peers.Upsert(np)
				}
			}(p)
		}
	}
}
