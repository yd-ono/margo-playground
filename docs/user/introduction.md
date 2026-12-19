**日本語** | [English](introduction.en.md)

# はじめに

この章は、Margo をはじめて知る人のための入口です。
Margo がなぜ生まれたのか、誰が何を受け持つのか、アプリがどのような流れでデバイスに届くのかを、順を追って説明します。
読み終えるころには、ほかの文書に出てくる用語の意味がわかり、このデモ（Margo Playground）で何を確かめればよいかが見えているはずです。

## Margo が解こうとしている問題

工場の現場には、年々たくさんのコンピューターが入るようになりました。
生産ラインを見張るセンサーの集約装置、検査カメラにつながる小型サーバー、設備の近くに置く産業用 PC などです。
そして、その上で動くアプリケーションも、さまざまな会社から届きます。

困るのは、その管理の方法が会社ごとにばらばらなことです。
ある会社の分析アプリはその会社の管理ツールでしか配れず、別の会社の検査アプリにはまた別のツールが要ります。
デバイスのほうも、メーカーが決めた管理ソフトとしか話せないことがよくあります。
その結果、工場ではアプリやデバイスを増やすたびに管理の道具が増え、運用の手間とコストがふくらんでいきます。

この状態は、一度選んだ製品から離れにくい「ベンダーロックイン」も生みます。
新しい会社のよいアプリを試したくても、管理の仕組みごと入れ替える必要があれば、現場はなかなか踏み出せません。
Margo の仕様も、この課題を出発点にしています。

> 工場には多くの供給元からコンピューティングデバイスとアプリが大量に入り、そのライフサイクル管理が課題になりつつあります。Margo は、複数ベンダーが混在する環境で、こうしたインフラを大規模に保守・運用する複雑さを減らすことを目指しています。
>
> — [What is Margo?](https://docs.margo.org/)（Addressing Industrial Edge Pain Points より要約）

## Margo とは

Margo は、工場などのエッジ環境で動くアプリケーションを、メーカーやツールの違いを越えて同じ方法で管理するための公開仕様です。
Linux Foundation のもとで、産業オートメーションに関わる企業や個人が共同で作っています。
目指しているのは「エッジの相互運用性」、つまり、どの会社のアプリでも、どの会社のデバイスでも、どの会社の管理ソフトでも組み合わせて使える状態です。

そのために Margo は、管理ソフトとデバイスの間で交わすやり取りの形を決めます。
アプリをどう包んで届けるか、デバイスに何をしてほしいかをどう伝えるか、デバイスは結果をどう返すか、相手が本物かどうかをどう確かめるか、といった約束ごとです。
約束ごとが共通であれば、それぞれの会社は自分の製品を作り込みながらも、ほかの会社の製品とつながれます。
コンセントの形が決まっているから、どのメーカーの家電でもどの家の壁に挿せるのと同じ考え方です。

仕様の原文は `references/specification` に取得します。公式ドキュメントは [docs.margo.org](https://docs.margo.org/) で読めます。
このデモが沿っているのは、Preview Release 4（2026-12-15、コミット `21f6129`）です。
Preview Release 4 では、Compose と Helm に固有の決まりが本体から切り出され、デプロイ技術ごとの仕様になりました。
一覧は [Deployment Technology Specifications Registry](https://docs.margo.org/deployment-technology-specifications/registry) にあり、原文は `references/deployment-specification-compose` と `references/deployment-specification-helm` に取得します。
このデモが沿っている仕様は次のとおりです。

- [ワークロード管理 API（Workload Management API）](https://docs.margo.org/specification/margo-management-interface/workload-management-api-1.0.0-rc.4) 1.0.0-rc.4
- [トラストバンドル API（Trust Bundle API）](https://docs.margo.org/specification/identity/trust-bundle-api-1.0.0-rc.4) 1.0.0-rc.4
- [Margo の認証・認可フレームワーク（Margo Identity and Authorization Framework）](https://docs.margo.org/specification/identity/identity-framework/)
- [管理サーバーの身元確認プロファイル](https://docs.margo.org/specification/identity/wfm-identity-profile/)
- [Application Description](https://docs.margo.org/specification/applications/application-description/)（`margo.yaml`）
- [Application Registry](https://docs.margo.org/specification/applications/application-registry/#application-package-manifest) の Application Package
- [Workload Target Requirements](https://docs.margo.org/specification/workload-targets/workload-target-requirements/)（アプリの配置先に求めること）
- [Compose のデプロイ技術の仕様](https://github.com/margo/deployment-specification-compose/blob/pre-draft/README.md) 1.0.0-rc.4（`margo.org/deployment/compose`。Profile の特性、[Compose Archive の構造](https://github.com/margo/deployment-specification-compose/blob/pre-draft/specification/applications/application-registry.md#compose-archive-structure)、計測データの収集）
- [Helm のデプロイ技術の仕様](https://github.com/margo/deployment-specification-helm/blob/pre-draft/README.md) 1.0.0-rc.4（`margo.org/deployment/helm`。Profile の特性、使えない Helm の機能、計測データの収集）

### 登場する役割

Margo の仕組みを理解する近道は、誰が何を受け持つかを押さえることです。
仕様に出てくる役割を、このデモでの実体と合わせて紹介します。

最初の登場人物は、アプリを作って公開するアプリ開発者（App Developer）です。
アプリ開発者は、アプリの説明書とその部品をひとまとめにしたアプリケーションパッケージ（Application Package）を作ります。
このデモでは、`packages/` にあるサンプルを `deploy/40-publish-samples.sh` が公開します。

公開されたパッケージは、アプリケーションレジストリ（[Application Registry](https://docs.margo.org/specification/applications/application-registry/)）に置かれます。
レジストリは、コンテナイメージの保管でおなじみの OCI レジストリと同じ仕組みです。
このデモでは `registry:2` を `192.168.150.1:5050` で動かしています。

デバイスにアプリを配る管理側が、管理サーバー（Workload Fleet Manager）です。
管理サーバーはレジストリからパッケージを読み込み、利用者の指示に従って「どのデバイスに何を入れるか」を決めます。
このデモでは、Margo Gateway（`src/internal/gateway`）と UI がこの役を務めます。

デバイスの中で管理サーバーと話すソフトが、管理クライアント（Workload Fleet Manager Client）です。
管理クライアントは管理サーバーから指示を受け取り、アプリを入れたり消したりして、結果を報告します。
standalone モードでは Margo 管理クライアント（`src/internal/client`）がデバイスで動きます。
flightctl モードでは、Gateway の flightctl アダプターが flightctl エージェントの情報を使って、この役を代わりに務めます。

アプリが実際に動く場所は、ワークロードの置き場所（Workload target）、つまりデバイスです。
このデモでは edge-01、edge-02、gw-01 と、その配下の機器が該当します。
必要に応じて、ゼロタッチ登録で加える edge-03 と、デバイスシミュレーターの模擬デバイスも使えます。

デバイスを用意して管理する人がデバイス所有者（Device owner）です。このデモでは構築スクリプトとインストールスクリプトがこの役に当たります。
そして、デバイスを作るのがデバイスメーカー（Device manufacturer）です。この役は [margo.org のユーザーストーリー](https://margo.org/about/#interoperability)に出てきます。
このデモでは、ゼロタッチ登録で使う出荷時証明書（Initial Device Identifier）を発行する役（`margo-gateway factory`、`deploy/70-ztp-device.sh`、デバイスシミュレーター）として登場します。

役割どうしの関係を図にすると、次のようになります。

```mermaid
flowchart LR
  Dev["アプリ開発者<br/>（App Developer）"] -->|"パッケージを公開"| Reg["アプリケーションレジストリ<br/>（Application Registry）"]
  Reg -->|"パッケージを読み込む"| MGR["管理サーバー<br/>（アプリを配る管理側）"]
  MGR <-->|"指示書と状態報告"| Cl["管理クライアント<br/>（デバイスの中）"]
  Cl -->|"部品を取得"| Reg
  Owner["デバイス所有者<br/>（Device owner）"] -.->|"デバイスを用意"| Cl
```

注目してほしいのは、アプリ開発者と管理サーバーが直接やり取りしていないことです。
両者はレジストリを通してだけつながり、管理サーバーとデバイスは決められた API だけでつながります。
間に共通の約束ごとが挟まっているからこそ、それぞれを別の会社が作れます。

### 基本の流れ

ここからは、アプリが公開されてからデバイスで動き、その状態が報告されるまでの流れを追います。
次の図は、standalone モードでのやり取りを時間の順に並べたものです。

```mermaid
sequenceDiagram
  autonumber
  participant Dev as アプリ開発者<br/>（App Developer）
  participant Reg as Application Registry
  participant MGR as 管理サーバー<br/>（Margo Gateway）
  participant Cl as 管理クライアント<br/>（デバイス）
  Dev->>Reg: Application Package を公開
  MGR->>Reg: Package を読み込み、カタログに載せる
  Cl->>MGR: 自分の特性を Profile として報告
  Note over MGR: 利用者がアプリ・デバイス・パラメータを選ぶと<br/>指示書（ApplicationDeployment）を作る
  Cl->>MGR: State Manifest（指示書の一覧）を定期的に確認
  MGR-->>Cl: 変化があれば新しい一覧と指示書
  Cl->>Reg: 部品（Compose Archive・Helm chart・イメージ）を取得
  Note over Cl: アプリを入れる・消す
  Cl->>MGR: 結果を Deployment Status として報告
```

図の番号に沿って、何が起きているかを説明します。

1. アプリ開発者が、アプリケーションパッケージをレジストリに公開します。パッケージの中心は、アプリケーション記述（`margo.yaml`）という説明書です（[Uploading an Application Package](https://docs.margo.org/specification/applications/application-registry/#uploading-an-application-package)）。
2. 管理サーバーはレジストリからパッケージを読み込み、カタログに載せます（[Retrieving an Application Package](https://docs.margo.org/specification/applications/application-registry/#retrieving-an-application-package)）。
3. 管理クライアントは、デバイスの特性（Profile）を管理サーバーに報告します。CPU やメモリ、使える技術などです（[Profiles](https://docs.margo.org/specification/margo-management-interface/profiles/)）。仕様は、アプリの配置先を Workload Target と呼びます。この手引きと UI では、分かりやすく「デバイス」と呼んでいます。
4. 利用者がカタログからアプリを選び、デバイスとパラメータを決めると、管理サーバーは指示書（[ApplicationDeployment](https://docs.margo.org/specification/margo-management-interface/desired-state/#applicationdeployment-yaml-definition)）を作ります。指示書は「1 つのアプリをどのデバイスにどう入れるか」を書いた文書です。
5. 管理サーバーは管理クライアントごとに、そのデバイス（と、あれば配下の機器）に入れるべき指示書の一覧（[State Manifest](https://docs.margo.org/specification/margo-management-interface/desired-state/#endpoints-state-manifest)）を用意します。管理クライアントはこの一覧を定期的に確かめます。
6. 一覧に変化があれば、管理クライアントは新しい指示書を受け取ります（[Deployment Workflow](https://docs.margo.org/specification/margo-management-interface/desired-state/#deployment-workflow)）。
7. 管理クライアントは、レジストリから部品を取得します。
8. 取得した部品で、アプリを入れたり消したりします（[Workload Target Requirements](https://docs.margo.org/specification/workload-targets/workload-target-requirements/)）。
9. 最後に、結果をデプロイ状況（[Deployment Status](https://docs.margo.org/specification/margo-management-interface/deployment-status/)）として管理サーバーに報告します。

この流れには、Margo らしい考え方が 2 つ表れています。

1 つ目は、管理サーバーがデバイスに「これをしろ」と命令を送るのではなく、「こうあるべき」というあるべき状態（Desired State）を置いておく点です。
デバイスは自分から一覧を取りに行き、いまの状態をあるべき状態に近づけます。この処理を調整（reconcile）と呼びます。
工場のデバイスはネットワークが不安定だったり、決まった時間しか通信できなかったりします。
それでも、つながったときに一覧を見れば、何をすべきかが必ずわかります。

2 つ目は、削除も「一覧から外す」ことで伝える点です。
特別な削除命令はなく、指示書が一覧から消えたことが、そのアプリを消す合図になります。
あるべき状態だけを見ていれば、デバイスは迷わずに済みます。

flightctl モードでは、手順 3 と 5〜9 の管理クライアントの役割を Gateway の flightctl アダプターが受け持ちます。
アプリの出し入れは flightctl エージェントがします（[2 つのモード](#2-つのモード)）。

### 相手を確かめるしくみ

アプリを配る仕組みには、もう 1 つ欠かせないものがあります。それは、通信の相手が本物かどうかを確かめる仕組みです。
偽の管理サーバーがデバイスに不正なアプリを入れたり、偽のデバイスが管理サーバーから情報を盗んだりしては困ります。
Margo はこの部分を、[Margo の認証・認可フレームワーク](https://docs.margo.org/specification/identity/identity-framework/)として定めています。

考え方は、社員証と受付の関係に似ています。
管理サーバーと管理クライアントは、それぞれ身元証明書（SPIFFE Verifiable Identity Document）を持ちます。身元証明書は、`spiffe://...` という形の名前（SPIFFE ID）が書き込まれた X.509 証明書です（[身元証明書の仕様](https://docs.margo.org/specification/identity/svids/)）。
通信のたびに双方が証明書を見せ合い、相手の証明書が信頼できる発行元のものかを確かめます。これが相互 TLS です（[Identity and Authentication](https://docs.margo.org/specification/margo-management-interface/api-requirements-and-security/#identity-and-authentication)）。

信頼できる発行元の一覧が、トラストバンドル（信頼する CA 証明書の束）です（[Trust Bundle and Discovery](https://docs.margo.org/specification/identity/trust-bundle-and-discovery/)）。
証明書を発行し、トラストバンドルを配るのは証明書発行サービス（Margo Identity Service）という役です。このデモでは Gateway が証明書発行サービスも兼ねています。

デバイスが最初に証明書を受け取る手順が、オンボーディング（管理サーバーへの登録）です。
このデモの standalone モードでは、デバイスが自分の中で鍵を作り、証明書の発行申請（Certificate Signing Request）を証明書発行サービスに送って、身元証明書を受け取ります。
鍵はデバイスの外に出ません。

さらにこのデモは、仕様がまだ決めていない部分を独自に埋めた「ゼロタッチ登録」（Zero Touch Provisioning）も用意しています。
メーカーが工場で入れた出荷時証明書を使い、電源を入れるだけでデバイスが登録されます。

この仕組みのよいところは、どの会社の製品も同じ規則で相手を確かめる点です。
仕様は、管理クライアントを別の製品の管理サーバーに付け替える場合も、ベンダー固有の手順なしで済むように作られています（[管理サーバーの身元確認プロファイル](https://docs.margo.org/specification/identity/wfm-identity-profile/)）。
特定のベンダーの証明書の仕組みに縛られないことも、ロックインを防ぐための大事な約束です。

## このデモでできること

Margo Playground では、ここまで説明した流れを実際に動かして確かめられます。
試せることを、作業の順に紹介します。特に断りがなければ、どちらのモードでも試せます。

最初はカタログです。
アプリケーションレジストリからアプリを取り込み、カタログで中身を確かめられます。

次はデバイスです。standalone モードでは、デバイスを登録し、デバイス内で作った鍵で身元証明書を取得させられます。
工場で入れた出荷時証明書を使い、電源を入れるだけでデバイスを登録するゼロタッチ登録（独自拡張）も standalone モードで試せます。
同じく standalone モードでは、デバイスシミュレーターで模擬デバイスを数百台加え、規模の大きなフリートも試せます。

デプロイでは、配置の条件（どのデバイスで動かせるか）を理由付きで確かめてからデプロイできます。
Compose（podman）と Helm（MicroShift）の両方でアプリを動かせ、設定変更、バージョンアップ、削除、エラーも試せます。
standalone モードでは、配下の機器を持つゲートウェイ（see-thru gateway）を通した配布や、確認の時間帯と停止時間（Extended downtime）も確かめられます。

フリート（デバイスの集まり）の管理もできます。
ラベル（拠点 `site`、ライン `line`）で選んだたくさんのデバイスに、ポリシーでアプリをまとめて配れます。新しいバージョンは、決めた台数ずつ更新できます。
standalone モードでは、拠点ごとの状態を一か所で見て、拠点ごとに更新を受け取る時間帯も決められます。

証明書では、証明書の更新や、ルート CA の入れ替え（4 段階）を試せます。
モニタリングでは、データ送信を許可したデバイスのメトリクスを、中央の Prometheus で見られます。

最後に、検証の道具がそろっています。
API プレイグラウンドでは、ワークロード管理 API に相互 TLS の本物の要求を送り、応答の意味を確かめられます。
仕様準拠テストは、仕様の要求 45 項目を自動で検査します。
ターミナルでは、ブラウザからデバイスにログインし、アプリが本当に動いているかを見られます。

そして standalone モードでは、margo.org のユーザーストーリーの各場面を順に体験できます（[ユーザーストーリーを体験する](using/user-stories.md)）。

### ユーザーストーリーの登場人物

Margo は、仕様の方向を見失わないように、登場人物（ペルソナ）ごとのユーザーストーリーを掲げています。
ストーリーは [margo.org の About ページ](https://margo.org/about/#interoperability)にあり、仕様のリポジトリにはありません。

中心になるのは、工場を運営するプラントオペレーターの話です。
その話は、次の 6 つの場面からなります。

```mermaid
flowchart LR
  S1["① 2 社のアプリを<br/>見つける"] --> S2["② テストラインで<br/>効果を確かめる"]
  S2 --> S3["③ 世界中の工場に<br/>展開する"]
  S3 --> S4["④ 配布・更新・保守の<br/>道具を減らす"]
  S4 --> S5["⑤ フリート全体を<br/>一か所で見る"]
  S5 --> S6["⑥ 決まった作業を<br/>自動化する"]
```

小さく試して、効果を確かめてから大きく広げ、広げたあとも少ない手間で回す、という流れです。
冒頭で説明した「道具が増え続ける」問題に、正面から答える筋書きになっています。

このデモでは、各場面を次のように体験します。
① では「アプリカタログ」で、Line Monitor（Kaizen Analytics）と Vision Inspector（OptiSense Vision）を比べます。
② では `line=test-line` のデバイスを用意し、「フリート」のポリシーで配ります。
③ ではデバイスシミュレーターで拠点ごとにデバイスを加え、拠点（`site`）を対象にしたポリシーで配ります。
④ では 1 つの管理サーバーで Compose と Helm に配り、段階的に更新します。
⑤ では「フリート」の「拠点ごとの状態」、モニタリング、通信モニターを使います。
⑥ では、新しいデバイスへのポリシーの自動適用、メーカーごとの自動受け入れ、失敗時の自動停止を確かめます。
場面ごとの詳しい対応は [ユーザーストーリーを体験する](using/user-stories.md#プラントオペレーターの-6-つの場面) にあります。

ほかの登場人物にも、それぞれの願いがあります。
アプリ開発者は「一度作れば、どの Margo 対応デバイスでも動く」ことを望みます。このデモでは、Compose と Helm の両方に対応する Line Monitor の Application Package の公開で体験できます。
デバイスメーカーは「一度作れば、どのフリート管理ソフトでも使える」ことを望みます。これは出荷時証明書と共通イメージによるゼロタッチ登録で体験できます。
フリート管理ソフトのベンダーは「どのアプリ・どのデバイスも管理できる」ことを望みます。flightctl モードと仕様準拠テストがその答えです。
システムインテグレーターは再利用できる配置のパターンを、機械メーカーは機械と一緒にアプリを届けることを望みます。
前者はデプロイパターンの書き出しと読み込みで、後者はゼロタッチ登録とラベルを条件にしたポリシーで体験できます。

それぞれの体験が仕様そのものか、管理サーバーの機能か、独自拡張かの区別は [ユーザーストーリーを体験する](using/user-stories.md) にまとめています。

## 2 つのモード

このデモには、目的の違う 2 つの構成があります。
どちらのモードでも UI は同じで、指示書や状態報告の意味も変わりません。違うのは、管理サーバーの下で何が動いているかです。

standalone モード（既定）は、Margo 仕様を完全に再現するリファレンス構成です。
管理サーバーと、デバイス上の Margo 管理クライアントが、ワークロード管理 API で直接やり取りします。通信は相互 TLS で守られます。
仕様のすべてを自分の目で確かめたいときは、こちらを使います。

flightctl モードは、既存のソフトウェア（flightctl）を Margo 仕様に準拠させる構成です。
Margo Gateway が上に立ち、その下のサーバーとエージェントは flightctl だけです。デバイスに Margo 管理クライアントはありません。
Gateway の flightctl アダプターが、Margo の指示書を flightctl の設定に変換し、flightctl のデバイス状態から Profile と状態報告を作ります。
このモードは、すでにフリート管理ソフトを持っている会社が Margo に対応する方法の一例です。
管理ソフトを作り直さなくても、上に Margo の窓口を置けば仕様に合わせられることを示しています。

2 つのモードの違いは細かい点にも及びます。次の表は、項目ごとの違いを引くためのものです。

| | standalone モード（既定） | flightctl モード |
|---|---|---|
| 位置付け | Margo 仕様の完全な再現 | 既存のソフトウェアを Margo 仕様に準拠させる |
| 管理サーバーの下にあるもの | なし（Margo だけ） | flightctl（ソースは無改変） |
| デバイス上のソフト | Margo 管理クライアントと OTEL collector | flightctl エージェントだけ（collector とアプリはエージェントが入れます） |
| 管理サーバーとデバイスの間 | ワークロード管理 API（相互 TLS、身元証明書を使用） | flightctl の API とエージェント |
| デバイスでアプリを入れるもの | Margo 管理クライアント自身（Compose は `podman-compose`、Helm は `helm`） | flightctl エージェント（Gateway が指示書を flightctl の設定に変換） |
| Profile と状態報告 | クライアントがワークロード管理 API で報告 | Gateway の flightctl アダプターが flightctl のデバイス状態から作る |
| デバイスの準備 | インストールスクリプト（Quadlet で systemd サービスとして起動） | flightctl エージェントの登録申請を承認 |
| Margo 文書で運べない設定の配り方 | ベンダー拡張 `/api/v1/x-margo-demo-extensions/client-config`（[Specification Extensions](https://docs.margo.org/specification/extensibility/specification-extensions/)） | なし（確認の間隔や停止時間は設定できません） |
| see-thru gateway の配下の機器 | 使えます | 使えません |
| ターミナル | Gateway がデバイス所有者の SSH を中継 | flightctl のリモートコンソールを中継 |
| ゼロタッチ登録・デバイスシミュレーター | 使えます | 使えません（flightctl の登録申請と自動承認を使います） |
| フリートのポリシー | 使えます | 使える作りです（拠点ごとの更新時間帯は使えません） |
| 向いている用途 | Margo 仕様のすべてを確かめる | 既存のフリート管理ソフトを Margo に合わせる方法を見る |

構築手順は [standalone モードで構築する](installing/installing-standalone.md) と [flightctl モードで構築する](installing/installing-flightctl-mode.md) を参照してください。

## 全体の構成

最後に、それぞれのモードで、どの部品がどこで動いているかを図で示します。

### standalone モード

次の図は、standalone モードの部品と通信の向きを描いたものです。

```mermaid
flowchart LR
  UI["アプリカタログ UI<br/>:8800"] -->|"REST /wfm/v1"| GW["Margo Gateway"]
  GW -->|"OCI pull"| REG["Application Registry<br/>:5050"]
  subgraph edge["エッジデバイス（libvirt VM）"]
    E1["edge-01<br/>Fedora 44 / Compose"]
    E2["edge-02<br/>CentOS Stream 9 + MicroShift<br/>Compose / Helm"]
    G1["gw-01<br/>see-thru gateway<br/>sensor-a / sensor-b"]
  end
  edge -->|"ワークロード管理 API<br/>（相互 TLS）<br/>192.168.150.2:443"| GW
  edge -->|"証明書発行サービス<br/>（discovery・bundle・enroll）<br/>:9443"| GW
  edge -->|"pull"| REG
  edge -.->|"OTLP（許可したときだけ）"| OBS["中央コレクター :4318<br/>Prometheus :9095"]
```

エッジデバイスから出る矢印に注目してください。
ワークロード管理 API も証明書発行サービスもレジストリも、通信はデバイスの側から始まります。管理サーバーはあるべき状態を用意して待つだけで、デバイスが自分の都合のよいときに取りに来ます。

### flightctl モード

flightctl モードでは、デバイスはワークロード管理 API と証明書発行サービスを使いません（API プレイグラウンドと仕様準拠テストでは使います）。
次の図は、Gateway の下に flightctl が入った構成です。

```mermaid
flowchart LR
  UI["アプリカタログ UI<br/>:8800"] -->|"REST /wfm/v1"| GW["Margo Gateway<br/>（flightctl アダプター）"]
  GW -->|"デバイス設定<br/>API :3443"| FS["flightctl サーバー"]
  FS -->|"デバイスとアプリの状態"| GW
  subgraph edge["エッジデバイス（libvirt VM）"]
    AG["flightctl エージェント"] --> WL["アプリ（Compose / Helm）"]
    AG --> OC["OTEL collector"]
  end
  AG <-->|":7443"| FS
  WL -->|"pull"| REG["Application Registry<br/>:5050"]
```

UI から見た入口は standalone モードと同じ Gateway です。
その奥で、Margo の指示書が flightctl の言葉に訳されて、デバイスに届きます。

## 用語

この節は、ほかの文書を読んでいて用語に迷ったときに引くための一覧です。
用語は日本語で示し、仕様の英語の正式名を括弧で添えています。UI では平易な言い方を使っているので、その対応も載せています。
仕様やコードに出てくる略語の意味は、[README の「用語と略語」](../../README.md#用語と略語)にまとめています。

| 用語 | UI での言い方 | 意味 | 仕様 |
|---|---|---|---|
| アプリケーション記述（Application Description、`margo.yaml`） | アプリの説明書 | アプリの名前、部品（コンポーネント）、配置条件、パラメータを書いた文書 | [アプリケーション記述](https://docs.margo.org/specification/applications/application-description/) |
| デプロイ方式（Deployment Profile） | デプロイ方式 | デプロイ技術のキー（Compose か Helm か）と部品の一覧 | [デプロイ方式の属性](https://docs.margo.org/specification/applications/application-description/#deploymentprofile-attributes) |
| 配置の条件（Placement Constraints） | 動かせるデバイスの条件 | Profile の値に対する条件式 | [配置の条件の属性](https://docs.margo.org/specification/applications/application-description/#placementconstraints-attributes) |
| 指示書（ApplicationDeployment） | 指示書 | 1 つのデプロイのあるべき状態 | [指示書の YAML 定義](https://docs.margo.org/specification/margo-management-interface/desired-state/#applicationdeployment-yaml-definition) |
| 指示書一覧（State Manifest） | 指示書の一覧 | 管理クライアントごとの指示書の一覧とバージョン番号（`manifestVersion`） | [指示書一覧のエンドポイント](https://docs.margo.org/specification/margo-management-interface/desired-state/#endpoints-state-manifest) |
| デプロイ状況（Deployment Status） | 状態報告 | デバイスが報告する、指示書ごとの状態 | [デプロイ状況](https://docs.margo.org/specification/margo-management-interface/deployment-status/) |
| アプリの配置先（Workload Target） | デバイス、配下の機器、デプロイ先 | アプリを動かす場所。ID は `workloadTargetId` で、配下の機器は `gw-01/sensor-a` のように表します | [Workload Target Requirements](https://docs.margo.org/specification/workload-targets/workload-target-requirements/)、[see-thru gateway](https://docs.margo.org/specification/margo-management-interface/profiles/#see-thru-gateways) |
| デプロイ技術の仕様（Deployment Technology Specification） | — | Compose や Helm など、アプリの入れ方ごとの決まりをまとめた、本体とは別の仕様 | [Deployment Technology Specifications Registry](https://docs.margo.org/deployment-technology-specifications/registry) |
| 管理サーバー（Workload Fleet Manager） | 管理サーバー | デバイスにアプリを配り、状態を集める管理側。このデモでは Margo Gateway | [Margo の認証・認可フレームワーク](https://docs.margo.org/specification/identity/identity-framework/) |
| 管理クライアント（Workload Fleet Manager Client） | Margo 管理クライアント | デバイスの中で管理サーバーと話し、アプリを入れて結果を報告するソフト | [Workload Target Requirements](https://docs.margo.org/specification/workload-targets/workload-target-requirements/) |
| ワークロード管理 API（Workload Management API） | — | 管理サーバーとデバイスの間で指示書と状態報告をやり取りする API | [ワークロード管理 API](https://docs.margo.org/specification/margo-management-interface/workload-management-api-1.0.0-rc.4) |
| 証明書発行サービス（Margo Identity Service） | — | 証明書を発行し、トラストバンドルを配る役 | [トラストバンドルと発見](https://docs.margo.org/specification/identity/trust-bundle-and-discovery/) |
| 身元証明書（SPIFFE Verifiable Identity Document） | 身元証明書 | SPIFFE ID を持つ X.509 証明書 | [身元証明書の仕様](https://docs.margo.org/specification/identity/svids/) |
| 証明書の発行申請（Certificate Signing Request） | 証明書の発行申請 | デバイスが自分で作った鍵に証明書を出してもらうための申請 | [証明書の受け取り方](https://docs.margo.org/specification/identity/credential-provisioning/#acquisition-modes) |
| 相互 TLS（mutual TLS） | 相互 TLS | 双方が証明書を見せ合って相手を確かめる TLS 通信 | [身元確認と認証](https://docs.margo.org/specification/margo-management-interface/api-requirements-and-security/#identity-and-authentication) |
| トラストバンドル / トラストアンカー（Trust Bundle / Trust Anchor） | 信頼するルート CA の一覧 / ルート CA | 証明書の検証に使う CA | [トラストバンドルと発見](https://docs.margo.org/specification/identity/trust-bundle-and-discovery/) |
| 出荷時証明書（Initial Device Identifier） | 出荷時証明書 | メーカーが工場でデバイスに入れる証明書。このデモのゼロタッチ登録（独自拡張）で使う | [身元の層](https://docs.margo.org/specification/identity/credential-provisioning/#identity-layers-informative) |

## 次に読む文書

実際に動かしたい人は、[インストールの準備](installing/preparing-installation.md) から始めてください。
すでに環境がある人は、[UI の概要](using/ui-overview.md) で画面の歩き方を確かめるとよいでしょう。
仕様の要件ごとに実装を確かめたい人には、[Margo 仕様要件と実装の対応](references/spec-compliance.md) が役に立ちます。
