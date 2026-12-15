import { html, svg, nothing } from 'lit';
import { api, ago, donut, stateColors, stateLabel, STATES, osBadge, go, isFctl, isOnline, devStatus, sysInfo, byMode } from '../lib.js';
import { tr } from '../i18n.js';
import { CHANNELS } from './system.js';
import { tourProgress } from './tour.js';

export const page = {
  poll: 5000,
  async load() {
    const [ov, info, events, devices, deps, rot] = await Promise.all([api('/overview'), api('/info'), api('/events?limit=14'), api('/devices'),
      api('/deployments'), api('/identity/rotation').catch(() => null)]);
    return { ov, info, events, devices, deps, rot };
  },
  view({ ov, info, events, devices, deps, rot }) {
    const states = ov.deploymentStates || {};
    const real = devices.filter(d => d.role !== 'virtual');
    const online = real.filter(isOnline).length;
    const active = deps.filter(d => d.phase === 'active');
    const jsteps = [
      { t: tr('アプリを選ぶ', 'Pick an app'), d: tr('カタログで、アプリの内容・設定項目・動かせるデバイスの条件を確認します', 'Inspect apps, parameters and placement in the catalog'), href: '#/catalog', done: ov.applications > 0 },
      { t: tr('デバイスを登録する', 'Prepare devices'), d: byMode(tr('flightctl エージェントから届いた登録申請を承認し、管理対象に加えます', 'Approve the flightctl enrollment request'), tr('デバイスを登録し、Margo クライアントを入れます', 'Register a device and install the Margo client')), href: '#/devices', done: real.some(d => d.status === 'active') },
      { t: tr('デプロイする', 'Deploy'), d: tr('どのデバイスに何を入れるかを、フォームまたは YAML で指示します', 'Create an ApplicationDeployment with the form or YAML'), href: '#/catalog', done: active.length > 0 },
      { t: tr('結果を確かめる', 'Watch the status'), d: tr('デバイスから届く「待機中 → インストール中 → 稼働中」の報告を確認します', 'See pending → installing → installed'), href: '#/deployments', done: (states.installed || 0) > 0 },
    ];
    const tp = tourProgress();
    return html`
      <section class="hero">
        <h1>${tr('Margo でエッジにアプリを届ける', 'Deliver apps to the edge with Margo')}</h1>
        <p>${byMode(tr('flightctl モード: 既存のフリート管理ソフト（flightctl）を Margo 仕様に準拠させる構成です。上位に立つ Margo ゲートウェイが、カタログ・デプロイ指示書・状態報告といった Margo のモデルを提供し、それを flightctl への指示に変換します。デバイスで動くのは flightctl エージェントだけで、デバイスの Margo クライアントの役割はゲートウェイが代わりに務めます。',
          'flightctl mode: an existing fleet manager (flightctl) made Margo-conformant. The Margo Gateway on top provides the Margo model — catalog, ApplicationDeployments, deployment status — and translates it to flightctl. Devices run only the flightctl agent; the gateway plays their management-client role.'),
          tr('standalone モード: Margo 仕様をそのまま再現した構成です。この画面は、たくさんのエッジデバイスへアプリを配布・管理する「管理サーバー」（Workload Fleet Manager）で、管理サーバーとデバイスは Margo の仕様だけでつながっています。デバイスの Margo クライアントが指示書を取りに来て、アプリを自分でインストールし、結果を報告します。通信は、お互いが身元証明書（SPIFFE Verifiable Identity Document）を見せ合う相互 TLS で守られています。',
          'standalone mode: the Margo specification reproduced end to end. This catalog is the UI of a Margo management server (Workload Fleet Manager); the management server and devices are connected by the Margo specification only: the management client on each device fetches its desired state, installs the workloads itself and reports back over mutual TLS with identity certificates.'))}</p>
        <div class="cta">
          <a class="cta-btn primary" href="#/catalog"><rh-icon set="ui" icon="play"></rh-icon>${tr('アプリをデプロイする', 'Deploy an app')}</a>
          <a class="cta-btn ghost" href="#/tour"><rh-icon set="ui" icon="map"></rh-icon>${tr(`Margo 仕様ツアー（${tp.done}/${tp.total} 体験済み）`, `Margo spec tour (${tp.done}/${tp.total})`)}</a>
          <a class="cta-btn ghost" href="#/playground"><rh-icon set="ui" icon="playground"></rh-icon>${tr('API を試す', 'Try the API')}</a>
        </div>
      </section>

      <h3>${tr('はじめての方へ — 4 つのステップ', 'Getting started — 4 steps')}</h3>
      <div class="journey">${jsteps.map((s, i) => html`<a href=${s.href}><div class="jstep ${s.done ? 'done' : ''}"><div class="n">${s.done ? '✓' : i + 1}</div><div><b>${s.t}</b><span class="small muted">${s.d}</span></div></div></a>`)}</div>

      <div class="grid cols-4" style="margin-bottom:24px">
        <a href="#/catalog" style="text-decoration:none;color:inherit"><div class="panel" style="margin:0;height:100%"><div class="kpi"><div class="ic"><rh-icon set="ui" icon="catalog"></rh-icon></div>
          <div><div class="v">${ov.applications}</div><div class="t">${tr('登録済みのアプリ', 'Application packages')}</div></div></div></div></a>
        <a href="#/devices" style="text-decoration:none;color:inherit"><div class="panel" style="margin:0;height:100%"><div class="kpi"><div class="ic blue"><rh-icon set="ui" icon="server-stack"></rh-icon></div>
          <div><div class="v">${online}<span style="font-size:1rem;color:#6a6e73"> / ${real.length}</span></div><div class="t">${tr('接続中のデバイス', 'Devices online')} · ${tr(`デプロイ先 ${ov.targets}`, `${ov.targets} targets`)}</div></div></div></div></a>
        <a href="#/deployments" style="text-decoration:none;color:inherit"><div class="panel" style="margin:0;height:100%"><div class="kpi"><div class="ic green"><rh-icon set="ui" icon="cubes"></rh-icon></div>
          <div><div class="v">${states.installed || 0}<span style="font-size:1rem;color:#6a6e73"> / ${ov.deployments}</span></div><div class="t">${tr('稼働中のデプロイ', 'Deployments installed')}${states.failed ? html` · <span style="color:#b1380b">${tr(`失敗 ${states.failed}`, `${states.failed} failed`)}</span>` : nothing}</div></div></div></div></a>
        <a href="#/identity" style="text-decoration:none;color:inherit"><div class="panel" style="margin:0;height:100%"><div class="kpi"><div class="ic purple"><rh-icon set="ui" icon="lock"></rh-icon></div>
          <div><div class="v" style="font-size:1.25rem">${info.trustDomain}</div><div class="t">${tr('証明書で通信を保護', 'mutual TLS')} · ${tr('CA 一覧 バージョン ', 'bundle seq ')}${rot?.sequence ?? '—'} · ${rot?.phase === 'idle' || !rot ? tr('切り替えなし', 'rotation idle') : tr('ルート CA 切り替え中', 'rotation ' + rot.phase)}</div></div></div></div></a>
      </div>

      <div class="grid side">
        <div class="panel"><div class="panel-h"><h3>${tr('デバイス一覧', 'Fleet')}</h3><a href="#/devices" class="small">${tr('すべて表示', 'View all')}</a></div>
          <div class="grid" style="gap:12px;grid-template-columns:repeat(auto-fill,minmax(190px,1fr))">${real.map(d => {
            const nd = active.filter(x => x.clientId === d.clientId);
            return html`<div class="card click" style="padding:14px" @click=${() => go('#/devices/' + d.clientId)}>
              <div class="head">${osBadge(sysInfo(d), d.role)}<div class="grow"><b>${d.clientId}</b><div class="tiny muted">${d.role === 'gateway' ? 'see-thru gateway' : d.labels?.['margo.org/k8s'] === 'true' ? 'MicroShift' : 'Compose'}</div></div></div>
              <div class="small">${devStatus(d)}</div>
              <div class="row">${nd.map(x => html`<span title=${`${x.doc?.metadata?.name}: ${x.status?.status?.state || '—'}`} class="status-dot ${x.status?.status?.state === 'installed' ? 'ok' : x.status?.status?.state === 'failed' ? 'bad' : 'warn'}"></span>`)}
                <span class="tiny muted">${tr(`デプロイ ${nd.length}`, `${nd.length} deployments`)}</span></div></div>`;
          })}</div></div>
        <div class="panel"><div class="panel-h"><h3>${tr('デプロイの状態', 'Deployment states')}</h3><a href="#/deployments" class="small">${tr('一覧へ', 'View')}</a></div>
          <div class="row" style="gap:24px;flex-wrap:nowrap">${donut(Object.keys(STATES).map(s => ({ label: stateLabel(s), value: states[s] || 0, color: stateColors[s] })), 140, tr('デプロイ', 'total'))}
            <div class="legend">${Object.keys(STATES).map(s => html`<span><span class="sw" style="background:${stateColors[s]}"></span>${stateLabel(s)} <b>${states[s] || 0}</b> ${tr(html`<span class="mono tiny muted">${s}</span>`, nothing)}</span>`)}</div></div></div>
      </div>

      <div class="grid cols-2">
        <div class="panel"><h3>${tr('システム構成', 'Architecture')}</h3><p class="small muted">${tr('図の箱をクリックすると、その画面へ移動します。', 'Click a box to open the related page.')}</p>${architecture(info)}</div>
        <div class="panel"><div class="panel-h"><h3>${tr('最近の通信', 'Latest interface activity')}</h3><a href="#/monitor" class="small">${tr('通信モニターを開く', 'Open monitor')}</a></div>
          ${events.slice().reverse().map(e => html`<div class="event"><div class="row">
            <span class="chan ${e.channel}">${CHANNELS()[e.channel]?.[0] || e.channel}</span>
            ${e.method ? html`<span class="method">${e.method}</span>` : nothing}
            <span class="path">${e.path || e.summary}</span>
            ${e.status ? html`<rh-tag compact color=${e.status < 300 ? 'green' : e.status < 400 ? 'blue' : 'red'} variant="outline">${e.status}</rh-tag>` : nothing}
            <span class="tiny muted nowrap">${ago(e.time)}</span></div></div>`)}
        </div>
      </div>`;
  },
};

function box(x, y, w, h, title, lines, href, color = '#fff', stroke = '#c7c7c7', tc = '#151515') {
  const g = svg`<rect x=${x} y=${y} width=${w} height=${h} rx="8" fill=${color} stroke=${stroke} stroke-width="1.5"></rect>
    <text x=${x + 12} y=${y + 22} font-size="14" font-weight="600" fill=${tc}>${title}</text>
    ${lines.map((l, i) => svg`<text x=${x + 12} y=${y + 42 + i * 16} font-size="11.5" fill=${tc === '#fff' ? '#d2d2d2' : '#4d4d4d'}>${l}</text>`)}`;
  return href ? svg`<a href=${href}>${g}</a>` : svg`<g>${g}</g>`;
}
// label: { x, y, anchor } places the text explicitly (default: beside the midpoint)
function arrow(x1, y1, x2, y2, label, color = '#151515', at = {}) {
  const lx = at.x ?? (x1 + x2) / 2 + 8, ly = at.y ?? (y1 + y2) / 2 + 4;
  return svg`<g><line x1=${x1} y1=${y1} x2=${x2} y2=${y2} stroke=${color} stroke-width="2" marker-end=${`url(#ah-${color.slice(1)})`}></line>
    ${label ? svg`<text x=${lx} y=${ly} font-size="11" fill=${color} text-anchor=${at.anchor || 'start'}>${label}</text>` : nothing}</g>`;
}
// Layout (viewBox 700 x 480): row 1 y 10-80, row 2 y 120-230 (gap 40 between the two
// columns for the arrow label), edge devices y 290-470 with the title at the bottom so the
// vertical arrows coming out of the device boxes never cross text.
function architecture(info) {
  const fctl = isFctl();
  return html`<svg class="arch" viewBox="0 0 700 480" role="img" aria-label=${tr('構成図', 'Architecture diagram')}>
    <defs>${['151515', '0066cc', 'ee0000', '5e40be'].map(c => svg`<marker id=${`ah-${c}`} viewBox="0 0 10 10" refX="9" refY="5" markerWidth="7" markerHeight="7" orient="auto-start-reverse"><path d="M0 0L10 5L0 10z" fill=${`#${c}`}></path></marker>`)}</defs>
    ${box(10, 10, 220, 70, tr('アプリカタログ UI', 'Catalog UI'), ['Red Hat Design System', tr('この画面', 'this page')], '#/', '#fff', '#ee0000')}
    ${box(250, 10, 210, 70, tr('アプリケーションレジストリ', 'Application Registry'), ['OCI Distribution v1.1', info.registry], '#/registry', '#f3faf2', '#3d7317')}
    ${box(480, 10, 210, 70, tr('アプリ開発者', 'App developer'), ['margo.yaml + ' + tr('リソース', 'resources'), 'Compose / Helm'], '#/registry')}
    ${arrow(480, 45, 462, 45, '')}
    ${arrow(120, 82, 120, 118, 'REST')}
    ${arrow(330, 82, 330, 118, 'OCI pull')}
    ${box(10, 290, 680, 180, '', [], '#/devices', '#fafafa', '#707070')}
    <text x="22" y="458" font-size="13" font-weight="600" fill="#4d4d4d">${tr('エッジデバイス（Fedora / CentOS Stream + MicroShift の仮想マシン）', 'Edge devices (Fedora / CentOS Stream + MicroShift VMs)')}</text>
    ${fctl ? svg`
    ${box(10, 120, 420, 110, tr('Margo ゲートウェイ（上位）', 'Margo Gateway (upper layer)'), [tr('カタログ・デプロイ指示書・状態報告（Margo のモデル）', 'catalog · ApplicationDeployment · status (Margo model)'), tr('デバイスの Margo クライアントの役割を代行', 'plays the devices\' management-client role'), tr('能力 ← flightctl のデバイス情報', 'profile ← flightctl device status'), tr('指示書 → flightctl のアプリ設定', 'desired state → flightctl device spec')], '#/monitor', '#151515', '#151515', '#fff')}
    ${box(470, 120, 220, 110, tr('flightctl サーバー', 'flightctl server'), ['api · worker · periodic', 'PostgreSQL · Valkey', tr('公式イメージをそのまま利用', 'upstream images, unmodified'), 'agent :7443'], null, '#e7f1fa', '#0066cc')}
    ${arrow(432, 175, 468, 175, 'REST', '#151515', { x: 450, y: 167, anchor: 'middle' })}
    ${box(30, 302, 200, 120, tr('OTEL コレクター', 'OTEL collector'), [tr('デバイス所有者の部品', 'device-owner platform'), tr('flightctl で配布', 'delivered by flightctl'), tr('許可した場合だけ外部へ送信', 'export only if enabled')], '#/observability', '#f2f0fc', '#5e40be')}
    ${box(250, 302, 200, 120, tr('ワークロード', 'Workloads'), ['Compose (podman)', 'Helm (MicroShift)', tr('flightctl のアプリとして動く', 'run as flightctl applications')], '#/deployments', '#f3faf2', '#3d7317')}
    ${box(470, 302, 200, 120, tr('flightctl エージェント', 'flightctl agent'), [tr('デバイスで動くのはこれだけ', 'the only agent on the device'), tr('Compose / Helm を適用', 'applies Compose / Helm'), tr('デバイス情報・アプリ状態を報告', 'reports device + app status')], null, '#e7f1fa', '#0066cc')}
    ${arrow(468, 362, 452, 362, '')}
    ${arrow(580, 300, 580, 232, tr('spec / status（flightctl の相互 TLS）', 'spec / status (flightctl mutual TLS)'), '#0066cc', { x: 572, y: 266, anchor: 'end' })}` : svg`
    ${box(10, 120, 420, 110, tr('Margo ゲートウェイ', 'Margo Gateway'), [tr('上り: カタログ API・ワークロード管理 API', 'North: catalog REST · Workload Management API'), `${tr('相互 TLS', 'mutual TLS')} :443`, tr('証明書発行サービス: 接続情報・CA 一覧・証明書発行', 'Certificate issuing service: discovery · bundle · signing'), tr('フリート管理ソフトなし（Margo のみ）', 'no fleet manager underneath (Margo only)')], '#/monitor', '#151515', '#151515', '#fff')}
    ${box(470, 120, 220, 110, tr('中央のモニタリング', 'Central observability'), ['OTLP collector · Prometheus', tr('許可したデバイスの', 'data from devices whose'), tr('データだけが届く', 'owner enabled export')], '#/observability', '#f2f0fc', '#5e40be')}
    ${box(30, 302, 200, 120, tr('Margo 管理クライアント', 'Margo management client'), [tr('能力の報告・指示の受け取り', 'profile · desired state'), tr('アプリを自分でインストール', 'installs workloads itself'), tr('状態の報告・証明書の取得', 'status · certificate renewal')], '#/devices', '#fdeceb', '#ee0000')}
    ${box(250, 302, 200, 120, tr('ワークロード', 'Workloads'), ['Compose (podman)', 'Helm (MicroShift)', tr('配下の機器（ゲートウェイ）', 'gateway children')], '#/deployments', '#f3faf2', '#3d7317')}
    ${box(470, 302, 200, 120, tr('OTEL コレクター', 'OTEL collector'), [tr('アプリ・ホスト・コンテナの計測', 'OTLP · host · podman'), tr('k8s（MicroShift）', 'k8s (MicroShift)'), tr('許可した場合だけ外部へ送信', 'export only if enabled')], '#/observability', '#f2f0fc', '#5e40be')}
    ${arrow(232, 362, 248, 362, '')}
    ${arrow(130, 300, 130, 232, tr('ワークロード管理 API（相互 TLS）', 'Workload Management API (mutual TLS)'), '#ee0000', { x: 138, y: 266 })}
    ${arrow(580, 300, 580, 232, tr('OTLP（許可時）', 'OTLP (opt-in)'), '#5e40be', { x: 588, y: 266 })}`}
  </svg>`;
}
