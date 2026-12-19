**日本語** | [English](zero-touch-and-fleet.en.md)

# ゼロタッチ登録とフリート管理

この文書は、[margo.org のユーザーストーリー](https://margo.org/about/#interoperability)を体験するために加えた 3 つの仕組みの内部設計を説明します。対象は、ゼロタッチ登録（`ztp.go`）、フリート管理（`fleet.go`）、デバイスシミュレーター（`simulator.go`、`cmd/margo-device-sim`）です。これらのコードを読む、または直す開発者に向けて書いています。

使い方は [ゼロタッチ登録でデバイスを加える](../../user/using/zero-touch-onboarding.md) と [フリートを管理する](../../user/using/managing-fleets.md) を、設計の経緯は[設計提案 003](../enhancements/mep-003-user-stories-ztp-fleet.md)を参照してください。

## 全体の位置付け

3 つの仕組みには、共通の約束があります。どれも Margo のワークロード管理 API（Workload Management API）と証明書発行サービス（Margo Identity Service）の振る舞いを変えません。デバイスから見えるのは、これまでどおりの身元証明書（SPIFFE Verifiable Identity Document。デバイスの身分証明書）、指示書一覧（State Manifest）、指示書（ApplicationDeployment）だけです。

それぞれの立場は少しずつ違います。ゼロタッチ登録は、Margo の認証・認可フレームワーク（Margo Identity and Authorization Framework）のブートストラップ層（[Identity Layers](https://docs.margo.org/specification/identity/credential-provisioning/#identity-layers-informative)）に足した独自拡張で、standalone だけで動きます。実装は `src/internal/gateway/ztp.go`、`identity.go` の `EnrollCSR`、`src/pkg/factory`、`src/internal/client` に分かれています。

フリート管理（`src/internal/gateway/fleet.go`）は、仕様のインタフェースの上に載せた管理サーバー（Workload Fleet Manager）の機能です。ポリシーは両方のモードで動き、拠点の設定は standalone だけで使えます。デバイスシミュレーター（`src/cmd/margo-device-sim`、`src/internal/gateway/simulator.go`）は、本物の証明書発行サービスとワークロード管理 API を使う模擬デバイスで、デモの道具という位置付けです。これも standalone だけで動きます。

次の図は、3 つの仕組みが仕様のインタフェースのどこにつながるかを描いたものです。

```mermaid
flowchart LR
    subgraph ext["仕様の外（このデモの追加）"]
        ztp["ゼロタッチ登録<br/>出荷時証明書で初回認証"]
        fleet["フリート管理<br/>ポリシー → デプロイ"]
        sim["デバイスシミュレーター"]
    end
    subgraph spec["Margo 仕様のインタフェース（変えない）"]
        enroll["証明書発行サービス<br/>/enroll/v1/svid"]
        dep["ApplicationDeployment<br/>State Manifest"]
        wm["ワークロード管理 API"]
    end
    ztp --> enroll
    fleet --> dep
    sim --> enroll
    sim --> wm
    dep --> wm
```

矢印はすべて、右側の仕様のインタフェースに入っていきます。追加した仕組みは仕様の外側から既存の入り口を使うだけで、入り口そのものには手を入れていません。

## ゼロタッチ登録

工場から届いたデバイスを 1 台ずつ設定して回るのは、台数が増えると現実的ではありません。ゼロタッチ登録は、この手間をなくすための仕組みです。

デバイスが持っているのは、メーカーが工場で入れた出荷時証明書（Initial Device Identifier。デバイス固有の証明書）と、全台共通のイメージだけです。それでも電源を入れると、自分で管理サーバーに登録します。仕様の enrolled 方式での証明書の発行申請（Certificate Signing Request）の往復（[発行申請による発行](https://docs.margo.org/specification/identity/credential-provisioning/#issuance-by-csr)）はそのままです。替えたのは初回の認証だけで、登録トークンの代わりに出荷時証明書を見せます。

### 登録の流れ

次の図は、メーカーが出荷時証明書を書き込んでから、デバイスがワークロード管理 API に接続するまでの流れです。

```mermaid
sequenceDiagram
    autonumber
    participant MF as メーカー（70-ztp-device.sh / factory）
    participant OP as 運用者（UI）
    participant GW as 管理サーバー（証明書発行サービス・ztp.go）
    participant DV as デバイスの管理クライアント

    MF->>DV: 出荷時証明書（シリアル番号入り）と共通イメージを書き込む
    OP->>GW: POST /wfm/v1/ztp/manufacturers（メーカー CA を信頼）
    DV->>GW: POST /enroll/v1/svid（出荷時証明書を提示、トークンなし）
    GW-->>DV: 403 device-not-claimed（予約なし）
    GW->>GW: 受け入れ待ち（attempt）として記録
    Note over DV: clientId が空のあいだ 10 秒ごとにやり直す
    OP->>GW: POST /wfm/v1/ztp/claims（シリアル番号・名前・役割・ラベル）
    DV->>GW: POST /enroll/v1/svid（出荷時証明書を提示）
    GW->>GW: ClientRecord を作成し State Manifest を作り直す
    GW-->>DV: 201 身元証明書（how=zero-touch）
    DV->>DV: SPIFFE ID から clientId・workloadTargetId を決める（adoptIdentity）
    DV->>GW: ワークロード管理 API（身元証明書で相互 TLS）client-config で役割を知る
```

図で大事なのは、デバイスが自分の名前も役割も知らないまま登録を始めることです。名前は身元証明書の SPIFFE ID から、役割は管理サーバーの `client-config` から後で知ります。そのため、全台に同じイメージを書き込めます。

また、運用者が予約する前にデバイスが来ても構いません。最初の試行は 403 で断られますが、「受け入れ待ち」として記録されます。運用者が予約すれば、デバイスの次の再試行で登録が通ります。

### 状態

この流れを支えるため、`State`（`store.go`）に 3 つの表を加えています。どれも `state.json` に保存します。次の表は、それぞれのキーと中身です。

| フィールド | 型 | キー | 内容 |
|---|---|---|---|
| `manufacturers` | `Manufacturer` | CA 証明書の SHA-256 指紋の先頭 16 桁（`fingerprint16`） | 信頼するメーカーの CA（PEM）、`autoClaim`、`clientPrefix`、`defaultLabels` |
| `claims` | `DeviceClaim` | `<メーカー ID>\|<シリアル番号>`（`claimKey`） | 受け入れ予約。名前、役割、ラベル、`source`（`operator` / `auto`）、`status`（`claimed` / `onboarded`） |
| `attempts` | `OnboardAttempt` | 同上 | 予約のないデバイスの試行（最初と最後の時刻、回数、送信元） |

登録したクライアントの `ClientRecord.ZTP`（`ZTPIdentity`）には、メーカー、シリアル番号、登録時刻を残します。

1 台のデバイス（メーカー ID とシリアル番号の組）の記録は、次のように移り変わります。

```mermaid
stateDiagram-v2
    [*] --> 受け入れ待ち: 予約なしで申請（403）
    [*] --> 予約済み: 運用者が予約
    受け入れ待ち --> 予約済み: 受け入れ
    予約済み --> 登録済み: 出荷時証明書で登録
    登録済み --> 登録済み: 再登録
    予約済み --> [*]: 予約を削除
    受け入れ待ち --> [*]: 予約を削除
    登録済み --> [*]: デモのリセット
```

矢印の詳しい意味は次のとおりです。

- 予約なしで申請: 予約のない出荷時証明書での申請は 403 になり、試行（attempt）として記録されます。
- 運用者が予約: 予約は `claimed` になり、`source` は `operator` です。
- 受け入れ: 運用者が受け入れるか、`autoClaim` のメーカーなら自動で受け入れます（`source=auto`）。
- 出荷時証明書で登録: 予約は `onboarded` になり、試行の記録は消えます。
- 再登録: 身元証明書を失ったデバイスは、同じクライアントに再発行を受けます。
- 予約を削除: 受け入れ待ちのときは、試行の記録も消えます。
- デモのリセット: クライアント、予約、試行の記録を消します。

入り口は 2 つあります。運用者が先に予約する場合と、デバイスが先に来て受け入れ待ちになる場合です。autoClaim のメーカーでは、予約がなくても最初の試行でその場で予約を作ります。そのため、受け入れ待ちを経ずに登録まで進みます。

### 証明書発行サービスでの判定

ゼロタッチ登録の要求は、初回の登録や身元証明書の更新と同じ `POST /enroll/v1/svid` に届きます。`EnrollCSR`（`identity.go`）は、何で認証してきたかで要求を見分けます（全体の判定図は [identity-and-trust.md](identity-and-trust.md#登録の流れenrolled)）。

判定の順序は次のとおりです。

1. TLS のクライアント証明書があり、URI SAN がなく、登録トークンもなければ、ゼロタッチ登録（`ztpOnboardLocked`）です。
2. URI SAN のある証明書なら、身元証明書による更新（`renewal`）です。
3. 登録トークンがあれば、通常の enrolled の初回です。
4. どれでもなければ `401` を返します。

証明書発行サービスの TLS は、クライアント証明書を任意で受け取る設定（`RequestClientCert`）です。つまり TLS の段階では証明書を検証していません。そのため、出荷時証明書の検証は TLS ではなく `verifyIDevIDLocked` で行います。

ゼロタッチ登録と判断したあとの流れを描くと、次のようになります。

```mermaid
flowchart TD
    A["POST /enroll/v1/svid<br/>出荷時証明書 + 発行申請、トークンなし"] --> B{"信頼するメーカーの CA に<br/>つながり clientAuth があるか"}
    B -- "いいえ" --> X1["401 not-authenticated"]
    B -- "はい" --> C{"serialNumber があるか"}
    C -- "いいえ" --> X1
    C -- "はい" --> D{"standalone か"}
    D -- "いいえ" --> X2["409 not-supported"]
    D -- "はい" --> E{"予約があるか"}
    E -- "いいえ" --> F{"autoClaim か"}
    F -- "はい" --> G["予約を作る<br/>source=auto"]
    F -- "いいえ" --> X3["試行を記録して<br/>403 device-not-claimed"]
    E -- "はい" --> H
    G --> H{"名前を別のデバイスが<br/>使っていないか"}
    H -- "使っている" --> X4["409 client-id-conflict"]
    H -- "空き" --> I["ClientRecord を作成・更新<br/>SPIFFE ID、enrolled、ラベル、ゼロタッチ登録の記録"]
    I --> J["State Manifest を作り直し<br/>身元証明書を発行（how=zero-touch）"]
```

予約が見つかると、`ztpOnboardLocked` がクライアントを作ります。SPIFFE ID は `spiffe://<TD>/margo/wfm/<WFM_ID>/client/<名前>` です。状態は `status=active`、役割は予約の役割、取得方式は `enrolled` にします。

ラベルには、予約のラベルに `margo.org/client-id`、`margo.org/role`、`margo.org/onboarding=zero-touch` を加えます。予約のラベルは初期値として扱い（`registrationLabels`）、記録に利用者のラベルがすでにあるとき（モードの切り替えで登録し直したときなど）は、利用者のラベルを残して予約のラベルを使いません。flightctl モードの自動承認でも同じです。新しく作るときは、設定に役割の既定値（`defaultSettings`）を入れます。

同じデバイスがもう一度出荷時証明書で来たとき（身元証明書を失った場合など）は、同じクライアントに身元証明書を発行し直します。名前の衝突と判定するのは、既存のクライアントが SPIFFE ID を持ち、しかも `ZTP` のメーカーとシリアル番号が違う場合です。

### クライアント側

デバイスの管理クライアント（`src/internal/client`）にも手を入れています。名前のないまま起動し、登録できてから名前を知る、という流れに対応するためです。

まず設定です。`Config.IDevIDCert` / `IDevIDKey` は、`client.yaml` の `idevidCert`、`idevidKey` に当たります。

証明書発行サービスへの接続（`initialTrustClient`）では、有効な身元証明書がなければ出荷時証明書をクライアント証明書として提示します。`enroll`（`identity.go`）は、初回で登録トークンがなく出荷時証明書があれば、トークンなしで発行申請を送ります。

登録できたら、`adoptIdentity` が名前を決めます。`clientId` が空なら、身元証明書の SPIFFE ID から `clientId` と `workloadTargetId` を決めます。これは設定の読み込み時と登録の直後に動きます。一方で `Run` は、`clientId` が空のあいだ（まだ登録していない間）は 10 秒ごとに登録をやり直し、ワークロード管理 API には進みません。

役割は `applyExt` で知ります。拡張 `client-config` の `role` で役割を上書きするので、ゼロタッチ登録のデバイスは役割を管理サーバーから知ることになります。

最後に、管理サーバーから外されたとき（403 `not in the accepted-client policy`）は、`decommission` がゼロタッチ登録の前の状態に戻します（[wfm-client.md](wfm-client.md#失敗時の扱い)）。

### 共通イメージ

全台に同じイメージを書き込むには、デバイスごとに違う情報をイメージから追い出す必要があります。`GET /wfm/v1/ztp/image`（`apiZTPImage`）は、`bootstrapScript`（`standalone.go`）を登録トークンなしで呼び、全台共通のスクリプトを返します。

このスクリプトでは、`ClientFileConfig` の `clientId` は空です。`idevidCert` と `idevidKey` は `/etc/margo/idevid/` を指します。出荷時証明書の本体はスクリプトに含めません。それを置くのはメーカー（`deploy/70-ztp-device.sh` の初回起動スクリプト）の役目です。

### メーカー役（src/pkg/factory）

デモには本物のメーカーがいないので、`src/pkg/factory` がメーカーの役を演じます。`factory.Init` は、メーカー CA（ECDSA P-256、25 年、`MaxPathLen 0`）を読み込むか、なければ作ります。`CA.IDevID` は、その CA で出荷時証明書（20 年、`clientAuth`、サブジェクトの `serialNumber`）を発行します。

これを使うのは、`margo-gateway factory init|idevid` とデバイスシミュレーターです。

## フリート管理

デバイスが数百台になると、1 台ずつデプロイを作るのは手間がかかります。フリート管理は、ラベルで選んだデバイスにポリシーでアプリを配る管理サーバーの機能です。

ポリシーは、管理サーバーの中でふつうの指示書（ApplicationDeployment）に展開します。そのため、デバイスから見た仕様は何も変わりません。デバイスにとっては、誰かが手でデプロイを作ったのと区別がつきません。

### 状態と型

ポリシーは `State.Policies`（`FleetPolicy`）に保存します。ポリシーが作ったデプロイには `DeploymentRecord.PolicyID` を付けて、どのポリシーから生まれたかがわかるようにします。主な型とフィールドは次のとおりです。

| 型 | 主なフィールド |
|---|---|
| `FleetPolicy` | `id`、`name`、`description`、`selector`、`repository`、`version`、`profileId`、`values`、`batchSize`、`paused`、`status` |
| `PolicyStatus` | `matched`、`deployed`、`upToDate`、`installed`、`failed`、`inProgress`、`ineligible[]`、`message`、`devices[]` |
| `DeploymentPattern` | `kind: x-margo-demo-deployment-pattern` と、ポリシーから ID・状態・一時停止を除いたもの |

### 調整ループ

ポリシーは「こうあってほしい」という宣言なので、誰かが現実をそれに近づけ続ける必要があります。その役が調整（あるべき状態に近づける処理）のループです。

`Run()` が `fleetLoop` を起動し、8 秒ごとに `reconcilePolicies` を実行します。ポリシーの作成・変更・再開のときは、待たずにその場で `reconcilePolicy` も呼びます。次の図は、1 つのポリシーについて、デバイスごとに何をするかを決める流れです。

```mermaid
flowchart TD
    A["対象のデバイス<br/>fleetDevicesLocked"] --> B{"selector に合うか"}
    B -- "合う" --> C{"ポリシーのデプロイがあるか"}
    C -- "ない" --> D["create"]
    C -- "ある" --> E{"バージョンと設定値が同じか"}
    E -- "違う" --> F["update"]
    E -- "同じ" --> G["状態を数える<br/>installed / failed / inProgress"]
    B -- "合わない" --> H{"ポリシーのデプロイがあるか"}
    H -- "ある" --> I["delete（一時停止中でも行う）"]
    D & F --> J{"一時停止中ではなく<br/>予算が残っているか"}
    J -- "実行" --> K["CreateDeployment / UpdateDeployment"]
    J -- "待つ" --> L["message: waiting for the current wave"]
    K -- "失敗（配置条件・ポート）" --> M["ineligible に理由を残す<br/>予算は使わない"]
```

create と update は予算と一時停止に縛られますが、delete は縛られません。ラベルが外れたデバイスからは、一時停止中でもすぐにアプリを外します。

図の判断にはいくつか細かい規則があります。対象のデバイス（`fleetDevicesLocked`）は、`status=active` で、役割が `virtual` でなく、`conformance-` と `ui-` で始まらないクライアントのうち、いまのモードで登録されているものです。flightctl モードでは flightctl のデバイスを持つクライアント（`Adapted()`）だけ、standalone モードではそれ以外だけを数えます。前のモードでだけ登録したデバイス（`registeredInOtherMode`）は、記録を残したまま対象から外れ、デプロイの作成（`CreateDeployment`）も `409` で断ります。

「同じ」の判定（`valuesSubset`）では、ポリシーの `values` のすべてのキーがデプロイの値と一致するかを見ます。デプロイ側にだけある値は問いません。また `installed` と数えるのは、デプロイの現在のバージョンの状態報告（`statusIsCurrent`、`adoptedManifestVersion > 0`）が `installed` のときだけです。古いバージョンの報告で完了と誤解しないためです。

ポリシーを削除したときに残ったデプロイは、`removeOrphans` が削除します。

### 段階的な展開

新しいバージョンをいきなり全台に配ると、不具合があったときに全台が一度に止まります。そこで `batchSize` を指定すると、組（wave）ごとに展開し、前の組が `installed` になってから次の組に進みます。

1 回に動かせる台数の予算は `batchSize - inProgress` です。`batchSize` が 0 なら制限しません。次の図は、予算を見ながら組ごとに進む様子です。

```mermaid
flowchart TD
    S(["ポリシーの作成・バージョン変更"]) --> A["予算 = batchSize − inProgress"]
    A --> B{"予算 > 0 か"}
    B -- "いいえ" --> W["今の組の完了を待つ<br/>（8 秒ごとに再評価）"] --> A
    B -- "はい" --> C["予算の台数だけ create / update"]
    C --> D{"failed があるか"}
    D -- "はい" --> P["ポリシーを paused にする<br/>（運用者が resume するまで止める）"]
    D -- "いいえ" --> E{"未展開のデバイスが残っているか"}
    E -- "はい" --> W
    E -- "いいえ" --> Z(["全台 upToDate"])
```

失敗したときに自動で止まるのが、この仕組みの要です。`batchSize > 0` で `failed` があり、まだ create / update が残っていれば、ポリシーを `paused` にしてイベントを残します。被害を最初の組だけにとどめ、続けるかどうかは運用者が決めます。

デプロイの作成・更新・削除は、UI の手動デプロイと同じ `CreateDeployment`、`UpdateDeployment`、`DeleteDeployment`（`deployments.go`）を通します。そのため、指示書一覧の作り直しや、flightctl モードでの `SyncClient` もふだんどおり動きます。

### 拠点の状態と設定

フリートの画面は、拠点（`site` ラベル）単位でデバイスを眺め、まとめて設定できるようにしています。そのための API が 3 つあります。

`GET /wfm/v1/fleet`（`apiFleet`）は、`site` ラベルごとに集計を返します。デバイス数、オンライン数（最後の通信から 3 分以内）、ライン、状態別のデプロイ数、`<アプリ ID>@<バージョン>` ごとの数、模擬デバイスの数です。

`PUT /wfm/v1/fleet/settings`（`apiFleetSettings`）は、selector に合うデバイスの `ClientSettings` のうち、`pollingIntervalSeconds`、`pollingWindows`、`downtime` を書き換えて `kick` します。`Adapted()` のクライアントは `skipped` にします。設定はデバイスへ、既存の `client-config` 拡張で届きます（[Extended Workload Fleet Manager Client Downtime](https://docs.margo.org/specification/margo-management-interface/api-requirements-and-security/#extended-wfm-client-downtime)）。

`PUT /wfm/v1/clients/{id}/labels`（`apiClientLabels`）は、`margo.org/` 以外のラベルを置き換えます。`margo.org/` で始まるラベルは管理サーバーが付けるものなので、この API では変えません。

### デモのリセット

デモのリセットでは、消す順番が大切です。`ResetDemo`（`demo.go`）は、デプロイを消す前にすべてのポリシーを消します。ポリシーを残すと、調整ループが消したデプロイを作り直してしまうからです。

ゼロタッチ登録したデバイス（`ClientRecord.ZTP` があるクライアント）も、リセットで削除します。次の図は、リセットから実機が受け入れ待ちに戻るまでの流れです。

```mermaid
sequenceDiagram
    autonumber
    participant UI as UI / スクリプト
    participant GW as 管理サーバー（demo.go）
    participant SIM as margo-device-sim
    participant DV as 実機（ゼロタッチ登録）
    UI->>GW: POST /wfm/v1/demo/reset
    GW->>GW: ローテーション中なら abort を試す
    GW->>SIM: DELETE /devices（resetSimulator）
    GW->>GW: 模擬デバイスのクライアント・デプロイ・予約・試行を削除
    GW->>GW: すべてのポリシーを削除
    GW->>GW: すべてのデプロイを deleting に（AutoPurge）
    DV->>GW: State Manifest を取得（デプロイが消えている）
    DV->>DV: アプリをアンインストール
    DV->>GW: removed を報告 → 記録を削除
    GW->>GW: removeZeroTouchDevices：記録がなくなるまで最長 3 分待ち<br/>クライアント・デプロイ先・予約・試行を削除
    DV->>GW: 次の通信
    GW-->>DV: 403 not in the accepted-client policy
    DV->>DV: decommission()：アプリ・身元証明書・client-config・<br/>指示書一覧のバージョンを消す
    DV->>GW: 出荷時証明書で POST /enroll/v1/svid
    GW-->>DV: 403 device-not-claimed（受け入れ待ちとして現れる）
```

ゼロタッチ登録のデバイスは、クライアントを消す前に最長 3 分待ちます。先にクライアントを消すと、デバイスはアプリを外す指示を受け取れず、アプリが残ってしまうからです。

リセットのあと、実機はゼロタッチ登録の前の状態に戻り、受け入れ待ちに現れます。もう一度受け入れると、同じ手順で登録が完了します。

## コンテナデバイス

コンテナデバイスは、ゼロタッチ登録で加える、ログインできるデバイスです。軽量シミュレーターが通信だけを模擬するのに対して、こちらは OS ごと動かします。bootc の OS イメージ（`images/device`）を podman のコンテナとして起動し、中で systemd、SSH、podman を動かします。

実装は 3 か所に分かれています。ホスト側の `deploy/container-devices.sh` がメーカー・工場・電源の役を、Gateway の `containerdevices.go` が画面からの依頼の受け付けを、イメージの `margo-factory.service` が初回起動の設定を受け持ちます。

### 画面からの依頼

Gateway はコンテナの中で動くので、ホストの podman を操作できません。そこで、モードの切り替えと同じく、依頼のファイルでホストに頼みます。

1. `POST /wfm/v1/container-devices` を受けた Gateway は、`<データ>/container-devices/requests/<時刻>.json` を一時ファイルからの名前の変更で置きます。
2. ホストのパスユニット `margo-container-devices.path`（`DirectoryNotEmpty=`）がサービスを起動します。
3. サービスの `request.sh` が依頼を古い順に取り出して消し、`container-devices.sh add` や `remove` を実行します。
4. `container-devices.sh` は、デバイスの一覧を `inventory.json` に書きます。Gateway はこれを読み、受け入れ予約・登録の試行・クライアントの記録と突き合わせて `phase` を決めます。

`inventory.json` は `tee` と `mv` で書きます。`install` を使うと SELinux のラベルがホームディレクトリのものになり、Gateway のコンテナから読めなくなるからです。

### モードごとの初回起動

デバイスのイメージは両方のモードで同じです。違うのは、工場の役が置く初回起動スクリプト（`/usr/lib/margo-factory/firstboot.sh`）だけです。

standalone モードでは、出荷時証明書を `/etc/margo/idevid` に置き、共通の出荷イメージ（`GET /wfm/v1/ztp/image`）を実行します。そのあとは、仮想マシンのゼロタッチ登録と同じ流れです。

flightctl モードでは、`GET /wfm/v1/provisioning/agent-config` の登録設定を `/etc/flightctl/config.yaml` に置き、flightctl エージェントを起動します。設定にはシリアル番号が既定のラベル `margo.org/serial` として入るので、登録申請にもこのラベルが付きます。Gateway の `enrollmentLoop` は、10 秒ごとに未承認の申請を調べ、このラベルが受け入れ予約のシリアル番号と一致すれば、予約の名前とラベルで承認します。予約の状態（`claimed` か `onboarded`）は問いません。モードを切り替えたあとにも、同じ名前で承認し直すためです。

コンテナの中でも、flightctl エージェントは `bootc` を見つけて、OS をイメージで管理するモードで動きます。`bootc status` は起動中のイメージがない状態（`booted: null`）を返しますが、エージェントはそのまま動きます。OS イメージの更新は、起動ディスクがないので適用できません。

### モードの切り替え

`deploy/uninstall.sh` は、デモのリセットを `keepDevices: true` で呼び、ゼロタッチ登録したデバイスと受け入れ予約を残します。そのうえで `container-devices.sh teardown` でコンテナを消し、工場のデータ（`.state/devices/<名前>/`）は残します。`deploy/up.sh` の最後の `container-devices.sh restore` が、新しいモードの初回起動スクリプトでコンテナを作り直します。

## デバイスシミュレーター

フリート管理を試すには、たくさんのデバイスが要ります。しかし VM を数百台立てるのは現実的ではありません。デバイスシミュレーターは、本物の証明書発行サービスとワークロード管理 API を使う模擬デバイスを、VM を増やさずに数百台単位で加える道具です。

登録や通信は本物で、インストールだけが模擬です。

### 構成

次の図は、UI、ゲートウェイ、シミュレーターの間のやりとりです。

```mermaid
flowchart LR
    UI["UI（ゼロタッチ登録画面）"] -->|"POST /wfm/v1/simulator/devices"| GW["margo-gateway<br/>simulator.go"]
    GW -->|"GET /ca、POST /devices、DELETE /devices<br/>（http://margo-device-sim:8099）"| SIM["margo-device-sim"]
    SIM -->|"POST /enroll/v1/svid（出荷時証明書）<br/>bundle（:9443）"| GW
    SIM -->|"ワークロード管理 API（身元証明書で相互 TLS、:8443）"| GW
```

ゲートウェイからシミュレーターへの矢印は、デバイスを「買って電源を入れる」操作です。シミュレーターからゲートウェイへの矢印は、本物のデバイスと同じ、証明書発行サービスとワークロード管理 API の通信です。

運用者が UI で模擬デバイスを加えると、`apiSimulatorAdd` が「購入」を次の順で再現します。

1. シミュレーターの `GET /ca` で模擬メーカーの CA を取り、まだなら信頼するメーカーに加えます。
2. シリアル番号 `KE-<拠点>-<4 桁>`（既存の予約と重ならない番号）を予約します。名前は `sim-<拠点>-<4 桁>`、ラベルは `site`、`line`、`margo.org/simulated=true` です。
3. シミュレーターの `POST /devices` で、そのシリアル番号のデバイスの電源を入れます。

### 模擬デバイスの動き（cmd/margo-device-sim）

模擬デバイスは 1 台ずつ goroutine で動き、状態を `STATE_DIR/devices/<シリアル番号>/` に置きます。そのため、コンテナを再起動しても続きから動きます。1 台の一生は次のとおりです。

1. 起動のタイミングを 0〜8 秒ずらして始めます。全台が同時に証明書発行サービスへ押し寄せないようにするためです。
2. 初回は、メーカー CA で出荷時証明書を発行して保存します。それを提示して `POST /enroll/v1/svid` で身元証明書を受け取ります。予約がないなどで失敗している間は `waiting-for-claim` で、15 秒ごとにやり直します。
3. 証明書発行サービスからトラストバンドルを取り、管理サーバーの身元証明書を確かめる相互 TLS のクライアントを作ります。
4. `PUT /api/v1/profile/<名前>` でデバイスの特性（Profile）を報告します。`x-margo-demo-extensions.host.agent` は `margo-device-sim` です。報告は 10 分ごとに繰り返します。
5. `POLL_SECONDS`（+0〜4 秒）ごとに指示書一覧を取得します。ETag と本文のダイジェスト、`manifestVersion` の増加、YAML のダイジェストを確かめます。
6. 新しい指示書には `installing` を、約 4 秒後に `installed` を報告します。消えた指示書には `removing`、`removed` を報告します。

身元証明書の有効期間の半分を過ぎたら、身元証明書を提示して更新します。

本物のクライアントと違い、`client-config` 拡張は読まず、コンテナも動かしません。

## 関連資料

内部の仕組みをさらに追うときは、次の資料を参照してください。

- [アイデンティティと信頼](identity-and-trust.md)（証明書発行サービスと身元証明書）
- [Margo Gateway](gateway.md)（ゲートウェイの内部）
- [Margo 管理クライアント](wfm-client.md)（クライアントの内部）
- [設計提案 003: ユーザーストーリー、ゼロタッチ登録、フリート管理](../enhancements/mep-003-user-stories-ztp-fleet.md)（設計の経緯）
