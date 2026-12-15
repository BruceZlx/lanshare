package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// DeviceIdentity 保存本机的持久化 Ed25519 TLS 1.3 身份证书及指纹。
type DeviceIdentity struct {
	Cert       tls.Certificate
	CertSHA256 string // 64 位小写十六进制 SHA-256 指纹
	ShortFP    string // 面向用户的短指纹（如 A3F9-82C1-4E0B-7D22）
}

func formatShortFP(sha256Hex string) string {
	up := strings.ToUpper(sha256Hex)
	if len(up) < 16 {
		return up
	}
	return up[0:4] + "-" + up[4:8] + "-" + up[8:12] + "-" + up[12:16]
}

func certSHA256Hex(rawDER []byte) string {
	sum := sha256.Sum256(rawDER)
	return hex.EncodeToString(sum[:])
}

func normalizeCertFP(fp string) string {
	fp = strings.ToLower(strings.TrimSpace(fp))
	if !isValidCertFP(fp) {
		return ""
	}
	return fp
}

func isValidCertFP(fp string) bool {
	if len(fp) != 64 {
		return false
	}
	for i := 0; i < len(fp); i++ {
		c := fp[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

func loadOrCreateIdentity(dir string) (*DeviceIdentity, error) {
	if dir == "" {
		return newEphemeralIdentity()
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	certPath := filepath.Join(dir, "identity.crt")
	keyPath := filepath.Join(dir, "identity.key")
	if cert, err := tls.LoadX509KeyPair(certPath, keyPath); err == nil && len(cert.Certificate) > 0 {
		if parsed, err := x509.ParseCertificate(cert.Certificate[0]); err == nil {
			if time.Now().Add(30 * 24 * time.Hour).Before(parsed.NotAfter) {
				fp := certSHA256Hex(cert.Certificate[0])
				return &DeviceIdentity{
					Cert:       cert,
					CertSHA256: fp,
					ShortFP:    formatShortFP(fp),
				}, nil
			}
		}
	}
	id, certPEM, keyPEM, err := generateEd25519Identity()
	if err != nil {
		return nil, err
	}
	_ = writeFileAtomic(certPath, certPEM, 0o644)
	_ = writeFileAtomic(keyPath, keyPEM, 0o600)
	return id, nil
}

func newEphemeralIdentity() (*DeviceIdentity, error) {
	id, _, _, err := generateEd25519Identity()
	return id, err
}

func generateEd25519Identity() (*DeviceIdentity, []byte, []byte, error) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, nil, nil, err
	}
	serialLimit := new(big.Int).Lsh(big.NewInt(1), 128)
	serial, err := rand.Int(rand.Reader, serialLimit)
	if err != nil {
		return nil, nil, nil, err
	}
	now := time.Now()
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject: pkix.Name{
			CommonName:   "LanShare Device",
			Organization: []string{"LanShare P2P"},
		},
		NotBefore:             now.Add(-5 * time.Minute),
		NotAfter:              now.Add(10 * 365 * 24 * time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth},
		BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, pub, priv)
	if err != nil {
		return nil, nil, nil, err
	}
	pkcs8, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		return nil, nil, nil, err
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: pkcs8})
	tlsCert, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return nil, nil, nil, err
	}
	fp := certSHA256Hex(der)
	return &DeviceIdentity{
		Cert:       tlsCert,
		CertSHA256: fp,
		ShortFP:    formatShortFP(fp),
	}, certPEM, keyPEM, nil
}

func (d *DeviceIdentity) serverTLSConfig() *tls.Config {
	return &tls.Config{
		MinVersion:   tls.VersionTLS13,
		Certificates: []tls.Certificate{d.Cert},
		NextProtos:   []string{"http/1.1"},
	}
}

func writeFileAtomic(target string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(target)
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	if err := os.Chmod(tmpPath, perm); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	if err := os.Rename(tmpPath, target); err != nil {
		_ = os.Remove(tmpPath)
		return os.WriteFile(target, data, perm)
	}
	return nil
}

// ---------- P2P TLS 1.3 客户端与证书指纹钉扎 ----------

type expectedFPKey struct{}

func withExpectedFP(ctx context.Context, fp string) context.Context {
	if fp == "" {
		return ctx
	}
	return context.WithValue(ctx, expectedFPKey{}, strings.ToLower(strings.TrimSpace(fp)))
}

func expectedFPFromContext(ctx context.Context) string {
	if v, ok := ctx.Value(expectedFPKey{}).(string); ok {
		return v
	}
	return ""
}

func constantTimeEqualStr(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

// newP2PHTTPClient 构建强制 TLS 1.3 并严格按预期证书指纹隔离连接池的 P2P HTTP 客户端。
// - 指定 expectedFP 时：每个指纹使用独立的 Transport 池，握手阶段即完成校验，杜绝发包后才发现指纹不匹配。
// - 未指定 expectedFP（如首次探测 /api/p2p/info）时：禁用 Keep-Alive，绝不将未钉扎连接放入共享池。
func newP2PHTTPClient(dialFn func(ctx context.Context, network, addr string) (net.Conn, error)) *http.Client {
	if dialFn == nil {
		d := &net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}
		dialFn = d.DialContext
	}
	return &http.Client{
		Transport: &pinnedTransport{
			dialFn:     dialFn,
			unpinnedTr: buildPinnedHTTPTransport(dialFn, "", true),
			byFP:       map[string]*http.Transport{},
		},
	}
}

func buildPinnedHTTPTransport(dialFn func(ctx context.Context, network, addr string) (net.Conn, error), expectedFP string, disableKeepAlives bool) *http.Transport {
	return &http.Transport{
		DialTLSContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			rawConn, err := dialFn(ctx, network, addr)
			if err != nil {
				return nil, err
			}
			cfg := &tls.Config{
				MinVersion:         tls.VersionTLS13,
				InsecureSkipVerify: true, // 自签名 P2P 证书，在下方 VerifyPeerCertificate 中按 SHA-256 指纹校验
				VerifyPeerCertificate: func(rawCerts [][]byte, _ [][]*x509.Certificate) error {
					if len(rawCerts) == 0 {
						return errors.New("对方未提供 TLS 证书")
					}
					actual := certSHA256Hex(rawCerts[0])
					if expectedFP != "" && !constantTimeEqualStr(actual, expectedFP) {
						return fmt.Errorf("安全校验失败：对方证书指纹不匹配（疑似中间人攻击或设备已重置）")
					}
					return nil
				},
			}
			tlsConn := tls.Client(rawConn, cfg)
			if err := tlsConn.HandshakeContext(ctx); err != nil {
				_ = rawConn.Close()
				return nil, err
			}
			return tlsConn, nil
		},
		DisableKeepAlives:   disableKeepAlives,
		MaxIdleConns:        16,
		MaxIdleConnsPerHost: 4,
		IdleConnTimeout:     60 * time.Second,
	}
}

type pinnedTransport struct {
	dialFn     func(ctx context.Context, network, addr string) (net.Conn, error)
	unpinnedTr *http.Transport

	mu   sync.Mutex
	byFP map[string]*http.Transport
}

func (p *pinnedTransport) transportFor(expectedFP string) *http.Transport {
	if expectedFP == "" {
		return p.unpinnedTr
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if tr, ok := p.byFP[expectedFP]; ok {
		return tr
	}
	if len(p.byFP) >= 64 {
		for k, old := range p.byFP {
			old.CloseIdleConnections()
			delete(p.byFP, k)
			break
		}
	}
	tr := buildPinnedHTTPTransport(p.dialFn, expectedFP, false)
	p.byFP[expectedFP] = tr
	return tr
}

func (p *pinnedTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	expectedFP := expectedFPFromContext(req.Context())
	tr := p.transportFor(expectedFP)
	resp, err := tr.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	if _, err := verifyResponsePeerFP(resp, expectedFP); err != nil {
		_ = resp.Body.Close()
		return nil, err
	}
	return resp, nil
}

// verifyResponsePeerFP 校验 HTTP 响应底层的 TLS 1.3 连接与证书指纹（覆盖复用的长连接）。
func verifyResponsePeerFP(resp *http.Response, expectedFP string) (string, error) {
	if resp == nil || resp.TLS == nil || len(resp.TLS.PeerCertificates) == 0 {
		return "", errors.New("连接未受 TLS 加密保护")
	}
	if resp.TLS.Version < tls.VersionTLS13 {
		return "", errors.New("TLS 版本过低，需要 TLS 1.3")
	}
	actual := certSHA256Hex(resp.TLS.PeerCertificates[0].Raw)
	if expectedFP != "" && !constantTimeEqualStr(actual, strings.ToLower(strings.TrimSpace(expectedFP))) {
		return "", errors.New("安全校验失败：对方证书指纹不匹配")
	}
	return actual, nil
}

func randomToken() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return randomID() + randomID()
	}
	return hex.EncodeToString(b)
}

// ---------- 单端口 TLS / Local HTTP 协议分流监听器 ----------

// protocolDemux 在单个 TCP 端口上自动分流：
//   - 首字节 0x16（TLS ClientHello）-> P2P TLS 1.3 监听器（允许局域网和本机）
//   - 非 0x16 且来源为回环地址 -> 本机 Web UI HTTP 监听器
//   - 非 0x16 且来源为局域网其他主机 -> 返回 426 提示需要 TLS 1.3 加密并立即关闭
type protocolDemux struct {
	parent  net.Listener
	localLn *chanListener
	tlsLn   *chanListener
	sem     chan struct{}
	closeCh chan struct{}
	once    sync.Once
}

func newProtocolDemux(parent net.Listener, tlsCfg *tls.Config) (localLn, tlsLn net.Listener, stop func()) {
	d := &protocolDemux{
		parent:  parent,
		localLn: newChanListener(parent.Addr()),
		tlsLn:   newChanListener(parent.Addr()),
		sem:     make(chan struct{}, 128),
		closeCh: make(chan struct{}),
	}
	go d.serve()
	return d.localLn, tls.NewListener(d.tlsLn, tlsCfg), d.Close
}

func (d *protocolDemux) Close() {
	d.once.Do(func() {
		close(d.closeCh)
		_ = d.parent.Close()
		d.localLn.Close()
		d.tlsLn.Close()
	})
}

func (d *protocolDemux) serve() {
	defer d.Close()
	for {
		conn, err := d.parent.Accept()
		if err != nil {
			return
		}
		select {
		case d.sem <- struct{}{}:
		case <-d.closeCh:
			_ = conn.Close()
			return
		}
		go func(c net.Conn) {
			defer func() { <-d.sem }()
			d.dispatch(c)
		}(conn)
	}
}

func (d *protocolDemux) dispatch(conn net.Conn) {
	ip := remoteIPOf(conn.RemoteAddr())
	if !isLanAddr(ip) {
		_ = conn.Close()
		return
	}
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	var first [1]byte
	n, err := io.ReadFull(conn, first[:])
	_ = conn.SetReadDeadline(time.Time{})
	if err != nil || n != 1 {
		_ = conn.Close()
		return
	}
	pc := &peekedConn{Conn: conn, first: first[0], hasFirst: true}
	if first[0] == 0x16 {
		if !d.tlsLn.enqueue(pc) {
			_ = pc.Close()
		}
		return
	}
	if ip != nil && ip.IsLoopback() {
		if !d.localLn.enqueue(pc) {
			_ = pc.Close()
		}
		return
	}
	// 非本机明文连接：明确告知需要 TLS 1.3 加密，拒绝访问任何本地或传输接口
	_ = conn.SetWriteDeadline(time.Now().Add(2 * time.Second))
	_, _ = io.WriteString(conn,
		"HTTP/1.1 426 Upgrade Required\r\n"+
			"Content-Type: application/json; charset=utf-8\r\n"+
			"Connection: close\r\n\r\n"+
			`{"error":"LanShare 仅允许局域网设备通过 TLS 1.3 加密传输，请将双方升级至最新版"}`+"\r\n")
	_ = conn.Close()
}

func remoteIPOf(addr net.Addr) net.IP {
	if addr == nil {
		return nil
	}
	switch v := addr.(type) {
	case *net.TCPAddr:
		return v.IP
	default:
		host, _, err := net.SplitHostPort(addr.String())
		if err != nil {
			host = addr.String()
		}
		return net.ParseIP(host)
	}
}

type peekedConn struct {
	net.Conn
	first    byte
	hasFirst bool
}

func (p *peekedConn) Read(b []byte) (int, error) {
	if p.hasFirst && len(b) > 0 {
		b[0] = p.first
		p.hasFirst = false
		return 1, nil
	}
	return p.Conn.Read(b)
}

type chanListener struct {
	addr   net.Addr
	ch     chan net.Conn
	closed chan struct{}
	once   sync.Once
}

func newChanListener(addr net.Addr) *chanListener {
	return &chanListener{
		addr:   addr,
		ch:     make(chan net.Conn, 64),
		closed: make(chan struct{}),
	}
}

func (l *chanListener) enqueue(c net.Conn) bool {
	select {
	case <-l.closed:
		return false
	case l.ch <- c:
		return true
	}
}

func (l *chanListener) Accept() (net.Conn, error) {
	select {
	case <-l.closed:
		return nil, net.ErrClosed
	case c := <-l.ch:
		return c, nil
	}
}

func (l *chanListener) Close() error {
	l.once.Do(func() {
		close(l.closed)
		for {
			select {
			case c := <-l.ch:
				_ = c.Close()
			default:
				return
			}
		}
	})
	return nil
}

func (l *chanListener) Addr() net.Addr { return l.addr }

// ---------- 传输口令（PIN）防爆破限流器 ----------

type pinLimiter struct {
	mu       sync.Mutex
	failures map[string][]time.Time
}

func newPinLimiter() *pinLimiter {
	return &pinLimiter{failures: map[string][]time.Time{}}
}

// Allow 检查某来源 IP 是否已被限流（60 秒内最多允许 8 次错误尝试）。
func (p *pinLimiter) Allow(ip string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	now := time.Now()
	cut := now.Add(-60 * time.Second)
	list := p.pruneLocked(ip, cut)
	return len(list) < 8
}

func (p *pinLimiter) RecordFail(ip string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	now := time.Now()
	cut := now.Add(-60 * time.Second)
	list := p.pruneLocked(ip, cut)
	p.failures[ip] = append(list, now)
}

func (p *pinLimiter) Reset(ip string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.failures, ip)
}

func (p *pinLimiter) pruneLocked(ip string, cut time.Time) []time.Time {
	list := p.failures[ip]
	var kept []time.Time
	for _, ts := range list {
		if ts.After(cut) {
			kept = append(kept, ts)
		}
	}
	if len(kept) == 0 {
		delete(p.failures, ip)
	} else {
		p.failures[ip] = kept
	}
	return kept
}
