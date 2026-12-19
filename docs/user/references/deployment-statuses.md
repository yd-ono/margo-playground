**日本語** | [English](deployment-statuses.en.md)

# デプロイ状態リファレンス

この章では、デバイスに配ったアプリが今どうなっているかを、管理サーバー（Workload Fleet Manager）がどう知るのかを説明します。UI に表示される状態の意味を知りたい人や、デプロイの失敗の原因を調べる人に向けた章です。

読み終えると、デプロイ状況（Deployment Status）の 6 つの値の意味と、エラーコードの読み方がわかります。flightctl モードで状態がどう作られるかと、UI がデバイスをオンラインと判定する基準もわかります。

## デプロイ状況とは

管理サーバーは、指示書（ApplicationDeployment）をデバイスに渡します。けれども、渡しただけでは、アプリが本当に動いたかどうかはわかりません。そこで仕様は、デバイス側の管理クライアント（Workload Fleet Manager Client）が結果を報告するしくみを定めています。これがデプロイ状況です（仕様の [Deployment Status](https://docs.margo.org/specification/margo-management-interface/deployment-status/#request-body-attributes)）。

管理クライアントは、`POST /api/v1/deployments/{deploymentId}/status`（[ワークロード管理 API](wm-api.md#post-apiv1deploymentsdeploymentidstatus)）で状態を送ります。Gateway はこれをデプロイの記録（`DeploymentRecord.status` と `statusHistory`）に保存します。

flightctl モードのデバイスには管理クライアントがありません。代わりに Gateway の flightctl アダプター（`src/internal/gateway/adapter.go`）が、flightctl のアプリ状態から同じ形の状態を作り、同じ処理で保存します（[flightctl モードでの状態の対応](#flightctl-モードでの状態の対応)）。

実装は `src/pkg/margo/types.go`、`src/internal/client/runtime.go`、`src/internal/client/standalone.go`、`src/internal/client/client.go` にあります。

## 状態の値

1 つのデプロイは、生まれてから消えるまでにいくつかの状態を通ります。状態は `pending`、`installing`、`installed`、`failed`、`removing`、`removed` の 6 つです。コンポーネントの状態と全体の状態は、同じ 6 つの値を使います（仕様の [Status Attributes](https://docs.margo.org/specification/margo-management-interface/deployment-status/#status-attributes)）。

次の図は、デプロイの一生を代表的な移り方で描いたものです。

```mermaid
stateDiagram-v2
  [*] --> pending: State Manifest で採用
  pending --> installing: コンテナや Pod ができた
  installing --> installed: すべて実行中・準備完了
  pending --> failed: 配置制約・導入の失敗
  installing --> failed: 終了・タイムアウト・異常
  installed --> failed: コンテナが異常終了
  installed --> removing: State Manifest から外れた
  failed --> removing: State Manifest から外れた
  removing --> removed: 撤去が終わった
  removed --> [*]
```

物語は、デバイスが指示書一覧（State Manifest）の中に新しい指示書を見つけ、採用するところから始まります。採用した直後は `pending` です。まだ動きがない状態で、このデモでは採用から 3 秒未満でコンテナがないときを指します。コンテナの状態を取得できないときも `pending` です。

やがてコンテナや Pod ができると、`installing` に進みます。コンテナはあるがすべては実行中でない、あるいは Pod がすべては準備完了でない、という導入中の状態です。

すべてのコンテナが実行中（`starting` でない）になるか、すべての Pod が `Running` か `Succeeded` で準備完了になると、`installed` です。ここがデプロイの目指す姿です。

途中でつまずくと `failed` になります。配置制約を満たさない、導入に失敗した、タイムアウトした、コンテナが異常終了した、といった場合です。原因は、後で説明するエラーコードで示します。

最後に、指示書が State Manifest から外れると、デバイスは撤去を始めます。コンテナや Pod が残っている間は `removing`、撤去が終わると `removed` です。

図は代表的な移り方にすぎません。クライアントは毎回その時点の様子から状態を判定するので、ほかの移り方もありえます。

## 全体の状態の決め方

1 つのデプロイには、複数のコンポーネントが含まれることがあります。そのため、全体としての状態を 1 つに決める規則が必要です。

規則は単純で、全体の状態はコンポーネントの状態のうち最も重いものです（`AggregateState`）。重い順に並べると、`failed`、`removing`、`installing`、`pending`、`removed`、`installed` です。たとえば 3 つのコンポーネントのうち 2 つが `installed`、1 つが `installing` なら、全体は `installing` です。コンポーネントが 1 つもないときは、全体は `pending` です。

全体のエラー（`status.error`）は、エラーを持つ最初のコンポーネントから作ります。`source` はデプロイの `metadata.name`、`message` は `<コンポーネント名>: <メッセージ>` です。ただし、see-thru gateway のエラーとデバイス側の配置評価のエラーは、全体のエラーとしてそのまま入ります。

## Gateway 側のデプロイの段階（phase）

ここまでの状態は、デバイスが報告するものでした。それとは別に、Gateway は各デプロイに自分の都合で段階（`phase`）を持たせます。削除のように、デバイスの報告を待つ必要がある操作を追跡するためです。

次の図は、段階の移り方です。

```mermaid
stateDiagram-v2
  [*] --> active: POST /wfm/v1/deployments
  active --> deleting: DELETE /wfm/v1/deployments/{id}<br/>State Manifest から外す
  deleting --> deleted: デバイスが removed を報告
  deleted --> [*]
```

デプロイを作ると `active` になり、State Manifest に載ります。削除を受け付けると、Gateway はデプロイを State Manifest から外して `deleting` にし、デバイスの `removed` 報告を待ちます。デバイスが `removed` を報告すると `deleted` です。

もう 1 つ、`preview` という段階があります。これは `dryRun` で組み立てただけのデプロイで、保存はしません。

状態がまだ報告されていない有効なデプロイは、`GET /wfm/v1/overview` の `deploymentStates` で `pending-report` として数えます。

## エラーコード

`failed` だけでは、なぜ失敗したのかがわかりません。そこで報告には `error.code` を添えます。これは仕様の [Error Attributes](https://docs.margo.org/specification/margo-management-interface/deployment-status/#error-attributes) にあたる値です。数値以外のコードは、このデモが決めたものです。

次の表は、UI や API で見かけたコードの意味を引くためのものです。「場所」はエラーが全体に付くかコンポーネントに付くか、「対象モード」はそのコードがどちらのモードで出るかを示します。

| コード | 場所 | 起きる条件 | 対象モード |
|---|---|---|---|
| `PLACEMENT_CONSTRAINTS_NOT_SATISFIED` | 全体 | standalone: デバイスが採用時に自分の特性で配置制約を評価し、満たさなかった。デバイスは導入しません。flightctl: `force` で配置判定を飛ばしたデプロイを、アダプターが flightctl に渡さずに保留した | 両方 |
| `TIMEOUT` | コンポーネント | コンポーネントのタイムアウト（`properties.timeout`、`<分>m<秒>s` 形式、既定 10 分）を過ぎても、コンテナができない・実行中にならない・Pod ができない | standalone |
| `CONTAINER_EXITED` | コンポーネント | standalone: コンテナが終了コード 0 以外で終了した。flightctl: flightctl がアプリを `Error`、`Stopped`、`Stopping` と報告した | 両方 |
| `UNHEALTHY` | コンポーネント | コンテナのヘルスチェックが `unhealthy` | standalone |
| `CrashLoopBackOff`、`ImagePullBackOff`、`ErrImagePull` | コンポーネント | Helm デプロイの Pod がこの待機理由になった（Kubernetes の理由をそのままコードにします） | standalone |
| `INSTALL_FAILED` | コンポーネント | standalone: クライアント自身による導入（コンポーネントの取得、`podman-compose up`、`helm upgrade --install`）が失敗した。Kubernetes のないデバイスに Helm を指定した場合や、未対応のデプロイ技術も含みます。後続のコンポーネントは導入しません。flightctl: flightctl のデバイス更新が失敗した（`updated.status` が `OutOfDate` で、`info` に失敗の説明がある） | 両方 |
| `FLEET_MANAGER_REJECTED` | コンポーネント | アダプターがデプロイを flightctl に渡せなかった。flightctl がデバイス仕様を拒否した、コンポーネントを取得・変換できなかった、子デバイス向け（`workloadTargetId` に `/`）のデプロイだった、など | flightctl |
| `NO_ELIGIBLE_CHILD` | 全体 | 自律配置（`workloadTargetId` が `<gw>/*`）で、配置制約を満たし到達できる子デバイスがない | standalone（see-thru gateway） |
| `UNSUPPORTED_TECHNOLOGY` | 全体 | 子デバイス向けのデプロイが Compose 以外 | standalone（see-thru gateway） |

エラーの `source` は、出どころによって変わります。see-thru gateway が出したエラーなら gateway の `workloadTargetId`、コンポーネントのエラーならコンポーネント名です。

状態報告には、どの配置先についての報告かを示す `workloadTargetId` が必ず入ります。子デバイスの分は `gw-01/sensor-a` のような階層つきの ID です。自律配置（`<gw>/*`）で子を選べなかったときは、このデモでは gateway 自身の ID を入れます。

flightctl モードでは see-thru gateway を使えません。そのため、子デバイスに関わるエラー（`NO_ELIGIBLE_CHILD`、`UNSUPPORTED_TECHNOLOGY`、`101`〜`103`）は出ません。

## 予約済みのエラーコード（101・102・103）

see-thru gateway は、子デバイスに代わってアプリを受け取ります。そのとき、子デバイスに届けられない事情が起きることがあります。Margo 仕様は、こうした gateway の出すエラーのために 3 つの数値コードを予約しています（仕様の [Reserved codes for gateway-generated errors](https://docs.margo.org/specification/margo-management-interface/deployment-status/#reserved-codes-for-gateway-generated-errors)、実装は `src/pkg/margo/types.go`）。

`101`（定数 `ErrCodeUnknownChild`）は、子デバイスの ID が不明（"Unknown child Workload Target ID"）という意味です。このデモでは、`workloadTargetId` に `/` を含むデプロイを gateway 役でないクライアントが受け取ったときに出ます。親が自分でないときと、指定した子が `children` にないときも同じです。

`102`（定数 `ErrCodeChildUnreachable`）は、子デバイスに到達できない（"Child Workload Target unreachable"）という意味です。指定した子デバイスの `reachable` が `false` のときに出ます。

`103`（定数 `ErrCodeAutonomousNotSupported`）は、自律配置に対応していないという意味です。このデモでは定数だけを定義しています。このデモの gateway は自律配置に対応しているので、このコードは出しません。

## 報告のしかた

デバイスが状態を送りすぎると、ネットワークも Gateway も疲れてしまいます。そこで管理クライアントは、変化があったときだけ報告します。

クライアントは各ループで全デプロイの状態を作ります。そして、前回の報告と比べて状態、コンポーネント状態、エラーコードのいずれかが違うときだけ送ります。停止期間（`downtime`）の間は送りません。

報告が拒否されたときの扱いも決まっています。再試行できない 4xx（`403` と `429` を除く）で拒否された報告は再送しません。撤去中のデプロイが `404` か `422` で拒否された場合は、そのデプロイの記録を消します。`removed` を報告し終えたデプロイも、クライアントの状態から消えます。

Gateway の側では、状態、採用した `manifestVersion`、コンポーネント状態のいずれかが変わったときだけ `statusHistory` に追記します。履歴は最新 200 件までです。

`adoptedManifestVersion` の意味は、仕様の [Adopted Manifest Version](https://docs.margo.org/specification/margo-management-interface/deployment-status/#adopted-manifest-version) を参照してください。

## flightctl モードでの状態の対応

flightctl モードのデバイスでは flightctl エージェントだけが動き、Margo 管理クライアントはありません。それでも UI や API には、standalone と同じ形のデプロイ状況が必要です。そこで Gateway の flightctl アダプター（`src/internal/gateway/adapter.go`）が、flightctl の言葉を Margo の言葉に翻訳します。設計は [flightctl アダプターの設計提案](../../developer/enhancements/mep-002-flightctl-adapter.md) を参照してください。

翻訳の流れは次のとおりです。flightctl エージェントがデバイス状態とアプリ状態を flightctl API に報告します。アダプターはそれを 10 秒ごとに読み、各コンポーネントの状態を決めます。結果は `POST /api/v1/deployments/{deploymentId}/status` と同じ処理（`applyStatusLocked`）で保存します。

そのため、全体の状態の決め方、状態の履歴、`deleting` から `deleted` への移り方は standalone と同じです。

### コンポーネントの状態の決め方

アダプターは、次の条件を上から順に確かめ、最初に当てはまったものを使います。括弧内は、そのときに付けるエラーコードです。

1. デプロイが削除中（`deleting`）で、flightctl のアプリがまだあるか、デバイスが更新中（`Updating`）なら、`removing` です。
2. デプロイが削除中で、flightctl のアプリがなくなったら、`removed` です。
3. `force` で配置判定を飛ばし、配置制約を満たさないので flightctl に渡さず保留したなら、`failed`（`PLACEMENT_CONSTRAINTS_NOT_SATISFIED`）です。
4. flightctl に渡せなかったなら、`failed`（`FLEET_MANAGER_REJECTED`）です。flightctl がデバイス仕様を `400` で拒否した、コンポーネントを取得・変換できなかった、子デバイス向けのデプロイだった、などの場合です。
5. まだ flightctl のデバイス仕様に反映していないなら、`pending` です。
6. flightctl のアプリ状態が `Preparing`、`Starting`、`Unknown`、または空なら、`installing` です。
7. flightctl のアプリ状態が `Running` か `Completed` なら、`installed` です。
8. flightctl のアプリ状態が `Error`、`Stopped`、`Stopping` なら、`failed`（`CONTAINER_EXITED`）です。
9. アプリがまだなく、デバイスの更新状態が `OutOfDate` で、`info` に失敗（fail）の説明があるなら、`failed`（`INSTALL_FAILED`）です。
10. 上のどれでもないなら、`installing` です。flightctl に渡したが、エージェントがまだ報告していない場合です。

flightctl のアプリ名は `AppName(deploymentId, コンポーネント名)` で決まります。Helm の名前空間は `margo-<deploymentId 先頭8文字>` です。

エラーの `source` はコンポーネント名です。全体の状態が `failed` のときは、最初のエラーが全体のエラーになります。アダプターは、前回保存した状態と違うときだけ保存し、`flightctl` チャネルに `ADAPT` のイベントを残します（[イベントリファレンス](events.md#モードによる違い)）。

### 採用した manifestVersion

採用した `manifestVersion`（`adoptedManifestVersion`）は、デプロイが有効か削除中かで決め方が違います。

有効なデプロイでは、そのリビジョン（ダイジェスト）を flightctl に渡したときの、デバイスの State Manifest の `manifestVersion`（`southbound.manifestVersion`）を使います。こうすると、他のデプロイだけが変わっても、この値は変わりません。

削除中のデプロイでは、現在の `manifestVersion` を使います。State Manifest から外れたことで、撤去を示すためです。

### flightctl に渡すときの動作

Gateway は、すべてのデプロイをそのまま flightctl に渡すわけではありません。

`force` で管理サーバーの配置判定を飛ばし、配置制約を満たさないデプロイは、flightctl のデバイス仕様に入れません。このとき `southbound.error` に "withheld" を記録します。子デバイス向け（`workloadTargetId` に `/`）のデプロイも flightctl には入れず、`southbound.error` に「see-thru gateway の管理クライアント（standalone モード）が必要」と記録します。

flightctl がデバイス仕様を `400` で拒否したときは、拒否されたデプロイだけを外して残りを反映し、`southbound.error` に記録します。クライアントを廃止（`retired`）したときは、デバイス仕様を更新しません。動いているワークロードはそのまま残ります。

`GET /wfm/v1/deployments/{id}` は、flightctl の更新が `UpToDate` でないときに、`flightctlUpdate` と、該当アプリの状態 `flightctlApplications` を返します。

## UI でのデバイスのオンライン判定

最後に、UI がデバイスをオンラインと表示する基準を説明します。判定は `ui/src/lib.js` の `isOnline` と `devStatus` にあり、モードによって根拠が違います。

standalone モードでは、`lastSeen` が直近 3 分以内ならオンラインです。`lastSeen` があっても 3 分より古ければ `Offline`、一度も通信していなければ `Unknown` と表示します。`lastSeen` は、そのクライアントからワークロード管理 API への要求（相互 TLS で認証できたもの）を受けるたびに Gateway が更新します。

flightctl モードでは、flightctl のデバイス状態 `status.summary.status` が `Online` ならオンラインです。それ以外のときは、flightctl の状態（`Offline`、`Degraded`、`Error`、`Unknown` など）をそのまま表示します。
