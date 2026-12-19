// Screenshots for the user manual (docs/images/screens/<lang>/<id>.png).
//
// Each shot opens a screen of the running UI, optionally operates it, draws
// numbered red callouts on the parts the manual explains, and saves the
// picture in Japanese and in English. Elements are found by their Japanese
// label; the English label is looked up from the tr('日本語', 'English') calls
// in ui/src, so one definition serves both languages.
//
// Nothing here changes the demo for good: dialogs are cancelled and forms
// are left unsaved. The exceptions are harmless reads the UI itself makes
// (the API playground's first request creates its virtual client, the
// conformance checks run once).
//
// A shot with mode: 'flightctl' (or 'standalone') shows a screen that exists
// only in that deployment mode. It is taken when the demo runs in that mode
// and skipped otherwise, so a full run in standalone mode leaves the
// flightctl pictures as they are (switch the mode, then ONLY=<id> to retake).
//
// Run with tools/manual-screenshots/run.sh (ONLY=id1,id2 to take some).
import { chromium } from 'playwright';
import { mkdirSync, readFileSync, readdirSync, statSync } from 'node:fs';
import { join } from 'node:path';

const URL = process.env.URL || 'http://localhost:8800';
const OUT = process.env.OUT || '/out';
const SRC = process.env.UI_SRC || '/ui-src';
const ONLY = (process.env.ONLY || '').split(',').filter(Boolean);
const LANGS = (process.env.LANGS || 'ja,en').split(',');
const W = 1440;
const NAV = 264;

// ---- ja → en from the UI sources ----
const EN = new Map();
(function scan(dir) {
  for (const f of readdirSync(dir)) {
    const p = join(dir, f);
    if (statSync(p).isDirectory()) { scan(p); continue; }
    if (!f.endsWith('.js')) continue;
    const s = readFileSync(p, 'utf8');
    for (const m of s.matchAll(/tr\('((?:[^'\\]|\\.)*)',\s*'((?:[^'\\]|\\.)*)'\)/g)) {
      const ja = m[1].replace(/\\'/g, "'"), en = m[2].replace(/\\'/g, "'");
      if (!EN.has(ja)) EN.set(ja, en);
    }
  }
})(SRC);

// ---- helpers given to each shot ----
function helpers(p, lang) {
  const t = ja => (lang === 'en' ? (EN.get(ja) ?? ja) : ja);
  // A mark or target: 'css', or { text, in, nth, up } (text is Japanese).
  const find = async spec => {
    if (typeof spec === 'string') { const l = p.locator(spec).first(); await l.waitFor({ timeout: 10000 }); return l; }
    const scope = spec.in ? p.locator(spec.in).first() : p;
    let l = scope.getByText(spec.raw ? spec.text : t(spec.text), { exact: !spec.partial }).nth(spec.nth || 0);
    await l.waitFor({ timeout: 10000 });
    if (spec.up) l = l.locator(`xpath=ancestor-or-self::*[self::${spec.up}][1]`);
    return l;
  };
  const click = async spec => { await (await find(spec)).click(); await p.waitForTimeout(spec.wait ?? 900); };
  return { p, lang, t, find, click };
}

// ---- the shots ----
// route, prepare (operate the screen), marks (numbered callouts),
// clip: 'full' (whole window), 'main' (right of the menu) or a mark-like spec,
// height: window height for this shot.
const SHOTS = [
  // ui-overview
  { id: 'home', route: '#/', clip: 'full', marks: ['.sidenav', '.content .journey', 'header .reset-btn[aria-pressed]', 'header button.reset-btn:not([aria-pressed])', '.lang-switch'] },
  { id: 'manual-split', route: '#/fleet', clip: 'full',
    prepare: async h => { await h.click('header .reset-btn[aria-pressed]'); await h.p.waitForTimeout(1500); },
    marks: ['.manual-split', { text: '目次', in: '.manual-bar' }, { text: 'この画面', in: '.manual-bar' }, '.manual-btn.icon'] },
  { id: 'tour', route: '#/tour', height: 1100, clip: { el: '.content', maxH: 1000 },
    marks: ['.content > .panel', '.tour-item input', '.tour-item a.cta-btn', '.tour-item .tour-manual'] },
  { id: 'monitor', route: '#/monitor', height: 1000, clip: { el: '.content', maxH: 860 },
    prepare: async h => { await h.p.locator('details.event summary').first().click(); await h.p.waitForTimeout(600); },
    marks: ['.content .panel.flat .row', '.content .panel.flat select', { text: '一時停止', up: 'rh-button' }, 'details.event[open]'] },
  { id: 'reset', route: '#/', clip: { el: 'dialog.reset-modal', pad: 24 },
    prepare: async h => { await h.click('header button.reset-btn:not([aria-pressed])'); },
    after: async h => { await h.click({ text: 'キャンセル', in: 'dialog.reset-modal' }); },
    marks: [{ text: '仕様ツアーのチェックも消す', partial: true, in: 'dialog.reset-modal', up: 'label' }, { text: 'アプリカタログも空にする（レジストリからの登録から始めたい場合）', partial: true, in: 'dialog.reset-modal', up: 'label' }, { text: 'やり直す', in: 'dialog.reset-modal' }, { text: 'キャンセル', in: 'dialog.reset-modal' }] },

  // managing-catalog
  { id: 'registry', route: '#/registry', height: 1500, clip: { el: '.content', maxH: 1300 },
    marks: [{ text: 'リポジトリを管理サーバーに登録', up: 'div' }, '#pubform', '.content table.simple tbody tr'] },
  { id: 'catalog', route: '#/catalog', clip: 'main', marks: [{ text: 'レジストリから追加', up: 'rh-button' }, '.content .chips', '.content .app-card, .content .card'] },
  { id: 'catalog-detail', route: '#/catalog/margo/apps/line-monitor', clip: 'main',
    marks: ['.content select', { text: 'このバージョンをデプロイ', up: 'rh-button' }, '.content rh-tabs', '.content rh-tab-panel .panel >> nth=1'] },
  { id: 'catalog-description', route: '#/catalog/margo/apps/line-monitor', height: 1100, clip: { el: '.content', maxH: 980 },
    prepare: async h => { await h.click({ text: 'Application Description', raw: true }); },
    marks: ['.content rh-tab-panel:not([hidden]) .seg', '.content rh-tab-panel:not([hidden]) .panel'] },

  // deploying-applications
  { id: 'deploy-profile', route: '#/deploy/margo/apps/hello-world@1.1.0', clip: 'main',
    marks: ['.content .seg', 'rh-progress-stepper, .content .stepper', '.content .target', { text: '次へ' }, '.content .grid > :nth-child(2)'] },
  { id: 'deploy-target', route: '#/deploy/margo/apps/vision-inspector@1.0.0', height: 1300, clip: { el: '.content', maxH: 1180 },
    prepare: async h => { await h.click({ text: '次へ' }); },
    marks: ['.content .rulesets', '.content .target.ineligible', '.content .target.ineligible .expr.ng'] },
  { id: 'deploy-settings', route: '#/deploy/margo/apps/hello-world@1.1.0', height: 1400, clip: { el: '.content', maxH: 1250 },
    prepare: async h => {
      await h.click({ text: '次へ' });
      await h.p.locator('.content .target', { hasText: 'edge-03' }).first().click(); await h.p.waitForTimeout(600);
      await h.click({ text: '次へ', wait: 2500 });
    },
    marks: ['.content fieldset', '.content fieldset >> nth=1', '.content .grid > :nth-child(2)'] },
  { id: 'deploy-yaml', route: '#/deploy/margo/apps/hello-world@1.1.0', height: 1100, clip: { el: '.content', maxH: 980 },
    prepare: async h => { await h.click({ text: 'YAML で入力' }); },
    marks: ['.content .seg', '.content .editor, .content textarea'] },
  { id: 'deployments', route: '#/deployments', clip: 'main',
    marks: [{ text: 'カタログからデプロイ', up: 'rh-button' }, '.content .chips', '.content .dep-card, .content a.card, .content .card'] },
  { id: 'deployment-detail', route: '#/deployments', height: 1200, clip: { el: '.content', maxH: 1080 },
    prepare: async h => { await h.p.locator('.content .dep-card, .content a.card, .content .card').first().click(); await h.p.waitForTimeout(2000); },
    marks: [{ text: 'デバイスで動作を確かめる', up: 'rh-button' }, { text: '設定変更 / アップグレード', up: 'rh-button' }, { text: '削除', up: 'rh-button' }, '.content .lifecycle, .content .steps'] },

  // managing-devices
  { id: 'devices', route: '#/devices', clip: 'main', marks: [{ text: 'デバイスを登録', up: 'rh-button' }, '.content table.simple tbody tr, .content .card'] },
  { id: 'device-detail', route: '#/devices/edge-01', clip: 'main',
    marks: [{ text: 'ターミナルを開く', up: 'rh-button' }, { text: '通信を停止（retire）', up: 'rh-button' }, { text: '証明書を更新', up: 'rh-button' }, { text: '廃止', up: 'rh-button' }, { text: '編集' }, '.content rh-tabs'] },
  { id: 'device-polling', route: '#/devices/edge-01', height: 1200, clip: { el: '.content', maxH: 1080 },
    prepare: async h => { await h.click({ text: '確認の間隔と停止時間' }); },
    marks: ['.content rh-tab-panel:not([hidden]) input[type=number]', { text: '時間帯を追加', up: 'rh-button' }, { text: '今から 5 分間の停止を追加', up: 'rh-button' }, { text: '保存', in: '.content rh-tab-panel:not([hidden])', up: 'rh-button' }] },
  { id: 'device-children', route: '#/devices/gw-01', height: 1300, clip: { el: '.content', maxH: 1180 },
    prepare: async h => { await h.click({ text: '配下の機器' }); },
    marks: ['.content rh-tab-panel:not([hidden]) table.simple, .content rh-tab-panel:not([hidden]) .grid'] },

  // managing-fleets
  { id: 'fleet', route: '#/fleet', height: 1500, clip: { el: '.content', maxH: 1420 },
    marks: [{ text: 'ポリシーを作成', up: 'rh-button' }, '.content .grid.cols-4', '.content table.simple', { text: 'この時間帯にする', up: 'rh-button' }, { text: '読み込む', up: 'rh-button' }] },
  { id: 'fleet-policy', route: '#/fleet', height: 1700, clip: { el: '.content', maxH: 1600 },
    prepare: async h => { await h.click({ text: 'ポリシーを作成', up: 'rh-button' }); },
    after: async h => { await h.click({ text: 'キャンセル' }); },
    marks: [{ text: 'アプリ', in: '.content .panel:has(label.field select)', up: 'label' }, { text: '対象の拠点（site）', in: '.content .panel:has(label.field select)', up: 'label' }, { text: '対象のライン（line）', in: '.content .panel:has(label.field select)', up: 'label' }, { text: '保存して展開', up: 'rh-button' }] },

  // zero-touch-onboarding
  { id: 'onboarding', route: '#/onboarding', height: 1600, clip: { el: '.content', maxH: 1500 },
    marks: [{ text: 'コンテナデバイスを追加（ログインできるデバイス）', up: 'div' }, '.content .grid.cols-2 > :nth-child(1) rh-switch', { text: 'メーカーの CA を追加' }, '.content .grid.cols-2 > :nth-child(2) rh-button', '.content table.simple'] },

  // terminal
  { id: 'terminal', route: '#/terminal', clip: 'main', marks: ['.content a.term-pick'] },
  { id: 'terminal-session', route: '#/terminal/edge-01', clip: 'main',
    prepare: async h => { await h.p.waitForTimeout(5000); },
    marks: ['.content .xterm', '.content .seg', { text: '再接続', up: 'rh-button' }, '.content .term-layout > :nth-child(2)'] },

  // managing-identity
  { id: 'identity', route: '#/identity', height: 1200, clip: { el: '.content', maxH: 1080 },
    marks: ['.content rh-tabs', { text: '管理サーバーの証明書', up: 'div' }, { text: '受け入れリスト（通信を許可するクライアント）', up: 'div' }] },
  { id: 'identity-rotation', route: '#/identity', height: 1300, clip: { el: '.content', maxH: 1180 },
    prepare: async h => { await h.click({ text: 'ルート CA の切り替え' }); },
    marks: ['.content rh-tab-panel:not([hidden]) .steps-v', { text: '切り替えを開始', up: 'rh-button' }] },
  { id: 'identity-enrollment', route: '#/identity', height: 1300, clip: { el: '.content', maxH: 1180 },
    prepare: async h => { await h.click({ text: '証明書の受け取り方' }); },
    marks: [{ text: '新しいデバイスの受け取り方（既定）', partial: true, up: 'label' }, '.content rh-tab-panel:not([hidden]) textarea', { text: '署名する', up: 'rh-button' }] },

  // api-playground
  { id: 'playground', route: '#/playground', height: 1400, clip: { el: '.content', maxH: 1000 },
    marks: ['.content .pg > :first-child', '.content .reqline', '.content .pg select:not(.reqline select)', { text: 'ヘッダーを追加', partial: true }] },
  { id: 'playground-response', route: '#/playground', height: 1700, clip: { el: '.content .pg > :nth-child(2)', maxH: 1300 },
    prepare: async h => { await h.click({ text: '送信', up: 'rh-button', wait: 2500 }); },
    marks: ['.content .status-big', '.content .hdr-table', '.content .pg > :nth-child(2) .code, .content .pg > :nth-child(2) pre'] },

  // observability, conformance, settings, mode
  { id: 'observability', route: '#/observability', height: 1300, clip: { el: '.content', maxH: 1180 },
    marks: [{ text: '中央への送信設定', up: 'div' }, '.content rh-switch, .content input[type=checkbox]'] },
  { id: 'conformance', route: '#/conformance', height: 1200, clip: { el: '.content', maxH: 1050 },
    prepare: async h => { await h.click({ text: 'テストを実行', up: 'rh-button', wait: 500 }); await h.p.getByText(h.t('項目に合格しました'), { exact: false }).first().waitFor({ timeout: 60000 }); await h.p.locator('.content details.event summary').first().click(); await h.p.waitForTimeout(600); },
    marks: [{ text: 'テストを実行', up: 'rh-button' }, '.content .progressbar', '.content details.event[open]'] },
  { id: 'settings', route: '#/settings', height: 1300, clip: { el: '.content', maxH: 1180 },
    marks: [{ text: 'メンテナンスモード（503 を返す）', partial: true, up: 'div' }, { text: 'アクセス回数の制限（429 を返す）', partial: true, up: 'div' }] },
  { id: 'mode', route: '#/mode', height: 1300, clip: { el: '.content', maxH: 1180 },
    marks: [{ text: 'このモードに切り替える', up: 'rh-button' }] },

  // flightctl mode only (installing-flightctl-mode, deploying-applications)
  // needs an enrollment request that is not approved yet (right after the switch, or after a device is re-enrolled)
  { id: 'flightctl-enrollment', mode: 'flightctl', route: '#/devices', height: 1000, clip: { el: '.content .panel:has(table.simple)', pad: 28 },
    marks: ['.content .panel table.simple tbody tr', '.content .panel table.simple tbody tr input[type=text]', { text: '承認', up: 'rh-button' }, { text: '拒否', up: 'rh-button' }] },
  // needs a deployment that flightctl has applied (the first card of the list is opened)
  { id: 'flightctl-representation', mode: 'flightctl', route: '#/deployments', height: 1900, clip: { el: '.content', maxH: 1780 },
    prepare: async h => {
      await h.p.locator('.content .dep-card, .content a.card, .content .card').first().click(); await h.p.waitForTimeout(2000);
      await h.click({ text: '裏側の flightctl での表現' });
    },
    marks: [{ text: '状態の対応（flightctl → Margo）', up: 'div' }, '.content rh-tab-panel:not([hidden]) .panel:has(> dl.props)', '.content rh-tab-panel:not([hidden]) .grid.cols-2 > :nth-child(1)', '.content rh-tab-panel:not([hidden]) .grid.cols-2 > :nth-child(2)'] },
];

// ---- drawing ----
async function drawMarks(p, boxes) {
  await p.evaluate(boxes => {
    document.getElementById('shot-marks')?.remove();
    const layer = document.createElement('div');
    layer.id = 'shot-marks';
    layer.style.cssText = 'position:absolute;left:0;top:0;width:0;height:0;z-index:2147483647;pointer-events:none';
    boxes.forEach((b, i) => {
      if (!b) return;
      const r = document.createElement('div');
      r.style.cssText = `position:absolute;left:${b.x - 5}px;top:${b.y - 5}px;width:${b.w + 10}px;height:${b.h + 10}px;border:3px solid #ee0000;border-radius:8px;box-shadow:0 0 0 2px rgba(255,255,255,.85)`;
      const n = document.createElement('div');
      n.textContent = String(i + 1);
      const left = Math.max(2, b.x - 18), top = Math.max(2, b.y - 18);
      n.style.cssText = `position:absolute;left:${left}px;top:${top}px;width:28px;height:28px;border-radius:50%;background:#ee0000;color:#fff;font:700 16px/28px 'Red Hat Display',sans-serif;text-align:center;box-shadow:0 0 0 2px #fff,0 2px 6px rgba(0,0,0,.35)`;
      layer.append(r, n);
    });
    const host = document.querySelector('dialog[open]');
    if (host) { layer.style.position = 'fixed'; host.append(layer); } else document.body.append(layer);
  }, boxes);
}
const rectOf = l => l.evaluate(e => { const r = e.getBoundingClientRect(); return { x: r.left + scrollX, y: r.top + scrollY, w: r.width, h: r.height }; });

async function shoot(browser, s, lang) {
  const ctx = await browser.newContext({ viewport: { width: W, height: s.height || 900 }, locale: lang === 'en' ? 'en-US' : 'ja-JP' });
  const p = await ctx.newPage();
  await p.addInitScript(l => { localStorage.setItem('margo.lang', l); localStorage.setItem('margo.manual', '{}'); }, lang);
  await p.goto(`${URL}/${s.route}`);
  await p.waitForLoadState('networkidle').catch(() => {});
  await p.evaluate(() => document.fonts.ready);
  await p.waitForTimeout(1500);
  const h = helpers(p, lang);
  if (s.prepare) await s.prepare(h);
  await p.evaluate(() => window.scrollTo(0, 0));
  await p.addStyleTag({ content: '.toast-host{display:none!important} *{caret-color:transparent!important}' });
  const boxes = [];
  for (const m of s.marks || []) {
    try {
      const spec = typeof m === 'string' && m.includes(' >> nth=') ? m : m;
      const l = await h.find(spec);
      boxes.push(await rectOf(l));
    } catch (e) {
      boxes.push(null);
      console.warn(`  ! ${s.id}/${lang}: mark ${boxes.length} not found (${JSON.stringify(m)})`);
    }
  }
  await drawMarks(p, boxes);
  let clip = { x: 0, y: 0, width: W, height: s.height || 900 };
  if (s.clip === 'main') clip = { x: NAV, y: 64, width: W - NAV, height: (s.height || 900) - 64 };
  else if (s.clip && s.clip.el) {
    const r = await rectOf(await h.find(s.clip.el));
    const pad = s.clip.pad ?? 16;
    const x0 = s.clip.el === '.content' ? NAV : Math.max(0, r.x - pad), y0 = s.clip.el === '.content' ? 64 : Math.max(0, r.y - pad);
    clip = { x: x0, y: y0, width: Math.min(W - x0, r.x + r.w + pad - x0), height: r.y + r.h + pad - y0 };
    if (s.clip.maxH) clip.height = Math.min(clip.height, s.clip.maxH);
  }
  mkdirSync(join(OUT, lang), { recursive: true });
  await p.screenshot({ path: join(OUT, lang, `${s.id}.png`), clip, fullPage: true });
  if (s.after) await s.after(h).catch(() => {});
  await ctx.close();
  const missing = boxes.filter(b => !b).length;
  console.log(`${s.id}/${lang}${missing ? ` (${missing} mark(s) missing)` : ''}`);
}

// the deployment mode the demo runs in (shots with a mode are taken only in it)
const MODE = await fetch(`${URL}/wfm/v1/info`).then(r => r.json()).then(i => i.mode).catch(() => '');
const browser = await chromium.launch();
for (const s of SHOTS) {
  if (ONLY.length && !ONLY.includes(s.id)) continue;
  if (s.mode && s.mode !== MODE) {
    console.log(`- ${s.id}: skipped (a ${s.mode}-mode screen; the demo runs in ${MODE || 'an unknown'} mode)`);
    continue;
  }
  for (const lang of LANGS) {
    try { await shoot(browser, s, lang); } catch (e) { console.error(`x ${s.id}/${lang}: ${e.message.split('\n')[0]}`); }
  }
}
await browser.close();
