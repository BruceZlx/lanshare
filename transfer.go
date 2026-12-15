package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	headerPin        = "X-LanShare-Pin"
	headerOfferToken = "X-Offer-Token"
)

type httpStatusError struct {
	Code int
	Msg  string
}

func (e *httpStatusError) Error() string { return e.Msg }

var errTransferExceedsOffer = errors.New("上传数据超出已确认的总大小")

// checkPin 校验对端是否提供了正确的传输口令（若本机开启了口令保护），并做防爆破限流。
func (s *Server) checkPin(w http.ResponseWriter, r *http.Request) bool {
	expected := s.configSnapshot().Pin
	if expected == "" {
		return true
	}
	ip := ""
	if parsed := requestRemoteIP(r); parsed != nil {
		ip = parsed.String()
	}
	if !s.pinLimit.Allow(ip) {
		writeErr(w, http.StatusTooManyRequests, "口令错误次数过多，请 1 分钟后再试")
		return false
	}
	got := strings.TrimSpace(r.Header.Get(headerPin))
	if got == "" {
		writeErr(w, http.StatusUnauthorized, "对方已开启口令保护，请输入传输口令")
		return false
	}
	if !constantTimeEqualStr(got, expected) {
		s.pinLimit.RecordFail(ip)
		writeErr(w, http.StatusUnauthorized, "传输口令错误")
		return false
	}
	s.pinLimit.Reset(ip)
	return true
}

// ---------- P2P 接收端（强制 TLS 1.3） ----------

// handleP2POffer 处理对方发来的文件“传输请求”（仅元数据，需通过口令校验与路径/配额检查）。
func (s *Server) handleP2POffer(w http.ResponseWriter, r *http.Request) {
	if !s.checkPin(w, r) {
		return
	}
	var req struct {
		From  PeerSummary `json:"from"`
		Files []OfferFile `json:"files"`
		Total int64       `json:"total"`
	}
	if !readJSON(w, r, &req, 8<<20) {
		return
	}
	if req.From.ID == "" || req.From.Name == "" || len(req.Files) == 0 || req.Total < 0 {
		writeErr(w, http.StatusBadRequest, "无效的传输请求")
		return
	}
	if len(req.Files) > maxOfferFiles {
		writeErr(w, http.StatusBadRequest, fmt.Sprintf("单次传输文件数超过上限（%d）", maxOfferFiles))
		return
	}
	var sum int64
	cleanFiles := make([]OfferFile, len(req.Files))
	for i, f := range req.Files {
		if f.Size < 0 {
			writeErr(w, http.StatusBadRequest, "无效的文件大小")
			return
		}
		rel, err := sanitizeRelPath(f.Name)
		if err != nil {
			writeErr(w, http.StatusBadRequest, "文件名不合法: "+err.Error())
			return
		}
		if sum > (1<<62)-f.Size {
			writeErr(w, http.StatusBadRequest, "文件总大小溢出")
			return
		}
		sum += f.Size
		cleanFiles[i] = OfferFile{Name: filepath.ToSlash(rel), Size: f.Size}
	}
	if sum != req.Total {
		writeErr(w, http.StatusBadRequest, "声明的总大小与文件清单不一致")
		return
	}

	status := StatusPending
	if s.configSnapshot().AutoAccept {
		status = StatusAccepted
	} else if err := s.offers.CheckIncomingQuota(req.From.ID); err != nil {
		writeErr(w, http.StatusTooManyRequests, err.Error())
		return
	}
	off := s.offers.Create("in", req.From, cleanFiles, req.Total, status)
	if status == StatusPending {
		go notifyUser("LanShare 收到传输请求",
			fmt.Sprintf("%s 想发送 %s（%s）", req.From.Name, fileSummary(cleanFiles), humanSize(req.Total)))
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": off.ID, "status": off.Status, "token": off.Token})
}

// handleP2PTextReceive 处理对方发来的加密纯文本传输。
func (s *Server) handleP2PTextReceive(w http.ResponseWriter, r *http.Request) {
	if !s.checkPin(w, r) {
		return
	}
	var req struct {
		From PeerSummary `json:"from"`
		Text string      `json:"text"`
	}
	if !readJSON(w, r, &req, maxTextBytes+(64<<10)) {
		return
	}
	if req.From.ID == "" || req.From.Name == "" {
		writeErr(w, http.StatusBadRequest, "无效的发送方信息")
		return
	}
	if strings.TrimSpace(req.Text) == "" {
		writeErr(w, http.StatusBadRequest, "文本内容不能为空")
		return
	}
	if len(req.Text) > maxTextBytes {
		writeErr(w, http.StatusRequestEntityTooLarge, "文本超过 2 MB 上限")
		return
	}
	status := StatusPending
	if s.configSnapshot().AutoAccept {
		status = StatusDone
	} else if err := s.offers.CheckIncomingQuota(req.From.ID); err != nil {
		writeErr(w, http.StatusTooManyRequests, err.Error())
		return
	}
	off := s.offers.CreateText("in", req.From, req.Text, status)
	if status == StatusDone {
		s.hist.Add(HistoryEntry{
			Kind:   KindText,
			Dir:    "in",
			Peer:   req.From.Name,
			Text:   req.Text,
			Total:  off.Total,
			Status: StatusDone,
		})
		go notifyUser("LanShare 收到文本",
			fmt.Sprintf("来自 %s：%s", req.From.Name, textPreview(req.Text, 60)))
	} else {
		go notifyUser("LanShare 收到文本请求",
			fmt.Sprintf("%s 发来一段文本（%d 字）：%s", req.From.Name, utf8.RuneCountInString(req.Text), textPreview(req.Text, 40)))
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": off.ID, "status": off.Status, "token": off.Token})
}

// handleP2POfferStatus 供发送方凭单次随机令牌查询接收确认状态。
// 支持 ?wait=1 长轮询：当状态仍为 pending 时最长阻塞 20s，一旦接收方操作立刻返回。
func (s *Server) handleP2POfferStatus(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	off, exists, valid := s.offers.VerifyToken(id, r.Header.Get(headerOfferToken))
	if !exists {
		writeErr(w, http.StatusNotFound, "传输不存在")
		return
	}
	if !valid {
		writeErr(w, http.StatusForbidden, "无效的传输令牌")
		return
	}
	if off.Status == StatusPending && r.URL.Query().Get("wait") == "1" {
		waitCtx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		go func() {
			select {
			case <-s.done:
				cancel()
			case <-waitCtx.Done():
			}
		}()
		updated, ok := s.offers.WaitChange(waitCtx, id, StatusPending)
		cancel()
		if !ok {
			writeErr(w, http.StatusNotFound, "传输不存在")
			return
		}
		off = updated
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"id":     off.ID,
		"status": off.Status,
		"error":  off.Error,
	})
}

// handleP2POfferCancel 允许发送方凭单次令牌取消尚未开始传输的请求，避免接收端残留弹窗。
func (s *Server) handleP2POfferCancel(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	_, exists, valid := s.offers.VerifyToken(id, r.Header.Get(headerOfferToken))
	if !exists {
		writeErr(w, http.StatusNotFound, "传输不存在")
		return
	}
	if !valid {
		writeErr(w, http.StatusForbidden, "无效的传输令牌")
		return
	}
	off, exists, _ := s.offers.CancelIfActive(id)
	if !exists {
		writeErr(w, http.StatusNotFound, "传输不存在")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "status": off.Status})
}

// handleP2PReceive 校验单次令牌后接收加密 multipart 文件流：
//   - 严格核对文件清单与总大小上限（不超出用户已确认的 Offer）；
//   - 使用 os.OpenRoot 限制所有磁盘操作在接收目录内（内核级防符号链接逃逸）；
//   - 先写入 .lanshare-*.part 临时文件，写完后原子提升为唯一最终文件名，失败时清理本批次残留。
func (s *Server) handleP2PReceive(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("offer")
	_, exists, valid := s.offers.VerifyToken(id, r.Header.Get(headerOfferToken))
	if !exists {
		writeErr(w, http.StatusNotFound, "传输不存在或已过期")
		return
	}
	if !valid {
		writeErr(w, http.StatusForbidden, "无效的传输令牌")
		return
	}
	off, exists, swapped := s.offers.CompareAndSwapStatus(id, StatusAccepted, StatusReceiving, "")
	if !exists {
		writeErr(w, http.StatusNotFound, "传输不存在或已过期")
		return
	}
	if !swapped {
		writeErr(w, http.StatusConflict, "对方尚未接受该传输或已在接收中（当前: "+off.Status+"）")
		return
	}
	mr, err := r.MultipartReader()
	if err != nil {
		s.offers.SetStatus(id, StatusFailed, err.Error())
		writeErr(w, http.StatusBadRequest, "需要 multipart/form-data: "+err.Error())
		return
	}

	downloadDir := s.configSnapshot().DownloadDir
	if err := os.MkdirAll(downloadDir, 0o755); err != nil {
		s.offers.SetStatus(id, StatusFailed, "创建接收目录失败: "+err.Error())
		writeErr(w, http.StatusInternalServerError, "创建接收目录失败: "+err.Error())
		return
	}
	root, err := os.OpenRoot(downloadDir)
	if err != nil {
		s.offers.SetStatus(id, StatusFailed, "打开接收目录失败: "+err.Error())
		writeErr(w, http.StatusInternalServerError, "打开接收目录失败: "+err.Error())
		return
	}
	defer root.Close()

	// 构建已确认文件清单（清洗后路径 -> 期望出现次数）
	expectedFiles := make(map[string]int, len(off.Files))
	for _, f := range off.Files {
		if rel, err := sanitizeRelPath(f.Name); err == nil {
			expectedFiles[rel]++
		}
	}
	maxFiles := len(off.Files)
	maxTotal := off.Total

	var savedRel []string
	var savedAbs []string
	var totalRead int64
	buf := make([]byte, 512*1024)

	cleanupSaved := func() {
		for _, rel := range savedRel {
			_ = root.Remove(rel)
		}
	}
	fail := func(code int, msg string) {
		cleanupSaved()
		s.offers.SetStatus(id, StatusFailed, msg)
		cur, _ := s.offers.Snapshot(id)
		s.hist.Add(HistoryEntry{Dir: "in", Peer: off.Peer.Name, Files: names(off.Files), Total: cur.Received, Status: StatusFailed})
		writeErr(w, code, msg)
	}

	for {
		part, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			fail(http.StatusBadRequest, "读取数据失败: "+err.Error())
			return
		}
		name := partFilename(part)
		if name == "" {
			_, _ = io.Copy(io.Discard, part)
			_ = part.Close()
			continue
		}
		if maxFiles > 0 && len(savedRel) >= maxFiles {
			_ = part.Close()
			fail(http.StatusBadRequest, "上传文件数量超出已确认清单")
			return
		}
		rel, err := sanitizeRelPath(name)
		if err != nil {
			_ = part.Close()
			fail(http.StatusBadRequest, err.Error())
			return
		}
		if len(expectedFiles) > 0 {
			if rem := expectedFiles[rel]; rem <= 0 {
				_ = part.Close()
				fail(http.StatusBadRequest, "包含未经确认的文件: "+filepath.ToSlash(rel))
				return
			}
			expectedFiles[rel]--
		}

		f, partRel, err := createPartFileInRoot(root, rel)
		if err != nil {
			_ = part.Close()
			fail(http.StatusInternalServerError, "创建临时文件失败: "+err.Error())
			return
		}
		lr := &limitedCountingReader{
			r:         part,
			id:        id,
			store:     s.offers,
			remaining: maxTotal - totalRead,
		}
		written, copyErr := io.CopyBuffer(f, lr, buf)
		closeErr := f.Close()
		_ = part.Close()
		totalRead += written
		if copyErr != nil || closeErr != nil {
			_ = root.Remove(partRel)
			if errors.Is(copyErr, errTransferExceedsOffer) {
				fail(http.StatusRequestEntityTooLarge, errTransferExceedsOffer.Error())
				return
			}
			msg := "接收中断"
			if copyErr != nil {
				msg = "接收中断: " + copyErr.Error()
			} else if closeErr != nil {
				msg = "保存文件失败: " + closeErr.Error()
			}
			fail(http.StatusBadGateway, msg)
			return
		}

		finalRel, err := promotePartFileInRoot(root, partRel, rel)
		if err != nil {
			_ = root.Remove(partRel)
			fail(http.StatusInternalServerError, "保存文件失败: "+err.Error())
			return
		}
		savedRel = append(savedRel, finalRel)
		savedAbs = append(savedAbs, filepath.Join(downloadDir, finalRel))
	}
	if len(savedAbs) == 0 {
		fail(http.StatusBadRequest, "未收到任何文件")
		return
	}
	s.offers.SetCompleted(id, savedAbs, totalRead)
	s.hist.Add(HistoryEntry{Dir: "in", Peer: off.Peer.Name, Files: savedAbs, Total: totalRead, Status: StatusDone})
	go notifyUser("LanShare 已接收",
		fmt.Sprintf("来自 %s 的 %s 已保存", off.Peer.Name, fileSummary(off.Files)))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "files": savedAbs})
}

// ---------- 本机管理面：查看与确认传输 ----------

func (s *Server) handleOffers(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.offers.List())
}

func (s *Server) handleOfferAccept(w http.ResponseWriter, r *http.Request) {
	s.decideOffer(w, r, StatusAccepted)
}

func (s *Server) handleOfferReject(w http.ResponseWriter, r *http.Request) {
	s.decideOffer(w, r, StatusRejected)
}

func (s *Server) handleOfferDismiss(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !s.offers.Dismiss(id) {
		writeErr(w, http.StatusConflict, "只能移除已结束的传输记录")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) decideOffer(w http.ResponseWriter, r *http.Request, target string) {
	id := r.PathValue("id")
	var (
		off     Offer
		exists  bool
		swapped bool
	)
	if target == StatusAccepted {
		off, exists, swapped = s.offers.AcceptPending(id)
	} else {
		off, exists, swapped = s.offers.CompareAndSwapStatus(id, StatusPending, target, "")
	}
	if !exists {
		writeErr(w, http.StatusNotFound, "传输不存在")
		return
	}
	if !swapped {
		writeErr(w, http.StatusConflict, "该请求当前状态为 "+off.Status)
		return
	}
	if off.Kind == KindText && off.Status == StatusDone {
		s.hist.Add(HistoryEntry{
			Kind:   KindText,
			Dir:    "in",
			Peer:   off.Peer.Name,
			Text:   off.Text,
			Total:  off.Total,
			Status: StatusDone,
		})
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "status": off.Status, "text": off.Text})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "status": off.Status})
}

type countingReader struct {
	r     io.Reader
	id    string
	store *OfferStore
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	if n > 0 {
		c.store.AddReceived(c.id, int64(n))
	}
	return n, err
}

// limitedCountingReader 在统计接收进度的同时强制校验累计读取字节不超过 remaining。
type limitedCountingReader struct {
	r         io.Reader
	id        string
	store     *OfferStore
	remaining int64
}

func (c *limitedCountingReader) Read(p []byte) (int, error) {
	// 最多多探 1 字节以检测超限
	if int64(len(p)) > c.remaining+1 {
		p = p[:c.remaining+1]
	}
	n, err := c.r.Read(p)
	if int64(n) > c.remaining {
		if c.remaining > 0 {
			c.store.AddReceived(c.id, c.remaining)
		}
		return int(c.remaining), errTransferExceedsOffer
	}
	if n > 0 {
		c.remaining -= int64(n)
		c.store.AddReceived(c.id, int64(n))
	}
	return n, err
}

// partFilename 取出浏览器/CLI 写入的完整文件名（含相对路径）。
func partFilename(part *multipart.Part) string {
	cd := part.Header.Get("Content-Disposition")
	if cd == "" {
		return ""
	}
	_, params, err := mime.ParseMediaType(cd)
	if err != nil {
		return ""
	}
	return params["filename"]
}

func names(files []OfferFile) []string {
	out := make([]string, len(files))
	for i, f := range files {
		out[i] = f.Name
	}
	return out
}

// ---------- 本机管理面：发起加密发送 ----------

// handleSendPrepare 浏览器先提交文件清单，本机通过 TLS 1.3 向对方发起询问并长轮询等待确认。
func (s *Server) handleSendPrepare(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Target string      `json:"target"`
		Files  []OfferFile `json:"files"`
		Pin    string      `json:"pin,omitempty"`
	}
	if !readJSON(w, r, &req, 8<<20) {
		return
	}
	peer, ok := s.peers.Get(req.Target)
	if !ok {
		writeErr(w, http.StatusNotFound, "目标设备不在线或不存在")
		return
	}
	if peer.Self {
		writeErr(w, http.StatusBadRequest, "不能发送给本机")
		return
	}
	if peer.CertFPChanged {
		writeErr(w, http.StatusConflict, "目标设备证书指纹发生变更，请先核对并点击信任新指纹")
		return
	}
	if len(req.Files) == 0 {
		writeErr(w, http.StatusBadRequest, "请先选择要发送的文件")
		return
	}
	if len(req.Files) > maxOfferFiles {
		writeErr(w, http.StatusBadRequest, fmt.Sprintf("单次传输文件数超过上限（%d）", maxOfferFiles))
		return
	}
	var total int64
	for _, f := range req.Files {
		if f.Size < 0 {
			writeErr(w, http.StatusBadRequest, "无效的文件大小")
			return
		}
		total += f.Size
	}
	cfg := s.configSnapshot()
	from := PeerSummary{ID: cfg.ID, Name: cfg.Name, OS: goosArch()}
	resp, err := s.p2p.SendOffer(r.Context(), peer, from, req.Files, total, req.Pin)
	if err != nil {
		writePeerErr(w, r.Context(), peer, err)
		return
	}

	status := resp.Status
	if status == StatusPending {
		status = s.p2p.WaitDecision(r.Context(), s.done, peer, resp.ID, resp.Token, 130*time.Second)
	}
	if r.Context().Err() != nil {
		return
	}
	if status == StatusAccepted {
		s.offers.CreateWithIDAndToken(resp.ID, resp.Token, "out", peerSummaryOf(peer), req.Files, total, StatusAccepted)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"offer": resp.ID, "status": status, "peer": peer.Name,
	})
}

// handleSendTransfer 对方已接受，把浏览器上传的 multipart 流经 TLS 1.3 直接转发给对方。
func (s *Server) handleSendTransfer(w http.ResponseWriter, r *http.Request) {
	offerID := r.URL.Query().Get("offer")
	peerID := r.URL.Query().Get("target")
	off, exists, swapped := s.offers.CompareAndSwapStatus(offerID, StatusAccepted, StatusSending, "")
	if !exists || off.Dir != "out" {
		writeErr(w, http.StatusNotFound, "传输会话不存在，请重新发起")
		return
	}
	if !swapped {
		writeErr(w, http.StatusConflict, "该传输当前状态为 "+off.Status)
		return
	}
	peer, ok := s.peers.Get(peerID)
	if !ok {
		s.offers.SetStatus(offerID, StatusFailed, "目标设备已下线")
		writeErr(w, http.StatusBadGateway, "目标设备已下线")
		return
	}
	if peer.CertFPChanged {
		s.offers.SetStatus(offerID, StatusFailed, "目标设备证书指纹发生变更")
		writeErr(w, http.StatusConflict, "目标设备证书指纹发生变更，请先确认信任")
		return
	}

	bodyReader := &countingReader{r: r.Body, id: offerID, store: s.offers}
	resp, err := s.p2p.StreamTransfer(r.Context(), peer, offerID, off.Token, r.Header.Get("Content-Type"), r.ContentLength, bodyReader)
	if err != nil {
		msg := "连接对方失败: " + err.Error()
		if r.Context().Err() != nil {
			msg = "发送已取消"
		}
		s.offers.SetStatus(offerID, StatusFailed, msg)
		s.hist.Add(HistoryEntry{Dir: "out", Peer: peer.Name, Files: names(off.Files), Total: off.Total, Status: StatusFailed})
		writeErr(w, http.StatusBadGateway, msg)
		return
	}
	defer resp.Body.Close()
	if actualFP, err := verifyResponsePeerFP(resp, peer.CertFP); err != nil {
		s.offers.SetStatus(offerID, StatusFailed, err.Error())
		s.hist.Add(HistoryEntry{Dir: "out", Peer: peer.Name, Files: names(off.Files), Total: off.Total, Status: StatusFailed})
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	} else {
		s.peers.MarkTrusted(peer.ID, actualFP, peer.Name)
	}
	if resp.StatusCode != http.StatusOK {
		msg := extractErrorMessage(resp.Body, "对方返回 "+resp.Status)
		s.offers.SetStatus(offerID, StatusFailed, msg)
		s.hist.Add(HistoryEntry{Dir: "out", Peer: peer.Name, Files: names(off.Files), Total: off.Total, Status: StatusFailed})
		writeErr(w, http.StatusBadGateway, msg)
		return
	}
	s.offers.SetStatus(offerID, StatusDone, "")
	s.hist.Add(HistoryEntry{Dir: "out", Peer: peer.Name, Files: names(off.Files), Total: off.Total, Status: StatusDone})
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_, _ = io.Copy(w, resp.Body)
}

// handleSendText 把纯文本经 TLS 1.3 直接发送到目标设备，等待对方确认或自动接收完成。
func (s *Server) handleSendText(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Target string `json:"target"`
		Text   string `json:"text"`
		Pin    string `json:"pin,omitempty"`
	}
	if !readJSON(w, r, &req, maxTextBytes+(64<<10)) {
		return
	}
	peer, ok := s.peers.Get(req.Target)
	if !ok {
		writeErr(w, http.StatusNotFound, "目标设备不在线或不存在")
		return
	}
	if peer.Self {
		writeErr(w, http.StatusBadRequest, "不能发送给本机")
		return
	}
	if peer.CertFPChanged {
		writeErr(w, http.StatusConflict, "目标设备证书指纹发生变更，请先核对并点击信任新指纹")
		return
	}
	if strings.TrimSpace(req.Text) == "" {
		writeErr(w, http.StatusBadRequest, "文本内容不能为空")
		return
	}
	if len(req.Text) > maxTextBytes {
		writeErr(w, http.StatusRequestEntityTooLarge, "文本超过 2 MB 上限")
		return
	}
	cfg := s.configSnapshot()
	from := PeerSummary{ID: cfg.ID, Name: cfg.Name, OS: goosArch()}
	resp, err := s.p2p.SendText(r.Context(), peer, from, req.Text, req.Pin)
	if err != nil {
		writePeerErr(w, r.Context(), peer, err)
		return
	}
	status := resp.Status
	if status == StatusPending {
		status = s.p2p.WaitDecision(r.Context(), s.done, peer, resp.ID, resp.Token, 130*time.Second)
	}
	if r.Context().Err() != nil {
		return
	}
	if status == StatusAccepted {
		status = StatusDone
	}
	if status == StatusDone && peer.CertFP != "" {
		s.peers.MarkTrusted(peer.ID, peer.CertFP, peer.Name)
	}
	histStatus := status
	if histStatus != StatusDone && histStatus != StatusRejected {
		histStatus = StatusFailed
	}
	s.hist.Add(HistoryEntry{
		Kind:   KindText,
		Dir:    "out",
		Peer:   peer.Name,
		Text:   req.Text,
		Total:  int64(len(req.Text)),
		Status: histStatus,
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"offer": resp.ID, "status": status, "peer": peer.Name,
	})
}

func (s *Server) handleHistory(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.hist.List())
}

func (s *Server) handleHistoryClear(w http.ResponseWriter, r *http.Request) {
	s.hist.Clear()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// ---------- 设备间 TLS 1.3 HTTP 小工具 ----------

func pinHeaders(pin string) map[string]string {
	pin = strings.TrimSpace(pin)
	if pin == "" {
		return nil
	}
	return map[string]string{headerPin: pin}
}

func writePeerErr(w http.ResponseWriter, ctx context.Context, peer Peer, err error) {
	if ctx.Err() != nil {
		writeErr(w, http.StatusRequestTimeout, "已取消发送")
		return
	}
	var statusErr *httpStatusError
	if errors.As(err, &statusErr) {
		switch statusErr.Code {
		case http.StatusUnauthorized, http.StatusTooManyRequests, http.StatusForbidden, http.StatusBadRequest, http.StatusRequestEntityTooLarge:
			writeErr(w, statusErr.Code, statusErr.Msg)
			return
		}
	}
	writeErr(w, http.StatusBadGateway, fmt.Sprintf("无法连接 %s（%s:%d）: %v", peer.Name, peer.IP, peer.Port, err))
}

func extractErrorMessage(body io.Reader, fallback string) string {
	b, _ := io.ReadAll(io.LimitReader(body, 4<<10))
	var parsed struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(b, &parsed) == nil && strings.TrimSpace(parsed.Error) != "" {
		return parsed.Error
	}
	if msg := strings.TrimSpace(string(b)); msg != "" {
		return msg
	}
	return fallback
}

func peerSummaryOf(p Peer) PeerSummary {
	return PeerSummary{ID: p.ID, Name: p.Name, OS: p.OS}
}
