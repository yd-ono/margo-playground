**日本語** | [English](wfm-client.en.md)

# Margo 管理クライアント

この文書は、`src/internal/client` を改修する人のための設計資料です。このパッケージは、デバイスの上で動く Margo 管理クライアント（仕様でいう Workload Fleet Manager Client）を実装しています。読み終えると、クライアントが指示書をどう受け取り、どう疑い、どうワークロードに変えるのかを追えるようになります。

なお、クライアントを使うのは standalone モード（Margo 仕様を完全に再現するリファレンス構成）だけです。flightctl モードのデバイスにはクライアントを入れません。その役割は、ゲートウェイの flightctl アダプターが代わりに果たします（[gateway.md](gateway.md#flightctl-アダプター)）。

## 設計の目標

エッジデバイスは、ネットワークが切れることも、電源が落ちることもある場所で動きます。アプリを配る管理サーバー（Workload Fleet Manager）からの指示が、途中で書き換えられたり、古いものが届いたりするおそれもあります。そこでクライアントは、次の方針で作っています。

- 指示はデバイスから取りに行く。管理サーバーからは押し込まない。
- 受け取った指示は、検証が終わるまで信じない。ETag と本文のダイジェスト、`manifestVersion` の巻き戻し、YAML のダイジェストを確かめる。
- 通信が切れても、最後に受け入れた状態のまま動き続ける。
- 削除の合図は、指示書一覧から消えることだけにする。

最後の方針は少し意外に見えるかもしれません。しかし「削除せよ」という命令を別に設けると、その命令だけが届かなかったときに状態が食い違います。一覧にあるものを動かし、ないものを消す、という 1 つの規則にしておけば、どこで通信が途切れても次のポーリングで正しい状態に戻れます。

## 設定と起動

クライアントは `/etc/margo/client.yaml` を読みます。場所は `-config` で変えられます。ファイルの更新時刻が変わると、ループの中で読み直します。

設定ファイルは、standalone モードのブートストラップスクリプトが配ります。中身は、ゲートウェイの `gateway.ClientFileConfig`（`translate.go`）から作ります。次の表は、設定の項目の一覧です。

| 項目 | 内容 |
|---|---|
| `clientId`、`workloadTargetId`、`role` | クライアント ID、ワークロードターゲット ID、`device` または `gateway`。ゼロタッチ登録の共通イメージでは `clientId` が空です（[アイデンティティ](#アイデンティティ)） |
| `wfmUrl`、`discoveryUrl`、`trustDomain` | ワークロード管理 API（Workload Management API、`https://192.168.150.2:443`）、証明書発行サービス（Margo Identity Service）のディスカバリー文書、トラストドメイン |
| `initialTrust`、`trustBundle` | 証明書発行サービスを検証する初期信頼アンカー、静的に与えるトラストバンドル |
| `acquisitionMode`、`enrollmentUrl`、`enrollmentToken`、`csrPath`、`importChain` | 身元証明書の取得方法（[identity-and-trust.md](identity-and-trust.md)） |
| `idevidCert`、`idevidKey` | ゼロタッチ登録で使うメーカーの出荷時証明書（共通イメージのときだけ。`/etc/margo/idevid/`） |
| `settings` | ポーリング間隔、ポーリング時間帯、停止期間、see-thru ゲートウェイの子 |
| `flightctlManaged` | 以前の flightctl モード（flightctl がクライアントを配っていた構成）の名残です。ゲートウェイは常に `false` を書きます |
| `stateDir` | 永続状態の置き場所（`/var/lib/margo`） |

## 実行ループ

クライアントの処理は、すべて `Client.Run()`（`client.go`）の 1 本のループの中で進みます。`Run()` は設定が読めるまで 5 秒ごとに待ち、永続状態を読み込んでから無限ループに入ります。下の図は、ループの 1 周を描いたものです。

```mermaid
flowchart TD
    S(["起動"]) --> S1["設定を読む（読めるまで 5 秒ごと）<br/>永続状態を読む"]
    S1 --> S2["受け入れ済みのデプロイを適用し直す<br/>（Adopt / removeHost）"]
    S2 --> A["設定の再読み込みと applyExt"]
    A --> B{"停止期間中か<br/>（Extended Downtime）"}
    B -- "はい" --> B1["状態をローカルで集計して待機"] --> A
    B -- "いいえ" --> C["refreshBundle<br/>トラストバンドルの更新"]
    C -- "失敗かつアンカーなし" --> W10a["10 秒待機"] --> A
    C --> D["ensureIdentity<br/>身元証明書の取得と更新"]
    D -- "失敗かつ身元証明書なし" --> W10b["10 秒待機"] --> A
    D --> D1{"clientId が決まったか"}
    D1 -- "いいえ（ゼロタッチ登録の受け入れ待ち）" --> W10c["10 秒待機"] --> A
    D1 -- "はい" --> E{"notBefore より前か<br/>（Retry-After など）"}
    E -- "はい" --> E1["notBefore まで待機"] --> A
    E -- "いいえ" --> F["syncExt と applyPlatform<br/>（standalone のみ）"]
    F --> G["プロファイルの報告<br/>変化時または 5 分ごと"]
    G --> H{"ポーリング時間帯か"}
    H -- "はい" --> I["poll<br/>State Manifest の取得と調整"]
    H -- "いいえ" --> J
    I --> J["reportStatuses<br/>状態の報告"]
    J --> K["ポーリング間隔だけ待機"] --> A
    G -. "失敗" .-> HF["handleFailure"]
    I -. "失敗" .-> HF
```

図を上から読むと、クライアントが「話してよい状態か」を段階的に確かめていることがわかります。信頼の土台（トラストバンドル）、身元証明書（SPIFFE Verifiable Identity Document）、自分の ID、管理サーバーからの待ての指示を順に確かめ、すべてそろって初めて管理サーバーに話しかけます。

起動の直後には、再起動の前に受け入れていたデプロイを `Adopt` または `removeHost` でもう一度適用します。電源が落ちて戻ってきたときも、管理サーバーに問い合わせる前にインストール済みの状態を保つためです。

各処理の頻度は、それぞれ仕様に沿っています。トラストバンドルは `spiffe_refresh_hint` に従って更新し、上限は既定で 1 時間です（[Selecting and Refreshing the Bundle](https://docs.margo.org/specification/identity/trust-bundle-and-discovery/#selecting-and-refreshing-the-bundle)）。停止期間が明けたときは、ランダムにずらしながら早めに取り直します。

デバイスの特性（[Profiles](https://docs.margo.org/specification/margo-management-interface/profiles/#route-and-http-methods)）は、内容が変わったときと 5 分ごとに報告します。ただし、空きメモリと空きストレージの小さな変動だけでは、すぐには報告しません。5 分ごとの報告に回します。この判定は `profileChanged` が、これらの値を除いたハッシュ `ProfileSig` で行います。

指示書一覧（[State Manifest](https://docs.margo.org/specification/margo-management-interface/desired-state/#endpoints-state-manifest)）のポーリングは、設定のポーリング間隔ごとに、ポーリング時間帯の中だけで行います。停止期間（[Extended Workload Fleet Manager Client Downtime](https://docs.margo.org/specification/margo-management-interface/api-requirements-and-security/#extended-wfm-client-downtime)）のあいだは、管理サーバーと一切通信しません。

### 失敗時の扱い

ループのどこかで失敗すると、`handleFailure` が呼ばれます。ここは Margo の再試行の規則（[Retry Semantics](https://docs.margo.org/specification/margo-management-interface/api-requirements-and-security/#retry-semantics)）に従います。下の図は、エラーの種類ごとの分かれ道です。

```mermaid
flowchart TD
    A["エラー"] --> B{"停止期間中か"}
    B -- "はい" --> Z0["無視する"]
    B -- "いいえ" --> C{"Problem 応答か"}
    C -- "いいえ（通信エラー）" --> Z1["記録だけ。最後に適用した状態のまま動き続ける"]
    C -- "はい" --> D{"retryable が true か"}
    D -- "はい" --> E["Retry-After まで待つ<br/>exponential なら倍にする（最大 10 分）"]
    D -- "いいえ" --> F{"403 か"}
    F -- "いいえ" --> Z2["何もしない"]
    F -- "はい" --> G{"出荷時証明書を持ち<br/>not in the accepted-client policy か"}
    G -- "はい" --> H["decommission()<br/>ゼロタッチ登録からやり直す"]
    G -- "いいえ" --> I["受け入れ取り消しとみなし 60 秒待つ<br/>ワークロードは止めない"]
```

いちばん気をつけて作ったのは 403 の扱いです。管理サーバーに拒まれても、動いているワークロードは止めません。工場のラインで動いているアプリが、管理側の都合で突然止まっては困るからです。この振る舞いは、仕様の [Identity Failure and Deployed Workloads](https://docs.margo.org/specification/identity/wfm-identity-profile/#identity-failure-and-deployed-workloads) に沿っています。

例外は、ゼロタッチ登録したデバイスが管理サーバーから外された場合です。このとき `decommission()` が、デバイスを工場出荷に近い状態に戻します。デモのリセットで使う道です。

`decommission()` は、まずすべてのデプロイを `Remove` してアプリを片付け、記録を消します。次に、指示書一覧のバージョンを戻します（`manifestVersion` を 0 に、ETag を空に）。管理サーバーから受け取った client-config 拡張の文書（中の身元証明書のチェーンも含む）と、プロファイルのハッシュも消します。プロファイルは、次の登録のときに全部報告し直します。

最後に、身元証明書と取り込み用の証明書チェーン（`importChain`）を消し、`clientId` を空にします。すると次の周から、出荷時証明書でのゼロタッチ登録を繰り返すようになります。

## ポーリングと検証

`poll()` は指示書一覧を取得し、安全に受け取れると確かめられたときだけ調整（あるべき状態に近づける処理）に進みます。検証の規則は、仕様の [Client Validation Rules](https://docs.margo.org/specification/margo-management-interface/desired-state/#client-validation-rules) です。下の図は、1 回のポーリングでのやり取りです。

```mermaid
sequenceDiagram
    autonumber
    participant CL as 管理クライアント
    participant GW as 管理サーバー（ワークロード管理 API）
    participant RT as Runtime
    CL->>GW: GET /api/v1/deployments<br/>Accept・If-None-Match
    alt 変更なし
        GW-->>CL: 304
    else 変更あり
        GW-->>CL: 200 State Manifest + ETag
        CL->>CL: ETag = sha256(本文)？ manifestVersion が増えた？ ダイジェストの形式は？
        alt 変更が多い・初回
            CL->>GW: GET /api/v1/bundles/{digest}
        else 変更が少ない
            CL->>GW: GET /api/v1/deployments/{id}/{digest}（gzip）
        end
        CL->>CL: 各 YAML のダイジェストを検証
        CL->>RT: reconcile（Adopt / Remove）
        CL->>CL: manifestVersion と ETag を保存
    end
    RT-->>CL: Observe（コンテナ・Pod の状態）
    CL->>GW: POST /api/v1/deployments/{id}/status（変化したとき）
```

ほとんどのポーリングは、図の最初の分岐で 304 を受けて終わります。中身が変わったときだけ、検証と取得に進みます。その順序は次のとおりです。

1. 取得します。`Accept: application/vnd.margo.manifest.v1+json` を付け、保存済みの ETag を `If-None-Match` に入れます。304 が返ればここで終わりです。
2. ETag を確かめます。本文の sha256 と一致しなければ、`[SECURITY] manifest-etag-mismatch` を記録して拒否します。
3. バージョンを確かめます。`manifestVersion` が保存済みの値より大きくなければ、`manifest-rollback-rejected` を記録して拒否します。古い指示書を送りつけて状態を巻き戻す攻撃を防ぐためです。
4. ダイジェストの形式を確かめます。`sha256:` で始まらなければ拒否します。
5. YAML を取得します。受け入れ済みのデプロイがないときや、変更が全体の半分を超えるときはバンドルを、それ以外は個別の YAML を取ります。バンドルについては、参照されたデプロイだけをちょうど含むことと、各ファイルのダイジェストを確かめます。ここで失敗したら、前の状態を保ったまま中断します。
6. 調整します。`reconcile` を実行し、新しい `manifestVersion` と ETag を保存します。

## 調整（reconcile）

`reconcile` は、指示書一覧とローカルの記録（`DepState`）を突き合わせます。やることは、デプロイごとに 3 通りしかありません。

新しいデプロイが現れたか、ダイジェストが変わったときは、YAML を `ApplicationDeployment` として読みます。`DepState` を更新し、`Runtime.Adopt` を呼びます。バージョンが変わった場合は、新しいバージョンにないコンポーネントを `retireComponents` で外します。

一覧から消えたデプロイには、`Removing` を立てて `Runtime.Remove` を呼びます。削除の合図は、一覧にないことだけです。変わらないデプロイには、何もしません。

`DepState.AdoptedVersion` には、そのデプロイを受け入れたときの `manifestVersion` を入れます。状態報告の `adoptedManifestVersion`（[仕様](https://docs.margo.org/specification/margo-management-interface/deployment-status/#adopted-manifest-version)）は、この値を使います。管理サーバーはこれを見て、デバイスがどのバージョンの指示まで追いついたかを知ります。

## Runtime: Adopt、Observe、Remove

`reconcile` が「何をするか」を決めるのに対し、「どうやるか」を受け持つのが `Runtime`（`runtime.go`、`standalone.go`）です。ワークロードの適用、観測、削除の 3 つの操作を持ちます。コンテナの観測には、ホストの podman API ソケット（`/run/podman/podman.sock`）を使います。

`Adopt` は、まず自分宛てのデプロイかを見ます。自分宛てなら `hostCharacteristics()` で配置制約を評価し、満たさなければ `PLACEMENT_CONSTRAINTS_NOT_SATISFIED` を記録して終わります。満たせば `applyHost` を別のゴルーチンで実行します。子ターゲット宛て（`workloadTargetId` に `/` を含む）なら、[see-thru ゲートウェイ](#see-thru-ゲートウェイ)の処理に進みます。

`Remove` は `removeHost` で削除します。子ターゲット宛てのデプロイは、子のプロジェクトを `podman-compose down` します。

`Observe` は、1 つのデプロイの `DeploymentStatusManifest` を作ります。Compose のコンポーネントは、Compose プロジェクトのラベルでコンテナを探し、`componentState` で状態を決めます。プロジェクト名には `AppName()` をそのまま使います。

Compose で起きる主なエラーは 3 つです。コンテナが終了したら `CONTAINER_EXITED`、ヘルスチェックが異常なら `UNHEALTHY`、`timeout`（既定 10 分）を過ぎても動かなければ `TIMEOUT` です。Helm のコンポーネントは、`kubectl` で名前空間 `margo-<id 先頭 8 文字>` の Pod を調べます（`helmState`）。デプロイ全体の状態は、`margo.AggregateState` で、最も深刻なコンポーネントの状態にします。

### 以前の flightctl モードの名残

コードには、`flightctlManaged` が真のときの分岐が残っています。flightctl がクライアントを配っていた昔の構成のためのものです。今のゲートウェイは常に `false` を書くので、この分岐は通りません。

具体的には、`Adopt` では `applyHost` が何もしません。`Observe` は flightctl エージェントと同じ命名（`flightctlProject`）で観測し、`Remove` はエージェントに任せます。コードを読んでいてこれらの分岐に出会ったら、今は使われていないと考えてください。

## standalone モードのインストール

standalone モードでは、クライアントがワークロードを自分でインストールします。その実装は `standalone.go` にあります。

### applyHost

`applyHost` は、コンポーネントを宣言の順に 1 つずつ適用します。同じデプロイを同時に二重に実行しないように、`busy` で排他します。

Compose（`margo.org/deployment/compose`）のコンポーネントは、まず `fetchCompose` でレジストリから Compose archive を取得します。`artifactType` とレイヤーの形式を確かめ、`gateway.ValidateComposeArchive` で検証します（[Compose Archive Structure](https://github.com/margo/deployment-specification-compose/blob/pre-draft/specification/applications/application-registry.md#compose-archive-structure)）。

検証が通ったら、`/var/lib/margo/workloads/<id>/<comp>/` に展開します。`MARGO_DEPLOYMENT_ID`、`MARGO_COMPONENT`、`MARGO_APPLICATION_ID` とパラメーターを `.env` に書き、`podman-compose -p <プロジェクト> up -d` を実行します。新しいバージョンでは `--force-recreate` を付けます。`wait` が有効なら、動き出すか失敗するまで待ってから次のコンポーネントに進みます（[wait の意味](https://github.com/margo/deployment-specification-compose/blob/pre-draft/specification/applications/application-description.md#application-description-property-handling)）。

Helm（`margo.org/deployment/helm`）のコンポーネントは、`KUBECONFIG` がなければ失敗にします。パラメーターをドット区切りのパスで `values.json` にまとめ、次のコマンドを実行します。

```bash
helm upgrade --install <AppName> oci://<chart> --version <revision> -n margo-<id 先頭 8 文字> --create-namespace
```

`wait` が有効なら `--wait --timeout` を付けます。レジストリの CA には `initialTrust` を使います。

どちらの方式でも、失敗したら `INSTALL_FAILED` を記録し、後続のコンポーネントは適用しません。

### removeHost

`removeHost` は、`applyHost` とは逆の順にコンポーネントを削除します。

Compose では `podman-compose down` を実行したあと、プロジェクトのラベルで残ったコンテナも削除します。Helm では `helm uninstall` のあと、名前空間を削除します。最後に `/var/lib/margo/workloads/<id>` を消します。

### デバイス設定とプラットフォーム

管理サーバーが管理するデバイス設定は、ベンダー拡張で届きます。`syncExt` が `GET /api/v1/x-margo-demo-extensions/client-config` を ETag 付きで取得し、永続状態に保存します。

受け取った設定を効かせるのは `applyExt` です。ポーリング、停止期間、子ターゲット、取得方法、役割 `role`、`renewAfter`、手動で署名した証明書チェーンを、配布された `client.yaml` の上に重ねます。

`applyPlatform` は、デバイス所有者の観測基盤を整えます。collector の設定が変わったら `/var/lib/margo/otel/otel-collector.yaml` を書き換え、`margo-otel-collector` を再起動します。Kubernetes のデバイスでは、`margo-otel-k8s` chart を `helm upgrade --install` で入れ直します。

## see-thru ゲートウェイ

工場には、自分では管理クライアントを動かせない機器もあります。そうした機器を代わりに管理するのが see-thru ゲートウェイです（[See-thru gateways](https://docs.margo.org/specification/margo-management-interface/profiles/#see-thru-gateways)）。`role: gateway` のクライアントは、設定の `children` を子のワークロードターゲットとして報告し、子宛てのデプロイを代わりに適用します。下の図は、このデモの `gw-01` の例です。

```mermaid
flowchart LR
    wfm["管理サーバー"] -- "子宛てのデプロイ<br/>workloadTargetId = gw-01/child-a" --> gw["gw-01<br/>管理クライアント（role: gateway）"]
    gw -- "代わりに適用" --> ca["child-a"]
    gw -- "代わりに適用" --> cb["child-b"]
    gw -- "Profile：自分、gw-01/child-a、gw-01/child-b" --> wfm
```

管理サーバーから見ると、子は `gw-01/child-a` のような名前のターゲットとして見えます。プロファイルは、まずゲートウェイ自身、続いて `<gateway>/<child>` の順に報告します。子の ID を URL に書くときは、`margo.TargetRouteParam` で `/` を `%2F` にします（[Route Parameters](https://docs.margo.org/specification/margo-management-interface/profiles/#route-parameters)）。状態報告の `workloadTargetId` には、子の ID をそのまま（`gw-01/child-a`）入れます。ゲートウェイ自身のプロファイルは、`gatewayHostsWorkloads` が偽なら空の特性になります。

子宛ての `workloadTargetId` が `<gateway>/*` のときは、自律配置です。配置制約を満たし、到達できる最初の子をゲートウェイが選びます。該当する子がなければ `NO_ELIGIBLE_CHILD` です。子に配れるのは Compose だけで、それ以外の方式は `UNSUPPORTED_TECHNOLOGY` になります。子のワークロードは `/var/lib/margo/children/<child>/<id>/<comp>/` に展開し、プロジェクト名を `child-<child>-<id>-<comp>` にします。

ゲートウェイが自分で生成するエラーには、仕様で予約された番号を使います（`pkg/margo/types.go`）。

- `101`（`ErrCodeUnknownChild`）は、知らない子 ID が来たとき、親が自分でないとき、ゲートウェイでないクライアントに子宛てが届いたときに使います。
- `102`（`ErrCodeChildUnreachable`）は、子が到達不能（`reachable: false`）のときに使います。
- `103`（`ErrCodeAutonomousNotSupported`）は、自律配置に対応しないときの番号です。定数は定義していますが、このクライアントは自律配置に対応しているので使いません。

これらのエラーの `source` は、ゲートウェイの `workloadTargetId` です。一方、コンポーネントのエラーの `source` はコンポーネント名です。

## アイデンティティ

クライアントがワークロード管理 API と話すには、身元証明書が要ります。`identity.go` は、その取得方法（[Acquisition Modes](https://docs.margo.org/specification/identity/credential-provisioning/#acquisition-modes)）を実装しています。全体の設計は [identity-and-trust.md](identity-and-trust.md) を参照してください。

既定の取得方法は enrolled です。デバイスの上で ECDSA P-256 の鍵を作り、PKCS#10 形式の証明書の発行申請（Certificate Signing Request）を証明書発行サービスの `/enroll/v1/svid` に送ります。初回は使い捨ての登録トークンで、更新のときは現在の身元証明書で認証します。更新では新しい鍵を `svid.key.next` に作り、チェーンを受け取ってから置き換えます。途中で失敗しても、古い鍵と身元証明書が残るようにするためです。

もう 1 つの installed は、運用者が作った鍵と身元証明書を、配布経路で `svidKey` と `svidCert` に置く方法です。クライアントは何もしません。コードは残っていますが、デバイスでは使えません。standalone モードでは鍵を安全に届ける経路がないので、ゲートウェイが切り替えを 409 で断ります。

3 つ目は、standalone モードの独自拡張であるゼロタッチ登録です（[zero-touch-and-fleet.md](zero-touch-and-fleet.md#ゼロタッチ登録)）。初回で登録トークンがなく、`idevidCert` があるときに使います。メーカーの出荷時証明書（Initial Device Identifier。メーカーが工場で入れる証明書）を TLS のクライアント証明書として提示し、トークンなしで発行申請を送ります。

ゼロタッチ登録の流れでは、いくつかの関数が協力します。`initialTrustClient` は、有効な身元証明書がなければ出荷時証明書を提示します。`clientId` が空なら、`adoptIdentity` が受け取った身元証明書の SPIFFE ID から `clientId` と `workloadTargetId` を決めます。これは設定を読み込むときにも行います。

登録が終わるまで、`Run` は 10 秒ごとに登録をやり直し、ワークロード管理 API には進みません。役割は、拡張 `client-config` の `role` で上書きします（`applyExt`）。2 回目からの更新は、通常の enrolled と同じく身元証明書で行います。

身元証明書の更新のきっかけは 4 つです。身元証明書がないとき（初回）、期限が切れたとき（長い停止のあと）、有効期間の半分を過ぎたとき（通常の更新）、そして運用者が `renewAfter` で求めたときです。最後のものは、UI の `rotate-svid` や、ローテーションの切り替えで使います。

受け取ったチェーンは、すぐには取り込みません。自分の鍵を証明していること、トラストドメインの管理クライアントの SPIFFE ID であること、トラストバンドルまで検証できることを確かめてから取り込みます。

## プロファイル

`profile.go` は、デバイスの特性を集めて `PUT /api/v1/profile/{workloadTargetId}` で報告します。集めるのは、対応するデプロイ技術（Compose、Helm）のキーと、その 2 つの仕様が求める CPU、メモリ、ストレージ、周辺機器、ネットワークインターフェースです。周辺機器は、無くても空の一覧で報告します。銘板（`x-margo-demo/nameplate`）と collector の有無（`x-margo-demo/services`）は、この Playground 独自の特性です。消えた子のプロファイルは `DELETE` します。

デバイス自身のプロファイルには、ベンダー拡張 `x-margo-demo-extensions.host` として、OS、カーネル、ホスト名、アドレス、モードを入れます（`hostExtension`）。これは UI の表示と SSH ターミナルの接続先に使うもので、配置の判定には使いません。

## メトリクス

`metrics.go` の `metricsLoop` は、クライアント自身のメトリクスを 30 秒ごとに送ります。送り先は `otlpEndpoint`（`http://127.0.0.1:4318`）の `/v1/metrics` で、形式は OTLP/HTTP（JSON）です（[管理クライアントの観測性の要件](https://docs.margo.org/specification/observability/collecting-workload-observability-data/#workload-fleet-management-client-observability-requirements)）。

次の表は、送るメトリクスの一覧です。名前が `_total` で終わるものは単調に増える合計で、それ以外はゲージです。

| 名前 | 種類 | 内容 |
|---|---|---|
| `margo.wfm_client.polls_total` | 合計 | ポーリング回数 |
| `margo.wfm_client.errors_total` | 合計 | エラー回数 |
| `margo.wfm_client.enrollments_total` | 合計 | 登録・更新に成功した回数 |
| `margo.wfm_client.enrollment_failures_total` | 合計 | 登録・更新の失敗回数 |
| `margo.wfm_client.manifest_version` | ゲージ | 受け入れた `manifestVersion` |
| `margo.wfm_client.deployments_<状態>` | ゲージ | 状態ごとのデプロイ数 |
| `margo.wfm_client.svid_expiry_seconds` | ゲージ | 身元証明書の残り時間 |
| `margo.wfm_client.trust_bundle_sequence`、`trust_bundle_anchors`、`trust_bundle_age_seconds`、`trust_bundle_stale` | ゲージ | トラストバンドルの連番、アンカー数、経過時間、古いかどうか |
| `margo.wfm_client.downtime` | ゲージ | 停止期間中なら 1 |

## 永続状態

`Persisted` は、`<stateDir>/client-state.json`（`/var/lib/margo/client-state.json`）に保存します。一時ファイルに書いてから置き換えるので、書き込みの途中で電源が落ちても壊れません。再起動しても `manifestVersion` と ETag が残るので、古い指示書一覧への巻き戻しを拒否できます。

保存するのは次のものです。最後に受け入れた指示書一覧の `manifestVersion` と `etag`。`DepState` の一覧である `deployments`（ID、ダイジェスト、受け入れたバージョン、文書、削除中、子の割り当て、エラー）。受け入れたトラストバンドルの `spiffe_sequence` を入れる `bundleSequence`。

さらに、報告済みプロファイルのハッシュ `profileHash` と、空きメモリと空きストレージを除いたハッシュ `profileSig` も残します。`client-config` の文書とその ETag は `ext` と `extEtag` に、適用済みのクラスタ内 collector chart のバージョンは `otelK8sRevision` に入ります。

## 改修するときの勘所

最後に、このパッケージに手を入れるときに気をつけたい点をまとめます。

検証の順序は崩さないでください。ETag、バージョン、ダイジェストの検証は、どれも調整の前に終わっていなければなりません。検証より先に `Runtime` を呼ぶと、偽の指示書でもワークロードが動いてしまいます。

削除を表す新しい合図を足したくなったら、一度立ち止まってください。このクライアントは「一覧にないものを消す」という 1 つの規則で動いています。別の削除の道を作ると、その合図が届かなかったときに 管理サーバーとデバイスの状態がずれます。

失敗時に、動いているワークロードを止める処理を足さないでください。403 でも通信エラーでも、最後に受け入れた状態のまま動き続けることが仕様の求めです。例外は、ゼロタッチ登録したデバイスの `decommission()` だけです。

永続状態にフィールドを足すときは、`decommission()` で何を消すべきかも考えてください。消し忘れると、ゼロタッチ登録をやり直したデバイスに前の持ち主の情報が残ります。

`flightctlManaged` の分岐は、今は通らない古い経路です。新しい機能をこの分岐に合わせて作る必要はありません。
