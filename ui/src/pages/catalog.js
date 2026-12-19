import { html, nothing } from 'lit';
import { api, state, toast, errorText, markdown, json, code, profileKeyTag, placementView, go, empty, fmtTime, shortDigest,
  pageHeader, specNote, seg, editor, toYAML, stateTag, reasonText, byMode } from '../lib.js';
import { tr } from '../i18n.js';
import { paramForm, initialValues, validateAll, coerce, schemaFor, ruleText } from './params.js';

const res = (r) => r ? `/wfm/v1/resources/${r.digest}?type=${encodeURIComponent(r.mediaType)}` : '';
let filter = { q: '', tag: '', tech: '' };

// ---------------------------------------------------------------------------
// Catalog list
// ---------------------------------------------------------------------------
export const listPage = {
  async load() { return api('/catalog'); },
  view(apps) {
    const tags = [...new Set(apps.flatMap(a => a.description?.metadata?.catalog?.application?.tags || []))].sort();
    const shown = apps.filter(a => {
      const d = a.description;
      const text = `${d?.metadata?.name} ${d?.metadata?.description} ${d?.metadata?.catalog?.application?.tagline} ${a.appId}`.toLowerCase();
      const techs = (d?.deploymentProfiles || []).map(p => p.key);
      return (!filter.q || text.includes(filter.q.toLowerCase())) && (!filter.tag || (d?.metadata?.catalog?.application?.tags || []).includes(filter.tag))
        && (!filter.tech || techs.includes(filter.tech));
    });
    const chip = (on, label, fn) => html`<button type="button" class="chip ${on ? 'on' : ''}" @click=${fn}>${label}</button>`;
    return html`
      ${pageHeader(tr('アプリカタログ', 'Application catalog'),
        tr('エッジデバイスに配布できるアプリの一覧です。カードを選ぶと詳しい内容を確認でき、「デプロイ」でデバイスへインストールできます。',
          'Application Packages the management server retrieved from the Margo Application Registry. Open a card to inspect it and deploy it to an edge device.'),
        html`<rh-button variant="secondary" icon="cloud-upload" icon-set="ui" @click=${() => go('#/registry')}>${tr('レジストリから追加', 'Add from registry')}</rh-button>`)}
      ${specNote(html`<p>${tr('Margo のアプリは、レジストリ（アプリの保管庫）にパッケージとして保管されます。中心となる margo.yaml（Application Description）に、インストール方法（Compose / Helm）、設定項目、動かせるデバイスの条件が書かれています。Compose や Helm に固有の決まりは、本体とは別の「デプロイ技術の仕様」にまとめられています。',
        'An Application Package is an OCI artifact centred on the Application Description (margo.yaml): deployment profiles (Compose / Helm), parameters, configuration UI and placement constraints. The rules specific to Compose or Helm live in separate deployment technology specifications.')}</p>`,
        ['application-description', 'application-registry', 'deployment-technology-specifications'])}
      <div class="panel flat" style="padding:16px 20px">
        <div class="row" style="gap:16px">
          <input type="search" style="max-width:360px" placeholder=${tr('アプリを検索', 'Search applications')} .value=${filter.q} @input=${e => { filter.q = e.target.value; state.rerender(); }} aria-label=${tr('アプリを検索', 'Search')}>
          <div class="chips">${chip(!filter.tech, tr('すべての方式', 'All technologies'), () => { filter.tech = ''; state.rerender(); })}
            ${chip(filter.tech === 'margo.org/deployment/compose', 'Compose', () => { filter.tech = 'margo.org/deployment/compose'; state.rerender(); })}
            ${chip(filter.tech === 'margo.org/deployment/helm', 'Helm', () => { filter.tech = 'margo.org/deployment/helm'; state.rerender(); })}</div>
        </div>
        <div class="chips" style="margin-top:12px">${chip(!filter.tag, tr('すべてのタグ', 'All tags'), () => { filter.tag = ''; state.rerender(); })}
          ${tags.map(t => chip(filter.tag === t, '#' + t, () => { filter.tag = t; state.rerender(); }))}</div>
      </div>
      ${!shown.length ? empty(tr('条件に一致するアプリはありません。', 'No application packages match.')) : html`<div class="grid cols-3">${shown.map(a => card(a))}</div>`}`;
  },
};

function card(a) {
  const d = a.description;
  const app = d?.metadata?.catalog?.application || {};
  return html`<div class="card click" role="link" tabindex="0" @click=${() => go('#/catalog/' + a.repository)} @keydown=${e => e.key === 'Enter' && go('#/catalog/' + a.repository)}>
    <div class="head">${a.icon ? html`<img class="app-icon" src=${a.icon} alt="">` : html`<div class="app-icon"></div>`}
      <div><div class="name">${d?.metadata?.name}</div><div class="small muted">${d?.metadata?.catalog?.organization?.[0]?.name}</div></div></div>
    <p class="small">${app.tagline || d?.metadata?.description}</p>
    <div class="row">${(d?.deploymentProfiles || []).map(p => profileKeyTag(p.key))}${(app.tags || []).slice(0, 4).map(t => html`<rh-tag variant="outline" compact>#${t}</rh-tag>`)}</div>
    <div class="foot"><span class="small muted grow">v${a.latest} · ${tr(`${a.versions.length} バージョン`, `${a.versions.length} version(s)`)} · ${tr(`${a.deployed} 件デプロイ中`, `${a.deployed} deployed`)}</span>
      ${a.error ? html`<rh-tag color="orange" compact>${tr('警告あり', 'warning')}</rh-tag>` : nothing}
      <rh-button icon="play" icon-set="ui" @click=${e => { e.stopPropagation(); go(`#/deploy/${a.repository}@${a.latest}`); }}>${tr('デプロイ', 'Deploy')}</rh-button></div>
  </div>`;
}

// ---------------------------------------------------------------------------
// Application detail
// ---------------------------------------------------------------------------
async function text(r) {
  if (!r) return '';
  const x = await fetch(res(r));
  return x.ok ? x.text() : '';
}

let selectedVersion = {};
let descView = 'guide';

const DESC_FIELDS = [
  ['apiVersion', 'アプリケーション記述の形式の版（仕様では v1）', 'Version of the application description format (v1 in the specification)'],
  ['id', 'アプリケーションの一意な ID。ApplicationDeployment の spec.applicationId に入る', 'Unique application id, copied into spec.applicationId'],
  ['metadata', '名前・バージョン・説明・カタログ情報（アイコン、組織、作者、タグ）', 'Name, version, description and catalog info'],
  ['deploymentProfiles', 'インストール方法ごとの構成（key がデプロイ技術を示す。部品、動かせるデバイスの条件、拡張）', 'Per-technology profiles: the key names the deployment technology; components, placement constraints, extensions'],
  ['parameters', '部品へ渡す値と、その渡し先（pointer と対象の部品）。pointer の書き方はデプロイ技術ごとに決まる（Helm は values.yaml の項目、Compose は環境変数名）', 'Values and where they apply (pointer + components). The pointer syntax is defined per deployment technology (Helm: values.yaml path, Compose: environment variable name)'],
  ['configuration', '利用者向けの設定画面（sections / settings）と入力ルール（schema）', 'User-facing settings and validation schema'],
];

export const detailPage = {
  async load([repo]) {
    const pkg = await api('/catalog/' + repo);
    const deps = await api('/deployments');
    const ver = selectedVersion[repo] && pkg.versions[selectedVersion[repo]] ? selectedVersion[repo] : pkg.latest;
    const v = pkg.versions[ver];
    const [desc, notes, lic] = await Promise.all([text(v.resources.descriptionFile), text(v.resources.releaseNotes), text(v.resources.licenseFile)]);
    return { pkg, ver, v, desc, notes, lic, deps: deps.filter(d => d.repository === repo && d.phase !== 'deleted') };
  },
  view({ pkg, ver, v, desc, notes, lic, deps }, [repo], refresh) {
    const d = v.description;
    const app = d.metadata.catalog.application || {};
    const ic = res(v.resources.icon);
    const versions = Object.keys(pkg.versions).sort().reverse();
    return html`
      <nav class="breadcrumb"><a href="#/catalog">${tr('アプリカタログ', 'Catalog')}</a><span class="sep">›</span>${d.metadata.name}</nav>
      <div class="panel" style="display:flex;gap:24px;align-items:center;flex-wrap:wrap">
        ${ic ? html`<img class="app-icon lg" src=${ic} alt="">` : nothing}
        <div class="grow" style="min-width:280px"><h1 style="margin:0">${d.metadata.name}</h1><p class="muted" style="margin:4px 0 8px">${app.tagline || d.metadata.description}</p>
          <div class="row">${d.deploymentProfiles.map(p => profileKeyTag(p.key))}${(app.tags || []).map(t => html`<rh-tag variant="outline" compact>#${t}</rh-tag>`)}
            <span class="small muted">${d.metadata.catalog.organization.map(o => o.name).join(', ')}</span></div></div>
        <div style="display:grid;gap:8px;min-width:220px">
          <label class="small">${tr('バージョン', 'Version')}<select @change=${e => { selectedVersion[repo] = e.target.value; refresh(); }}>
            ${versions.map(x => html`<option ?selected=${x === ver}>${x}${x === pkg.latest ? tr('（最新）', ' (latest)') : ''}</option>`)}</select></label>
          <rh-button icon="play" icon-set="ui" @click=${() => go(`#/deploy/${repo}@${ver}`)}>${tr('このバージョンをデプロイ', 'Deploy this version')}</rh-button>
        </div>
      </div>
      ${v.warnings?.length ? html`<rh-alert state="warning"><h3 slot="header">${tr('margo.yaml の注意点', 'Application description warnings')}</h3><p>${v.warnings.map(w => `${w.field}: ${w.message}`).join('; ')}</p></rh-alert><br>` : nothing}
      <rh-tabs>
        <rh-tab slot="tab">${tr('概要', 'Overview')}</rh-tab>
        <rh-tab-panel><div class="grid side">
          <div class="panel">${markdown(desc || d.metadata.description)}</div>
          <div>
            <div class="panel"><h4>${tr('詳細', 'Details')}</h4><dl class="props">
              <dt>${tr('アプリ ID', 'Application ID')}</dt><dd class="mono">${d.id}</dd>
              <dt>${tr('バージョン', 'Version')}</dt><dd>${d.metadata.version}</dd>
              <dt>${tr('提供組織', 'Organization')}</dt><dd>${d.metadata.catalog.organization.map(o => html`<a href=${o.site || '#'} target="_blank" rel="noopener">${o.name}</a> `)}</dd>
              <dt>${tr('作者', 'Author')}</dt><dd>${(d.metadata.catalog.author || []).map(a => html`${a.name} &lt;${a.email}&gt; `)}</dd>
              <dt>${tr('サイト', 'Site')}</dt><dd>${app.site ? html`<a href=${app.site} target="_blank" rel="noopener">${app.site}</a>` : '—'}</dd>
              <dt>${tr('取り込んだ日時', 'Retrieved')}</dt><dd>${fmtTime(v.fetchedAt)}</dd>
              ${Object.keys(d.wfmExtensions || {}).length ? html`<dt>${tr('管理サーバー向けの独自拡張', 'Management server extensions')}</dt><dd class="small">${Object.keys(d.wfmExtensions).join(', ')}<div class="tiny muted">${tr('この管理サーバーは対応していないため使わず、デバイスにも渡しません', 'unknown to this management server: ignored, never propagated')}</div></dd>` : nothing}
            </dl></div>
            <div class="panel"><h4>${tr('このアプリのデプロイ', 'Deployments of this app')}</h4>
              ${!deps.length ? html`<p class="small muted">${tr('まだデプロイされていません。', 'Not deployed yet.')}</p>` : deps.map(x => html`<div class="row" style="padding:6px 0;border-bottom:1px solid #eee">
                <a class="grow" href=${'#/deployments/' + x.id}>${x.doc?.metadata?.name}</a><span class="mono small">${x.workloadTargetId}</span>${stateTag(x.status?.status?.state, { compact: true, noSpec: true })}</div>`)}</div>
          </div></div></rh-tab-panel>

        <rh-tab slot="tab">${tr('インストール方法（デプロイプロファイル）', 'Deployment profiles')} (${d.deploymentProfiles.length})</rh-tab>
        <rh-tab-panel>
          ${specNote(html`<p>${tr('1 つのアプリが複数のインストール方法（Compose / Helm）を持てます。管理サーバーは、デバイスが報告した能力と「動かせるデバイスの条件」を照らし合わせて、どこにデプロイできるかを判断します。部品（コンポーネント）は書かれた順にインストールされます。',
            'One application may offer several deployment technologies. The management server matches the device profile against the placement constraints; components install in order.')}</p>`, ['application-description §deploymentProfiles'])}
          ${d.deploymentProfiles.map((p, i) => html`<div class="panel">
            <div class="panel-h">${profileKeyTag(p.key)}<h3>${p.id || '#' + i}</h3><span class="mono small muted">${p.key}</span></div>
            <p class="muted">${p.description || ''}</p>
            <h4>${tr('部品（コンポーネント・インストール順）', 'Components (installation order)')}</h4>
            <div class="flow">${p.components.map((c, j) => html`${j ? html`<div class="arr">→</div>` : nothing}<div class="node">
              <b>${j + 1}. ${c.name}</b><div class="mono tiny break">${c.properties.repository}</div>
              <div class="tiny muted">revision ${c.properties.revision} · wait ${c.properties.wait === false ? 'false' : 'true'}${c.properties.timeout ? ' · timeout ' + c.properties.timeout : ''}</div>
              ${Object.keys(c.extensions || {}).length ? html`<div class="tiny">${tr('独自拡張', 'ext')}: ${Object.keys(c.extensions).join(', ')}</div>` : nothing}</div>`)}</div>
            ${Object.keys(p.extensions || {}).length ? html`<p class="small">${tr('デバイス向けの独自拡張（デプロイ指示に含めて渡す）', 'Device-targeted extensions (propagated)')}: <span class="mono">${Object.keys(p.extensions).join(', ')}</span></p>` : nothing}
            <h4 style="margin-top:16px">${tr('動かせるデバイスの条件（配置制約）', 'Placement constraints')}</h4>${placementView(p.placementConstraints)}
          </div>`)}</rh-tab-panel>

        <rh-tab slot="tab">${tr('設定項目（パラメータ）', 'Parameters')}</rh-tab>
        <rh-tab-panel>
          ${specNote(html`<p>${tr('parameters は「どの値を、どの部品の、どこ（pointer）に渡すか」を決めます。pointer の書き方はデプロイ技術ごとの仕様が決めていて、Helm は values.yaml の項目名、Compose は環境変数名です。そのうち configuration で画面に出すと決めたものだけを利用者が変更でき、入力は schema でチェックされます。',
            'parameters define which value goes into which component at which pointer. The pointer syntax comes from the deployment technology specification: a values.yaml path for Helm, an environment variable name for Compose. Only parameters referenced by a configuration setting are user-configurable and validated by the schema.')}</p>`, ['application-description §parameters', '§configuration'])}
          <div class="panel" style="padding:0"><table class="simple"><thead><tr><th>${tr('設定項目（パラメータ）', 'Parameter')}</th><th>${tr('既定値', 'Default')}</th><th>${tr('渡し先（場所 → 部品）', 'Targets')}</th><th>${tr('画面の項目 / 入力ルール', 'Setting / schema')}</th></tr></thead><tbody>
          ${Object.entries(d.parameters || {}).map(([n, p]) => {
            const { setting: st, schema: sc } = schemaFor(d, n);
            return html`<tr><td class="mono">${n}</td><td class="mono">${p.value === undefined ? html`<span class="muted">—</span>` : JSON.stringify(p.value)}</td>
              <td>${p.targets.map(t => html`<div class="small"><span class="mono">${t.pointer}</span> → ${t.components.join(', ')}</div>`)}</td>
              <td class="small">${st ? html`<b>${st.name}</b>${st.immutable ? html` <rh-tag color="orange" variant="outline" compact>immutable</rh-tag>` : nothing}<div class="tiny muted">${ruleText(sc)}</div>` : html`<span class="muted">${tr('利用者は変更不可', 'not user-configurable')}</span>`}</td></tr>`;
          })}</tbody></table></div></rh-tab-panel>

        <rh-tab slot="tab">Application Description</rh-tab>
        <rh-tab-panel>
          <div class="row" style="margin-bottom:16px">${seg([['guide', tr('構造の説明', 'Structure guide'), 'list'], ['yaml', 'margo.yaml', 'file-code']], descView, x => { descView = x; state.rerender(); })}
            <span class="small muted">${tr('アプリの内容を書いたファイルです。切り替えて、各項目の意味と実際の YAML を見比べられます。', 'The declaration deployments are made from. Switch between the meaning and the actual YAML.')}</span></div>
          ${descView === 'yaml' ? code(v.descriptionYaml, 'yaml', { title: 'margo.yaml', meta: `oci://${pkg.registry}/${pkg.repository}:${ver}` }) : html`
            <div class="panel"><div class="fieldmap">${DESC_FIELDS.map(([k, ja, en]) => html`<div><code>${k}</code><span>${tr(ja, en)}
              <span class="muted tiny">${k === 'deploymentProfiles' ? ` — ${d.deploymentProfiles.length}` : k === 'parameters' ? ` — ${Object.keys(d.parameters || {}).length}` : k === 'configuration' ? ` — ${(d.configuration?.sections || []).length} sections / ${(d.configuration?.schema || []).length} schema` : k === 'id' ? ` — ${d.id}` : ''}</span></span></div>`)}</div></div>`}
        </rh-tab-panel>

        <rh-tab slot="tab">${tr('リリースノート', 'Release notes')}</rh-tab>
        <rh-tab-panel><div class="panel">${markdown(notes || tr('_リリースノートはありません。_', '_No release notes._'))}</div></rh-tab-panel>
        <rh-tab slot="tab">${tr('ライセンス', 'License')}</rh-tab>
        <rh-tab-panel><div class="panel">${markdown(lic || tr('_ライセンスファイルはありません。_', '_No license file._'))}</div></rh-tab-panel>
        <rh-tab slot="tab">${tr('OCI パッケージ', 'OCI package')}</rh-tab>
        <rh-tab-panel>
          ${specNote(html`<p>${tr('パッケージは、コンテナイメージと同じ OCI 形式で保管されます。種類（artifactType）は application/vnd.margo.app.v1+json で、各ファイルが 1 つずつのレイヤーになります。タグはアプリのバージョンと同じです。',
            'Stored as an OCI image manifest: artifactType application/vnd.margo.app.v1+json, empty config, one layer per file with Margo media types; tag = metadata.version.')}</p>`, ['application-registry'])}
          <div class="panel"><h4>${tr('目録（イメージマニフェスト）', 'Image manifest')} <span class="mono small">${v.manifestDigest}</span></h4>
          <table class="simple"><thead><tr><th>${tr('ファイルの種類（メディアタイプ）', 'Layer media type')}</th><th>${tr('ファイル', 'Title')}</th><th>Digest</th><th>${tr('サイズ', 'Size')}</th></tr></thead><tbody>
          ${(v.ociManifest.layers || []).map(l => html`<tr><td class="mono small">${l.mediaType}</td><td class="small">${l.annotations?.['org.opencontainers.image.title']}</td><td class="mono tiny">${shortDigest(l.digest)}</td><td>${l.size}</td></tr>`)}
          </tbody></table><br>${json(v.ociManifest, { title: 'OCI manifest' })}</div></rh-tab-panel>
      </rh-tabs>`;
  },
};

// ---------------------------------------------------------------------------
// Deploy wizard (form ⇄ ApplicationDeployment YAML)
// ---------------------------------------------------------------------------
let wiz = null;
let previewTimer = null;

const AD_FIELDS = () => [
  ['id', tr('デプロイの ID。管理サーバーが決めるので入力不要です', 'UUID assigned by the management server')],
  ['metadata.name / namespace', tr('分かりやすい名前と名前空間', 'Human readable name and namespace')],
  ['metadata.workloadTargetId', tr('デプロイ先（仕様の用語では Workload Target）。能力を報告したときの ID と同じ値です。「ゲートウェイ/機器名」で配下の機器を指定、「ゲートウェイ/*」でゲートウェイにおまかせ', 'Workload Target, exactly as in the profile route; gw/child = directed, gw/* = autonomous')],
  ['metadata.labels', tr('margo.org/application-version でアプリのバージョンを指定します（この Playground 独自の使い方で、仕様の項目ではありません）', 'margo.org/application-version selects the version (a convention of this Playground, not a specification field)')],
  ['spec.applicationId', tr('margo.yaml に書かれたアプリの id', 'id of the Application Description')],
  ['spec.deploymentProfile.key', tr('インストール方法（デプロイ技術のキー。margo.org/deployment/compose か margo.org/deployment/helm）。同じ種類のプロファイルが使われます', 'Deployment technology key (margo.org/deployment/compose or margo.org/deployment/helm); selects the profile')],
  ['spec.deploymentProfile.components', tr('margo.yaml をもとに管理サーバーが作り直します（編集しても元に戻ります）', 'Re-derived by the management server from the description')],
  ['spec.parameters.<name>.value', tr('設定値。入力ルールでチェックされ、immutable の項目は後から変更できません', 'Values; validated against the schema')],
  ['spec.parameters.<name>.targets', tr('値の渡し先。margo.yaml をもとに管理サーバーが作り直します', 'Re-derived by the management server')],
];

function templateYAML(d, profile, workloadTargetId) {
  const params = {};
  for (const [n, p] of Object.entries(d.parameters || {})) {
    const cs = p.targets.map(t => ({ pointer: t.pointer, components: t.components.filter(c => profile.components.some(pc => pc.name === c)) })).filter(t => t.components.length);
    if (!cs.length) continue;
    const val = wiz.values[n];
    if (val === '' || val === undefined || val === null || (Array.isArray(val) && !val.length)) continue;
    params[n] = { value: coerce(d, { [n]: val })[n] ?? val, targets: cs };
  }
  const doc = {
    metadata: { name: wiz.name || `${d.id}-xxxxxxxx`, namespace: wiz.namespace || 'margo', workloadTargetId: workloadTargetId || '<workload-target-id>',
      labels: { 'margo.org/application-version': d.metadata.version } },
    spec: { applicationId: d.id, deploymentProfile: { key: profile.key, components: profile.components.map(c => ({ name: c.name, properties: c.properties })) }, parameters: params },
  };
  return tr('# ApplicationDeployment（デプロイ指示書）— id はデプロイ時に管理サーバーが決めます\n', '# ApplicationDeployment — the management server assigns the id on creation\n') + toYAML(doc).replace(/^\n/, '') + '\n';
}

function previewRequest(d) {
  return { repository: wiz.repo, version: wiz.version, profileId: wiz.profileId, workloadTargetId: wiz.target?.workloadTargetId, clientId: wiz.target?.clientId,
    name: wiz.name, namespace: wiz.namespace, values: coerce(d, wiz.values), force: wiz.force, dryRun: true };
}

function schedulePreview(d) {
  if (!wiz.target) return;
  const req = previewRequest(d);
  const key = JSON.stringify(req);
  if (key === wiz.previewKey) return;
  wiz.previewKey = key;
  clearTimeout(previewTimer);
  previewTimer = setTimeout(async () => {
    wiz.preview = { ...wiz.preview, loading: true };
    try {
      const rec = await api('/deployments', { method: 'POST', body: req });
      if (wiz && wiz.previewKey === key) wiz.preview = { yaml: rec.yaml, digest: rec.digest, placement: rec.placement, conflicts: rec.conflicts || [] };
    } catch (e) {
      if (wiz && wiz.previewKey === key) wiz.preview = { ...wiz.preview, loading: false, error: errorText(e) };
    }
    state.rerender();
  }, 350);
}

export const deployPage = {
  pausePoll: () => true,
  async load([spec]) {
    const at = spec.lastIndexOf('@');
    const repo = spec.slice(0, at), version = spec.slice(at + 1);
    const pkg = await api('/catalog/' + repo);
    const v = pkg.versions[version];
    const evals = await api('/evaluate', { method: 'POST', body: { repository: repo, version } });
    if (!wiz || wiz.repo !== repo || wiz.version !== version) {
      const d = v.description;
      wiz = { repo, version, mode: 'form', step: 0, profileId: d.deploymentProfiles[0].id || '#0', target: null, values: initialValues(d), errors: {},
        name: '', namespace: '', force: false, busy: false, preview: {}, previewKey: '', yamlText: '', yamlDirty: false, yamlErrors: null, yamlWarnings: [], canonical: null };
    }
    return { pkg, v, evals };
  },
  view({ pkg, v, evals }) {
    const d = v.description;
    const steps = [tr('インストール方法', 'Technology'), tr('デプロイ先', 'Target'), tr('設定', 'Configure'), tr('確認', 'Review')];
    const profile = d.deploymentProfiles.find((p, i) => (p.id || '#' + i) === wiz.profileId);
    const set = (k, val) => { wiz[k] = val; state.rerender(); };
    const targets = buildTargets(evals, wiz.profileId);
    const ic = res(v.resources.icon);
    schedulePreview(d);

    const switchMode = async m => {
      if (m === 'yaml') {
        wiz.yamlText = wiz.target && wiz.preview.yaml ? wiz.preview.yaml : templateYAML(d, profile, wiz.target?.workloadTargetId);
        wiz.yamlDirty = false; wiz.yamlErrors = null; wiz.yamlWarnings = []; wiz.canonical = null;
        set('mode', 'yaml');
        return;
      }
      if (wiz.yamlDirty) { if (!(await syncFromYAML(d, evals, 'parse'))) return; }
      set('mode', 'form');
    };

    return html`
      <nav class="breadcrumb"><a href="#/catalog">${tr('アプリカタログ', 'Catalog')}</a><span class="sep">›</span><a href=${'#/catalog/' + wiz.repo}>${d.metadata.name}</a><span class="sep">›</span>${tr('デプロイ', 'Deploy')}</nav>
      <div class="page-header"><div class="grow row" style="gap:16px">${ic ? html`<img class="app-icon" src=${ic} alt="">` : nothing}
        <div><h1 style="margin:0">${tr(`${d.metadata.name} ${wiz.version} をデプロイ`, `Deploy ${d.metadata.name} ${wiz.version}`)}</h1>
        <p class="lead">${tr('フォームで入力するか、Margo のデプロイ指示書（ApplicationDeployment）を YAML で直接書くかを選べます。どちらを使っても、同じ指示書ができあがります。',
          'Fill in the form or author the Margo ApplicationDeployment YAML directly — both produce the same document.')}</p></div></div>
        ${seg([['form', tr('フォームで入力', 'Form'), 'list'], ['yaml', tr('YAML で入力', 'YAML'), 'file-code']], wiz.mode, switchMode, tr('入力方法', 'Input mode'))}</div>

      ${wiz.mode === 'form' ? html`
        <div class="panel" style="padding:16px 24px">
          <rh-progress-stepper>${steps.map((s, i) => html`<rh-progress-step state=${i < wiz.step ? 'complete' : i === wiz.step ? 'active' : 'inactive'}>${s}</rh-progress-step>`)}</rh-progress-stepper>
        </div>
        <div class="grid side">
          <div class="panel">${formStep(d, profile, targets, evals, set)}
            <div class="row end" style="margin-top:24px;border-top:1px solid #eee;padding-top:16px">
              <rh-button variant="tertiary" @click=${() => { if (wiz.step === 0) go('#/catalog/' + wiz.repo); else set('step', wiz.step - 1); }}>${tr('戻る', 'Back')}</rh-button>
              ${wiz.step < 3 ? html`<rh-button ?disabled=${wiz.step === 1 && !wiz.target} @click=${() => {
                if (wiz.step === 2) { wiz.errors = validateAll(d, wiz.values); if (Object.keys(wiz.errors).length) { state.rerender(); return; } }
                set('step', wiz.step + 1);
              }}>${tr('次へ', 'Next')}</rh-button>` :
                html`<rh-button icon="play" icon-set="ui" ?disabled=${wiz.busy} @click=${() => submit(d)}>${wiz.busy ? tr('デプロイ中…', 'Deploying…') : tr('デプロイする', 'Deploy')}</rh-button>`}
            </div></div>
          <div class="sticky">${previewPanel(d, profile)}</div>
        </div>` : yamlMode(d, evals)}`;
  },
};

function conflictBanner() {
  const cs = wiz?.target ? (wiz.preview?.conflicts || []) : [];
  if (!cs.length) return nothing;
  return html`<rh-alert state="warning" style="margin:12px 0"><h3 slot="header">${tr('ポートが重なっています', 'Host port conflict')}</h3>
    ${cs.map(c => html`<p>${tr(`ポート ${c.port}（${c.parameter}）は、${wiz.target.workloadTargetId} で動いている「${c.deployment}」がすでに使っています。このままではデバイスでアプリを起動できません。`,
      `Port ${c.port} (${c.parameter}) is already used by "${c.deployment}" on ${wiz.target.workloadTargetId}; the app could not start.`)}</p>
      <rh-button variant="secondary" @click=${() => { wiz.values[c.parameter] = c.suggested; delete wiz.errors[c.parameter]; state.rerender(); }}>${tr(`空いているポート ${c.suggested} を使う`, `Use free port ${c.suggested}`)}</rh-button>`)}
    <p class="tiny muted">${tr('ポートの重なりは管理サーバーがデプロイ前に確認しています（Margo 仕様の外の、このデモ独自のチェックです）。', 'The management server checks host ports before publishing (a feature of this demo beyond the Margo spec).')}</p></rh-alert>`;
}

function previewPanel(d, profile) {
  const p = wiz.preview;
  const y = wiz.target ? (p.yaml || '') : templateYAML(d, profile, null);
  return html`<div class="panel">
    <div class="preview-h"><rh-icon set="ui" icon="file-code"></rh-icon><h4 style="margin:0" class="grow">${tr('できあがるデプロイ指示書（ApplicationDeployment）', 'Resulting ApplicationDeployment')}</h4>
      ${p.loading ? html`<rh-spinner size="sm"></rh-spinner>` : nothing}</div>
    <p class="tiny muted" style="margin-top:0">${wiz.target ? tr('入力に合わせて管理サーバーが実際に作る YAML のプレビューです。この内容から計算した sha256（ダイジェスト）で、デバイスは中身が正しいかを確かめます。',
      'The YAML the management server would publish for your input. Its sha256 is the digest referenced from the device State Manifest.')
      : tr('デプロイ先を選ぶと、管理サーバーが作る実際の内容が表示されます。', 'Choose a target to see the preview rendered by the management server.')}</p>
    ${p.error && wiz.target ? html`<div class="err-list">${p.error}</div>` : nothing}
    ${code(y, 'yaml', { title: 'ApplicationDeployment', meta: wiz.target && p.digest ? p.digest : tr('テンプレート', 'template') })}
    <div style="margin-top:12px">${specNote(html`<p>${tr('管理サーバーはこの指示書をデバイス向けに公開し、指示書一覧（State Manifest）のバージョンを 1 つ上げます。デバイスがそれを取りに来てインストールし、結果を報告します。',
      'The management server serves this document content-addressed and bumps the State Manifest version; the device client fetches it and reports status.')}</p>`, ['desired-state', 'ApplicationDeployment'])}</div>
  </div>`;
}

function formStep(d, profile, targets, evals, set) {
  if (wiz.step === 0) return html`<h3>${tr('インストール方法を選ぶ', 'Choose a deployment technology')}</h3>
    <p class="small muted">${tr('このアプリが用意しているインストール方法です。デバイスがその方式に対応している必要があります。', 'Deployment profiles offered by the application. The device must support the technology.')}</p>
    <div class="target-list" role="radiogroup">${d.deploymentProfiles.map((p, i) => {
      const id = p.id || '#' + i;
      const eligibleCount = evals.filter(t => t.results[id]?.eligible).length;
      return html`<div class="target" role="radio" aria-checked=${wiz.profileId === id} tabindex="0" @click=${() => { wiz.target = null; set('profileId', id); }}>
        <div class="row">${profileKeyTag(p.key)}<b>${id}</b></div>
        <div class="small" style="margin:6px 0">${p.description || ''}</div>
        <div class="tiny muted">${tr(`${p.components.length} コンポーネント · デプロイできる先 ${eligibleCount} 件`, `${p.components.length} component(s) · ${eligibleCount} eligible target(s)`)}</div></div>`;
    })}</div>`;
  if (wiz.step === 1) return html`<h3>${tr('デプロイ先を選ぶ', 'Choose a workload target')}</h3>
    ${specNote(html`<p>${tr('管理サーバーが、デバイスから報告された能力とアプリの条件を照らし合わせます。インストール方法に対応していて、さらに条件セットのどれか 1 つについて、その中の条件をすべて満たすデバイスにデプロイできます。デプロイ先は、仕様の用語では Workload Target です。',
      'The management server checks the reported Workload Target profiles: the technology key must exist, then at least one rule set must have all expressions true.')}</p>`, ['application-description §placementConstraints'])}
    ${placementView(profile.placementConstraints)}
    <div style="margin-top:16px">${!targets.length ? html`${tr('能力を報告しているデバイスがありません。先にデバイスを登録してください。', 'No workload target has reported a profile yet.')}` : html`<div class="target-list" role="radiogroup">${targets.map(t => html`
      <div class="target ${t.eligible || wiz.force ? '' : 'ineligible'}" role="radio" aria-checked=${wiz.target?.workloadTargetId === t.workloadTargetId} tabindex="0"
        @click=${() => { if (t.eligible || wiz.force) set('target', t); }}>
        <div class="row"><rh-icon set="ui" icon=${t.kind === 'autonomous' ? 'network' : t.kind === 'child' ? 'cubes' : t.kind === 'virtual' ? 'playground' : 'server'}></rh-icon>
          <b class="mono tname">${t.workloadTargetId}</b><span class="grow"></span>
          ${t.eligible ? html`<rh-tag color="green" compact>${tr('デプロイできます', 'eligible')}</rh-tag>` : html`<rh-tag color="red" compact>${tr('条件を満たしていません', 'not eligible')}</rh-tag>`}</div>
        <div class="row" style="margin:6px 0">
          ${t.kind === 'autonomous' ? html`<rh-tag color="purple" compact>${tr('ゲートウェイ · 配下の機器からおまかせで選択', 'gateway · autonomous')}</rh-tag>` : nothing}
          ${t.kind === 'child' ? html`<rh-tag color="purple" variant="outline" compact>${tr(`${t.parent} の配下 · 機器を指定`, `child of ${t.parent} · directed`)}</rh-tag>` : nothing}
          ${t.kind === 'virtual' ? html`<rh-tag color="purple" variant="outline" compact>${tr('API プレイグラウンドの仮想デバイス', 'playground virtual client')}</rh-tag>` : nothing}
          <span class="tiny muted">${tr('クライアント', 'client')} ${t.clientId}</span></div>
        <div class="small muted">${reasonText(t.summary)}</div>
        ${(t.ruleSets || []).map(rs => html`<div style="margin-top:4px">${rs.expressions.map(e => html`<div class="expr ${e.matched ? 'ok' : 'ng'}">${e.expression} <span class="muted">— ${reasonText(e.reason)}</span></div>`)}</div>`)}
        ${wiz.target?.workloadTargetId === t.workloadTargetId ? conflictBanner() : nothing}
      </div>`)}</div>`}</div>
    <p><label class="row small"><input type="checkbox" .checked=${wiz.force} @change=${e => set('force', e.target.checked)}>
      ${tr('条件を満たさないデバイスも選べるようにする（デバイス側で拒否される様子を確かめる用）', 'Allow ineligible targets (demonstrates device-side evaluation and failure reporting)')}</label></p>`;
  if (wiz.step === 2) return html`<h3>${tr('設定', 'Configure')}</h3>
    <p class="small muted">${tr('margo.yaml の設定画面の定義から自動で作ったフォームです。入力内容はこの画面と管理サーバーの両方でチェックされます。',
      'Rendered from the description\'s configuration sections; validated here and again by the management server.')}</p>
    <fieldset><legend>${tr('デプロイメントの名前', 'Deployment metadata')}</legend>
      <label class="field"><span class="lbl">metadata.name</span><input type="text" placeholder=${d.id + '-<id>'} .value=${wiz.name} @input=${e => { wiz.name = e.target.value; state.rerender(); }}>
        <span class="help">${tr('空欄のままなら管理サーバーが自動で名前を付けます', 'Generated by the management server when empty')}</span></label>
      <label class="field"><span class="lbl">metadata.namespace</span><input type="text" placeholder="margo" .value=${wiz.namespace} @input=${e => { wiz.namespace = e.target.value; state.rerender(); }}></label>
    </fieldset>
    ${conflictBanner()}
    ${paramForm(d, wiz.values, wiz.errors, (n, val) => { wiz.values[n] = val; delete wiz.errors[n]; state.rerender(); })}`;
  return html`<h3>${tr('内容を確認', 'Review')}</h3>${conflictBanner()}
    <dl class="props">
      <dt>${tr('アプリ', 'Application')}</dt><dd>${d.metadata.name} <span class="mono small">(${d.id})</span> ${wiz.version}</dd>
      <dt>${tr('インストール方法', 'Technology')}</dt><dd>${profileKeyTag(profile.key)} ${wiz.profileId}</dd>
      <dt>${tr('デプロイ先', 'Target')}</dt><dd class="mono">${wiz.target.workloadTargetId} <span class="muted">(client ${wiz.target.clientId})</span></dd>
      <dt>${tr('設定項目（パラメータ）', 'Parameters')}</dt><dd>${Object.entries(coerce(d, wiz.values)).map(([k, val]) => html`<span class="kv-chip">${k}=${JSON.stringify(val)}</span>`)}</dd>
      ${wiz.preview.digest ? html`<dt>${tr('ダイジェスト（予定）', 'Digest (preview)')}</dt><dd class="mono small break">${wiz.preview.digest}</dd>` : nothing}
    </dl>
    <ol class="steps-v">
      <li><div class="step-n">1</div><div>${tr('管理サーバーがデプロイ指示書を作り、内容の sha256（ダイジェスト）を計算します', 'The management server renders the ApplicationDeployment and its sha256 digest')}</div></li>
      <li><div class="step-n">2</div><div>${tr('デプロイ先デバイス向けの指示書一覧（State Manifest）のバージョンが 1 つ上がります', 'The target client\'s State Manifest version increases')}</div></li>
      <li><div class="step-n">3</div><div>${byMode(tr('Margo ゲートウェイが指示書を flightctl のアプリ設定に変換し、flightctl に渡します', 'The Margo Gateway translates it into the flightctl device spec'),
        tr('デバイスの Margo クライアントが指示書を取りに来ます（配下の機器宛てなら、ゲートウェイ型デバイスのクライアントが受け取ります）', 'The device\'s management client fetches it (for a child target, the gateway\'s client does)'))}</div></li>
      <li><div class="step-n">4</div><div>${byMode(tr('flightctl エージェントがインストールし、ゲートウェイがその状態を「待機中 → インストール中 → 稼働中」という Margo の状態報告に変換します', 'The flightctl agent installs it; the gateway maps its status to Margo pending → installing → installed'),
        tr('クライアントが部品を順番に自分でインストールし、「待機中 → インストール中 → 稼働中」と報告します', 'The client installs the components in order itself and reports pending → installing → installed'))}</div></li>
    </ol>`;
}

function yamlMode(d, evals) {
  return html`<div class="grid side">
    <div class="panel">
      <div class="preview-h"><h3 style="margin:0" class="grow">ApplicationDeployment (YAML)</h3>
        ${wiz.yamlDirty ? html`<rh-tag color="orange" compact>${tr('まだチェックしていない変更があります', 'unvalidated changes')}</rh-tag>` : nothing}</div>
      <p class="small muted">${tr('Margo 仕様のデプロイ指示書を直接編集できます。「チェックしてフォームに反映」を押すと、管理サーバーが内容を読み取り、正しい形に整えます（部品と値の渡し先は margo.yaml をもとに作り直します）。',
        'Edit the Margo desired-state document directly. "Validate" lets the management server interpret it and render the canonical form.')}</p>
      ${wiz.yamlErrors ? html`<div class="err-list"><b>${wiz.yamlErrors.msg}</b>${wiz.yamlErrors.fields?.length ? html`<ul>${wiz.yamlErrors.fields.map(f => html`<li><code>${f.field}</code>: ${f.message}</li>`)}</ul>` : nothing}</div>` : nothing}
      ${wiz.yamlWarnings?.length ? html`<div class="warn-list"><b>${tr('注意', 'Notes')}</b><ul>${wiz.yamlWarnings.map(w => html`<li>${w}</li>`)}</ul></div>` : nothing}
      ${editor(wiz.yamlText, v => { wiz.yamlText = v; if (!wiz.yamlDirty) { wiz.yamlDirty = true; state.rerender(); } }, { invalid: !!wiz.yamlErrors, label: 'ApplicationDeployment YAML' })}
      <label class="row small" style="margin-top:12px;flex-wrap:nowrap"><input type="checkbox" .checked=${wiz.force} @change=${e => { wiz.force = e.target.checked; state.rerender(); }}>${tr('条件を満たさなくてもデプロイする', 'Deploy even if placement is not satisfied')}</label>
      <div class="row end" style="margin-top:12px">
        <rh-button variant="secondary" icon="check-circle" icon-set="ui" @click=${() => syncFromYAML(d, evals, 'preview')}>${tr('チェックしてフォームに反映', 'Validate & sync to form')}</rh-button>
        <rh-button icon="play" icon-set="ui" ?disabled=${wiz.busy} @click=${() => submitYAML()}>${wiz.busy ? tr('デプロイ中…', 'Deploying…') : tr('この YAML でデプロイ', 'Deploy this YAML')}</rh-button>
      </div>
      ${wiz.canonical ? html`<div style="margin-top:20px"><h4>${tr('管理サーバーが実際に公開するデプロイ指示書', 'Canonical document the management server would publish')}</h4>
        ${code(wiz.canonical.yaml, 'yaml', { title: 'canonical', meta: wiz.canonical.digest })}
        <p class="tiny muted">${tr('判定', 'placement')}: ${reasonText(wiz.canonical.placement?.summary) || '—'}</p></div>` : nothing}
    </div>
    <div class="sticky">
      <div class="panel"><h4>${tr('各項目の意味', 'What each field means')}</h4>
        <div class="fieldmap">${AD_FIELDS().map(([k, v]) => html`<div><code>${k.split('.').map((s, i) => i ? html`.<wbr>${s}` : s)}</code><span>${v}</span></div>`)}</div></div>
      ${specNote(html`<p>${tr('管理サーバーは書かれた YAML をそのまま配りません。「どこに・どの方法で・どの値で」という意図だけを読み取り、margo.yaml をもとにチェックして整えた指示書を配ります。そのため components や targets を書き換えても、正しい値に戻ります。',
        'The management server never forwards user YAML verbatim: it takes the intent (target, technology, values), validates it against the description and publishes the normalised document.')}</p>`, ['desired-state', 'application-description'])}
      <div class="panel"><h4>${tr('デプロイ先の候補', 'Workload targets')}</h4>
        ${buildTargets(evals, wiz.profileId).map(t => html`<div class="row small" style="padding:4px 0"><span class="mono grow">${t.workloadTargetId}</span>
          ${t.eligible ? html`<rh-tag color="green" compact>${tr('デプロイできます', 'eligible')}</rh-tag>` : html`<rh-tag color="red" compact>${tr('できません', 'no')}</rh-tag>`}</div>`)}</div>
    </div></div>`;
}

// YAML -> form: the WFM parses the document; mode "preview" also renders it
async function syncFromYAML(d, evals, mode) {
  try {
    const r = await api('/deployments/yaml', { method: 'POST', body: { yaml: wiz.yamlText, mode, force: true } });
    const req = r.request;
    if (req.repository !== wiz.repo || req.version !== wiz.version) {
      toast(tr('別のアプリまたはバージョンを指しています', 'The YAML refers to another application/version'), `${req.repository}@${req.version}`, 'warning');
      wiz = null; go(`#/deploy/${req.repository}@${req.version}`); return false;
    }
    wiz.profileId = req.profileId; wiz.name = req.name || ''; wiz.namespace = req.namespace || '';
    wiz.values = initialValues(d, req.values || {});
    wiz.target = buildTargets(evals, req.profileId).find(t => t.workloadTargetId === req.workloadTargetId) || { workloadTargetId: req.workloadTargetId, clientId: req.clientId, eligible: false };
    wiz.yamlErrors = null; wiz.yamlWarnings = r.warnings || []; wiz.yamlDirty = false;
    wiz.canonical = r.deployment ? { yaml: r.deployment.yaml, digest: r.deployment.digest, placement: r.deployment.placement } : null;
    wiz.step = Math.max(wiz.step, 3); wiz.previewKey = '';
    toast(tr('YAML をチェックしました', 'YAML validated'), tr('フォームの内容を YAML に合わせて更新しました', 'The form now reflects the YAML'));
    state.rerender();
    return true;
  } catch (e) {
    wiz.yamlErrors = { msg: e.message, fields: e.fields };
    state.rerender();
    toast(tr('YAML に問題があります', 'The YAML has problems'), errorText(e), 'danger');
    return false;
  }
}

async function submitYAML() {
  wiz.busy = true; state.rerender();
  try {
    const r = await api('/deployments/yaml', { method: 'POST', body: { yaml: wiz.yamlText, mode: 'create', force: wiz.force } });
    toast(tr('デプロイを開始しました', 'ApplicationDeployment created'), `${r.deployment.id} → ${r.deployment.workloadTargetId}`);
    const id = r.deployment.id; wiz = null; go('#/deployments/' + id);
  } catch (e) {
    wiz.busy = false; wiz.yamlErrors = { msg: e.message, fields: e.fields };
    toast(tr('管理サーバーがデプロイを拒否しました', 'Rejected by the management server'), errorText(e), 'danger'); state.rerender();
  }
}

function buildTargets(evals, profileId) {
  const out = [];
  for (const t of evals) {
    const r = t.results[profileId] || {};
    if (t.isGateway) {
      const kids = evals.filter(k => k.clientId === t.clientId && k.parent === t.workloadTargetId);
      const elig = kids.filter(k => k.results[profileId]?.eligible).map(k => k.workloadTargetId);
      out.push({ kind: 'autonomous', workloadTargetId: t.workloadTargetId + '/*', clientId: t.clientId, eligible: elig.length > 0,
        summary: elig.length ? tr(`ゲートウェイが条件を満たす機器から選びます: ${elig.join(', ')}`, `the gateway selects among eligible children: ${elig.join(', ')}`) : tr('条件を満たす配下の機器がありません', 'no child satisfies the placement constraints') });
      if (!(t.results[profileId]?.keySupported)) continue;
    }
    out.push({ kind: t.parent ? 'child' : t.clientId === 'ui-playground' ? 'virtual' : 'device', workloadTargetId: t.workloadTargetId, parent: t.parent, clientId: t.clientId, eligible: !!r.eligible, summary: r.summary, ruleSets: r.ruleSets });
  }
  return out;
}

async function submit(d) {
  wiz.busy = true; state.rerender();
  try {
    const rec = await api('/deployments', { method: 'POST', body: { ...previewRequest(d), dryRun: false } });
    toast(tr('デプロイを開始しました', 'ApplicationDeployment created'), `${rec.id} → ${rec.workloadTargetId}`);
    wiz = null;
    go('#/deployments/' + rec.id);
  } catch (e) {
    wiz.busy = false;
    if (e.fields) for (const f of e.fields) wiz.errors[f.field.replace('values.', '')] = f.message;
    if (e.fields?.length) wiz.step = 2;
    toast(tr('管理サーバーがデプロイを拒否しました', 'Rejected by the management server'), errorText(e), 'danger');
    state.rerender();
  }
}
