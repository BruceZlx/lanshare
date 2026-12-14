package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// 传输单（offer）状态机:
// pending -> accepted -> receiving -> done
//
//	      |-> rejected / expired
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

	KindFile = "file"
	KindText = "text"

	maxTextBytes = 2 << 20 // 单次文本传输上限 2 MB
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
	mu   sync.Mutex
	byID map[string]*Offer
}

func NewOfferStore() *OfferStore {
	return &OfferStore{byID: map[string]*Offer{}}
}

func cloneOffer(o *Offer) Offer {
	cp := *o
	if len(o.Files) > 0 {
		cp.Files = make([]OfferFile, len(o.Files))
		copy(cp.Files, o.Files)
	}
	return cp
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
	defer s.mu.Unlock()
	s.byID[o.ID] = o
	cp := cloneOffer(o)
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
	defer s.mu.Unlock()
	s.byID[o.ID] = o
	cp := cloneOffer(o)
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

// AcceptPending 原子接受一个待确认传输单：文件类型转为 accepted，文本类型直接转为 done。
func (s *OfferStore) AcceptPending(id string) (Offer, bool, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	o, ok := s.byID[id]
	if !ok {
		return Offer{}, false, false
	}
	if o.Status != StatusPending {
		return cloneOffer(o), true, false
	}
	if o.Kind == KindText {
		o.Status = StatusDone
		o.Received = o.Total
	} else {
		o.Status = StatusAccepted
	}
	o.Error = ""
	o.Updated = time.Now().Unix()
	return cloneOffer(o), true, true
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
	defer s.mu.Unlock()
	o, ok := s.byID[id]
	if !ok {
		return false
	}
	o.Status = status
	o.Error = errMsg
	o.Updated = time.Now().Unix()
	return true
}

// CompareAndSwapStatus 仅在当前状态等于 expected 时原子更新为 target。
// 返回更新后的快照（或当前快照）、以及是否成功切换。
func (s *OfferStore) CompareAndSwapStatus(id, expected, target, errMsg string) (Offer, bool, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	o, ok := s.byID[id]
	if !ok {
		return Offer{}, false, false
	}
	if o.Status != expected {
		return cloneOffer(o), true, false
	}
	o.Status = target
	o.Error = errMsg
	o.Updated = time.Now().Unix()
	return cloneOffer(o), true, true
}

// Dismiss 从活跃列表移除已结束的传输单。
func (s *OfferStore) Dismiss(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	o, ok := s.byID[id]
	if !ok {
		return false
	}
	switch o.Status {
	case StatusPending, StatusAccepted, StatusReceiving, StatusSending:
		return false
	}
	delete(s.byID, id)
	return true
}

func (s *OfferStore) AddReceived(id string, n int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if o, ok := s.byID[id]; ok {
		o.Received += n
		o.Updated = time.Now().Unix()
	}
}

// ExpirePending 将超过 maxAge 仍无人处理的请求标记为过期。
func (s *OfferStore) ExpirePending(maxAge time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cut := time.Now().Add(-maxAge).Unix()
	for _, o := range s.byID {
		if o.Status == StatusPending && o.Created < cut {
			o.Status = StatusExpired
			o.Updated = time.Now().Unix()
		}
	}
}

// ExpireStaleActive 清理已接受但长期未开始、或传输停滞过久的僵尸传输单。
func (s *OfferStore) ExpireStaleActive(acceptedMaxAge, stalledMaxAge time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	accCut := now.Add(-acceptedMaxAge).Unix()
	stallCut := now.Add(-stalledMaxAge).Unix()
	for _, o := range s.byID {
		switch o.Status {
		case StatusAccepted:
			if o.Updated < accCut {
				o.Status = StatusExpired
				o.Error = "传输未在规定时间内开始"
				o.Updated = now.Unix()
			}
		case StatusSending, StatusReceiving:
			if o.Updated < stallCut {
				o.Status = StatusFailed
				o.Error = "传输超时中断"
				o.Updated = now.Unix()
			}
		}
	}
}

// PruneFinished 清理早已结束的传输单。
func (s *OfferStore) PruneFinished(maxAge time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cut := time.Now().Add(-maxAge).Unix()
	for id, o := range s.byID {
		switch o.Status {
		case StatusPending, StatusAccepted, StatusReceiving, StatusSending:
			continue
		}
		if o.Updated < cut {
			delete(s.byID, id)
		}
	}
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
	mu      sync.Mutex
	entries []HistoryEntry
}

func NewHistory() *History { return &History{} }

func (h *History) Add(e HistoryEntry) {
	h.mu.Lock()
	defer h.mu.Unlock()
	e.Time = time.Now().Unix()
	h.entries = append([]HistoryEntry{e}, h.entries...)
	if len(h.entries) > 200 {
		h.entries = h.entries[:200]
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
	defer h.mu.Unlock()
	h.entries = nil
}

// ---------- 文件名安全处理 ----------

// sanitizeRelPath 清洗对方声称的相对路径，杜绝目录穿越与非法字符。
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

// uniquePath 遇到重名文件时生成 "name (1).ext"。
func uniquePath(path string) string {
	if _, err := os.Stat(path); os.IsNotExist(err) {
		return path
	}
	dir, file := filepath.Split(path)
	ext := filepath.Ext(file)
	base := strings.TrimSuffix(file, ext)
	for i := 1; ; i++ {
		cand := filepath.Join(dir, fmt.Sprintf("%s (%d)%s", base, i, ext))
		if _, err := os.Stat(cand); os.IsNotExist(err) {
			return cand
		}
	}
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
