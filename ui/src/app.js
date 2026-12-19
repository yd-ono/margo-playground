// Margo Playground — single page application.
import '@rhds/elements/rh-alert/rh-alert.js';
import '@rhds/elements/rh-badge/rh-badge.js';
import '@rhds/elements/rh-button/rh-button.js';
import '@rhds/elements/rh-card/rh-card.js';
import '@rhds/elements/rh-icon/rh-icon.js';
import '@rhds/elements/rh-progress-stepper/rh-progress-stepper.js';
import '@rhds/elements/rh-spinner/rh-spinner.js';
import '@rhds/elements/rh-switch/rh-switch.js';
import '@rhds/elements/rh-tabs/rh-tabs.js';
import '@rhds/elements/rh-tag/rh-tag.js';
import '@rhds/elements/rh-tooltip/rh-tooltip.js';
import '@rhds/elements/rh-skip-link/rh-skip-link.js';
import { RhIcon } from '@rhds/elements/rh-icon/rh-icon.js';
import { html, render, nothing } from 'lit';
import { api, state, seg, env } from './lib.js';
import { tr, lang, setLang } from './i18n.js';

import * as overview from './pages/overview.js';
import * as tour from './pages/tour.js';
import * as catalog from './pages/catalog.js';
import * as deployments from './pages/deployments.js';
import * as devices from './pages/devices.js';
import * as system from './pages/system.js';
import * as identity from './pages/identity.js';
import * as playground from './pages/playground.js';
import * as terminal from './pages/terminal.js';
import * as fleet from './pages/fleet.js';
import { openReset } from './pages/reset.js';
import { toggleManual, manualOpen, manualLanguageChanged, draw as drawManual } from './manual.js';

// RHDS icons are served as standalone modules
RhIcon.resolve = (set, icon) => import(/* @vite-ignore */ `/icons/${set}/${icon}.js`).then(m => m.default.cloneNode(true));

const routes = [
  { re: /^#\/?$/, page: overview.page },
  { re: /^#\/tour$/, page: tour.page },
  { re: /^#\/catalog$/, page: catalog.listPage },
  { re: /^#\/catalog\/(.+)$/, page: catalog.detailPage },
  { re: /^#\/deploy\/(.+)$/, page: catalog.deployPage },
  { re: /^#\/deployments$/, page: deployments.listPage },
  { re: /^#\/deployments\/([^/]+)$/, page: deployments.detailPage },
  { re: /^#\/devices$/, page: devices.listPage },
  { re: /^#\/devices\/([^/]+)$/, page: devices.detailPage },
  { re: /^#\/fleet$/, page: fleet.fleetPage },
  { re: /^#\/onboarding$/, page: fleet.onboardingPage },
  { re: /^#\/terminal$/, page: terminal.page },
  { re: /^#\/terminal\/([^/?]+)(?:\?(.*))?$/, page: terminal.page },
  { re: /^#\/registry$/, page: system.registryPage },
  { re: /^#\/monitor$/, page: system.monitorPage },
  { re: /^#\/identity$/, page: identity.page },
  { re: /^#\/conformance$/, page: system.conformancePage },
  { re: /^#\/observability$/, page: system.observabilityPage },
  { re: /^#\/settings$/, page: system.settingsPage },
  { re: /^#\/mode$/, page: system.modePage },
  { re: /^#\/playground$/, page: playground.page },
];

const nav = () => [
  { group: tr('はじめに', 'Start') },
  { href: '#/', icon: 'home', label: tr('ホーム', 'Home'), match: /^#\/?$/ },
  { href: '#/tour', icon: 'map', label: tr('Margo 仕様ツアー', 'Margo spec tour'), match: /^#\/tour/ },
  { group: tr('アプリケーション', 'Applications') },
  { href: '#/catalog', icon: 'catalog', label: tr('アプリカタログ', 'Application catalog'), match: /^#\/(catalog|deploy)/, count: 'applications' },
  { href: '#/deployments', icon: 'cubes', label: tr('デプロイメント', 'Deployments'), match: /^#\/deployments/, count: 'deployments' },
  { group: tr('デバイス管理', 'Fleet') },
  { href: '#/fleet', icon: 'automation', label: tr('フリート', 'Fleet'), match: /^#\/fleet/ },
  { href: '#/devices', icon: 'server-stack', label: tr('デバイス', 'Devices'), match: /^#\/devices/, count: 'clients' },
  { href: '#/onboarding', icon: 'rocket', label: tr('ゼロタッチ登録', 'Zero-touch onboarding'), match: /^#\/onboarding/ },
  { href: '#/terminal', icon: 'terminal', label: tr('ターミナル', 'Terminal'), match: /^#\/terminal/ },
  { href: '#/observability', icon: 'monitoring', label: tr('モニタリング', 'Observability'), match: /^#\/observability/ },
  { group: tr('Margo プラットフォーム', 'Margo platform') },
  { href: '#/registry', icon: 'cloud-upload', label: tr('アプリのレジストリ', 'Application registry'), match: /^#\/registry/ },
  { href: '#/identity', icon: 'lock', label: tr('証明書と信頼', 'Identity & trust'), match: /^#\/identity/ },
  { href: '#/playground', icon: 'playground', label: tr('API プレイグラウンド', 'API playground'), match: /^#\/playground/ },
  { href: '#/monitor', icon: 'network', label: tr('通信モニター', 'Interface monitor'), match: /^#\/monitor/ },
  { href: '#/conformance', icon: 'check-clipboard', label: tr('仕様準拠テスト', 'Spec conformance'), match: /^#\/conformance/ },
  { href: '#/mode', icon: 'sync-alt', label: tr('デプロイモード', 'Deployment mode'), match: /^#\/mode/ },
  { href: '#/settings', icon: 'settings', label: tr('管理サーバーの設定', 'Management server settings'), match: /^#\/settings/ },
];

let current = { page: null, params: [], data: null, error: null, loading: true, key: '' };
let overviewData = null;
let healthy = true;
let pollTimer = null;
let navOpen = false;

function shell(content) {
  const h = location.hash || '#/';
  return html`
    <rh-skip-link><a href="#main">${tr('メインコンテンツへ移動', 'Skip to main content')}</a></rh-skip-link>
    <header class="masthead" role="banner">
      <button class="hamburger" aria-label=${tr('メニュー', 'Menu')} aria-expanded=${navOpen} @click=${() => { navOpen = !navOpen; draw(); }}><rh-icon set="ui" icon="menu-bars"></rh-icon></button>
      <a class="brand" href="#/">
        <img src="/favicon.svg" alt="">
        <span><span class="title">Margo Playground</span>
        <span class="sub">${tr('Margo仕様を一気通貫で体験しながら学ぼう', 'Learn the Margo specification by experiencing it end to end')}</span></span>
      </a>
      <span class="spacer"></span>
      ${overviewData?.settings?.maintenanceMode ? html`<a href="#/settings" class="pill warn">${tr('メンテナンス中（503 を返しています）', 'Maintenance (503)')}</a>` : nothing}
      <span class="pill"><span class="dot ${healthy ? '' : 'bad'}"></span>${healthy ? tr('Margo ゲートウェイに接続しています', 'Margo Gateway connected') : tr('Margo ゲートウェイに接続できません', 'Margo Gateway unreachable')}</span>
      <button class="reset-btn ${manualOpen() ? 'on' : ''}" aria-pressed=${manualOpen()} title=${tr('画面の操作マニュアルを横に表示する', 'Show the manual beside the screen')} @click=${toggleManual}><rh-icon set="ui" icon="book-closed"></rh-icon><span>${tr('マニュアル', 'Manual')}</span></button>
      <button class="reset-btn" title=${tr('デモを最初からやり直す', 'Reset the demo')} @click=${() => openReset(() => { location.hash = '#/'; draw(); })}><rh-icon set="ui" icon="undo"></rh-icon><span>${tr('デモをリセット', 'Reset demo')}</span></button>
      <div class="lang-switch">${seg([['ja', '日本語'], ['en', 'EN']], lang, l => { setLang(l); draw(); manualLanguageChanged(); }, 'Language')}</div>
    </header>
    <nav class="sidenav ${navOpen ? 'open' : ''}" aria-label=${tr('メインナビゲーション', 'Main')} @click=${e => { if (e.target.closest('a')) { navOpen = false; } }}>
      ${nav().map(n => n.group ? html`<div class="group">${n.group}</div>` : html`
        <a class="item" href=${n.href} aria-current=${n.match.test(h) ? 'page' : 'false'}>
          <rh-icon set="ui" icon=${n.icon}></rh-icon><span>${n.label}</span>
          ${n.count && overviewData ? html`<span class="count">${overviewData[n.count] ?? 0}</span>` : nothing}
        </a>`)}
      <div class="nav-foot">Margo Preview Release 4 · ${tr('ワークロード管理 API', 'Workload Management API')} 1.0.0-rc.4</div>
    </nav>
    <main class="content" id="main">${content}</main>`;
}

function draw() {
  const p = current.page;
  let body;
  if (!p) body = html`<h1>${tr('ページが見つかりません', 'Not found')}</h1><p><a href="#/">${tr('ホームへ戻る', 'Back to home')}</a></p>`;
  else if (current.loading && current.data == null) body = html`<div class="empty"><rh-spinner>${tr('読み込み中', 'Loading')}</rh-spinner></div>`;
  else if (current.error && current.data == null) body = html`<rh-alert state="danger"><h3 slot="header">${tr('このページを読み込めませんでした', 'Could not load this page')}</h3><p>${current.error}</p></rh-alert>`;
  else body = p.view(current.data, current.params, refresh);
  render(shell(body), document.getElementById('app'));
  drawManual();
}
state.rerender = draw;

async function refresh() {
  const p = current.page;
  if (!p) return;
  const key = current.key;
  try {
    const d = await p.load(current.params, current.data);
    if (key !== current.key) return;
    current.data = d; current.error = null; healthy = true;
  } catch (e) {
    if (key !== current.key) return;
    current.error = e.message;
    if (!e.status) healthy = false;
  }
  current.loading = false;
  draw();
}

async function route() {
  const h = location.hash || '#/';
  clearInterval(pollTimer);
  for (const r of routes) {
    const m = h.match(r.re);
    if (m) {
      current = { page: r.page, params: m.slice(1).map(decodeURIComponent), data: null, error: null, loading: true, key: h + Date.now() };
      draw();
      window.scrollTo(0, 0);
      await refresh();
      if (r.page.poll) pollTimer = setInterval(() => { if (!r.page.pausePoll?.() && !document.hidden) refresh(); }, r.page.poll);
      return;
    }
  }
  current = { page: null };
  draw();
}

async function loadOverview() {
  try { overviewData = await api('/overview'); healthy = true; } catch { healthy = false; }
  draw();
}

window.addEventListener('hashchange', route);
window.addEventListener('margo-manual', () => draw());
// the deployment mode decides which parts of the UI apply
api('/info').then(i => { env.mode = i.mode || 'flightctl'; }).catch(() => {}).finally(route);
loadOverview();
setInterval(loadOverview, 10000);
export { refresh };
