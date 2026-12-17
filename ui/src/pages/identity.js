import { html, nothing } from 'lit';
import { api, toast, errorText, ago, fmtTime, json, code, pageHeader, specNote, modeTag, confirmBox, state, editor, byMode, isFctl } from '../lib.js';
import { tr } from '../i18n.js';

// Margo client mechanisms (devices in flightctl mode hold no Margo credentials)
const marg = (_fctl, margo) => margo;

let csrDraft = { client: '', csr: '' }, signed = null;

export const page = {
  poll: 5000,
  pausePoll: () => !!csrDraft.csr,
  async load() {
    const [id, devices, rot] = await Promise.all([api('/identity'), api('/devices'), api('/identity/rotation')]);
    return { id, devices, rot };
  },
  view({ id, devices, rot }, _p, refresh) {
    const step = async (s, force = false) => {
      if (force && !(await confirmBox(tr('強制的に進めますか？', 'Force this step?'), tr('まだ新しい証明書に切り替わっていないデバイスは、追いつくまで通信できなくなります。', 'Clients that have not caught up will fail to authenticate until they recover.'), { ok: tr('強制的に進める', 'Force'), danger: true }))) return;
      try { await api(`/identity/rotation/${s}${force ? '?force=true' : ''}`, { method: 'POST' }); toast(tr('証明書の切り替え', 'Rotation'), tr(`手順「${s}」を実行しました`, `step "${s}" done`)); refresh(); }
      catch (e) { toast(tr('この手順はまだ実行できません', 'Step refused'), errorText(e), 'danger'); }
    };
    const saveSettings = async e => {
      e.preventDefault();
      const f = new FormData(e.target);
      try {
        await api('/identity/settings', { method: 'PUT', body: { refreshHint: +f.get('hint'), svidLifetimeHours: +f.get('life'), defaultAcquisition: f.get('mode') } });
        toast(tr('証明書の設定を保存しました', 'Identity settings saved'), byMode(tr('管理サーバーの証明書とトラストバンドルに反映されます', 'Applied to the management server certificate and the trust bundle'), tr('各デバイスが次の確認で管理サーバーから受け取ります（信頼する CA の一覧はトラストバンドルで届きます）', 'Picked up by each client at its next poll (anchors through the trust bundle)'))); refresh();
      } catch (err) { toast(tr('失敗しました', 'Failed'), errorText(err), 'danger'); }
    };
    const sign = async () => {
      try { signed = await api(`/clients/${csrDraft.client}/sign-csr`, { method: 'POST', body: { csr: csrDraft.csr } }); csrDraft = { client: '', csr: '' }; toast(tr('証明書の発行申請に署名しました', 'Signing request signed'), byMode(tr('署名した証明書チェーンを返しました', 'Chain returned'), tr('Margo クライアントが次の確認で証明書を受け取ります', 'The client fetches the chain at its next poll'))); refresh(); }
      catch (e) { toast(tr('証明書の発行申請を受け付けられませんでした', 'Signing request rejected'), errorText(e), 'danger'); }
    };
    const ph = rot.phase;
    const steps = [
      { n: 1, t: tr('新しいルート CA を追加で公開', 'Publish both anchors'), d: tr('次に使うルート CA と発行用 CA を作り、今のルート CA と並べて「信頼する CA の一覧（トラストバンドル）」に載せます。', 'Create a successor root + issuing CA and add the new anchor next to the current one.'), done: ph !== 'idle', cur: ph === 'idle',
        act: html`<rh-button @click=${() => step('publish')}>${tr('切り替えを開始', 'Start rotation')}</rh-button>` },
      { n: 2, t: tr('全デバイスに行き渡るのを待つ', 'Wait for propagation'), d: html`${tr(`すべてのデバイスが CA の一覧を取り直すまで待ちます（取り直す間隔の目安 = ${rot.refreshHint} 秒`, `Every verifier must refresh the bundle (spiffe_refresh_hint = ${rot.refreshHint}s`)}${rot.propagationBy && !rot.propagationBy.startsWith('0001') ? html`, ${tr('目安', 'earliest')} ${fmtTime(rot.propagationBy)}` : nothing}）。${tr('デバイスが一覧を取りに来たときに、どこまで行き渡ったかを確認できます。', 'Progress is observed from clients presenting their identity certificate while refreshing.')}`,
        done: ph === 'switched' || (ph === 'published' && rot.propagated), cur: ph === 'published' && !rot.propagated },
      { n: 3, t: tr('新しい CA で発行を開始', 'Switch issuance'), d: tr('これ以降の証明書（管理サーバー自身のものも含む）は新しい CA で発行します。デバイスで鍵を作る方式（enrolled）は自動で申請し直し、管理サーバーが鍵を作る方式（installed）は新しい証明書が届けられます。', 'New identity certificates (including the management server\'s) chain to the new anchor; enrolled clients renew with a signing request, installed clients are re-provisioned.'), done: ph === 'switched', cur: ph === 'published',
        act: html`<rh-button ?disabled=${!rot.propagated} @click=${() => step('switch')}>${tr('新しい CA で発行を開始', 'Switch issuance')}</rh-button>
          ${!rot.propagated ? html`<rh-button variant="link" danger @click=${() => step('switch', true)}>${tr('待たずに進める', 'Force')}</rh-button>` : nothing}
          <rh-button variant="secondary" @click=${() => step('abort')}>${tr('切り替えを中止', 'Abort rotation')}</rh-button>` },
      { n: 4, t: tr('古いルート CA を外す', 'Retire the old anchor'), d: tr('古い CA で発行された証明書がなくなってから外します。それより前に外すと、残っている証明書は使えなくなります（鍵が漏れたときの緊急対応で使います）。', 'Remove the outgoing anchor once no certificate chains to it. Removing it earlier revokes the remaining certificates (compromise response).'), done: false, cur: ph === 'switched',
        act: html`<rh-button ?disabled=${!(rot.allRenewed && rot.wfmOnNew)} @click=${() => step('retire')}>${tr('古いルート CA を外す', 'Retire old anchor')}</rh-button>
          ${!(rot.allRenewed && rot.wfmOnNew) ? html`<rh-button variant="link" danger @click=${() => step('retire', true)}>${tr('待たずに外す（残りは無効になる）', 'Force (revoke remaining)')}</rh-button>` : nothing}` },
    ];
    const active = devices.filter(d => d.status === 'active' && d.role !== 'virtual');
    const roleTag = r => html`<rh-tag compact color=${r === 'successor' ? 'green' : r === 'outgoing' ? 'orange' : 'gray'}>${{ successor: tr('次に使う', 'successor'), outgoing: tr('外す予定', 'outgoing'), current: tr('使用中', 'current') }[r] || r}</rh-tag>`;
    return html`
      ${pageHeader(tr('証明書と信頼', 'Identity & trust'),
        tr(`デバイスと管理サーバーが「お互いが本物か」を確かめるための仕組みです。Margo の認証・認可フレームワークと、管理サーバーの身元確認プロファイルに沿っています。すべての通信で、双方が組織（トラストドメイン ${id.trustDomain}）の発行した身元証明書（SPIFFE Verifiable Identity Document）を見せ合います（相互 TLS）。`,
          `Margo Identity and Authorization Framework and the management server identity profile: every Management Interface call is mutually authenticated with identity certificates (SPIFFE Verifiable Identity Documents) of the trust domain ${id.trustDomain}.`))}
      ${isFctl() ? html`<div class="panel" style="border-left:4px solid #0066cc"><p style="margin:0">${tr('flightctl モードでは、デバイスに Margo クライアントがないため、デバイス用の Margo 証明書は発行しません。デバイスの身元とゲートウェイ↔デバイス間の通信は flightctl の仕組み（登録時に flightctl が発行する証明書と相互 TLS）が担います。この画面の管理サーバーの証明書・トラストバンドル・ルート CA の切り替えは、Margo のワークロード管理 API（API プレイグラウンドや仕様準拠テスト、外部の Margo クライアント）に対して使われます。',
        'In flightctl mode the devices run no Margo client, so no Margo client identity certificates are issued: device identity and gateway↔device transport are flightctl\'s own (enrollment certificates, mutual TLS). The management server certificate, trust bundle and anchor rotation here serve the Margo Workload Management API (playground, conformance checks, external Margo clients).')}</p></div>` : nothing}
      <rh-tabs>
        <rh-tab slot="tab">${tr('概要', 'Overview')}</rh-tab>
        <rh-tab-panel>
        ${specNote(html`<p>${tr('証明書に書かれる ID（SPIFFE ID）は、管理サーバーが spiffe://<トラストドメイン>/margo/wfm/<wfm-id>、デバイスのクライアントが .../client/<client-id> です。管理サーバーは受け入れリストに載ったクライアントとだけ通信します。クライアントは自分の証明書に書かれた wfm-id を使って、相手が本物の管理サーバーかを確かめます（ホスト名では判断しません）。',
          'SPIFFE IDs are .../margo/wfm/<wfm-id> and .../client/<client-id>. The management server authorizes only listed clients; clients authenticate the management server by the wfm-id in their own certificate, not by DNS name.')}</p>`, ['wfm-identity-profile', 'svids', 'tls-requirements'])}
        <div class="grid cols-2">
          <div class="panel"><h3>${tr('管理サーバーの証明書', 'Management server identity')}</h3><dl class="props">
            <dt>SPIFFE ID</dt><dd class="mono small">${id.wfm.spiffeId}</dd><dt>${tr('発行者', 'Issuer')}</dt><dd>${id.wfm.issuer}</dd>
            <dt>${tr('シリアル番号', 'Serial')}</dt><dd class="mono small">${id.wfm.serial}</dd><dt>${tr('有効期限', 'Expires')}</dt><dd>${fmtTime(id.wfm.notAfter)}</dd>
            <dt>${tr('信頼の起点（ルート CA）', 'Trust anchor')}</dt><dd>${id.trustAnchor.subject}<div class="mono tiny muted">${id.trustAnchor.fingerprint.slice(0, 32)}…</div></dd>
            <dt>${tr('発行用 CA', 'Issuing CA')}</dt><dd>${id.issuingCA.subject} <span class="small muted">${tr('（中間 CA。証明書と一緒に届けます）', '(intermediate, in every chain)')}</span></dd>
            <dt>Discovery</dt><dd class="mono small">${id.discovery}</dd>
            <dt>${tr('証明書の申請先', 'Enrollment endpoint')}</dt><dd class="mono small">${id.enrollmentUrl}</dd></dl></div>
          <div class="panel"><h3>${tr('受け入れリスト（通信を許可するクライアント）', 'Accepted-client policy')}</h3>
            <p class="small muted">${tr('管理サーバーが通信を許可するクライアントの一覧です。正しい証明書を持っていても、この一覧に載っていなければ通信できません。', 'Explicit list of client identities this management server authorizes. A valid certificate alone is not sufficient.')}</p>
            <div style="overflow-x:auto"><table class="simple"><thead><tr><th>${tr('クライアント ID', 'Client ID')}</th><th>${tr('受け取り方', 'Acquisition')}</th><th>${tr('期限', 'Expires')}</th><th>${tr('状態', 'Status')}</th></tr></thead><tbody>
            ${devices.map(d => html`<tr><td><a href=${'#/devices/' + d.clientId}>${d.clientId}</a><div class="mono tiny muted break">${d.spiffeId}</div></td>
              <td>${modeTag(d.acquisitionMode)}</td><td class="small">${ago(d.svidNotAfter)}</td>
              <td>${d.status === 'active' ? html`<rh-tag color="green" compact>${tr('許可', 'accepted')}</rh-tag>` : html`<rh-tag color="red" compact>${d.status}</rh-tag>`}</td></tr>`)}</tbody></table></div></div>
        </div>
        <div class="grid cols-2">
          <div>${specNote(html`<p>${tr('信頼する CA の一覧（SPIFFE バンドル）です。/.well-known/spiffe/bundle.json で公開し、デバイスにはファイルとしても届けます。', 'SPIFFE bundle served at /.well-known/spiffe/bundle.json (a JSON Web Key Set); also delivered statically.')}</p>`, ['trust-bundle-and-discovery'])}${json(id.bundle, { title: 'SPIFFE bundle' })}</div>
          <div>${specNote(html`<p>${tr('初期トラストアンカー: デバイスが最初に管理サーバーへ接続するとき、相手が本物かを確かめるための証明書です（「最初の接続だから信じる」という危ない方法を避けます）。', 'Initial-trust anchor used by clients to authenticate the HTTPS discovery, bundle and enrollment endpoints (no trust on first use).')}</p>`, ['credential-provisioning §Initial-Trust Anchors'])}${code(id.initialTrustAnchor, '', { title: 'PEM' })}</div>
        </div></rh-tab-panel>

        <rh-tab slot="tab">${tr('ルート CA の切り替え', 'Trust anchor rotation')}</rh-tab>
        <rh-tab-panel>
          ${specNote(html`<p>${tr('証明書を確かめる側は、一覧に載っている「どれか 1 つ」のルート CA で発行された証明書なら受け入れます。そのため、しばらくは新旧両方を一覧に載せ、全員の証明書が新しくなってから古い方を外します。こうすると通信を止めずに切り替えられます。',
            'Verifiers accept a certificate chaining to any anchor in the current bundle, so old and new anchors overlap until every certificate is renewed.')}</p>`, ['identity-lifecycle §Trust Anchor Rotation Playbook'])}
          <div class="panel"><div class="panel-h"><h3>${tr('切り替えの手順', 'Rotation playbook')}</h3>
            <rh-tag color=${ph === 'idle' ? 'gray' : ph === 'published' ? 'blue' : 'purple'}>${{ idle: tr('未開始', 'idle'), published: tr('新 CA を公開済み', 'published'), switched: tr('発行を切り替え済み', 'switched') }[ph]}</rh-tag>
            <span class="small muted">bundle spiffe_sequence ${rot.sequence}</span></div>
            <ol class="steps-v">${steps.map(s => html`<li class=${s.done ? 'done' : s.cur ? 'current' : ''}>
              <div class="step-n">${s.done ? '✓' : s.n}</div><div class="grow"><b>${s.t}</b><div class="small">${s.d}</div>
              ${s.cur && s.act ? html`<div class="row" style="margin-top:8px">${s.act}</div>` : nothing}</div></li>`)}</ol></div>
          <div class="grid cols-2">
            <div class="panel"><h4>${tr('現在公開している一覧のルート CA', 'Anchors in the published bundle')}</h4><table class="simple"><thead><tr><th>${tr('ルート CA', 'Anchor')}</th><th>${tr('役割', 'Role')}</th><th>${tr('有効期限', 'Valid until')}</th></tr></thead><tbody>
              ${rot.anchors.map(a => html`<tr><td>${a.subject}<div class="mono tiny muted">${a.fingerprint.slice(0, 32)}…</div></td><td>${roleTag(a.role)}</td><td class="small">${fmtTime(a.notAfter)}</td></tr>`)}</tbody></table>
              <p class="small">${tr('発行用 CA', 'Issuing CA')}: <b>${rot.issuing.subject}</b> · ${tr('管理サーバーの証明書は発行中の CA のもの', 'Management server certificate on issuing anchor')}: ${rot.wfmOnNew ? html`<rh-tag color="green" compact>${tr('はい', 'yes')}</rh-tag>` : html`<rh-tag color="orange" compact>${tr('いいえ', 'no')}</rh-tag>`}</p></div>
            <div class="panel"><h4>${tr('各デバイスの進み具合', 'Client progress')}</h4><table class="simple"><thead><tr><th>${tr('クライアント', 'Client')}</th><th>${tr('方式', 'Mode')}</th><th>${tr('持っている一覧', 'Bundle held')}</th><th>${tr('新しい証明書', 'Certificate on new anchor')}</th></tr></thead><tbody>
              ${(rot.clients || []).map(c => html`<tr><td>${c.clientId}</td><td>${modeTag(c.mode)}</td>
                <td>seq ${c.bundleSeqSeen || '—'} ${ph !== 'idle' ? (c.bundleCurrent ? html`<rh-tag color="green" compact>${tr('最新', 'current')}</rh-tag>` : html`<rh-tag color="orange" compact>${tr('古いバージョン', 'stale')}</rh-tag>`) : nothing}<div class="tiny muted">${ago(c.bundleFetchedAt)}</div></td>
                <td>${c.svidOnIssuingAnchor ? html`<rh-tag color="green" compact>${tr('はい', 'yes')}</rh-tag>` : html`<rh-tag color="orange" compact>${tr('いいえ', 'no')}</rh-tag>`}<div class="tiny muted">${ago(c.svidIssuedAt)}</div></td></tr>`)}</tbody></table></div>
          </div>
          <div class="panel"><h4>${tr('履歴', 'History')}</h4>${!(rot.history || []).length ? html`<p class="muted small">${tr('まだ切り替えたことはありません。', 'No rotation performed yet.')}</p>` : html`<div class="timeline">
            ${rot.history.slice().reverse().map(h => html`<div class="t installed"><div class="row"><b>${h.step}</b><span class="tiny muted">${fmtTime(h.at)}</span></div><div class="small">${h.detail}</div></div>`)}</div>`}</div>
        </rh-tab-panel>

        <rh-tab slot="tab">${tr('証明書の受け取り方', 'Credential acquisition')}</rh-tab>
        <rh-tab-panel>
          ${specNote(html`<p><b>enrolled</b>（${tr('推奨', 'recommended')}）: ${marg(tr('デバイス上で秘密鍵（ECDSA P-256）を作るので、鍵がデバイスの外に出ません。デバイスは証明書の発行申請を送り、管理サーバーが署名した証明書を返します。初回は flightctl で届く使い捨ての合言葉（登録トークン）で、更新時は今の証明書で本人確認します。',
            'The client generates its ECDSA P-256 key on the device; the key never leaves it. It sends a PKCS#10 certificate signing request and the certificate issuing service returns the chain. First issuance uses a one-time authorization delivered by flightctl; renewals authenticate with the current certificate.'), tr('デバイス上で秘密鍵（ECDSA P-256）を作るので、鍵がデバイスの外に出ません。デバイスは証明書の発行申請を送り、管理サーバーが署名した証明書を返します。初回はインストールスクリプトに入っている使い捨ての合言葉（登録トークン）で、更新時は今の証明書で本人確認します。', 'The client generates its ECDSA P-256 key on the device; the key never leaves it. It sends a PKCS#10 certificate signing request and the certificate issuing service returns the chain. First issuance uses a one-time authorization delivered in the bootstrap script; renewals authenticate with the current certificate.'))}</p>
            <p><b>installed</b>: ${marg(tr('管理サーバーが鍵と証明書を作り、flightctl でデバイスに届けます（自分で鍵を作れない機器向け）。', 'The certificate issuing service generates key and certificate and flightctl places both (for principals that cannot generate keys).'), tr('管理サーバーが鍵と証明書を作り、運用者の配布経路でデバイスに届けます（自分で鍵を作れない機器向け）。フリート管理ソフトのないこの構成では使いません。', 'The certificate issuing service generates key and certificate and an operator channel places both. Not used in this mode (no fleet manager to deliver the key).'))}</p>`, ['credential-provisioning §Acquisition Modes'])}
          <div class="grid cols-2">
            <div class="panel"><h3>${tr('設定', 'Settings')}</h3>
              <form id="idset" @submit=${saveSettings}>
                <label class="field"><span class="lbl">${tr('新しいデバイスの受け取り方（既定）', 'Default mode for new clients')}</span><select name="mode">${['enrolled', 'installed'].map(m => html`<option ?selected=${id.defaultAcquisition === m}>${m}</option>`)}</select></label>
                <label class="field"><span class="lbl">${tr('証明書の有効期間（時間）', 'Certificate lifetime (hours)')}</span><input name="life" type="number" min="1" max="2160" style="max-width:200px" .value=${String(id.svidLifetimeHours)}>
                  <span class="help">${tr('有効期間の半分が過ぎると、デバイスが自動で更新します。', 'Clients renew at half-life.')}</span></label>
                <label class="field"><span class="lbl">${tr('一覧を取り直す間隔の目安（spiffe_refresh_hint・秒）', 'Bundle spiffe_refresh_hint (seconds)')}</span><input name="hint" type="number" min="30" max="86400" style="max-width:200px" .value=${String(id.refreshHint)}>
                  <span class="help">${tr('デバイスはこの値（上限あり）の 90〜100% の間隔で一覧を取り直します。短いほど、ルート CA の切り替えが早く行き渡ります。', 'Clients refresh at 90–100% of min(hint, operator maximum); bounds rotation propagation.')}</span></label>
                <rh-button @click=${() => document.getElementById('idset').requestSubmit()}>${tr('保存', 'Save')}</rh-button></form></div>
            <div class="panel"><h3>${tr('証明書の発行申請に手動で署名', 'Manual signing of certificate requests')}</h3>
              <p class="small">${marg(tr('ネットワークで自動申請できない場合の手作業の流れです。デバイスが出力した申請書（/var/lib/margo/identity/svid.csr）を貼り付けて署名すると、証明書が flightctl でデバイスに届きます。デバイスは自分の鍵と合う証明書だけを取り込みます。証明書に書く ID は、申請書の内容ではなく管理サーバーが決めます。',
                'Paste the certificate signing request the client exported, sign it for a client identity; the chain travels back through flightctl and is ingested only if it certifies the device key. SANs in the request are advisory.'), tr('ネットワークで自動申請できない場合の手作業の流れです。デバイスが出力した申請書（/var/lib/margo/identity/svid.csr）を貼り付けて署名すると、Margo クライアントが次の確認で管理サーバーから証明書を受け取ります。デバイスは自分の鍵と合う証明書だけを取り込みます。証明書に書く ID は、申請書の内容ではなく管理サーバーが決めます。', 'Paste the certificate signing request the client exported, sign it for a client identity; the client fetches the chain at its next poll and ingests it only if it certifies the device key. SANs in the request are advisory.'))}</p>
              <label class="field"><span class="lbl">${tr('クライアント', 'Client identity')}</span><select @change=${e => { csrDraft.client = e.target.value; }}>
                <option value="">— ${tr('選んでください', 'choose')} —</option>${active.map(d => html`<option value=${d.clientId} ?selected=${csrDraft.client === d.clientId}>${d.clientId}</option>`)}</select></label>
              ${editor(csrDraft.csr, v => { const was = !!csrDraft.csr; csrDraft.csr = v; if (was !== !!v) state.rerender(); }, { rows: 9, label: tr('証明書の発行申請（PEM）', 'Certificate signing request (PEM)') })}
              <div class="row" style="margin-top:12px"><rh-button @click=${sign}>${tr('署名する', 'Sign')}</rh-button>${csrDraft.csr ? html`<rh-button variant="link" @click=${() => { csrDraft = { client: '', csr: '' }; refresh(); }}>${tr('消去', 'Clear')}</rh-button>` : nothing}</div>
              ${signed ? html`<p class="small">${tr('発行', 'Issued')} <span class="mono">${signed.spiffeId}</span> serial <span class="mono">${signed.serial}</span>, ${tr('期限', 'expires')} ${fmtTime(signed.notAfter)}</p>${code(signed.chain, '', { title: 'PEM chain' })}` : nothing}</div>
          </div>
        </rh-tab-panel>
      </rh-tabs>`;
  },
};
