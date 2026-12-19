**日本語** | [English](mep-002-flightctl-adapter.en.md)

# 設計提案 002: flightctl モードを flightctl アダプター方式にする

<!-- 設計提案（Margo Playground Enhancement Proposal）。形式は references/flightctl/docs/developer/enhancements/ の Enhancement Proposal に合わせています -->

- 状態: 実装済み（implemented、2026-12-11）
- 作成日: 2026-12-11
- 関係する資料: [設計提案 001](mep-001-standalone-mode.md)、[deployment-modes.md](../architecture/deployment-modes.md)、[gateway.md](../architecture/gateway.md)、[デプロイの状態](../../user/references/deployment-statuses.md#flightctl-モードでの状態の対応)

## 概要

この設計提案（Margo Playground Enhancement Proposal）は、flightctl モードのデバイスから Margo 管理クライアントをなくすと決めた記録です。

変更後のデバイスで動くのは、flightctl エージェントだけです。管理クライアント（Workload Fleet Manager Client）の役割は、ゲートウェイの中の「flightctl アダプター」（`src/internal/gateway/adapter.go`）が受け持ちます。アダプターは flightctl のデバイス状態から、デバイスの特性（Profile）とデプロイ状況（Deployment Status）を作ります。そして、standalone モードでクライアントが報告したときと同じ形で記録します。

## 動機

まず、2 つのモードの位置付けを次のように分けました（利用者の決定）。

standalone（既定）は、Margo 仕様を完全に再現するリファレンス構成です。管理サーバー（Workload Fleet Manager）とデバイス上の Margo 管理クライアントが、Margo のワークロード管理 API（Workload Management API）でやり取りします。通信は、身元証明書（SPIFFE Verifiable Identity Document）を使う相互 TLS です。クライアントはワークロードを自分で入れます（`podman-compose`、`helm`）。この構成は変えません。

flightctl は、既存のソフトウェア（flightctl）を Margo 仕様に準拠させる構成です。上位に Margo Gateway を置き、その下のサーバーとエージェントは flightctl だけにします。

ところが、これまでの flightctl モードでは、ゲートウェイが flightctl を通して `margo-wfm-client` をデバイスに配っていました。次の図は、変更前と変更後の構成を並べたものです。

```mermaid
flowchart LR
    subgraph before["変更前"]
        g1["Margo Gateway"] --> s1["flightctl サーバー"]
        s1 <--> a1["flightctl エージェント"]
        a1 --> c1["margo-wfm-client<br/>（flightctl が配る）"]
        a1 --> w1["ワークロード"]
        c1 -- "Profile・状態（ワークロード管理 API）" --> g1
    end
    subgraph after["変更後"]
        g2["Margo Gateway<br/>＋ flightctl アダプター"] --> s2["flightctl サーバー"]
        s2 -- "デバイス状態" --> g2
        s2 <--> a2["flightctl エージェント"]
        a2 --> w2["ワークロード"]
        a2 --> o2["OTEL collector"]
    end
```

変更前の図では、デバイスから Margo Gateway へ戻る矢印が Margo クライアントから出ています。変更後は、その矢印が flightctl サーバーから出ます。デバイスの上から Margo のソフトウェアが消えたことが、この設計提案の核心です。

変更前の構成には 3 つの問題がありました。

1 つ目は、準拠の例になっていないことです。デバイスでは flightctl エージェントと Margo クライアントの 2 つが動いていました。実際には、Margo のクライアントを flightctl で配っているだけでした。

2 つ目は、複雑なことです。クライアントの設定、登録トークン、身元証明書の配布を、flightctl の設定ファイルで運ぶ必要がありました。

3 つ目は、standalone モードとの違いが小さいことです。2 つのモードを並べても、見せられる内容がほとんど変わりませんでした。

### 目標

この設計提案の目標は次のとおりです。

- flightctl モードのデバイスでは、flightctl エージェントだけでワークロードを動かすこと
- north 側（UI、north API、カタログ、デプロイの状態の意味）を、2 つのモードで同じにすること
- Margo の意味（状態の種類と集約、`adoptedManifestVersion`、エラーコード、「指示書から消えたら削除」）を保つこと（[Deployment Status](https://docs.margo.org/specification/margo-management-interface/deployment-status/#request-body-attributes)）
- Profile を flightctl のデバイス状態から作り、配置制約の判定に使えること（[Profiles](https://docs.margo.org/specification/margo-management-interface/profiles/)）
- flightctl のソース（`references/flightctl`）を変更しないこと。エージェントの調整はデバイス所有者の設定だけで行うこと

### 目標としないこと

デバイスに Margo クライアントがなくなるので、クライアントがいなければ成り立たない機能は flightctl モードでは扱いません。

1 つは、see-thru ゲートウェイの子のターゲットです。子へのデプロイには、ゲートウェイ役のデバイスで動く Margo 管理クライアントが必要だからです。

もう 1 つは、Extended downtime の設定（ポーリング間隔、時間帯、停止期間、[仕様](https://docs.margo.org/specification/margo-management-interface/api-requirements-and-security/#extended-wfm-client-downtime)）です。flightctl エージェントは flightctl の更新方針に従います。

さらに、flightctl モードのデバイスに Margo クライアントの身元証明書は発行しません。デバイスの身元は flightctl のものだからです。

## 提案

ゲートウェイに flightctl アダプターを加えます。`SOUTHBOUND=flightctl` のときだけ、`server.go` が `adapterLoop` を起動します。

アダプターは、デバイスの上にいたクライアントの代わりに、ゲートウェイの中から報告を作ります。次の図は、アダプターが 10 秒ごとに繰り返す処理です。

```mermaid
sequenceDiagram
    autonumber
    participant AD as flightctl アダプター（10 秒ごと）
    participant FC as flightctl API
    participant ST as 管理サーバーの記録
    loop 登録済みの各 flightctl デバイス
        AD->>FC: デバイスを取得
        AD->>ST: Profile を保存（PUT /api/v1/profile と同じ形）
        AD->>ST: Deployment Status を記録（applyStatusLocked）
        AD->>ST: 変化があれば ADAPT イベント（flightctl チャネル）
    end
```

記録の形は、standalone のクライアントがワークロード管理 API で送ってくるものと同じです。そのため、UI やカタログなど north 側のコードは、どちらのモードかを気にせずに同じ記録を読めます。

あるべき状態の受け渡しは、これまでどおりです。`translate.go` の `SyncClient` が指示書一覧（State Manifest）を flightctl のデバイス仕様に変換して渡します。変わるのは、渡す中身だけです。全体を描くと次のようになります。

```mermaid
flowchart TB
    ui["アプリカタログ UI"] --> gw["Margo Gateway<br/>（管理サーバー、flightctl アダプター）"]
    gw -- "デバイス仕様（プラットフォーム、ワークロード）" --> fs["flightctl サーバー"]
    fs -- "デバイスの状態、アプリの状態" --> gw
    fs <--> fa["flightctl エージェント"]
    fa --> wl["ワークロード（Compose / Helm）"]
    fa --> oc["OTEL collector"]
```

## 設計の詳細

### Profile の導出

配置制約を判定するには、デバイスの特性（Profile）が要ります。standalone ではクライアントが報告しますが、flightctl モードにはクライアントがいません。そこでアダプター（`adapterProfile`）が、flightctl のデバイスの `status.systemInfo` から Profile を作ります。

次の表は、Margo の特性ごとに、元にする flightctl の情報をまとめたものです。

| Margo の特性 | 元にする flightctl の情報 |
|---|---|
| `x-margo-demo/nameplate`（独自の特性） | `biosVendor`（なければ `Unknown`）、`productName`、`productSerial`（なければ `productUuid`、それもなければデバイス名） |
| `margo.org/resource/cpu` | `architecture`（`x86_64` → `amd64`、`aarch64` → `arm64`）、`cpuCores` と `cpuProcessors` の大きい方 |
| `margo.org/resource/memory` | `customInfo.margoMemoryAvailableGiB`。なければ `memoryTotalKb` |
| `margo.org/resource/storage` | `customInfo.margoStorageAvailableGiB` |
| `margo.org/interfaces` | `netInterfaceDefault` があれば ethernet を 1 つ |
| `margo.org/peripherals` | 空の一覧（flightctl からは分かりません） |
| `x-margo-demo/services`（独自の特性） | `otelCollector`: flightctl のアプリ `margo-otel-collector` が `Running` なら `true` |
| Compose の配備方式 | 常に持ちます（エージェントが podman で入れます） |
| Helm の配備方式 | ラベル `margo.org/k8s=true` のデバイスだけ持ちます |

ホストの情報（`hostname`、`kernel`、`distroName`、`distroVersion`、`netIpDefault`、`agentVersion` など）は、Profile の拡張 `x-margo-demo-extensions.host` に入れます。`agent` は `flightctl-agent (via Margo Gateway adapter)` です。

また flightctl モードには see-thru ゲートウェイの子がありません。そのため、アダプターはそのデバイスの子のターゲットを削除します。

### Deployment Status の対応

flightctl のアプリの状態は、Margo の状態とは種類も意味も違います。アダプターは、各コンポーネントについて、対応する flightctl のアプリ（`AppName(デプロイ ID, コンポーネント名)`）の状態を Margo の状態に置き換えます。

次の表は、その対応です。判定は上から順に行い、最初に当てはまった行を使います。

| 条件 | Margo の状態 | エラーコード |
|---|---|---|
| デプロイを削除中で、アプリがまだある（またはデバイスが更新中） | `removing` | |
| デプロイを削除中で、アプリがない | `removed` | |
| 配置制約を満たさないのに強制したデプロイを保留した | `failed` | `PLACEMENT_CONSTRAINTS_NOT_SATISFIED` |
| flightctl がデバイス仕様を受け付けなかった（子のターゲットを含む） | `failed` | `FLEET_MANAGER_REJECTED` |
| まだ flightctl に渡していない | `pending` | |
| アプリが `Preparing`、`Starting`、`Unknown` | `installing` | |
| アプリが `Running`、`Completed` | `installed` | |
| アプリが `Error`、`Stopped` など | `failed` | `CONTAINER_EXITED` |
| アプリがなく、デバイスの更新情報が失敗を示す | `failed` | `INSTALL_FAILED` |
| アプリがまだない（エージェントが報告していない） | `installing` | |

デプロイ全体の状態は、standalone モードと同じ規則（`margo.AggregateState`）で、コンポーネントの状態から集約します。failed のときは、最初のコンポーネントのエラーを全体のエラーにします。

### adoptedManifestVersion

`adoptedManifestVersion`（[仕様](https://docs.margo.org/specification/margo-management-interface/deployment-status/#adopted-manifest-version)）は、デバイスがどのバージョンの指示書一覧を受け入れたかを管理サーバーに伝える値です。アダプターは、そのデプロイのバージョンを flightctl に渡したときのクライアントの `manifestVersion` をこの値にします。

ふだんは、`SyncClient` がダイジェストの変わったときに記録した `SouthboundState.ManifestVersion` を報告します（あわせて `SouthboundState.Digest` も記録します。`store.go`）。

削除中だけは扱いが違います。削除は「指示書一覧から消えた」ことで伝わるので、現在の `manifestVersion` を報告します。

### デバイス所有者による flightctl エージェントの設定

Profile を作るには、CPU コア数やメモリー量が必要です。しかし flightctl エージェントの既定の `system-info` には、これらが入りません。そこで `deploy/50-edge-vms.sh` が、デバイス所有者の設定として 3 つのファイルを置きます。flightctl のソースは変えません。

- `/etc/flightctl/conf.d/50-margo-system-info.yaml` は、集める `system-info` の一覧です（`cpuCores`、`cpuProcessors`、`cpuModel`、`memoryTotalKb`、`biosVendor`、`productSerial` など）。
- `/usr/lib/flightctl/custom-info.d/margoStorageAvailableGiB` は、`/var` の空き容量を GiB で返すスクリプトです。
- `/usr/lib/flightctl/custom-info.d/margoMemoryAvailableGiB` は、`/proc/meminfo` の `MemAvailable` を GiB で返すスクリプトです。

これらは、新しく作る VM にも、登録済みの VM にも適用します。登録済みの VM では、ファイルがなければ置いてエージェントを再起動します。`deploy/uninstall.sh` はこれらを削除します。

一方で、flightctl に渡すデバイス仕様（`translate.go` の `platformSpec`）は、デバイス所有者のプラットフォームだけにしました。渡すのは、OTEL collector の compose アプリ `margo-otel-collector` と、その設定 `/etc/margo/otel-collector.yaml`、`/etc/containers/containers.conf.d/50-margo-otel.conf` です。Kubernetes デバイスには Helm アプリ `margo-otel-k8s` も渡します。

逆に、Margo クライアント、`/etc/margo/client.yaml`、身元証明書、登録トークン、トラストバンドルは渡しません。デバイスの上に Margo の資格情報を置かない、という方針がここに表れています。

### 管理 API の制限

flightctl モードで登録したデバイス（`ClientRecord.Adapted()`、つまり `FlightctlDevice` が空でないもの）には、Margo クライアントがいません。そのため、クライアント向けの操作はできないようにしています。

登録申請の承認（`ApproveEnrollment`）では、役割を常に `device` にし、SPIFFE ID と登録トークンを持たせません。flightctl のデバイスが変わったときは、古いターゲットを消します。

`POST /wfm/v1/clients/{id}/{action}` の `rotate-svid`、`acquisition`、`reenroll`、`sign-csr` は 409 を返します。`PUT /wfm/v1/clients/{id}/settings`（ポーリング、停止期間、配下の機器）も 409 です。

トラストアンカーのローテーションの進み具合（`identity.go`）では、これらのデバイスを数えません。数えると、バンドルを取りに来ないデバイスを永遠に待つことになるからです。また、引退（retire）したデバイスは flightctl に同期しません。動いているワークロードはそのまま残ります。

standalone モードに切り替えて同じデバイスを登録し直すと（`standalone.go`）、アダプターが作ったターゲットを消します。役割が変われば、設定も初期値に戻します。

## 実装の履歴

- 2026-12-11: flightctl アダプターを実装しました。flightctl モードで 3 台のデバイスの承認、Profile の導出、Hello World（Compose）と Line Monitor（MicroShift 上の Helm）のインストール、アップグレード、強制配置の失敗、削除（removed）、準拠テスト 43/43、デモのリセットを確かめました。そのあと standalone モードも確かめ直しました。

## 欠点

この方式には 3 つの欠点があります。

まず、see-thru ゲートウェイの子、Extended downtime の設定、Margo クライアントの身元証明書が使えません。仕様のこれらの部分は、standalone モードで見せます。

次に、状態の反映に遅れがあります。状態は 10 秒ごとの取得で作るので、エージェントが報告してから UI に出るまでに時間がかかります。

最後に、状態が粗くなります。flightctl の状態の種類は Margo より粗いので、`installing` と `failed` の理由は flightctl が出す情報の範囲でしかわかりません。

## 代替案

ほかに 2 つの案を検討し、どちらも採用しませんでした。

1 つは、flightctl で Margo クライアントを配り続ける案（以前の構成）です。Margo クライアントが Profile と状態を自分で報告できるのは利点です。しかし、デバイスに Margo のソフトウェアが必要になり、「既存のソフトウェアを Margo に準拠させる」例になりません。standalone モードとの違いも小さくなります。

もう 1 つは、flightctl のエージェントを改造して Margo の API を話させる案です。これは、flightctl のソースを変更しないという前提に反します。
