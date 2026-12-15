package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// 传输单（offer）状态机:
// pending -> accepted -> receiving -> done
//
//	      |-> rejected / expired / cancelled
//		 receiving|sending -> failed
const (
	StatusPending   = "pending"
	StatusAccepted  = "accepted"
	StatusReceiving = "receiving"
	StatusSending   = "sending"
	StatusDone      = "done"
	StatusRejected  = "rejected"
	StatusFailed    = "failed"
	StatusExpired   = "expired"
	StatusCancelled = "cancelled"

	KindFile = "file"
	KindText = "text"

	maxTextBytes        = 2 << 20  // 单次文本传输上限 2 MB
	maxOfferFiles       = 10000    // 单次传输文件数上限
	maxPendingOffers    = 50       // 全局待确认请求上限
	maxPendingPerPeer   = 10       // 单个对端待确认请求上限
	maxFinishedOffers   = 100      // 内存中已结束传输单保留上限
	maxHistoryEntries   = 200      // 历史记录条数上限
	maxHistoryTextBytes = 16 << 20 // 历史记录累计文本内存上限 16 MB
)

var (
	errTooManyPendingOffers = errors.New("待处理传输请求过多，请稍后再试")
)

type PeerSummary struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	OS   string `json:"os"`
}

type OfferFile struct {
	Name string `json:"name"` // 相对路径（支持文件夹结构）
	Size int64  `json:"size"`
}

type Offer struct {
	ID       string      `json:"id"`
	Token    string      `json:"-"`              // 单次传输访问令牌（仅服务端校验，不向前端/第三方泄露）
	Kind     string      `json:"kind,omitempty"` // file | text
	Dir      string      `json:"dir"`            // in: 接收 / out: 发送
	Peer     PeerSummary `json:"peer"`
	Files    []OfferFile `json:"files,omitempty"`
	Text     string      `json:"text,omitempty"`
	Total    int64       `json:"total"`
	Received int64       `json:"received"`
	Status   string      `json:"status"`
	Error    string      `json:"error,omitempty"`
	Created  int64       `json:"created"`
	Updated  int64       `json:"updated"`
}

type OfferStore struct {
	mu               sync.Mutex
	byID             map[string]*Offer
	notifyCh         chan struct{}
	onChange         func()
	lastProgNotifyNs int64
}

func NewOfferStore() *OfferStore {
	return &OfferStore{
		byID:     map[string]*Offer{},
		notifyCh: make(chan struct{}),
	}
}

func (s *OfferStore) SetOnChange(fn func()) {
	s.mu.Lock()
	s.onChange = fn
	s.mu.Unlock()
}

func (s *OfferStore) broadcastLocked() func() {
	close(s.notifyCh)
	s.notifyCh = make(chan struct{})
	return s.onChange
}

func cloneOffer(o *Offer) Offer {
	cp := *o
	if len(o.Files) > 0 {
		cp.Files = make([]OfferFile, len(o.Files))
		copy(cp.Files, o.Files)
	}
	return cp
}

// CheckIncomingQuota 检查是否允许新建入站 pending 请求，防止内存/弹窗洪泛。
func (s *OfferStore) CheckIncomingQuota(peerID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	totalPending := 0
	peerPending := 0
	for _, o := range s.byID {
		if o.Dir == "in" && o.Status == StatusPending {
			totalPending++
			if o.Peer.ID == peerID {
				peerPending++
			}
		}
	}
	if totalPending >= maxPendingOffers || peerPending >= maxPendingPerPeer {
		return errTooManyPendingOffers
	}
	return nil
}

func (s *OfferStore) CreateWithID(id, dir string, peer PeerSummary, files []OfferFile, total int64, status string) *Offer {
	return s.CreateWithIDAndToken(id, randomToken(), dir, peer, files, total, status)
}

func (s *OfferStore) CreateWithIDAndToken(id, token, dir string, peer PeerSummary, files []OfferFile, total int64, status string) *Offer {
	filesCopy := make([]OfferFile, len(files))
	copy(filesCopy, files)
	now := time.Now().Unix()
	o := &Offer{
		ID: id, Token: token, Kind: KindFile, Dir: dir, Peer: peer, Files: filesCopy, Total: total,
		Status: status, Created: now, Updated: now,
	}
	s.mu.Lock()
	s.byID[o.ID] = o
	s.capFinishedLocked()
	cp := cloneOffer(o)
	cb := s.broadcastLocked()
	s.mu.Unlock()
	if cb != nil {
		cb()
	}
	return &cp
}

func (s *OfferStore) Create(dir string, peer PeerSummary, files []OfferFile, total int64, status string) *Offer {
	return s.CreateWithID(randomID(), dir, peer, files, total, status)
}

func (s *OfferStore) CreateText(dir string, peer PeerSummary, text, status string) *Offer {
	now := time.Now().Unix()
	total := int64(len(text))
	var recv int64
	if status == StatusDone {
		recv = total
	}
	o := &Offer{
		ID: randomID(), Token: randomToken(), Kind: KindText, Dir: dir, Peer: peer,
		Text: text, Total: total, Received: recv,
		Status: status, Created: now, Updated: now,
	}
	s.mu.Lock()
	s.byID[o.ID] = o
	s.capFinishedLocked()
	cp := cloneOffer(o)
	cb := s.broadcastLocked()
	s.mu.Unlock()
	if cb != nil {
		cb()
	}
	return &cp
}

// VerifyToken 以常量时间校验传输单对应的随机令牌。
func (s *OfferStore) VerifyToken(id, token string) (Offer, bool, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	o, ok := s.byID[id]
	if !ok {
		return Offer{}, false, false
	}
	if o.Token == "" || !constantTimeEqualStr(o.Token, token) {
		return Offer{}, true, false
	}
	return cloneOffer(o), true, true
}

// WaitChange 阻塞等待指定传输单状态脱离 currentStatus，或上下文超时/取消。
func (s *OfferStore) WaitChange(ctx context.Context, id, currentStatus string) (Offer, bool) {
	for {
		s.mu.Lock()
		o, ok := s.byID[id]
		if !ok {
			s.mu.Unlock()
			return Offer{}, false
		}
		if o.Status != currentStatus {
			cp := cloneOffer(o)
			s.mu.Unlock()
			return cp, true
		}
		ch := s.notifyCh
		s.mu.Unlock()

		select {
		case <-ctx.Done():
			return s.Snapshot(id)
		case <-ch:
		}
	}
}

// AcceptPending 原子接受一个待确认传输单：文件类型转为 accepted，文本类型直接转为 done。
func (s *OfferStore) AcceptPending(id string) (Offer, bool, bool) {
	s.mu.Lock()
	o, ok := s.byID[id]
	if !ok {
		s.mu.Unlock()
		return Offer{}, false, false
	}
	if o.Status != StatusPending {
		cp := cloneOffer(o)
		s.mu.Unlock()
		return cp, true, false
	}
	if o.Kind == KindText {
		o.Status = StatusDone
		o.Received = o.Total
	} else {
		o.Status = StatusAccepted
	}
	o.Error = ""
	o.Updated = time.Now().Unix()
	cp := cloneOffer(o)
	cb := s.broadcastLocked()
	s.mu.Unlock()
	if cb != nil {
		cb()
	}
	return cp, true, true
}

// CancelIfActive 由发送方主动取消尚未进入文件流阶段的传输单（pending / accepted -> cancelled）。
func (s *OfferStore) CancelIfActive(id string) (Offer, bool, bool) {
	s.mu.Lock()
	o, ok := s.byID[id]
	if !ok {
		s.mu.Unlock()
		return Offer{}, false, false
	}
	if o.Status != StatusPending && o.Status != StatusAccepted {
		cp := cloneOffer(o)
		s.mu.Unlock()
		return cp, true, false
	}
	o.Status = StatusCancelled
	o.Error = "发送方已取消"
	o.Updated = time.Now().Unix()
	cp := cloneOffer(o)
	cb := s.broadcastLocked()
	s.mu.Unlock()
	if cb != nil {
		cb()
	}
	return cp, true, true
}

func (s *OfferStore) Snapshot(id string) (Offer, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	o, ok := s.byID[id]
	if !ok {
		return Offer{}, false
	}
	return cloneOffer(o), true
}

func (s *OfferStore) SetStatus(id, status, errMsg string) bool {
	s.mu.Lock()
	o, ok := s.byID[id]
	if !ok {
		s.mu.Unlock()
		return false
	}
	o.Status = status
	o.Error = errMsg
	o.Updated = time.Now().Unix()
	cb := s.broadcastLocked()
	s.mu.Unlock()
	if cb != nil {
		cb()
	}
	return true
}

// SetCompleted 标记传输成功并将实际落盘文件与接收字节同步到 Offer（供前端打开文件）。
func (s *OfferStore) SetCompleted(id string, savedFiles []string, total int64) bool {
	s.mu.Lock()
	o, ok := s.byID[id]
	if !ok {
		s.mu.Unlock()
		return false
	}
	o.Status = StatusDone
	o.Error = ""
	if total >= 0 {
		o.Received = total
	}
	if len(savedFiles) > 0 {
		files := make([]OfferFile, len(savedFiles))
		for i, p := range savedFiles {
			var sz int64
			if i < len(o.Files) {
				sz = o.Files[i].Size
			}
			files[i] = OfferFile{Name: p, Size: sz}
		}
		o.Files = files
	}
	o.Updated = time.Now().Unix()
	cb := s.broadcastLocked()
	s.mu.Unlock()
	if cb != nil {
		cb()
	}
	return true
}

// CompareAndSwapStatus 仅在当前状态等于 expected 时原子更新为 target。
// 返回更新后的快照（或当前快照）、以及是否成功切换。
func (s *OfferStore) CompareAndSwapStatus(id, expected, target, errMsg string) (Offer, bool, bool) {
	s.mu.Lock()
	o, ok := s.byID[id]
	if !ok {
		s.mu.Unlock()
		return Offer{}, false, false
	}
	if o.Status != expected {
		cp := cloneOffer(o)
		s.mu.Unlock()
		return cp, true, false
	}
	o.Status = target
	o.Error = errMsg
	o.Updated = time.Now().Unix()
	cp := cloneOffer(o)
	cb := s.broadcastLocked()
	s.mu.Unlock()
	if cb != nil {
		cb()
	}
	return cp, true, true
}

// Dismiss 从活跃列表移除已结束的传输单。
func (s *OfferStore) Dismiss(id string) bool {
	s.mu.Lock()
	o, ok := s.byID[id]
	if !ok {
		s.mu.Unlock()
		return false
	}
	switch o.Status {
	case StatusPending, StatusAccepted, StatusReceiving, StatusSending:
		s.mu.Unlock()
		return false
	}
	delete(s.byID, id)
	cb := s.broadcastLocked()
	s.mu.Unlock()
	if cb != nil {
		cb()
	}
	return true
}

func (s *OfferStore) AddReceived(id string, n int64) {
	s.mu.Lock()
	var cb func()
	if o, ok := s.byID[id]; ok {
		o.Received += n
		now := time.Now()
		o.Updated = now.Unix()
		// 进度事件限频（每 200ms 推一次），避免百兆传输时刷爆 SSE
		if now.UnixNano()-s.lastProgNotifyNs >= int64(200*time.Millisecond) {
			s.lastProgNotifyNs = now.UnixNano()
			cb = s.onChange
		}
	}
	s.mu.Unlock()
	if cb != nil {
		cb()
	}
}

// ExpirePending 将超过 maxAge 仍无人处理的请求标记为过期。
func (s *OfferStore) ExpirePending(maxAge time.Duration) {
	s.mu.Lock()
	cut := time.Now().Add(-maxAge).Unix()
	changed := false
	for _, o := range s.byID {
		if o.Status == StatusPending && o.Created < cut {
			o.Status = StatusExpired
			o.Updated = time.Now().Unix()
			changed = true
		}
	}
	var cb func()
	if changed {
		cb = s.broadcastLocked()
	}
	s.mu.Unlock()
	if cb != nil {
		cb()
	}
}

// ExpireStaleActive 清理已接受但长期未开始、或传输停滞过久的僵尸传输单。
func (s *OfferStore) ExpireStaleActive(acceptedMaxAge, stalledMaxAge time.Duration) {
	s.mu.Lock()
	now := time.Now()
	accCut := now.Add(-acceptedMaxAge).Unix()
	stallCut := now.Add(-stalledMaxAge).Unix()
	changed := false
	for _, o := range s.byID {
		switch o.Status {
		case StatusAccepted:
			if o.Updated < accCut {
				o.Status = StatusExpired
				o.Error = "传输未在规定时间内开始"
				o.Updated = now.Unix()
				changed = true
			}
		case StatusSending, StatusReceiving:
			if o.Updated < stallCut {
				o.Status = StatusFailed
				o.Error = "传输超时中断"
				o.Updated = now.Unix()
				changed = true
			}
		}
	}
	var cb func()
	if changed {
		cb = s.broadcastLocked()
	}
	s.mu.Unlock()
	if cb != nil {
		cb()
	}
}

// PruneFinished 清理早已结束的传输单。
func (s *OfferStore) PruneFinished(maxAge time.Duration) {
	s.mu.Lock()
	cut := time.Now().Add(-maxAge).Unix()
	changed := false
	for id, o := range s.byID {
		if isActiveOfferStatus(o.Status) {
			continue
		}
		if o.Updated < cut {
			delete(s.byID, id)
			changed = true
		}
	}
	if s.capFinishedLocked() {
		changed = true
	}
	var cb func()
	if changed {
		cb = s.broadcastLocked()
	}
	s.mu.Unlock()
	if cb != nil {
		cb()
	}
}

func isActiveOfferStatus(st string) bool {
	switch st {
	case StatusPending, StatusAccepted, StatusReceiving, StatusSending:
		return true
	}
	return false
}

func (s *OfferStore) capFinishedLocked() bool {
	type item struct {
		id      string
		updated int64
	}
	var finished []item
	for id, o := range s.byID {
		if !isActiveOfferStatus(o.Status) {
			finished = append(finished, item{id: id, updated: o.Updated})
		}
	}
	if len(finished) <= maxFinishedOffers {
		return false
	}
	sort.Slice(finished, func(i, j int) bool { return finished[i].updated < finished[j].updated })
	toDrop := len(finished) - maxFinishedOffers
	for i := 0; i < toDrop; i++ {
		delete(s.byID, finished[i].id)
	}
	return true
}

func (s *OfferStore) List() []Offer {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Offer, 0, len(s.byID))
	for _, o := range s.byID {
		out = append(out, cloneOffer(o))
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Created != out[j].Created {
			return out[i].Created > out[j].Created
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// ---------- 传输历史 ----------

type HistoryEntry struct {
	Kind   string   `json:"kind,omitempty"` // file | text
	Dir    string   `json:"dir"`
	Peer   string   `json:"peer"`
	Files  []string `json:"files,omitempty"`
	Text   string   `json:"text,omitempty"`
	Total  int64    `json:"total"`
	Status string   `json:"status"`
	Time   int64    `json:"time"`
}

type History struct {
	mu       sync.Mutex
	entries  []HistoryEntry
	dataDir  string
	onChange func()
}

func NewHistory() *History { return NewHistoryWithDir("") }

func NewHistoryWithDir(dataDir string) *History {
	h := &History{dataDir: dataDir}
	h.loadLocked()
	return h
}

func (h *History) SetOnChange(fn func()) {
	h.mu.Lock()
	h.onChange = fn
	h.mu.Unlock()
}

func (h *History) historyPath() string {
	if h.dataDir == "" {
		return ""
	}
	return filepath.Join(h.dataDir, "history.json")
}

func (h *History) loadLocked() {
	p := h.historyPath()
	if p == "" {
		return
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return
	}
	var list []HistoryEntry
	if json.Unmarshal(data, &list) == nil && len(list) > 0 {
		h.entries = list
		h.trimLocked()
	}
}

func (h *History) saveSnapshot(snap []HistoryEntry) {
	p := h.historyPath()
	if p == "" {
		return
	}
	if err := os.MkdirAll(h.dataDir, 0o700); err != nil {
		return
	}
	data, err := json.MarshalIndent(snap, "", "  ")
	if err != nil {
		return
	}
	_ = writeFileAtomic(p, data, 0o600)
}

func (h *History) trimLocked() {
	if len(h.entries) > maxHistoryEntries {
		h.entries = h.entries[:maxHistoryEntries]
	}
	// 控制累计文本内存上限，超出时从最旧的文本记录开始裁剪正文
	totalText := 0
	for i := range h.entries {
		totalText += len(h.entries[i].Text)
		if totalText > maxHistoryTextBytes && h.entries[i].Text != "" {
			h.entries[i].Text = textPreview(h.entries[i].Text, 200)
		}
	}
}

func (h *History) Add(e HistoryEntry) {
	h.mu.Lock()
	if e.Time == 0 {
		e.Time = time.Now().Unix()
	}
	h.entries = append([]HistoryEntry{e}, h.entries...)
	h.trimLocked()
	snap := make([]HistoryEntry, len(h.entries))
	copy(snap, h.entries)
	cb := h.onChange
	h.mu.Unlock()

	h.saveSnapshot(snap)
	if cb != nil {
		cb()
	}
}

func (h *History) List() []HistoryEntry {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]HistoryEntry, len(h.entries))
	copy(out, h.entries)
	return out
}

func (h *History) Clear() {
	h.mu.Lock()
	h.entries = nil
	cb := h.onChange
	h.mu.Unlock()

	h.saveSnapshot([]HistoryEntry{})
	if cb != nil {
		cb()
	}
}

// ---------- 文件名安全处理与原子落盘 ----------

// sanitizeRelPath 清洗对方声称的相对路径，杜绝目录穿越与非法字符。
// 返回使用正斜杠拼接的相对路径（同时兼容 os.Root 与 filepath.FromSlash）。
func sanitizeRelPath(p string) (string, error) {
	p = strings.ReplaceAll(p, "\\", "/")
	p = strings.ReplaceAll(p, "\x00", "")
	var out []string
	for _, seg := range strings.Split(p, "/") {
		seg = strings.TrimSpace(seg)
		if seg == "" || seg == "." {
			continue
		}
		if seg == ".." {
			return "", errors.New("路径不安全")
		}
		seg = strings.Map(func(r rune) rune {
			switch {
			case r == ':' || r == '"' || r == '<' || r == '>' || r == '|' || r == '?' || r == '*' || r < 32:
				return '_'
			}
			return r
		}, seg)
		seg = strings.TrimRight(seg, ". ")
		if seg == "" {
			seg = "_"
		}
		if windowsReserved(seg) {
			seg = "_" + seg
		}
		out = append(out, seg)
	}
	if len(out) == 0 {
		return "", errors.New("文件名为空")
	}
	return filepath.Join(out...), nil
}

func windowsReserved(name string) bool {
	base := strings.ToUpper(name)
	if i := strings.IndexByte(base, '.'); i >= 0 {
		base = base[:i]
	}
	switch base {
	case "CON", "PRN", "AUX", "NUL",
		"COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9",
		"LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9":
		return true
	}
	return false
}

// createUniqueFile 原子地创建不重名的目标文件，避免并发接收时的 TOCTOU 覆盖。
func createUniqueFile(path string) (*os.File, string, error) {
	if f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644); err == nil {
		return f, path, nil
	} else if !os.IsExist(err) {
		return nil, "", err
	}
	dir, file := filepath.Split(path)
	ext := filepath.Ext(file)
	base := strings.TrimSuffix(file, ext)
	for i := 1; i <= 10000; i++ {
		cand := filepath.Join(dir, fmt.Sprintf("%s (%d)%s", base, i, ext))
		f, err := os.OpenFile(cand, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err == nil {
			return f, cand, nil
		}
		if !os.IsExist(err) {
			return nil, "", err
		}
	}
	return nil, "", errors.New("重名文件过多，无法分配文件名")
}

// createPartFileInRoot 在 os.Root 约束下于目标子目录创建临时 .lanshare-*.part 文件，
// 既保证目录防逃逸，又避免传输途中出现残缺文件。
func createPartFileInRoot(root *os.Root, rel string) (*os.File, string, error) {
	relSlash := filepath.ToSlash(rel)
	dir := path.Dir(relSlash)
	if dir != "." && dir != "" {
		if err := root.MkdirAll(filepath.FromSlash(dir), 0o755); err != nil {
			return nil, "", err
		}
	}
	for i := 0; i < 64; i++ {
		partName := ".lanshare-" + randomID() + ".part"
		partRel := partName
		if dir != "." && dir != "" {
			partRel = filepath.FromSlash(path.Join(dir, partName))
		}
		f, err := root.OpenFile(partRel, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err == nil {
			return f, partRel, nil
		}
		if !os.IsExist(err) {
			return nil, "", err
		}
	}
	return nil, "", errors.New("无法创建临时接收文件")
}

// promotePartFileInRoot 将写完并关闭的 .part 临时文件原子提升为不重名的最终文件。
// 优先使用硬链接 root.Link（O_EXCL 语义，并发无 TOCTOU），在不支持硬链接的文件系统上回退至 Rename。
func promotePartFileInRoot(root *os.Root, partRel, targetRel string) (string, error) {
	tryPromote := func(cand string) (bool, error) {
		if err := root.Link(partRel, cand); err == nil {
			_ = root.Remove(partRel)
			return true, nil
		} else if os.IsExist(err) {
			return false, nil
		} else {
			// 部分文件系统（如 FAT32/exFAT）不支持硬链接：检查不存在后回退 Rename
			if _, statErr := root.Stat(cand); statErr == nil {
				return false, nil
			} else if !os.IsNotExist(statErr) {
				return false, statErr
			}
			if renErr := root.Rename(partRel, cand); renErr != nil {
				return false, renErr
			}
			return true, nil
		}
	}

	if ok, err := tryPromote(targetRel); err != nil {
		return "", err
	} else if ok {
		return targetRel, nil
	}

	dir, file := filepath.Split(targetRel)
	ext := filepath.Ext(file)
	base := strings.TrimSuffix(file, ext)
	for i := 1; i <= 10000; i++ {
		cand := filepath.Join(dir, fmt.Sprintf("%s (%d)%s", base, i, ext))
		if ok, err := tryPromote(cand); err != nil {
			return "", err
		} else if ok {
			return cand, nil
		}
	}
	return "", errors.New("重名文件过多，无法分配文件名")
}

func textPreview(s string, maxRunes int) string {
	s = strings.ReplaceAll(s, "\r\n", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.TrimSpace(s)
	r := []rune(s)
	if len(r) <= maxRunes {
		return s
	}
	return string(r[:maxRunes]) + "…"
}

func fileSummary(files []OfferFile) string {
	if len(files) == 1 {
		return filepath.Base(files[0].Name)
	}
	return fmt.Sprintf("%d 个文件", len(files))
}

func humanSize(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(n)/float64(div), "KMGTPE"[exp])
}
