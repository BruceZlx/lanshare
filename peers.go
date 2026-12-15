package main

import (
	"encoding/json"
	"log"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"sync"
	"time"
)

const (
	peerOnlineWindow = 25 * time.Second
)

// Peer 描述局域网中的一台设备。
type Peer struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	IP             string `json:"ip"`
	Port           int    `json:"port"`
	OS             string `json:"os"`
	CertFP         string `json:"cert_fp,omitempty"`          // 对端已钉扎的 TLS 证书 SHA-256 指纹
	ShortFP        string `json:"short_fp,omitempty"`         // 短指纹（便于人工核验）
	PendingCertFP  string `json:"pending_cert_fp,omitempty"`  // 若对端证书变更，暂存待用户确认的新指纹
	PendingShortFP string `json:"pending_short_fp,omitempty"` // 新指纹短格式
	CertFPChanged  bool   `json:"cert_fp_changed,omitempty"`  // 是否检测到对端证书指纹异常变更
	Trusted        bool   `json:"trusted,omitempty"`          // 是否在本地 TOFU 信任列表中
	PinRequired    bool   `json:"pin_required,omitempty"`     // 对端是否开启传输口令保护
	Manual         bool   `json:"manual"`                     // 通过 IP 手动添加（mDNS 被禁用的网络里可用）
	Self           bool   `json:"self"`
	Online         bool   `json:"online"`
	LastSeen       int64  `json:"last_seen"`
}

func (p Peer) BaseURL() string {
	return "https://" + net.JoinHostPort(p.IP, strconv.Itoa(p.Port))
}

func (p Peer) IsOnline() bool {
	return p.Self || time.Now().Unix()-p.LastSeen <= int64(peerOnlineWindow.Seconds())
}

// withOnline 计算并填充 Online 字段（JSON 输出用）。
func (p Peer) withOnline() Peer {
	p.Online = p.IsOnline()
	return p
}

// TrustedPeer 是本地持久化保存的 TOFU（Trust On First Use）设备指纹记录。
type TrustedPeer struct {
	CertFP    string `json:"cert_fp"`
	Name      string `json:"name,omitempty"`
	FirstSeen int64  `json:"first_seen"`
	LastSeen  int64  `json:"last_seen"`
}

// PeerStore 维护已发现的设备（含本机）与持久化 TOFU 信任表。
type PeerStore struct {
	mu       sync.Mutex
	byID     map[string]*Peer
	trusted  map[string]TrustedPeer
	self     Peer
	dataDir  string
	onChange func()
}

func NewPeerStore(self Peer) *PeerStore {
	return NewPeerStoreWithDir(self, "")
}

func NewPeerStoreWithDir(self Peer, dataDir string) *PeerStore {
	self.Self = true
	self.LastSeen = time.Now().Unix()
	ps := &PeerStore{
		byID:    map[string]*Peer{},
		trusted: map[string]TrustedPeer{},
		self:    self,
		dataDir: dataDir,
	}
	ps.loadTrustedLocked()
	return ps
}

func (s *PeerStore) SetOnChange(fn func()) {
	s.mu.Lock()
	s.onChange = fn
	s.mu.Unlock()
}

func (s *PeerStore) notifyChange() {
	s.mu.Lock()
	fn := s.onChange
	s.mu.Unlock()
	if fn != nil {
		fn()
	}
}

func (s *PeerStore) trustedPath() string {
	if s.dataDir == "" {
		return ""
	}
	return filepath.Join(s.dataDir, "trusted_peers.json")
}

func (s *PeerStore) loadTrustedLocked() {
	path := s.trustedPath()
	if path == "" {
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var m map[string]TrustedPeer
	if json.Unmarshal(data, &m) == nil && m != nil {
		for id, tp := range m {
			if fp := normalizeCertFP(tp.CertFP); fp != "" {
				tp.CertFP = fp
				s.trusted[id] = tp
			}
		}
	}
}

func (s *PeerStore) saveTrustedSnapshot(snap map[string]TrustedPeer) {
	path := s.trustedPath()
	if path == "" {
		return
	}
	if err := os.MkdirAll(s.dataDir, 0o700); err != nil {
		return
	}
	data, err := json.MarshalIndent(snap, "", "  ")
	if err != nil {
		return
	}
	_ = writeFileAtomic(path, data, 0o600)
}

func (s *PeerStore) cloneTrustedLocked() map[string]TrustedPeer {
	snap := make(map[string]TrustedPeer, len(s.trusted))
	for k, v := range s.trusted {
		snap[k] = v
	}
	return snap
}

func (s *PeerStore) Self() Peer {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.self
}

func (s *PeerStore) UpdateSelf(name string, port int) {
	s.mu.Lock()
	if name != "" {
		s.self.Name = name
	}
	if port > 0 {
		s.self.Port = port
	}
	s.mu.Unlock()
	s.notifyChange()
}

func (s *PeerStore) UpdateSelfSecurity(certFP string, pinRequired bool) {
	s.mu.Lock()
	if certFP != "" {
		s.self.CertFP = certFP
		s.self.ShortFP = formatShortFP(certFP)
	}
	s.self.PinRequired = pinRequired
	s.mu.Unlock()
	s.notifyChange()
}

// MarkTrusted 将对端设备当前的证书指纹写入 TOFU 信任表（在手动连接或传输完成后调用）。
func (s *PeerStore) MarkTrusted(id, certFP, name string) {
	fp := normalizeCertFP(certFP)
	if id == "" || fp == "" {
		return
	}
	s.mu.Lock()
	if id == s.self.ID {
		s.mu.Unlock()
		return
	}
	now := time.Now().Unix()
	tp, existed := s.trusted[id]
	changed := !existed || tp.CertFP != fp || (name != "" && tp.Name != name)
	if !existed {
		tp.FirstSeen = now
	}
	tp.CertFP = fp
	if name != "" {
		tp.Name = name
	}
	tp.LastSeen = now
	s.trusted[id] = tp
	if p, ok := s.byID[id]; ok {
		p.CertFP = fp
		p.ShortFP = formatShortFP(fp)
		p.Trusted = true
		p.CertFPChanged = false
		p.PendingCertFP = ""
		p.PendingShortFP = ""
	}
	var snap map[string]TrustedPeer
	if changed {
		snap = s.cloneTrustedLocked()
	}
	s.mu.Unlock()
	if changed {
		s.saveTrustedSnapshot(snap)
		s.notifyChange()
	}
}

// TrustPending 显式信任某设备待确认的新证书指纹（用户核对后手动放行）。
func (s *PeerStore) TrustPending(id string) (Peer, bool) {
	s.mu.Lock()
	p, ok := s.byID[id]
	if !ok {
		s.mu.Unlock()
		return Peer{}, false
	}
	newFP := p.PendingCertFP
	if newFP == "" {
		newFP = p.CertFP
	}
	newFP = normalizeCertFP(newFP)
	if newFP == "" {
		s.mu.Unlock()
		return Peer{}, false
	}
	now := time.Now().Unix()
	tp := s.trusted[id]
	if tp.FirstSeen == 0 {
		tp.FirstSeen = now
	}
	tp.CertFP = newFP
	tp.Name = p.Name
	tp.LastSeen = now
	s.trusted[id] = tp

	p.CertFP = newFP
	p.ShortFP = formatShortFP(newFP)
	p.PendingCertFP = ""
	p.PendingShortFP = ""
	p.CertFPChanged = false
	p.Trusted = true
	res := p.withOnline()
	snap := s.cloneTrustedLocked()
	s.mu.Unlock()

	s.saveTrustedSnapshot(snap)
	s.notifyChange()
	return res, true
}

// Upsert 记录一次已验证/主动探测的设备现身（如手动连接、测试初始化）。
func (s *PeerStore) Upsert(p Peer) {
	s.upsertInternal(p, false)
}

// UpsertDiscovery 记录一次来自未认证局域网广播（mDNS / UDP / gossip）的设备现身：
//   - 绝不用未认证广播覆盖手动添加设备的 IP/端口/指纹；
//   - 绝不用新指纹静默替换在线设备或本地 TOFU 已信任设备的旧指纹。
func (s *PeerStore) UpsertDiscovery(p Peer) {
	s.upsertInternal(p, true)
}

func (s *PeerStore) upsertInternal(p Peer, fromDiscovery bool) {
	if p.ID == "" {
		return
	}
	if p.CertFP != "" {
		if norm := normalizeCertFP(p.CertFP); norm != "" {
			p.CertFP = norm
		} else if fromDiscovery {
			// 忽略广播中格式非法的指纹字段
			p.CertFP = ""
		}
	}

	s.mu.Lock()
	if p.ID == s.self.ID {
		s.mu.Unlock()
		return
	}

	old, hasOld := s.byID[p.ID]
	tp, isTrusted := s.trusted[p.ID]
	changed := !hasOld

	if fromDiscovery && hasOld {
		// 1. 不允许未认证广播劫持手动设备的 IP/端口/证书指纹
		if old.Manual {
			sameAddr := old.IP == p.IP && old.Port == p.Port
			sameFP := p.CertFP == "" || old.CertFP == "" || constantTimeEqualStr(old.CertFP, p.CertFP)
			if !sameAddr || !sameFP {
				s.mu.Unlock()
				return
			}
			// 仅刷新活跃时间与状态字段
			if p.Name != "" && p.Name != old.Name {
				old.Name = p.Name
				changed = true
			}
			if old.PinRequired != p.PinRequired {
				old.PinRequired = p.PinRequired
				changed = true
			}
			wasOnline := old.IsOnline()
			old.LastSeen = time.Now().Unix()
			if !wasOnline {
				changed = true
			}
			s.mu.Unlock()
			if changed {
				s.notifyChange()
			}
			return
		}
		// 2. 在线设备已钉扎指纹时，拒绝未认证广播直接覆写为不同指纹（防局域网欺骗）
		if old.IsOnline() && old.CertFP != "" && p.CertFP != "" && !constantTimeEqualStr(old.CertFP, p.CertFP) {
			log.Printf("[security] 忽略针对在线设备 %s（%s）的冲突指纹广播", old.Name, p.ID)
			s.mu.Unlock()
			return
		}
	}

	if hasOld {
		if old.Manual {
			p.Manual = true
		}
		if p.CertFP == "" && old.CertFP != "" {
			p.CertFP = old.CertFP
		}
		if old.Name != p.Name || old.IP != p.IP || old.Port != p.Port ||
			old.PinRequired != p.PinRequired || old.CertFP != p.CertFP ||
			old.CertFPChanged != p.CertFPChanged || !old.IsOnline() {
			changed = true
		}
	}

	// TOFU 检查：若该设备曾在信任表中，且本次广播的指纹与信任记录不一致，
	// 保留旧指纹不变并打上 CertFPChanged 告警标记，等待用户显式确认。
	if isTrusted {
		p.Trusted = true
		if p.CertFP != "" && !constantTimeEqualStr(tp.CertFP, p.CertFP) {
			if fromDiscovery {
				p.PendingCertFP = p.CertFP
				p.PendingShortFP = formatShortFP(p.CertFP)
				p.CertFP = tp.CertFP
				p.CertFPChanged = true
				changed = true
				log.Printf("[security] 检测到已信任设备 %s（%s）证书指纹变更（旧:%s 新:%s），需用户手动确认",
					p.Name, p.ID, formatShortFP(tp.CertFP), p.PendingShortFP)
			} else {
				// 主动手动连接验证通过的新指纹仍提示变更，需显式 TrustPending 或由调用方处理
				p.PendingCertFP = p.CertFP
				p.PendingShortFP = formatShortFP(p.CertFP)
				p.CertFP = tp.CertFP
				p.CertFPChanged = true
				changed = true
			}
		} else if p.CertFP == "" {
			p.CertFP = tp.CertFP
		}
	}

	if p.CertFP != "" {
		p.ShortFP = formatShortFP(p.CertFP)
	}
	p.LastSeen = time.Now().Unix()
	cp := p
	s.byID[p.ID] = &cp
	s.mu.Unlock()

	if changed {
		s.notifyChange()
	}
}

// RemoveStale 清理长时间未现身的自动发现设备；手动添加的保留。
func (s *PeerStore) RemoveStale(maxAge time.Duration) {
	s.mu.Lock()
	cut := time.Now().Add(-maxAge).Unix()
	changed := false
	for id, p := range s.byID {
		if !p.Manual && p.LastSeen < cut {
			delete(s.byID, id)
			changed = true
		}
	}
	s.mu.Unlock()
	if changed {
		s.notifyChange()
	}
}

func (s *PeerStore) Get(id string) (Peer, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if id == s.self.ID {
		return s.self, true
	}
	p, ok := s.byID[id]
	if !ok {
		return Peer{}, false
	}
	return p.withOnline(), true
}

// Remove 删除指定非本机设备（主要用于移除手动添加的设备）。
func (s *PeerStore) Remove(id string) bool {
	s.mu.Lock()
	if id == "" || id == s.self.ID {
		s.mu.Unlock()
		return false
	}
	if _, ok := s.byID[id]; !ok {
		s.mu.Unlock()
		return false
	}
	delete(s.byID, id)
	s.mu.Unlock()
	s.notifyChange()
	return true
}

// GossipList 仅返回适合通过 UDP gossip 分享的在线局域网设备（排除本机、环回地址与指纹异常设备）。
func (s *PeerStore) GossipList() []Peer {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Peer
	for _, p := range s.byID {
		if !p.IsOnline() || p.CertFPChanged {
			continue
		}
		ip := net.ParseIP(p.IP)
		if ip == nil || ip.IsLoopback() || !isLanAddr(ip) {
			continue
		}
		out = append(out, p.withOnline())
	}
	return out
}

func (s *PeerStore) ManualPeers() []Peer {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Peer
	for _, p := range s.byID {
		if p.Manual {
			out = append(out, *p)
		}
	}
	return out
}

// List 返回本机 + 所有设备，本机永远第一。
func (s *PeerStore) List() []Peer {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []Peer{s.self}
	for _, p := range s.byID {
		out = append(out, *p)
	}
	rest := out[1:]
	sort.Slice(rest, func(i, j int) bool {
		a, b := rest[i], rest[j]
		if a.Manual != b.Manual {
			return a.Manual
		}
		if a.IsOnline() != b.IsOnline() {
			return a.IsOnline()
		}
		return a.Name < b.Name
	})
	for i := range out {
		out[i] = out[i].withOnline()
	}
	return out
}
