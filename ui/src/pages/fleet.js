// Fleet (policies, staged rollout, site settings, fleet health) and
// zero-touch onboarding (manufacturers, claims, unclaimed devices, simulator).
import { html, nothing } from 'lit';
import { api, state, toast, errorText, ago, fmtTime, json, go, empty, pageHeader, specNote, stateColors, stateLabel, confirmBox, isFctl, editor } from '../lib.js';
import { tr } from '../i18n.js';

const pct = (a, b) => (b ? Math.round((a / b) * 100) : 0);
function bar(parts, total) {
  return html`<div class="fleet-bar" role="img" aria-label=${parts.map(([k, n]) => `${stateLabel(k)} ${n}`).join(', ')}>
    ${parts.filter(([, n]) => n > 0).map(([k, n]) => html`<span style="width:${(n / Math.max(total, 1)) * 100}%;background:${stateColors[k] || '#a3a3a3'}" title="${stateLabel(k)} ${n}"></span>`)}</div>`;
}
const msgText = m => {
  if (!m) return '';
  let x;
  if ((x = m.match(/waiting for the current wave \((\d+) device/))) return tr(`段階展開中：いまの組（${x[1]} 台）が稼働中になるのを待っています`, m);
  if ((x = m.match(/paused automatically: (\d+) device/))) return tr(`失敗を検知したため自動で一時停止しました（${x[1]} 台）`, m);
  if (m === 'paused') return tr('一時停止中', m);
  if (m.startsWith('all matching devices')) return tr('対象のデバイスすべてで、このバージョンが稼働中です', m);
  return m;
};
const selText = sel => Object.keys(sel || {}).length ? Object.entries(sel).map(([k, v]) => `${k}=${v}`).join(', ') : tr('すべてのデバイス', 'every device');

// ---------------------------------------------------------------------------
// Fleet
// ---------------------------------------------------------------------------
let form = null;      // policy being created / edited
let siteForm = { site: '', start: '01:00', end: '05:00' };
let importText = '';

function newForm(catalog) {
  const app = catalog.find(a => a.repository.includes('line-monitor')) || catalog[0];
  return fillApp({ id: '', name: '', description: '', site: '', line: '', batchSize: 1, repository: app?.repository || '', version: app?.latest || '', profileId: '', values: '{}' }, catalog);
}
function fillApp(f, catalog) {
  const app = catalog.find(a => a.repository === f.repository);
  if (!app) return f;
  const ad = app.description || {};
  const profs = ad.deploymentProfiles || [];
  if (!profs.some(p => p.id === f.profileId)) f.profileId = (profs.find(p => p.key === 'margo.org/deployment/compose') || profs[0])?.id || '#0';
  if (!f.values || f.values === '{}') {
    const v = {};
    Object.entries(ad.parameters || {}).forEach(([k, p]) => { if (p.value !== undefined) v[k] = p.value; });
    if (ad.parameters?.plantId && v.plantId === undefined) v.plantId = 'TKY-01';
    f.values = JSON.stringify(v, null, 2);
  }
  return f;
}

export const fleetPage = {
  poll: 5000,
  pausePoll: () => !!form,
  async load() {
    const [fleet, catalog] = await Promise.all([api('/fleet'), api('/catalog').catch(() => [])]);
    return { fleet, catalog };
  },
  view({ fleet, catalog }, _, refresh) {
    const labels = fleet.labels || {};
    const sites = fleet.sites || [];
    const totalDev = sites.reduce((a, s) => a + s.devices, 0);
    const totalOn = sites.reduce((a, s) => a + s.online, 0);
    const agg = {};
    sites.forEach(s => Object.entries(s.deployments).forEach(([k, n]) => { agg[k] = (agg[k] || 0) + n; }));
    const totalDep = Object.values(agg).reduce((a, b) => a + b, 0);
    const save = async () => {
      let values;
      try { values = JSON.parse(form.values || '{}'); } catch { toast(tr('設定値の JSON が正しくありません', 'Invalid JSON values'), '', 'danger'); return; }
      const selector = {};
      if (form.site) selector.site = form.site;
      if (form.line) selector.line = form.line;
      const body = { name: form.name || `${form.repository.split('/').pop()} ${form.site || ''}`.trim(), description: form.description, selector,
        repository: form.repository, version: form.version, profileId: form.profileId, values, batchSize: Number(form.batchSize) || 0 };
      try {
        await api(form.id ? `/fleet/policies/${form.id}` : '/fleet/policies', { method: form.id ? 'PUT' : 'POST', body });
        toast(form.id ? tr('ポリシーを更新しました（新しいバージョンを順番に展開します）', 'Policy updated (rolling out)') : tr('ポリシーを作成しました', 'Policy created'),
          tr('条件に合うデバイスごとに、デプロイ指示書（ApplicationDeployment）が作られます', 'An ApplicationDeployment is created per matching device'));
        form = null; refresh();
      } catch (e) { toast(tr('ポリシーを保存できませんでした', 'Could not save the policy'), errorText(e), 'danger'); }
    };
    const act = async (p, a) => { try { await api(`/fleet/policies/${p.id}/${a}`, { method: 'POST' }); refresh(); } catch (e) { toast(tr('失敗しました', 'Failed'), errorText(e), 'danger'); } };
    const del = async p => {
      if (await confirmBox(tr('ポリシーを削除しますか？', 'Delete this policy?'), tr('このポリシーが作ったデプロイはすべて、指示書一覧から外されます（デバイスがアプリを削除します）。', 'Its deployments leave the desired state (devices remove the application).'), { ok: tr('削除', 'Delete'), danger: true })) {
        await api(`/fleet/policies/${p.id}`, { method: 'DELETE' }); refresh();
      }
    };
    const exportP = async p => {
      const pat = await api(`/fleet/policies/${p.id}/export`);
      importText = JSON.stringify(pat, null, 2); toast(tr('デプロイパターンを書き出しました', 'Pattern exported'), tr('下の「デプロイパターンの読み込み」に表示しています。別の管理サーバー・別の工場でそのまま使えます。', 'Shown under "Import a deployment pattern".')); state.rerender();
    };
    const importP = async () => {
      try { await api('/fleet/import', { method: 'POST', body: JSON.parse(importText) }); importText = ''; toast(tr('読み込みました（一時停止中）', 'Imported (paused)'), tr('内容を確認してから「再開」してください', 'Review it, then resume')); refresh(); }
      catch (e) { toast(tr('読み込めませんでした', 'Import failed'), errorText(e), 'danger'); }
    };
    const applySite = async () => {
      const sel = siteForm.site ? { site: siteForm.site } : {};
      const windows = siteForm.start && siteForm.end ? [{ start: siteForm.start, end: siteForm.end }] : [];
      try {
        const r = await api('/fleet/settings', { method: 'PUT', body: { selector: sel, pollingWindows: windows } });
        toast(tr('更新の時間帯を設定しました', 'Update window applied'), tr(`${r.changed.length} 台に反映（デバイスはこの時間帯にだけ指示書を確認します）`, `${r.changed.length} devices`));
      } catch (e) { toast(tr('失敗しました', 'Failed'), errorText(e), 'danger'); }
    };
    const app = form && catalog.find(a => a.repository === form.repository);
    return html`
      ${pageHeader(tr('フリート', 'Fleet'),
        tr('工場や製造ラインごとに、たくさんのデバイスへまとめてアプリを届け、状態を一か所で見渡します。テストラインで試してから全工場へ、新しいバージョンは少しずつ、失敗したら自動で止める — プラントオペレーターの日々の運用をここで体験できます。',
          'Deliver apps to many devices per site and line and watch the fleet in one place: prove on a test line, roll out to every plant, update in waves, stop automatically on failure.'),
        html`<rh-button icon="add-circle" icon-set="ui" @click=${() => { form = newForm(catalog); state.rerender(); }}>${tr('ポリシーを作成', 'New policy')}</rh-button>`)}
      ${specNote(html`<p>${tr('Margo のワークロード管理 API は「デバイスごとのデプロイ指示書」だけを決めています。「どのデバイスに何を入れるか」をまとめて管理するのは管理サーバーの役目です。ここで作るポリシーは、条件に合うデバイスごとに普通の ApplicationDeployment を作るだけなので、デバイスから見えるのはいつもの指示書一覧（State Manifest）です。',
        'The Workload Management API only defines per-device ApplicationDeployments; fleet-level intent is the management server\'s job. A policy just creates ordinary ApplicationDeployments, so devices keep seeing their State Manifest.')}</p>`, ['desired-state', tr('Margo のユーザーストーリー（margo.org/about）', 'Margo user story (margo.org/about)')], tr('Margo 仕様との関係', 'Relation to the specification'))}

      <div class="grid cols-4" style="margin-bottom:24px">
        <div class="panel" style="margin:0"><div class="kpi"><div class="ic"><rh-icon set="ui" icon="server-stack"></rh-icon></div><div><div class="v">${totalOn} / ${totalDev}</div><div class="t">${tr('オンラインのデバイス', 'devices online')}</div></div></div></div>
        <div class="panel" style="margin:0"><div class="kpi"><div class="ic blue"><rh-icon set="ui" icon="location"></rh-icon></div><div><div class="v">${sites.length}</div><div class="t">${tr('拠点（site ラベル）', 'sites')}</div></div></div></div>
        <div class="panel" style="margin:0"><div class="kpi"><div class="ic green"><rh-icon set="ui" icon="cubes"></rh-icon></div><div><div class="v">${agg.installed || 0} / ${totalDep}</div><div class="t">${tr('稼働中のデプロイ', 'deployments installed')}</div></div></div></div>
        <div class="panel" style="margin:0"><div class="kpi"><div class="ic purple"><rh-icon set="ui" icon="automation"></rh-icon></div><div><div class="v">${fleet.policies.length}</div><div class="t">${tr('ポリシー（自動化）', 'policies')}</div></div></div></div>
      </div>

      <h3>${tr('拠点ごとの状態（シングルペイン）', 'Health per site (single pane of glass)')}</h3>
      ${!sites.length ? html`<div class="panel">${empty(tr('デバイスがありません。', 'No devices.'))}</div>` : html`
      <div class="panel" style="padding:0"><table class="simple"><thead><tr><th>${tr('拠点', 'Site')}</th><th>${tr('ライン', 'Lines')}</th><th>${tr('デバイス', 'Devices')}</th><th style="width:32%">${tr('デプロイの状態', 'Deployments')}</th><th>${tr('動いているバージョン', 'Versions running')}</th></tr></thead><tbody>
        ${sites.map(s => {
          const tot = Object.values(s.deployments).reduce((a, b) => a + b, 0);
          return html`<tr><td><b>${s.site}</b>${s.simulated ? html`<div class="tiny muted">${tr(`うちシミュレーター ${s.simulated} 台`, `${s.simulated} simulated`)}</div>` : nothing}</td>
            <td class="small">${(s.lines || []).join(', ') || '—'}</td>
            <td><span style="color:${s.online === s.devices ? '#3d7317' : '#b1380b'}">●</span> ${s.online} / ${s.devices}</td>
            <td>${tot ? html`${bar(Object.entries(s.deployments), tot)}<div class="tiny muted">${Object.entries(s.deployments).map(([k, n]) => `${stateLabel(k)} ${n}`).join(' · ')}</div>` : html`<span class="muted small">—</span>`}</td>
            <td class="small">${Object.entries(s.versions).map(([k, n]) => html`<div><span class="mono">${k.replace('com-margo-demo-', '')}</span> × ${n}</div>`)}</td></tr>`;
        })}</tbody></table></div>`}

      ${form ? html`<div class="panel" style="border-left:4px solid #0066cc">
        <h3>${form.id ? tr('ポリシーを編集（バージョンや設定値を変えると順番に展開）', 'Edit policy (changes roll out in waves)') : tr('ポリシーを作成', 'New policy')}</h3>
        <div class="grid cols-3">
          <label class="field"><span class="lbl">${tr('名前', 'Name')}</span><input type="text" .value=${form.name} placeholder=${tr('例: 全工場に Line Monitor', 'e.g. Line Monitor everywhere')} @input=${e => { form.name = e.target.value; }}></label>
          <label class="field"><span class="lbl">${tr('アプリ', 'Application')}</span><select @change=${e => { form.repository = e.target.value; form.values = '{}'; const a = catalog.find(x => x.repository === form.repository); form.version = a?.latest || ''; fillApp(form, catalog); state.rerender(); }}>
            ${catalog.map(a => html`<option value=${a.repository} ?selected=${a.repository === form.repository}>${a.description?.metadata?.name || a.repository}</option>`)}</select></label>
          <label class="field"><span class="lbl">${tr('バージョン', 'Version')}</span><select @change=${e => { form.version = e.target.value; }}>
            ${(app?.versions || []).map(v => html`<option ?selected=${v === form.version}>${v}</option>`)}</select></label>
          <label class="field"><span class="lbl">${tr('インストール方法', 'Deployment profile')}</span><select @change=${e => { form.profileId = e.target.value; }}>
            ${(app?.description?.deploymentProfiles || []).map(p => html`<option value=${p.id} ?selected=${p.id === form.profileId}>${p.id} (${p.key.split('/').pop()})</option>`)}</select></label>
          <label class="field"><span class="lbl">${tr('対象の拠点（site）', 'Site')}</span><select @change=${e => { form.site = e.target.value; }}>
            <option value="">${tr('すべて', 'all')}</option>${(labels.site || []).map(s => html`<option ?selected=${s === form.site}>${s}</option>`)}</select></label>
          <label class="field"><span class="lbl">${tr('対象のライン（line）', 'Line')}</span><select @change=${e => { form.line = e.target.value; }}>
            <option value="">${tr('すべて', 'all')}</option>${(labels.line || []).map(s => html`<option ?selected=${s === form.line}>${s}</option>`)}</select></label>
          <label class="field"><span class="lbl">${tr('一度に更新する台数（0 = 全台）', 'Devices per wave (0 = all)')}</span><input type="number" min="0" .value=${String(form.batchSize)} @input=${e => { form.batchSize = e.target.value; }}>
            <span class="help">${tr('前の組が「稼働中」になってから次の組へ進みます。失敗があれば自動で一時停止します。', 'The next wave starts when the previous is installed; a failure pauses the rollout.')}</span></label>
        </div>
        ${editor(form.values, v => { form.values = v; }, { rows: 7, label: tr('設定値（JSON）', 'Parameter values (JSON)') })}
        <div class="row end" style="margin-top:12px"><rh-button variant="tertiary" @click=${() => { form = null; state.rerender(); }}>${tr('キャンセル', 'Cancel')}</rh-button><rh-button @click=${save}>${tr('保存して展開', 'Save and roll out')}</rh-button></div></div>` : nothing}

      <h3>${tr('ポリシー（どのデバイスに何を入れるか）', 'Policies')}</h3>
      ${!fleet.policies.length ? html`<div class="panel">${empty(tr('ポリシーはまだありません。「ポリシーを作成」から、例えば「テストラインに Line Monitor」を作ってみましょう。', 'No policies yet.'))}</div>` :
        fleet.policies.map(p => {
          const s = p.status || {};
          return html`<div class="panel">
            <div class="row" style="align-items:flex-start"><div class="grow"><h4 style="margin:0">${p.name} ${p.paused ? html`<rh-tag color="orange" compact>${tr('一時停止中', 'paused')}</rh-tag>` : nothing}</h4>
              <div class="small muted">${p.repository} <b>${p.version}</b> · ${p.profileId} · ${tr('対象', 'selector')}: <span class="mono">${selText(p.selector)}</span> · ${p.batchSize ? tr(`${p.batchSize} 台ずつ`, `${p.batchSize} per wave`) : tr('全台一度に', 'all at once')}</div></div>
              <div class="row">${p.paused ? html`<rh-button variant="secondary" @click=${() => act(p, 'resume')}>${tr('再開', 'Resume')}</rh-button>` : html`<rh-button variant="secondary" @click=${() => act(p, 'pause')}>${tr('一時停止', 'Pause')}</rh-button>`}
                <rh-button variant="secondary" @click=${() => { form = { id: p.id, name: p.name, description: p.description, site: p.selector?.site || '', line: p.selector?.line || '', batchSize: p.batchSize, repository: p.repository, version: p.version, profileId: p.profileId, values: JSON.stringify(p.values || {}, null, 2) }; state.rerender(); window.scrollTo(0, 0); }}>${tr('編集 / バージョンアップ', 'Edit / upgrade')}</rh-button>
                <rh-button variant="link" @click=${() => exportP(p)}>${tr('パターンとして書き出す', 'Export pattern')}</rh-button>
                <rh-button variant="link" danger @click=${() => del(p)}>${tr('削除', 'Delete')}</rh-button></div></div>
            <div style="margin:12px 0 6px">${bar([['installed', s.installed || 0], ['installing', s.inProgress || 0], ['failed', s.failed || 0], ['pending', Math.max(0, (s.matched || 0) - (s.installed || 0) - (s.inProgress || 0) - (s.failed || 0))]], s.matched || 0)}</div>
            <div class="small">${tr('対象', 'matched')} <b>${s.matched || 0}</b> · ${tr('稼働中（このバージョン）', 'installed (this version)')} <b>${s.installed || 0}</b> (${pct(s.installed, s.matched)}%) · ${tr('展開中', 'in progress')} <b>${s.inProgress || 0}</b> · ${tr('失敗', 'failed')} <b style="color:${s.failed ? '#b1380b' : 'inherit'}">${s.failed || 0}</b>
              ${s.message ? html` — <span class="muted">${msgText(s.message)}</span>` : nothing}</div>
            ${(s.ineligible || []).length ? html`<details class="small" style="margin-top:6px"><summary>${tr(`置けなかったデバイス ${s.ineligible.length} 台`, `${s.ineligible.length} device(s) skipped`)}</summary>${s.ineligible.map(n => html`<div><b>${n.clientId}</b>: ${n.reason}</div>`)}</details>` : nothing}
            ${(s.devices || []).length ? html`<details class="small" style="margin-top:6px"><summary>${tr('デバイスごとの状態', 'Per device')}</summary><div class="dev-chips">${s.devices.map(d => html`<a class="dev-chip" href=${d.deploymentId ? '#/deployments/' + d.deploymentId : '#/devices/' + d.clientId}
              style="border-color:${stateColors[d.state] || '#d2d2d2'}" title="${d.clientId} ${d.version || ''} ${d.state || ''}">${d.clientId}<span class="muted"> ${d.version || ''}</span></a>`)}</div></details>` : nothing}
          </div>`;
        })}

      <div class="grid cols-2">
        <div class="panel"><h3>${tr('拠点ごとの更新時間帯', 'Update window per site')}</h3>
          ${specNote(html`<p>${tr('Margo の Extended Workload Fleet Manager Client Downtime（確認の間隔・時間帯・停止時間）を、拠点のデバイスにまとめて設定します。デバイスの管理クライアントはこの時間帯にだけ指示書を確認するので、「いつ更新を受け取るか」を拠点ごとに決められます。', 'Applies Extended Workload Fleet Manager Client Downtime settings (polling period) to every device of a site: control when each site receives updates.')}</p>`, ['api-requirements-and-security §downtime'])}
          ${isFctl() ? html`<p class="small muted">${tr('flightctl モードでは使えません（デバイスに Margo クライアントがないため）。', 'Not available in flightctl mode.')}</p>` : html`
          <div class="row"><label class="field"><span class="lbl">${tr('拠点', 'Site')}</span><select @change=${e => { siteForm.site = e.target.value; }}><option value="">${tr('すべて', 'all')}</option>${(labels.site || []).map(s => html`<option ?selected=${s === siteForm.site}>${s}</option>`)}</select></label>
            <label class="field"><span class="lbl">${tr('開始', 'From')}</span><input type="time" .value=${siteForm.start} @input=${e => { siteForm.start = e.target.value; }}></label>
            <label class="field"><span class="lbl">${tr('終了', 'To')}</span><input type="time" .value=${siteForm.end} @input=${e => { siteForm.end = e.target.value; }}></label></div>
          <div class="row"><rh-button @click=${applySite}>${tr('この時間帯にする', 'Apply window')}</rh-button>
            <rh-button variant="link" @click=${async () => { const r = await api('/fleet/settings', { method: 'PUT', body: { selector: siteForm.site ? { site: siteForm.site } : {}, pollingWindows: [] } }); toast(tr('時間帯の制限を外しました', 'Window removed'), `${r.changed.length}`); }}>${tr('制限を外す（いつでも確認）', 'Remove window')}</rh-button></div>`}</div>
        <div class="panel"><h3>${tr('デプロイパターンの読み込み', 'Import a deployment pattern')}</h3>
          <p class="small muted">${tr('システムインテグレーターが作った「再利用できる配置のひな形」を読み込みます。読み込んだポリシーは一時停止の状態で作られるので、確認してから再開します。', 'A system integrator\'s reusable pattern; imported paused for review.')}</p>
          ${editor(importText, v => { importText = v; }, { rows: 8, label: 'JSON' })}
          <div class="row end" style="margin-top:8px"><rh-button ?disabled=${!importText.trim()} @click=${importP}>${tr('読み込む', 'Import')}</rh-button></div></div>
      </div>`;
  },
};

// ---------------------------------------------------------------------------
// Zero-touch onboarding
// ---------------------------------------------------------------------------
let claimForm = {};          // attempt key -> {clientId, site, line}
let simForm = { count: 20, site: 'Osaka', line: 'line-2' };
let cdForm = { count: 1, site: 'Tokyo', line: 'line-1', claim: true };
const ansi = t => (t || '').replace(/\x1b\[[0-9;]*m/g, '');
let mfrForm = null;

export const onboardingPage = {
  poll: 4000,
  pausePoll: () => !!mfrForm,
  async load() {
    const [ztp, sim, cd] = await Promise.all([api('/ztp'), api('/simulator').catch(() => ({ available: false, devices: [] })),
      api('/container-devices').catch(() => ({ available: false, devices: [] }))]);
    return { ztp, sim, cd };
  },
  view({ ztp, sim, cd }, _, refresh) {
    const mname = id => ztp.manufacturers.find(m => m.id === id)?.name || id;
    const accept = async a => {
      const f = claimForm[a.key] || {};
      const labels = {};
      if (f.site) labels.site = f.site;
      if (f.line) labels.line = f.line;
      try {
        await api('/ztp/claims', { method: 'POST', body: { manufacturer: a.manufacturer, serials: [a.serial], clientId: f.clientId || '', clientPrefix: f.clientId ? '' : 'dev-', labels } });
        delete claimForm[a.key];
        toast(tr('受け入れました', 'Claimed'), tr('デバイスは次の申請で証明書を受け取り、自分で動き始めます', 'The device gets its identity certificate on its next attempt'));
        refresh();
      } catch (e) { toast(tr('失敗しました', 'Failed'), errorText(e), 'danger'); }
    };
    const addSim = async () => {
      try {
        const r = await api('/simulator/devices', { method: 'POST', body: { count: Number(simForm.count), site: simForm.site, line: simForm.line } });
        toast(tr(`${r.serials.length} 台を購入・登録して電源を入れました`, `${r.serials.length} devices claimed and powered on`), tr('数十秒で自分で登録を済ませ、フリートに加わります', 'They onboard themselves within seconds'));
        refresh();
      } catch (e) { toast(tr('失敗しました', 'Failed'), errorText(e), 'danger'); }
    };
    const addCd = async () => {
      try {
        await api('/container-devices', { method: 'POST', body: { count: Number(cdForm.count), site: cdForm.site.trim(), line: cdForm.line.trim(), claim: cdForm.claim } });
        toast(tr('デバイスを注文しました', 'Devices ordered'), tr('工場で出荷時証明書を書き込み、電源を入れます。初回はデバイスのイメージを作るため数分かかります。', 'The factory installs the device certificate and powers them on. The first time, building the device image takes a few minutes.'));
        refresh();
      } catch (e) { toast(tr('失敗しました', 'Failed'), errorText(e), 'danger'); }
    };
    const rmCd = async name => {
      const all = name === 'all';
      if (!await confirmBox(all ? tr('コンテナデバイスをすべて削除しますか？', 'Remove every container device?') : tr(`${name} を削除しますか？`, `Remove ${name}?`),
        tr('コンテナを止めて削除し、管理サーバーからもデバイスの登録と受け入れ予約を消します。', 'The container is stopped and removed, and the device\'s registration and claim are removed from the management server.'),
        { ok: tr('削除', 'Remove'), danger: true })) return;
      try { await api('/container-devices/' + encodeURIComponent(name), { method: 'DELETE' }); refresh(); }
      catch (e) { toast(tr('失敗しました', 'Failed'), errorText(e), 'danger'); }
    };
    const cdBusy = cd.pending || cd.status?.state === 'running';
    const phaseTag = d => {
      const [c, t] = {
        onboarded: ['green', tr('登録済み', 'onboarded')],
        'waiting-for-claim': ['orange', tr('受け入れ待ち', 'waiting for a claim')],
        'waiting-for-approval': ['orange', tr('承認待ち', 'waiting for approval')],
        booting: ['blue', tr('起動中', 'booting')],
        stopped: ['gray', tr('停止中', 'stopped')],
      }[d.phase] || ['gray', d.phase];
      return html`<rh-tag compact color=${c}>${t}</rh-tag>`;
    };
    const cdLeft = Math.max(0, (cd.max || 10) - (cd.devices || []).length);
    const cdPanel = html`<div class="panel" style="border-left:4px solid #0066cc">
      <h3>${tr('コンテナデバイスを追加（ログインできるデバイス）', 'Add container devices (devices you can log in to)')}</h3>
      <p class="small muted">${tr('bootc の OS イメージを、仮想マシンではなく podman のコンテナとして起動したデバイスです。仮想マシンのデバイスと同じネットワークにつながり、ゼロタッチ登録で自分で登録します。ターミナルからログインでき、アプリも実際に動きます。OS の更新（bootc の切り替え）は、起動ディスクがないためできません。',
        'A bootc operating system image started as a podman container instead of a VM. It joins the network of the VM devices and onboards itself (zero-touch). You can log in from the terminal and applications really run; OS updates (bootc switch) are not available without a boot disk.')}</p>
      ${isFctl() ? html`<p class="small muted">${tr('flightctl モードでは、デバイスの flightctl エージェントが登録申請を出します。受け入れ予約をしたデバイスの申請は、シリアル番号を照合して自動で承認します。予約しない場合は「デバイス」画面で承認してください。',
        'In flightctl mode the device\'s flightctl agent files an enrollment request. Requests of claimed devices are approved automatically by matching the serial number; otherwise approve them on the Devices page.')}</p>` : nothing}
      ${!cd.available ? html`<p class="small muted">${tr('ホスト側の仕組みが入っていません（deploy/container-devices.sh helper install）。', 'The host-side helper is not installed (deploy/container-devices.sh helper install).')}</p>` : html`
      <div class="row"><label class="field"><span class="lbl">${tr('台数', 'Count')}</span><input type="number" min="1" max=${cdLeft} style="max-width:80px" .value=${String(cdForm.count)} @input=${e => { cdForm.count = e.target.value; }}></label>
        <label class="field"><span class="lbl">${tr('拠点（site）', 'Site')}</span><input type="text" style="max-width:120px" .value=${cdForm.site} @input=${e => { cdForm.site = e.target.value; }}></label>
        <label class="field"><span class="lbl">${tr('ライン（line）', 'Line')}</span><input type="text" style="max-width:120px" .value=${cdForm.line} @input=${e => { cdForm.line = e.target.value; }}></label>
        <label class="row" style="gap:6px;align-self:flex-end;margin-bottom:10px"><input type="checkbox" .checked=${cdForm.claim} @change=${e => { cdForm.claim = e.target.checked; }}>
          <span class="small">${tr('シリアル番号を受け入れ予約する（人の操作なしで登録）', 'Claim the serials in advance (join without an operator)')}</span></label></div>
      <div class="row"><rh-button ?disabled=${cdBusy || !cdLeft} @click=${addCd}>${tr('購入して電源を入れる', 'Buy and power on')}</rh-button>
        ${(cd.devices || []).length ? html`<rh-button variant="link" danger ?disabled=${cdBusy} @click=${() => rmCd('all')}>${tr('すべて削除', 'Remove all')}</rh-button>` : nothing}
        <span class="small muted">${tr(`あと ${cdLeft} 台まで`, `${cdLeft} more allowed`)}</span>
        ${cdBusy ? html`<span class="small"><rh-spinner size="sm"></rh-spinner> ${tr('ホストで処理しています…', 'Working on the host…')}</span>` : nothing}
        ${cd.status?.state === 'failed' && !cdBusy ? html`<span class="small" style="color:#b1380b">${tr('前回の処理は失敗しました（ログを確認）', 'The last request failed (see the log)')}</span>` : nothing}</div>`}
      ${(cd.devices || []).length ? html`<table class="simple" style="margin-top:12px"><thead><tr><th>${tr('デバイス', 'Device')}</th><th>${tr('アドレス', 'Address')}</th><th>${tr('シリアル番号', 'Serial')}</th><th>site / line</th><th>${tr('状態', 'Status')}</th><th></th></tr></thead><tbody>
        ${cd.devices.map(d => html`<tr><td><b>${d.name}</b>${d.clientId && d.clientId !== d.name ? html`<div class="tiny muted">${tr('クライアント ID', 'client id')}: ${d.clientId}</div>` : nothing}</td>
          <td class="mono small">${d.address}</td><td class="mono small">${d.serial}</td><td class="small">${[d.site, d.line].filter(Boolean).join(' / ') || '—'}</td>
          <td>${phaseTag(d)}</td>
          <td style="white-space:nowrap">${d.phase === 'onboarded' ? html`<a class="small" href=${'#/terminal/' + d.clientId}>${tr('ターミナル', 'Terminal')}</a> · <a class="small" href=${'#/devices/' + d.clientId}>${tr('詳細', 'Details')}</a> · ` : nothing}
            <rh-button variant="link" danger ?disabled=${cdBusy} @click=${() => rmCd(d.name)}>${tr('削除', 'Remove')}</rh-button></td></tr>`)}</tbody></table>` : nothing}
      ${cd.log ? html`<details class="small" style="margin-top:8px" ?open=${cdBusy}><summary>${tr('ホストの処理ログ', 'Host log')}</summary><pre class="mode-log">${ansi(cd.log)}</pre></details>` : nothing}
    </div>`;
    const simStates = {};
    (sim.devices || []).forEach(d => { simStates[d.phase] = (simStates[d.phase] || 0) + 1; });
    return html`
      ${pageHeader(tr('ゼロタッチ登録', 'Zero-touch onboarding'),
        tr('買ってきたデバイスを、電源を入れるだけでフリートに加えます。デバイスメーカーが工場で書き込んだ出荷時証明書で本人確認し、管理サーバーが Margo の身元証明書と名前を渡します。現地で誰もログインしません。',
          'Devices join the fleet by being powered on: the factory-installed device certificate authenticates them and the management server issues their Margo identity certificate and name.'))}
      ${specNote(html`<p>${tr('Margo の認証・認可フレームワーク（Margo Identity and Authorization Framework）は、証明書の受け取り方（installed / enrolled）を決めていますが、その手前の「最初の入力をどう届けるか」（ブートストラップ層）は、運用者の配布経路か「出荷イメージへの事前組み込み」を前提とし、メーカーの証明書を使って自動で登録する仕組み（FDO・BRSKI など）は「まだ規定していない」と明記しています。ここではその層を、仕様の enrolled 方式（証明書の発行申請を POST /enroll/v1/svid に送る）の上に、独自拡張として実装しています。デバイスの出荷イメージは全台共通で、デバイス固有の情報は工場で入れた出荷時証明書だけです。',
        'The Margo identity and authorization framework specifies acquisition (installed / enrolled); the bootstrap layer is direct placement or pre-installation, and onboarding from a manufacturer credential (FDO, BRSKI, …) is "not specified yet". This page implements it as a vendor extension on top of the enrolled mode: a generic image plus the factory-installed device certificate.')}</p>`, ['credential-provisioning §Identity Layers', 'identity-lifecycle'], tr('Margo 仕様との関係', 'Relation to the specification'))}
      ${!ztp.available ? html`<rh-alert state="info"><h3 slot="header">${tr('flightctl モードでは flightctl の仕組みを使います', 'flightctl mode uses flightctl enrollment')}</h3><p>${tr('デバイスの flightctl エージェントが登録申請を出します。受け入れ予約をしたデバイスは、申請に付いたシリアル番号を照合して自動で承認します。予約のないデバイスは「デバイス」画面で承認するか、「管理サーバーの設定」で自動承認を有効にします。', 'Agents file enrollment requests. Requests of claimed devices are approved automatically by matching their serial number; approve the others on the Devices page, or enable auto-approval in Management server settings.')}</p></rh-alert>` : nothing}

      <div class="grid cols-3" style="margin-bottom:8px">${[
        ['1', tr('デバイスメーカー', 'Device manufacturer'), tr('工場で出荷時証明書（シリアル番号入りの証明書）を書き込み、共通の出荷イメージを入れて出荷', 'Installs the factory device certificate and the generic image at the factory')],
        ['2', tr('プラントオペレーター', 'Plant operator'), tr('メーカーの CA を信頼し、買ったデバイスのシリアル番号を拠点・ラインと一緒に登録（受け入れ予約）', 'Trusts the manufacturer CA and claims serials with site/line')],
        ['3', tr('デバイス', 'Device'), tr('電源を入れると出荷時証明書で申請し、身元証明書と名前を受け取って、ポリシーどおりのアプリが自動で入る', 'Boots, onboards with its factory certificate, gets its identity certificate — and the policies\' apps')],
      ].map(([n, t, d]) => html`<div class="panel" style="margin:0"><div class="row"><div class="step-n">${n}</div><div><b>${t}</b><div class="small muted">${d}</div></div></div></div>`)}</div>

      ${cdPanel}

      ${ztp.attempts.length ? html`<div class="panel" style="border-left:4px solid #dca614">
        <h3>${tr(`受け入れ待ちのデバイス（${ztp.attempts.length} 台）`, `Unclaimed devices (${ztp.attempts.length})`)}</h3>
        <p class="small muted">${tr('正しい出荷時証明書を持っていますが、まだ受け入れていないデバイスです。名前と拠点を決めて受け入れると、次の申請で自動的に登録が完了します。', 'Valid factory certificate, not claimed yet. Claim it and it completes onboarding on its next attempt.')}</p>
        <table class="simple"><thead><tr><th>${tr('シリアル番号', 'Serial')}</th><th>${tr('メーカー', 'Manufacturer')}</th><th>${tr('最後の申請', 'Last attempt')}</th><th>${tr('名前（クライアント ID）', 'Client id')}</th><th>site</th><th>line</th><th></th></tr></thead><tbody>
        ${ztp.attempts.map(a => {
          const f = claimForm[a.key] || (claimForm[a.key] = { clientId: '', site: 'Tokyo', line: 'test-line' });
          return html`<tr><td class="mono"><b>${a.serial}</b><div class="tiny muted">${a.subject}</div></td><td class="small">${mname(a.manufacturer)}</td><td class="small">${ago(a.last)}（${a.count}）<div class="tiny muted">${a.from || ''}</div></td>
            <td><input type="text" style="max-width:140px" placeholder="edge-03" .value=${f.clientId} @input=${e => { f.clientId = e.target.value; }}></td>
            <td><input type="text" style="max-width:110px" .value=${f.site} @input=${e => { f.site = e.target.value; }}></td>
            <td><input type="text" style="max-width:110px" .value=${f.line} @input=${e => { f.line = e.target.value; }}></td>
            <td><rh-button @click=${() => accept(a)}>${tr('受け入れる', 'Claim')}</rh-button></td></tr>`;
        })}</tbody></table></div>` : nothing}

      <div class="grid cols-2">
        <div class="panel"><h3>${tr('信頼するデバイスメーカー', 'Trusted manufacturers')}</h3>
          ${!ztp.manufacturers.length ? html`<p class="muted small">${tr('まだありません。deploy/70-ztp-device.sh を実行するか、シミュレーターでデバイスを追加すると登録されます。', 'None yet.')}</p>` : ztp.manufacturers.map(m => html`
            <div class="row" style="padding:6px 0;border-bottom:1px solid #eee"><div class="grow"><b>${m.name}</b><div class="tiny muted mono">${m.id}</div></div>
              <rh-switch ?checked=${m.autoClaim} @change=${async e => { await api(`/ztp/manufacturers/${m.id}`, { method: 'PUT', body: { autoClaim: e.target.checked } }); refresh(); }}></rh-switch>
              <span class="small">${tr('自動で受け入れ', 'auto-claim')}</span></div>`)}
          ${mfrForm ? html`${editor(mfrForm.pem, v => { mfrForm.pem = v; }, { rows: 6, label: tr('メーカー CA の証明書（PEM）', 'Manufacturer CA (PEM)') })}
            <div class="row end" style="margin-top:8px"><rh-button variant="tertiary" @click=${() => { mfrForm = null; state.rerender(); }}>${tr('キャンセル', 'Cancel')}</rh-button>
            <rh-button @click=${async () => { try { await api('/ztp/manufacturers', { method: 'POST', body: { certPem: mfrForm.pem } }); mfrForm = null; refresh(); } catch (e) { toast(tr('失敗しました', 'Failed'), errorText(e), 'danger'); } }}>${tr('信頼する', 'Trust')}</rh-button></div>`
            : html`<rh-button variant="link" @click=${() => { mfrForm = { pem: '' }; state.rerender(); }}>${tr('メーカーの CA を追加', 'Add a manufacturer CA')}</rh-button>`}
          <p class="small" style="margin-top:12px"><a href="/wfm/v1/ztp/image" download="margo-zero-touch-image.sh">${tr('共通の出荷イメージ用スクリプト ↓', 'Generic device image script ↓')}</a>
            <span class="muted">${tr('（全台同じ。トークンも名前も入っていません）', '(same for every device: no token, no name)')}</span></p></div>

        <div class="panel"><h3>${tr('軽量シミュレーター（規模の体験）', 'Lightweight simulator (scale)')}</h3>
          <p class="small muted">${tr('「500 台を世界中の工場へ」を体験するための模擬デバイスです。1 台ずつが本物の Margo クライアントとして、出荷時証明書でゼロタッチ登録し、相互 TLS でワークロード管理 API を使います。通信だけを模擬するので、アプリは実際には動かさず（インストールを模擬）、ログインもできません。', 'Each simulated device is a real Margo client on the wire (zero-touch, Workload Management API over mutual TLS). Only the protocol is simulated: installation is simulated and there is nothing to log in to.')}</p>
          ${!sim.available ? html`<p class="small muted">${sim.error ? tr('シミュレーターに接続できません（deploy/30-margo.sh --only sim）。', 'Simulator not reachable (deploy/30-margo.sh --only sim).') : tr('standalone モードだけで使えます。模擬デバイスは Margo 管理クライアントとしてゼロタッチ登録しますが、flightctl モードではデバイスに Margo 管理クライアントを置かないためです。', 'Available in standalone mode only: simulated devices onboard zero-touch as Margo management clients, and flightctl mode runs no Margo management client on the devices.')}</p>` : html`
          <div class="row"><label class="field"><span class="lbl">${tr('台数', 'Count')}</span><input type="number" min="1" max="200" style="max-width:90px" .value=${String(simForm.count)} @input=${e => { simForm.count = e.target.value; }}></label>
            <label class="field"><span class="lbl">${tr('拠点（site）', 'Site')}</span><input type="text" style="max-width:120px" .value=${simForm.site} @input=${e => { simForm.site = e.target.value; }}></label>
            <label class="field"><span class="lbl">${tr('ライン（line）', 'Line')}</span><input type="text" style="max-width:120px" .value=${simForm.line} @input=${e => { simForm.line = e.target.value; }}></label></div>
          <div class="row"><rh-button @click=${addSim}>${tr('購入して電源を入れる', 'Claim and power on')}</rh-button>
            ${(sim.devices || []).length ? html`<rh-button variant="link" danger @click=${async () => { if (await confirmBox(tr('シミュレーターのデバイスをすべて削除しますか？', 'Remove every simulated device?'), '', { ok: tr('削除', 'Remove'), danger: true })) { await api('/simulator/devices', { method: 'DELETE' }); refresh(); } }}>${tr('すべて削除', 'Remove all')}</rh-button>` : nothing}</div>
          <p class="small">${tr('シミュレーターのデバイス', 'Simulated devices')}: <b>${(sim.devices || []).length}</b> ${Object.entries(simStates).map(([k, n]) => html`<rh-tag compact variant="outline">${{ onboarded: tr('登録済み', 'onboarded'), 'waiting-for-claim': tr('受け入れ待ち', 'waiting'), booting: tr('起動中', 'booting'), error: tr('エラー', 'error') }[k] || k} ${n}</rh-tag>`)}
            · <a href="#/fleet">${tr('フリートで見る →', 'See the fleet →')}</a></p>`}</div>
      </div>

      <h3>${tr(`受け入れ予約（${ztp.claims.length} 件）`, `Claims (${ztp.claims.length})`)}</h3>
      ${!ztp.claims.length ? html`<div class="panel">${empty(tr('まだありません。', 'None yet.'))}</div>` : html`
      <div class="panel" style="padding:0"><table class="simple"><thead><tr><th>${tr('シリアル番号', 'Serial')}</th><th>${tr('メーカー', 'Manufacturer')}</th><th>${tr('名前', 'Client')}</th><th>${tr('ラベル', 'Labels')}</th><th>${tr('状態', 'Status')}</th><th></th></tr></thead><tbody>
        ${ztp.claims.slice(0, 60).map(c => html`<tr><td class="mono">${c.serial}</td><td class="small">${mname(c.manufacturer)}${c.source === 'auto' ? html` <rh-tag compact variant="outline">${tr('自動', 'auto')}</rh-tag>` : nothing}</td>
          <td>${c.status === 'onboarded' ? html`<a href=${'#/devices/' + c.clientId}>${c.clientId}</a>` : c.clientId}</td>
          <td>${Object.entries(c.labels || {}).filter(([k]) => !k.startsWith('margo.org/')).map(([k, v]) => html`<span class="kv-chip">${k}=${v}</span>`)}</td>
          <td>${c.status === 'onboarded' ? html`<rh-tag color="green" compact>${tr('登録済み', 'onboarded')}</rh-tag> <span class="tiny muted">${ago(c.onboardedAt)}</span>` : html`<rh-tag compact>${tr('電源が入るのを待っています', 'waiting for the device')}</rh-tag>`}</td>
          <td><rh-button variant="link" danger @click=${async () => { await api('/ztp/claims/' + encodeURIComponent(c.key), { method: 'DELETE' }); refresh(); }}>${tr('取り消す', 'Remove')}</rh-button></td></tr>`)}
        ${ztp.claims.length > 60 ? html`<tr><td colspan="6" class="small muted">${tr(`ほか ${ztp.claims.length - 60} 件`, `${ztp.claims.length - 60} more`)}</td></tr>` : nothing}</tbody></table></div>`}`;
  },
};
