import { html, nothing } from 'lit';
import { api, state, toast, errorText, ago, fmtTime, json, go, empty, fctlStatus, stateTag, profileKeyTag, pageHeader, specNote, seg,
  modeTag, osBadge, confirmBox, code, isFctl, byMode, devStatus, sysInfo, isOnline } from '../lib.js';
import { tr } from '../i18n.js';

let approveForm = {};
let addForm = null; // standalone: device registration
let issued = null;  // standalone: registered device awaiting its bootstrap
const roleTag = r => r === 'gateway' ? html`<rh-tag color="purple" compact>see-thru gateway</rh-tag>` :
  r === 'virtual' ? html`<rh-tag color="purple" variant="outline" compact>${tr('仮想デバイス', 'virtual client')}</rh-tag>` : html`<rh-tag variant="outline" compact>${tr('デバイス', 'device')}</rh-tag>`;

export const listPage = {
  poll: 5000,
  pausePoll: () => Object.keys(approveForm).length > 0 || !!addForm,
  async load() {
    const [devices, enrollments, deps] = await Promise.all([api('/devices'), api('/enrollments').catch(() => []), api('/deployments').catch(() => [])]);
    return { devices, enrollments: enrollments.filter(e => !e.approved), deps };
  },
  view({ devices, enrollments, deps }, _, refresh) {
    return html`
      ${pageHeader(tr('デバイス', 'Devices'), byMode(
        tr('flightctl に登録されたエッジデバイスの一覧です。デバイスで動くのは flightctl エージェントだけで、Margo クライアントは入れません。登録申請を承認すると、Margo ゲートウェイがそのデバイスの「Margo クライアントの役割」を代わりに務め、flightctl の情報から能力（プロファイル）を作り、アプリの状態を Margo の形で報告します。',
          'Edge devices enrolled with flightctl. Only the flightctl agent runs on them (no Margo management client). Once approved, the Margo Gateway plays the management-client role for the device: it derives the Margo profile from flightctl data and reports deployment status in Margo terms.'),
        tr('管理しているエッジデバイスの一覧です。デバイスを登録すると受け入れリストに追加され、初回だけ使える登録トークン入りのインストールスクリプトが発行されます。デバイスでそれを実行すると Margo クライアントが入り、デバイス自身が鍵を作って証明書を受け取ります。',
          'Edge devices. Registering one adds it to the accepted-client policy and issues a bootstrap script with a one-time enrollment authorization; run on the device, it installs the Margo management client, which then obtains its identity certificate with a device-generated key.')),
        isFctl() ? nothing : html`<rh-button icon="add-circle" icon-set="ui" @click=${() => { addForm = { clientId: '', role: 'device', k8s: false, address: '' }; state.rerender(); }}>${tr('デバイスを登録', 'Register device')}</rh-button>`)}
      ${!isFctl() && (addForm || issued) ? addPanel(refresh) : nothing}
      ${enrollments.length ? html`<div class="panel" style="border-left:4px solid #dca614">
        <div class="panel-h"><rh-icon set="ui" icon="add-circle"></rh-icon><h3>${tr(`承認待ちの登録申請（${enrollments.length} 件）`, `Pending enrollment requests (${enrollments.length})`)}</h3></div>
        <p class="small muted">${tr('クライアント ID は、Margo ゲートウェイの中でこのデバイスを表す名前（workload target の ID）になります。', 'The id names the device as a Margo workload target in the gateway.')}</p>
        <table class="simple"><thead><tr><th>${tr('登録申請', 'Request')}</th><th>${tr('OS・CPU', 'System')}</th><th>${tr('クライアント ID', 'Client ID')}</th><th>${tr('役割', 'Role')}</th><th></th></tr></thead><tbody>
        ${enrollments.map(e => {
          const f = approveForm[e.name] || { clientId: e.labels?.['margo.org/provisioned-name'] || '', role: e.labels?.['margo.org/role'] || 'device' };
          const si = e.deviceStatus?.systemInfo || {};
          return html`<tr><td class="mono small">${e.name.slice(0, 20)}…<div class="tiny muted">${ago(e.created)}</div>
              <div>${Object.entries(e.labels || {}).map(([k, v]) => html`<span class="kv-chip">${k}=${v}</span>`)}</div></td>
            <td class="small">${si.distroName || si.operatingSystem || ''} ${si.architecture || ''}<div class="tiny muted">${si.hostname || ''}</div></td>
            <td><input type="text" style="max-width:180px" .value=${f.clientId} @input=${ev => { approveForm[e.name] = { ...f, clientId: ev.target.value }; }}></td>
            <td class="small">${tr('デバイス', 'device')}<div class="tiny muted">${tr('ゲートウェイ型（配下の機器）は standalone のみ', 'see-thru gateways: standalone only')}</div></td>
            <td class="nowrap"><rh-button @click=${() => approve(e, f, refresh)}>${tr('承認', 'Approve')}</rh-button>
              <rh-button variant="link" danger @click=${async () => { await api(`/enrollments/${e.name}/reject`, { method: 'POST' }); refresh(); }}>${tr('拒否', 'Reject')}</rh-button></td></tr>`;
        })}</tbody></table></div>` : nothing}
      ${!devices.length ? html`<div class="panel">${empty(byMode(tr('デバイスがありません。エッジ VM を起動（deploy/50-edge-vms.sh）してから、登録申請を承認してください。', 'No devices yet. Boot an edge VM and approve its enrollment request.'),
        tr('デバイスがありません。「デバイスを登録」から追加するか、deploy/60-standalone-devices.sh を実行してください。', 'No devices yet. Register one, or run deploy/60-standalone-devices.sh.')))}</div>` : html`
      <div class="grid cols-3">${devices.filter(d => d.labels?.['margo.org/simulated'] !== 'true').map(d => {
        const si = sysInfo(d);
        const nd = deps.filter(x => x.clientId === d.clientId && x.phase === 'active');
        const ok = nd.filter(x => x.status?.status?.state === 'installed').length;
        const bad = nd.filter(x => x.status?.status?.state === 'failed').length;
        const k8s = d.labels?.['margo.org/k8s'] === 'true';
        return html`<div class="card click" @click=${() => go('#/devices/' + d.clientId)}>
          <div class="head">${osBadge(si, d.role)}<div class="grow" style="min-width:0"><div class="name">${d.clientId}</div>
            <div class="small muted">${si.distroName ? `${si.distroName} ${si.distroVersion || ''}` : d.role === 'virtual' ? tr('API プレイグラウンド', 'API playground') : '—'}</div></div>
            ${d.role === 'virtual' || d.registeredInOtherMode ? nothing : devStatus(d)}</div>
          ${d.registeredInOtherMode ? html`<div class="small">${devStatus(d)}</div>` : nothing}
          <div class="row">${roleTag(d.role)}${k8s ? html`<rh-tag color="purple" compact>MicroShift</rh-tag>` : nothing}
            ${d.labels?.site ? html`<span class="kv-chip">site=${d.labels.site}</span>` : nothing}${d.labels?.line ? html`<span class="kv-chip">line=${d.labels.line}</span>` : nothing}
            ${d.labels?.['margo.org/onboarding'] === 'zero-touch' ? html`<rh-tag color="cyan" compact>${tr('ゼロタッチ', 'zero-touch')}</rh-tag>` : nothing}
            ${d.targets.some(t => t.profile.characteristics?.some(c => c.key === 'margo.org/deployment/compose')) ? profileKeyTag('margo.org/deployment/compose') : nothing}
            ${d.targets.some(t => t.profile.characteristics?.some(c => c.key === 'margo.org/deployment/helm')) ? profileKeyTag('margo.org/deployment/helm') : nothing}
            ${d.status !== 'active' ? html`<rh-tag color="red" compact>${tr('通信を停止中', 'retired')}</rh-tag>` : nothing}</div>
          <div class="statline">
            <span>${tr('デプロイ先', 'Targets')} <b>${d.targets.length}</b></span>
            <span>${tr('デプロイ', 'Deployments')} <b>${nd.length}</b>${ok ? html` <span style="color:#3d7317">●${ok}</span>` : nothing}${bad ? html` <span style="color:#b1380b">●${bad}</span>` : nothing}</span>
            <span>Manifest <b>v${d.manifestVersion}</b></span></div>
          <div class="foot"><span class="tiny muted grow">${tr('最後の通信', 'Last contact')}: ${ago(d.lastSeen)}</span>${d.flightctlDevice ? html`<rh-tag compact variant="outline">flightctl agent</rh-tag>` : modeTag(d.acquisitionMode)}</div>
        </div>`;
      })}</div>
      ${simPanel(devices.filter(d => d.labels?.['margo.org/simulated'] === 'true'))}`}`;
  },
};

// simulated devices (device simulator): a summary instead of one card each
function simPanel(sims) {
  if (!sims.length) return nothing;
  const bySite = {};
  sims.forEach(d => { const s = d.labels?.site || '—'; bySite[s] = bySite[s] || { n: 0, on: 0 }; bySite[s].n++; if (isOnline(d)) bySite[s].on++; });
  return html`<div class="panel"><h3>${tr(`シミュレーターのデバイス（${sims.length} 台）`, `Simulated devices (${sims.length})`)}</h3>
    <p class="small muted">${tr('ゼロタッチ登録で加わった模擬デバイスです。拠点ごとの状態は「フリート」で見られます。', 'Simulated devices onboarded zero-touch; see the Fleet page per site.')}</p>
    <div class="row">${Object.entries(bySite).map(([s, v]) => html`<rh-tag compact variant="outline">${s}: ${v.on}/${v.n} ${tr('オンライン', 'online')}</rh-tag>`)}
      <a href="#/fleet">${tr('フリートを開く →', 'Open the fleet →')}</a></div>
    <details class="small" style="margin-top:8px"><summary>${tr('一覧', 'List')}</summary><div class="dev-chips">${sims.map(d => html`<a class="dev-chip" href=${'#/devices/' + d.clientId}>${d.clientId}</a>`)}</div></details></div>`;
}

function addPanel(refresh) {
  if (issued) {
    const url = `${location.origin}/wfm/v1/clients/${issued.clientId}/bootstrap`;
    return html`<div class="panel" style="border-left:4px solid #3d7317">
      <div class="panel-h"><rh-icon set="ui" icon="check-circle"></rh-icon><h3>${tr(`${issued.clientId} を受け入れリストに追加しました`, `${issued.clientId} added to the accepted-client policy`)}</h3>
        <rh-button variant="link" @click=${() => { issued = null; state.rerender(); }}>${tr('閉じる', 'Close')}</rh-button></div>
      ${specNote(html`<p>${tr('デバイスの準備は「デバイス所有者」の仕事で、Margo 仕様の外側です。ここでは、Margo クライアントと OpenTelemetry コレクターを systemd（Quadlet）で動かすインストールスクリプトを管理サーバーが発行します。スクリプトには初回だけ使える登録トークンが入っており、クライアントはそれを使ってデバイス上で作った鍵の身元証明書を申請します（Margo の認証・認可フレームワークの enrolled 方式）。',
        'Preparing a device is the device owner\'s job, outside the Margo specification. The management server issues a bootstrap script that runs the management client and the OpenTelemetry collector as systemd (Quadlet) services. It carries a one-time enrollment authorization the client uses to obtain an identity certificate for its device-generated key (enrolled mode of the Margo identity and authorization framework).')}</p>`, ['credential-provisioning'], tr('デバイスの準備について', 'About device provisioning'))}
      <ol class="steps-v">
        <li><div class="step-n">1</div><div>${tr('スクリプトをダウンロードし、デバイスに root で実行します（1 回限り）', 'Download the script and run it once as root on the device')}<div style="margin-top:6px">
          <a class="cta-btn" style="border:1px solid var(--blue);color:var(--blue);padding:4px 12px" href=${url} download=${`margo-bootstrap-${issued.clientId}.sh`}>${tr('インストールスクリプト', 'Bootstrap script')} ↓</a></div>
          ${code(`curl -fsS ${url} | ssh root@<device> bash`, 'bash', { title: tr('例', 'Example') })}</div></li>
        <li><div class="step-n">2</div><div>${tr('数十秒でクライアントが証明書を受け取り、能力（Profile）を報告し、この一覧に「オンライン」で表示されます', 'Within seconds the client enrolls, reports its profile and shows up online here')}</div></li>
      </ol>
      <p class="small muted">${tr('デモの仮想マシンには deploy/60-standalone-devices.sh が同じことを SSH で行います。もう一度ダウンロードすると、新しい登録トークンが発行されます。', 'For the demo VMs, deploy/60-standalone-devices.sh does the same over SSH. Each download issues a new token.')}</p></div>`;
  }
  const f = addForm;
  const submit = async () => {
    try {
      issued = await api('/clients', { method: 'POST', body: f });
      addForm = null; refresh();
    } catch (e) { toast(tr('登録できませんでした', 'Registration failed'), errorText(e), 'danger'); }
  };
  return html`<div class="panel" style="border-left:4px solid #0066cc">
    <div class="panel-h"><rh-icon set="ui" icon="add-circle"></rh-icon><h3>${tr('デバイスを登録', 'Register a device')}</h3></div>
    <div class="grid cols-4">
      <label class="field"><span class="lbl">${tr('クライアント ID', 'Client ID')}</span><input type="text" placeholder="edge-03" .value=${f.clientId} @input=${e => { f.clientId = e.target.value; }}>
        <span class="help">${tr('証明書の ID（.../client/<ID>）の最後の部分', 'last segment of the SPIFFE ID')}</span></label>
      <label class="field"><span class="lbl">${tr('役割', 'Role')}</span><select @change=${e => { f.role = e.target.value; }}>
        ${[['device', tr('デバイス', 'device')], ['gateway', 'see-thru gateway']].map(([r, l]) => html`<option value=${r} ?selected=${f.role === r}>${l}</option>`)}</select></label>
      <label class="field"><span class="lbl">${tr('保守用アドレス（任意）', 'Maintenance address (optional)')}</span><input type="text" placeholder="192.168.150.31" .value=${f.address} @input=${e => { f.address = e.target.value; }}>
        <span class="help">${tr('ターミナル機能の SSH 接続先', 'used by the terminal (SSH)')}</span></label>
      <label class="row" style="align-self:center"><input type="checkbox" .checked=${f.k8s} @change=${e => { f.k8s = e.target.checked; }}>${tr('Kubernetes（MicroShift）がある', 'has Kubernetes (MicroShift)')}</label>
    </div>
    <div class="row end"><rh-button variant="tertiary" @click=${() => { addForm = null; state.rerender(); }}>${tr('キャンセル', 'Cancel')}</rh-button>
      <rh-button @click=${submit}>${tr('登録してインストールスクリプトを発行', 'Register and issue the bootstrap')}</rh-button></div></div>`;
}

async function approve(e, f, refresh) {
  try {
    await api(`/enrollments/${e.name}/approve`, { method: 'POST', body: { clientId: f.clientId, role: f.role, labels: e.labels?.['margo.org/k8s'] ? { 'margo.org/k8s': e.labels['margo.org/k8s'] } : {} } });
    delete approveForm[e.name];
    toast(tr('登録を承認しました', 'Enrollment approved'), tr(`${f.clientId}: Margo ゲートウェイの管理対象に加えました（プロファイルは flightctl のデバイス情報から作られます）`, `${f.clientId}: now managed by the Margo Gateway (profile derived from flightctl)`));
    refresh();
  } catch (err) { toast(tr('承認に失敗しました', 'Approval failed'), errorText(err), 'danger'); }
}

// ---------------------------------------------------------------------------
let settingsDraft = null;
let profView = 'visual';

const CHAR_JA = {
  'margo.org/deployment/compose': 'Compose 対応', 'margo.org/deployment/helm': 'Helm 対応', 'margo.org/resource/cpu': 'CPU', 'margo.org/resource/memory': 'メモリ',
  'margo.org/resource/storage': 'ストレージ', 'margo.org/peripherals': '周辺機器', 'margo.org/interfaces': '通信インタフェース',
  // Playground が独自に決めた特性（Margo 仕様には無い）
  'x-margo-demo/services': 'サービス（Playground 独自）', 'x-margo-demo/nameplate': '銘板（Playground 独自）',
};

export const detailPage = {
  poll: 5000,
  pausePoll: () => !!settingsDraft,
  async load([id]) {
    const [c, devices, deps] = await Promise.all([api('/clients/' + id), api('/devices'), api('/deployments')]);
    return { ...c, view: devices.find(d => d.clientId === id), deps: deps.filter(d => d.clientId === id && d.phase !== 'deleted') };
  },
  view({ client: c, manifest, flightctlDevice: fd, view: v, deps }, [id], refresh) {
    const act = async (a, body, msg) => {
      try { await api(`/clients/${id}/${a}`, { method: 'POST', body }); toast(msg || tr('完了しました', 'Done')); refresh(); } catch (e) { toast(tr('失敗しました', 'Failed'), errorText(e), 'danger'); }
    };
    const si = fd?.status?.systemInfo || v?.host || {};
    const virtual = c.role === 'virtual';
    const k8s = c.labels?.['margo.org/k8s'] === 'true';
    // registered only in the other mode: nothing on the device answers in this mode, so
    // only the gateway's own record (labels, decommission) can be changed here
    const other = v?.registeredInOtherMode;
    return html`
      <nav class="breadcrumb"><a href="#/devices">${tr('デバイス', 'Devices')}</a><span class="sep">›</span>${id}</nav>
      ${v?.registeredInOtherMode ? html`<rh-alert state="info"><h3 slot="header">${tr(`このモードでは使えません（${v.registeredInOtherMode} モードで登録）`, `Not used in this mode (registered in ${v.registeredInOtherMode} mode)`)}</h3>
        <p>${tr(`このデバイスは ${v.registeredInOtherMode} モードで登録したもので、いまのモードには登録されていません。ポリシーの対象やデプロイ先にはなりません。記録とラベルは残してあるので、${v.registeredInOtherMode} モードに戻すと元どおり使えます。いまのモードで使うには、このモードでデバイスを登録し直してください。`,
          `This device was registered in ${v.registeredInOtherMode} mode and is not registered in the running mode, so it is neither a policy target nor a deployment target. Its record and labels are kept: switch back to ${v.registeredInOtherMode} mode to use it again, or register it again in this mode.`)}</p></rh-alert>` : nothing}
      <div class="panel" style="display:flex;gap:20px;align-items:center;flex-wrap:wrap">
        ${osBadge(si, c.role)}
        <div class="grow" style="min-width:280px"><h1 style="margin:0">${id}</h1><div class="mono small muted">${c.flightctlDevice ? html`flightctl device ${c.flightctlDevice.slice(0, 16)}… · ${tr('Margo クライアントの役割はゲートウェイが代行', 'Management-client role played by the gateway')}` : c.spiffeId}</div>
          <div class="row" style="margin-top:8px">${roleTag(c.role)}${k8s ? html`<rh-tag color="purple" compact>MicroShift</rh-tag>` : nothing}
            ${c.status === 'active' ? html`<rh-tag color="green" compact>${tr('通信: 許可', 'relationship active')}</rh-tag>` : html`<rh-tag color="red" compact>${tr('通信を停止中（403 を返す）', 'retired (403)')}</rh-tag>`}
            ${virtual ? nothing : devStatus(v)}${c.flightctlDevice ? nothing : modeTag(c.acquisitionMode)}</div>
          ${virtual ? nothing : labelEditor(c, id, refresh)}</div>
        <div class="row">
          ${other ? html`<span class="small muted" style="max-width:340px">${tr(`ターミナル、通信の停止、証明書の更新は、${other} モードに戻すと使えます。`, `Terminal, retire and certificate renewal are available again in ${other} mode.`)}</span>` : html`
          ${virtual ? nothing : html`<rh-button icon="terminal" icon-set="ui" @click=${() => go('#/terminal/' + id)}>${tr('ターミナルを開く', 'Open terminal')}</rh-button>`}
          ${c.status === 'active' ? html`<rh-button variant="secondary" danger @click=${() => act('retire', undefined, tr('通信を停止しました。このデバイスからの要求は「許可されていません（403）」になります', 'Retired: requests now get 403'))}>${tr('通信を停止（retire）', 'Retire')}</rh-button>`
            : html`<rh-button variant="secondary" @click=${() => act('reinstate')}>${tr('通信を再開', 'Reinstate')}</rh-button>`}
          ${c.flightctlDevice ? nothing : html`<rh-button variant="secondary" @click=${() => act('rotate-svid', undefined, tr('証明書の更新を指示しました', 'Renewal requested'))}>${tr('証明書を更新', 'Renew certificate')}</rh-button>`}`}
          <rh-button variant="link" danger @click=${async () => {
            if (await confirmBox(tr('デバイスを廃止しますか？', 'Decommission this device?'), other ? tr(`このデバイスの記録（ラベル、デプロイを含む）を消します。${other} モードに戻しても元に戻りません。`, `Removes this device's record, labels and deployments included. Switching back to ${other} mode does not bring it back.`) : byMode(tr('flightctl からデバイスを削除し、受け入れリストとデプロイの記録も消します。', 'flightctl decommission + remove the relationship and its deployments.'), tr('受け入れリストとデプロイの記録を消します。以後このデバイスからの要求は 403 になります（デバイス上のソフトは deploy/uninstall.sh で削除します）。', 'Removes the relationship and its deployments; the device then gets 403 (remove its software with deploy/uninstall.sh).')), { ok: tr('廃止', 'Decommission'), danger: true })) {
              await api('/clients/' + id, { method: 'DELETE' }); go('#/devices');
            }
          }}>${tr('廃止', 'Decommission')}</rh-button></div>
      </div>
      <rh-tabs>
        <rh-tab slot="tab">${tr('プロファイル（能力）', 'Profiles')}</rh-tab>
        <rh-tab-panel>
          ${specNote(html`<p>${c.flightctlDevice ? tr('flightctl エージェントが報告するデバイス情報（CPU コア数・メモリ・アーキテクチャ・ネットワーク、デバイス所有者が追加した空き容量など）から、Margo ゲートウェイが Margo のプロファイルを組み立てます。形式は PUT /api/v1/profile/{workloadTargetId} で報告されるものと同じで、アプリを動かせるかどうかはこの内容で判断されます。この画面の「デバイス」や「配下の機器」は、仕様の用語では Workload Target（アプリの配置先）です。',
            'The Margo Gateway builds the Margo profile from the device facts the flightctl agent reports (CPU cores, memory, architecture, network, device-owner custom info). Same document as PUT /api/v1/profile/{workloadTargetId}; placement is evaluated against it. What this screen calls a device or a child is a Workload Target in the specification.')
            : tr('デバイスは「自分に何ができるか」（対応する技術・CPU・メモリ・周辺機器など）を PUT /api/v1/profile/{workloadTargetId} で管理サーバーに報告します。この画面の「デバイス」や「配下の機器」は、仕様の用語では Workload Target（アプリの配置先）です。何を報告するかは、対応するデプロイ技術（Compose、Helm）ごとの仕様が決めています。ゲートウェイ型のデバイスは、自分の後に配下の機器の分も報告します。アプリを動かせるかどうかは、この内容で判断されます。',
            'The client reports each Workload Target\'s capabilities with PUT /api/v1/profile/{workloadTargetId} (a device or a child on this screen is a Workload Target in the specification). Which characteristics to report is defined by each deployment technology specification (Compose, Helm). A see-thru gateway reports its children after itself. Placement constraints are evaluated against these.')}</p>`, ['profiles', 'deployment-technology-specifications'])}
          <div class="row" style="margin-bottom:16px">${seg([['visual', tr('一覧で表示', 'Visual'), 'thumbnail-view-small'], ['json', 'JSON (Profile)', 'file-code']], profView, x => { profView = x; state.rerender(); })}</div>
          ${(v?.targets || []).length ? v.targets.map(t => targetPanel(t)) : html`<div class="panel muted">${c.flightctlDevice ? tr('まだありません（flightctl エージェントがデバイス情報を報告すると作られます）。', 'Not yet: built once the flightctl agent reports its device status.') : tr('まだ報告がありません（Margo クライアントがインストールされると始まります）。', 'No profile reported yet.')}</div>`}
        </rh-tab-panel>
        <rh-tab slot="tab">${tr('デプロイ', 'Deployments')} (${deps.length})</rh-tab>
        <rh-tab-panel><div class="panel" style="padding:0">${!deps.length ? html`<p class="muted" style="padding:24px">${tr('なし', 'None.')}</p>` : html`<table class="simple"><thead><tr><th>${tr('デプロイメント', 'Deployment')}</th><th>workloadTargetId</th><th>${tr('方式', 'Tech')}</th><th>${tr('状態', 'Status')}</th></tr></thead><tbody>
          ${deps.map(d => html`<tr class="click" @click=${() => go('#/deployments/' + d.id)}><td><b>${d.doc.metadata.name}</b><div class="tiny muted">${d.appId} ${d.version}</div></td><td class="mono">${d.workloadTargetId}</td><td>${profileKeyTag(d.profileKey)}</td><td>${stateTag(d.status?.status?.state, { compact: true })}</td></tr>`)}</tbody></table>`}</div></rh-tab-panel>
        ${c.flightctlDevice || other ? nothing : html`<rh-tab slot="tab">${tr('確認の間隔と停止時間', 'Polling & downtime')}</rh-tab>
        <rh-tab-panel>${settingsPanel(c, id, refresh)}</rh-tab-panel>`}
        ${c.role === 'gateway' && !c.flightctlDevice && !other ? html`<rh-tab slot="tab">${tr('配下の機器', 'Child devices')}</rh-tab><rh-tab-panel>${childrenPanel(c, id, refresh)}</rh-tab-panel>` : nothing}
        <rh-tab slot="tab">State Manifest</rh-tab>
        <rh-tab-panel>
          ${specNote(html`<p>${c.flightctlDevice ? tr('このデバイスへの「指示書（あるべき状態）」です。デバイスに Margo クライアントはないので、Margo ゲートウェイがこの内容を flightctl のデバイス設定（アプリ・設定ファイル）に変換して届けます。バージョン（manifestVersion）は、状態報告の「採用したバージョン」として使われます。',
            'The device\'s desired state. With no Margo client on the device, the Margo Gateway translates it into the flightctl device spec; the manifestVersion is reported back as the adopted version.')
            : tr('このデバイスへの「指示書（あるべき状態）」です。決まった書式（JCS・RFC 8785）の JSON で、その sha256 が ETag になります。デバイスは前回の ETag を付けて取りに来るので、変化がなければ「変更なし（304）」とだけ返せます。',
            'The client\'s desired state: canonical JSON (RFC 8785), ETag = sha256. The client polls with If-None-Match and gets 304 when unchanged.')}</p>`, ['desired-state §State Manifest'])}
          <div class="grid cols-2"><div>${json(manifest, { title: `State Manifest v${c.manifestVersion}`, meta: c.manifestEtag })}
            ${c.flightctlDevice ? nothing : html`<dl class="props" style="margin-top:16px"><dt>${tr('最後に取りに来た時刻', 'Last fetched')}</dt><dd>${fmtTime(c.lastManifestGet)}</dd>
            <dt>${tr('最後に返した ETag', 'Last ETag served')}</dt><dd class="mono tiny break">${c.lastEtagServed || '—'}</dd></dl>`}</div>
          <div class="panel"><h4>${tr('指示書のバージョンの履歴', 'manifestVersion history')}</h4><table class="simple"><thead><tr><th>${tr('バージョン', 'Version')}</th><th>${tr('デプロイの数', 'Deployments')}</th><th>ETag</th><th>${tr('公開', 'Published')}</th></tr></thead><tbody>
            ${(c.manifestHistory || []).slice().reverse().slice(0, 30).map(h => html`<tr><td><b>v${h.version}</b></td><td>${h.deployments}</td><td class="mono tiny">${h.etag.slice(0, 22)}…</td><td class="small">${fmtTime(h.at)}</td></tr>`)}</tbody></table></div></div></rh-tab-panel>
        ${c.flightctlDevice ? nothing : html`<rh-tab slot="tab">${tr('証明書', 'Identity')}</rh-tab>
        <rh-tab-panel>${identityPanel(c, act, other)}</rh-tab-panel>`}
        ${virtual ? nothing : html`<rh-tab slot="tab">${tr('モニタリング', 'Observability')}</rh-tab>
        <rh-tab-panel><div class="panel"><h4>${tr('モニタリングデータの送信', 'Export observability data')}</h4>
          ${specNote(html`<p>${byMode(tr('デバイスのデータは、最初は外部へ送られません（仕様で決められています）。ここでオンにすると、中央への送信設定が flightctl でデバイスに届きます。',
            'Exporters are never pre-configured on the device. Enabling export adds an OTLP/HTTP exporter, delivered through flightctl.'),
            tr('デバイスのデータは、最初は外部へ送られません（仕様で決められています）。ここでオンにすると、Margo クライアントが管理サーバーから新しい設定を受け取り、デバイスのコレクターに中央への送信設定を入れます。',
            'Exporters are never pre-configured on the device. Enabling export lets the management client receive the new setting and add an OTLP/HTTP exporter to the device collector.'))}</p>`, ['observability'])}
          ${other ? html`<p class="small muted">${tr(`このデバイスは ${other} モードで登録したものなので、いまのモードでは設定を届けられません。送信の設定は ${other} モードに戻すと変えられます。`, `This device was registered in ${other} mode, so the running mode cannot deliver the setting. Change it in ${other} mode.`)}</p>` : nothing}
          <div class="row"><rh-switch id="exp" ?checked=${c.observabilityExport} ?disabled=${!!other} @change=${e => act('observability', { export: e.target.checked }, tr('コレクターの設定を配布しました', 'Collector configuration delivered'))}></rh-switch>
          <label for="exp">${c.observabilityExport ? tr('中央へ送信中', 'Exporting to the central collector') : tr('送信していません', 'Not exporting')}</label></div>
          ${k8s ? html`<p class="small">${tr('MicroShift のデバイスでは、クラスタ内のコレクター（margo-observability）が Kubernetes の状態やイベントも集めます。送るかどうかは、このスイッチに従います。',
            'On MicroShift, an in-cluster collector also gathers cluster, events, kubelet stats and k8s metadata and follows this switch.')}</p>` : nothing}
          <p><a href="#/observability">${tr('→ 届いたデータを見る', '→ View exported metrics')}</a></p></div></rh-tab-panel>
        ${other ? nothing : !isFctl() ? html`<rh-tab slot="tab">${tr('ホスト', 'Host')}</rh-tab>
        <rh-tab-panel>${specNote(html`<p>${tr('Margo クライアントが、自分のプロファイルの独自拡張（x-margo-demo-extensions）で報告したホストの情報です。表示のためだけに使い、配置の判定には使いません。',
            'Host facts the management client reports in a vendor extension of its own profile (x-margo-demo-extensions). For display only; never used for placement.')}</p>`, ['specification-extensions'], tr('この情報について', 'About this data'))}
          <div class="panel"><dl class="props">${Object.entries(si).map(([k, x]) => html`<dt>${k}</dt><dd class="small">${String(x)}</dd>`)}
            <dt>${tr('保守用アドレス', 'Maintenance address')}</dt><dd class="small">${v?.address || si.address || '—'} · <a href=${'#/terminal/' + id}>${tr('ターミナルを開く', 'Open terminal')}</a></dd></dl></div></rh-tab-panel>` : html`
        <rh-tab slot="tab">flightctl</rh-tab>
        <rh-tab-panel><div class="grid cols-2"><div class="panel"><h4>${tr('システム情報', 'System info')}</h4><dl class="props">
          ${Object.entries(si).filter(([, x]) => typeof x === 'string').map(([k, x]) => html`<dt>${k}</dt><dd class="small">${x}</dd>`)}</dl></div>
          <div class="panel"><h4>${tr('アプリ（flightctl エージェントの報告）', 'Applications (agent status)')}</h4>${(fd?.status?.applications || []).map(a => html`<div class="row small" style="padding:4px 0"><b class="mono grow">${a.name}</b><rh-tag compact>${a.status}</rh-tag><span class="muted">${a.ready || ''}</span></div>`)}</div></div>
          <details class="panel"><summary>${tr('flightctl のデバイス情報（spec + status）', 'Device resource (spec + status)')}</summary>${json(fd)}</details></rh-tab-panel>`}`}
      </rh-tabs>`;
  },
};

function charValue(c) {
  const p = c.properties;
  if (!p || (typeof p === 'object' && !Object.keys(p).length)) return html`<span class="muted">${tr('対応', 'supported')}</span>`;
  if (p.vendor || p.modelNumber) return html`${p.vendor} ${p.modelNumber}<div class="tiny muted mono">${p.serialNumber || ''}</div>`;
  if (p.cpus) return p.cpus.map(x => `${x.cores} cores ${x.architecture || ''}`).join(', ');
  if (p.available !== undefined) return `${p.available} GiB ${tr('利用可能', 'available')}`;
  if (p.peripherals) return p.peripherals.map(x => [x.type, x.manufacturer].filter(Boolean).join(' ')).join(', ') || '—';
  if (p.interfaces) return p.interfaces.map(x => x.type).join(', ');
  if (p.otelCollector !== undefined) return `otelCollector: ${p.otelCollector}`;
  return html`<span class="mono tiny">${JSON.stringify(p)}</span>`;
}

function targetPanel(t) {
  return html`<div class="panel"><div class="panel-h"><rh-icon set="ui" icon=${t.parent ? 'cubes' : 'server'}></rh-icon><h4 class="mono">${t.workloadTargetId}</h4>
    ${t.parent ? html`<rh-tag color="purple" variant="outline" compact>${tr(`${t.parent} の配下`, `child of ${t.parent}`)}</rh-tag>` : nothing}
    <span class="small muted">revision ${t.revision} · ${ago(t.updatedAt)}</span></div>
    ${profView === 'json' ? json(t.profile, { title: 'Profile', meta: `PUT /api/v1/profile/${t.workloadTargetId.replaceAll('/', '%2F')}` }) : !t.profile.characteristics?.length
      ? html`<p class="small muted">${tr('能力の報告が空です。自分ではアプリを動かさず、配下の機器へ中継するゲートウェイです。', 'Empty characteristics: a gateway that does not host workloads.')}</p>`
      : html`<div class="grid cols-4">${t.profile.characteristics.map(c => html`<div class="panel flat" style="padding:12px 14px;margin:0">
          <div class="small muted">${tr(CHAR_JA[c.key] || c.key, c.key)}</div><div style="font-weight:500">${charValue(c)}</div><div class="mono tiny muted">${c.key}</div></div>`)}</div>`}
    ${t.extensions && Object.keys(t.extensions).length ? html`<p class="small">${tr('独自の拡張（配置の判定には使いません）', 'Extensions (not used for placement)')}: ${Object.keys(t.extensions).join(', ')}</p>` : nothing}
    ${t.mapping ? html`<details><summary class="small">${tr('独自の用語の対応付け', 'Profile mapping')}</summary>${json(t.mapping)}</details>` : nothing}</div>`;
}

function identityPanel(c, act, other) {
  return html`<div class="grid cols-2"><div class="panel"><dl class="props">
    <dt>SPIFFE ID</dt><dd class="mono small">${c.spiffeId}</dd>
    <dt>${tr('受け入れリスト', 'Accepted-client policy')}</dt><dd>${c.status === 'active' ? tr('登録済み', 'listed (explicit entry)') : tr('停止中 — 要求は「許可されていません（403）」', 'retired — 403 not-authorized')}</dd>
    <dt>${tr('受け取り方', 'Acquisition mode')}</dt><dd>${modeTag(c.acquisitionMode)}
      <div class="small muted">${c.acquisitionMode === 'enrolled'
        ? tr('鍵はデバイス上で作ります（/var/lib/margo/identity/svid.key）。証明書の発行申請は /var/lib/margo/identity/svid.csr に出力されます。', 'Key generated on the device; certificate signing request exported to /var/lib/margo/identity/svid.csr.')
        : tr('管理サーバーが鍵と証明書を作り、flightctl で届けます（/etc/margo/svid.key）。', 'Key and certificate generated by the certificate issuing service and placed by flightctl.')}</div></dd>
    ${!isFctl() && c.acquisitionMode === 'enrolled' && c.role !== 'virtual' ? html`<dt>${tr('登録トークンの届け方', 'Token delivery')}</dt><dd class="small muted">${tr('インストールスクリプトに入れて届けます（デバイス一覧の「デバイスを登録」、または deploy/60-standalone-devices.sh）', 'inside the bootstrap script (Register device, or deploy/60-standalone-devices.sh)')}</dd>` : nothing}
    ${c.acquisitionMode === 'enrolled' ? html`<dt>${tr('登録トークン（初回用の合言葉）', 'Enrollment authorization')}</dt><dd>${c.enrollToken ? html`<rh-tag color="blue" compact>${tr('届け済み・未使用', 'pending')}</rh-tag>` : html`<rh-tag color="gray" compact>${tr('使用済み', 'consumed')}</rh-tag> <span class="small muted">${tr('更新時は今の証明書で本人確認', 'renewals use the current certificate')}</span>`}</dd>` : nothing}
    <dt>${tr('証明書のシリアル番号', 'Certificate serial')}</dt><dd class="mono small">${c.svidSerial || '—'}</dd>
    <dt>${tr('発行', 'Issued')}</dt><dd>${fmtTime(c.svidIssuedAt)}</dd>
    <dt>${tr('有効期限', 'Expires')}</dt><dd>${fmtTime(c.svidNotAfter)} <span class="small muted">(${tr('期限の半分で自動更新', 'renewed at half-life')})</span></dd>
    <dt>${tr('持っている CA 一覧', 'Trust bundle held')}</dt><dd>spiffe_sequence ${c.bundleSeqSeen || '—'} <span class="small muted">(${ago(c.bundleFetchedAt)})</span></dd>
    <dt>${tr('最後の通信', 'Last authenticated request')}</dt><dd>${fmtTime(c.lastSeen)}</dd></dl>
    ${c.role === 'virtual' || other ? nothing : html`<div class="row" style="margin-top:16px">
      <rh-button variant="secondary" @click=${() => act('rotate-svid', undefined, tr('更新を指示しました', 'Renewal requested'))}>${tr('更新を指示', 'Request renewal')}</rh-button>
      ${c.acquisitionMode === 'enrolled'
        ? html`<rh-button variant="secondary" @click=${() => act('reenroll')}>${tr('新しい登録トークンを発行', 'New enrollment authorization')}</rh-button>
               `
        : html`<rh-button variant="link" @click=${() => act('acquisition', { mode: 'enrolled' })}>${tr('デバイスが鍵を作る方式（enrolled）に切り替え', 'Switch to enrolled')}</rh-button>`}</div>`}</div>
    <div class="panel"><h4>${tr('発行履歴', 'Issuance history')}</h4>${!(c.issuanceHistory || []).length ? html`<p class="muted small">${tr('まだありません。', 'None yet.')}</p>` : html`
      <table class="simple"><thead><tr><th>${tr('発行', 'Issued')}</th><th>${tr('方式', 'How')}</th><th>${tr('シリアル番号', 'Serial')}</th><th>${tr('信頼の起点（ルート CA）', 'Anchor')}</th></tr></thead><tbody>
      ${c.issuanceHistory.slice().reverse().map(h => html`<tr><td class="small">${fmtTime(h.at)}</td><td><rh-tag compact variant="outline">${h.mode}</rh-tag></td><td class="mono tiny">${h.serial.slice(0, 16)}</td><td class="small">${h.anchor}</td></tr>`)}</tbody></table>`}
      ${c.lastCsr ? html`<details><summary class="small">${tr('最後に受け取った証明書の発行申請', 'Last certificate signing request received')}</summary>${code(c.lastCsr, '', { title: 'PKCS#10' })}</details>` : nothing}</div></div>`;
}

function dayBar(windows) {
  const toMin = s => { const [h, m] = (s || '0:0').split(':').map(Number); return h * 60 + m; };
  const now = new Date(); const nowMin = now.getHours() * 60 + now.getMinutes();
  const segs = [];
  for (const w of windows || []) {
    const a = toMin(w.start), b = toMin(w.end);
    if (a <= b) segs.push([a, b]); else { segs.push([a, 1440]); segs.push([0, b]); }
  }
  return html`<div class="daybar">${!segs.length ? html`<div class="w" style="left:0;width:100%;opacity:.5"></div>` : segs.map(([a, b]) => html`<div class="w" style=${`left:${a / 14.4}%;width:${(b - a) / 14.4}%`}></div>`)}
    <div class="now" style=${`left:${nowMin / 14.4}%`} title=${tr('現在時刻', 'now')}></div></div>
    <div class="dayscale">${[0, 3, 6, 9, 12, 15, 18, 21, 24].map(h => html`<span>${h}:00</span>`)}</div>`;
}

function settingsPanel(c, id, refresh) {
  const s = settingsDraft || c.settings;
  const edit = f => { settingsDraft = { ...(settingsDraft || structuredClone(c.settings)), ...f }; state.rerender(); };
  const toLocal = t => { if (!t) return ''; const d = new Date(t); return new Date(d.getTime() - d.getTimezoneOffset() * 60000).toISOString().slice(0, 16); };
  const now = Date.now();
  return html`${specNote(html`<p>${tr('デバイスが管理サーバーに指示を確認しに来る「間隔」と「時間帯」、そして事前に分かっている「停止時間」を、利用者が設定できます。停止時間中はデバイスは通信せず、つながらなくてもエラーとして扱いません。',
    'End users must be able to configure the polling interval rate, the polling period and known downtime. During downtime the client neither communicates nor retries.')}</p>`, ['api-requirements-and-security §Extended WFM Client Downtime'])}
    <div class="panel">
    <label class="field"><span class="lbl">${tr('確認の間隔（秒）', 'Polling interval (seconds)')}</span>
      <input type="number" min="5" style="max-width:200px" .value=${s.pollingIntervalSeconds} @input=${e => edit({ pollingIntervalSeconds: +e.target.value })}>
      <span class="help">${tr('新しい指示がないかを確認する頻度です', 'How often the client checks for updates')}</span></label>
    <fieldset><legend>${tr('確認する時間帯', 'Polling period')}</legend>
      ${dayBar(s.pollingWindows)}<p class="small muted">${(s.pollingWindows || []).length ? tr('青い時間帯だけ確認します（赤線は現在時刻）', 'The client polls only in the blue windows (red line = now)') : tr('時間帯の指定なし = 常に確認', 'No windows = always')}</p>
      ${(s.pollingWindows || []).map((w, i) => html`<div class="row" style="margin-bottom:8px">
        <input type="time" style="max-width:150px" .value=${w.start} @input=${e => { const p = [...s.pollingWindows]; p[i] = { ...w, start: e.target.value }; edit({ pollingWindows: p }); }}> –
        <input type="time" style="max-width:150px" .value=${w.end} @input=${e => { const p = [...s.pollingWindows]; p[i] = { ...w, end: e.target.value }; edit({ pollingWindows: p }); }}>
        <rh-button variant="link" danger @click=${() => edit({ pollingWindows: s.pollingWindows.filter((_, j) => j !== i) })}>${tr('削除', 'Remove')}</rh-button></div>`)}
      <rh-button variant="tertiary" icon="add-circle" icon-set="ui" @click=${() => edit({ pollingWindows: [...(s.pollingWindows || []), { start: '08:00', end: '18:00' }] })}>${tr('時間帯を追加', 'Add window')}</rh-button></fieldset>
    <fieldset><legend>${tr('予定された停止時間（ダウンタイム）', 'Known downtime')}</legend>
      ${(s.downtime || []).map((w, i) => {
        const active = now >= new Date(w.start).getTime() && now < new Date(w.end).getTime();
        return html`<div class="row" style="margin-bottom:8px">${active ? html`<rh-tag color="orange" compact>${tr('停止中', 'active')}</rh-tag>` : nothing}
        <input type="datetime-local" style="max-width:230px" .value=${toLocal(w.start)} @input=${e => { const p = [...s.downtime]; p[i] = { ...w, start: new Date(e.target.value).toISOString() }; edit({ downtime: p }); }}> –
        <input type="datetime-local" style="max-width:230px" .value=${toLocal(w.end)} @input=${e => { const p = [...s.downtime]; p[i] = { ...w, end: new Date(e.target.value).toISOString() }; edit({ downtime: p }); }}>
        <input type="text" style="max-width:200px" placeholder=${tr('理由', 'reason')} .value=${w.reason || ''} @input=${e => { const p = [...s.downtime]; p[i] = { ...w, reason: e.target.value }; edit({ downtime: p }); }}>
        <rh-button variant="link" danger @click=${() => edit({ downtime: s.downtime.filter((_, j) => j !== i) })}>${tr('削除', 'Remove')}</rh-button></div>`;
      })}
      <rh-button variant="tertiary" icon="add-circle" icon-set="ui" @click=${() => edit({ downtime: [...(s.downtime || []), { start: new Date(now).toISOString(), end: new Date(now + 5 * 60000).toISOString(), reason: tr('保守作業', 'maintenance') }] })}>${tr('今から 5 分間の停止を追加', 'Add downtime (next 5 min)')}</rh-button></fieldset>
    <fieldset><legend>${tr('デバイス所有者が申告するハードウェア', 'Declared hardware (device owner)')}</legend>
      <label class="field"><span class="lbl">${tr('周辺機器（JSON 配列）', 'Peripherals (JSON array)')}</span><textarea style="min-height:60px" @change=${e => { try { edit({ declaredPeripherals: JSON.parse(e.target.value || '[]') }); } catch { toast(tr('JSON が不正です', 'Invalid JSON'), '', 'danger'); } }}>${JSON.stringify(s.declaredPeripherals || [])}</textarea>
      <span class="help">${tr('例', 'e.g.')} [{"type":"camera","manufacturer":"Basler"}] — margo.org/peripherals ${tr('として管理サーバーに報告されます', 'is reported')}</span></label>
      <label class="field"><span class="lbl">${tr('追加の通信インタフェース', 'Additional interfaces')}</span><input type="text" .value=${(s.declaredInterfaces || []).join(',')} @change=${e => edit({ declaredInterfaces: e.target.value.split(',').map(x => x.trim()).filter(Boolean) })}>
      <span class="help">${tr('カンマ区切り', 'comma separated')}: wifi, cellular, bluetooth, usb, canbus, rs232</span></label></fieldset>
    <div class="row end">${settingsDraft ? html`<rh-button variant="tertiary" @click=${() => { settingsDraft = null; state.rerender(); }}>${tr('変更を破棄', 'Discard')}</rh-button>` : nothing}
      <rh-button ?disabled=${!settingsDraft} @click=${async () => {
        try { await api(`/clients/${id}/settings`, { method: 'PUT', body: settingsDraft }); settingsDraft = null; toast(tr('保存しました', 'Saved'), byMode(tr('flightctl でデバイスの /etc/margo/client.yaml に届けられます', 'Delivered to /etc/margo/client.yaml via flightctl'), tr('Margo クライアントが次の確認のときに管理サーバーから受け取ります', 'The management client picks it up at its next poll'))); refresh(); }
        catch (e) { toast(tr('拒否されました', 'Rejected'), errorText(e), 'danger'); }
      }}>${tr('保存', 'Save')}</rh-button></div></div>`;
}

function childrenPanel(c, id, refresh) {
  const s = c.settings;
  const save = async children => {
    try { await api(`/clients/${id}/settings`, { method: 'PUT', body: { ...s, children } }); toast(tr('配下の機器を更新しました', 'Children updated'), tr('ゲートウェイが配下の機器の能力を報告し直します', 'The gateway re-reports child profiles')); refresh(); }
    catch (e) { toast(tr('拒否されました', 'Rejected'), errorText(e), 'danger'); }
  };
  return html`${specNote(html`<p>${tr(`ゲートウェイ型のデバイスは、自分の能力の後に、配下の機器ごとの能力を報告します。配下の機器の ID は ${id}/<機器名> で、URL では区切りの「/」を %2F に置き換えて 1 つの区切りにします（PUT /api/v1/profile/${id}%2F<機器名>）。配下の機器へのデプロイはゲートウェイが行います。機器を指定する方法（${id}/<機器名>）と、ゲートウェイにおまかせする方法（${id}/*）があります。機器を「到達不能」にすると、エラーコード 102 を体験できます。配下の機器も、仕様の用語では Workload Target です。`,
    `A see-thru gateway reports its children after itself. A child Workload Target is named ${id}/<child>; in the route each "/" is percent-encoded as %2F (PUT /api/v1/profile/${id}%2F<child>). The gateway deploys to them — directed (${id}/<child>) or autonomous (${id}/*). Make a child unreachable to see reserved error 102.`)}</p>`, ['profiles §gateways', 'deployment-status §reserved codes'])}
    <div class="grid cols-3">${(s.children || []).map((ch, i) => html`<div class="card">
      <div class="head"><rh-icon set="ui" icon="cubes" size="lg"></rh-icon><div class="grow"><div class="name mono">${id}/${ch.id}</div><div class="small muted">${ch.vendor} ${ch.model} · ${ch.serial}</div></div></div>
      <div class="statline"><span><b>${ch.cores}</b> cores</span><span><b>${ch.memoryGiB}</b> GiB</span><span><b>${ch.storageGiB}</b> GiB ${tr('ストレージ', 'storage')}</span></div>
      <div class="small">${tr('周辺機器', 'Peripherals')}: ${(ch.peripherals || []).map(p => p.type).join(', ') || '—'}</div>
      <div class="foot"><rh-switch id=${'r' + i} ?checked=${ch.reachable} @change=${e => { const k = structuredClone(s.children); k[i].reachable = e.target.checked; save(k); }}></rh-switch>
        <label for=${'r' + i} class="small grow">${ch.reachable ? tr('到達可能', 'reachable') : tr('到達不能（102）', 'unreachable (102)')}</label>
        <rh-button variant="link" danger @click=${() => save(s.children.filter((_, j) => j !== i))}>${tr('削除', 'Remove')}</rh-button></div></div>`)}
      <div class="card click" style="align-items:center;justify-content:center;border-style:dashed" @click=${() => { const n = (s.children || []).length + 1; save([...(s.children || []), { id: 'sensor-' + String.fromCharCode(96 + n), vendor: 'Northstar Industrial Devices', model: 'NS-IO-300', serial: 'NS' + Date.now() % 100000, cores: 2, memoryGiB: 2, storageGiB: 16, reachable: true, peripherals: [] }]); }}>
        <rh-icon set="ui" icon="add-circle" size="lg"></rh-icon><b>${tr('配下の機器を追加', 'Add child device')}</b></div></div>`;
}

// operator labels (site, line, ...) used by fleet policies and site settings
let labelDraft = null;
function labelEditor(c, id, refresh) {
  const own = Object.entries(c.labels || {}).filter(([k]) => !k.startsWith('margo.org/'));
  if (!labelDraft || labelDraft.id !== id) {
    return html`<div class="row" style="margin-top:8px"><span class="small muted">${tr('ラベル', 'Labels')}:</span>
      ${own.length ? own.map(([k, v]) => html`<span class="kv-chip">${k}=${v}</span>`) : html`<span class="small muted">${tr('なし', 'none')}</span>`}
      ${c.labels?.['margo.org/onboarding'] === 'zero-touch' ? html`<rh-tag color="cyan" compact>${tr('ゼロタッチ登録', 'zero-touch onboarded')}</rh-tag>` : nothing}
      <rh-button variant="link" @click=${() => { labelDraft = { id, site: c.labels?.site || '', line: c.labels?.line || '', extra: own.filter(([k]) => k !== 'site' && k !== 'line') }; state.rerender(); }}>${tr('編集', 'Edit')}</rh-button></div>`;
  }
  const save = async () => {
    const body = Object.fromEntries(labelDraft.extra);
    if (labelDraft.site) body.site = labelDraft.site;
    if (labelDraft.line) body.line = labelDraft.line;
    try { await api(`/clients/${id}/labels`, { method: 'PUT', body }); labelDraft = null; toast(tr('ラベルを保存しました', 'Labels saved'), tr('条件に合うフリートのポリシーが、このデバイスにも自動で適用されます', 'Matching fleet policies now apply to this device')); refresh(); }
    catch (e) { toast(tr('失敗しました', 'Failed'), errorText(e), 'danger'); }
  };
  return html`<div class="label-edit" style="margin-top:8px"><span class="small">site</span><input type="text" .value=${labelDraft.site} @input=${e => { labelDraft.site = e.target.value; }}>
    <span class="small">line</span><input type="text" .value=${labelDraft.line} @input=${e => { labelDraft.line = e.target.value; }}>
    <rh-button @click=${save}>${tr('保存', 'Save')}</rh-button><rh-button variant="link" @click=${() => { labelDraft = null; state.rerender(); }}>${tr('キャンセル', 'Cancel')}</rh-button></div>`;
}
