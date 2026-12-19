import { openReset } from './reset.js';
import { html, nothing } from 'lit';
import { api, state, toast, errorText, ago, fmtTime, json, code, go, empty, pageHeader, specNote, spark, isFctl, byMode, env, confirmBox } from '../lib.js';
import { tr } from '../i18n.js';

// ---------------------------------------------------------------------------
// Application registry
// ---------------------------------------------------------------------------
const kindTag = k => ({
  'application': html`<rh-tag color="red" compact>${tr('Margo アプリケーションパッケージ', 'Margo application package')}</rh-tag>`,
  'compose-component': html`<rh-tag color="cyan" compact>Compose Archive</rh-tag>`,
  'helm-chart': html`<rh-tag color="purple" compact>Helm chart</rh-tag>`,
  'container-image': html`<rh-tag variant="outline" compact>${tr('コンテナイメージ', 'container image')}</rh-tag>`,
}[k] || html`<rh-tag variant="outline" compact>${k}</rh-tag>`);
// same colours as kindTag, but wraps inside narrow tiles (rh-tag never wraps)
const kindPill = k => {
  const [c, t] = { 'application': ['red', tr('Margo アプリケーションパッケージ', 'Margo application package')],
    'compose-component': ['cyan', 'Compose Archive'], 'helm-chart': ['purple', 'Helm chart'],
    'container-image': ['outline', tr('コンテナイメージ', 'container image')] }[k] || ['outline', k];
  return html`<span class="kind-pill ${c}">${t}</span>`;
};

let manualRepo = '';
export const registryPage = {
  async load() { return { repos: await api('/registry/repositories'), info: await api('/info') }; },
  view({ repos, info }, _, refresh) {
    const register = async repo => {
      try { const p = await api('/catalog', { method: 'POST', body: { repository: repo } }); toast(tr('カタログに登録しました', 'Registered'), `${repo}: ${Object.keys(p.versions).length} ${tr('バージョン', 'version(s)')}`); refresh(); }
      catch (e) { toast(tr('管理サーバーがパッケージを拒否しました', 'The management server rejected the package'), errorText(e), 'danger'); }
    };
    const counts = {};
    repos.forEach(r => { counts[r.kind] = (counts[r.kind] || 0) + 1; });
    return html`
      ${pageHeader(tr('アプリケーションレジストリ', 'Application registry'),
        tr(`OCI Distribution v1.1 のレジストリ（${info.registry}）です。アプリ開発者がパッケージをアップロード（push）し、管理サーバーはリポジトリ名を教えてもらってそこからアプリを取り込みます。`,
          `An OCI Distribution v1.1 registry (${info.registry}). App developers push packages; the management server lists tags and pulls manifests and blobs.`))}
      ${specNote(html`<p>${tr('レジストリはアプリを保管する倉庫です。アプリのパッケージは application/vnd.margo.app.v1+json、Compose の部品は application/vnd.org.margo.component.compose+json という種類で保管されます（Compose の部品の決まりは、Compose のデプロイ技術の仕様にあります）。Helm チャートとコンテナイメージは通常の OCI 形式です。',
        'Application Packages use artifactType application/vnd.margo.app.v1+json; Compose components application/vnd.org.margo.component.compose+json (defined by the Compose deployment technology specification).')}</p>`, ['application-registry', 'deployment-specification-compose'])}
      <div class="grid cols-4" style="margin-bottom:24px">${['application', 'compose-component', 'helm-chart', 'container-image'].map(k => html`<div class="panel" style="margin:0"><div class="kpi">
        <div class="ic ${k === 'application' ? '' : k === 'helm-chart' ? 'purple' : k === 'compose-component' ? 'blue' : 'green'}"><rh-icon set="ui" icon=${k === 'application' ? 'catalog' : k === 'container-image' ? 'container' : 'cubes'}></rh-icon></div>
        <div><div class="v">${counts[k] || 0}</div><div class="t">${kindPill(k)}</div></div></div></div>`)}</div>
      <div class="grid cols-2">
        <div class="panel"><h3>${tr('リポジトリを管理サーバーに登録', 'Register a repository')}</h3>
          <p class="small muted">${tr('アプリ開発者から聞いたリポジトリ名を入力すると、カタログに追加されます。', 'Enter the repository name the app developer communicated.')}</p>
          <div class="row"><input type="text" style="flex:1;min-width:220px" placeholder="margo/apps/hello-world" .value=${manualRepo} @input=${e => { manualRepo = e.target.value; }}>
          <rh-button @click=${() => register(manualRepo)}>${tr('登録', 'Register')}</rh-button></div></div>
        <div class="panel"><h3>${tr('アプリケーションパッケージを公開', 'Publish an Application Package')}</h3>
          <p class="small muted">${tr('アプリ開発者の作業を体験できます。ファイルをレジストリへアップロード（push）し、それらをまとめた目録（マニフェスト）を登録します。', 'Developer workflow: push blobs, then an image manifest listing them as layers.')}</p>
          <form id="pubform" @submit=${async e => {
            e.preventDefault();
            const fd = new FormData(e.target);
            try { const r = await api('/registry/publish', { method: 'POST', body: fd }); toast(tr('push しました', 'Pushed'), `${r.repository}:${r.tag} ${r.manifestDigest.slice(0, 19)}…`); refresh(); }
            catch (err) { toast(tr('公開に失敗しました', 'Publish failed'), errorText(err), 'danger'); }
          }}>
            <label class="field"><span class="lbl req">${tr('リポジトリ', 'Repository')}</span><input type="text" name="repository" placeholder="margo/apps/my-app" required></label>
            <label class="field"><span class="lbl req">Application Description (margo.yaml)</span><input type="file" name="description" accept=".yaml,.yml" required></label>
            <label class="field"><span class="lbl">${tr('付属ファイル（アイコン・説明・リリースノート・ライセンス）', 'Resources')}</span><input type="file" name="resources" multiple></label>
            <rh-button @click=${() => document.getElementById('pubform').requestSubmit()}>${tr('レジストリへ push', 'Push to registry')}</rh-button>
          </form></div>
      </div>
      <div class="panel" style="padding:0;overflow-x:auto"><table class="simple"><thead><tr><th>${tr('リポジトリ', 'Repository')}</th><th>${tr('種類', 'Kind')}</th><th>${tr('タグ', 'Tags')}</th><th></th></tr></thead><tbody>
        ${repos.map(r => html`<tr><td><div class="mono">${r.repository}</div><div class="mono tiny muted break">${r.reference}</div></td><td>${kindTag(r.kind)}</td><td class="small">${(r.tags || []).join(', ')}</td>
          <td style="white-space:nowrap">${r.kind === 'application' ? (r.registered ? html`<rh-button variant="link" @click=${() => go('#/catalog/' + r.repository)}>${tr('カタログで開く', 'Open in catalog')}</rh-button>` :
            html`<rh-button variant="secondary" @click=${() => register(r.repository)}>${tr('管理サーバーに登録', 'Register')}</rh-button>`) : nothing}</td></tr>`)}
      </tbody></table></div>`;
  },
};

// ---------------------------------------------------------------------------
// Interface monitor
// ---------------------------------------------------------------------------
export const CHANNELS = () => ({
  'margo-wm': [tr('ワークロード管理 API', 'Workload Management API'), tr('デバイスと管理サーバーの通信（相互 TLS）', 'device clients ⇄ management server (mutual TLS)')],
  mis: [tr('証明書発行サービス', 'Certificate issuing service'), tr('接続情報・信頼する CA の一覧・証明書の発行', 'discovery, bundle, certificate issuance')],
  registry: [tr('レジストリ', 'Registry'), tr('アプリの保管庫（OCI レジストリ）', 'OCI Application Registry')],
  flightctl: ['flightctl', tr('flightctl への指示', 'south-bound API')],
  gateway: [tr('ゲートウェイ', 'Gateway'), tr('ゲートウェイ内部の出来事', 'internal events')],
});
let mon = { events: [], seq: 0, channels: new Set(['margo-wm', 'mis', 'flightctl', 'registry', 'gateway']), client: '', paused: false };
export const monitorPage = {
  poll: 2000,
  pausePoll: () => mon.paused,
  async load() {
    const ev = await api(`/events?since=${mon.seq}&limit=500`);
    for (const e of ev) { mon.events.push(e); mon.seq = Math.max(mon.seq, e.seq); }
    if (mon.events.length > 1500) mon.events = mon.events.slice(-1500);
    return mon;
  },
  view() {
    const shown = mon.events.filter(e => mon.channels.has(e.channel) && (!mon.client || e.client === mon.client)).slice(-300).reverse();
    const clients = [...new Set(mon.events.map(e => e.client).filter(Boolean))];
    const toggle = c => { mon.channels.has(c) ? mon.channels.delete(c) : mon.channels.add(c); state.rerender(); };
    return html`
      ${pageHeader(tr('通信モニター', 'Interface monitor'),
        tr('ゲートウェイを通るすべての通信をリアルタイムに表示します。行をクリックすると、送った内容と返ってきた内容を確認できます。', 'Live view of every interface the gateway touches. Click a row to see request and response.'),
        html`<rh-button variant="secondary" icon=${mon.paused ? 'play' : 'pause'} icon-set="ui" @click=${() => { mon.paused = !mon.paused; state.rerender(); }}>${mon.paused ? tr('再開', 'Resume') : tr('一時停止', 'Pause')}</rh-button>`)}
      <div class="panel flat" style="padding:16px 20px"><div class="row" style="gap:16px">${Object.entries(CHANNELS()).map(([c, [l, d]]) => html`<label class="row small" style="gap:6px" title=${d}>
        <input type="checkbox" .checked=${mon.channels.has(c)} @change=${() => toggle(c)}><span class="chan ${c}">${l}</span><span class="tiny muted">${d}</span></label>`)}
        <select style="max-width:220px;margin-left:auto" @change=${e => { mon.client = e.target.value; state.rerender(); }}><option value="">${tr('すべてのクライアント', 'all clients')}</option>${clients.map(c => html`<option ?selected=${mon.client === c}>${c}</option>`)}</select></div></div>
      <div class="panel">${!shown.length ? empty(tr('まだ通信はありません。', 'No traffic yet.')) : shown.map(e => html`<details class="event"><summary>
        <span class="chan ${e.channel}">${CHANNELS()[e.channel]?.[0] || e.channel}</span><span class="tiny muted nowrap">${new Date(e.time).toLocaleTimeString()}</span>
        ${e.client ? html`<span class="kv-chip">${e.client}</span>` : nothing}
        ${e.method ? html`<span class="method">${e.method}</span>` : nothing}<span class="path">${e.path || ''} ${e.summary ? html`<span class="muted">${e.summary}</span>` : nothing}</span>
        ${e.status ? html`<rh-tag compact color=${e.status < 300 ? 'green' : e.status < 400 ? 'blue' : e.status === 429 || e.status === 503 ? 'orange' : 'red'}>${e.status}</rh-tag>` : nothing}</summary>
        <div class="grid cols-2" style="margin-top:8px">
          ${e.headers ? code(e.headers, '', { title: tr('ヘッダー', 'Headers') }) : nothing}
          ${e.request ? code(pretty(e.request), isJSON(e.request) ? 'json' : 'yaml', { title: tr('送った内容', 'Request body') }) : nothing}
          ${e.response ? code(pretty(e.response), isJSON(e.response) ? 'json' : 'yaml', { title: tr('返ってきた内容', 'Response body') }) : nothing}
        </div></details>`)}</div>`;
  },
};
function isJSON(s) { try { JSON.parse(s); return true; } catch { return false; } }
function pretty(s) { try { return JSON.stringify(JSON.parse(s), null, 2); } catch { return s; } }

// ---------------------------------------------------------------------------
// Conformance
// ---------------------------------------------------------------------------
let conf = null, running = false;
export const conformancePage = {
  async load() { return conf; },
  view() {
    const run = async () => {
      running = true; state.rerender();
      try { conf = await api('/conformance/run', { method: 'POST' }); } catch (e) { toast(tr('実行に失敗しました', 'Run failed'), errorText(e), 'danger'); }
      running = false; state.rerender();
    };
    const areas = conf ? [...new Set(conf.results.map(r => r.area))] : [];
    const pct = conf ? Math.round(conf.passed / conf.total * 100) : 0;
    return html`
      ${pageHeader(tr('仕様準拠テスト', 'Specification conformance'),
        tr('テスト専用のクライアントになりきって、管理サーバーに本物の通信を送り、仕様どおりに動くかを自動で確かめます。応答コード、エラーの書式（RFC 9457）、キャッシュ、ダイジェスト、バージョン番号、再試行、証明書の規則などを検査します。',
          'A probe client with its own identity certificate exercises the Workload Management API and the certificate issuing service over real mutual TLS and checks the normative behaviour.'),
        html`<rh-button ?disabled=${running} icon="play" icon-set="ui" @click=${run}>${running ? tr('実行中…', 'Running…') : tr('テストを実行', 'Run conformance checks')}</rh-button>`)}
      ${!conf ? html`<div class="panel">${empty(tr('「テストを実行」を押すと結果が表示されます（約 10 秒）。', 'Run the checks to see the results.'))}</div>` : html`
        <div class="panel" style="display:flex;gap:32px;align-items:center;flex-wrap:wrap">
          <div class="kpi"><div class="ic ${conf.passed === conf.total ? 'green' : ''}"><rh-icon set="ui" icon=${conf.passed === conf.total ? 'check-circle' : 'warning'}></rh-icon></div>
            <div><div class="v">${conf.passed} / ${conf.total}</div><div class="t">${tr('項目に合格しました', 'checks passed')} · ${fmtTime(conf.at)}</div></div></div>
          <div class="grow"><div class="progressbar"><div style=${`width:${pct}%;${pct === 100 ? 'background:#3d7317' : ''}`}></div></div></div></div>
        ${areas.map(a => html`<div class="panel"><div class="panel-h"><h3>${a}</h3><span class="small muted">${conf.results.filter(r => r.area === a && r.passed).length} / ${conf.results.filter(r => r.area === a).length}</span></div>
          ${conf.results.filter(r => r.area === a).map(r => html`<details class="event"><summary>
          <span class=${r.passed ? 'check-ok' : 'check-ng'}><rh-icon set="ui" icon=${r.passed ? 'check-circle-fill' : 'error-fill'}></rh-icon></span>
          <span style="flex:1;min-width:300px"><b>${r.title}</b><div class="tiny muted">📘 ${r.spec}</div></span><span class="small muted">${r.detail}</span></summary>
          ${r.exchange?.length ? code(r.exchange.join('\n\n'), '', { title: tr('実際に送った内容と返ってきた内容', 'Actual exchange') }) : nothing}</details>`)}</div>`)}`}`;
  },
};

// ---------------------------------------------------------------------------
// Observability
// ---------------------------------------------------------------------------
export const observabilityPage = {
  poll: 15000,
  async load() {
    const devices = await api('/devices');
    const q = async query => { try { return (await api('/metrics?range=1&query=' + encodeURIComponent(query))).data.result; } catch { return []; } };
    const [cpu, mem, reqs, client, containers, k8sCpu, k8sPods] = await Promise.all([
      q('100 * (1 - sum by (margo_device_id) (rate(system_cpu_time_seconds_total{state="idle"}[2m])) / sum by (margo_device_id) (rate(system_cpu_time_seconds_total[2m])))'),
      q('sum by (margo_device_id) (system_memory_usage_bytes{state="used"}) / 1024 / 1024'),
      q('sum by (margo_device_id, service_name) (rate(demo_app_http_requests_total[2m]))'),
      q('max by (margo_device_id) (margo_wfm_client_svid_expiry_seconds) / 3600'),
      q('count by (margo_device_id) (container_cpu_usage_total or container_memory_usage_total_bytes)'),
      q('sum by (k8s_namespace_name) (rate(k8s_pod_cpu_time_seconds_total{k8s_namespace_name=~"margo-.*"}[2m])) * 1000'),
      q('count by (margo_device_id) (k8s_pod_phase == 2)'),
    ]);
    return { devices, cpu, mem, reqs, client, containers, k8sCpu, k8sPods };
  },
  view({ devices, cpu, mem, reqs, client, containers, k8sCpu, k8sPods }, _, refresh) {
    const pts = r => r.values.map(([t, v]) => [Number(t), Number(v)]);
    const block = (title, sub, series, color, unit = '', label = s => `${s.metric.margo_device_id || '?'}${s.metric.service_name ? ' · ' + s.metric.service_name : ''}`) => html`<div class="panel">
      <h4 style="margin-bottom:0">${title}</h4><p class="tiny muted" style="margin-top:2px">${sub}</p>
      ${!series.length ? html`<p class="small muted">${tr('まだデータが届いていません。上の表でデバイスの「送信」をオンにしてください。', 'No exported data yet — enable export above.')}</p>` :
      series.map(s => html`<div style="margin-bottom:12px"><div class="small mono">${label(s)}</div>${spark(pts(s), color, unit)}</div>`)}</div>`;
    return html`
      ${pageHeader(tr('モニタリング', 'Observability'),
        tr('各デバイスの OpenTelemetry コレクターが、CPU やメモリ、アプリの動作状況を集めます。利用者が許可したデバイスのデータだけが中央（Prometheus）へ送られ、ここで確認できます。',
          'Each device runs an OpenTelemetry collector. Data leaves a device only after the end user enables export.'))}
      ${specNote(html`<p>${tr('デバイス側は、すべてのコンテナに「計測データの送り先」を環境変数（HTTP_OTEL_EXPORTER_OTLP_ENDPOINT など）で渡します。アプリはそこへ送るだけで計測できます。外部への送信を最初から設定しておくことは禁止で、利用者が許可して初めて送られます。ホストの計測データ（CPU、メモリ、ディスク、ネットワークなど）は必ず集めます。これに加えて何を集めるかは、デプロイ技術ごとの仕様が決めています（Compose はコンテナの使用量、Helm は Kubernetes のクラスタやイベントなど）。',
        'The compute supplier injects the OTLP variables into every container (no sidecar, no auto-instrumentation) and must not pre-configure exporters. Host metrics are always collected; each deployment technology specification adds its own (container stats for Compose; cluster, events, kubelet stats and metadata for Helm).')}</p>`, ['collecting-workload-observability-data', 'deployment-technology-specifications'])}
      <div class="panel"><h3>${tr('中央への送信設定', 'Export settings')}</h3><table class="simple"><thead><tr><th>${tr('デバイス', 'Device')}</th><th>${tr('コレクター', 'Collectors')}</th><th title=${tr('Playground 独自の特性 x-margo-demo/services の値です', 'Value of the Playground-defined characteristic x-margo-demo/services')}>${tr('報告されたコレクター情報', 'Profile otelCollector')}</th><th>${tr('送信', 'Export')}</th></tr></thead><tbody>
        ${devices.filter(d => d.role !== 'virtual').map(d => {
          const t = d.targets.find(x => x.workloadTargetId === d.clientId);
          const otel = t?.profile?.characteristics?.find(c => c.key === 'x-margo-demo/services')?.properties?.otelCollector;
          const k8s = d.labels?.['margo.org/k8s'] === 'true';
          return html`<tr><td><a href=${'#/devices/' + d.clientId}><b>${d.clientId}</b></a></td>
            <td class="small">${tr('ホスト（CPU・メモリ・コンテナ・アプリ）', 'host (hostmetrics, podman, OTLP)')}${k8s ? html`<br><rh-tag color="purple" compact>MicroShift</rh-tag> ${tr('クラスタ内（Kubernetes の状態・イベント・Pod の使用量）', 'in-cluster (k8s_cluster, k8s_events, kubeletstats, k8sattributes)')}` : nothing}</td>
            <td>${otel === undefined ? '—' : otel ? html`<rh-tag color="green" compact>true</rh-tag>` : html`<rh-tag color="red" compact>false</rh-tag>`}</td>
            <td><rh-switch ?checked=${d.observabilityExport} @change=${async e => { await api(`/clients/${d.clientId}/observability`, { method: 'POST', body: { export: e.target.checked } }); toast(byMode(tr('コレクターの設定を flightctl で届けました', 'Collector configuration delivered via flightctl'), tr('コレクターの設定を配布しました（Margo クライアントが次の確認で受け取ります）', 'Collector configuration delivered (the management client picks it up at its next poll)'))); refresh(); }}></rh-switch></td></tr>`;
        })}</tbody></table></div>
      <h3>${tr('ホストとコンテナ', 'Host and containers')}</h3>
      <div class="grid cols-2">
        ${block(tr('ホストの CPU 使用率', 'Host CPU utilisation'), 'hostmetrics receiver', cpu, '#ee0000', '%')}
        ${block(tr('ホストの使用メモリ', 'Host memory used'), 'hostmetrics receiver (MiB)', mem, '#0066cc', ' MiB')}
        ${block(tr('アプリへのアクセス数（1 秒あたり）', 'Workload requests/s'), tr('デモアプリが、渡された送り先へ自分で送っています', 'sent by demo workloads via the injected OTLP variables'), reqs, '#3d7317')}
        ${block(tr('コンテナの計測データ数', 'Container series'), 'podman_stats receiver', containers, '#f0ab00')}
        ${block(tr('デバイスの証明書の残り時間', 'Client certificate time to expiry'), tr('Margo クライアント自身が送る値です（期限の半分で更新される様子が分かります）', 'the Margo client\'s own OTLP metrics (renewal at half-life)'), client, '#5e40be', ' h')}
      </div>
      <h3>Kubernetes (MicroShift)</h3>
      <div class="grid cols-2">
        ${block(tr('Margo アプリの CPU 使用量（名前空間ごと・ミリコア）', 'Margo workload pod CPU by namespace (millicores)'), 'kubeletstats receiver + k8sattributes', k8sCpu, '#5e40be', 'm', s => s.metric.k8s_namespace_name || '?')}
        ${block(tr('動いている Pod の数', 'Running pods'), 'k8s_cluster receiver', k8sPods, '#3d7317')}
      </div>`;
  },
};

// ---------------------------------------------------------------------------
// Settings
// ---------------------------------------------------------------------------
export const settingsPage = {
  async load() { return { s: await api('/settings'), info: await api('/info') }; },
  view({ s, info }, _, refresh) {
    const save = async patch => { try { await api('/settings', { method: 'PUT', body: { ...s, ...patch } }); toast(tr('設定を保存しました', 'Settings saved')); refresh(); } catch (e) { toast(tr('失敗しました', 'Failed'), errorText(e), 'danger'); } };
    return html`
      ${pageHeader(tr('管理サーバーの設定', 'Management server settings'), tr('仕様で決められた動き（メンテナンス・アクセス制限など）を体験するためのスイッチです。', 'Operational switches used to demonstrate specified behaviour.'))}
      <div class="grid cols-2">
        ${isFctl() ? html`<div class="panel"><h3>${tr('登録申請の自動承認', 'Enrollment')}</h3>
          <div class="row"><rh-switch id="aa" ?checked=${s.autoApproveEnrollment} @change=${e => save({ autoApproveEnrollment: e.target.checked })}></rh-switch>
          <label for="aa">${tr('margo.org/provisioned-name ラベルが付いた登録申請を自動で承認する', 'Auto-approve flightctl enrollment requests carrying margo.org/provisioned-name')}</label></div></div>` : nothing}
        <div class="panel"><h3>${tr('メンテナンスモード（503 を返す）', 'Maintenance mode — 503')}</h3>
          ${specNote(html`<p>${tr('オンにすると、管理サーバーはデバイスに「今は対応できません（503）」と返し、何秒後にやり直せばよいか（Retry-After）を伝えます。デバイスはその時間が過ぎるまで再試行しません。', 'The Workload Management API answers 503 with Retry-After, retryable: true and backoffStrategy: exponential.')}</p>`, ['problem-types'])}
          <div class="row"><rh-switch id="mm" ?checked=${s.maintenanceMode} @change=${e => save({ maintenanceMode: e.target.checked })}></rh-switch><label for="mm">${tr('メンテナンスモード', 'Maintenance mode')}</label></div></div>
        <div class="panel"><h3>${tr('アクセス回数の制限（429 を返す）', 'Rate limiting — 429')}</h3>
          <p class="small">${tr('デバイス 1 台が 1 分間に送れる回数です（0 は無制限）。超えると「回数が多すぎます（429）」と、やり直せる時間が返ります。', 'Requests per client per minute (0 = unlimited). Exceeding it returns 429 with Retry-After.')}</p>
          <div class="row"><input type="number" min="0" style="max-width:160px" .value=${s.rateLimitPerMinute} @change=${e => save({ rateLimitPerMinute: +e.target.value })}><span class="small muted">${tr('回/分', 'per minute')}</span></div></div>
        <div class="panel"><h3>${tr('デモを最初からやり直す', 'Reset the demo')}</h3><p class="small">${tr('すべてのデプロイを削除し、設定を初期値に戻します。デバイスの登録と証明書は残ります。', 'Deletes all deployments and restores defaults. Enrollment and certificates are kept.')}</p>
          <rh-button variant="secondary" danger @click=${() => openReset(() => { location.hash = '#/'; })}>${tr('デモをリセット', 'Reset demo')}</rh-button></div>
        <div class="panel"><h3>${tr('デプロイモード', 'Deployment mode')}</h3><p class="small">${tr(`いまは ${info.mode} モードです。standalone モードと flightctl モードは画面から切り替えられます。`, `Currently ${info.mode} mode. You can switch between standalone and flightctl mode from the UI.`)}</p>
          <rh-button variant="secondary" @click=${() => go('#/mode')}>${tr('デプロイモードを開く', 'Open deployment mode')}</rh-button></div>
        <div class="panel"><h3>${tr('エンドポイント', 'Endpoints')}</h3><dl class="props">${Object.entries(info).map(([k, v]) => html`<dt>${k}</dt><dd class="mono small break">${v}</dd>`)}</dl></div>
      </div>`;
  },
};

// ---------------------------------------------------------------------------
// Deployment mode switch (vendor extension: the host helper runs deploy/uninstall.sh + deploy/up.sh)
// ---------------------------------------------------------------------------
const MODE_STEPS = () => [
  ['uninstall', tr('いまのモードを撤去', 'Remove the current mode')],
  ['vms', tr('エッジ VM を起動', 'Start the edge VMs')],
  ['up', tr('新しいモードを構築', 'Deploy the new mode')],
  ['ztp', tr('ゼロタッチ登録のデバイスを準備', 'Prepare zero-touch devices')],
  ['done', tr('完了', 'Done')],
];
const MODES = () => ({
  standalone: { title: tr('standalone モード', 'standalone mode'), tag: tr('既定', 'default'),
    d: tr('Margo 仕様を完全に再現するリファレンス構成です。デバイスの Margo 管理クライアントが、ワークロード管理 API で管理サーバーとやり取りし、アプリを自分でインストールします。ゼロタッチ登録とデバイスシミュレーターも使えます。',
      'The reference setup that reproduces the Margo specification in full: the Margo management client on each device talks to the management server over the Workload Management API and installs workloads itself. Zero-touch onboarding and the device simulator are available.') },
  flightctl: { title: tr('flightctl モード', 'flightctl mode'), tag: '',
    d: tr('既存のフリート管理ソフト（flightctl）を Margo 対応にする構成です。Margo ゲートウェイが上に立ち、デバイスでは flightctl エージェントだけが動きます。ゼロタッチ登録とデバイスシミュレーターは使えません。',
      'Makes an existing fleet manager (flightctl) Margo-conformant: the Margo gateway sits on top and only the flightctl agent runs on the devices. Zero-touch onboarding and the device simulator are not available.') },
});
const stripAnsi = s => (s || '').replace(/\x1b\[[0-9;]*m/g, '');
let modeWasRunning = false;

export const modePage = {
  poll: 3000,
  async load(_, prev) {
    try { return { m: await api('/mode-switch'), down: false }; }
    catch { return { m: prev?.m || null, down: true }; }   // the gateway is replaced during a switch
  },
  view({ m, down }, _, refresh) {
    if (!m) return html`${pageHeader(tr('デプロイモード', 'Deployment mode'), '')}<rh-alert state="warning"><h3 slot="header">${tr('管理サーバーに接続できません', 'The management server is unreachable')}</h3></rh-alert>`;
    const st = m.status;
    const running = !!m.pending || st?.state === 'running' || (down && modeWasRunning);
    if (running) modeWasRunning = true;
    // finished while this page was open: reload so every page follows the new mode
    if (modeWasRunning && !down && st?.state === 'done' && m.mode === st.to && env.mode !== m.mode) { location.reload(); }
    const start = async to => {
      const ok = await confirmBox(tr(`${MODES()[to].title}に切り替えますか？`, `Switch to ${MODES()[to].title}?`),
        tr('切り替えには 10〜20 分ほどかかります。すべてのデプロイを削除してから、管理サーバーとデバイスを新しいモードで作り直します。アプリのカタログ、証明書、デバイスの身元は残ります。途中で管理サーバーが再起動するので、しばらく接続が切れます。',
          'This takes about 10-20 minutes. Every deployment is removed, then the management server and the devices are rebuilt in the new mode. The catalog, certificates and device identities are kept. The management server restarts on the way, so the connection drops for a while.'),
        { ok: tr('切り替える', 'Switch'), danger: true });
      if (!ok) return;
      try { await api('/mode-switch', { method: 'POST', body: { mode: to } }); modeWasRunning = true; toast(tr('切り替えを開始しました', 'Mode switch started')); refresh(); }
      catch (e) { toast(tr('切り替えを開始できませんでした', 'Could not start the switch'), errorText(e), 'danger'); }
    };
    const stepIdx = st ? MODE_STEPS().findIndex(([k]) => k === st.step) : -1;
    return html`
      ${pageHeader(tr('デプロイモード', 'Deployment mode'), tr('デモ環境の構成を、standalone モードと flightctl モードの間で切り替えます。ホストでは deploy/uninstall.sh と deploy/up.sh が順に動きます。', 'Switches the demo between standalone and flightctl mode. On the host, deploy/uninstall.sh and deploy/up.sh run in turn.'))}
      ${!m.available ? html`<rh-alert state="info"><h3 slot="header">${tr('ホスト側の切り替えの仕組みが入っていません', 'The host-side helper is not installed')}</h3><p>${tr('ホストで deploy/mode-switch.sh install を実行してください（deploy/up.sh を実行すると入ります）。', 'Run deploy/mode-switch.sh install on the host (deploy/up.sh installs it).')}</p></rh-alert>` : nothing}
      <div class="grid cols-2" style="margin-top:16px">${['standalone', 'flightctl'].map(k => {
        const x = MODES()[k], cur = m.mode === k;
        return html`<div class="panel" style=${cur ? 'border:2px solid var(--blue)' : ''}><div class="panel-h"><h3>${x.title}</h3>
            ${x.tag ? html`<rh-tag compact variant="outline">${x.tag}</rh-tag>` : nothing}
            ${cur ? html`<rh-tag compact color="blue">${tr('使用中', 'current')}</rh-tag>` : nothing}</div>
          <p class="small">${x.d}</p>
          ${cur ? nothing : html`<rh-button ?disabled=${running || !m.available} @click=${() => start(k)}><rh-icon slot="icon" set="ui" icon="sync-alt"></rh-icon>${tr('このモードに切り替える', 'Switch to this mode')}</rh-button>`}</div>`;
      })}</div>
      ${st || running ? html`<div class="panel"><div class="panel-h"><h3>${running ? tr('切り替え中', 'Switching') : st.state === 'done' ? tr('前回の切り替え', 'Last switch') : tr('切り替えに失敗しました', 'The switch failed')}</h3>
          ${st ? html`<span class="small muted">${st.from || '—'} → ${st.to} · ${fmtTime(st.startedAt)}${st.finishedAt ? ` – ${fmtTime(st.finishedAt)}` : ''}</span>` : nothing}</div>
        ${down ? html`<rh-alert state="info" variant="inline"><h3 slot="header">${tr('管理サーバーを作り直しています', 'The management server is being rebuilt')}</h3><p>${tr('接続が戻ると、続きの進み具合を表示します。', 'Progress resumes once it is back.')}</p></rh-alert>` : nothing}
        ${st?.state === 'failed' ? html`<rh-alert state="danger" variant="inline"><h3 slot="header">${st.message}</h3><p>${tr('下のログを確認してください。ホストで deploy/mode-switch.sh status でも見られます。', 'See the log below, or run deploy/mode-switch.sh status on the host.')}</p></rh-alert>` : nothing}
        <ol class="steps-v">${MODE_STEPS().map(([k, l], i) => {
          const s = !st ? 'todo' : st.state === 'done' ? 'ok' : i < stepIdx ? 'ok' : i === stepIdx ? (st.state === 'failed' ? 'bad' : 'run') : 'todo';
          return html`<li class="mstep ${s}"><span class="step-n">${s === 'ok' ? '✓' : s === 'bad' ? '!' : i + 1}</span><span>${l}</span>${s === 'run' ? html`<rh-spinner size="sm"></rh-spinner>` : nothing}</li>`;
        })}</ol>
        ${m.log ? html`<pre class="mode-log">${stripAnsi(m.log)}</pre>` : nothing}</div>` : nothing}`;
  },
};
