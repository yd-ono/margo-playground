**日本語** | [English](mep-003-user-stories-ztp-fleet.en.md)

# 設計提案 003: ユーザーストーリーを体験できるようにする（ゼロタッチ登録とフリート管理）

<!-- 設計提案（Margo Playground Enhancement Proposal）。形式は references/flightctl/docs/developer/enhancements/ の Enhancement Proposal に合わせています -->

- 状態: 実装済み（implemented、2026-12-11）
- 作成日: 2026-12-11
- 関係する資料: [zero-touch-and-fleet.md](../architecture/zero-touch-and-fleet.md)、[ユーザーストーリーを体験する](../../user/using/user-stories.md)、[ゼロタッチ登録でデバイスを加える](../../user/using/zero-touch-onboarding.md)、[フリートを管理する](../../user/using/managing-fleets.md)

## 概要

この設計提案（Margo Playground Enhancement Proposal）は、[margo.org のユーザーストーリー](https://margo.org/about/#interoperability)のすべての場面を、このデモで体験できるようにすると決めた記録です。そのために 3 つの仕組みを加えます。

1 つ目はゼロタッチ登録です。メーカーが工場で入れた出荷時証明書（Initial Device Identifier）と全台共通のイメージだけで、デバイスは電源を入れれば自分で登録します。standalone モードの独自拡張です。

2 つ目はフリート管理です。ラベルで選んだデバイスにポリシーでアプリを配り、段階的に更新し、拠点ごとに状態を見て更新時間帯を決めます。ポリシーは、デプロイパターンとして書き出し・読み込みもできます。これは管理サーバー（Workload Fleet Manager）の機能として作ります。

3 つ目はデバイスシミュレーターです。本物の証明書発行サービス（Margo Identity Service）とワークロード管理 API（Workload Management API）を使う模擬デバイスを、数百台単位で加えます。standalone モードで使う、デモの道具です。

あわせて、サンプルアプリを 2 つの架空のベンダーのものにします。Line Monitor は Kaizen Analytics、Vision Inspector は OptiSense Vision の製品という設定です。Line Monitor 2.2.0 は、段階的な更新の題材として公開します。

## 動機

利用者から「デバイスのゼロタッチプロビジョニングに対応し、Margo 仕様を読み直して、すべてのユーザーストーリーを体験できるようにしてほしい」という要望がありました。

### 調べたこと

まず、ユーザーストーリーがどこに書かれているかを調べました。仕様のリポジトリ（`references/specification`）には、ユーザーストーリーはありません。`system-design/index.md` がリンクする [margo.org の About ページ](https://margo.org/about/#interoperability)に、登場人物ごとの「エッジの相互運用性のユーザーストーリー」があります。

次の表は、その要点をまとめたものです。以下の節で出てくる ①〜⑥ は、プラントオペレーターの場面の番号です。

| 登場人物 | ユーザーストーリーの要点 |
|---|---|
| プラントオペレーター | ① 2 社の 2 つのアプリを見つける、② テストラインの PoC で確かめる、③ 世界中の工場に 500 インスタンスを展開する、④ 配布・更新・保守の道具を抑える、⑤ フリートの健全性をシングルペインで見る、⑥ アプリとデバイスへの作業を自動化する。さらに、更新を受け取る時期を拠点・システムの単位で決められること |
| アプリ開発者 | アプリを一度作って記述・パッケージし、フリート管理ソフトやデバイスを問わず多くの工場に届ける |
| デバイスメーカー | デバイスを一度作れば、どのフリート管理ソフトでも多様なアプリを動かせる |
| フリート管理ソフトのベンダー | アプリ開発者やデバイスメーカーを問わず、アプリとデバイスのフリートを大規模に管理する |
| システムインテグレーター | 再利用できる配置パターンで統合サービスを届け、運用はお客さまのフリート管理ソフトに任せる |
| 機械メーカー | アプリとデバイスを組み合わせて機械に付加価値を付け、一度の作業で多くの工場に届ける |

ゼロタッチについては、仕様の立場も確かめました。Margo の認証・認可フレームワーク（Margo Identity and Authorization Framework）の [Identity Layers](https://docs.margo.org/specification/identity/credential-provisioning/#identity-layers-informative) は、ブートストラップ層の基準を「運用者が配布経路で届けるか、デバイスやイメージを作るときに組み込む」としています。メーカーが入れた証明書から登録する方式（FDO、BRSKI など）は「まだ規定していない」としています。つまり、ゼロタッチ登録を作るなら、独自拡張になります。

### 足りなかったこと

これまでのデモで体験できなかったのは、③ 数百台への展開、⑤ 拠点ごとの一覧、⑥ 自動化、そして拠点単位の更新時期です。登場人物で言えば、システムインテグレーターと機械メーカーの場面もありませんでした。

デバイスの追加も手間がかかりました。デバイスごとにスクリプトと登録トークンが要ったからです。

### 目標

この設計提案の目標は次のとおりです。

- ユーザーストーリーの各場面に、体験できる画面または手順があること。UI の仕様ツアーから辿れること
- 仕様が決めていない部分は独自拡張や管理サーバーの機能として分け、利用者が区別できること
- デバイス（管理クライアント）から見た Margo のインタフェース（身元証明書、ワークロード管理 API、State Manifest）を変えないこと
- 大きな台数を、VM を増やさずに、実際の証明書発行サービスとワークロード管理 API の通信で試せること

### 目標としないこと

次のことは扱いません。

- FDO、BRSKI などの標準の方式の実装
- 出荷時証明書の鍵のハードウェア保護、失効の確認
- flightctl モードでのゼロタッチ登録（flightctl モードは flightctl の登録申請と自動承認を使います）
- 模擬デバイスでのコンテナの実行

## 提案

### ゼロタッチ登録

仕様の enrolled 方式での証明書の発行申請（Certificate Signing Request）の往復（`POST /enroll/v1/svid`、[発行申請による発行](https://docs.margo.org/specification/identity/credential-provisioning/#issuance-by-csr)）は、そのまま使います。差し替えるのは初回の認証だけです。次の図は、これまでの enrolled 方式とゼロタッチ登録を並べたものです。

```mermaid
flowchart LR
    subgraph before["これまで（enrolled）"]
        b1["デバイスごとのスクリプト<br/>＋ 使い捨ての登録トークン"] --> b2["POST /enroll/v1/svid<br/>Bearer トークン"] --> b3["身元証明書"]
    end
    subgraph after["ゼロタッチ登録"]
        a1["全台共通のイメージ<br/>＋ メーカーの出荷時証明書"] --> a2["POST /enroll/v1/svid<br/>出荷時証明書を TLS で提示"] --> a3["身元証明書<br/>（名前は SPIFFE ID から知る）"]
    end
```

2 つの流れは、真ん中の箱が同じエンドポイントです。違うのは、左の箱で何を持っているかと、真ん中で何を見せるかだけです。

運用者が登録するのは、「信頼するメーカー」と「受け入れ予約（シリアル番号、名前、役割、ラベル）」です。予約のないデバイスは `403` で断り、受け入れ待ちとして UI に出します。メーカー単位の自動受け入れも選べます。

デバイスのイメージは全台共通です（`GET /wfm/v1/ztp/image`）。イメージの `clientId` は空です。デバイスは身元証明書（SPIFFE Verifiable Identity Document）の SPIFFE ID から自分の名前を知り、`client-config` 拡張から役割を知ります。

メーカーの役は、`margo-gateway factory init` / `idevid`（`src/pkg/factory`）と `deploy/70-ztp-device.sh`（VM `edge-03`）が演じます。

### フリート管理

`FleetPolicy` は、「selector に合うデバイスすべてで、このアプリをこのバージョンと設定値で」という宣言です。調整ループが、デバイスごとにふつうの指示書（ApplicationDeployment）を作り、更新し、消します。次の図は、1 つのポリシーが指示書に展開される様子です。

```mermaid
flowchart LR
    pol["FleetPolicy<br/>selector・アプリ・バージョン・値・batchSize"] --> loop["調整ループ（fleetLoop）"]
    loop --> d1["ApplicationDeployment<br/>（device-a、PolicyID 付き）"]
    loop --> d2["ApplicationDeployment<br/>（device-b、PolicyID 付き）"]
    loop --> d3["…"]
    d1 & d2 & d3 --> sm["各デバイスの State Manifest<br/>（仕様どおり）"]
```

右端の指示書一覧（State Manifest）は仕様どおりの形です。ポリシーという考え方は管理サーバーの中だけにあり、デバイスには届きません。

このポリシーの上に、いくつかの機能を載せます。

段階的な展開では、`batchSize` でデバイスを組に分けます。前の組が `installed` になってから次に進み、失敗があれば自動で一時停止します。

拠点ごとの状態は `GET /wfm/v1/fleet` で見られます。拠点ごとの更新時間帯は `PUT /wfm/v1/fleet/settings` で決め、Extended Workload Fleet Manager Client Downtime の設定（[仕様](https://docs.margo.org/specification/margo-management-interface/api-requirements-and-security/#extended-wfm-client-downtime)）をまとめて入れます。ラベルは `PUT /wfm/v1/clients/{id}/labels` で編集します。

システムインテグレーター向けには、デプロイパターンを用意します。ポリシーを `x-margo-demo-deployment-pattern` として書き出し、別の環境で読み込めます。読み込んだポリシーは、一時停止の状態で作ります。

### デバイスシミュレーター

`cmd/margo-device-sim` は Gateway と同じイメージに入れ、コンテナ `margo-device-sim` として standalone モードで起動します。

模擬デバイスは、自分の出荷時証明書でゼロタッチ登録します。そのうえで身元証明書による相互 TLS を使い、デバイスの特性（Profile）、指示書一覧、デプロイ状況（Deployment Status）を実際にやり取りします。模擬なのはインストールだけです。

模擬デバイスを加えるときは、Gateway の `POST /wfm/v1/simulator/devices` を呼びます。この 1 回で、模擬メーカーの信頼、シリアル番号の予約（ラベル付き）、電源投入をまとめて行います。

### UI

UI には、新しい画面を 2 つ加えます。「フリート」（`#/fleet`）と「ゼロタッチ登録」（`#/onboarding`）で、どちらも `ui/src/pages/fleet.js` にあります。

デバイス画面には、ラベルの編集、「ゼロタッチ」のタグ、模擬デバイスの要約を加えます。仕様ツアーの先頭には「ユーザーストーリー：プラントオペレーター」（6 項目）と「ユーザーストーリー：ほかの登場人物」（5 項目）を加え、全 40 項目にします。

## 設計の詳細

詳しくは [zero-touch-and-fleet.md](../architecture/zero-touch-and-fleet.md) を参照してください。ここでは要点だけを記録します。

`EnrollCSR` は、URI SAN のない証明書がトークンなしで提示されたときだけ、ゼロタッチ登録として扱います。身元証明書による更新と、登録トークンによる初回の判定は変えません。出荷時証明書の検証では、信頼するメーカーの CA までのパス、`clientAuth`、サブジェクトの `serialNumber` を確かめます。メーカー ID は、CA 証明書の指紋です。

ポリシーの展開は、手動のデプロイと同じ `CreateDeployment`、`UpdateDeployment`、`DeleteDeployment` を通します。そのため、指示書一覧の作り直しや flightctl モードの同期は変わりません。

デモのリセットでは、デプロイを消す前にポリシーを消します。

## 実装の履歴

2026-12-11 に実装し、次のことを確かめました。

- 模擬デバイスのゼロタッチ登録では、10 台（Osaka）と 6 台（Nagoya）が登録しました。
- ポリシーでの展開では、`site=Osaka` のポリシーで Line Monitor を 10 台に、4 台ずつの組で入れました。
- 段階的な更新では、Hello World 1.0.0 → 1.1.0 を、6 台に 2 台ずつの組で行いました。
- 実機のゼロタッチ登録では、VM `edge-03` が共通イメージで起動し、受け入れ待ちに現れました。管理サーバーで受け入れる（`site=Tokyo`、`line=test-line`）と、自分で登録しました（`client.yaml` の `clientId` は空）。続けて `line=test-line` のポリシーで入れたアプリが HTTP で応答しました。
- 仕様準拠テストは、43 項目がすべて合格しました。

## 欠点

この設計には 4 つの欠点があります。

まず、ゼロタッチ登録は独自拡張です。ほかの管理サーバーやデバイスとの相互運用性はありません。Margo が方式を決めたら、置き換える必要があります。

次に、自動受け入れには危うさがあります。メーカーの出荷時証明書を持つデバイスなら、誰のものでも受け入れてしまいます。

さらに、模擬デバイスが `client-config` 拡張から読むのは、証明書の更新の指示だけです。そのため、拠点ごとの更新時間帯の効果は実機でしか確かめられません。

最後に、flightctl モードは確かめていません。フリートのポリシーは flightctl モードでも動く作りですが、確かめたのは standalone モードだけです。

## 代替案

ほかに 3 つの案を検討しました。

1 つ目は、FDO や BRSKI を実装する案です。標準の方式は、相互運用性の点では望ましいものです。しかし、Margo が採用する方式をまだ決めておらず、デモの規模に対して実装が大きくなります。そこで、この案は見送りました。今回の実装は、enrolled 方式の発行申請の往復を変えずに初回の認証だけを差し替えています。そのため、将来の方式にも置き換えやすい形です。

2 つ目は、ポリシーをデバイスに配り、デバイスが自分で判断する案です。これには、Margo の State Manifest の外に新しい仕組みが要ります。管理サーバーの中でデプロイに展開すれば、デバイスから見た仕様は変わりません。そこで、この案は採用しませんでした。

3 つ目は、シミュレーターを VM で作る案です。しかし数百台の VM を動かすには、ホストの資源が足りません。そこで、ワークロード管理 API と証明書発行サービスの通信を実際に行う軽い模擬デバイスにしました。台数の体験と、仕様どおりの通信を両立するためです。
