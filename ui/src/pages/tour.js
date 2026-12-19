// Margo specification tour: every area of the specification, what it says and
// where to experience it in this demo, with a personal progress checklist.
import { html } from 'lit';
import { pageHeader, state, specRef } from '../lib.js';
import { tr } from '../i18n.js';
import { openManual } from '../manual.js';

const KEY = 'margo.tour';
const done = () => new Set(JSON.parse(localStorage.getItem(KEY) || '[]'));
function toggle(id) { const s = done(); s.has(id) ? s.delete(id) : s.add(id); localStorage.setItem(KEY, JSON.stringify([...s])); state.rerender(); }

// The manual section that explains each item: [page, Japanese heading, English heading].
const US = 'user/using/user-stories', CAT = 'user/using/managing-catalog', DEP = 'user/using/deploying-applications',
  PG = 'user/using/api-playground', DEV = 'user/using/managing-devices', ID = 'user/using/managing-identity',
  OBS = 'user/using/observability';
const MANUAL = {
  'us-apps': [US, '① 2 つのベンダーの 2 つのアプリを見つける', '① Discover two apps from two vendors'],
  'us-poc': [US, '② テストラインで効果を確かめる', '② Prove the benefit on a test line'],
  'us-scale': [US, '③ 世界中の工場に展開する', '③ Roll out to factories around the world'],
  'us-tools': [US, '④ 配布・更新・保守の道具を減らす', '④ Reduce the tools for distribution, updates, and maintenance'],
  'us-pane': [US, '⑤ フリート全体を一か所で見る', '⑤ See the whole fleet in one place'],
  'us-auto': [US, '⑥ 決まった作業を自動化する', '⑥ Automate routine tasks'],
  'us-dev': [US, 'アプリ開発者', 'App developer'],
  'us-oem': [US, 'デバイスメーカー', 'Device manufacturer'],
  'us-fms': [US, 'フリート管理ソフトのベンダー', 'Fleet management software vendor'],
  'us-si': [US, 'システムインテグレーター', 'System integrator'],
  'us-mb': [US, '機械メーカー', 'Machine builder'],
  ad: [CAT, 'アプリの詳細を確かめる', "Checking an application's details"],
  pkg: [CAT, 'パッケージを公開する', 'Publishing a package'],
  tech: [CAT, 'アプリの詳細を確かめる', "Checking an application's details"],
  ext: [CAT, '独自拡張の扱い', 'How vendor extensions are handled'],
  params: [DEP, '設定値の入力ルール', 'Input rules for settings'],
  placement: [DEP, 'デプロイ先の判定', 'Assessing the target'],
  yaml: [DEP, 'YAML で入力する', 'Entering YAML'],
  update: [DEP, '設定を変える・アップグレードする', 'Reconfiguring and upgrading'],
  delete: [DEP, '削除する', 'Removing a deployment'],
  manifest: [PG, '試せる要求', 'Requests you can try'],
  bundle: [PG, '試せる要求', 'Requests you can try'],
  status: [DEP, '状態の移り変わり', 'State transitions'],
  codes: [DEV, '配下の機器（see-thru gateway）', 'Child devices (see-thru gateway)'],
  profile: [DEV, 'デバイスの詳細を見る', 'Viewing device details'],
  gateway: [DEV, '配下の機器（see-thru gateway）', 'Child devices (see-thru gateway)'],
  mapping: [PG, '試せる要求', 'Requests you can try'],
  downtime: [DEV, '確認の間隔と停止時間を設定する', 'Setting the polling interval and downtime'],
  mtls: [PG, '試せる要求', 'Requests you can try'],
  problem: [PG, '応答の見方', 'Reading the responses'],
  retry: [PG, '再試行の挙動を試す', 'Trying retry behavior'],
  monitor: ['user/using/ui-overview', '通信モニター', 'Interface monitor'],
  'bundle-disc': [ID, '信頼の仕組み', 'How trust works'],
  csr: [ID, '証明書の発行申請に手動で署名する', 'Signing certificate signing requests manually'],
  rotation: [ID, 'ルート CA を切り替える', 'Rotating the root CA'],
  policy: [ID, '通信を停止して確かめる', 'Checking by stopping communication'],
  otel: [OBS, 'データの流れ', 'How the data flows'],
  export: [OBS, '送信を許可する', 'Allowing export'],
  k8s: [OBS, '確認できるデータ', 'Data you can see'],
  conf: ['user/using/conformance-testing', '実行する', 'Running the checks'],
};
const manualFor = id => { const m = MANUAL[id]; if (m) openManual(m[0], tr(m[1], m[2])); };

const STORY = tr('margo.org のユーザーストーリー', 'margo.org user story');
const SECTIONS = () => [
  { t: tr('ユーザーストーリー：プラントオペレーター', 'User story: the plant operator'), icon: 'process-automation', items: [
    { id: 'us-apps', t: tr('① 2 社のアプリを見つける', '① Find two apps from two vendors'), d: tr('生産性を上げる 2 つのアプリ（Kaizen Analytics の Line Monitor と OptiSense Vision の Vision Inspector、どちらも架空の会社）をカタログで比べます。', 'Line Monitor and Vision Inspector come from two (fictional) vendors.'), href: '#/catalog', ref: STORY },
    { id: 'us-poc', t: tr('② テストラインで効果を確かめる', '② Prove it on a test line'), d: tr('フリートで「line=test-line」のデバイスだけにポリシーを作り、実機で動作を確かめます。', 'Create a policy for line=test-line only.'), href: '#/fleet', ref: STORY },
    { id: 'us-scale', t: tr('③ 世界中の工場へ数百台展開する', '③ Roll out to hundreds of devices'), d: tr('シミュレーターで拠点ごとにデバイスを「購入して電源を入れる」と、ゼロタッチで登録され、拠点を対象にしたポリシーでアプリが一斉に入ります。', 'Simulated devices onboard zero-touch and the site policy installs the apps.'), href: '#/onboarding', ref: STORY },
    { id: 'us-tools', t: tr('④ ひとつの道具で配布・更新・保守', '④ One tool for deploy, update, maintain'), d: tr('ポリシーのバージョンを上げると、決めた台数ずつ順番に更新され、失敗すれば自動で止まります。', 'Raise the version: waves, automatic pause on failure.'), href: '#/fleet', ref: STORY },
    { id: 'us-pane', t: tr('⑤ フリート全体の健全性を一か所で見る', '⑤ A single pane of glass'), d: tr('拠点ごとのオンライン台数・デプロイの状態・動いているバージョンを「フリート」で、メトリクスを「モニタリング」で見ます。', 'Fleet health per site; metrics in Observability.'), href: '#/fleet', ref: STORY },
    { id: 'us-auto', t: tr('⑥ 決まった作業を自動化する', '⑥ Automate the routine'), d: tr('新しく加わったデバイスにもポリシーが自動で適用されます。拠点ごとの「更新の時間帯」で、いつ更新を受け取るかも決められます。', 'Policies apply to new devices; update windows per site.'), href: '#/fleet', ref: STORY },
  ] },
  { t: tr('ユーザーストーリー：ほかの登場人物', 'User story: the other personas'), icon: 'users', items: [
    { id: 'us-dev', t: tr('アプリ開発者：一度作ればどこでも動く', 'App developer: build once'), d: tr('margo.yaml と部品をレジストリに公開すれば、どの Margo 対応デバイスにも配れます。', 'Publish once, deploy to any compliant device.'), href: '#/registry', ref: 'application-registry' },
    { id: 'us-oem', t: tr('デバイスメーカー：一度作ればどの管理ソフトでも', 'Device manufacturer: build once'), d: tr('工場で出荷時証明書と共通の出荷イメージを入れたデバイスが、電源を入れるだけで登録されます（deploy/70-ztp-device.sh）。', 'Factory certificate + generic image: the device onboards itself.'), href: '#/onboarding', ref: 'credential-provisioning' },
    { id: 'us-fms', t: tr('フリート管理ソフトのベンダー：どのアプリ・デバイスも管理', 'Fleet manager vendor'), d: tr('既存のソフト（flightctl）を Margo に準拠させる構成（flightctl モード）と、45 項目の準拠テストで確かめられます。', 'flightctl mode and the 45 conformance checks.'), href: '#/conformance', ref: 'management-interface' },
    { id: 'us-si', t: tr('システムインテグレーター：再利用できる配置パターン', 'System integrator: reusable patterns'), d: tr('ポリシーを「デプロイパターン」として書き出し、別の工場の管理サーバーで読み込めます。', 'Export a policy as a deployment pattern and import it elsewhere.'), href: '#/fleet', ref: STORY },
    { id: 'us-mb', t: tr('機械メーカー：機械と一緒にアプリを届ける', 'Machine builder: ship apps with the machine'), d: tr('機械に組み込んだデバイスがゼロタッチで登録され、その機械用のポリシー（ラベルで指定）でアプリが自動で入ります。', 'The machine\'s device onboards zero-touch; a label-based policy installs its apps.'), href: '#/onboarding', ref: STORY },
  ] },
  { t: tr('アプリケーション', 'Applications'), icon: 'catalog', items: [
    { id: 'ad', t: tr('アプリの説明書（margo.yaml）を読む', 'Read an Application Description'), d: tr('アプリの ID、名前、インストール方法、設定項目、設定画面が書かれたファイルです。「構造の説明」と YAML を切り替えて見比べてみましょう。', 'Switch between the structure guide and the YAML.'), href: '#/catalog/margo/apps/line-monitor', ref: 'application-description' },
    { id: 'pkg', t: tr('アプリのパッケージと保管庫（レジストリ）', 'Application Package & Registry'), d: tr('アプリはコンテナイメージと同じ OCI 形式で保管され、タグがバージョンを表します。レジストリ画面から、アプリの公開や登録も体験できます。', 'OCI storage format; publish and register from the registry page.'), href: '#/registry', ref: 'application-registry' },
    { id: 'tech', t: tr('インストール方法（Compose / Helm）', 'Deployment technologies'), d: tr('1 つのアプリが複数のインストール方法を持てます。Line Monitor は Compose と Helm の両方に対応しています。', 'Line Monitor offers both Compose and Helm.'), href: '#/catalog/margo/apps/line-monitor', ref: 'application-description §deploymentProfiles' },
    { id: 'ext', t: tr('独自の拡張（extensions）', 'Specification extensions'), d: tr('管理サーバー向けの拡張は、対応していなければ使わずに捨てます。デバイス向けの拡張は、そのままデバイスへ渡します。', 'Unknown management server extensions are ignored; device extensions propagate.'), href: '#/catalog/margo/apps/line-monitor', ref: 'extensibility/specification-extensions' },
  ] },
  { t: tr('デプロイ', 'Deployment'), icon: 'play', items: [
    { id: 'params', t: tr('設定項目と入力チェック', 'Parameters & schema validation'), d: tr('設定フォームは margo.yaml から自動で作られます。文字数・範囲・形式・小数の桁・選択肢がチェックされます（例: ポート番号に 80 を入れてみましょう）。', 'The form is generated from configuration; try an invalid port.'), href: '#/deploy/margo/apps/hello-world@1.1.0', ref: 'application-description §configuration' },
    { id: 'placement', t: tr('動かせるデバイスの条件（配置制約）', 'Placement constraints'), d: tr('デプロイ先ごとに、条件を満たすかどうかと、その理由が表示されます。たとえば Vision Inspector はカメラのあるデバイスでしか動きません。', 'OR of rule sets, AND of expressions. Vision Inspector requires a camera.'), href: '#/deploy/margo/apps/vision-inspector@1.0.0', ref: 'application-description §placementConstraints' },
    { id: 'yaml', t: tr('デプロイ指示書を YAML で書く', 'Author an ApplicationDeployment in YAML'), d: tr('デプロイ画面で「YAML で入力」を選びます。フォームと YAML を行き来でき、管理サーバーが整えた指示書とダイジェストを確認できます。', 'Use "YAML" in the deploy wizard and round-trip with the form.'), href: '#/deploy/margo/apps/hello-world@1.1.0', ref: 'desired-state §ApplicationDeployment' },
    { id: 'update', t: tr('設定変更・アップグレードと変更できない項目', 'Updates, upgrades & immutable'), d: tr('デプロイ画面の「設定変更 / アップグレード」から行います。変更すると新しいバージョン（リビジョン）ができます。immutable の項目は変更できません。', 'New revision/digest; immutable values are locked.'), href: '#/deployments', ref: 'application-description §immutable' },
    { id: 'delete', t: tr('削除 = 指示書から外す', 'Removal = absence from desired state'), d: tr('削除すると指示書一覧から消え、デバイスが「削除中 → 削除済み」と報告します。', 'The client reports removing → removed.'), href: '#/deployments', ref: 'desired-state' },
  ] },
  { t: tr('指示の受け取りと状態の報告', 'Desired state & status'), icon: 'sync', items: [
    { id: 'manifest', t: tr('指示書一覧（State Manifest）の取得', 'State Manifest (version, ETag, 304)'), d: tr('API プレイグラウンドで取得してみましょう。変化がないときは「変更なし（304）」が返ることも確認できます。', 'Fetch it in the playground and get a 304.'), href: '#/playground', ref: 'desired-state §State Manifest' },
    { id: 'bundle', t: tr('ダイジェスト付きの YAML とまとめ取り（バンドル）', 'Content-addressed YAML & bundles'), d: tr('URL に中身の sha256 が入っているので、同じ URL の内容は変わりません。初回や大量の更新では tar.gz でまとめて取得できます。', 'Immutable digest URLs and tar.gz bundles.'), href: '#/playground', ref: 'desired-state §Deployment Bundle' },
    { id: 'status', t: tr('デプロイ状態の報告', 'Deployment status & lifecycle'), d: tr('「待機中 → インストール中 → 稼働中」（ほかに 失敗・削除中・削除済み）。部品ごとの状態からアプリ全体の状態が決まります。', 'Component states aggregate into the overall state.'), href: '#/deployments', ref: 'deployment-status' },
    { id: 'codes', t: tr('エラーと予約コード 101 / 102 / 103', 'Errors & reserved codes'), d: tr('gw-01 配下の機器を「到達不能」にしてデプロイすると、コード 102 が報告されます。条件を満たさないデバイスに強制デプロイすると、デバイス側で拒否されます。', 'Make a gw-01 child unreachable to get 102.'), href: '#/devices/gw-01', ref: 'deployment-status §reserved codes' },
  ] },
  { t: tr('デバイスとプロファイル', 'Devices & profiles'), icon: 'server-stack', items: [
    { id: 'profile', t: tr('デバイスの能力の報告（プロファイル）', 'Device profile reporting'), d: tr('デバイス（仕様の用語では Workload Target）が、対応する方式・CPU・メモリ・周辺機器などを報告します。一覧表示と JSON を切り替えられます。', 'A device (a Workload Target in the specification) reports its technologies, CPU, memory, peripherals. Visual and JSON views.'), href: '#/devices/edge-01', ref: 'profiles' },
    { id: 'gateway', t: tr('ゲートウェイ型デバイス（配下の機器へのデプロイ）', 'See-thru gateways'), d: tr('gw-01 は配下の機器の能力も 1 台ずつ報告します。デプロイ先は「gw-01/sensor-a」と指定するか、「gw-01/*」でゲートウェイにおまかせできます。', 'gw-01 reports each child too. Directed (gw-01/sensor-a) or autonomous (gw-01/*).'), href: '#/devices/gw-01', ref: 'profiles §gateways' },
    { id: 'mapping', t: tr('独自の用語の対応付け（プロファイルマッピング）', 'Profile mapping'), d: tr('メーカー独自の項目名を、報告した能力の項目に対応付けます（仕様ではまだ意図の説明の段階です）。', 'Map own terms to characteristics (intent only in the specification).'), href: '#/playground', ref: 'profile-mapping' },
    { id: 'downtime', t: tr('確認の間隔・時間帯・停止時間', 'Polling & extended downtime'), d: tr('デバイス画面で設定します。停止時間中にデバイスが通信しないことを、通信モニターで確かめられます。', 'Configure on the device page; watch the monitor go quiet.'), href: '#/devices/edge-01', ref: 'api-requirements-and-security §downtime' },
  ] },
  { t: tr('デバイスとの通信（Management Interface）', 'Management Interface'), icon: 'network', items: [
    { id: 'mtls', t: tr('証明書による本人確認（相互 TLS）', 'Mutual TLS & SPIFFE authentication'), d: tr('プレイグラウンドで「証明書なし」「別の管理サーバー用の証明書」「信頼されない CA の証明書」を試すと、すべて拒否されます。', 'Try invalid identities in the playground.'), href: '#/playground', ref: 'api-requirements-and-security' },
    { id: 'problem', t: tr('エラーの書式（RFC 9457）', 'RFC 9457 problem details'), d: tr('間違った報告を送ると、どこが間違っているかが決まった書式（application/problem+json）で返ってきます。', 'Invalid requests return application/problem+json.'), href: '#/playground', ref: 'problem-types' },
    { id: 'retry', t: tr('混雑時・メンテナンス時の再試行（429 / 503）', 'Retries (429 / 503, Retry-After)'), d: tr('「管理サーバーの設定」でメンテナンスモードやアクセス回数の制限をオンにし、プレイグラウンドや通信モニターで確かめます。', 'Enable maintenance or rate limits, then watch.'), href: '#/settings', ref: 'problem-types §retryable' },
    { id: 'monitor', t: tr('通信をのぞいてみる', 'Observe the interfaces'), d: tr('デバイスとの実際の通信（ワークロード管理 API・証明書発行サービス・レジストリなど）をリアルタイムで見られます。', 'Watch real traffic live.'), href: '#/monitor', ref: 'management-interface' },
  ] },
  { t: tr('証明書と信頼（認証・認可フレームワーク）', 'Identity & trust (authentication and authorization framework)'), icon: 'lock', items: [
    { id: 'bundle-disc', t: tr('信頼する CA の一覧と接続情報', 'Trust bundle & discovery'), d: tr('デバイスは /.well-known/margo で接続情報を、SPIFFE バンドルで信頼する CA の一覧を受け取ります。最初の接続も、あらかじめ渡された証明書で相手を確かめます。', 'Discovery document and SPIFFE bundle.'), href: '#/identity', ref: 'trust-bundle-and-discovery' },
    { id: 'csr', t: tr('デバイスで鍵を作る方式（enrolled）', 'Enrolled mode (device key, signing request)'), d: tr('秘密鍵がデバイスの外に出ません。証明書の発行申請に手動で署名する流れも体験できます。', 'Keys never leave the device; manual request signing too.'), href: '#/identity', ref: 'credential-provisioning' },
    { id: 'rotation', t: tr('ルート CA の切り替え', 'Trust anchor rotation'), d: tr('「新 CA を公開 → 行き渡るのを待つ → 発行を切り替え → 古い CA を外す」の 4 手順を実行し、通信を止めずに切り替わる様子を確認します。', 'Run the 4-step playbook.'), href: '#/identity', ref: 'identity-lifecycle' },
    { id: 'policy', t: tr('受け入れリストと通信の停止（403）', 'Accepted-client policy & retire'), d: tr('デバイス画面で通信を停止すると、正しい証明書を持っていても拒否（403）されます。動いているアプリは止まりません。', 'Retired clients get 403; workloads keep running.'), href: '#/devices/edge-01', ref: 'wfm-identity-profile §Authorization' },
  ] },
  { t: tr('モニタリング', 'Observability'), icon: 'monitoring', items: [
    { id: 'otel', t: tr('データ収集と送り先の自動設定', 'Collector & OTLP variable injection'), d: tr('すべてのコンテナに、計測データの送り先が環境変数で自動的に渡されます。アプリはそこへ送るだけです。', 'Injected into every container.'), href: '#/observability', ref: 'collecting-workload-observability-data' },
    { id: 'export', t: tr('外部への送信は利用者が決める', 'User-controlled export'), d: tr('最初は外部へ送りません。デバイスごとにオンにすると、中央で見られるようになります。', 'Off by default; enable per device.'), href: '#/observability', ref: 'collecting §Exporting' },
    { id: 'k8s', t: tr('Kubernetes のモニタリング（MicroShift）', 'Kubernetes observability'), d: tr('クラスタの状態・イベント・Pod の使用量などを集めます（Helm のデプロイ技術の仕様が決めています）。edge-02 で確認できます。', 'Cluster, events, kubelet stats, metadata on edge-02 (required by the Helm deployment technology specification).'), href: '#/observability', ref: 'deployment-specification-helm §observability' },
  ] },
  { t: tr('仕様への準拠', 'Conformance'), icon: 'check-clipboard', items: [
    { id: 'conf', t: tr('仕様準拠テストを実行', 'Run the conformance checks'), d: tr('45 項目を実際の通信で検査し、送った内容と返ってきた内容を表示します。', '45 checks over real mutual TLS.'), href: '#/conformance', ref: 'all' },
  ] },
];

export function tourProgress() {
  const all = SECTIONS().flatMap(s => s.items);
  const d = done();
  return { done: all.filter(i => d.has(i.id)).length, total: all.length };
}

export const page = {
  async load() { return {}; },
  view() {
    const d = done();
    const p = tourProgress();
    return html`
      ${pageHeader(tr('Margo 仕様ツアー', 'Margo specification tour'),
        tr('Margo 仕様のすべての内容を、このデモで実際に試せます。「体験する」を押すと、その画面と操作のマニュアルが左右に並んで開きます。マニュアルだけ読むときは「マニュアル」を押します。試したらチェックを付けましょう（進み具合はこのブラウザに保存されます）。',
          'Every area of the Margo specification, experienced in this demo. "Try" opens the screen with its manual side by side; "Manual" shows only the manual. Tick each item when done (saved in this browser).'))}
      <div class="panel"><div class="row between"><b>${tr(`${p.done} / ${p.total} 項目を体験済み`, `${p.done} / ${p.total} experienced`)}</b>
        <button class="btn secondary" style="min-height:30px;padding:2px 12px;font-size:.8rem" @click=${() => { localStorage.removeItem(KEY); state.rerender(); }}>${tr('リセット', 'Reset')}</button></div>
        <div class="progressbar" style="margin-top:8px"><div style=${`width:${p.total ? p.done / p.total * 100 : 0}%`}></div></div></div>
      <div class="grid cols-2">${SECTIONS().map(s => html`<div class="panel">
        <div class="panel-h"><rh-icon set="ui" icon=${s.icon}></rh-icon><h3>${s.t}</h3><span class="small muted">${s.items.filter(i => d.has(i.id)).length}/${s.items.length}</span></div>
        ${s.items.map(i => html`<div class="tour-item ${d.has(i.id) ? 'done' : ''}">
          <input type="checkbox" .checked=${d.has(i.id)} @change=${() => toggle(i.id)} aria-label=${tr('体験済み', 'done')}>
          <div><div class="ttl">${i.t}</div><div class="small muted">${i.d}</div><div style="margin-top:4px">${specRef(i.ref)}</div></div>
          <div class="tour-acts">
            <a class="cta-btn" style="border:1px solid var(--blue);color:var(--blue);padding:4px 12px;font-size:.85rem" href=${i.href} @click=${() => manualFor(i.id)}>${tr('体験する', 'Try')} →</a>
            ${MANUAL[i.id] ? html`<button class="tour-manual" @click=${() => manualFor(i.id)} title=${tr('この項目のマニュアルだけを開く', 'Open only the manual for this item')}><rh-icon set="ui" icon="book-closed"></rh-icon>${tr('マニュアル', 'Manual')}</button>` : ''}
          </div>
        </div>`)}</div>`)}</div>`;
  },
};
