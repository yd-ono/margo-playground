**日本語** | [English](events.en.md)

# イベントリファレンス

Gateway は、自分が受けた通信と自分がした操作を、イベントとして記録します。UI の「インタフェースモニター」に流れる記録がそれです。この章では、イベントの構造、チャネル、取得方法を説明します。

デバイスと管理サーバー（Workload Fleet Manager）の間で何が起きたかを確かめたい人や、Margo の通信を実物で学びたい人に向けた章です。読み終えると、インタフェースモニターの 1 行が何を意味するかを読み解けるようになります。

実装は `src/internal/gateway/util.go`（`Event`、`EventLog`）と、各ハンドラーの `g.Events.Add(...)` の呼び出しです。

## チャネルの全体像

イベントは、通信の相手ごとに「チャネル」に分けて記録します。チャネルは `margo-wm`、`mis`、`registry`、`flightctl`、`gateway` の 5 つです。次の図は、どこからの通信がどのチャネルに入り、UI まで届くかを描いたものです。

```mermaid
flowchart LR
  dev["デバイスの管理クライアント<br/>適合性チェック・プレイグラウンド"] -->|"ワークロード管理 API"| wm["margo-wm"]
  dev -->|"ディスカバリ・バンドル・登録"| mis["mis"]
  gw["Gateway の内部処理<br/>（登録、設定、デプロイ、フリート）"] --> gwc["gateway"]
  gw -->|"パッケージの取得"| regc["registry"]
  gw -->|"flightctl モードのみ"| fc["flightctl"]
  wm --> log[("イベントログ<br/>最新 3000 件")]
  mis --> log
  gwc --> log
  regc --> log
  fc --> log
  log -->|"GET /wfm/v1/events"| ui["UI のインタフェースモニター"]
```

左の 2 つ（`margo-wm` と `mis`）は、外から Gateway に届いた通信です。残りの 3 つは、Gateway 自身の操作か、Gateway が外に出した通信です。すべてが 1 つのイベントログに集まり、UI はそれを読みます。

## 保存のしかた

イベントは、Gateway のメモリ上のリングバッファーに最新 3000 件まで保持します。ディスクには保存しないので、Gateway を再起動すると消えます。デモの観察に使う記録なので、軽さを優先しています。

各イベントには、1 から増える通し番号 `seq` が付きます。`POST /wfm/v1/demo/reset` はバッファーを空にしますが、通し番号はそのまま増え続けます。そのため、リセットの前後で番号が重なることはありません。

## イベントの構造

1 つのイベントは、次のフィールドを持つ JSON オブジェクトです。表は、インタフェースモニターや API の応答で見かけたフィールドの意味を引くためのものです。空のフィールドは省略されます。

| フィールド | 内容 |
|---|---|
| `seq` | 通し番号 |
| `time` | 記録時刻 |
| `channel` | チャネル（下記） |
| `client` | 関係する管理クライアントの ID（あれば） |
| `method` | HTTP メソッド。端末セッションは `WS`（flightctl）または `SSH`（standalone）。flightctl アダプターが作った Profile と状態は `ADAPT`。ゼロタッチ登録の完了は `ZTP` |
| `path` | 要求のパス、または接続先 |
| `status` | HTTP ステータス |
| `summary` | 人が読む説明 |
| `request` | 要求ボディ（最大 4000 文字。証明書発行サービスは 1500 文字） |
| `response` | 応答ボディ（同上。gzip などのバイナリは `<N bytes binary>`） |
| `headers` | 主なヘッダー（応答の `ETag`、`Cache-Control`、`Content-Type`、`Retry-After`、`Content-Encoding` と、要求の `If-None-Match`、`Accept`。要求ヘッダーには `> ` が付きます） |

具体例を 1 つ見てみます。次のイベントは、`gw-01` が指示書一覧（State Manifest）を取りに来て、`304`（変更なし）を返したときの記録です。

```json
{
  "seq": 1532,
  "time": "2026-12-11T09:25:02.402Z",
  "channel": "margo-wm",
  "client": "gw-01",
  "method": "GET",
  "path": "/api/v1/deployments",
  "status": 304,
  "headers": "ETag: \"sha256:...\"\nCache-Control: private\n> If-None-Match: \"sha256:...\"\n> Accept: application/vnd.margo.manifest.v1+json"
}
```

`headers` を見ると、要求の `If-None-Match`（`> ` 付き）と、応答の `ETag` が同じ値です。つまり、デバイスが持っている指示書一覧が最新なので、Gateway は本文を返さずに済ませた、と読み取れます。

## 取得方法

イベントは、北向き REST の `GET /wfm/v1/events?since=<seq>&channel=<名前>&limit=<件数>` で取得します。たとえば、`seq` が 1500 より新しい `margo-wm` と `mis` のイベントを最大 100 件取るには、次のようにします。

```console
curl 'http://127.0.0.1:8480/wfm/v1/events?since=1500&channel=margo-wm,mis&limit=100'
```

クエリは 3 つです。`since` は、この `seq` より新しいイベントだけを返す指定で、既定は `0` です。`channel` はチャネルの絞り込みで、既定は空（すべて）です。指定した文字列にチャネル名が含まれるイベントを返すので、`margo-wm,mis` のように並べて指定できます。`limit` は返す最大件数（新しいほうから）で、既定は `300` です。

応答はイベントの配列で、古い順に並びます。前回の最後の `seq` を `since` に渡せば、新しいイベントだけを順に追いかけられます。

## チャネル

ここでは、5 つのチャネルが何を記録するかを順に説明します。

### margo-wm

`margo-wm` は、Margo のワークロード管理 API（Workload Management API）へのすべての要求と応答を記録します。メソッド、パス、ステータス、ボディ、ヘッダーが残ります。相互 TLS で拒否した接続も、`mTLS rejected: ...` のように記録します。

主な場面は、プロファイルの報告、State Manifest の取得（`200` / `304`）、YAML とバンドルの取得、状態の報告、拡張エンドポイントです。`403`、`429`、`503` の応答もここで見られます。

### mis

`mis` は、証明書発行サービス（Margo Identity Service）へのアクセスと識別情報の発行を記録します。ディスカバリ文書とトラストバンドルの取得がここに残ります。

`/enroll/v1/svid` の成功（`PKCS#10 CSR signed for ...`）と拒否（"enrollment rejected: ..."）も、このチャネルです。ほかに、ゼロタッチ登録（後述）、身元証明書（SPIFFE Verifiable Identity Document）の発行（管理サーバーとクライアント）、運用者による手動署名、証明書の発行申請（Certificate Signing Request）に含まれる SAN を無視したこと、トラストアンカーのローテーションの各段階が残ります。

### registry

`registry` は、Gateway から OCI レジストリへの要求を記録します。パッケージやコンポーネントの、マニフェストと blob の取得です。

### flightctl

`flightctl` は、Gateway から flightctl API への要求を記録します。デバイス仕様の更新と、登録要求の取得がその例です。flightctl 経由の端末セッション（`/ws/v1/devices/{name}/console` の開始と終了）と、flightctl アダプターの `ADAPT` のイベント（後述）もここに残ります。flightctl モードだけで使います。

### gateway

`gateway` は、Gateway の内部の操作を記録します。外との通信ではなく、運用者の操作や Gateway 自身の処理の記録です。

たとえば、デバイス登録、ブートストラップスクリプトの発行、登録要求の承認、クライアント設定の変更があります。クライアントへの操作（`client action: retire` など）や、State Manifest の公開（"state manifest vN published"）もここです。デバイスが報告しないまま一覧から外れたデプロイを削除済みにしたとき（"no report from the client … treated as removed"）も、ここに残ります。

ほかに、flightctl デバイス仕様の更新、南側同期の失敗、識別設定の変更、API プレイグラウンドの仮想クライアント追加が残ります。SSH 端末セッション（standalone）、デモのリセット、ゼロタッチ登録の設定、フリートのポリシーと拠点の設定、デバイスシミュレーター（後述）も、このチャネルです。

### 予約済みの名前 north

`north` という名前もありますが、これは予約にすぎません。`Event` の定義のコメントにだけ現れる名前で、このチャネルでイベントを記録するコードはありません。

## ゼロタッチ登録のイベント

ゼロタッチ登録（standalone モード、`src/internal/gateway/ztp.go`）では、`mis` チャネルに特有のイベントが残ります。登録がうまくいかないときは、まずここを見ると原因がわかります。

予約のないデバイスが出荷時証明書（Initial Device Identifier）で登録しようとすると、`POST` / `403` が残ります。`summary` は次のような文です。

`enrollment rejected: device Northstar Industrial Devices (serial NS-EC300-6257BB) is not claimed by the operator of this WFM`

提示した証明書が、身元証明書でも、信頼するメーカーの出荷時証明書でもないときは、`POST` / `401` です。

`enrollment rejected: the certificate is neither an SVID of this trust domain nor a device certificate of a trusted manufacturer`

予約が見つかってクライアントを作ったときは、`method` が `ZTP`（`path` は `/enroll/v1/svid`）のイベントが残ります。

`zero-touch onboarding: Northstar Industrial Devices serial NS-EC300-6257BB → WFM client edge-03 (claim by operator)`

登録が成功すると、続けて通常の登録と同じ `X.509-SVID issued (zero-touch) for ...` と `PKCS#10 CSR signed for ...`（`201`）が残ります。

## フリートとシミュレーターのイベント

フリートの管理やデバイスシミュレーターの操作は、`gateway` チャネルに残ります（`ztp.go`、`fleet.go`、`simulator.go`）。次の表は、場面ごとの `summary` の例です。インタフェースモニターで見かけた文が、どの操作の結果かを引くのに使ってください。

| 場面 | `summary` の例 |
|---|---|
| メーカーを信頼した | "trusted device manufacturer added for zero-touch onboarding: Northstar Industrial Devices" |
| 受け入れ予約をした | "1 device(s) claimed for zero-touch onboarding" |
| ポリシーを作った・変えた | "fleet policy Line Monitor Osaka: margo/apps/line-monitor 2.1.0 on devices matching map[site:Osaka] (batch 4)" |
| 失敗で展開を自動停止した | "fleet policy Line Monitor Osaka: rollout paused automatically: 1 device(s) failed" |
| ポリシーを削除した | "fleet policy Line Monitor Osaka deleted: its deployments are removed" |
| 拠点の設定をまとめて変えた | "fleet settings for {"site":"Tokyo"} applied to 1 device(s)" |
| 模擬デバイスを加えた | "10 simulated devices claimed for site Osaka and powered on (zero-touch onboarding)" |
| 模擬デバイスを消した | "device simulator reset: 16 simulated devices removed" |

ポリシーが作るデプロイと、模擬デバイスとワークロード管理 API の通信は特別扱いしません。通常のデプロイやデバイスと同じように、`gateway`、`margo-wm`、`mis` チャネルに残ります。

## モードによる違い

記録されるチャネルは、モードによって違います。standalone モードでは `margo-wm`、`mis`、`registry`、`gateway` の 4 つです。flightctl モードでは、これに `flightctl` が加わります。

standalone モードでは、デバイス設定を拡張エンドポイントで配ります。そのため、設定変更のイベントは「delivered to the device through the client-config extension endpoint」と書かれます。flightctl モードのデバイスでは、クライアント設定の変更と証明書の発行申請への手動署名ができない（`409`）ので、このイベントは出ません。

flightctl モードのデバイスには Margo 管理クライアントがありません。そのため、`margo-wm` チャネルにデバイスからの要求は記録されません。API プレイグラウンド、適合性チェック、外部のクライアントの要求は記録されます。`mis` チャネルにも、デバイスの身元証明書の発行は記録されません。

その代わりに、Gateway の flightctl アダプターが `flightctl` チャネルに `ADAPT` のイベントを残します（`src/internal/gateway/adapter.go`）。種類は 2 つです。

1 つ目は、flightctl のデバイス状態から作った Profile が変わったときのイベントです。`path` は `profile/<クライアント ID>` で、`summary` は "profile derived from flightctl device edge-01 status (revision 3)" のような文です。

2 つ目は、flightctl のアプリ状態から作った Deployment Status が変わったときのイベントです。`path` は `deployments/<deploymentId>/status` で、`summary` は "deployment 1a2b3c4d: installed (derived from flightctl application status)" のような文です。

状態の対応は [デプロイ状態リファレンス](deployment-statuses.md#flightctl-モードでの状態の対応) を参照してください。
