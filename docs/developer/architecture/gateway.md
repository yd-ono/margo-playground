**日本語** | [English](gateway.en.md)

# Margo Gateway

この文書は、`src/internal/gateway` を改修する人のための設計資料です。このパッケージは、Margo の管理サーバー（Workload Fleet Manager）、つまりアプリを配る管理側を実装しています。読み終えると、要求がどこから入り、どのループが何を動かし、状態がどこに残るのかを追えるようになります。

## 設計の目標

ゲートウェイには、性格の違う 3 種類の相手がいます。ワークロード管理 API（Workload Management API）で話しかけてくるデバイス、管理 API を呼ぶ UI とスクリプト、そして flightctl モードのときだけ下に控える flightctl です。この 3 者を 1 つのプロセスでさばくために、設計では次の方針をとっています。

- 北側（デバイスと UI）には、Margo のワークロード管理 API、証明書発行サービス（Margo Identity Service）、UI 向けの管理 API を出す。
- 南側（flightctl モードのみ）では flightctl を操作し、flightctl のデバイスごとに管理クライアントの役割も果たす。この部品を flightctl アダプターと呼ぶ。
- 状態はすべて `Store` が持ち、`/data/state.json` に保存する。
- 呼び出し元は、クライアント証明書の SPIFFE ID だけで決める。

状態の置き場所を 1 つにしたのは、リスナーとループがどれも同じデータを読み書きするからです。認可を証明書だけで決めるのは、Margo 仕様がそれを求めているからです（[Authorization](https://docs.margo.org/specification/identity/wfm-identity-profile/#authorization)）。

## 内部の構成

ゲートウェイは 1 つのプロセスで、5 つのリスナーと 5 つのバックグラウンドループを持ちます。下の図は、それらと呼び出し元の関係を描いたものです。

```mermaid
flowchart LR
    subgraph clients["呼び出し元"]
        dev["管理クライアント<br/>模擬デバイス"]
        ui["UI・スクリプト"]
        fc["flightctl"]
    end
    subgraph gw["margo-gateway serve"]
        wfm["ワークロード管理 API :443 / :8443<br/>wfmapi.go"]
        mis["証明書発行サービス :9443<br/>mis.go・identity.go"]
        north["管理 API :8080<br/>north.go ほか"]
        oidc["OIDC :8090<br/>oidc.go"]
        store[("Store<br/>state.json・blobs")]
        ev["EventLog<br/>（メモリ 3000 件）"]
        subgraph loops["バックグラウンドループ"]
            sync["syncLoop 30 秒"]
            enr["enrollmentLoop 10 秒"]
            ad["adapterLoop 10 秒"]
            fleet["fleetLoop 8 秒"]
            mnt["maintenanceLoop 1 時間"]
        end
    end
    dev --> wfm
    dev --> mis
    ui --> north
    fc -- "トークンの検証" --> oidc
    wfm & mis & north --> store
    wfm & mis & north --> ev
    fleet --> store
    sync -- "デバイス仕様（PUT）" --> fc
    ad -- "デバイス状態（GET）" --> fc
    enr -- "登録申請の承認" --> fc
    ad --> store
    sync --> store
```

図の中心は `Store` です。どのリスナーもループも、最後は `Store` を読み書きします。flightctl とつながる線は 3 本のループと OIDC だけなので、standalone モードではこの部分がまるごと眠っています。

## プロセスとリスナー

`margo-gateway serve` は、`ConfigFromEnv()` で環境変数から設定を読みます。そして `Gateway.Run()` が、リスナーとループを起動します。

リスナーは 4 種類です。`:443` と `:8443` は `serveWFM`（`wfmapi.go`）が受けるワークロード管理 API で、TLS 1.3 だけを受け付け、クライアント証明書（身元証明書、SPIFFE Verifiable Identity Document）を必須にします。`:9443` は `serveMIS`（`mis.go`）の証明書発行サービスで、インフラ CA のサーバー証明書で HTTPS を話します。

`:8080` は `northHandler`（`north.go`）の管理 API（`/wfm/v1/...`）です。ここには認証がありません。その代わり、ホストの `127.0.0.1:8480` だけに公開しています。`:8090` は `oidcIssuer.handler`（`oidc.go`）で、flightctl にゲートウェイを認証させるための OIDC 発行者です。どのリスナーも両方のモードで起動しますが、OIDC を使うのは flightctl だけです。

ループは 5 本あります。

- `syncLoop`（`translate.go`）は、flightctl への同期です。30 秒ごとと、`kick` されたときに動きます。standalone モードでは `SyncClient` がすぐに戻ります。
- `enrollmentLoop`（`north.go`）は、flightctl の登録申請を自動で承認します。10 秒ごとに、設定が有効なときだけ働きます。flightctl モードだけです。
- `adapterLoop`（`adapter.go`）は flightctl アダプターです。10 秒ごとに、デバイスの状態から Profile と Deployment Status を作ります。flightctl モードだけです。
- `maintenanceLoop`（`conformance.go`）は、管理サーバー自身の身元証明書を 1 時間ごとに確かめ、期限の前に更新します。
- `fleetLoop`（`fleet.go`）は、フリートのポリシーを 8 秒ごとに調整します。

### 主な環境変数

設定の既定値は、`server.go` の `ConfigFromEnv()` にあります。次の表は、改修やデバッグで触ることの多い変数の一覧です。

| 変数 | 既定値 | 内容 |
|---|---|---|
| `SOUTHBOUND` | `none` | `none`（standalone）または `flightctl` |
| `TRUST_DOMAIN` | `margo.demo` | SPIFFE のトラストドメイン |
| `WFM_ID` | `flightctl-wfm` | SPIFFE ID に入る管理サーバーの ID |
| `EXTERNAL_HOST` | `192.168.150.1` | 証明書発行サービス・レジストリなどを公開するホストのアドレス |
| `WFM_HOST` | `EXTERNAL_HOST` と同じ | ワークロード管理 API のアドレス（デプロイでは `192.168.150.2`） |
| `REGISTRY_HOST` | `<EXTERNAL_HOST>:5050` | デバイスから見たレジストリ |
| `REGISTRY_API` | `margo-registry:5000` | ゲートウェイから見たレジストリ |
| `SSH_KEY`、`SSH_USER` | `/ssh/id_ed25519`、`margo` | standalone の SSH ターミナル |
| `FLIGHTCTL_API` | `https://margo-flightctl-api:3443` | flightctl の API |
| `SIMULATOR_URL` | `http://margo-device-sim:8099` | デバイスシミュレーター（`simulator.go` が直接読みます） |

## 永続状態

ゲートウェイの状態は、すべて `Store`（`store.go`）が持ちます。変更のたびに `state.json` へ書き込みます。ホストから見ると `.state/margo/data/state.json` です。

いちばん大きいのは、カタログ、クライアント、デプロイの 3 つです。`packages`（`AppPackage`）は、カタログに登録したパッケージと、バージョンごとのアプリケーション記述とリソースを持ちます。`clients`（`ClientRecord`）は受け入れ済みのクライアントで、SPIFFE ID、状態、役割、設定、ラベル、身元証明書の情報、マニフェスト、登録トークンのハッシュを持ちます。ゼロタッチ登録のメーカーとシリアル番号（`ztp`）と、flightctl のデバイス名もここです。

`deployments`（`DeploymentRecord`）は、`ApplicationDeployment` とその YAML、ダイジェストの履歴、状態とその履歴を持ちます。flightctl への同期状態（`SouthboundState`）と、デプロイを作ったポリシー（`PolicyID`）もここに残ります。`targets`（`TargetRecord`）は、ワークロードターゲットと報告されたプロファイルです。キーは `clientId|workloadTargetId` の形です。

残りは機能ごとのデータです。`manufacturers`、`claims`、`attempts`（`Manufacturer`、`DeviceClaim`、`OnboardAttempt`）は、ゼロタッチ登録で信頼するメーカー、受け入れ予約、受け入れ待ちです（[zero-touch-and-fleet.md](zero-touch-and-fleet.md)）。`policies`（`FleetPolicy`）は、フリートのポリシーとその状態（`status`）です。`settings`（`GlobalSettings`）には、自動承認、メンテナンス、レート制限、トラストバンドルの連番（`misSequence`）と更新間隔、身元証明書の既定の取得方式と有効期間、ローテーションが入ります。

ここで 1 つ覚えておくと読みやすくなることがあります。`FlightctlDevice` を持つクライアントは、`Adapted()` が真になります。このクライアントでは、アダプターが管理クライアントの役割を果たすので、SPIFFE ID は空です。

デプロイの YAML とバンドルは、`state.json` ではなく `/data/blobs` にダイジェスト名で保存します（`blobCache`）。

古い版の Playground が保存した状態も、そのまま読み込めます。Preview Release 4 より前は、配置先を `deviceId` という名前で保存していました。`OpenStore` は読み込むときにこの名前を `workloadTargetId` に直します（`margo.UpgradeStoredJSON`）。起動時には `rerenderLegacyDeployments` が、古い名前で書かれた指示書の YAML を作り直します。YAML のダイジェストが変わるので、指示書一覧のバージョンが上がり、デバイスは作り直した指示書を受け取ります。これは保存したファイルだけの手当てで、API は古い名前を受け付けません。

カタログでは、同じバージョンのパッケージが公開し直されることがあります。`RegisterPackage` は、バージョンのマニフェストのダイジェストが変わったことに気付くと、そのバージョンから作ったデプロイの指示書を新しいアプリケーション記述で作り直します。

## ワークロード管理 API の要求の流れ

ワークロード管理 API への要求は、4 つの関門を順に通ります。下の図は、その順序と、それぞれで落ちたときの応答を描いたものです。

```mermaid
flowchart TD
    A["要求（:443 / :8443）"] --> B{"TLS 1.3 と<br/>クライアント証明書の検証<br/>（VerifyPeerCertificate）"}
    B -- "失敗" --> X1["TLS で拒否<br/>（margo-wm チャネルに記録）"]
    B -- "成功" --> C{"受け入れ済みで active か<br/>SPIFFE ID が一致するか"}
    C -- "いいえ" --> X2["403 not-authorized"]
    C -- "はい" --> D{"メンテナンス中か"}
    D -- "はい" --> X3["503 + Retry-After"]
    D -- "いいえ" --> E{"レート超過か"}
    E -- "はい" --> X4["429 + Retry-After"]
    E -- "いいえ" --> F["ハンドラー<br/>Profile・State Manifest・YAML・<br/>バンドル・Deployment Status"]
    F --> G["Store を更新<br/>イベントを記録"]
```

Profile と Profile mapping のパスにある `{workloadTargetId}` は、URL の 1 つの区切りです。配下の機器の ID は `gw-01%2Fsensor-a` のように `/` を `%2F` にして届くので、`targetSegment` がデコードしてからハンドラーに渡します（仕様の [Route Parameters](https://docs.margo.org/specification/margo-management-interface/profiles/#route-parameters)）。`/` がそのまま残っているパスは、どのエンドポイントにも当たらないものとして `404` にします。問題詳細の `instance` と通信モニターには、届いたとおりのパス（`%2F` のまま）を記録します。

ハンドラーにたどり着いた時点で、呼び出し元が誰かはもう確定しています。そのため、ハンドラーの中で要求の中身から呼び出し元を判断する必要はありません。各関門の詳しい中身は、次の「認証と認可」で説明します。

## 認証と認可

ワークロード管理 API の呼び出し元は、TLS で検証したクライアント証明書の SPIFFE ID だけで決まります。要求の本文やパスからは決めません（[Authorization](https://docs.margo.org/specification/identity/wfm-identity-profile/#authorization)）。もし本文の ID を信じると、あるデバイスが別のデバイスになりすまして指示書を読めてしまうからです。

検証は 4 段階で進みます。

1. `VerifyPeerCertificate` が、証明書のチェーンを現在のトラストアンカーで検証します。ローテーション中は、新旧両方のアンカーを使います。
2. 同じ関数が、ID の形を確かめます。`spiffe://<td>/margo/wfm/<wfm-id>/client/<client-id>` の形で、このゲートウェイのトラストドメインと `wfm-id` に属していなければなりません。
3. `wfmHandler` が `clients` を引きます。`status == "active"` で、かつ SPIFFE ID が一致しなければ 403 `not-authorized` を返します。
4. 同じく `wfmHandler` が制限をかけます。メンテナンス中は 503、レート超過は 429 を返し、どちらにも `Retry-After` を付けます（[Retry Semantics](https://docs.margo.org/specification/margo-management-interface/api-requirements-and-security/#retry-semantics)）。

レート制限はクライアントごとに数えます。その仕組みは `util.go` にあります。

## State Manifest の作り方

指示書一覧（State Manifest）は、デバイスごとの指示書の一覧です（[仕様](https://docs.margo.org/specification/margo-management-interface/desired-state/#endpoints-state-manifest)）。これを作るのが `recomputeManifestLocked(clientID)`（`deployments.go`）です。デプロイの作成・更新・削除のたびと、クライアントの承認や登録のたびに呼ばれます。下の図は、その判断の流れです。

```mermaid
flowchart TD
    A["phase == active のデプロイを<br/>ID 順に並べる"] --> B{"ID@ダイジェストを連結したキーは<br/>前回と同じか"}
    B -- "同じ" --> Z["何もしない<br/>（manifestVersion は増えない）"]
    B -- "違う" --> C["manifestVersion を 1 増やし<br/>deploymentId・digest・sizeBytes・url を並べる"]
    C --> D{"デプロイが 1 件以上あるか"}
    D -- "ある" --> E["tar.gz のバンドルを作る<br/>（margo.BuildBundle）"]
    D -- "ない" --> F
    E --> F["JCS で直列化し<br/>sha256 を強い ETag にする"]
```

最初の分岐が大事です。中身が変わらなければ `manifestVersion` を増やしません。こうしておくと、何度呼んでもデバイスに無駄なポーリング結果を返さずに済みます。

一覧の各要素の `url` は `/api/v1/deployments/{id}/{digest}` の形です（[Individual Deployment YAML](https://docs.margo.org/specification/margo-management-interface/desired-state/#endpoints-individual-deployment-yaml)）。デプロイ YAML のダイジェストは、`yaml.Marshal` の結果の sha256 です（`renderDoc`、[Digest](https://docs.margo.org/specification/margo-management-interface/desired-state/#protocol-digest)）。

バンドル（[Deployment Bundle](https://docs.margo.org/specification/margo-management-interface/desired-state/#endpoints-deployment-bundle)）は、各 YAML を `<id>.yaml` として入れた tar.gz です。ファイル名の順に並べ、更新時刻をゼロにしているので、同じ内容からは同じダイジェストができます。クライアントごとに、直近 50 件を許可リストに残します。

ETag は、`margo.CanonicalJSON`（RFC 8785 JCS）で直列化した本文の `"sha256:..."` です（[ETag and Caching](https://docs.margo.org/specification/margo-management-interface/desired-state/#protocol-etag-and-caching)）。JCS を使うのは、キーの順序や空白が違っても同じ ETag になるようにするためです。

### ワークロード管理 API での配信

作った指示書一覧は、4 つのエンドポイントで配ります。

`GET /api/v1/deployments` は一覧そのものを返します。`Accept` が合わなければ 406 です。`ETag` と `Cache-Control: private` を付け、`If-None-Match` が一致すれば 304 を返します。

`GET /api/v1/deployments/{id}/{digest}` は個別の YAML を返します。返すのは、呼び出し元のデプロイで、過去に発行したダイジェストだけです。範囲外のものも 404 `deployment-not-found` で返し、存在しないものと区別しません。応答は `immutable` でキャッシュでき、gzip にも対応します。

`GET /api/v1/bundles/{digest}` はバンドルを返します。クライアントの許可リストにあるダイジェストだけで、それ以外は 404 `invalid-bundle` です。

`POST /api/v1/deployments/{id}/status` は、デプロイ状況（Deployment Status）を受け取ります。本文を検証し、初回は 201、2 回目からは 200 を返します。`adoptedManifestVersion` が発行済みの値を超えるときや、コンポーネントに過不足があるときは 422 です（[Deployment Status](https://docs.margo.org/specification/margo-management-interface/deployment-status/#response-codes)）。

削除中（`deleting`）のデプロイに `removed` が報告されると、記録は `deleted` になります。デモのリセットで `AutoPurge` が付いていれば、記録そのものも消します。

## flightctl への変換

ここからは flightctl モードの話です。このモードでは、`SyncClient`（`translate.go`）がクライアントのあるべき状態を flightctl のデバイス仕様に変換します。そして `PUT /api/v1/devices/{name}` で仕様を丸ごと置き換えます。デバイスに Margo 管理クライアントは配りません。下の図は、2 つの入力が 1 つのデバイス仕様にまとまる様子です。

```mermaid
flowchart LR
    subgraph in["Margo 側"]
        dep["クライアントの<br/>active なデプロイ"]
        plat["デバイス所有者の<br/>プラットフォーム設定"]
    end
    subgraph conv["SyncClient"]
        wa["workloadApps<br/>コンポーネント → アプリ"]
        ps["platformSpec<br/>collector・設定ファイル"]
        chk{"配置制約・子ターゲット<br/>・退役を確認"}
    end
    spec["flightctl のデバイス仕様<br/>（PUT /api/v1/devices/{name}）"]
    dep --> chk -- "通す" --> wa --> spec
    chk -- "止める" --> err["SouthboundState.Error"]
    plat --> ps --> spec
```

入力の 1 つは、デバイス所有者のプラットフォームです。`platformSpec` は inline config で 2 つのファイルを置きます。`/etc/margo/otel-collector.yaml` と、コンテナに OTLP の送り先を渡す環境変数を書いた `/etc/containers/containers.conf.d/50-margo-otel.conf` です。そのうえで collector を compose アプリ `margo-otel-collector` として配ります。Kubernetes のデバイス（ラベル `margo.org/k8s=true`）には、Helm アプリ `margo-otel-k8s` も配ります。イメージはダイジェストで固定します（`pinned`）。

逆に、配らないものもはっきり決めています。`client.yaml`、身元証明書、登録トークン、トラストバンドルです。デバイスの身元は flightctl のものを使うので、Margo の資格情報は要らないからです。

もう 1 つの入力は、デプロイのワークロードです。`workloadApps` が、コンポーネントを flightctl のアプリに直します。アプリ名は `AppName()` で `m-<id 先頭 8 文字>-<コンポーネント名>` になります。Compose のコンポーネントでは、`compose.yaml` 以外のファイルを `/var/lib/margo/components/<app>/` に配り、参照を絶対パスに書き換えます。Helm のコンポーネントは、OCI の chart を `margo-<id 先頭 8 文字>` の名前空間に入れます。

### 変換で止めるもの

すべてのデプロイがそのまま flightctl に渡るわけではありません。次の場合は、止めるか扱いを変えます。

see-thru ゲートウェイの子（`workloadTargetId` に `/` を含む）宛てのデプロイは、`child workload targets need a see-thru gateway WFM client (standalone mode)` というエラーにします。子に配るには、ゲートウェイ機器の上で管理クライアントが動いている必要があるからです。

配置制約を満たさないのに強制したデプロイ（`Placement.Eligible` が偽）は、flightctl に渡さずに止めます（`withheld: the placement constraints are not satisfied by ...`）。アダプターがデバイスの管理クライアントとして配置を評価し、断った、という扱いです。

退役（`retired`）したクライアントは同期しません。管理をやめるだけなので、動いているワークロードは残ります。

flightctl が 400 を返したときは、デプロイを 1 つずつ外して原因を切り分けます。悪いデプロイだけを外し、残りは反映させます。前回と同じ仕様のときは送りません。仕様の sha256 を `lastSpecHash` で覚えておき、比べています。

### 同期の結果

結果は、各デプロイの `SouthboundState`（`Synced`、`Error`、アプリ名）に残します。デプロイの新しいバージョン（`Digest`）を初めて評価したときは、そのときの `manifestVersion` を `SouthboundState.ManifestVersion` に記録します。アダプターは、これを `adoptedManifestVersion` として報告します。

standalone モードでは `SyncClient` はすぐに戻り、クライアントが自分でインストールします（[deployment-modes.md](deployment-modes.md)）。

## flightctl アダプター

flightctl モードのデバイスでは、flightctl エージェントだけが動きます。すると、Margo 仕様でクライアントが担う仕事、つまり Profile の報告とデプロイ状況の報告をする者がいなくなります。この穴を埋めるのが、`adapter.go` の flightctl アダプターです。アダプターは、デバイスごとに管理クライアントの役割を代わりに果たします。設計の経緯は[設計提案 002](../enhancements/mep-002-flightctl-adapter.md)を参照してください。

`Run()` は、`g.Fctl != nil`（`SOUTHBOUND=flightctl`）のときだけ `adapterLoop` を起動します。`adapterLoop` は 10 秒ごとに `adaptAll` を呼びます。1 周の流れは次の図のとおりです。

```mermaid
sequenceDiagram
    autonumber
    participant AL as adapterLoop（10 秒ごと）
    participant FC as flightctl API
    participant AD as adaptDevice
    participant ST as Store
    loop FlightctlDevice を持つクライアントごと
        AL->>FC: デバイスを取得
        FC-->>AL: status.systemInfo・applications・updated
        AL->>AD: adapterProfile で Profile を作る
        AD->>ST: 変わったときだけ TargetRecord を保存（Revision+1）
        AD->>AD: appState でデプロイごとの状態を作る
        AD->>ST: 変わったときだけ applyStatusLocked で記録
        AD->>ST: イベント（flightctl チャネル、ADAPT）
    end
```

図の中で 2 回出てくる「変わったときだけ」が肝心です。10 秒ごとに同じ内容を書き込むと、履歴とイベントログが無意味な行で埋まってしまうからです。

### Profile を作る

`adapterProfile` は、flightctl のデバイスの `status.systemInfo` から、Margo のデバイスの特性（Profile、[Compose](https://github.com/margo/deployment-specification-compose/blob/pre-draft/specification/margo-management-interface/compose-profile-characteristics.md) と [Helm](https://github.com/margo/deployment-specification-helm/blob/pre-draft/specification/margo-management-interface/helm-profile-characteristics.md) のデプロイ技術の仕様）を作ります。

銘板の情報 `x-margo-demo/nameplate`（この Playground 独自の特性）には、`biosVendor`（なければ `Unknown`）、`productName`、`productSerial` を入れます。`productSerial` がなければ `productUuid` を、それもなければデバイス名を使います。

CPU の `margo.org/resource/cpu` は、`cpuCores` と `cpuProcessors` の大きい方と、`architecture` から作ります。アーキテクチャは `x86_64` を `amd64` に、`aarch64` を `arm64` に読み替えます。メモリの `margo.org/resource/memory` は `customInfo.margoMemoryAvailableGiB` を使い、なければ `memoryTotalKb` から作ります。ストレージの `margo.org/resource/storage` は `customInfo.margoStorageAvailableGiB` です。

残りは有無の判定です。`netInterfaceDefault` があれば、`margo.org/interfaces` に `ethernet` を 1 つ入れます。周辺機器の `margo.org/peripherals` は、flightctl からは分からないので空の一覧にします。flightctl のアプリ `margo-otel-collector` が `Running` なら、独自の特性 `x-margo-demo/services` を `otelCollector: true` にします。デプロイ方式は、Compose には常に対応し、ラベル `margo.org/k8s=true` があれば Helm にも対応します。

ホストの情報（`hostname`、`kernel`、`distroName`、`distroVersion`、`netIpDefault`、`agentVersion` など）は、Profile の拡張 `x-margo-demo-extensions.host` に入れます。`agent` は `flightctl-agent (via Margo Gateway adapter)`、`mode` は `flightctl` です。

保存は、内容が変わったときだけです。`PUT /api/v1/profile` と同じ形でターゲット（`TargetRecord`）に保存し、`Revision` を増やします。子ターゲットは作らないので、デバイス自身以外のターゲットは消します。`lastSeen` が新しければ、クライアントの最終接続時刻も進めます。

これらの値は、デバイス所有者が flightctl エージェントの設定で報告させます。`deploy/50-edge-vms.sh` が、`system-info` の一覧を書いた `/etc/flightctl/conf.d/50-margo-system-info.yaml` を置きます。さらに、カスタム情報のスクリプト `/usr/lib/flightctl/custom-info.d/margoStorageAvailableGiB` と `margoMemoryAvailableGiB` も置きます。どちらも設定ファイルなので、flightctl のソースは変更しません。

### Deployment Status を作る

`adaptDevice` は、デバイスの `status.applications` と `status.updated` から、デプロイごとのデプロイ状況（[仕様](https://docs.margo.org/specification/margo-management-interface/deployment-status/#status-attributes)）を作ります。コンポーネントと flightctl のアプリは、`AppName(deploymentId, component)` の名前で対応させます。

コンポーネントの状態は、次の条件を上から順に調べ、最初に当てはまったもので決めます。順序に意味があるので、条件を足すときは位置に気をつけてください。

1. 削除中で、アプリがまだある（または更新中）なら `removing`。
2. 削除中で、アプリが消えたなら `removed`。
3. flightctl への変換で、配置制約を理由に止めたなら `failed`（`PLACEMENT_CONSTRAINTS_NOT_SATISFIED`）。
4. flightctl が仕様を受け付けなかった（その他の `SouthboundState.Error`）なら `failed`（`FLEET_MANAGER_REJECTED`）。
5. まだ flightctl に渡していない（`Synced` が偽）なら `pending`。
6. アプリが `Running` または `Completed` なら `installed`。
7. アプリが `Preparing`、`Starting`、`Unknown` なら `installing`。
8. アプリが `Error`、`Stopped` などなら `failed`（`CONTAINER_EXITED`）。
9. アプリがなく、デバイスの更新が失敗した（`updated.status` が `OutOfDate` で、`info` に fail を含む）なら `failed`（`INSTALL_FAILED`）。
10. アプリがまだないなら `installing`。

デプロイ全体の状態は、`margo.AggregateState` でコンポーネントの状態を集約して決めます。`failed` のときは、最初のエラーを付けます。

`adoptedManifestVersion` には、`SouthboundState.ManifestVersion` を使います。そのバージョンを flightctl に渡したときの `manifestVersion` です。ただし削除中のデプロイだけは、現在の `manifestVersion` にします。削除は、指示書一覧から消えたことで伝わるからです（[Adopted Manifest Version](https://docs.margo.org/specification/margo-management-interface/deployment-status/#adopted-manifest-version)）。

記録は、前回と同じなら何もしません。変わったときは、ワークロード管理 API と同じ `applyStatusLocked`（`wfmapi.go`）で記録します。履歴の追加も、`removed` で `deleted` にする処理も、デバイスから報告が来たときとまったく同じ道を通ります。アダプターを足しても、状態の意味が二重にならないようにするためです。利用者向けの対応表は [deployment-statuses.md](../../user/references/deployment-statuses.md#flightctl-モードでの状態の対応) にあります。

### 管理 API の制限

`Adapted()` のクライアントには、Margo の資格情報もクライアント設定もありません。そのため、管理 API の一部の操作を制限しています（`north.go`）。

登録申請の承認（`ApproveEnrollment`）では、役割を常に `device` にします。SPIFFE ID は空にし、登録トークンも作りません。flightctl のデバイスが変わったときは、古いターゲットを消します。

`POST /clients/{id}/{action}` のうち、`rotate-svid`、`acquisition`、`reenroll`、`sign-csr` は 409 を返します。`PUT /clients/{id}/settings`（ポーリング、停止期間、子ターゲット）も 409 です。flightctl エージェントは、自分の更新方針に従って動くからです。証明書のローテーションの進み具合を数えるときも、これらのクライアントは数えません（`identity.go`）。

## イベントログ

`EventLog`（`util.go`）は、UI の「通信モニター」に出す通信の記録です。メモリ上に直近 3000 件を持ちます。各イベントには連番 `seq` が付くので、`GET /wfm/v1/events?since=<seq>&channel=<名前>&limit=<件数>` で差分だけを取得できます。

記録はチャネルに分かれています。

- `margo-wm`: ワークロード管理 API のすべての要求と応答（メソッド、パス、状態、ヘッダー、本文の先頭 4000 文字）と、相互 TLS での拒否。
- `mis`: ディスカバリー文書とトラストバンドルの取得、証明書の発行申請（Certificate Signing Request）への署名、身元証明書の発行、ゼロタッチ登録（メソッド `ZTP`）とその拒否。
- `registry`: ゲートウェイからレジストリへの要求。
- `flightctl`: flightctl API の呼び出し、コンソールのセッション、アダプターによる Profile とデプロイ状況の導出（メソッド `ADAPT`、パス `profile/<id>` または `deployments/<id>/status`）。
- `gateway`: 内部の処理（マニフェストの発行、デプロイの作成、設定の変更、SSH ターミナルなど）。

`Event` 型のコメントには `north` というチャネルも書かれていますが、今のコードでは使っていません。

## ソースコードの地図

ここまでの説明を、ファイルの単位で引けるようにまとめました。変更したい振る舞いがどのファイルにあるかを探すときに使ってください。

| 分類 | ファイル | 責務 |
|---|---|---|
| 土台 | `server.go` | `Config`、`Gateway` 構造体、`New()`、`InitPKI()`、`Run()`、`Standalone()`、JSON と RFC 9457 Problem の書き出し |
| 土台 | `store.go` | 永続状態の型と `Store`。`/data/state.json` に原子的に書き込みます |
| 土台 | `util.go` | イベントログ、内容アドレスのブロブキャッシュ、クライアントごとのレート制限 |
| Margo API | `wfmapi.go` | ワークロード管理 API。相互 TLS の検証、受け入れ済みクライアントによる認可、メンテナンス（503）とレート制限（429）、Profile、Profile mapping、State Manifest、デプロイ YAML、バンドル、Deployment Status |
| Margo API | `mis.go` | 証明書発行サービス。`/.well-known/margo`、`/.well-known/spiffe/bundle.json`、`/enroll/v1/svid` |
| Margo API | `identity.go` | 証明書の基盤の読み込み、管理サーバーの身元証明書、クライアントへの身元証明書の発行（installed / enrolled）、発行申請への署名、トラストアンカーのローテーション |
| 管理 API | `north.go` | 管理 API のルーティング（`northHandler`）とハンドラー。カタログ、デバイス、登録申請、クライアント操作、デプロイ、証明書、イベント、メトリクス |
| 管理 API | `catalog.go` | アプリケーションパッケージの登録（タグ一覧 → マニフェスト → ブロブ）と公開（`PublishPackage`） |
| 管理 API | `deployments.go` | デプロイの作成・更新・削除、YAML からの取り込み、パラメーターの検証、State Manifest の再計算 |
| 管理 API | `ports.go` | 同じデバイス上のホストポートの衝突検出（Margo 仕様外の付加機能） |
| standalone | `standalone.go` | デバイス登録、ブートストラップスクリプト、ベンダー拡張 `client-config`。flightctl モードで使っていたデバイスを登録し直すと、導出したターゲットを消し、役割が変わったときは設定を初期値に戻します |
| standalone | `console_ssh.go` | UI ターミナルの SSH 中継 |
| flightctl | `translate.go` | Compose archive の検証、flightctl のアプリへの変換、デバイスのプラットフォーム仕様、`SyncClient`、`syncLoop` |
| flightctl | `adapter.go` | flightctl アダプター（`adapterLoop`、`adapterProfile`、`appState`、`adaptDevice`） |
| flightctl | `flightctl.go` | flightctl REST API（v1beta1）のクライアント。デバイス、登録申請、承認、仕様の置き換え、エージェント設定 |
| flightctl | `console.go` | UI ターミナルの WebSocket 中継（flightctl コンソール） |
| flightctl | `oidc.go` | 最小限の OIDC 発行者（ディスカバリー、署名鍵の鍵セット、トークン発行） |
| ユーザーストーリー | `ztp.go` | ゼロタッチ登録（独自拡張、standalone）。メーカーの信頼、受け入れ予約、受け入れ待ちの記録、出荷時証明書（Initial Device Identifier）の検証（`verifyIDevIDLocked`）とクライアントの作成（`ztpOnboardLocked`）、共通イメージ（`apiZTPImage`） |
| ユーザーストーリー | `fleet.go` | フリート管理（管理サーバーの機能）。ポリシーと調整ループ（`fleetLoop`、`reconcilePolicy`、`removeOrphans`）、拠点ごとの状態（`apiFleet`）、拠点の設定（`apiFleetSettings`）、デプロイパターン、ラベル（`apiClientLabels`） |
| ユーザーストーリー | `simulator.go` | デバイスシミュレーターとの連携。模擬メーカーの信頼、予約、電源投入、全削除 |
| デモの道具 | `conformance.go` | 組み込みの準拠テスト（`POST /wfm/v1/conformance/run`）と `maintenanceLoop` |
| デモの道具 | `playground.go` | API プレイグラウンド。仮想クライアント `ui-playground` としてワークロード管理 API に相互 TLS の実際の要求を送ります |
| デモの道具 | `demo.go` | デモのリセット（`POST /wfm/v1/demo/reset`）。デプロイの前にフリートのポリシーを消します。ゼロタッチ登録したデバイスは、模擬デバイスはすぐに、実機はアプリの削除後に消します |

## 管理 API の一覧

次の表は、`north.go` の `northHandler` が登録するエンドポイントの一覧です。すべて `/wfm/v1` の下にあります。UI に機能を足すときは、まずここに使える API があるかを確かめてください。

| 分類 | エンドポイント |
|---|---|
| 全般 | `GET /info`（`mode` を含む）、`GET /overview`、`GET`/`PUT /settings` |
| カタログ | `GET /registry/repositories`、`POST /registry/publish`、`GET`/`POST /catalog`、`GET`/`DELETE /catalog/{repo...}`、`GET /resources/{digest}`、`POST /evaluate` |
| デバイス | `GET /devices`、`GET /enrollments`、`POST /enrollments/{name}/approve`、`POST /enrollments/{name}/reject`、`GET /clients/{id}`、`POST /clients`、`GET /clients/{id}/bootstrap`、`PUT /clients/{id}/settings`、`POST /clients/{id}/{action}`、`DELETE /clients/{id}`、`GET /clients/{id}/console`、`PUT /clients/{id}/labels` |
| ゼロタッチ登録 | `GET /ztp`、`GET /ztp/image`、`POST /ztp/manufacturers`、`PUT`/`DELETE /ztp/manufacturers/{id}`、`POST /ztp/claims`、`DELETE /ztp/claims/{key}` |
| フリート | `GET /fleet`、`POST /fleet/policies`、`PUT`/`DELETE /fleet/policies/{id}`、`POST /fleet/policies/{id}/{action}`（`pause`、`resume`）、`GET /fleet/policies/{id}/export`、`POST /fleet/import`、`PUT /fleet/settings`、`GET /simulator`、`POST`/`DELETE /simulator/devices` |
| デプロイ | `GET`/`POST /deployments`、`POST /deployments/yaml`、`GET`/`PUT`/`DELETE /deployments/{id}`、`POST /playground` |
| 証明書 | `GET /identity`、`GET /identity/rotation`、`POST /identity/rotation/{step}`、`PUT /identity/settings` |
| その他 | `GET /events`、`GET /metrics`（Prometheus へのプロキシ）、`GET /provisioning/agent-config`、`POST /conformance/run`、`POST /demo/reset` |

`POST /clients/{id}/{action}` の `action` には、`retire`、`reinstate`、`rotate-svid`、`acquisition`、`reenroll`、`sign-csr`、`observability` を指定できます。

## 改修するときの勘所

最後に、このパッケージに手を入れるときに踏みやすい落とし穴をまとめます。

いちばん多いのは、ロックの扱いです。すべてのハンドラーは `Store.Lock()` か `RLock()` で排他しています。名前が `...Locked` で終わる関数は、呼び出し側がすでにロックを持っている前提で書かれています。ロックを持たずに呼ぶと、データが壊れるおそれがあります。逆に、ロックを持ったままロックを取る側の関数を呼ぶと、デッドロックします。

次に、デプロイやクライアントの状態を変えたら、`recomputeManifestLocked` を呼んで指示書一覧を作り直す必要があります。呼び忘れると、記録は変わっていてもデバイスには何も届きません。flightctl モードでは、あわせて `kick` でそのクライアントの同期を予約します。`kick` しなくても `syncLoop` は 30 秒ごとに回りますが、そのぶん反映が遅れます。

状態の意味を変えるときは、ワークロード管理 API とアダプターの両方を見てください。両者は `applyStatusLocked` を共有しているので、ここを変えれば両方のモードに効きます。逆に、アダプターだけに別の記録の道を作ると、モードによって状態の意味がずれてしまいます。

flightctl に関わる変更では、flightctl のソースを変えないという前提を守ってください。足りない情報は、`50-edge-vms.sh` が置くエージェントの設定やカスタム情報のスクリプトで補います。

最後に、イベントログはメモリ上にしかありません。ゲートウェイを再起動すると消えるので、再起動をまたいで追いたい情報はログ（`sudo podman logs margo-gateway`）か `Store` に残してください。
