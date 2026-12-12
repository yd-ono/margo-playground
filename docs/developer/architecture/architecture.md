**日本語** | [English](architecture.en.md)

# アーキテクチャ

この文書は、Margo Playground の全体の構成を説明する設計資料です。ソースに手を入れる前に読んでおくと、どの部品がどこで動き、何と話すのかを見通せます。構成要素、ネットワークとポート、2 つのデプロイモード、アプリが配られるまでのデータの流れを順に扱います。

## 解こうとしている問題

Margo は、産業用のエッジデバイスにアプリを配るための共通仕様です。仕様では、アプリを配る側を管理サーバー（Workload Fleet Manager）、デバイスの中で指示を受け取る側を管理クライアント（Workload Fleet Manager Client）と呼びます。両者のあいだのやり取りは、ワークロード管理 API（Workload Management API、[仕様](https://docs.margo.org/specification/margo-management-interface/api-requirements-and-security/#general-requirements)）として決められています。

このデモの目的は、その仕様を手元で動かして確かめられるようにすることです。そのために、次の 3 つを設計の目標にしています。

- 仕様に書かれた振る舞いを、省略せずに再現する。
- 既存のフリート管理ソフトウェア（flightctl）を Margo に準拠させる例も見せる。
- 1 台の共用ホストの上で、ほかのデモと衝突せずに動く。

1 つ目と 2 つ目の目標は、そのまま 2 つのデプロイモードになりました。standalone モードは、Margo 仕様を完全に再現するリファレンス構成です。flightctl モードは、既存のソフトウェア（flightctl）を Margo 仕様に準拠させる構成です。既定は standalone です。3 つ目の目標は、名前の接頭辞 `margo-` と専用のネットワーク設計に表れています。

## システムの全体像

利用者はブラウザの UI から管理サーバーを操作します。管理サーバーはワークロード管理 API で、デバイスにあるべき状態（Desired State）を伝えます。下の図は、ホストの上のコンテナとエッジ VM の関係を描いたものです。ワークロード管理 API の矢印は standalone モードのものです。

```mermaid
flowchart LR
    user["利用者（ブラウザ）"]
    dev["アプリ開発者<br/>（deploy/40-publish-samples.sh）"]

    subgraph host["ホスト（podman / margo-net 10.89.150.0/24）"]
        ui["margo-ui<br/>nginx :8800"]
        gw["margo-gateway<br/>Margo Gateway（管理サーバー）"]
        reg["margo-registry<br/>OCI レジストリ :5050"]
        otel["margo-otel-central<br/>OTLP :4318"]
        prom["margo-prometheus<br/>:9095"]
        fctl["flightctl 制御プレーン<br/>（flightctl モードのみ）"]
    end

    subgraph edge["エッジ VM（virbr-margo 192.168.150.0/24）"]
        e1["edge-01<br/>Compose"]
        e2["edge-02<br/>Compose + Helm（MicroShift）"]
        g1["gw-01<br/>see-thru ゲートウェイ"]
    end

    user --> ui --> gw
    dev --> reg
    gw --> reg
    gw -.-> fctl
    e1 & e2 & g1 -- "ワークロード管理 API（相互 TLS, 192.168.150.2:443）<br/>standalone モード" --> gw
    e1 & e2 & g1 -- "証明書発行サービス :9443" --> gw
    e1 & e2 & g1 -- "イメージ / chart" --> reg
    e1 & e2 & g1 -. "オプトイン時のみ" .-> otel
    otel --> prom
    gw --> prom
```

図の中心は `margo-gateway` です。UI もデバイスも、まずゲートウェイと話します。アプリの実体は OCI レジストリに置かれ、デバイスはそこから直接取得します。メトリクスの送信は、デバイスがオプトインしたときだけです。

## 構成要素

コントロールプレーンはホスト上の rootful podman コンテナとして、デバイスは libvirt の VM として動きます。

中心にあるのが Margo Gateway `margo-gateway`（`src/internal/gateway`）です。ワークロード管理 API と証明書発行サービス（Margo Identity Service。ディスカバリー、トラストバンドル、証明書の発行、ゼロタッチ登録）を出し、UI 向けの管理 API も受け持ちます。フリートのポリシーの調整（あるべき状態に近づける処理）もここで動きます。flightctl モードでは、さらに flightctl への変換と flightctl アダプターを持ちます。アダプターは、デバイスごとの管理クライアントの役割を代わりに果たす部品です。

UI `margo-ui`（`ui/`）は、アプリカタログ、デプロイ、デバイス、証明書、通信モニターなどの画面を出します。`/wfm/` へのアクセスはゲートウェイへプロキシします。

レジストリ `margo-registry`（`registry:2`）は、アプリケーションレジストリ（Application Registry）とコンポーネントレジストリ（Component Registry）を兼ねる OCI レジストリです（[仕様](https://docs.margo.org/specification/applications/application-registry/#overview-of-api-endpoints)）。中央の観測基盤 `margo-otel-central` と `margo-prometheus` は、デバイスが送信をオプトインしたメトリクスの受け口と保存先です。ここまでの部品は、どちらのモードでも動きます。

モードによって入れ替わるのは、デバイス側です。standalone モードでは、各デバイスで Margo 管理クライアント `margo-wfm-client`（`src/internal/client`）が動きます。クライアントはワークロード管理 API をポーリングし、ワークロードを入れて状態を報告します。

flightctl モードでは、代わりに flightctl エージェント `flightctl-agent`（COPR の RPM）がワークロードと collector を入れます。エージェントは、デバイス所有者の設定に従って、デバイスの特性（Profile）の元になるハードウェア情報も報告します。ホスト側では flightctl の制御プレーン `margo-flightctl-*`（API、worker、periodic、delta-worker、DB、KV）が動きます。これは上流のイメージを変更せずに使っています。

デバイスの collector は、デバイス所有者が用意する OpenTelemetry collector です。Compose のデバイスでは `margo-otel-collector`、Kubernetes では `margo-otel-k8s` chart を使います。

エッジ VM は `margo-edge-01`（Fedora 44）、`margo-edge-02`（CentOS Stream 9 + MicroShift）、`margo-gw-01`（see-thru ゲートウェイ）の 3 台です。必要なときに、ゼロタッチ登録で加わる `margo-edge-03`（Fedora 44、`70-ztp-device.sh`）を足せます。`edge-03` とデバイスシミュレーター `margo-device-sim`（`src/cmd/margo-device-sim`）は standalone モードだけで使います。シミュレーターは、ゼロタッチ登録してワークロード管理 API を使う模擬デバイスです。インストールは模擬です。

## ネットワークとポート

ネットワークとポートは、すべて `deploy/env.sh` で定義しています。設計で最も気を使ったのは、ワークロード管理 API の 443 番の扱いです。

ホストには、全アドレスの 443 番を DNAT する別のソフトウェアが動いています。一方で、Margo 仕様はワークロード管理 API に 443 番を求めます（[Transport](https://docs.margo.org/specification/margo-management-interface/api-requirements-and-security/#transport)）。そこで、ワークロード管理 API はホストのアドレスではなく、ゲートウェイ専用のアドレスで公開しています。

### ネットワーク

ネットワークは 3 つあります。`margo-net`（podman bridge、`10.89.150.0/24`）は、コントロールプレーンのコンテナ同士が話すためのものです。

`margo-edge`（libvirt NAT、ブリッジ名 `virbr-margo`）は、エッジ VM がつながる `192.168.150.0/24` のネットワークです。ホストは `192.168.150.1` で、`edge-01` は `.11`、`edge-02` は `.12`、`gw-01` は `.21`、`edge-03` は `.13` です。

3 つ目の `margo-edge-direct` は、`virbr-margo` を共有する podman の unmanaged bridge です。持っているアドレスはワークロード管理 API 専用の `192.168.150.2` だけです。下の図は、この 3 つのネットワークとゲートウェイのつながりを描いたものです。

```mermaid
flowchart LR
    subgraph hostnet["ホスト"]
        subgraph mnet["margo-net 10.89.150.0/24"]
            gw["margo-gateway"]
            others["UI・レジストリ・観測基盤"]
        end
    end
    subgraph vbr["virbr-margo 192.168.150.0/24"]
        direct["192.168.150.2<br/>（margo-edge-direct）"]
        hip["192.168.150.1<br/>（ホスト）"]
        vms["edge-01 .11 / edge-02 .12<br/>gw-01 .21 / edge-03 .13"]
    end
    gw --- direct
    gw --- others
    vms -- "ワークロード管理 API :443" --> direct
    vms -- "証明書発行サービス :9443、レジストリ :5050" --> hip
```

図のとおり、デバイスはワークロード管理 API だけを `192.168.150.2` に送り、証明書発行サービスとレジストリにはホストのアドレスで届きます。`30-margo.sh` は `/etc/containers/networks/margo-edge-direct.json` を作り、ゲートウェイコンテナに `192.168.150.2` を直接割り当てます。ゲートウェイは `margo-net` と `margo-edge-direct` の両方につながるので、ホストの DNAT の影響を受けません。

### ポート

次の表は、`deploy/env.sh` が定義するポートの一覧です。ポートを足したり変えたりするときに、空きを確かめるために引いてください。

| 変数 | ポート | 公開先 | 内容 |
|---|---|---|---|
| `PORT_MARGO_WFM` | 443 | `192.168.150.2`（コンテナ直結） | Margo のワークロード管理 API（相互 TLS）。仕様で 443 が必須です（[Transport](https://docs.margo.org/specification/margo-management-interface/api-requirements-and-security/#transport)） |
| `PORT_MARGO_MIS` | 9443 | ホスト | 証明書発行サービス。ディスカバリー文書、SPIFFE トラストバンドル、`/enroll/v1/svid` |
| `PORT_GW_ADMIN` | 8480 | `127.0.0.1` のみ | ゲートウェイの管理 API（コンテナ内 8080）。UI がプロキシします |
| `PORT_UI` | 8800 | ホスト | UI |
| `PORT_REGISTRY` | 5050 | ホスト | OCI レジストリ（HTTPS、インフラ CA の証明書） |
| `PORT_OTEL` | 4318 | ホスト | 中央の OTLP/HTTP collector |
| `PORT_PROM` | 9095 | `127.0.0.1` のみ | Prometheus |
| `PORT_FCTL_API` | 3443 | ホスト | flightctl のユーザー API（flightctl モード） |
| `PORT_FCTL_AGENT` | 7443 | ホスト | flightctl エージェント用エンドポイント（flightctl モード） |

ゲートウェイのコンテナの内側では、ほかに 2 つのポートを開いています。`:8443` はワークロード管理 API の別リスナーで、準拠テストと API プレイグラウンドが使います。`:8090` は flightctl 向けの OIDC 発行者です。

## 2 つのデプロイモード

ワークロードを誰がインストールするかは、ゲートウェイの環境変数 `SOUTHBOUND` で決まります。既定の `none` が standalone モード、`flightctl` が flightctl モードです。どちらのモードでも、UI、管理 API、カタログ、デプロイの記録は変わりません。違うのは、管理サーバーとデバイスのあいだの運び方だけです。実装の分岐は [deployment-modes.md](deployment-modes.md) で詳しく説明しています。

### standalone モード（`SOUTHBOUND=none`）

standalone モードは、Margo 仕様を完全に再現するリファレンス構成です。デバイスでは Margo 管理クライアントが動き、相互 TLS のワークロード管理 API で管理サーバーとやり取りします。そして、ワークロードを自分で入れます。全体像の図に描いた矢印は、このモードのものです。

管理サーバーが管理するデバイスの設定（ポーリング間隔など）は、ベンダー拡張（[Specification Extensions](https://docs.margo.org/specification/extensibility/specification-extensions/)）の `client-config` エンドポイントから受け取ります。証明書は証明書発行サービスの `/enroll/v1/svid` で発行を受けます。UI のターミナルは、ゲートウェイからデバイスへの SSH で中継します。

デバイスの準備は `deploy/60-standalone-devices.sh` が行います。

1. `POST /wfm/v1/clients` でデバイスを登録します。
2. `GET /wfm/v1/clients/{id}/bootstrap` でブートストラップスクリプトを取得します。
3. VM の上でスクリプトを実行し、クライアントを起動します。

### flightctl モード（`SOUTHBOUND=flightctl`）

flightctl モードは、既存のソフトウェア（flightctl）を Margo 仕様に準拠させる構成です。Margo ゲートウェイが上位に立ち、その下のサーバーとエージェントは flightctl だけです。デバイスに Margo 管理クライアントはありません。下の図は、ゲートウェイの中の 2 つの部品が flightctl とどうつながるかを描いたものです。

```mermaid
flowchart LR
    subgraph host["ホスト"]
        ui["margo-ui"]
        subgraph gwbox["margo-gateway（SOUTHBOUND=flightctl）"]
            tr["変換（translate.go）<br/>指示書 → デバイス仕様"]
            ad["flightctl アダプター（adapter.go）<br/>デバイス状態 → Profile・Deployment Status"]
        end
        fapi["margo-flightctl-api<br/>ほか worker・DB"]
        reg["margo-registry"]
    end
    subgraph dev["エッジ VM"]
        agent["flightctl-agent"]
        wl["ワークロード"]
        col["margo-otel-collector<br/>（flightctl compose アプリ）"]
    end
    ui --> gwbox
    tr -- "デバイス仕様（PUT）、承認、コンソール" --> fapi
    fapi -- "デバイスの状態（10 秒ごとに取得）" --> ad
    agent -- "望ましい状態の取得、状態の報告" --> fapi
    agent --> wl
    agent --> col
    agent -- "イメージ / chart" --> reg
```

行きと帰りで、別の部品が働いている点に注目してください。行きは変換（`translate.go`）です。指示書一覧（State Manifest）を flightctl のデバイス仕様に変換し、ワークロードのインストールは flightctl エージェントに任せます。

帰りは flightctl アダプター（`adapter.go`）です。アダプターは、デバイスごとに管理クライアントの役割を果たします。flightctl のデバイス状態から Profile とデプロイ状況（Deployment Status）を作り、ワークロード管理 API で受け取ったときと同じ処理で記録します。

flightctl がデバイスに配るのは、ワークロードと、デバイス所有者のプラットフォーム部品（OpenTelemetry collector）だけです。flightctl のソースは変更していません。詳しくは [gateway.md](gateway.md#flightctl-アダプター) と[設計提案 002](../enhancements/mep-002-flightctl-adapter.md)を参照してください。

## ゼロタッチ登録とフリート管理

Margo は、工場のオペレーターなどの立場からユーザーストーリーを公開しています（[margo.org のユーザーストーリー](https://margo.org/about/#interoperability)）。このデモでは、それを体験できるように 3 つの仕組みを加えました。どれも、デバイスから見た Margo のインタフェース（身元証明書、ワークロード管理 API、指示書一覧）を変えません。

1 つ目はゼロタッチ登録で、standalone モードだけの独自拡張です。デバイスはメーカーの出荷時証明書（Initial Device Identifier。メーカーが工場で入れる証明書）を提示し、`POST /enroll/v1/svid` で身元証明書（SPIFFE Verifiable Identity Document）を受け取ります。運用者は、管理サーバーでメーカーを信頼し、シリアル番号を受け入れ予約しておきます。

2 つ目はフリート管理で、これは管理サーバーの機能です。ポリシーは、ラベルの条件に合うデバイスごとに普通の ApplicationDeployment を作ります。段階的な展開、拠点ごとの状態と更新時間帯、デプロイパターンを扱えます。

3 つ目は、デモの道具としてのデバイスシミュレーター（standalone モード）です。`margo-device-sim` の模擬デバイスが、ゼロタッチ登録とワークロード管理 API の通信を実際に行います。

詳しくは [zero-touch-and-fleet.md](zero-touch-and-fleet.md) と[設計提案 003](../enhancements/mep-003-user-stories-ztp-fleet.md)を参照してください。

## デプロイのデータの流れ

ここでは、UI でアプリをデプロイしてから、デバイスで動き、状態が UI に戻るまでを追います。仕様の流れは [Deployment Workflow](https://docs.margo.org/specification/margo-management-interface/desired-state/#deployment-workflow) にあります。下の図は standalone モードの流れです。

```mermaid
sequenceDiagram
    autonumber
    participant UI as UI
    participant GW as Margo Gateway
    participant REG as レジストリ
    participant CL as 管理クライアント
    participant RT as podman-compose / helm

    UI->>GW: POST /wfm/v1/deployments（パッケージ、バージョン、プロファイル、デバイス、値）
    GW->>GW: 配置制約とパラメーターを検証し ApplicationDeployment を生成
    GW->>GW: YAML の sha256 を計算し、State Manifest を作り直す（manifestVersion+1、JCS、ETag、バンドル）
    loop ポーリング間隔ごと
        CL->>GW: GET /api/v1/deployments（If-None-Match: ETag）
        GW-->>CL: 200 State Manifest（変更がなければ 304）
    end
    CL->>GW: GET /api/v1/bundles/{digest} または /api/v1/deployments/{id}/{digest}
    CL->>CL: ダイジェストを検証し、デバイス上で配置制約を評価
    CL->>REG: Compose archive または Helm chart を取得
    CL->>RT: up -d / helm upgrade --install
    CL->>GW: POST /api/v1/deployments/{id}/status（pending → installing → installed）
    UI->>GW: GET /wfm/v1/deployments/{id}
    GW-->>UI: 状態と履歴
```

図のポイントは、ゲートウェイがデバイスに何も押し付けないことです。ゲートウェイは指示書一覧を更新して待つだけで、取りに来るのはクライアントです。この流れを手順に分けると、次のようになります。

1. デプロイを作ります。UI が `DeploymentRequest` を送ると、ゲートウェイはカタログのアプリケーション記述（Application Description）から、コンポーネント、パラメーター、配置制約を取り出します。そして指示書（[ApplicationDeployment](https://docs.margo.org/specification/margo-management-interface/desired-state/#applicationdeployment-yaml-definition)）を作ります（`deployments.go`）。
2. 指示書一覧を更新します。YAML を内容アドレスのブロブとして保存し、クライアントごとの[指示書一覧](https://docs.margo.org/specification/margo-management-interface/desired-state/#endpoints-state-manifest)を作り直します。`manifestVersion` はクライアントごとに単調に増えます。
3. クライアントがポーリングします。`If-None-Match` を付けて問い合わせます。ETag が本文のダイジェストと違うときや、`manifestVersion` が保存済みの値以下のときは受け取りません（[Client Validation Rules](https://docs.margo.org/specification/margo-management-interface/desired-state/#client-validation-rules)）。
4. YAML を取得します。初回や変更が多いときは[バンドル](https://docs.margo.org/specification/margo-management-interface/desired-state/#endpoints-deployment-bundle)（tar.gz）を、少ないときは個別の YAML を取得し、ダイジェストを検証します。
5. インストールします。デバイスの上で配置制約を評価してから、ワークロードを入れます。
6. 状態を報告します。コンテナや Pod の状態を観測し、変化があるたびに[デプロイ状況](https://docs.margo.org/specification/margo-management-interface/deployment-status/#request-body-attributes)を送ります。
7. 削除は、指示書一覧から消えることだけで伝えます。クライアントがアンインストールして `removed` を報告すると、記録が `deleted` になります。

flightctl モードでも、手順 1 と 2 は同じです。違うのは手順 3 から 7 で、デバイスのクライアントの代わりにゲートウェイが働きます。

まず手順 2 のあとで、`syncLoop` が `SyncClient` を実行し、`PUT` でデバイス仕様を置き換えます（[gateway.md](gateway.md#flightctl-への変換)）。配置制約を満たさないのに強制したデプロイは、flightctl に渡さずに止めます。手順 3 から 5 は、flightctl エージェントがワークロードを入れ、アプリの状態を flightctl に報告する形になります。

手順 6 と 7 は flightctl アダプターの仕事です。アダプターは 10 秒ごとにデバイスの状態を読み、デプロイ状況に直して記録します（[gateway.md](gateway.md#flightctl-アダプター)）。アプリがデバイスから消えると `removed` になり、記録が `deleted` になります。

## 関連資料

ゲートウェイの内部は [gateway.md](gateway.md) に、クライアントの内部は [wfm-client.md](wfm-client.md) にあります。証明書の基盤と SPIFFE ID は [identity-and-trust.md](identity-and-trust.md)、ゼロタッチ登録とフリート管理とデバイスシミュレーターは [zero-touch-and-fleet.md](zero-touch-and-fleet.md) で説明しています。UI のターミナルは [remote-terminal.md](remote-terminal.md)、UI の構成は [ui.md](ui.md) を参照してください。
