// Shared helpers and UI building blocks (API client, formatting, Red Hat
// Design System based fragments, YAML/JSON viewers, spec references).
import { html, svg, nothing } from 'lit';
import { unsafeHTML } from 'lit/directives/unsafe-html.js';
import { marked } from 'marked';
import DOMPurify from 'dompurify';
import { tr, locale } from './i18n.js';

export { tr };
export const API = '/wfm/v1';

export async function api(path, opts = {}) {
  const init = { method: opts.method || 'GET', headers: {} };
  if (opts.body !== undefined) {
    if (opts.body instanceof FormData) init.body = opts.body;
    else { init.body = JSON.stringify(opts.body); init.headers['Content-Type'] = 'application/json'; }
  }
  const r = await fetch(API + path, init);
  const text = await r.text();
  let data = null;
  try { data = text ? JSON.parse(text) : null; } catch { data = text; }
  if (!r.ok) {
    const err = new Error((data && data.error) || `HTTP ${r.status}`);
    err.status = r.status; err.fields = data && data.errors; throw err;
  }
  return data;
}

export const state = { rerender: () => {} };

// ---------- toasts ----------
export function toast(title, body = '', kind = 'success') {
  let host = document.querySelector('.toast-host');
  if (!host) { host = document.createElement('div'); host.className = 'toast-host'; document.body.append(host); }
  const a = document.createElement('rh-alert');
  a.setAttribute('state', kind); a.setAttribute('dismissable', ''); a.setAttribute('variant', 'toast');
  a.innerHTML = `<h3 slot="header"></h3><p></p>`;
  a.querySelector('h3').textContent = title; a.querySelector('p').textContent = body;
  host.append(a);
  setTimeout(() => a.remove(), kind === 'danger' ? 12000 : 6000);
}

export function errorText(e) {
  if (!e) return '';
  let s = e.message || String(e);
  if (e.fields && e.fields.length) s += ' — ' + e.fields.map(f => `${f.field}: ${f.message}`).join('; ');
  return s;
}

// ---------- modal confirmation (native dialog) ----------
export function confirmBox(title, body, { ok = tr('実行', 'Confirm'), danger = false } = {}) {
  return new Promise(resolve => {
    const d = document.createElement('dialog');
    d.className = 'modal';
    d.innerHTML = `<h3></h3><p></p><div class="row end"><button class="btn secondary" value="cancel"></button><button class="btn ${danger ? 'danger' : 'primary'}" value="ok"></button></div>`;
    d.querySelector('h3').textContent = title;
    d.querySelector('p').textContent = body;
    const [c, o] = d.querySelectorAll('button');
    c.textContent = tr('キャンセル', 'Cancel'); o.textContent = ok;
    c.onclick = () => d.close('cancel'); o.onclick = () => d.close('ok');
    d.addEventListener('close', () => { resolve(d.returnValue === 'ok'); d.remove(); });
    document.body.append(d); d.showModal(); o.focus();
  });
}

// ---------- formatting ----------
export function ago(t) {
  if (!t || t.startsWith?.('0001')) return '—';
  const d = (Date.now() - new Date(t).getTime()) / 1000;
  if (d < 0) return tr(`${dur(-d)}後`, 'in ' + dur(-d));
  if (d < 5) return tr('たった今', 'just now');
  return tr(`${dur(d)}前`, dur(d) + ' ago');
}
export function dur(s) {
  if (s < 60) return Math.round(s) + tr('秒', 's');
  if (s < 3600) return Math.round(s / 60) + tr('分', 'm');
  if (s < 86400) return Math.round(s / 3600) + tr('時間', 'h');
  return Math.round(s / 86400) + tr('日', 'd');
}
export const fmtTime = t => (!t || t.startsWith?.('0001')) ? '—' : new Date(t).toLocaleString(locale());
export const short = (s, n = 8) => (s || '').slice(0, n);
export const shortDigest = d => d ? d.slice(0, 19) + '…' : '—';

export function markdown(md) {
  return html`<div class="markdown">${unsafeHTML(DOMPurify.sanitize(marked.parse(md || '')))}</div>`;
}

// ---------- deployment states (Margo deployment-status) ----------
export const STATES = {
  pending: { ja: '待機中', color: 'gray', icon: 'clock' },
  installing: { ja: 'インストール中', color: 'blue', icon: 'in-progress' },
  installed: { ja: '稼働中', color: 'green', icon: 'check-circle' },
  failed: { ja: '失敗', color: 'red', icon: 'error' },
  removing: { ja: '削除中', color: 'orange', icon: 'in-progress' },
  removed: { ja: '削除済み', color: 'gray', icon: 'minus-circle' },
};
export function stateLabel(s) { return STATES[s] ? tr(STATES[s].ja, s) : s; }
export function stateTag(s, opts = {}) {
  if (!s) return html`<rh-tag color="gray" variant="outline" compact>${tr('報告を待っています', 'awaiting report')}</rh-tag>`;
  const m = STATES[s] || { color: 'gray' };
  return html`<rh-tag color=${m.color} ?compact=${opts.compact}>${tr(m.ja || s, s)}${opts.noSpec ? nothing : html`<span class="spec-val">${s}</span>`}</rh-tag>`;
}

// Lifecycle stepper: pending → installing → installed (failed / removing → removed branch)
export function lifecycle(st, phase, big = false) {
  const removing = phase === 'deleting' || st === 'removing' || st === 'removed';
  const steps = removing ? ['installed', 'removing', 'removed'] : ['pending', 'installing', 'installed'];
  let idx = steps.indexOf(st);
  if (removing && st !== 'removing' && st !== 'removed') idx = 1;
  if (!st) idx = -1;
  const failed = st === 'failed';
  return html`<ol class="lifecycle ${failed ? 'failed' : ''} ${big ? 'big' : ''}" aria-label=${tr('デプロイの進み具合', 'Deployment lifecycle')}>
    ${steps.map((s, i) => html`<li class=${failed ? (i < 2 ? 'done' : 'fail') : i < idx ? 'done' : i === idx ? (s === 'installed' || s === 'removed' ? 'done current' : 'current') : ''}>
      <span class="dot"></span><span class="lbl">${failed && i === 2 ? tr('失敗', 'failed') : stateLabel(s)}</span></li>`)}
  </ol>`;
}

// ---------- deployment mode (standalone Margo | Margo gateway on flightctl) ----------
export const env = { mode: 'standalone' };
export const isFctl = () => env.mode === 'flightctl';
export const byMode = (fctl, standalone) => (isFctl() ? fctl : standalone);
// online: flightctl's view in flightctl mode, recent WM API traffic otherwise
export function isOnline(d) {
  if (d?.registeredInOtherMode) return false;
  if (isFctl()) return d?.flightctl?.status === 'Online';
  return !!d?.lastSeen && !d.lastSeen.startsWith('0001') && Date.now() - new Date(d.lastSeen) < 3 * 60 * 1000;
}
// a device registered in the other mode: kept (usable again after switching back), not managed here
export function otherModeStatus(m) {
  const ja = `このモードでは使えません（${m} モードで登録）`;
  return html`<span title=${tr('このデバイスは、いまのモードには登録されていません。ポリシーの対象やデプロイ先にはなりません。登録したモードに戻すと、元どおり使えます。', 'This device is not registered in the running mode. It is neither a policy target nor a deployment target; switch back to its mode to use it again.')}><span class="status-dot"></span>${tr(ja, `Not used in this mode (registered in ${m} mode)`)}</span>`;
}
export function devStatus(d) {
  if (d?.registeredInOtherMode) return otherModeStatus(d.registeredInOtherMode);
  if (isFctl()) return fctlStatus(d?.flightctl);
  const seen = d?.lastSeen && !d.lastSeen.startsWith('0001');
  return fctlStatus({ status: isOnline(d) ? 'Online' : seen ? 'Offline' : 'Unknown' });
}
export const sysInfo = d => d?.flightctl?.systemInfo || d?.host || {};

// ---------- RHDS-based fragments ----------
export function fctlStatus(f) {
  const s = f?.status || 'Unknown';
  const cls = s === 'Online' ? 'ok' : s === 'Unknown' ? '' : (s === 'Degraded' ? 'warn' : 'bad');
  const ja = { Online: 'オンライン', Offline: 'オフライン', Degraded: '劣化', Unknown: '不明', Error: 'エラー' }[s] || s;
  return html`<span class="nowrap"><span class="status-dot ${cls}"></span>${tr(ja, s)}</span>`;
}

export function icon(name, set = 'ui') { return html`<rh-icon set=${set} icon=${name}></rh-icon>`; }

export function empty(msg, action = nothing) {
  return html`<div class="empty"><rh-icon set="ui" icon="information" size="lg"></rh-icon><p>${msg}</p>${action}</div>`;
}

export function profileKeyTag(k) {
  if (k === 'margo.org/deployment/helm') return html`<rh-tag color="purple" compact title=${k}>Helm</rh-tag>`;
  if (k === 'margo.org/deployment/compose') return html`<rh-tag color="cyan" compact title=${k}>Compose</rh-tag>`;
  return html`<rh-tag compact>${k}</rh-tag>`;
}

export function go(hash) { location.hash = hash; }

export function pageHeader(title, lead, actions = nothing, crumbs = null) {
  return html`${crumbs ? html`<nav class="breadcrumb" aria-label="breadcrumb">${crumbs.map((c, i) => i < crumbs.length - 1 ? html`<a href=${c[1]}>${c[0]}</a><span class="sep">›</span>` : html`<span>${c[0]}</span>`)}</nav>` : nothing}
    <div class="page-header"><div class="grow"><h1>${title}</h1>${lead ? html`<p class="lead">${lead}</p>` : nothing}</div>
    ${actions !== nothing ? html`<div class="row">${actions}</div>` : nothing}</div>`;
}

// "What does the Margo specification say?" callout
export function specNote(body, refs = [], title = tr('Margo 仕様ではこう決まっています', 'Margo specification')) {
  return html`<aside class="spec-note"><div class="spec-note-h"><rh-icon set="ui" icon="book-closed"></rh-icon><b>${title}</b>
    ${refs.map(r => specRef(r))}</div><div class="spec-note-b">${body}</div></aside>`;
}
export function specRef(r) { return html`<span class="spec-ref" title=${tr('Margo 仕様の該当箇所', 'Section of the Margo specification')}>📘 ${r}</span>`; }

// Segmented control (e.g. Form ⇄ YAML)
export function seg(options, value, onChange, label = '') {
  return html`<div class="seg" role="radiogroup" aria-label=${label}>${options.map(([v, l, ic]) => html`
    <button type="button" role="radio" aria-checked=${v === value} class=${v === value ? 'on' : ''} @click=${() => v !== value && onChange(v)}>
      ${ic ? html`<rh-icon set="ui" icon=${ic}></rh-icon>` : nothing}${l}</button>`)}</div>`;
}

// ---------- code / YAML / JSON viewers ----------
function esc(s) { return String(s).replace(/[&<>]/g, c => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;' }[c])); }
function hlYAML(src) {
  return src.split('\n').map(line => {
    const m = line.match(/^(\s*)(- )?([^\s:#][^:#]*?)(:)(\s|$)(.*)$/);
    if (line.trim().startsWith('#')) return `<span class="c">${esc(line)}</span>`;
    if (m) return `${esc(m[1])}${m[2] ? '<span class="p">- </span>' : ''}<span class="k">${esc(m[3])}</span>${m[4]}${m[5]}${hlScalar(m[6])}`;
    const li = line.match(/^(\s*)- (.*)$/);
    if (li) return `${esc(li[1])}<span class="p">- </span>${hlScalar(li[2])}`;
    return esc(line);
  }).join('\n');
}
function hlScalar(v) {
  if (!v) return '';
  const [val, ...rest] = v.split(' #');
  const cm = rest.length ? `<span class="c"> #${esc(rest.join(' #'))}</span>` : '';
  if (/^(true|false|null|~)$/.test(val.trim())) return `<span class="b">${esc(val)}</span>${cm}`;
  if (/^-?\d+(\.\d+)?$/.test(val.trim())) return `<span class="n">${esc(val)}</span>${cm}`;
  if (/^[|>]/.test(val.trim())) return `<span class="p">${esc(val)}</span>${cm}`;
  return `<span class="s">${esc(val)}</span>${cm}`;
}
function hlJSON(src) {
  return esc(src).replace(/("(?:\\.|[^"\\])*")(\s*:)?|\b(true|false|null)\b|(-?\d+(?:\.\d+)?(?:e[+-]?\d+)?)/gi,
    (m, s, colon, b, n) => s ? (colon ? `<span class="k">${s}</span>${colon}` : `<span class="s">${s}</span>`) : b ? `<span class="b">${b}</span>` : `<span class="n">${n}</span>`);
}

export function code(text, lang = '', opts = {}) {
  const src = text == null ? '' : String(text);
  const hl = lang === 'yaml' ? hlYAML(src) : lang === 'json' ? hlJSON(src) : esc(src);
  const lines = src.split('\n').length;
  return html`<div class="codebox ${opts.dark ? 'dark' : ''}">
    <div class="codebar"><span class="lang">${opts.title || lang.toUpperCase() || 'TEXT'}</span>${opts.meta ? html`<span class="meta">${opts.meta}</span>` : nothing}
      <button class="copy" type="button" @click=${e => { navigator.clipboard?.writeText(src); e.target.textContent = tr('コピーしました', 'Copied'); setTimeout(() => { e.target.textContent = tr('コピー', 'Copy'); }, 1500); }}>${tr('コピー', 'Copy')}</button></div>
    <pre class="code"><code class="gutter" aria-hidden="true">${Array.from({ length: lines }, (_, i) => i + 1).join('\n')}</code><code class="src">${unsafeHTML(hl)}</code></pre></div>`;
}
export function json(v, opts) { return code(JSON.stringify(v, null, 2), 'json', opts); }

// Editable code area with line numbers
export function editor(value, onInput, { rows = 24, invalid = false, label = 'YAML' } = {}) {
  const lines = Math.max(rows, (value || '').split('\n').length + 1);
  return html`<div class="editor ${invalid ? 'invalid' : ''}">
    <pre class="gutter" aria-hidden="true">${Array.from({ length: lines }, (_, i) => i + 1).join('\n')}</pre>
    <textarea spellcheck="false" aria-label=${label} rows=${lines} .value=${value || ''}
      @input=${e => onInput(e.target.value)}
      @keydown=${e => { if (e.key === 'Tab') { e.preventDefault(); const t = e.target, s = t.selectionStart; t.setRangeText('  ', s, t.selectionEnd, 'end'); onInput(t.value); } }}></textarea></div>`;
}

// Tiny YAML emitter (for templates rendered in the browser)
export function toYAML(v, ind = 0) {
  const pad = ' '.repeat(ind);
  const scalar = x => {
    if (x === null || x === undefined) return 'null';
    if (typeof x === 'number' || typeof x === 'boolean') return String(x);
    const s = String(x);
    return /^[\w./@<>*-][\w ./@<>*:-]*$/.test(s) && !/^(true|false|null|yes|no|\d+(\.\d+)?)$/i.test(s) && !s.includes(': ') ? s : JSON.stringify(s);
  };
  if (Array.isArray(v)) {
    if (!v.length) return ' []';
    return v.map(x => (x && typeof x === 'object' && !Array.isArray(x))
      ? '\n' + pad + '- ' + toYAML(x, ind + 2).replace(/^\n\s*/, '')
      : '\n' + pad + '- ' + scalar(x)).join('');
  }
  if (v && typeof v === 'object') {
    const ks = Object.keys(v).filter(k => v[k] !== undefined);
    if (!ks.length) return ' {}';
    return ks.map(k => {
      const x = v[k];
      if (x && typeof x === 'object') return '\n' + pad + k + ':' + toYAML(x, ind + 2);
      return '\n' + pad + k + ': ' + scalar(x);
    }).join('');
  }
  return ' ' + scalar(v);
}

// ---------- charts ----------
export function donut(parts, size = 120, center = '') {
  const total = parts.reduce((a, p) => a + p.value, 0);
  const r = 46, c = 2 * Math.PI * r;
  let off = 0;
  return html`<svg class="donut" width=${size} height=${size} viewBox="0 0 120 120" role="img">
    ${svg`<circle cx="60" cy="60" r=${r} fill="none" stroke="#e0e0e0" stroke-width="16"></circle>`}
    ${total ? parts.filter(p => p.value).map(p => { const len = (p.value / total) * c; const s = svg`<circle cx="60" cy="60" r=${r} fill="none" stroke=${p.color} stroke-width="16"
      stroke-dasharray=${`${len} ${c - len}`} stroke-dashoffset=${-off} transform="rotate(-90 60 60)"><title>${p.label}: ${p.value}</title></circle>`; off += len; return s; }) : nothing}
    ${svg`<text x="60" y="58" text-anchor="middle" font-size="26" font-weight="500" fill="#151515">${total}</text>
    <text x="60" y="78" text-anchor="middle" font-size="11" fill="#4d4d4d">${center}</text>`}</svg>`;
}
export const stateColors = { installed: '#3d7317', installing: '#0066cc', pending: '#a3a3a3', failed: '#b1380b', removing: '#dca614', removed: '#707070' };

export function spark(points, color = '#0066cc', unit = '') {
  if (!points.length) return html`<p class="small muted">${tr('データなし', 'no data')}</p>`;
  const ys = points.map(p => p[1]), xs = points.map(p => p[0]);
  const minY = Math.min(...ys), maxY = Math.max(...ys), minX = Math.min(...xs), maxX = Math.max(...xs);
  const sx = x => ((x - minX) / ((maxX - minX) || 1)) * 296 + 2, sy = y => 70 - ((y - minY) / ((maxY - minY) || 1)) * 60;
  const d = points.map((p, i) => `${i ? 'L' : 'M'}${sx(p[0]).toFixed(1)},${sy(p[1]).toFixed(1)}`).join(' ');
  const area = d + ` L${sx(maxX).toFixed(1)},76 L${sx(minX).toFixed(1)},76 Z`;
  return html`<svg class="spark" viewBox="0 0 300 78" preserveAspectRatio="none">${svg`<path d=${area} fill=${color} opacity=".12"></path><path d=${d} fill="none" stroke=${color} stroke-width="2"></path>`}</svg>
    <div class="tiny muted">${tr('最小', 'min')} ${fmtNum(minY)}${unit} · ${tr('最大', 'max')} ${fmtNum(maxY)}${unit} · ${tr('最新', 'last')} <b>${fmtNum(ys[ys.length - 1])}${unit}</b></div>`;
}
export const fmtNum = n => Math.abs(n) >= 100 ? n.toFixed(0) : Math.abs(n) >= 1 ? n.toFixed(2) : n.toFixed(3);

// ---------- placement ----------
const opJa = { In: 'のいずれか', NotIn: 'のいずれでもない', Exists: 'が存在する', DoesNotExist: 'が存在しない', Gt: 'より大きい', Lt: 'より小さい',
  ContainsAll: 'をすべて含む', ContainsAny: 'のいずれかを含む' };
export function exprText(me) {
  let s = `${me.key}${me.property || ''} ${me.operator}`;
  if (me.values) s += ' ' + JSON.stringify(me.values);
  if (me.itemSelector) s += ' { ' + me.itemSelector.matchExpressions.map(i => `${i.property} ${i.operator} ${JSON.stringify(i.values || [])}`).join(me.operator === 'ContainsAll' ? ' AND ' : ' OR ') + ' }';
  return s;
}
export function placementView(pcs) {
  if (!pcs || !pcs.length) return html`<p class="muted small">${tr('動かせるデバイスの条件はありません。デバイスが Compose / Helm に対応していればデプロイできます。', 'No placement constraints — only the deployment technology key is matched.')}</p>`;
  return html`<div class="rulesets">${pcs.map((pc, i) => html`
    ${i > 0 ? html`<div class="or">OR</div>` : nothing}
    <div class="ruleset"><div class="tiny muted">${tr('条件セット', 'Rule set')} ${i + 1} — ${tr('すべて満たす必要があります（AND）', 'all must hold (AND)')}</div>
      ${pc.matchExpressions.map(me => html`<div class="expr" title=${tr(opJa[me.operator] || me.operator, me.operator)}>${exprText(me)}</div>`)}
    </div>`)}</div>`;
}

export function modeTag(m) {
  return m === 'enrolled'
    ? html`<rh-tag color="green" compact variant="outline" title=${tr('デバイスが自分で鍵を作り、証明書を申請', 'device-generated key, certificate signing request')}>enrolled</rh-tag>`
    : html`<rh-tag color="orange" compact variant="outline" title=${tr('管理サーバーが鍵と証明書を作って届ける', 'key and certificate generated by the management server')}>installed</rh-tag>`;
}

export function osBadge(si, role) {
  if (role === 'virtual') return html`<div class="os-badge virtual" title="virtual">API</div>`;
  const n = `${si?.distroName || si?.operatingSystem || ''}`.toLowerCase();
  if (n.includes('fedora')) return html`<div class="os-badge fedora" title=${si.distroName}>FED</div>`;
  if (n.includes('centos')) return html`<div class="os-badge centos" title=${si.distroName}>CS9</div>`;
  return html`<div class="os-badge unknown">OS</div>`;
}

// Placement-evaluation messages come from the WFM in English; show them in plain Japanese.
const REASON_JA = [
  [/^placement constraints satisfied$/, () => 'すべての条件を満たしています'],
  [/^no placement constraint rule set is satisfied$/, () => '条件を満たす条件セットがありません'],
  [/^workload target does not report deployment technology "(.+)"$/, m => `このデバイスは ${m[1]} に対応していません`],
  [/^characteristic absent$/, () => 'その項目が報告されていません'],
  [/^characteristic present$/, () => 'その項目が報告されています'],
  [/^property present$/, () => '値が報告されています'],
  [/^property absent$/, () => '値が報告されていません'],
  [/^property (.+) not found$/, m => `${m[1]} が報告されていません`],
  [/^element \[(\d+)\] satisfies item selector$/, m => `${Number(m[1]) + 1} 番目の要素が条件に合います`],
  [/^no array element satisfies item selector$/, () => '条件に合う要素がありません'],
  [/^array contains (.+)$/, m => `${m[1]} を含んでいます`],
  [/^array contains none of the values$/, () => '指定した値をどれも含んでいません'],
  [/^(.+) is not in (.+)$/, m => `${m[1]} は ${m[2]} に含まれません`],
  [/^(.+) is in (.+)$/, m => `${m[1]} は ${m[2]} に含まれます`],
  [/^value is not numeric$/, () => '値が数値ではありません'],
  [/^(\S+) (GtEq|Gt|LtEq|Lt) (\S+)$/, m => `${m[1]} ${{ GtEq: '≧', Gt: '>', LtEq: '≦', Lt: '<' }[m[2]]} ${m[3]}`],
];
export function reasonText(s) {
  if (!s || locale() !== 'ja-JP') return s;
  for (const [re, f] of REASON_JA) { const m = s.match(re); if (m) return f(m); }
  return s;
}
