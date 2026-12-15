'use strict';

/* ---------------- i18n ---------------- */
const I18N = {
  zh: {
    connected: 'TLS 1.3 加密就绪', reconnecting: '服务重连中…',
    autoNote: '自动接收',
    devices: '附近设备',
    sendHeading: '发送内容', tabFile: '文件', tabText: '文本',
    incoming: '活跃传输', history: '传输历史',
    settings: '设置', searching: '正在搜索局域网设备…',
    peersOnline: (n) => `${n} 台在线`,
    onlySelfHint: '在同一局域网的其他设备上运行 LanShare，即可自动出现在上方列表中。',
    dropHint: '将文件或文件夹拖放到此处',
    dropSub: '支持多文件与整个目录，原样保留文件夹结构',
    chooseFiles: '选择文件', chooseFolder: '选择文件夹',
    textPlaceholder: '输入或粘贴要发送的文本、链接或代码片段…',
    textShortcut: 'Ctrl/⌘ + Enter 发送',
    paste: '粘贴', pasteFail: '无法读取剪贴板，请直接按 Ctrl/⌘+V 粘贴',
    clearAll: '清空', clearHistory: '清空记录',
    sendToNone: '请先选择目标设备', sendTo: '发送到 ', sendTextTo: '发送文本到 ', cancel: '取消',
    peerPinLabel: '对方已开启口令保护，请输入传输口令',
    peerPinPlaceholder: '输入对方设置的传输口令',
    pinRequiredRole: '需口令',
    transferPin: '传输口令（可选，公共网络建议开启）',
    pinUnsetPlaceholder: '未设置；输入口令以开启保护',
    pinSetPlaceholder: '已开启口令保护；留空保持不变，输入新口令可修改',
    clearPin: '关闭口令', pinCleared: '已关闭口令保护',
    securityFp: '本机 TLS 1.3 安全指纹（可在对端设备核对防中间人）',
    connect: '连接', connecting: '连接中…',
    manualHint: '未自动发现设备时，输入对方 IP:端口 连接',
    deviceName: '设备名称', downloadDir: '文件保存目录', openDir: '打开目录', openFile: '定位文件',
    fpChangedRole: '指纹变更', fpChangedWarn: (fp) => `新指纹 ${fp}，核对后可信任`, trustNewFp: '信任新指纹', fpTrusted: '已信任新指纹',
    autoAcceptTitle: '自动接收',
    autoAccept: '不弹窗确认，直接接收发来的文件与文本',
    save: '保存更改', copy: '复制', copyTextBtn: '复制文本', copied: '已复制', copyFail: '复制失败，请手动选中复制',
    acceptAndCopy: '接受并复制', acceptedAndCopied: '已接受并复制到剪贴板',
    textTag: '文本', noText: '请先输入要发送的文本内容',
    textTooLarge: '文本不能超过 2 MB',
    textMeta: (chars, size) => `${chars} 字 · ${size}`,
    textCount: (chars) => `${chars} 字`,
    thisDevice: '本机', offline: '离线', manual: '手动',
    selfAddrHint: '本机局域网地址（用于其他设备手动连接）',
    noHistory: '暂无传输记录',
    noFiles: '请先选择要发送的文件',
    preparing: '正在等待对方确认…', sendingNow: '正在发送…', finalizing: '等待对方落盘确认…',
    rejected: '对方拒绝了本次传输', expired: '对方长时间未确认，已超时',
    cancelled: '已取消发送', cancelledShort: '已取消',
    sendOk: '发送成功', sendTextOk: '文本已发送', sendFail: '发送失败：',
    filesCount: (n) => `${n} 个文件`,
    queueSummary: (n, size) => `已选 ${n} 个文件 · 共 ${size}`,
    offersCount: (n) => `${n} 项进行中`,
    historyCount: (n) => `最近 ${n} 条`,
    histMore: (first, n) => `${first} 等 ${n} 项`,
    accept: '接受', reject: '拒绝',
    to: '发给', from: '来自',
    waiting: '等待确认', accepted: '已接受', receiving: '接收中', sending: '发送中',
    done: '已完成', failed: '失败', rejectedShort: '已拒绝', expiredShort: '已过期',
    addedPeer: '已连接设备', addFail: '连接失败：', removedPeer: '已移除设备',
    settingsSaved: '设置已保存', thisMachine: '这是本机',
    historyCleared: '已清空传输历史',
    removePeerTip: '移除该设备', dismissTip: '关闭此条记录',
  },
  en: {
    connected: 'TLS 1.3 encrypted', reconnecting: 'Reconnecting…',
    autoNote: 'Auto-accept',
    devices: 'Nearby devices',
    sendHeading: 'Send', tabFile: 'Files', tabText: 'Text',
    incoming: 'Active transfers', history: 'History',
    settings: 'Settings', searching: 'Searching for LAN devices…',
    peersOnline: (n) => `${n} online`,
    onlySelfHint: 'Run LanShare on another device on the same network and it will appear here automatically.',
    dropHint: 'Drop files or folders here',
    dropSub: 'Supports multiple files and folders with original directory structure',
    chooseFiles: 'Choose files', chooseFolder: 'Choose folder',
    textPlaceholder: 'Type or paste text, links, or code snippets to send…',
    textShortcut: 'Ctrl/⌘ + Enter to send',
    paste: 'Paste', pasteFail: 'Unable to read clipboard; press Ctrl/⌘+V to paste',
    clearAll: 'Clear', clearHistory: 'Clear history',
    sendToNone: 'Select a target device first', sendTo: 'Send to ', sendTextTo: 'Send text to ', cancel: 'Cancel',
    peerPinLabel: 'This device requires a transfer PIN',
    peerPinPlaceholder: 'Enter peer transfer PIN',
    pinRequiredRole: 'PIN',
    transferPin: 'Transfer PIN (optional, recommended on public LAN)',
    pinUnsetPlaceholder: 'Not set; enter a PIN to require verification',
    pinSetPlaceholder: 'PIN active; leave blank to keep current PIN',
    clearPin: 'Disable PIN', pinCleared: 'Transfer PIN disabled',
    securityFp: 'Device TLS 1.3 fingerprint (verify on peer to prevent MITM)',
    connect: 'Connect', connecting: 'Connecting…',
    manualHint: 'Can’t find a device? Enter peer IP:port to connect',
    deviceName: 'Device name', downloadDir: 'Download directory', openDir: 'Open folder', openFile: 'Reveal',
    fpChangedRole: 'Fingerprint changed', fpChangedWarn: (fp) => `New FP ${fp}; verify before trusting`, trustNewFp: 'Trust new FP', fpTrusted: 'Trusted new fingerprint',
    autoAcceptTitle: 'Auto accept',
    autoAccept: 'Receive incoming files and text directly without prompting',
    save: 'Save changes', copy: 'Copy', copyTextBtn: 'Copy text', copied: 'Copied', copyFail: 'Copy failed, please copy manually',
    acceptAndCopy: 'Accept & copy', acceptedAndCopied: 'Accepted and copied to clipboard',
    textTag: 'Text', noText: 'Enter some text to send first',
    textTooLarge: 'Text exceeds 2 MB limit',
    textMeta: (chars, size) => `${chars} chars · ${size}`,
    textCount: (chars) => `${chars} chars`,
    thisDevice: 'This device', offline: 'Offline', manual: 'Manual',
    selfAddrHint: 'Local network addresses for manual connection',
    noHistory: 'No transfers yet',
    noFiles: 'Choose files to send first',
    preparing: 'Waiting for peer approval…', sendingNow: 'Sending…', finalizing: 'Finalizing on peer…',
    rejected: 'The peer rejected this transfer', expired: 'The peer did not respond in time',
    cancelled: 'Transfer cancelled', cancelledShort: 'Cancelled',
    sendOk: 'Sent successfully', sendTextOk: 'Text sent', sendFail: 'Send failed: ',
    filesCount: (n) => `${n} file${n > 1 ? 's' : ''}`,
    queueSummary: (n, size) => `${n} file${n > 1 ? 's' : ''} · ${size}`,
    offersCount: (n) => `${n} active`,
    historyCount: (n) => `${n} recent`,
    histMore: (first, n) => `${first} and ${n - 1} more`,
    accept: 'Accept', reject: 'Reject',
    to: 'to', from: 'from',
    waiting: 'Pending', accepted: 'Accepted', receiving: 'Receiving', sending: 'Sending',
    done: 'Done', failed: 'Failed', rejectedShort: 'Rejected', expiredShort: 'Expired',
    addedPeer: 'Connected', addFail: 'Connect failed: ', removedPeer: 'Device removed',
    settingsSaved: 'Settings saved', thisMachine: 'This is your own device',
    historyCleared: 'History cleared',
    removePeerTip: 'Remove device', dismissTip: 'Dismiss',
  },
};

/* ---------------- state ---------------- */
const state = {
  lang: localStorage.getItem('lanshare-lang') ||
    (navigator.language && navigator.language.startsWith('zh') ? 'zh' : 'en'),
  theme: localStorage.getItem('lanshare-theme') || 'light',
  connected: true,
  info: null,
  peers: [],
  offers: [],
  history: [],
  selected: null,
  peerPins: {},       // peerId -> session-cached PIN
  sendMode: 'file',   // 'file' | 'text'
  files: [],          // {file: File, rel: string}
  offerSpeed: {},     // id -> {t, bytes, speed}
  xhr: null,
  prepCtrl: null,
};

const $ = (s) => document.querySelector(s);
const t = (k, ...args) => {
  const dict = I18N[state.lang] || I18N.zh;
  const v = dict[k];
  return typeof v === 'function' ? v(...args) : (v ?? k);
};

/* ---------------- helpers ---------------- */
async function api(path, opts = {}) {
  const headers = { ...(opts.headers || {}) };
  if (opts.body && !headers['Content-Type']) {
    headers['Content-Type'] = 'application/json';
  }
  const res = await fetch(path, { ...opts, headers });
  let data = null;
  try { data = await res.json(); } catch (_) { /* empty body */ }
  if (!res.ok) {
    throw new Error((data && data.error) || `HTTP ${res.status}`);
  }
  return data;
}

function toast(msg, type = '') {
  const el = document.createElement('div');
  el.className = `toast ${type}`;
  el.textContent = msg;
  $('#toasts').appendChild(el);
  setTimeout(() => el.remove(), 3800);
}

async function copyText(str) {
  if (navigator.clipboard && window.isSecureContext) {
    try {
      await navigator.clipboard.writeText(str);
      return true;
    } catch (_) { /* fall through */ }
  }
  const ta = document.createElement('textarea');
  ta.value = str;
  ta.setAttribute('readonly', '');
  ta.style.cssText = 'position:fixed;top:-9999px;left:-9999px;opacity:0';
  document.body.appendChild(ta);
  ta.select();
  ta.setSelectionRange(0, str.length);
  let ok = false;
  try { ok = document.execCommand('copy'); } catch (_) { ok = false; }
  ta.remove();
  return ok;
}

function fmtSize(n) {
  if (n == null || Number.isNaN(n)) return '';
  if (n < 1024) return `${n} B`;
  const units = ['KB', 'MB', 'GB', 'TB'];
  let v = n;
  let i = -1;
  do { v /= 1024; i++; } while (v >= 1024 && i < units.length - 1);
  return `${v.toFixed(v >= 100 ? 0 : 1)} ${units[i]}`;
}

function fmtSpeed(bps) {
  if (!bps || bps <= 0) return '';
  return `${fmtSize(bps)}/s`;
}

function fmtTime(ts) {
  if (!ts) return '';
  const d = new Date(ts * 1000);
  const today = new Date();
  const sameDay = d.toDateString() === today.toDateString();
  const hm = `${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`;
  return sameDay ? hm : `${d.getMonth() + 1}/${d.getDate()} ${hm}`;
}

function basename(p) {
  if (!p) return '';
  const parts = String(p).replace(/\\/g, '/').split('/');
  return parts[parts.length - 1] || p;
}

function escapeHtml(s) {
  return String(s ?? '').replace(/[&<>"']/g, (c) => ({
    '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;',
  }[c]));
}

function peerTone(id) {
  const palette = ['#1d4ed8', '#0f766e', '#334155', '#4338ca', '#b45309', '#1e40af', '#047857'];
  let h = 0;
  const str = String(id || '');
  for (let i = 0; i < str.length; i++) h = (h * 31 + str.charCodeAt(i)) >>> 0;
  return palette[h % palette.length];
}

function osLabel(osStr) {
  const s = String(osStr || '').toLowerCase();
  if (s.startsWith('darwin')) return 'macOS';
  if (s.startsWith('windows')) return 'Windows';
  if (s.startsWith('linux')) return 'Linux';
  return osStr || '';
}

function utf8ByteLength(str) {
  return new TextEncoder().encode(str || '').length;
}

function charCount(str) {
  return [...(str || '')].length;
}

/* ---------------- theme & i18n ---------------- */
function applyTheme() {
  document.documentElement.setAttribute('data-theme', state.theme);
  $('#icon-sun').classList.toggle('hidden', state.theme === 'light');
  $('#icon-moon').classList.toggle('hidden', state.theme !== 'light');
}

function applyI18n() {
  document.querySelectorAll('[data-i18n]').forEach((el) => {
    const key = el.getAttribute('data-i18n');
    const v = I18N[state.lang][key];
    if (typeof v === 'string') el.textContent = v;
  });
  document.documentElement.lang = state.lang === 'zh' ? 'zh-CN' : 'en';
  $('#lang').value = state.lang;
  $('#text-input').placeholder = t('textPlaceholder');
  $('#send-pin').placeholder = t('peerPinPlaceholder');
  updateTextMeta();
  renderConnection();
  renderFileList();
  renderPeers();
  renderOffers();
  renderHistory();
  updateSendButton();
}

/* ---------------- data polling & SSE ---------------- */
let refreshInFlight = false;
let refreshTimer = null;
let historyTimer = null;
let sseSource = null;
let sseConnected = false;
let sseRefreshDebounce = null;

function setConnected(ok) {
  if (state.connected === ok) return;
  state.connected = ok;
  renderConnection();
}

function renderConnection() {
  const el = $('#conn-status');
  el.classList.toggle('online', state.connected);
  el.classList.toggle('offline', !state.connected);
  el.textContent = state.connected ? t('connected') : t('reconnecting');
}

async function refresh() {
  if (refreshInFlight) return;
  refreshInFlight = true;
  try {
    const [info, peers, offers] = await Promise.all([
      api('/api/info'), api('/api/peers'), api('/api/offers'),
    ]);
    setConnected(true);
    state.info = info;
    state.peers = Array.isArray(peers) ? peers : [];
    state.offers = Array.isArray(offers) ? offers : [];
    renderSelf();
    renderPeers();
    renderOffers();
    updateDocumentTitle();
    if (!$('#settings-dialog').open) fillSettings();
  } catch (_) {
    setConnected(false);
  } finally {
    refreshInFlight = false;
  }
}

async function refreshHistory() {
  try {
    const hist = await api('/api/history');
    state.history = Array.isArray(hist) ? hist : [];
    renderHistory();
  } catch (_) { /* ignore */ }
}

function connectSSE() {
  if (typeof EventSource === 'undefined') return;
  if (sseSource) {
    try { sseSource.close(); } catch (_) { /* ignore */ }
  }
  const es = new EventSource('/api/events');
  sseSource = es;
  es.addEventListener('ready', () => {
    sseConnected = true;
    setConnected(true);
    schedulePoll();
  });
  es.addEventListener('update', (ev) => {
    let kind = '';
    try { kind = JSON.parse(ev.data); } catch (_) { kind = ev.data || ''; }
    clearTimeout(sseRefreshDebounce);
    sseRefreshDebounce = setTimeout(() => {
      if (kind === 'history') {
        refreshHistory();
      } else {
        refresh();
        if (kind === 'offers') refreshHistory();
      }
    }, 60);
  });
  es.onerror = () => {
    sseConnected = false;
    schedulePoll();
  };
}

function schedulePoll() {
  clearTimeout(refreshTimer);
  const delay = sseConnected
    ? (document.hidden ? 25000 : 12000)
    : (document.hidden ? 6000 : 2000);
  refreshTimer = setTimeout(async () => {
    await refresh();
    schedulePoll();
  }, delay);
}

function scheduleHistoryPoll() {
  clearTimeout(historyTimer);
  const delay = sseConnected
    ? (document.hidden ? 45000 : 25000)
    : (document.hidden ? 12000 : 5000);
  historyTimer = setTimeout(async () => {
    await refreshHistory();
    scheduleHistoryPoll();
  }, delay);
}

function updateDocumentTitle() {
  const pending = state.offers.filter((o) => o.dir === 'in' && o.status === 'pending').length;
  const base = state.lang === 'zh' ? 'LanShare · 局域网互传' : 'LanShare · LAN Transfer';
  document.title = pending > 0 ? `(${pending}) ${base}` : base;
}

/* ---------------- rendering ---------------- */
const renderCache = {};

function renderSelf() {
  if (!state.info) return;
  $('#self-name').textContent = state.info.name || 'LanShare';
  $('#auto-indicator').classList.toggle('hidden', !state.info.auto_accept);
}

function getSelectedOnlinePeer() {
  return state.peers.find((p) => p.id === state.selected && !p.self && p.online && !p.cert_fp_changed) || null;
}

function renderPeers() {
  const box = $('#peers');
  const othersOnline = state.peers.filter((p) => !p.self && p.online).length;
  $('#peer-summary').textContent = t('peersOnline', othersOnline);

  const key = state.lang + ':' + JSON.stringify({ p: state.peers, s: state.selected });
  if (renderCache.peers === key) return;
  renderCache.peers = key;

  if (!state.peers.length) {
    box.innerHTML = `<div class="empty">${escapeHtml(t('searching'))}</div>`;
    updateSendButton();
    return;
  }
  box.innerHTML = '';
  const hasOthers = state.peers.some((p) => !p.self);
  for (const p of state.peers) {
    const el = document.createElement('div');
    const isSel = state.selected === p.id && !p.self && p.online && !p.cert_fp_changed;
    el.className = 'peer' + (p.self ? ' self' : '') +
      (!p.self && !p.online ? ' offline' : '') +
      (p.cert_fp_changed ? ' fp-changed' : '') +
      (isSel ? ' selected' : '');
    if (!p.self) {
      el.setAttribute('role', 'option');
      el.setAttribute('aria-selected', String(isSel));
    }

    const roles = [];
    if (p.self) roles.push(t('thisDevice'));
    if (p.cert_fp_changed) roles.push(t('fpChangedRole'));
    if (p.pin_required) roles.push(t('pinRequiredRole'));
    if (!p.self && p.manual) roles.push(t('manual'));
    if (!p.self && !p.online) roles.push(t('offline'));
    const roleClass = p.self ? ' is-self' : (p.cert_fp_changed ? ' is-warn' : '');
    const roleHtml = roles.length
      ? `<span class="peer-role${roleClass}">${escapeHtml(roles.join(' · '))}</span>`
      : '';

    const displayIP = (p.self && state.info && state.info.addrs && state.info.addrs.length)
      ? state.info.addrs[0]
      : p.ip;
    const shortFp = p.short_fp || (p.self && state.info ? state.info.short_fp : '');
    const subParts = [osLabel(p.os), `${displayIP}:${p.port}`, shortFp].filter(Boolean).join(' · ');
    const bgStyle = p.self ? '' : ` style="background:${peerTone(p.id)}"`;
    const warnHtml = p.cert_fp_changed
      ? `<div class="peer-warn-bar"><span>${escapeHtml(t('fpChangedWarn', p.pending_short_fp || ''))}</span><button class="text-action" type="button" data-trust="${escapeHtml(p.id)}">${escapeHtml(t('trustNewFp'))}</button></div>`
      : '';
    el.innerHTML = `
      <div class="avatar"${bgStyle}>${escapeHtml((p.name || '?')[0].toUpperCase())}</div>
      <div class="peer-info">
        <div class="peer-name-row">
          <span class="peer-name" title="${escapeHtml(p.name)}">${escapeHtml(p.name)}</span>
          ${roleHtml}
        </div>
        <div class="peer-sub tabular">${escapeHtml(subParts)}</div>
        ${warnHtml}
      </div>
      <div class="peer-actions">
        ${isSel ? '<span class="peer-check" aria-label="Selected">✓</span>' : ''}
        ${!p.self && p.manual ? `<button class="row-close" type="button" data-rm="${escapeHtml(p.id)}" title="${escapeHtml(t('removePeerTip'))}" aria-label="${escapeHtml(t('removePeerTip'))}">✕</button>` : ''}
      </div>`;
    if (!p.self) {
      el.addEventListener('click', (e) => {
        if (e.target.closest('.row-close') || e.target.closest('[data-trust]')) return;
        if (!p.online || p.cert_fp_changed) return;
        state.selected = state.selected === p.id ? null : p.id;
        renderPeers();
        updateSendButton();
      });
      const trustBtn = el.querySelector('[data-trust]');
      if (trustBtn) {
        trustBtn.addEventListener('click', async (e) => {
          e.stopPropagation();
          try {
            await api(`/api/peers/${encodeURIComponent(p.id)}/trust`, { method: 'POST' });
            toast(t('fpTrusted'), 'success');
            refresh();
          } catch (err) {
            toast(err.message, 'error');
          }
        });
      }
      const rmBtn = el.querySelector('.row-close');
      if (rmBtn) {
        rmBtn.addEventListener('click', async (e) => {
          e.stopPropagation();
          try {
            await api(`/api/peers/${encodeURIComponent(p.id)}`, { method: 'DELETE' });
            if (state.selected === p.id) state.selected = null;
            toast(t('removedPeer'));
            refresh();
          } catch (err) {
            toast(err.message, 'error');
          }
        });
      }
    }
    box.appendChild(el);
  }
  if (!hasOthers) {
    const hint = document.createElement('div');
    hint.className = 'peer-empty-note';
    hint.textContent = t('onlySelfHint');
    box.appendChild(hint);
  }
  updateSendButton();
}

function setSendMode(mode) {
  state.sendMode = mode === 'text' ? 'text' : 'file';
  $('#tab-file').classList.toggle('active', state.sendMode === 'file');
  $('#tab-file').setAttribute('aria-selected', String(state.sendMode === 'file'));
  $('#tab-text').classList.toggle('active', state.sendMode === 'text');
  $('#tab-text').setAttribute('aria-selected', String(state.sendMode === 'text'));
  $('#file-panel').classList.toggle('hidden', state.sendMode !== 'file');
  $('#text-panel').classList.toggle('hidden', state.sendMode !== 'text');
  updateSendButton();
  if (state.sendMode === 'text') $('#text-input').focus();
}

function updateTextMeta() {
  const val = $('#text-input').value || '';
  const bytes = utf8ByteLength(val);
  $('#text-meta').textContent = t('textMeta', charCount(val), fmtSize(bytes));
}

function updateSendButton() {
  const btn = $('#btn-send');
  const pinRow = $('#pin-row');
  const pinInput = $('#send-pin');
  const peer = getSelectedOnlinePeer();
  const needPin = Boolean(peer && peer.pin_required);
  pinRow.classList.toggle('hidden', !needPin);
  if (needPin && pinInput.dataset.peerId !== peer.id) {
    pinInput.dataset.peerId = peer.id;
    pinInput.value = state.peerPins[peer.id] || '';
  } else if (!needPin) {
    pinInput.dataset.peerId = '';
  }

  if (sending || state.xhr) {
    btn.disabled = true;
    return;
  }
  const pinMissing = needPin && !(pinInput.value || '').trim();
  if (state.sendMode === 'text') {
    const hasText = ($('#text-input').value || '').trim().length > 0;
    btn.disabled = !peer || !hasText || pinMissing;
    btn.textContent = peer ? `${t('sendTextTo')}${peer.name}` : t('sendToNone');
    return;
  }
  btn.disabled = !peer || !state.files.length || pinMissing;
  btn.textContent = peer
    ? `${t('sendTo')}${peer.name}${state.files.length ? ` (${state.files.length})` : ''}`
    : t('sendToNone');
}

const STATUS_I18N = {
  pending: 'waiting', accepted: 'accepted', receiving: 'receiving', sending: 'sending',
  done: 'done', failed: 'failed', rejected: 'rejectedShort', expired: 'expiredShort', cancelled: 'cancelledShort',
};

function offerSpeed(id, now, total) {
  const prev = state.offerSpeed[id];
  let speed = prev && prev.speed ? prev.speed : 0;
  if (prev && now > prev.t && total > prev.bytes) {
    const inst = (total - prev.bytes) / (now - prev.t);
    speed = speed ? speed * 0.6 + inst * 0.4 : inst;
  }
  state.offerSpeed[id] = { t: now, bytes: total, speed };
  return speed;
}

function flashCopied(btn, originalText) {
  btn.classList.add('copied-ok');
  btn.textContent = `${t('copied')} ✓`;
  setTimeout(() => {
    btn.classList.remove('copied-ok');
    btn.textContent = originalText;
  }, 1800);
}

function renderOffers() {
  const card = $('#incoming-card');
  const box = $('#offers');
  const list = state.offers.filter((o) => o.dir === 'in' || (o.status === 'sending' && !state.xhr));
  const sig = state.lang + ':' + JSON.stringify(list.map((o) => [o.id, o.kind, o.status, o.received, o.error, (o.text || '').length]));
  const shouldBeVisible = list.length > 0;
  const isVisible = !card.classList.contains('hidden');
  if (renderCache.offers === sig && isVisible === shouldBeVisible) return;
  renderCache.offers = sig;

  $('#offer-summary').textContent = t('offersCount', list.length);
  card.classList.toggle('hidden', !shouldBeVisible);
  box.innerHTML = '';

  const activeIds = new Set(list.map((o) => o.id));
  for (const id of Object.keys(state.offerSpeed)) {
    if (!activeIds.has(id)) delete state.offerSpeed[id];
  }

  for (const o of list) {
    const isText = o.kind === 'text';
    const now = performance.now() / 1000;
    const speed = (!isText && (o.status === 'receiving' || o.status === 'sending'))
      ? offerSpeed(o.id, now, o.received) : 0;
    const pct = o.total > 0 ? Math.min(100, (o.received / o.total) * 100) : (o.status === 'done' ? 100 : 0);
    const files = o.files || [];

    let title;
    let sub;
    if (isText) {
      title = `${escapeHtml(t('from'))} <span class="offer-peer">${escapeHtml(o.peer.name)}</span> · ${escapeHtml(t('textTag'))}`;
      sub = `${t('textCount', charCount(o.text))} · ${fmtSize(o.total)} · ${fmtTime(o.created)}`;
    } else {
      const dirLabel = o.dir === 'in' ? t('from') : t('to');
      title = `${escapeHtml(dirLabel)} <span class="offer-peer">${escapeHtml(o.peer.name)}</span> · ${escapeHtml(t('filesCount', files.length))} (${fmtSize(o.total)})`;
      sub = `${files.map((f) => f.name).slice(0, 3).join(', ')}${files.length > 3 ? ` +${files.length - 3}` : ''}`;
    }

    const showBar = !isText && ['receiving', 'sending', 'done'].includes(o.status);
    const bar = showBar ? `
      <div class="offer-progress">
        <div class="progress-track"><div class="progress-fill ${o.status === 'done' ? 'done' : ''}" style="width:${o.status === 'done' ? 100 : pct.toFixed(1)}%"></div></div>
        <div class="progress-meta">
          <span class="meta-text tabular">${fmtSize(o.status === 'done' ? o.total : o.received)} / ${fmtSize(o.total)}${speed ? ' · ' + fmtSpeed(speed) : ''}</span>
          <span class="meta-text tabular">${o.status === 'done' ? '100%' : `${pct.toFixed(0)}%`}</span>
        </div>
      </div>` : '';
    const textBox = isText && o.text && (o.status === 'done' || o.status === 'pending')
      ? `<pre class="offer-text-box ${o.status === 'pending' ? 'pending-preview' : ''}">${escapeHtml(o.text)}</pre>`
      : '';
    const err = o.error ? `<div class="offer-error">${escapeHtml(o.error)}</div>` : '';
    const canDismiss = ['done', 'failed', 'rejected', 'expired', 'cancelled'].includes(o.status);
    const el = document.createElement('div');
    el.className = 'offer' + (o.status === 'pending' ? ' is-pending' : '');

    let sideActions = '';
    if (o.status === 'pending' && isText) {
      sideActions = `
        <button class="btn compact primary" type="button" data-act="accept-copy">${escapeHtml(t('acceptAndCopy'))}</button>
        <button class="btn compact ghost" type="button" data-act="accept">${escapeHtml(t('accept'))}</button>
        <button class="btn compact danger" type="button" data-act="reject">${escapeHtml(t('reject'))}</button>`;
    } else if (o.status === 'pending') {
      sideActions = `
        <button class="btn compact primary" type="button" data-act="accept">${escapeHtml(t('accept'))}</button>
        <button class="btn compact danger" type="button" data-act="reject">${escapeHtml(t('reject'))}</button>`;
    } else if (isText && o.status === 'done' && o.text) {
      sideActions = `<button class="btn compact ghost" type="button" data-act="copy">${escapeHtml(t('copyTextBtn'))}</button>`;
    } else if (!isText && o.dir === 'in' && o.status === 'done' && files.length > 0) {
      sideActions = `<button class="btn compact ghost" type="button" data-act="open">${escapeHtml(t('openFile'))}</button>`;
    }

    el.innerHTML = `
      <div class="offer-main">
        <div class="offer-title">${title}</div>
        <div class="offer-sub tabular">${escapeHtml(sub)}</div>
        ${err}
      </div>
      <div class="offer-side">
        ${sideActions}
        <span class="offer-status ${escapeHtml(o.status)}">${escapeHtml(t(STATUS_I18N[o.status] || o.status))}</span>
        ${canDismiss ? `<button class="row-close" type="button" data-act="dismiss" title="${escapeHtml(t('dismissTip'))}" aria-label="${escapeHtml(t('dismissTip'))}">✕</button>` : ''}
      </div>
      ${textBox}
      ${bar}`;

    if (o.status === 'pending') {
      const acceptCopyBtn = el.querySelector('[data-act=accept-copy]');
      if (acceptCopyBtn) {
        acceptCopyBtn.addEventListener('click', async () => {
          try {
            const res = await api(`/api/offer/${encodeURIComponent(o.id)}/accept`, { method: 'POST' });
            const copied = await copyText(res.text ?? o.text ?? '');
            toast(copied ? t('acceptedAndCopied') : t('copyFail'), copied ? 'success' : 'error');
          } catch (e) {
            toast(e.message, 'error');
          }
          refresh();
          refreshHistory();
        });
      }
      el.querySelector('[data-act=accept]').addEventListener('click', async () => {
        try { await api(`/api/offer/${encodeURIComponent(o.id)}/accept`, { method: 'POST' }); }
        catch (e) { toast(e.message, 'error'); }
        refresh();
        refreshHistory();
      });
      el.querySelector('[data-act=reject]').addEventListener('click', async () => {
        try { await api(`/api/offer/${encodeURIComponent(o.id)}/reject`, { method: 'POST' }); }
        catch (e) { toast(e.message, 'error'); }
        refresh();
      });
    }
    const copyBtn = el.querySelector('[data-act=copy]');
    if (copyBtn) {
      copyBtn.addEventListener('click', async () => {
        const ok = await copyText(o.text || '');
        if (ok) {
          flashCopied(copyBtn, t('copyTextBtn'));
          toast(t('copied'), 'success');
        } else {
          toast(t('copyFail'), 'error');
        }
      });
    }
    const openBtn = el.querySelector('[data-act=open]');
    if (openBtn) {
      openBtn.addEventListener('click', async () => {
        try {
          await api('/api/open', { method: 'POST', body: JSON.stringify({ path: files[0].name || '' }) });
        } catch (e) {
          toast(e.message, 'error');
        }
      });
    }
    if (canDismiss) {
      el.querySelector('[data-act=dismiss]').addEventListener('click', async () => {
        try { await api(`/api/offer/${encodeURIComponent(o.id)}`, { method: 'DELETE' }); }
        catch (e) { toast(e.message, 'error'); }
        refresh();
      });
    }
    box.appendChild(el);
  }
}

function renderHistory() {
  const box = $('#history');
  const summary = $('#history-summary');
  const clearBtn = $('#btn-clear-hist');
  const sig = state.lang + ':' + JSON.stringify(state.history);
  if (renderCache.history === sig) return;
  renderCache.history = sig;

  summary.textContent = state.history.length ? t('historyCount', state.history.length) : '';
  clearBtn.classList.toggle('hidden', state.history.length === 0);

  if (!state.history.length) {
    box.innerHTML = `<div class="empty">${escapeHtml(t('noHistory'))}</div>`;
    return;
  }
  box.innerHTML = '';
  for (const h of state.history) {
    const isText = h.kind === 'text';
    const files = h.files || [];
    const el = document.createElement('div');
    el.className = `hist-item ${escapeHtml(h.status)}`;
    if (isText) {
      const preview = String(h.text || '').replace(/\s+/g, ' ').trim();
      const short = preview.length > 90 ? preview.slice(0, 90) + '…' : preview;
      el.innerHTML = `
        <div class="hist-dir ${h.dir === 'in' ? 'in' : 'out'}" aria-hidden="true">${h.dir === 'in' ? '↓' : '↑'}</div>
        <div class="h-main">
          <div class="h-title" title="${escapeHtml(h.text || '')}">${escapeHtml(short)}</div>
          <div class="h-sub tabular">${escapeHtml(t('textTag'))} · ${escapeHtml(h.dir === 'in' ? t('from') : t('to'))} ${escapeHtml(h.peer)} · ${escapeHtml(t('textCount', charCount(h.text)))} · ${fmtTime(h.time)}</div>
        </div>
        ${h.text ? `<button class="text-action" type="button" data-hcopy="1">${escapeHtml(t('copy'))}</button>` : ''}
        <div class="h-status">${escapeHtml(t(STATUS_I18N[h.status] || h.status))}</div>`;
      const copyBtn = el.querySelector('[data-hcopy]');
      if (copyBtn) {
        copyBtn.addEventListener('click', async () => {
          const ok = await copyText(h.text || '');
          if (ok) {
            flashCopied(copyBtn, t('copy'));
            toast(t('copied'), 'success');
          } else {
            toast(t('copyFail'), 'error');
          }
        });
      }
    } else {
      const firstRaw = files[0] || '';
      const firstName = basename(firstRaw);
      const label = files.length <= 1 ? firstName : t('histMore', firstName, files.length);
      const canOpen = h.dir === 'in' && h.status === 'done' && firstRaw;
      el.innerHTML = `
        <div class="hist-dir ${h.dir === 'in' ? 'in' : 'out'}" aria-hidden="true">${h.dir === 'in' ? '↓' : '↑'}</div>
        <div class="h-main">
          <div class="h-title" title="${escapeHtml(files.join('\n'))}">${escapeHtml(label)}</div>
          <div class="h-sub tabular">${escapeHtml(h.dir === 'in' ? t('from') : t('to'))} ${escapeHtml(h.peer)} · ${fmtSize(h.total)} · ${fmtTime(h.time)}</div>
        </div>
        ${canOpen ? `<button class="text-action" type="button" data-hopen="1">${escapeHtml(t('openFile'))}</button>` : ''}
        <div class="h-status">${escapeHtml(t(STATUS_I18N[h.status] || h.status))}</div>`;
      const openBtn = el.querySelector('[data-hopen]');
      if (openBtn) {
        openBtn.addEventListener('click', async () => {
          try {
            await api('/api/open', { method: 'POST', body: JSON.stringify({ path: firstRaw }) });
          } catch (e) {
            toast(e.message, 'error');
          }
        });
      }
    }
    box.appendChild(el);
  }
}

/* ---------------- file collection ---------------- */
function addFiles(items) {
  for (const it of items) {
    if (!state.files.some((f) => f.rel === it.rel && f.file.size === it.file.size)) {
      state.files.push(it);
    }
  }
  renderFileList();
}

function renderFileList() {
  const box = $('#file-list');
  const summary = $('#file-summary');
  const summaryText = $('#file-summary-text');
  box.innerHTML = '';
  if (!state.files.length) {
    summary.classList.add('hidden');
    updateSendButton();
    return;
  }
  const totalBytes = state.files.reduce((acc, f) => acc + (f.file.size || 0), 0);
  summaryText.textContent = t('queueSummary', state.files.length, fmtSize(totalBytes));
  summary.classList.remove('hidden');

  state.files.forEach((f, i) => {
    const el = document.createElement('div');
    el.className = 'file-item';
    el.innerHTML = `
      <span class="fname" title="${escapeHtml(f.rel)}">${escapeHtml(f.rel)}</span>
      <span class="fsize tabular">${fmtSize(f.file.size)}</span>
      <button class="row-close" type="button" title="Remove" aria-label="Remove">✕</button>`;
    el.querySelector('.row-close').addEventListener('click', () => {
      state.files.splice(i, 1);
      renderFileList();
    });
    box.appendChild(el);
  });
  updateSendButton();
}

function walkEntry(entry, prefix) {
  return new Promise((resolve) => {
    if (entry.isFile) {
      entry.file((f) => {
        addFiles([{ file: f, rel: prefix + f.name }]);
        resolve();
      }, () => resolve());
    } else if (entry.isDirectory) {
      const reader = entry.createReader();
      const batch = () => reader.readEntries(async (entries) => {
        if (!entries.length) { resolve(); return; }
        for (const e of entries) {
          await walkEntry(e, `${prefix}${entry.name}/`);
        }
        batch();
      }, () => resolve());
      batch();
    } else {
      resolve();
    }
  });
}

async function handleDrop(e) {
  e.preventDefault();
  dragDepth = 0;
  $('#dropzone').classList.remove('dragover');
  const items = [...(e.dataTransfer.items || [])];
  const entries = items.map((i) => i.webkitGetAsEntry && i.webkitGetAsEntry()).filter(Boolean);
  if (!entries.length) {
    addFiles([...e.dataTransfer.files].map((f) => ({ file: f, rel: f.name })));
    return;
  }
  for (const en of entries) await walkEntry(en, '');
}

/* ---------------- send flow ---------------- */
let sending = false;

function showProgress(text, pct, mode = '') {
  const prog = $('#send-progress');
  const fill = $('#send-bar-fill');
  prog.classList.remove('hidden');
  fill.classList.remove('indeterminate', 'done', 'failed');
  if (mode === 'indeterminate') {
    fill.classList.add('indeterminate');
  } else {
    fill.style.width = `${pct}%`;
    if (mode) fill.classList.add(mode);
  }
  $('#send-progress-text').textContent = text;
}

function hideProgress() {
  const prog = $('#send-progress');
  const fill = $('#send-bar-fill');
  prog.classList.add('hidden');
  fill.classList.remove('indeterminate', 'done', 'failed');
  fill.style.width = '0%';
}

async function send() {
  if (sending || state.xhr) return;
  const peer = getSelectedOnlinePeer();
  if (!peer) { toast(t('sendToNone'), 'error'); return; }
  if (state.sendMode === 'text') {
    await sendText(peer);
    return;
  }
  if (!state.files.length) { toast(t('noFiles'), 'error'); return; }

  sending = true;
  const btn = $('#btn-send');
  btn.disabled = true;
  btn.textContent = t('preparing');
  showProgress(t('preparing'), 0, 'indeterminate');

  const ctrl = new AbortController();
  state.prepCtrl = ctrl;
  $('#btn-cancel').onclick = () => ctrl.abort();

  const pin = peer.pin_required ? ($('#send-pin').value || '').trim() : '';
  if (pin) state.peerPins[peer.id] = pin;

  try {
    const prep = await api('/api/send/prepare', {
      method: 'POST',
      signal: ctrl.signal,
      body: JSON.stringify({
        target: peer.id,
        files: state.files.map((f) => ({ name: f.rel, size: f.file.size })),
        pin,
      }),
    });
    state.prepCtrl = null;
    if (prep.status !== 'accepted') {
      hideProgress();
      toast(prep.status === 'rejected' ? t('rejected') : t('expired'), 'error');
      refresh();
      return;
    }
    btn.textContent = t('sendingNow');
    await upload(peer, prep.offer);
  } catch (e) {
    state.prepCtrl = null;
    hideProgress();
    if (e.name === 'AbortError') {
      toast(t('cancelled'));
    } else if (!e._toasted) {
      toast(t('sendFail') + e.message, 'error');
    }
    refresh();
  } finally {
    sending = false;
    state.prepCtrl = null;
    updateSendButton();
  }
}

async function sendText(peer) {
  const input = $('#text-input');
  const content = input.value || '';
  if (!content.trim()) { toast(t('noText'), 'error'); return; }
  if (utf8ByteLength(content) > 2 * 1024 * 1024) { toast(t('textTooLarge'), 'error'); return; }

  sending = true;
  const btn = $('#btn-send');
  btn.disabled = true;
  btn.textContent = t('preparing');
  showProgress(t('preparing'), 0, 'indeterminate');

  const ctrl = new AbortController();
  state.prepCtrl = ctrl;
  $('#btn-cancel').onclick = () => ctrl.abort();

  const pin = peer.pin_required ? ($('#send-pin').value || '').trim() : '';
  if (pin) state.peerPins[peer.id] = pin;

  try {
    const res = await api('/api/send/text', {
      method: 'POST',
      signal: ctrl.signal,
      body: JSON.stringify({ target: peer.id, text: content, pin }),
    });
    state.prepCtrl = null;
    if (res.status === 'done' || res.status === 'accepted') {
      showProgress(`100% · ${t('sendTextOk')}`, 100, 'done');
      toast(t('sendTextOk'), 'success');
      input.value = '';
      updateTextMeta();
      refreshHistory();
      setTimeout(hideProgress, 800);
    } else {
      hideProgress();
      toast(res.status === 'rejected' ? t('rejected') : t('expired'), 'error');
      refreshHistory();
    }
  } catch (e) {
    state.prepCtrl = null;
    hideProgress();
    if (e.name === 'AbortError') {
      toast(t('cancelled'));
    } else {
      toast(t('sendFail') + e.message, 'error');
    }
  } finally {
    sending = false;
    state.prepCtrl = null;
    updateSendButton();
    refresh();
  }
}

function upload(peer, offerId) {
  return new Promise((resolve, reject) => {
    const fd = new FormData();
    for (const f of state.files) fd.append('files', f.file, f.rel);

    showProgress(`0% · ${t('sendingNow')}`, 0);

    let lastT = 0; let lastLoaded = 0; let speed = 0;
    const xhr = new XMLHttpRequest();
    state.xhr = xhr;
    xhr.open('POST', `/api/send/transfer?offer=${encodeURIComponent(offerId)}&target=${encodeURIComponent(peer.id)}`);
    xhr.upload.addEventListener('progress', (e) => {
      if (!e.lengthComputable) return;
      const now = e.timeStamp / 1000;
      if (now > lastT) {
        const inst = (e.loaded - lastLoaded) / (now - lastT);
        speed = speed ? speed * 0.7 + inst * 0.3 : inst;
      }
      lastT = now; lastLoaded = e.loaded;
      const pct = Math.min(100, (e.loaded / e.total) * 100);
      if (e.loaded >= e.total) {
        showProgress(`100% · ${t('finalizing')}`, 100);
      } else {
        showProgress(`${pct.toFixed(0)}% · ${fmtSize(e.loaded)} / ${fmtSize(e.total)}${speed ? ' · ' + fmtSpeed(speed) : ''}`, pct);
      }
    });
    const finish = (ok, msg) => {
      state.xhr = null;
      if (ok) {
        showProgress(`100% · ${t('sendOk')}`, 100, 'done');
        toast(t('sendOk'), 'success');
        state.files = [];
        renderFileList();
        refreshHistory();
        setTimeout(hideProgress, 900);
        resolve();
      } else {
        showProgress(msg || t('failed'), 100, 'failed');
        setTimeout(hideProgress, 900);
        const err = new Error(msg || 'network error');
        toast(t('sendFail') + err.message, 'error');
        err._toasted = true;
        reject(err);
      }
      refresh();
    };
    xhr.onload = () => {
      let msg = `HTTP ${xhr.status}`;
      try { msg = JSON.parse(xhr.responseText).error || msg; } catch (_) { /* ignore */ }
      finish(xhr.status === 200, xhr.status === 200 ? '' : msg);
    };
    xhr.onerror = () => finish(false, 'network error');
    xhr.onabort = () => {
      state.xhr = null;
      hideProgress();
      const err = new Error(t('cancelled'));
      err.name = 'AbortError';
      reject(err);
      refresh();
    };
    $('#btn-cancel').onclick = () => xhr.abort();
    xhr.send(fd);
  });
}

/* ---------------- settings dialog ---------------- */
function fillSettings() {
  if (!state.info || $('#settings-dialog').open) return;
  $('#set-name').value = state.info.name || '';
  $('#set-dir').value = state.info.download_dir || '';
  $('#set-auto').checked = !!state.info.auto_accept;
  const pinInput = $('#set-pin');
  pinInput.value = '';
  pinInput.placeholder = state.info.pin_enabled ? t('pinSetPlaceholder') : t('pinUnsetPlaceholder');
  $('#btn-clear-pin').classList.toggle('hidden', !state.info.pin_enabled);
  $('#self-fp').textContent = state.info.short_fp || '';
  const addrs = (state.info.addrs && state.info.addrs.length)
    ? state.info.addrs.map((ip) => {
      const host = ip.includes(':') ? `[${ip}]` : ip;
      return `${host}:${state.info.port}`;
    }).join('\n')
    : `127.0.0.1:${state.info.port}`;
  $('#self-addr').textContent = addrs;
}

async function saveSettings() {
  const btn = $('#btn-set-save');
  btn.disabled = true;
  try {
    const payload = {
      name: $('#set-name').value.trim(),
      download_dir: $('#set-dir').value.trim(),
      auto_accept: $('#set-auto').checked,
    };
    const newPin = $('#set-pin').value.trim();
    if (newPin !== '') payload.pin = newPin;
    await api('/api/settings', {
      method: 'POST',
      body: JSON.stringify(payload),
    });
    toast(t('settingsSaved'), 'success');
    $('#settings-dialog').close();
    refresh();
  } catch (e) {
    toast(e.message, 'error');
  } finally {
    btn.disabled = false;
  }
}

async function clearPinSetting() {
  try {
    await api('/api/settings', {
      method: 'POST',
      body: JSON.stringify({ pin: '' }),
    });
    toast(t('pinCleared'), 'success');
    $('#set-pin').value = '';
    $('#set-pin').placeholder = t('pinUnsetPlaceholder');
    $('#btn-clear-pin').classList.add('hidden');
    if (state.info) state.info.pin_enabled = false;
    refresh();
  } catch (e) {
    toast(e.message, 'error');
  }
}

/* ---------------- manual peer ---------------- */
async function addManualPeer() {
  const input = $('#manual-addr');
  const btn = $('#btn-add-peer');
  const addr = input.value.trim();
  if (!addr || btn.disabled) return;
  btn.disabled = true;
  btn.textContent = t('connecting');
  try {
    const res = await api('/api/peers/add', {
      method: 'POST',
      body: JSON.stringify({ address: addr }),
    });
    if (res.peer && res.peer.id === (state.info && state.info.id)) {
      toast(t('thisMachine'), 'error');
      return;
    }
    state.selected = res.peer.id;
    toast(`${t('addedPeer')}: ${res.peer.name}`, 'success');
    input.value = '';
    refresh();
  } catch (e) {
    toast(t('addFail') + e.message, 'error');
  } finally {
    btn.disabled = false;
    btn.textContent = t('connect');
  }
}

/* ---------------- init ---------------- */
let dragDepth = 0;

function init() {
  applyTheme();
  applyI18n();

  $('#btn-theme').addEventListener('click', () => {
    state.theme = state.theme === 'dark' ? 'light' : 'dark';
    localStorage.setItem('lanshare-theme', state.theme);
    applyTheme();
  });

  $('#lang').addEventListener('change', (e) => {
    state.lang = e.target.value;
    localStorage.setItem('lanshare-lang', state.lang);
    applyI18n();
  });

  const dz = $('#dropzone');
  dz.addEventListener('dragenter', (e) => {
    e.preventDefault();
    dragDepth++;
    dz.classList.add('dragover');
  });
  dz.addEventListener('dragover', (e) => {
    e.preventDefault();
    dz.classList.add('dragover');
  });
  dz.addEventListener('dragleave', () => {
    dragDepth = Math.max(0, dragDepth - 1);
    if (dragDepth === 0) dz.classList.remove('dragover');
  });
  dz.addEventListener('drop', handleDrop);
  dz.addEventListener('click', (e) => {
    if (e.target.closest('button')) return;
    $('#file-input').click();
  });
  dz.addEventListener('keydown', (e) => {
    if (e.key === 'Enter' || e.key === ' ') {
      e.preventDefault();
      $('#file-input').click();
    }
  });

  $('#btn-files').addEventListener('click', () => $('#file-input').click());
  $('#btn-folder').addEventListener('click', () => $('#folder-input').click());
  $('#file-input').addEventListener('change', (e) => {
    addFiles([...e.target.files].map((f) => ({ file: f, rel: f.webkitRelativePath || f.name })));
    e.target.value = '';
  });
  $('#folder-input').addEventListener('change', (e) => {
    addFiles([...e.target.files].map((f) => ({ file: f, rel: f.webkitRelativePath || f.name })));
    e.target.value = '';
  });
  $('#btn-clear-files').addEventListener('click', () => {
    state.files = [];
    renderFileList();
  });

  $('#tab-file').addEventListener('click', () => setSendMode('file'));
  $('#tab-text').addEventListener('click', () => setSendMode('text'));
  $('#text-input').addEventListener('input', () => {
    updateTextMeta();
    updateSendButton();
  });
  $('#text-input').addEventListener('keydown', (e) => {
    if ((e.metaKey || e.ctrlKey) && e.key === 'Enter') {
      e.preventDefault();
      send();
    }
  });
  $('#btn-clear-text').addEventListener('click', () => {
    $('#text-input').value = '';
    updateTextMeta();
    updateSendButton();
    $('#text-input').focus();
  });
  $('#btn-paste-text').addEventListener('click', async () => {
    if (!navigator.clipboard || !navigator.clipboard.readText) {
      toast(t('pasteFail'), 'error');
      return;
    }
    try {
      const clip = await navigator.clipboard.readText();
      if (clip) {
        const input = $('#text-input');
        input.value = input.value ? `${input.value}\n${clip}` : clip;
        updateTextMeta();
        updateSendButton();
        input.focus();
      }
    } catch (_) {
      toast(t('pasteFail'), 'error');
    }
  });

  $('#send-pin').addEventListener('input', () => {
    const peer = getSelectedOnlinePeer();
    if (peer) state.peerPins[peer.id] = $('#send-pin').value;
    updateSendButton();
  });
  $('#btn-send').addEventListener('click', send);
  $('#btn-add-peer').addEventListener('click', addManualPeer);
  $('#manual-addr').addEventListener('keydown', (e) => { if (e.key === 'Enter') addManualPeer(); });

  const dlg = $('#settings-dialog');
  const openSettings = () => { fillSettings(); dlg.showModal(); };
  $('#btn-settings').addEventListener('click', openSettings);
  $('#self-trigger').addEventListener('click', openSettings);
  $('#btn-set-cancel').addEventListener('click', () => dlg.close());
  $('#btn-set-x').addEventListener('click', () => dlg.close());
  $('#btn-set-save').addEventListener('click', saveSettings);
  $('#btn-clear-pin').addEventListener('click', clearPinSetting);
  $('#btn-open-dir').addEventListener('click', async () => {
    try {
      await api('/api/open', { method: 'POST', body: JSON.stringify({ path: '' }) });
    } catch (e) {
      toast(e.message, 'error');
    }
  });
  dlg.addEventListener('click', (e) => { if (e.target === dlg) dlg.close(); });

  const copyAddr = async () => {
    const ok = await copyText($('#self-addr').textContent.trim());
    toast(ok ? t('copied') : t('copyFail'), ok ? 'success' : 'error');
  };
  $('#self-addr').addEventListener('click', copyAddr);
  $('#btn-copy-addr').addEventListener('click', copyAddr);

  const copyFp = async () => {
    const ok = await copyText($('#self-fp').textContent.trim());
    toast(ok ? t('copied') : t('copyFail'), ok ? 'success' : 'error');
  };
  $('#self-fp').addEventListener('click', copyFp);
  $('#btn-copy-fp').addEventListener('click', copyFp);

  $('#btn-clear-hist').addEventListener('click', async () => {
    try {
      await api('/api/history/clear', { method: 'POST' });
      state.history = [];
      renderHistory();
      toast(t('historyCleared'));
    } catch (e) {
      toast(e.message, 'error');
    }
  });

  document.addEventListener('visibilitychange', () => {
    if (!document.hidden) {
      refresh();
      refreshHistory();
      schedulePoll();
      scheduleHistoryPoll();
    }
  });

  connectSSE();
  refresh().then(schedulePoll);
  refreshHistory().then(scheduleHistoryPoll);
}

init();
