// API playground: act as a Margo WFM Client and send real Workload Management
// API requests over mTLS to the WFM (through the gateway's playground endpoint).
import { html, nothing } from 'lit';
import { api, state, toast, errorText, pageHeader, specNote, code, editor, go } from '../lib.js';
import { tr } from '../i18n.js';

const CID = 'ui-playground';
const MANIFEST = 'application/vnd.margo.manifest.v1+json';

const profileBody = JSON.stringify({ characteristics: [
  { key: 'margo.org/deployment/compose', properties: {} },
  { key: 'margo.org/resource/cpu', properties: { cpus: [{ cores: 4, architecture: 'amd64' }] } },
  { key: 'margo.org/resource/memory', properties: { available: 8 } },
  { key: 'margo.org/resource/storage', properties: { available: 64 } },
  { key: 'margo.org/peripherals', properties: { peripherals: [] } },
  { key: 'margo.org/interfaces', properties: { interfaces: [{ type: 'ethernet' }] } },
] }, null, 2);

const PRESETS = () => [
  { group: tr('1. プロファイル', '1. Profiles'), items: [
    { id: 'prof-put', m: 'PUT', p: `/api/v1/profile/${CID}`, t: tr('プロファイルを報告', 'Report a profile'), body: profileBody,
      d: tr('このデバイス（仕様の用語では Workload Target）に何ができるかを報告します。報告する項目は、Compose のデプロイ技術の仕様が決めているものです。初回は 201、2 回目からは 200（内容を丸ごと置き換え）が返ります。報告すると、デプロイ画面のデプロイ先に表示されます。', 'Reports the capabilities of this Workload Target, using the characteristics the Compose deployment technology specification defines: 201 first, then 200 (atomic replace). The target then appears in the deploy wizard.'), ref: 'profiles' },
    { id: 'prof-dup', m: 'PUT', p: `/api/v1/profile/${CID}`, t: tr('キーの重複（422）', 'Duplicate keys (422)'), body: JSON.stringify({ characteristics: [{ key: 'margo.org/deployment/compose', properties: {} }, { key: 'margo.org/deployment/compose', properties: {} }] }, null, 2),
      d: tr('同じ項目（キー）を 2 回書くことはできません。こうした内容の誤りは 422 semantic-error になります。', 'Keys must be unique: 422 semantic-error.'), ref: 'problem-types#semantic-error' },
    { id: 'prof-child', m: 'PUT', p: `/api/v1/profile/${CID}%2Fchild-x`, t: tr('ゲートウェイより先に配下の機器を報告（404）', 'Child before parent (404)'), body: JSON.stringify({ characteristics: [] }, null, 2),
      d: tr('配下の機器の ID は「ゲートウェイ/機器名」です。URL では区切りの「/」を %2F に置き換えて送り、管理サーバーが元に戻します。配下の機器の能力は、ゲートウェイ本体の報告の後に送る必要があります。先に送ると 404 gateway-not-found になります。先に「プロファイルを削除」してから試してください。', 'A child is named gateway/child; in the route each "/" is percent-encoded as %2F and the server decodes it. Children must follow their parent; otherwise 404 gateway-not-found.'), ref: 'profiles §gateways' },
    { id: 'map-put', m: 'PUT', p: `/api/v1/profile/mapping/${CID}`, t: tr('独自の用語の対応付けを登録', 'Put a profile mapping'), body: JSON.stringify({ 'plc.memory': { key: 'margo.org/resource/memory', property: '$.available' } }, null, 2),
      d: tr('メーカー独自の項目名を、報告した能力の項目に対応付けます。property には JSONPath で場所を書きます。この API は仕様ではまだ「意図の説明」の段階で、正式な一部ではありません。', 'Maps own terms to reported characteristics. property is a JSONPath. This page of the specification documents intent only and is not official yet.'), ref: 'profile-mapping' },
    { id: 'prof-del', m: 'DELETE', p: `/api/v1/profile/${CID}`, t: tr('プロファイルを削除', 'Delete the profile'), d: tr('成功すると 204。もう一度送ると、もう無いので 404 workload-target-not-found。', '204, then 404 workload-target-not-found.'), ref: 'profiles' },
  ] },
  { group: tr('2. 指示の受け取り', '2. Desired state'), items: [
    { id: 'man', m: 'GET', p: '/api/v1/deployments', h: [['Accept', MANIFEST]], t: tr('指示書一覧（State Manifest）を取得', 'Get the State Manifest'),
      d: tr('このデバイス宛ての指示書一覧です。バージョン番号（manifestVersion）、ETag（中身の sha256）、Cache-Control を確認しましょう。返ってきた ETag とデプロイ ID は、次の送信で自動的に使われます。', 'Look at manifestVersion, ETag (sha256 of the body) and Cache-Control. ETag and ids are reused by the next presets.'), ref: 'desired-state §State Manifest' },
    { id: 'man-304', m: 'GET', p: '/api/v1/deployments', h: [['Accept', MANIFEST], ['If-None-Match', '{etag}']], t: tr('変更があるときだけ取得（304）', 'Conditional GET (304)'),
      d: tr('前回の ETag を付けて送ると、変化がなければ中身なしの「変更なし（304）」が返ります。定期的な確認の通信量を減らす仕組みです。', 'With the previous ETag, an unchanged manifest returns 304 with no body.'), ref: 'desired-state §caching' },
    { id: 'man-406', m: 'GET', p: '/api/v1/deployments', h: [['Accept', 'text/plain']], t: tr('受け取れない形式を指定（406）', 'Unsupported Accept (406)'),
      d: tr('指示書一覧の形式を受け取れないと伝えると、406 Not Acceptable が返ります。', 'Not accepting the manifest media type yields 406.'), ref: 'desired-state' },
    { id: 'yaml', m: 'GET', p: '{deploymentUrl}', t: tr('デプロイ指示書（YAML）を取得', 'Get an ApplicationDeployment YAML'),
      d: tr('一覧に載っている個別の指示書です。URL に中身の sha256 が入っているので内容は変わりません（Cache-Control: immutable）。デバイスは中身の sha256 が URL と一致するか確かめます。先にデプロイが必要です。', 'Content-addressed, immutable. The client verifies sha256 = digest. Requires a deployment to this client.'), ref: 'desired-state §ApplicationDeployment' },
    { id: 'yaml-gz', m: 'GET', p: '{deploymentUrl}', h: [['Accept-Encoding', 'gzip']], t: tr('gzip で取得', 'Get with gzip'), d: tr('Accept-Encoding: gzip を付けると圧縮して受け取れます（sha256 は展開した後の中身で計算します）。', 'Compressed transfer; the digest is over the decoded body.'), ref: 'desired-state' },
    { id: 'bundle', m: 'GET', p: '{bundleUrl}', t: tr('まとめて取得（tar.gz バンドル）', 'Get the bundle (tar.gz)'), d: tr('一覧のすべての指示書を 1 つの tar.gz にまとめたものです。初回や大きな更新のときに使います。', 'All referenced YAMLs in one tar.gz, for initial or large syncs.'), ref: 'desired-state §Deployment Bundle' },
    { id: 'yaml-404', m: 'GET', p: '/api/v1/deployments/{deploymentId}/sha256:0000000000000000000000000000000000000000000000000000000000000000', t: tr('存在しないダイジェスト（404）', 'Unknown digest (404)'), d: tr('デプロイ ID が正しくても、sha256 が違えば 404 deployment-not-found になります。', '404 deployment-not-found.'), ref: 'problem-types' },
  ] },
  { group: tr('3. 状態の報告', '3. Status'), items: [
    { id: 'status', m: 'POST', p: '/api/v1/deployments/{deploymentId}/status', t: tr('デプロイの状態を報告', 'Report deployment status'),
      body: '{status}', d: tr('デバイスは状態が変わるたびに報告します。どのデプロイ先の報告かを workloadTargetId に必ず書きます。初回は 201、2 回目からは 200。デプロイ画面の状態がこの値に変わります。', 'Report on every change, always naming the Workload Target in workloadTargetId: 201 then 200. The deployment page reflects it.'), ref: 'deployment-status' },
    { id: 'status-bad', m: 'POST', p: '/api/v1/deployments/{deploymentId}/status', t: tr('間違った状態を報告（422）', 'Invalid state (422)'),
      body: '{badstatus}', d: tr('仕様にない状態を送ると 422 になります。どの項目が間違っているかが、決まった書式（RFC 9457）で返ってきます。', 'Unknown state: 422 with field errors in RFC 9457 problem details.'), ref: 'problem-types' },
  ] },
  { group: tr('4. 本人確認と許可', '4. Authentication'), items: [
    { id: 'auth-none', m: 'GET', p: '/api/v1/deployments', h: [['Accept', MANIFEST]], ident: 'none', t: tr('クライアント証明書なし', 'No client certificate'), d: tr('証明書がないと、接続の最初の段階（TLS ハンドシェイク）で拒否されます。', 'Rejected in the TLS handshake (mutual TLS required).'), ref: 'api-requirements-and-security' },
    { id: 'auth-foreign', m: 'GET', p: '/api/v1/deployments', h: [['Accept', MANIFEST]], ident: 'foreign', t: tr('別の管理サーバー用の証明書', 'Certificate for another management server'), d: tr('同じ組織の証明書でも、この管理サーバー用（/margo/wfm/<wfm-id>/client/...）でなければ拒否されます。', 'Same trust domain but another management server\'s namespace: rejected.'), ref: 'wfm-identity-profile §Recognition' },
    { id: 'auth-rogue', m: 'GET', p: '/api/v1/deployments', h: [['Accept', MANIFEST]], ident: 'rogue', t: tr('信頼されない CA の証明書', 'Certificate from an untrusted CA'), d: tr('書かれた ID が正しくても、信頼する CA が発行した証明書でなければ拒否されます。', 'Correct SPIFFE ID but not chaining to the bundle: rejected.'), ref: 'svids §Validation' },
  ] },
];

let pgRefresh = () => {};
let pg = { preset: 'man', identity: 'client', method: 'GET', path: '/api/v1/deployments', headers: [['Accept', MANIFEST]], body: '', resp: null, busy: false, vars: {}, history: [] };

function subst(s) {
  const v = pg.vars;
  return (s || '').replace('{etag}', v.etag || '"<先に State Manifest を取得>"').replace('{deploymentUrl}', v.deploymentUrl || '/api/v1/deployments/<id>/<digest>')
    .replace('{bundleUrl}', v.bundleUrl || '/api/v1/bundles/<digest>').replace(/\{deploymentId\}/g, v.deploymentId || '<deploymentId>')
    .replace('{status}', JSON.stringify({ deploymentId: v.deploymentId || '<deploymentId>', workloadTargetId: CID, adoptedManifestVersion: v.manifestVersion || 1,
      status: { state: 'installed' }, components: (v.components || ['app']).map(n => ({ name: n, state: 'installed' })) }, null, 2))
    .replace('{badstatus}', JSON.stringify({ deploymentId: v.deploymentId || '<deploymentId>', workloadTargetId: CID, adoptedManifestVersion: v.manifestVersion || 1, status: { state: 'running' }, components: [] }, null, 2));
}

function choose(p) {
  pg.preset = p.id; pg.method = p.m; pg.path = subst(p.p); pg.headers = (p.h || []).map(([k, x]) => [k, subst(x)]);
  pg.body = p.body ? subst(p.body) : ''; pg.identity = p.ident || 'client'; pg.resp = null;
  state.rerender();
}

const HDR_WHY = () => ({
  etag: tr('中身の sha256。次回 If-None-Match に付けて送ると、変化の有無が分かる', 'strong ETag = sha256 of the body'),
  'cache-control': tr('一覧は毎回確認（no-cache）、指示書とバンドルは内容が変わらない（immutable）', 'manifest: private; content: immutable'),
  'content-type': tr('Margo で決められたデータ形式', 'Margo media type'),
  'retry-after': tr('この秒数が過ぎるまで、やり直してはいけない', 'do not retry before this'),
  vary: tr('要求の Accept / Accept-Encoding によって返す内容が変わる', 'response varies by these headers'),
  'content-encoding': tr('gzip 圧縮で転送', 'gzip transfer encoding'),
  location: tr('作成したデータの URL', 'created resource'),
});

async function send() {
  pg.busy = true; state.rerender();
  const headers = Object.fromEntries(pg.headers.filter(([k]) => k.trim()));
  try {
    const r = await api('/playground', { method: 'POST', body: { identity: pg.identity, method: pg.method, path: pg.path, headers, body: ['POST', 'PUT'].includes(pg.method) ? pg.body : '' } });
    pg.resp = r;
    // remember values for follow-up presets
    if (r.status === 200 && pg.path === '/api/v1/deployments' && r.body) {
      try {
        const m = JSON.parse(r.body);
        const etag = (r.headers.Etag || r.headers.ETag || [])[0];
        pg.vars = { ...pg.vars, etag, manifestVersion: m.manifestVersion };
        if (m.deployments?.length) pg.vars = { ...pg.vars, deploymentId: m.deployments[0].deploymentId, deploymentUrl: m.deployments[0].url };
        if (m.bundle) pg.vars.bundleUrl = m.bundle.url;
      } catch { /* */ }
    }
    if (r.status === 200 && pg.path.startsWith('/api/v1/deployments/') && r.body && !r.binary) {
      const comps = [...r.body.matchAll(/^\s+- name: (\S+)/gm)].map(x => x[1]);
      if (comps.length) pg.vars.components = comps;
    }
    pg.history = [{ m: pg.method, p: pg.path, s: r.status || 'TLS', at: new Date() }, ...pg.history].slice(0, 12);
  } catch (e) { toast(tr('送信できませんでした', 'Request failed'), errorText(e), 'danger'); }
  pg.busy = false; state.rerender(); pgRefresh();
}

export const page = {
  async load() {
    const [devs, deps] = await Promise.all([api('/devices'), api('/deployments')]);
    const v = devs.find(d => d.clientId === CID);
    return { c: v ? { client: v } : null, deps: deps.filter(d => d.clientId === CID && d.phase === 'active') };
  },
  view({ c, deps }, _, refresh) {
    pgRefresh = refresh;
    const r = pg.resp;
    const ct = r?.headers?.['Content-Type']?.[0] || '';
    const lang = ct.includes('json') ? 'json' : ct.includes('yaml') ? 'yaml' : '';
    const preset = PRESETS().flatMap(g => g.items).find(p => p.id === pg.preset);
    let body = r?.body || '';
    if (lang === 'json') { try { body = JSON.stringify(JSON.parse(body), null, 2); } catch { /* */ } }
    const why = HDR_WHY();
    return html`
      ${pageHeader(tr('API プレイグラウンド', 'API playground'),
        tr('ブラウザからデバイスになりきって、管理サーバーに本物の通信を送れます。仮想デバイス「ui-playground」は受け入れリストに登録済みなので、すぐに試せます。',
          'Act as a Margo management client and send real mutual-TLS requests to the Workload Management API. The virtual client "ui-playground" is in the accepted-client policy.'))}
      ${specNote(html`<p>${tr('おすすめの順番: ① 能力を報告 → ② アプリカタログから ui-playground へデプロイ → ③ 指示書一覧を取得 → ④ 指示書（YAML）やバンドルを取得 → ⑤ 状態を報告（デプロイ画面が「稼働中」に変わります）→ ⑥ もう一度一覧を取得して「変更なし（304）」を確認。「管理サーバーの設定」でメンテナンスモード（503）やアクセス回数の制限（429）をオンにして試すこともできます。',
        'Suggested flow: report a profile → deploy to ui-playground from the catalog → get the manifest → get YAML/bundle → report status → conditional GET (304). Maintenance (503) and rate limiting (429) can be tried here too.')}</p>`, ['management-interface-swagger', 'api-requirements-and-security'])}
      <div class="pg">
        <div class="panel" style="padding:12px">
          ${PRESETS().map(g => html`<div class="tiny muted" style="font-weight:600;margin:12px 10px 4px">${g.group}</div>
            ${g.items.map(p => html`<button class="preset ${pg.preset === p.id ? 'on' : ''}" @click=${() => choose(p)}><span class="m ${p.m}">${p.m}</span>${p.t}</button>`)}`)}
          <div style="padding:12px 10px 0;border-top:1px solid #eee;margin-top:12px" class="small">
            <b>${tr('仮想デバイスの状態', 'Virtual client')}</b>
            <div class="muted tiny">${c ? html`manifest v${c.client.manifestVersion} · ${tr('デプロイ', 'deployments')} ${deps.length}` : tr('まだ作成されていません（最初の送信で作成）', 'created on first request')}</div>
            ${!deps.length ? html`<p class="tiny"><a href="#/catalog">${tr('→ カタログから ui-playground へデプロイ', '→ Deploy to ui-playground from the catalog')}</a></p>` : deps.map(d => html`<div class="tiny"><a href=${'#/deployments/' + d.id}>${d.doc.metadata.name}</a></div>`)}
            ${c ? html`<rh-button variant="link" danger @click=${async () => { await api('/clients/' + CID, { method: 'DELETE' }); pg.vars = {}; toast(tr('仮想デバイスをリセットしました', 'Virtual client reset')); refresh(); }}>${tr('リセット', 'Reset')}</rh-button>` : nothing}
          </div>
        </div>
        <div>
          <div class="panel">
            ${preset ? html`<div class="row" style="margin-bottom:12px"><b class="grow">${preset.t}</b><span class="spec-ref">📘 ${preset.ref}</span></div><p class="small muted" style="margin-top:0">${preset.d}</p>` : nothing}
            <div class="reqline">
              <select .value=${pg.method} @change=${e => { pg.method = e.target.value; state.rerender(); }}>${['GET', 'PUT', 'POST', 'DELETE'].map(m => html`<option ?selected=${pg.method === m}>${m}</option>`)}</select>
              <input type="text" class="mono" .value=${pg.path} @input=${e => { pg.path = e.target.value; }}>
              <rh-button icon="play" icon-set="ui" ?disabled=${pg.busy} @click=${send}>${pg.busy ? tr('送信中…', 'Sending…') : tr('送信', 'Send')}</rh-button>
            </div>
            <div class="grid cols-2" style="margin-top:16px;gap:16px">
              <div><label class="field"><span class="lbl">${tr('送信に使う証明書', 'Client identity (mutual TLS certificate)')}</span>
                <select @change=${e => { pg.identity = e.target.value; state.rerender(); }}>
                  ${[['client', tr('ui-playground の正しい証明書', 'valid ui-playground certificate')], ['none', tr('証明書なし', 'no certificate')], ['foreign', tr('別の管理サーバー用の証明書', 'certificate for another management server')], ['rogue', tr('信頼されない CA が発行した証明書', 'certificate from an untrusted CA')]]
                    .map(([v, l]) => html`<option value=${v} ?selected=${pg.identity === v}>${l}</option>`)}</select></label>
                <b class="small">${tr('ヘッダー', 'Headers')}</b>
                ${pg.headers.map((h, i) => html`<div class="row" style="margin-top:6px;flex-wrap:nowrap"><input type="text" class="mono" style="max-width:170px" .value=${h[0]} @input=${e => { pg.headers[i][0] = e.target.value; }}>
                  <input type="text" class="mono" .value=${h[1]} @input=${e => { pg.headers[i][1] = e.target.value; }}>
                  <rh-button variant="link" @click=${() => { pg.headers.splice(i, 1); state.rerender(); }}>✕</rh-button></div>`)}
                <rh-button variant="link" icon="add-circle" icon-set="ui" @click=${() => { pg.headers.push(['', '']); state.rerender(); }}>${tr('ヘッダーを追加', 'Add header')}</rh-button></div>
              <div>${['POST', 'PUT'].includes(pg.method) ? html`<b class="small">${tr('送る内容（JSON）', 'Body (JSON)')}</b>${editor(pg.body, v => { pg.body = v; }, { rows: 12, label: 'body' })}` : html`<p class="small muted">${tr('GET / DELETE では送る内容はありません。', 'No body for GET / DELETE.')}</p>`}</div>
            </div>
          </div>
          ${r ? html`<div class="panel">
            <div class="row" style="gap:20px;align-items:flex-end">
              ${r.error ? html`<div class="status-big err">${tr('接続を拒否されました', 'Rejected')}</div>` : html`<div class="status-big s${String(r.status)[0]}">${r.status} <span style="font-size:1.1rem">${r.statusText}</span></div>`}
              <span class="small muted">${r.durationMs} ms${r.sizeBytes !== undefined ? ` · ${r.sizeBytes} bytes` : ''}${r.decoded ? ` · ${r.decoded}` : ''}</span>
              <span class="grow"></span><span class="tiny muted">${tr('送信に使った証明書', 'Sent as')}: <span class="mono">${r.identity}</span></span></div>
            ${r.error ? html`<div class="err-list" style="margin-top:12px">${r.error}</div>` : nothing}
            ${r.tls ? html`<p class="small">🔒 ${r.tls.version || ''} ${r.tls.cipherSuite || ''} · ${tr('相手（管理サーバー）の証明書の ID', 'Server SPIFFE ID')}: <span class="mono">${r.tls.serverSpiffeId || '—'}</span> (${tr('発行', 'issuer')}: ${r.tls.serverIssuer || '—'})</p>` : nothing}
            ${r.headers ? html`<h4>${tr('返ってきたヘッダー', 'Response headers')}</h4><table class="hdr-table">${Object.entries(r.headers).sort().map(([k, v]) => html`<tr><td>${k}</td><td class="mono small break">${v.join(', ')}</td><td class="why">${why[k.toLowerCase()] || ''}</td></tr>`)}</table>` : nothing}
            ${body ? html`<h4 style="margin-top:16px">${tr('返ってきた内容', 'Response body')}</h4>${code(body, lang, { title: ct || 'body' })}` : nothing}
          </div>` : nothing}
          ${pg.history.length ? html`<div class="panel"><h4>${tr('送信履歴', 'History')}</h4>${pg.history.map(h => html`<div class="row small mono" style="padding:2px 0"><span class="m ${h.m}">${h.m}</span><span class="grow break">${h.p}</span><b>${h.s}</b><span class="tiny muted">${h.at.toLocaleTimeString()}</span></div>`)}</div>` : nothing}
        </div>
      </div>`;
  },
};
