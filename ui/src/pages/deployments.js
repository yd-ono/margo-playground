import { html, nothing } from 'lit';
import { api, state, toast, errorText, stateTag, ago, fmtTime, code, json, profileKeyTag, go, empty, shortDigest, pageHeader, specNote,
  seg, editor, lifecycle, donut, stateColors, stateLabel, STATES, confirmBox, reasonText, isFctl } from '../lib.js';
import { tr } from '../i18n.js';
import { paramForm, initialValues, validateAll, coerce } from './params.js';

let listFilter = '';

const sbTag = d => !isFctl() ? (d.workloadTargetId.includes('/') ? html`<rh-tag color="purple" variant="outline" compact>${tr('ゲートウェイに任せています', 'delegated to gateway')}</rh-tag>` : nothing) :
  d.southbound?.error ? html`<rh-tag color="red" compact title=${d.southbound.error}>${tr('flightctl への反映待ち', 'flightctl withheld')}</rh-tag>` :
  d.southbound?.synced ? html`<rh-tag color="blue" variant="outline" compact>flightctl ✓</rh-tag>` : html`<rh-tag compact>${tr('反映待ち', 'pending')}</rh-tag>`;

export const listPage = {
  poll: 4000,
  async load() {
    const [deps, cat] = await Promise.all([api('/deployments'), api('/catalog').catch(() => [])]);
    const icons = Object.fromEntries(cat.map(a => [a.repository, a.icon]));
    return { deps, icons };
  },
  view({ deps, icons }) {
    const st = d => d.phase === 'deleting' && !d.status ? 'removing' : d.status?.status?.state || 'reporting';
    const counts = {};
    deps.forEach(d => { counts[st(d)] = (counts[st(d)] || 0) + 1; });
    const shown = deps.filter(d => !listFilter || st(d) === listFilter).sort((a, b) => (b.createdAt || '').localeCompare(a.createdAt || ''));
    return html`
      ${pageHeader(tr('デプロイメント', 'Deployments'),
        tr('デバイスへのデプロイの一覧です。表示している状態は、各デバイスから報告されたものです。',
          'ApplicationDeployments managed by the management server; the state is what the device\'s management client reported via the Deployment Status API.'),
        html`<rh-button icon="catalog" icon-set="ui" @click=${() => go('#/catalog')}>${tr('カタログからデプロイ', 'Deploy from catalog')}</rh-button>`)}
      ${!deps.length ? html`<div class="panel">${empty(tr('まだデプロイメントはありません。', 'No deployments yet.'), html`<rh-button @click=${() => go('#/catalog')}>${tr('カタログを開く', 'Open the catalog')}</rh-button>`)}</div>` : html`
      <div class="panel" style="display:flex;gap:32px;align-items:center;flex-wrap:wrap">
        ${donut(Object.keys(STATES).map(s => ({ label: stateLabel(s), value: counts[s] || 0, color: stateColors[s] })), 120, tr('件', 'total'))}
        <div class="grow"><h4 style="margin:0 0 8px">${tr('状態で絞り込む', 'Filter by state')}</h4>
          <div class="chips"><button class="chip ${!listFilter ? 'on' : ''}" @click=${() => { listFilter = ''; state.rerender(); }}>${tr('すべて', 'All')} (${deps.length})</button>
            ${Object.keys(STATES).filter(s => counts[s]).map(s => html`<button class="chip ${listFilter === s ? 'on' : ''}" @click=${() => { listFilter = s; state.rerender(); }}>
              <span class="legend"><span><span class="sw" style="background:${stateColors[s]}"></span>${stateLabel(s)} (${counts[s]})</span></span></button>`)}</div></div>
      </div>
      <div class="grid cols-3">${shown.map(d => html`<div class="card click" @click=${() => go('#/deployments/' + d.id)}>
        <div class="head">${icons[d.repository] ? html`<img class="app-icon" src=${icons[d.repository]} alt="">` : nothing}
          <div class="grow" style="min-width:0"><div class="name">${d.doc?.metadata?.name}</div><div class="small muted">${d.appId} · v${d.version} · rev ${d.revision}</div></div>
          ${profileKeyTag(d.profileKey)}</div>
        ${lifecycle(d.status?.status?.state, d.phase)}
        ${d.status?.status?.error?.code ? html`<div class="small" style="color:#b1380b"><b>[${d.status.status.error.code}]</b> ${d.status.status.error.message}</div>` : nothing}
        <div class="statline"><span><rh-icon set="ui" icon="server"></rh-icon> <b class="mono">${d.workloadTargetId}</b>${d.status?.workloadTargetId && d.status.workloadTargetId !== d.workloadTargetId ? html` → <b class="mono">${d.status.workloadTargetId}</b>` : nothing}</span></div>
        <div class="row small">${(d.status?.components || []).map(c => html`<span class="kv-chip" title=${c.state}><span class="status-dot ${c.state === 'installed' ? 'ok' : c.state === 'failed' ? 'bad' : 'warn'}"></span>${c.name}</span>`)}</div>
        <div class="foot">${stateTag(d.phase === 'deleting' && !d.status ? 'removing' : d.status?.status?.state, { compact: true })}${sbTag(d)}
          <span class="tiny muted grow" style="text-align:right">${d.status ? `adopted v${d.status.adoptedManifestVersion} · ` : ''}${ago(d.statusAt?.startsWith('0001') ? d.updatedAt : d.statusAt)}</span></div>
      </div>`)}</div>`}`;
  },
};

// ---------------------------------------------------------------------------
let edit = null;
let cfgView = 'form';
let editTimer = null;

export const detailPage = {
  poll: 4000,
  pausePoll: () => !!edit,
  async load([id]) {
    const r = await api('/deployments/' + id);
    const d = r.deployment;
    let pkg = null;
    try { pkg = await api('/catalog/' + d.repository); } catch { /* package removed */ }
    let client = null;
    try { client = await api('/clients/' + d.clientId); } catch { /* */ }
    return { ...r, pkg, client };
  },
  view({ deployment: d, flightctlApplications: fapps, flightctlUpdate: fup, portConflicts: pcs, pkg, client }, [id], refresh) {
    const doc = d.doc;
    const desc = pkg?.versions?.[d.version]?.description;
    const man = client?.manifest;
    const inManifest = man?.deployments?.find(x => x.deploymentId === d.id);
    const err = d.status?.status?.error;
    const fspec = (client?.flightctlDevice?.spec?.applications || []).filter(a => (d.southbound?.apps || []).includes(a.name));
    return html`
      <nav class="breadcrumb"><a href="#/deployments">${tr('デプロイメント', 'Deployments')}</a><span class="sep">›</span>${doc.metadata.name}</nav>
      <div class="page-header"><div class="grow"><h1>${doc.metadata.name}</h1>
        <div class="row">${stateTag(d.status?.status?.state)} ${profileKeyTag(d.profileKey)}
          <rh-tag variant="outline" compact>${d.appId} ${d.version}</rh-tag><rh-tag variant="outline" compact>revision ${d.revision}</rh-tag>
          <span class="mono tiny muted">${d.id}</span></div></div>
        ${d.phase === 'active' ? html`<div class="row">
          <rh-button icon="terminal" icon-set="ui" @click=${() => go(`#/terminal/${d.clientId}?dep=${d.id}`)}>${tr('デバイスで動作を確かめる', 'Check on the device')}</rh-button>
          <rh-button variant="secondary" icon="edit" icon-set="ui" @click=${() => { edit = { version: d.version, values: initialValues(desc || { parameters: {} }, d.userValues), errors: {}, yaml: d.yaml, yamlDirty: false, preview: null, key: '' }; state.rerender(); }}>${tr('設定変更 / アップグレード', 'Reconfigure / upgrade')}</rh-button>
          <rh-button variant="secondary" danger icon="trash" icon-set="ui" @click=${() => remove(d)}>${tr('削除', 'Delete')}</rh-button></div>` :
          d.phase === 'deleted' ? html`<rh-button variant="secondary" @click=${() => remove(d)}>${tr('記録を消す', 'Purge record')}</rh-button>` : nothing}
      </div>

      <div class="panel">
        <div class="grid cols-2" style="align-items:center">
          <div>${lifecycle(d.status?.status?.state, d.phase, true)}</div>
          <dl class="props">
            <dt>${tr('デプロイ先', 'Target')}</dt><dd class="mono">${d.workloadTargetId}${d.status?.workloadTargetId && d.status.workloadTargetId !== d.workloadTargetId ? html` → <b>${d.status.workloadTargetId}</b>` : nothing}</dd>
            <dt>${tr('クライアント', 'Client')}</dt><dd><a href=${'#/devices/' + d.clientId}>${d.clientId}</a></dd>
            <dt>${tr('最終報告', 'Last report')}</dt><dd>${fmtTime(d.statusAt)} <span class="small muted">(adoptedManifestVersion ${d.status?.adoptedManifestVersion ?? '—'})</span></dd>
          </dl>
        </div>
        ${err?.code ? html`<rh-alert state="danger" style="margin-top:16px"><h3 slot="header">${tr('エラー報告', 'Error reported')}: ${err.code}</h3>
          <p>${err.message}</p><p class="small">source: <span class="mono">${err.source}</span> · ${errHelp(err.code)}</p></rh-alert>` : nothing}
        ${pcs?.length && d.status?.status?.state !== 'installed' ? html`<rh-alert state="danger" style="margin-top:12px"><h3 slot="header">${tr('原因: ポートがすでに使われています', 'Cause: host port already in use')}</h3>
          ${pcs.map(c => html`<p>${tr(`ポート ${c.port}（${c.parameter}）は、同じデバイスのデプロイ「${c.deployment}」が使っています。`, `Port ${c.port} (${c.parameter}) is already used by "${c.deployment}" on the same device.`)}
            <a href=${'#/deployments/' + c.deploymentId}>${tr('そのデプロイを開く', 'Open it')}</a></p>`)}
          <p class="small">${tr('ポートはインストール後に変更できない項目です。このデプロイを削除し、空いているポートを指定してデプロイし直してください。', 'Ports are immutable: delete this deployment and deploy again with a free port.')}</p></rh-alert>` : nothing}
        ${fup?.error && d.phase === 'active' && d.status?.status?.state !== 'installed' ? html`<rh-alert state="warning" style="margin-top:12px"><h3 slot="header">${tr('flightctl がデバイスへの適用に失敗し、元に戻しました', 'flightctl failed to apply the device update and rolled back')}</h3>
          <p class="small mono">${fup.error}</p>
          <p class="small">${tr('flightctl はデバイスの設定をまとめて適用するため、失敗したデプロイが残っていると、このデバイスへの以降の変更も適用されません。原因を取り除くか、このデプロイを削除してください。', 'flightctl applies the device spec as a whole: while this deployment remains, later changes to this device are not applied either. Fix the cause or delete this deployment.')}</p></rh-alert>` : nothing}
      </div>

      ${edit ? editPanel(d, pkg, refresh) : nothing}

      <rh-tabs>
        <rh-tab slot="tab">${tr('状態', 'Status')}</rh-tab>
        <rh-tab-panel>
          ${specNote(html`<p>${tr('デバイスは状態が変わるたびに POST /api/v1/deployments/{id}/status で報告します。アプリ全体の状態は、部品（コンポーネント）ごとの状態から決まります。adoptedManifestVersion は、デバイスが実行している指示書一覧のバージョンです。workloadTargetId は、どのデプロイ先（仕様の用語では Workload Target）についての報告かを示す必須の項目で、ゲートウェイは配下の機器を「ゲートウェイ/機器名」で書きます。',
            'The device client reports every change with POST /api/v1/deployments/{id}/status. The overall state aggregates component states; adoptedManifestVersion is the manifest version the client adopted. The required workloadTargetId names the Workload Target hosting the deployment; a see-thru gateway writes a child as gateway/child.')}</p>`, ['deployment-status'])}
          <div class="grid cols-2">
          <div class="panel"><h4>${tr('コンポーネント', 'Components')}</h4>
            ${d.status ? html`<table class="simple"><thead><tr><th>${tr('コンポーネント', 'Component')}</th><th>${tr('状態', 'State')}</th><th>${tr('エラー', 'Error')}</th></tr></thead><tbody>
              ${d.status.components.map(c => html`<tr><td><b>${c.name}</b></td><td>${stateTag(c.state, { compact: true })}</td><td class="small">${c.error?.code ? `[${c.error.code}] ${c.error.message}` : '—'}</td></tr>`)}</tbody></table>
              <details style="margin-top:12px"><summary class="small">${tr('報告された内容（JSON）', 'Reported Deployment Status (JSON)')}</summary>${json(d.status, { title: 'DeploymentStatus' })}</details>`
              : html`<p class="muted">${tr('まだ報告がありません。デバイスが次に指示を確認しに来たときに、このデプロイを受け取ります。', 'No status yet — the client adopts it at its next State Manifest poll.')}</p>`}
          </div>
          <div class="panel"><h4>${tr('状態の履歴', 'Status history')}</h4>
            ${!d.statusHistory?.length ? html`<p class="muted">—</p>` : html`<div class="timeline">${d.statusHistory.slice().reverse().slice(0, 30).map(h => html`<div class="t ${h.state}">
              <div class="row">${stateTag(h.state, { compact: true })}<span class="small">adopted v${h.adoptedManifestVersion}</span><span class="tiny muted">${fmtTime(h.at)}</span></div>
              <div class="tiny mono">${h.components}${h.workloadTargetId ? ` · ${h.workloadTargetId}` : ''}</div>${h.error ? html`<div class="tiny" style="color:#b1380b">${h.error}</div>` : nothing}</div>`)}</div>`}
          </div></div></rh-tab-panel>

        <rh-tab slot="tab">${tr('設定内容と YAML', 'Configuration & YAML')}</rh-tab>
        <rh-tab-panel>
          <div class="row" style="margin-bottom:16px">${seg([['form', tr('設定値を表示', 'Parameters'), 'list'], ['yaml', 'ApplicationDeployment YAML', 'file-code']], cfgView, v => { cfgView = v; state.rerender(); })}</div>
          ${cfgView === 'yaml' ? html`<p class="small muted">${tr('デバイスが GET /api/v1/deployments/{id}/{digest} で受け取る実際の内容です。この内容の sha256 がダイジェストです。', 'Exact bytes served at GET /api/v1/deployments/{id}/{digest}; their sha256 is the digest.')}</p>
            ${code(d.yaml, 'yaml', { title: 'ApplicationDeployment', meta: d.digest })}` : html`
            <div class="panel" style="padding:0"><table class="simple"><thead><tr><th>${tr('設定項目（パラメータ）', 'Parameter')}</th><th>${tr('値', 'Value')}</th><th>${tr('渡し先', 'Targets')}</th></tr></thead><tbody>
            ${Object.entries(doc.spec.parameters || {}).map(([k, p]) => html`<tr><td class="mono">${k}</td><td class="mono"><b>${JSON.stringify(p.value)}</b></td>
              <td class="small">${p.targets.map(t => html`<div><span class="mono">${t.pointer}</span> → ${t.components.join(', ')}</div>`)}</td></tr>`)}
            </tbody></table></div>
            <div class="panel"><h4>${tr('コンポーネント', 'Components')}</h4><div class="flow">${doc.spec.deploymentProfile.components.map((c, j) => html`${j ? html`<div class="arr">→</div>` : nothing}
              <div class="node"><b>${c.name}</b><div class="mono tiny break">${c.properties.repository}</div><div class="tiny muted">revision ${c.properties.revision}</div></div>`)}</div></div>`}
        </rh-tab-panel>

        <rh-tab slot="tab">${tr('デバイスへの届け方（State Manifest）', 'Desired state')}</rh-tab>
        <rh-tab-panel>
          ${specNote(html`<p>${tr('管理サーバーは、デバイスの管理クライアントごとに 1 つの「指示書一覧（State Manifest）」を公開します。ゲートウェイは、配下の機器の分もまとめて 1 つの一覧で受け取ります。デプロイが追加・変更・削除されるたびにバージョンが上がり、各指示書は「ID + ダイジェスト」の URL で示されます。削除は、一覧から消すことでデバイスに伝わります。',
            'The management server publishes one State Manifest per client. Each change increases manifestVersion; deployments are referenced by id + digest. Removal is signalled by absence.')}</p>`, ['desired-state §State Manifest'])}
          <div class="grid cols-2"><div class="panel"><dl class="props">
            <dt>${tr('現在のダイジェスト', 'Current digest')}</dt><dd class="mono small break">${d.digest}</dd>
            <dt>${tr('取得先 URL', 'Content URL')}</dt><dd class="mono small break">/api/v1/deployments/${d.id}/${d.digest}</dd>
            <dt>${tr('一覧に載っている', 'In current manifest')}</dt><dd>${inManifest ? html`<rh-tag color="green" compact>${tr('はい', 'yes')}</rh-tag> manifestVersion ${man.manifestVersion}` : html`<rh-tag compact>${tr('いいえ', 'no')}</rh-tag> ${d.phase !== 'active' ? tr('（一覧から外したので、デバイスが 削除中 → 削除済み と進めます）', '(removed from desired state)') : ''}`}</dd>
            <dt>${tr('すべてのバージョン', 'All revisions')}</dt><dd class="mono tiny">${(d.digests || []).map((x, i) => html`<div>rev ${i + 1}: ${x}</div>`)}</dd>
            <dt>${tr('デプロイ先の判定', 'Placement')}</dt><dd class="small">${reasonText(d.placement?.summary) || '—'}</dd>
          </dl><p style="margin-top:16px"><a href="#/playground">${tr('→ API プレイグラウンドで実際に GET してみる', '→ Try the GET in the API playground')}</a></p></div>
          <div>${man ? json(man, { title: 'State Manifest', meta: `${d.clientId} · ETag ${client?.client?.manifestEtag || ''}` }) : nothing}</div></div>
        </rh-tab-panel>

        ${!isFctl() ? html`<rh-tab slot="tab">${tr('デバイスでのインストール', 'On the device')}</rh-tab>
        <rh-tab-panel>${devicePanel(d)}</rh-tab-panel>` : html`
        <rh-tab slot="tab">${tr('裏側の flightctl での表現', 'South-bound (flightctl)')}</rh-tab>
        <rh-tab-panel>
          ${specNote(html`<p>${tr('デバイスで動くのは flightctl エージェントだけです。Margo ゲートウェイが、デバイスの Margo クライアントの役割を代わりに務めます。デプロイ指示書を flightctl のアプリ設定に変換して届け、flightctl エージェントが報告するアプリの状態を Margo の状態に変換して記録します。左が Margo、右が flightctl での書き方です。',
            'Only the flightctl agent runs on the device. The Margo Gateway plays its management-client role: it translates the ApplicationDeployment into flightctl applications and maps the agent\'s application status back to Margo deployment states. Left: Margo, right: flightctl.')}</p>`)}
          <div class="panel"><h4>${tr('状態の対応（flightctl → Margo）', 'Status mapping (flightctl → Margo)')}</h4>
            <table class="simple"><thead><tr><th>flightctl</th><th>Margo</th></tr></thead><tbody>
            <tr><td class="mono small">${tr('（設定を渡す前）', '(not yet handed over)')}</td><td>pending</td></tr>
            <tr><td class="mono small">Preparing / Starting</td><td>installing</td></tr>
            <tr><td class="mono small">Running / Completed</td><td>installed</td></tr>
            <tr><td class="mono small">Error / Stopped</td><td>failed (CONTAINER_EXITED)</td></tr>
            <tr><td class="mono small">${tr('設定から外れた後、アプリが残っている / 消えた', 'removed from the spec: still present / gone')}</td><td>removing / removed</td></tr></tbody></table></div>
          <div class="panel"><dl class="props">
            <dt>${tr('方式', 'Mode')}</dt><dd>${tr('flightctl のアプリ設定に変換', 'Translated to flightctl device applications')}</dd>
            <dt>${tr('採用したバージョンとして報告する manifestVersion', 'manifestVersion reported as adopted')}</dt><dd>${d.southbound?.manifestVersion || '—'}</dd>
            <dt>${tr('flightctl デバイス', 'flightctl device')}</dt><dd class="mono small">${d.southbound?.device || '—'}</dd>
            <dt>${tr('アプリケーション名', 'Applications')}</dt><dd class="mono small">${(d.southbound?.apps || []).join(', ') || '—'}</dd>
            <dt>${tr('同期', 'Synced')}</dt><dd>${d.southbound?.synced ? tr('済み', 'yes') : tr('未', 'no')} ${d.southbound?.error ? html`<span style="color:#b1380b">${d.southbound.error}</span>` : nothing} <span class="small muted">${fmtTime(d.southbound?.syncedAt)}</span></dd>
          </dl></div>
          <div class="grid cols-2">${code(d.yaml, 'yaml', { title: 'Margo ApplicationDeployment' })}
            <div>${fspec.length ? json(fspec, { title: 'flightctl device spec.applications' }) : html`<div class="panel muted small">${tr('flightctl 側の設定はありません（反映待ちか、ゲートウェイが保留しています）。', 'No flightctl applications (pending or withheld).')}</div>`}
              ${fapps?.length ? html`<div style="margin-top:16px">${json(fapps, { title: 'flightctl agent status' })}</div>` : nothing}</div></div>
        </rh-tab-panel>`}
      </rh-tabs>`;
  },
};

// standalone: what the WFM client does with this ApplicationDeployment
const appName = (id, comp) => `m-${id.slice(0, 8)}-${comp}`.toLowerCase().replace(/[^a-z0-9._-]/g, '-');
function devicePanel(d) {
  const prof = d.doc?.spec?.deploymentProfile || {};
  const helm = prof.key === 'margo.org/deployment/helm';
  const delegated = d.workloadTargetId.includes('/');
  return html`${specNote(html`<p>${tr('この構成ではフリート管理ソフトを使いません。デバイスの Margo クライアントが指示書を取りに来て、書かれた部品を順番に自分でインストールし（Compose は podman、Helm はクラスタの helm）、その結果を Deployment Status で報告します。1 つのアプリが失敗しても、ほかのアプリには影響しません。',
      'There is no fleet manager in this mode. The management client on the device fetches this document, installs its components in order itself (Compose through podman, Helm through helm) and reports the outcome with Deployment Status. A failing app does not affect the others.')}</p>`,
      ['desired-state', 'deployment-status'], tr('Margo だけで動かす構成', 'Margo-only mode'))}
    <div class="panel"><dl class="props">
      <dt>${tr('インストールする側', 'Installed by')}</dt><dd>${delegated ? tr(`ゲートウェイ ${d.clientId} の Margo クライアント（配下の機器 ${d.workloadTargetId}）`, `gateway client ${d.clientId} (child ${d.workloadTargetId})`) : tr(`${d.clientId} の Margo クライアント`, `management client of ${d.clientId}`)}</dd>
      <dt>${tr('方式', 'Technology')}</dt><dd>${profileKeyTag(prof.key)}</dd>
      ${(prof.components || []).map((c, i) => html`<dt>${tr(`部品 ${i + 1}`, `Component ${i + 1}`)}: ${c.name}</dt><dd class="small">
        ${helm ? html`helm release <span class="mono">${appName(d.id, c.name)}</span> · namespace <span class="mono">margo-${d.id.slice(0, 8)}</span>`
          : delegated ? html`compose project <span class="mono">child-…-${d.id.slice(0, 8)}-${c.name}</span>` : html`compose project <span class="mono">${appName(d.id, c.name)}</span>`}
        <div class="tiny muted mono">${c.properties?.repository} @ ${c.properties?.revision}${c.properties?.wait === false ? '' : ` · wait ${c.properties?.timeout || ''}`}</div></dd>`)}
      <dt>${tr('実機で確かめる', 'Check on the device')}</dt><dd><a href=${`#/terminal/${d.clientId}?dep=${d.id}`}>${tr('ターミナルを開いて確認コマンドを実行 →', 'Open the terminal and run the checks →')}</a></dd>
    </dl></div>
    <div class="grid cols-2">${code(d.yaml, 'yaml', { title: 'Margo ApplicationDeployment' })}${json(d.status || {}, { title: 'Deployment Status', meta: tr('デバイスからの最新の報告', 'latest report from the device') })}</div>`;
}

function errHelp(code) {
  return {
    '101': tr('コード 101: 指定された機器がゲートウェイの配下にありません', 'Reserved 101: unknown child of the gateway'),
    '102': tr('コード 102: 配下の機器と通信できません', 'Reserved 102: child not reachable'),
    '103': tr('コード 103: ゲートウェイがおまかせデプロイに対応していません', 'Reserved 103: autonomous placement unsupported'),
    'PLACEMENT_CONSTRAINTS_NOT_SATISFIED': tr('デバイス自身が条件を確かめ、満たしていないため拒否しました', 'The device evaluated the placement constraints and rejected it'),
  }[code] || '';
}

function scheduleEditPreview(d, desc) {
  const body = { version: edit.version, values: coerce(desc, edit.values) };
  const key = JSON.stringify(body);
  if (key === edit.key) return;
  edit.key = key;
  clearTimeout(editTimer);
  editTimer = setTimeout(async () => {
    try {
      const r = await api(`/deployments/${d.id}?dryRun=true`, { method: 'PUT', body });
      if (edit && edit.key === key) edit.preview = { yaml: r.yaml, digest: r.digest, revision: r.revision, same: r.digest === d.digest };
    } catch (e) { if (edit && edit.key === key) edit.preview = { error: errorText(e) }; }
    state.rerender();
  }, 350);
}

function editPanel(d, pkg, refresh) {
  const versions = pkg ? Object.keys(pkg.versions).sort().reverse() : [];
  const desc = pkg?.versions?.[edit.version]?.description;
  if (!desc) return html`<rh-alert state="warning"><p>${tr('アプリのパッケージが見つかりません。', 'Application package no longer available.')}</p></rh-alert>`;
  if (!edit.mode) edit.mode = 'form';
  if (edit.mode === 'form') scheduleEditPreview(d, desc);
  const apply = async () => {
    edit.errors = validateAll(desc, edit.values);
    if (Object.keys(edit.errors).length) { state.rerender(); return; }
    try {
      const r = await api('/deployments/' + d.id, { method: 'PUT', body: { version: edit.version, values: coerce(desc, edit.values) } });
      toast(tr('デプロイを更新しました', 'Deployment updated'), `revision ${r.revision} · ${shortDigest(r.digest)}`);
      edit = null; refresh();
    } catch (e) {
      if (e.fields) for (const f of e.fields) edit.errors[f.field.replace('values.', '')] = f.message;
      toast(tr('更新が拒否されました', 'Update rejected'), errorText(e), 'danger'); state.rerender();
    }
  };
  const fromYAML = async () => {
    try {
      const r = await api('/deployments/yaml', { method: 'POST', body: { yaml: edit.yaml, mode: 'parse' } });
      if (r.request.workloadTargetId !== d.workloadTargetId) toast(tr('デプロイ先は変更できません', 'The target cannot be changed'), tr('metadata.workloadTargetId を書き換えても反映されません', 'metadata.workloadTargetId changes are ignored'), 'warning');
      edit.version = r.request.version; edit.values = initialValues(pkg.versions[r.request.version].description, r.request.values);
      edit.yamlErrors = null; edit.yamlWarnings = r.warnings; edit.yamlDirty = false; edit.mode = 'form'; edit.key = '';
      state.rerender(); return true;
    } catch (e) { edit.yamlErrors = { msg: e.message, fields: e.fields }; state.rerender(); return false; }
  };
  return html`<div class="panel" style="border-color:var(--blue);box-shadow:0 0 0 3px #bee1f4">
    <div class="panel-h"><h3>${tr('設定変更 / アップグレード', 'Reconfigure or upgrade')}</h3>
      ${seg([['form', tr('フォーム', 'Form'), 'list'], ['yaml', 'YAML', 'file-code']], edit.mode, async m => {
        if (m === 'yaml') { edit.yaml = edit.preview?.yaml || d.yaml; edit.yamlDirty = false; edit.mode = 'yaml'; state.rerender(); }
        else if (!edit.yamlDirty || await fromYAML()) { edit.mode = 'form'; state.rerender(); }
      })}</div>
    <p class="small muted">${tr('変更すると新しいバージョン（リビジョン）の指示書ができ、指示書一覧のバージョンも上がります。immutable の項目は変更できません。',
      'A change creates a new revision (new digest) and a new State Manifest version. Immutable parameters are locked.')}</p>
    ${edit.mode === 'form' ? html`<div class="grid cols-2"><div>
      <label class="field"><span class="lbl">${tr('アプリのバージョン', 'Application version')}</span><select style="max-width:240px" @change=${e => { edit.version = e.target.value; state.rerender(); }}>
        ${versions.map(v => html`<option ?selected=${v === edit.version}>${v}${v === d.version ? tr('（現在）', ' (current)') : ''}</option>`)}</select></label>
      ${paramForm(desc, edit.values, edit.errors, (n, v) => { edit.values[n] = v; delete edit.errors[n]; state.rerender(); }, { lockImmutable: true })}</div>
      <div>${edit.preview?.error ? html`<div class="err-list">${edit.preview.error}</div>` : nothing}
        ${edit.preview?.yaml ? html`<div class="preview-h"><b>${edit.preview.same ? tr('変更なし（同じダイジェスト）', 'No change (same digest)') : tr(`新しいリビジョン ${edit.preview.revision}`, `New revision ${edit.preview.revision}`)}</b></div>
          ${code(edit.preview.yaml, 'yaml', { title: tr('更新後のデプロイ指示書', 'Updated ApplicationDeployment'), meta: edit.preview.digest })}` : nothing}</div></div>`
      : html`${edit.yamlErrors ? html`<div class="err-list"><b>${edit.yamlErrors.msg}</b>${edit.yamlErrors.fields?.length ? html`<ul>${edit.yamlErrors.fields.map(f => html`<li><code>${f.field}</code>: ${f.message}</li>`)}</ul>` : nothing}</div>` : nothing}
        ${editor(edit.yaml, v => { edit.yaml = v; if (!edit.yamlDirty) { edit.yamlDirty = true; state.rerender(); } }, { rows: 18, invalid: !!edit.yamlErrors })}
        <p class="tiny muted">${tr('変更できるのは、spec.parameters の value と、metadata.labels の margo.org/application-version（アプリのバージョン）です。', 'Edit spec.parameters values or margo.org/application-version.')}</p>`}
    <div class="row end" style="margin-top:12px"><rh-button variant="tertiary" @click=${() => { edit = null; state.rerender(); }}>${tr('キャンセル', 'Cancel')}</rh-button>
      ${edit.mode === 'yaml' ? html`<rh-button variant="secondary" @click=${fromYAML}>${tr('チェックしてフォームに反映', 'Validate & sync')}</rh-button>` : nothing}
      <rh-button ?disabled=${edit.mode === 'yaml' && edit.yamlDirty} @click=${apply}>${tr('適用する', 'Apply')}</rh-button></div></div>`;
}

async function remove(d) {
  const active = d.phase === 'active';
  const ok = await confirmBox(active ? tr('デプロイを削除しますか？', 'Remove this deployment?') : tr('記録を消去しますか？', 'Purge this record?'),
    active ? tr(`${d.doc.metadata.name} を ${d.workloadTargetId} への指示から外します。指示書一覧から消えるので、デバイスがアプリを削除し「削除中 → 削除済み」と報告します。`,
      `${d.doc.metadata.name} is removed from the desired state of ${d.workloadTargetId}; the client reports removing → removed.`) : '',
    { ok: tr('削除', 'Delete'), danger: true });
  if (!ok) return;
  try {
    await api('/deployments/' + d.id, { method: 'DELETE' });
    toast(active ? tr('デバイスへの指示から削除しました', 'Removed from the desired state') : tr('記録を消去しました', 'Record purged'));
    if (!active) go('#/deployments');
  } catch (e) { toast(tr('削除に失敗しました', 'Delete failed'), errorText(e), 'danger'); }
}
