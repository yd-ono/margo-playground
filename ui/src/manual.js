// Manual pane: the user documentation (docs/user, docs/developer) shown beside
// the page being operated. The pane sits on the right of the same screen; the
// divider on its left edge is dragged sideways to share the width between the
// page and the manual. The build copies the Markdown into /manual and writes
// /manual/index.json (path, ja/en title, group) for the table of contents.
import { html, render, nothing } from 'lit';
import { unsafeHTML } from 'lit/directives/unsafe-html.js';
import { Marked } from 'marked';
import DOMPurify from 'dompurify';
import { tr, lang } from './i18n.js';

const KEY = 'margo.manual';
const MIN_W = 320;
const MIN_PAGE = 560;
const saved = (() => { try { return JSON.parse(localStorage.getItem(KEY) || '{}'); } catch { return {}; } })();
const st = {
  open: !!saved.open, doc: saved.doc || '', anchor: '', width: saved.width || 560,
  view: 'doc', index: null, html: '', title: '', error: '', loadedKey: '', back: [],
};
const md = new Marked({ gfm: true });

const GROUPS = () => [
  ['user', tr('はじめに', 'Start')],
  ['user/using', tr('使う', 'Using')],
  ['user/installing', tr('構築する', 'Installing')],
  ['user/building', tr('アプリを作る', 'Building')],
  ['user/references', tr('リファレンス', 'References')],
  ['developer', tr('開発者向け', 'Developers')],
  ['developer/architecture', tr('開発者向け：設計', 'Developers: architecture')],
  ['developer/enhancements', tr('開発者向け：設計記録', 'Developers: enhancement proposals')],
];

// The manual page that explains each screen, used when the manual is opened
// from the masthead (not from the tour).
const PAGE_DOCS = [
  [/^#\/tour/, 'user/using/user-stories'],
  [/^#\/(catalog|registry)/, 'user/using/managing-catalog'],
  [/^#\/deploy/, 'user/using/deploying-applications'],
  [/^#\/devices/, 'user/using/managing-devices'],
  [/^#\/fleet/, 'user/using/managing-fleets'],
  [/^#\/onboarding/, 'user/using/zero-touch-onboarding'],
  [/^#\/terminal/, 'user/using/terminal'],
  [/^#\/observability/, 'user/using/observability'],
  [/^#\/identity/, 'user/using/managing-identity'],
  [/^#\/playground/, 'user/using/api-playground'],
  [/^#\/settings/, 'user/using/api-playground', ['再試行の挙動を試す', 'Trying retry behavior']],
  [/^#\/monitor/, 'user/using/ui-overview', ['通信モニター', 'Interface monitor']],
  [/^#\/conformance/, 'user/using/conformance-testing'],
  [/^#\/mode/, 'user/installing/switching-modes-and-uninstalling'],
];
function pageDoc() {
  const h = location.hash || '#/';
  for (const [re, doc, sec] of PAGE_DOCS) if (re.test(h)) return { doc, anchor: sec ? slug(tr(...sec)) : '' };
  return { doc: 'user/using/ui-overview', anchor: '' };
}

// Heading anchors as GitHub makes them, so the links inside the documents work.
export function slug(text) {
  return String(text).trim().toLowerCase().replace(/[^\p{L}\p{M}\p{N}\p{Pc}\- ]/gu, '').replace(/ /g, '-');
}

function persist() { localStorage.setItem(KEY, JSON.stringify({ open: st.open, doc: st.doc, width: st.width })); }
// the masthead shows whether the manual is open
const changed = () => window.dispatchEvent(new Event('margo-manual'));

function applyLayout() {
  document.body.classList.toggle('manual-open', st.open);
  document.documentElement.style.setProperty('--manual-w', `${clampWidth(st.width)}px`);
}
function clampWidth(w) {
  const nav = window.innerWidth > 1000 ? 264 : 0;
  const max = Math.max(MIN_W, window.innerWidth - nav - MIN_PAGE);
  return Math.round(Math.min(Math.max(w, MIN_W), max));
}

async function loadIndex() {
  if (st.index) return st.index;
  const r = await fetch('/manual/index.json');
  if (!r.ok) throw new Error(`index.json: HTTP ${r.status}`);
  st.index = await r.json();
  return st.index;
}
const entry = doc => st.index?.find(e => e.path === doc);

async function loadDoc() {
  const key = `${st.doc}|${lang}`;
  if (st.loadedKey === key) return;
  st.loadedKey = key; st.error = ''; st.html = '';
  draw();
  try {
    await loadIndex();
    const e = entry(st.doc);
    if (!e) throw new Error(tr(`マニュアルが見つかりません: ${st.doc}`, `Manual page not found: ${st.doc}`));
    const file = lang === 'en' && e.en ? `${st.doc}.en.md` : `${st.doc}.md`;
    const r = await fetch(`/manual/${file}`);
    if (!r.ok) throw new Error(`${file}: HTTP ${r.status}`);
    let text = await r.text();
    text = text.replace(/^\s*(\*\*日本語\*\*|\[日本語\]\([^)]*\))\s*\|.*\n/, ''); // the language switch line
    if (st.loadedKey !== key) return;
    st.title = (lang === 'en' && e.en) || e.ja;
    st.html = DOMPurify.sanitize(md.parse(text));
  } catch (err) {
    if (st.loadedKey !== key) return;
    st.error = err.message;
  }
  draw();
  requestAnimationFrame(() => { decorate(); scrollToAnchor(); });
}

// After the Markdown is in the pane: heading ids, Mermaid diagrams, links.
function decorate() {
  const body = document.querySelector('.manual-body .markdown');
  if (!body || body.dataset.done === st.loadedKey) return;
  body.dataset.done = st.loadedKey;
  const seen = new Map();
  for (const h of body.querySelectorAll('h1,h2,h3,h4,h5,h6')) {
    let id = slug(h.textContent);
    const n = seen.get(id) || 0;
    seen.set(id, n + 1);
    if (n) id = `${id}-${n}`;
    h.id = `m-${id}`;
  }
  const diagrams = [];
  for (const c of body.querySelectorAll('pre > code.language-mermaid')) {
    const d = document.createElement('div');
    d.className = 'mermaid';
    d.textContent = c.textContent;
    c.parentElement.replaceWith(d);
    diagrams.push(d);
  }
  for (const a of body.querySelectorAll('a[href]')) {
    const href = a.getAttribute('href');
    if (/^[a-z]+:/i.test(href)) { a.target = '_blank'; a.rel = 'noopener'; }
  }
  // screenshots: paths are relative to the document; a click opens the full size
  const imgs = [...body.querySelectorAll('img[src]')];
  for (const img of imgs) {
    const src = img.getAttribute('src');
    if (!/^([a-z]+:|\/)/i.test(src)) img.src = `/manual/${resolve(st.doc, src)}`;
    img.title = tr('押すと原寸で開きます', 'Click to open at full size');
  }
  // the images change the layout: scroll to the heading again once they are in
  if (imgs.length && st.anchor) Promise.all(imgs.map(i => i.decode().catch(() => {}))).then(scrollToAnchor);
  if (diagrams.length) renderMermaid(diagrams);
}

let mermaidReady = null;
function renderMermaid(nodes) {
  mermaidReady ||= new Promise((ok, fail) => {
    const s = document.createElement('script');
    s.src = '/vendor/mermaid.min.js';
    s.onload = () => { window.mermaid.initialize({ startOnLoad: false, securityLevel: 'strict', theme: 'neutral', fontFamily: 'Red Hat Display, Noto Sans JP, sans-serif' }); ok(window.mermaid); };
    s.onerror = () => { mermaidReady = null; fail(new Error('mermaid')); };
    document.head.appendChild(s);
  });
  // labels are measured when drawn: with a fallback font they come out too
  // short and overlap, so wait for the page fonts first
  Promise.all([mermaidReady, document.fonts.ready]).then(([m]) => m.run({ nodes })).then(scrollToAnchor).catch(() => { /* the diagram source stays visible */ });
}

function scrollToAnchor() {
  const pane = document.querySelector('.manual-body');
  if (!pane) return;
  const el = st.anchor && document.getElementById(`m-${st.anchor}`);
  if (el) {
    pane.scrollTop += el.getBoundingClientRect().top - pane.getBoundingClientRect().top - 12;
    el.classList.add('manual-hit');
    setTimeout(() => el.classList.remove('manual-hit'), 1600);
  } else if (!st.anchor) pane.scrollTop = 0;
}

// Resolve a link inside a document against that document's folder.
function resolve(base, href) {
  const parts = base.split('/').slice(0, -1);
  for (const p of href.split('/')) {
    if (p === '..') parts.pop();
    else if (p && p !== '.') parts.push(p);
  }
  return parts.join('/');
}

function onBodyClick(e) {
  if (e.target.tagName === 'IMG' && !e.target.closest('a')) { window.open(e.target.src, '_blank', 'noopener'); return; }
  const a = e.target.closest('a[href]');
  if (!a) return;
  const href = a.getAttribute('href');
  if (/^[a-z]+:/i.test(href)) return; // external: opens in a new tab
  e.preventDefault();
  if (href.startsWith('#/')) { location.hash = href; return; } // a screen of the demo
  const [path, frag = ''] = href.split('#');
  const anchor = frag ? slug(decodeURIComponent(frag)) : '';
  if (!path) { st.anchor = anchor; scrollToAnchor(); return; }
  const target = resolve(st.doc, decodeURIComponent(path));
  if (/\.md$/.test(target)) { go(target.replace(/(\.en)?\.md$/, ''), anchor, true); return; }
  window.open(`/manual/${target}`, '_blank', 'noopener');
}

function go(doc, anchor = '', remember = false) {
  if (remember && st.doc && st.doc !== doc) st.back.push(st.doc);
  const same = st.doc === doc && st.loadedKey === `${doc}|${lang}`;
  st.doc = doc; st.anchor = anchor; st.view = 'doc';
  persist();
  if (same) { draw(); requestAnimationFrame(scrollToAnchor); } else loadDoc();
}

/** Open the manual at a page and, optionally, a heading (text in the current language). */
export function openManual(doc, heading = '') {
  st.open = true;
  applyLayout(); changed();
  go(doc, heading ? slug(heading) : '', true);
}
export function toggleManual() {
  if (st.open) { closeManual(); return; }
  const p = pageDoc();
  st.open = true;
  applyLayout(); changed();
  go(p.doc, p.anchor, true);
}
export function closeManual() { st.open = false; persist(); applyLayout(); draw(); changed(); }
export const manualOpen = () => st.open;
/** Called after the UI language changes: show the same page in the new language. */
export function manualLanguageChanged() { st.anchor = ''; if (st.open) loadDoc(); else draw(); }

// ---- divider ----
function startDrag(e) {
  if (e.button !== 0) return;
  const bar = e.currentTarget;
  bar.setPointerCapture(e.pointerId);
  document.body.classList.add('manual-resizing');
  const move = ev => { st.width = clampWidth(window.innerWidth - ev.clientX); applyLayout(); };
  const up = () => {
    bar.removeEventListener('pointermove', move);
    bar.removeEventListener('pointerup', up);
    bar.removeEventListener('pointercancel', up);
    document.body.classList.remove('manual-resizing');
    persist(); draw();
  };
  bar.addEventListener('pointermove', move);
  bar.addEventListener('pointerup', up);
  bar.addEventListener('pointercancel', up);
}
function keyDrag(e) {
  const step = e.shiftKey ? 96 : 32;
  if (e.key === 'ArrowLeft') st.width = clampWidth(st.width + step);
  else if (e.key === 'ArrowRight') st.width = clampWidth(st.width - step);
  else return;
  e.preventDefault();
  applyLayout(); persist(); draw();
}

// ---- view ----
function tocView() {
  if (!st.index) return html`<div class="small muted">${tr('読み込み中', 'Loading')}…</div>`;
  return GROUPS().map(([g, label]) => {
    const items = st.index.filter(e => e.group === g);
    if (!items.length) return nothing;
    return html`<div class="manual-toc-group">${label}</div>
      ${items.map(e => html`<button class="manual-toc-item ${e.path === st.doc ? 'on' : ''}" @click=${() => go(e.path, '', true)}>${(lang === 'en' && e.en) || e.ja}</button>`)}`;
  });
}

function view() {
  if (!st.open) return nothing;
  const w = clampWidth(st.width);
  return html`<aside class="manual" aria-label=${tr('マニュアル', 'Manual')}>
    <div class="manual-split" role="separator" tabindex="0" aria-orientation="vertical"
      aria-label=${tr('マニュアルの幅（左右に動かして調整）', 'Manual width (drag sideways to adjust)')}
      aria-valuemin=${MIN_W} aria-valuemax=${clampWidth(99999)} aria-valuenow=${w}
      title=${tr('左右にドラッグして幅を調整', 'Drag sideways to resize')}
      @pointerdown=${startDrag} @keydown=${keyDrag} @dblclick=${() => { st.width = 560; applyLayout(); persist(); draw(); }}><span></span></div>
    <div class="manual-bar">
      <rh-icon set="ui" icon="book-closed"></rh-icon><b>${tr('マニュアル', 'Manual')}</b>
      <span class="spacer"></span>
      ${st.back.length && st.view === 'doc' ? html`<button class="manual-btn" @click=${() => go(st.back.pop())} title=${tr('前のページへ戻る', 'Back')}>← ${tr('戻る', 'Back')}</button>` : nothing}
      <button class="manual-btn ${st.view === 'toc' ? 'on' : ''}" aria-pressed=${st.view === 'toc'} @click=${async () => { st.view = st.view === 'toc' ? 'doc' : 'toc'; draw(); if (!st.index) { try { await loadIndex(); } catch (e) { st.error = e.message; } draw(); } }}>${tr('目次', 'Contents')}</button>
      <button class="manual-btn" @click=${() => { const p = pageDoc(); go(p.doc, p.anchor, true); }} title=${tr('いま開いている画面の説明を表示', 'Show the manual for the current screen')}>${tr('この画面', 'This screen')}</button>
      <button class="manual-btn icon" @click=${closeManual} aria-label=${tr('マニュアルを閉じる', 'Close the manual')} title=${tr('閉じる', 'Close')}>✕</button>
    </div>
    ${st.view === 'toc'
      ? html`<div class="manual-body toc">${tocView()}</div>`
      : html`<div class="manual-body" @click=${onBodyClick}>
          ${st.error ? html`<rh-alert state="danger"><h3 slot="header">${tr('マニュアルを読み込めませんでした', 'Could not load the manual')}</h3><p>${st.error}</p></rh-alert>`
            : st.html ? html`<div class="markdown manual-doc">${unsafeHTML(st.html)}</div>`
            : html`<div class="empty"><rh-spinner>${tr('読み込み中', 'Loading')}</rh-spinner></div>`}
        </div>`}
  </aside>`;
}

let root;
export function draw() {
  root ||= document.getElementById('manual');
  if (!root) return;
  render(view(), root);
  if (st.open && st.view === 'doc') requestAnimationFrame(decorate);
}

// restore the pane after a reload
window.addEventListener('resize', () => { if (st.open) applyLayout(); });
applyLayout();
if (st.open) { st.doc ||= pageDoc().doc; loadDoc(); }
