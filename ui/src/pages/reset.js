// Demo reset: one button that brings the demo back to its starting point.
import { html, render, nothing } from 'lit';
import { tr } from '../i18n.js';
import { api, errorText, isFctl } from '../lib.js';

const TOUR_KEY = 'margo.tour';

// Workload apps the WFM placed on a device are named m-<deployment-id>-<component>.
const margoApps = dev => {
  const st = (dev?.status?.applications || []).map(a => a.name);
  const sp = (dev?.spec?.applications || []).map(a => a.name);
  return [...new Set([...st, ...sp])].filter(n => n.startsWith('m-'));
};

export function openReset(after) {
  const d = document.createElement('dialog');
  d.className = 'modal reset-modal';
  document.body.append(d);
  const st = { catalog: false, tour: true, phase: 'ask', result: null, devices: [], error: '' };
  const close = () => { d.close(); d.remove(); if (st.phase === 'done' && after) after(); };

  const poll = async () => {
    if (!d.isConnected) return;
    try {
      const devs = (await api('/devices')).filter(x => x.role !== 'virtual' && !x.parent);
      const recs = await api('/deployments');
      const rows = !isFctl() ? devs.map(x => {
        // standalone: the device's WFM client uninstalls and reports "removed"
        const left = recs.filter(r => r.clientId === x.clientId && r.autoPurge).map(r => r.id);
        return { id: x.clientId, left, done: left.length === 0, info: '' };
      }) : await Promise.all(devs.map(async x => {
        const c = await api('/clients/' + x.clientId).catch(() => null);
        const fd = c?.flightctlDevice;
        const left = margoApps(fd);
        const upToDate = fd?.status?.updated?.status === 'UpToDate';
        return { id: x.clientId, left, done: left.length === 0 && upToDate, info: fd?.status?.updated?.status || '' };
      }));
      st.devices = rows;
      st.pendingRecords = recs.filter(x => x.autoPurge).length;
      if (rows.every(r => r.done) && st.pendingRecords === 0) st.phase = 'done';
    } catch (e) { st.error = errorText(e); }
    draw();
    if (st.phase === 'running') setTimeout(poll, 3000);
  };

  const run = async () => {
    st.phase = 'running'; draw();
    try {
      st.result = await api('/demo/reset', { method: 'POST', body: { catalog: st.catalog } });
      if (st.tour) localStorage.removeItem(TOUR_KEY);
      poll();
    } catch (e) { st.phase = 'ask'; st.error = errorText(e); draw(); }
  };

  const item = (ok, text) => html`<li class=${ok ? 'ok' : ''}><rh-icon set="ui" icon=${ok ? 'check-circle' : 'in-progress'}></rh-icon>${text}</li>`;

  const draw = () => render(html`
    <h3>${tr('デモを最初からやり直す', 'Reset the demo')}</h3>
    ${st.phase === 'ask' ? html`
      <p>${tr('デモの途中で行った操作を取り消し、最初の状態に戻します。', 'Undo everything done during the demo and return to the starting point.')}</p>
      <ul class="reset-list">
        <li>${tr('すべてのデプロイを削除（デバイス上のアプリも削除されます）', 'Delete all deployments (apps are removed from the devices)')}</li>
        <li>${tr('フリートのポリシーを削除', 'Delete fleet policies')}</li>
        <li>${tr('ゼロタッチ登録したデバイスを削除（シミュレーターはすぐに。実機はアプリの削除後に登録を消し、「受け入れ待ち」に戻ります）', 'Remove zero-touch onboarded devices (simulated at once; real devices after their apps are removed, then they wait to be accepted again)')}</li>
        <li>${tr('デバイスごとの設定（確認の間隔・停止時間・配下の機器・データ送信）を初期値に戻す', 'Restore per-device settings (polling, downtime, gateway children, export)')}</li>
        <li>${tr('通信を停止したデバイスを再開し、API プレイグラウンドの仮想デバイスを削除', 'Re-activate retired clients and remove the playground client')}</li>
        <li>${tr('メンテナンスモードとアクセス回数の制限をオフにし、通信モニターを空にする', 'Turn off maintenance mode and rate limiting; clear the monitor')}</li>
      </ul>
      <label class="row small"><input type="checkbox" .checked=${st.tour} @change=${e => { st.tour = e.target.checked; }}>${tr('仕様ツアーのチェックも消す', 'Clear the spec tour progress')}</label>
      <label class="row small"><input type="checkbox" .checked=${st.catalog} @change=${e => { st.catalog = e.target.checked; }}>${tr('アプリカタログも空にする（レジストリからの登録から始めたい場合）', 'Empty the catalog too (start from registering packages)')}</label>
      <p class="tiny muted">${tr('ほかのデバイスは登録をそのまま残し、アプリと設定だけを初期状態に戻します。証明書（ルート CA）もそのままです。', 'Other devices stay enrolled; only their apps are reset. The trust domain\'s certificate infrastructure is kept.')}</p>
      ${st.error ? html`<p class="err-list">${st.error}</p>` : nothing}
      <div class="row end"><button class="btn secondary" @click=${close}>${tr('キャンセル', 'Cancel')}</button>
        <button class="btn danger" @click=${run}>${tr('やり直す', 'Reset')}</button></div>` : html`
      <ul class="reset-progress">
        ${item(!!st.result, tr(`管理サーバーの状態を初期化（デプロイ ${st.result?.deploymentsRemoved ?? '…'} 件を削除）`, `Management server state reset (${st.result?.deploymentsRemoved ?? '…'} deployments removed)`))}
        ${st.devices.map(r => item(r.done, html`${r.id}: ${r.done ? tr('アプリの削除が完了', 'apps removed') : tr(`アプリを削除中（残り ${r.left.length}）`, `removing apps (${r.left.length} left)`)}
          <span class="tiny muted">${r.info}</span>`))}
        ${st.result ? item(st.pendingRecords === 0, st.pendingRecords === 0 ? tr('デバイスからの「削除済み」の報告を受け取りました', 'Removal reported by the devices') : tr(`デバイスからの「削除済み」の報告を待っています（残り ${st.pendingRecords ?? '…'}）`, `waiting for removal reports (${st.pendingRecords ?? '…'} left)`)) : nothing}
      </ul>
      ${st.phase === 'done' ? html`<p><b>${tr('最初の状態に戻りました。デモを始められます。', 'Back to the starting point. Ready for the demo.')}</b></p>`
        : html`<p class="small muted">${tr('デバイスが次に指示を確認しに来たときに、アプリが削除されます（数十秒かかります）。', 'Devices remove the apps on their next poll (takes some seconds).')}</p>`}
      <div class="row end"><button class="btn primary" @click=${close}>${st.phase === 'done' ? tr('ホームへ', 'Go home') : tr('閉じる（裏で続行）', 'Close (continues)')}</button></div>`}
  `, d);
  d.addEventListener('cancel', e => { e.preventDefault(); close(); });
  draw();
  d.showModal();
}
