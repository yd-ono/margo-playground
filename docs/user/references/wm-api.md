**日本語** | [English](wm-api.en.md)

# ワークロード管理 API と証明書発行サービスのリファレンス（実装）

この文書は、デバイスと管理サーバー（Workload Fleet Manager。アプリを配る管理側）のあいだで交わされる API のリファレンスです。このデモの Margo Gateway が実装している 2 つの API を扱います。

1 つは、Margo のワークロード管理 API（Workload Management API）です。デバイスはこの API で自分の特性を報告し、自分あての指示書を受け取り、その結果を返します。もう 1 つは証明書発行サービス（Margo Identity Service）で、ディスカバリ、トラストバンドル、身元証明書（SPIFFE Verifiable Identity Document）の登録を受け持ちます。デバイスは証明書発行サービスで身元を確立してから、ワークロード管理 API を使い始めます。このデモ独自のベンダー拡張 `x-margo-demo-extensions` の形も、最後に説明します。

準拠している仕様は [Workload Management API 1.0.0-rc.4](https://docs.margo.org/specification/margo-management-interface/workload-management-api-1.0.0-rc.4/) と [Trust Bundle API 1.0.0-rc.4](https://docs.margo.org/specification/identity/trust-bundle-api-1.0.0-rc.4/) です。

この API を呼ぶのは、standalone モードでは、デバイス上の Margo 管理クライアントとデバイスシミュレーターです。どちらのモードでも、API プレイグラウンド、適合性チェック、外部のクライアントから呼べます。

flightctl モードのデバイスは、この API を呼びません。flightctl モードは、既存のソフトウェア（flightctl）を Margo 仕様に準拠させる構成で、デバイスには Margo 管理クライアントがないからです。代わりに、Gateway の flightctl アダプターが flightctl の状態から Profile と Deployment Status を作ります。そして、`PUT /api/v1/profile` と `POST .../status` と同じ処理で記録します（[flightctl アダプターの設計提案](../../developer/enhancements/mep-002-flightctl-adapter.md)）。

実装は `src/internal/gateway/wfmapi.go`（ワークロード管理 API）と `mis.go`（証明書発行サービス）です。ベンダー拡張は `standalone.go`、登録の処理は `identity.go`、問題詳細の形は `src/pkg/margo/wire.go` にあります。

## 全体像

次の図は、デバイスが 3 つの接続先をどう使い分けるかを描いたものです。

```mermaid
flowchart LR
  subgraph dev["デバイス"]
    cli["Margo 管理クライアント"]
  end
  subgraph gw["margo-gateway"]
    mis["証明書発行サービス<br/>192.168.150.1:9443<br/>TLS 1.2 以上"]
    wm["ワークロード管理 API<br/>192.168.150.2:443<br/>TLS 1.3 と相互 TLS"]
  end
  reg["レジストリ<br/>192.168.150.1:5050"]
  cli -->|"ディスカバリ・トラストバンドル<br/>身元証明書の登録と更新"| mis
  cli -->|"Profile・State Manifest<br/>デプロイ状態・拡張設定"| wm
  cli -->|"コンポーネントの取得"| reg
```

身元にかかわることは証明書発行サービス、ワークロードにかかわることはワークロード管理 API、と役割が分かれています。アプリの中身（コンテナイメージや Helm チャート）は、ワークロード管理 API ではなくレジストリから直接取ります。

## 呼び出しの順番

デバイスの管理クライアント（Workload Fleet Manager Client）が、電源を入れてからアプリを動かすまでに呼ぶ API を順に見ていきます。仕様全体の流れは [Desired State の Deployment Workflow](https://docs.margo.org/specification/margo-management-interface/desired-state/#deployment-workflow) にあります。

```mermaid
sequenceDiagram
  autonumber
  participant C as 管理クライアント
  participant M as 証明書発行サービス（:9443）
  participant W as ワークロード管理 API（:443）
  C->>M: GET /.well-known/margo（初期信頼アンカーで検証）
  M-->>C: trustDomain と trustBundleUri
  C->>M: GET /.well-known/spiffe/bundle.json
  M-->>C: トラストバンドル（spiffe_sequence 付き）
  C->>M: POST /enroll/v1/svid（証明書の発行申請と一回限りの登録トークン）
  M-->>C: 201 身元証明書のチェーン
  C->>W: GET /api/v1/x-margo-demo-extensions/client-config（相互 TLS）
  W-->>C: デバイス設定（ポーリング間隔など）
  C->>W: PUT /api/v1/profile/{workloadTargetId}
  W-->>C: 201 Created（2 回目以降は 200）
  loop ポーリング（既定 15 秒）
    C->>W: GET /api/v1/deployments（If-None-Match 付き）
    alt 変化なし
      W-->>C: 304 Not Modified
    else 変化あり
      W-->>C: 200 State Manifest（新しい ETag と manifestVersion）
      C->>W: GET /api/v1/bundles/{digest} または<br/>GET /api/v1/deployments/{id}/{digest}
      W-->>C: ApplicationDeployment YAML
      Note over C: digest を確かめてから導入
      C->>W: POST /api/v1/deployments/{id}/status
      W-->>C: 201 Created（2 回目以降は 200）
    end
  end
```

この流れは、大きく 4 つの段階に分かれます。

### オンボーディング（管理サーバーへの登録）

最初の問題は、デバイスがまだ管理サーバーを信じる根拠も、自分の身分証明書も持っていないことです。そこでデバイスは、出荷時に入れた初期信頼アンカー（インフラ CA）だけを頼りに証明書発行サービスに接続します。

まずディスカバリ文書（`GET /.well-known/margo`）で、トラストドメインとトラストバンドルの場所を知ります。次にトラストバンドル（信頼する CA 証明書の束）を取り、以後の検証に使います。仕様の [Trust Bundle and Discovery](https://docs.margo.org/specification/identity/trust-bundle-and-discovery/#discovery-document-endpoint) にあたる部分です。

最後に、デバイスは自分で鍵を作り、証明書の発行申請（Certificate Signing Request）を証明書発行サービスに送ります。このとき、一回限りの登録トークンで本人であることを示します。証明書発行サービスは身元証明書を発行します。仕様の [証明書の発行申請による発行](https://docs.margo.org/specification/identity/credential-provisioning/#issuance-by-csr) を、このデモで自動化したものです。

### デバイスの特性を報告する

身元証明書を手に入れたデバイスは、相互 TLS でワークロード管理 API に接続できます。まず、このデモ独自の拡張でポーリング間隔などの設定を受け取ります。

次に、デバイスの特性（Profile）を `PUT /api/v1/profile/{workloadTargetId}` で報告します。CPU、メモリ、周辺機器などを管理サーバーに伝えるもので、管理サーバーはこれを見てアプリを置けるかどうかを判断します。仕様の [Profiles](https://docs.margo.org/specification/margo-management-interface/profiles/#route-and-http-methods) にあたります。

### 指示書一覧をポーリングする（ETag）

ここからが日常の動きです。デバイスは自分あての指示書一覧（[State Manifest](https://docs.margo.org/specification/margo-management-interface/desired-state/#endpoints-state-manifest)）を定期的に確かめ、あるべき状態（Desired State）に近づけます。

ただし、何千台ものデバイスが 15 秒ごとに一覧を丸ごと受け取ると、通信量が無駄に増えます。そこで仕様は HTTP の ETag を使うよう定めています（[Protocol: ETag and Caching](https://docs.margo.org/specification/margo-management-interface/desired-state/#protocol-etag-and-caching)）。デバイスは前回の ETag を `If-None-Match` に入れて尋ね、変化がなければ本文なしの `304` だけを受け取ります。

たとえば、変化がないときのやり取りは次のようになります。

```http
GET /api/v1/deployments HTTP/1.1
Host: 192.168.150.2
Accept: application/vnd.margo.manifest.v1+json
If-None-Match: "sha256:<前回の本文の SHA-256>"

HTTP/1.1 304 Not Modified
ETag: "sha256:<前回の本文の SHA-256>"
Cache-Control: private
```

変化があれば `200` と新しい一覧が返ります。一覧には指示書そのものは入っておらず、各指示書の digest と取得先の URL だけが載っています。デバイスは、まとめて取るならバンドルを、1 件ずつなら個別の YAML を取り、digest を確かめてから導入します。

### デプロイ状況を報告する

導入を始めたら、デバイスはデプロイ状況（[Deployment Status](https://docs.margo.org/specification/margo-management-interface/deployment-status/#route-and-http-methods)）を `POST /api/v1/deployments/{id}/status` で報告します。管理サーバーはこの報告で、指示が実際にどこまで進んだかを知ります。UI のデプロイ画面に出る状態は、この報告がもとになっています。

## 接続

ワークロード管理 API と証明書発行サービスは、待ち受けるアドレスも TLS の条件も違います。デバイスから見ると、ワークロード管理 API は `https://192.168.150.2:443`、証明書発行サービスは `https://192.168.150.1:9443` です。コンテナの中では、ワークロード管理 API は `:443`（外部用）と `:8443`（内部用）、証明書発行サービスは `:9443` で待ち受けます。

ワークロード管理 API は TLS 1.3 だけを受け付け、HTTP は HTTP/1.1 だけです。サーバー証明書は管理サーバーの身元証明書 `spiffe://margo.demo/margo/wfm/flightctl-wfm` で、クライアント証明書（身元証明書）が必須です。

一方で証明書発行サービスは TLS 1.2 以上を受け付けます。まだ身元証明書を持たないデバイスも接続するため、サーバー証明書はインフラ CA が発行した `tls-server.crt` です。クライアント証明書は任意で、提示されれば検証して使います。

通信の要件は、仕様の [Transport](https://docs.margo.org/specification/margo-management-interface/api-requirements-and-security/#transport) と [Minimum TLS Baseline](https://docs.margo.org/specification/identity/tls-requirements/#minimum-tls-baseline) にあります。

## ワークロード管理 API の認証と認可

ワークロード管理 API は、要求を処理する前に、相手がだれで何をしてよいかを確かめます。次の図は、その確認の順番です。どこかで止まると、その時点の応答を返します。

```mermaid
flowchart TD
  req(["要求"]) --> tls{"TLS でクライアントの身元証明書を検証<br/>アンカーにつながり<br/>この管理サーバーの client の形か"}
  tls -->|"いいえ"| drop["接続を拒否"]
  tls -->|"はい"| acc{"受け入れポリシーにあり<br/>status が active で<br/>SPIFFE ID が登録と一致"}
  acc -->|"いいえ"| e403["403 not-authorized"]
  acc -->|"はい"| mnt{"maintenanceMode"}
  mnt -->|"有効"| e503["503（Retry-After: 30）"]
  mnt -->|"無効"| rl{"rateLimitPerMinute を超えた"}
  rl -->|"はい"| e429["429（Retry-After 付き）"]
  rl -->|"いいえ"| ok["各エンドポイントの処理"]
```

各段階で確かめることは次のとおりです。

1. TLS: クライアント証明書を、現在のトラストバンドルのアンカーで検証します。SPIFFE ID が `spiffe://<トラストドメイン>/margo/wfm/<wfm-id>/client/<client-id>` の形でない場合や、別の管理サーバーの名前空間にある場合は、接続を拒否します（仕様の [管理サーバーによる識別](https://docs.margo.org/specification/identity/wfm-identity-profile/#recognition-by-the-wfm)）。
2. 識別: 呼び出し元は、検証した SPIFFE ID から取り出した `client-id` だけで決めます。要求の中身からは取りません（[Identity and Authentication](https://docs.margo.org/specification/margo-management-interface/api-requirements-and-security/#identity-and-authentication)）。
3. 認可: 受け入れポリシーにない、`status` が `active` でない、登録した SPIFFE ID と違う、のどれかなら `403 not-authorized` です。関係が `retired` のときは、詳細メッセージが変わります（[Authorization](https://docs.margo.org/specification/identity/wfm-identity-profile/#authorization)）。
4. メンテナンス: 全体設定の `maintenanceMode` が有効なら `503`（`Retry-After: 30`）を返します（[Retry Semantics](https://docs.margo.org/specification/margo-management-interface/api-requirements-and-security/#retry-semantics)）。
5. 流量制限: `rateLimitPerMinute` を超えたら `429`（`Retry-After` 付き）を返します。クライアントごとの 1 分単位の固定ウィンドウで、`0` なら制限しません（[Retry Semantics](https://docs.margo.org/specification/margo-management-interface/api-requirements-and-security/#retry-semantics)）。

2 番目の規則が特に大切です。要求の本文に別のデバイスの ID を書いても、証明書が示す本人の情報しか扱えません。

## ワークロード管理 API のエンドポイント

ワークロード管理 API のエンドポイントは、Profile、指示書の取得、デプロイ状況、ベンダー拡張の 4 種類です。次の表は、その一覧と、対応する仕様の見出しです。

| メソッド | パス | 目的 | 主な応答 | 仕様 |
|---|---|---|---|---|
| `PUT` | `/api/v1/profile/{workloadTargetId}` | デプロイ先のプロファイルを作成・置換 | `201`、`200`、`400`、`404`、`422` | [Profiles](https://docs.margo.org/specification/margo-management-interface/profiles/#route-and-http-methods) |
| `DELETE` | `/api/v1/profile/{workloadTargetId}` | デプロイ先（とその配下の子デバイス）を削除 | `204`、`404` | [Profiles](https://docs.margo.org/specification/margo-management-interface/profiles/#response-codes) |
| `PUT` | `/api/v1/profile/mapping/{workloadTargetId}` | プロファイルマッピング（参考情報）を作成・置換 | `201`、`200`、`400`、`422` | [Profile Mapping](https://docs.margo.org/specification/margo-management-interface/profile-mapping/#route-and-http-methods) |
| `DELETE` | `/api/v1/profile/mapping/{workloadTargetId}` | プロファイルマッピングを削除 | `204`、`404` | 同上 |
| `GET` | `/api/v1/deployments` | 指示書の一覧（State Manifest）を取得 | `200`、`304`、`406` | [State Manifest](https://docs.margo.org/specification/margo-management-interface/desired-state/#endpoints-state-manifest) |
| `GET` | `/api/v1/deployments/{deploymentId}/{digest}` | ApplicationDeployment YAML を 1 件取得（内容アドレスで不変） | `200`、`304`、`404` | [Individual Deployment YAML](https://docs.margo.org/specification/margo-management-interface/desired-state/#endpoints-individual-deployment-yaml) |
| `GET` | `/api/v1/bundles/{digest}` | デプロイバンドル（gzip tar）を取得 | `200`、`304`、`404` | [Deployment Bundle](https://docs.margo.org/specification/margo-management-interface/desired-state/#endpoints-deployment-bundle) |
| `POST` | `/api/v1/deployments/{deploymentId}/status` | デプロイ状態を報告 | `201`、`200`、`400`、`422` | [Deployment Status](https://docs.margo.org/specification/margo-management-interface/deployment-status/#route-and-http-methods) |
| `GET` | `/api/v1/x-margo-demo-extensions/client-config` | ベンダー拡張: デバイス設定を取得 | `200`、`304`、`403` | [Specification Extensions](https://docs.margo.org/specification/extensibility/specification-extensions/) |

表にないパスは `404`（`about:blank`、"no such endpoint"）、許可されないメソッドは `405` です。

`workloadTargetId` は、アプリの配置先（Workload Target）の ID です。この手引きと UI が「デバイス」「デプロイ先」と呼んでいるものを、仕様ではこう呼びます。値は、自デバイスの ID（例 `edge-01`）か、see-thru gateway の子デバイス `<親>/<子>`（例 `gw-01/sensor-a`）です。see-thru gateway は、自分では管理サーバーと話せない子デバイスに代わって、その Profile を報告するデバイスです（仕様の [See-thru gateways](https://docs.margo.org/specification/margo-management-interface/profiles/#see-thru-gateways)）。

子デバイスの ID を URL に書くときは、区切りの `/` を `%2F` にパーセントエンコードします。たとえば `gw-01/sensor-a` の Profile は、`PUT /api/v1/profile/gw-01%2Fsensor-a` で報告します。こうすると、ID 全体が URL の 1 つの区切りに収まります。管理サーバーは受け取った値をデコードし、`gw-01/sensor-a` として扱います（仕様の [Route Parameters](https://docs.margo.org/specification/margo-management-interface/profiles/#route-parameters)）。指示書の `metadata.workloadTargetId` と状態報告の `workloadTargetId` には、デコードした後の値がそのまま入ります。

`%2F` にせず `/` のまま送った要求（`/api/v1/profile/gw-01/sensor-a`）は、このデモではどのエンドポイントにも当たらない要求として `404`（`about:blank`）にします。仕様はクライアントにエンコードを義務付けているだけで、エンコードしていない要求への応答は決めていません。この `404` はこのデモの解釈です。

### PUT /api/v1/profile/{workloadTargetId}

デバイスの特性（Profile）を報告します。同じ ID で送り直すと、前の内容を丸ごと置き換えます。

新しいデプロイ先なら `201 Created`、既存のプロファイルを置き換えたときは `200 OK` です。ID に使えない文字がある、JSON が壊れている、`characteristics` がない場合は `400 invalid-request` です。特性キーの重複などの意味上の誤りは `422 semantic-error` で、`errors[]` に詳細が入ります。子デバイスの ID なのに親が登録されていなければ、`404 gateway-not-found` です。

本文で必須なのは `characteristics` で、形は仕様の [Characteristic Attributes](https://docs.margo.org/specification/margo-management-interface/profiles/#characteristic-attributes) のとおりです。どの特性を報告するかは、本体の仕様ではなく、デプロイ技術ごとの仕様（[Deployment Technology Specifications Registry](https://docs.margo.org/deployment-technology-specifications/registry)）が決めています。Compose と Helm の仕様は、どちらも CPU、メモリ、ストレージ、周辺機器、インタフェースの報告を求めています。仕様拡張のキー（`x-<名前>-extensions`）は、中身を知らなくても取り込みを失敗させず、そのまま保存します。ただし値はオブジェクトでなければなりません。そのほかの未知の属性は、検証エラーにします。

このデモのクライアントは、`x-margo-demo-extensions.host` に自デバイスの OS、カーネル、ホスト名、アドレスなどを入れます。これは UI の表示用で、配置の判定には使いません。特性の `x-margo-demo/nameplate`（ベンダー、型番、シリアル番号）と `x-margo-demo/services`（OpenTelemetry コレクターの有無）も、このデモが独自に決めたものです。以前の仕様にあった `margo.org/nameplate` と `margo.org/services` は Preview Release 4 で無くなったので、このデモ独自の名前に変えました。

### DELETE /api/v1/profile/{workloadTargetId}

デプロイ先を削除します。see-thru gateway の場合は、配下の子デバイスも消えます。成功すると `204` で、存在しなければ `404 workload-target-not-found` です。

### PUT / DELETE /api/v1/profile/mapping/{workloadTargetId}

プロファイルマッピングは、Profile に添える参考情報です。仕様でもまだ意図を説明した段階のページで、正式な一部ではありません。子デバイスの ID は、Profile と同じく `/` を `%2F` にして書きます。本文は「名前 → `{"key": ..., "property": "$..."}`」の JSON オブジェクトで、`property` は `$` で始まる JSONPath でなければなりません。

作成なら `201`、置換なら `200`、削除なら `204` を返します。JSON が壊れている、ID が不正なときは `400 invalid-request` です。`key` や `property` が足りない・不正なときは `422 semantic-error` です。プロファイルがないとき、または削除するマッピングがないときは `404 workload-target-not-found` です。

### GET /api/v1/deployments（State Manifest）

自分あての指示書一覧（State Manifest）を取ります。ポーリングの中心になるエンドポイントで、ETag による節約の仕組みは[前の節](#指示書一覧をポーリングするetag)で説明したとおりです。

要求の `Accept` は、空、`application/vnd.margo.manifest.v1+json`、`*/*`、`application/*` のいずれかにします。それ以外は `406 server-cannot-generate-response` です。`If-None-Match` が現在の ETag（または `*`）と一致すれば、`304 Not Modified` を返します。

応答の `Content-Type` は `application/vnd.margo.manifest.v1+json`、`Cache-Control` は `private` です。`ETag` は `"sha256:<本文の SHA-256>"` の強い ETag です。本文は RFC 8785（JCS）で正規化した JSON なので、同じ内容なら必ず同じ ETag になります。

```json
{
  "bundle": {"digest": "sha256:...", "mediaType": "application/vnd.margo.bundle.v1+tar+gzip", "sizeBytes": 1234, "url": "/api/v1/bundles/sha256:..."},
  "deployments": [
    {"deploymentId": "<UUID>", "digest": "sha256:...", "sizeBytes": 800, "url": "/api/v1/deployments/<UUID>/sha256:..."}
  ],
  "manifestVersion": 7
}
```

`manifestVersion` は、クライアントごとに 1 から始まって増えていく番号です。デプロイの集合か、いずれかの digest が変わったときだけ増えます。デプロイがないときは、`bundle` が `null`、`deployments` が空配列です。

削除には専用の合図がありません。新しい一覧に載らないことだけで、削除を伝えます。デバイスは、前の一覧にあって新しい一覧にない指示書を片付けます。クライアント側の検証規則は、仕様の [Client Validation Rules](https://docs.margo.org/specification/margo-management-interface/desired-state/#client-validation-rules) にあります。

### GET /api/v1/deployments/{deploymentId}/{digest}

指示書（ApplicationDeployment）の YAML を 1 件取ります。URL に digest が入っているので、同じ URL の中身は二度と変わりません。そのため、強くキャッシュできます。

応答は `Content-Type: application/yaml`、`ETag: "<digest>"`、`Cache-Control: private, max-age=31536000, immutable`、`Vary: Accept-Encoding` です。`Accept-Encoding` に `gzip` があれば、`Content-Encoding: gzip` で圧縮して返します。`If-None-Match` が ETag と一致すれば `304` です。

次の場合は `404 deployment-not-found` です。digest の形が不正、そのクライアントのデプロイでない、そのバージョンの digest でない、内容が digest と合わない、のいずれかです。呼び出し元の範囲外のデプロイにも同じ `404` を返し、ほかのデバイスのデプロイがあるかどうかを漏らしません。

### GET /api/v1/bundles/{digest}

指示書一覧が参照する YAML を、まとめて 1 つの gzip tar で取ります。デプロイが多いデバイスでも、1 回の要求で済みます。

`Content-Type` は `application/vnd.margo.bundle.v1+tar+gzip` です。中身は、指示書一覧が参照する YAML をちょうどすべて含み、ファイル名は `<deploymentId>.yaml` です。キャッシュのヘッダーは個別の YAML と同じですが、圧縮はしません。

そのクライアントに配った最近 50 件以外の digest や、存在しない digest には `404 invalid-bundle` を返します。

### POST /api/v1/deployments/{deploymentId}/status

デプロイ状況（Deployment Status）を報告します。導入の途中でも、終わったあとでも、状態が変わるたびに送ります。

```json
{
  "deploymentId": "<UUID>",
  "workloadTargetId": "edge-01",
  "adoptedManifestVersion": 7,
  "status": {"state": "installed"},
  "components": [{"name": "hello-web", "state": "installed"}]
}
```

`workloadTargetId` は必須で、どの配置先についての報告かを示します（仕様の [Request Body Attributes](https://docs.margo.org/specification/margo-management-interface/deployment-status/#request-body-attributes)）。see-thru gateway が子デバイスの分を報告するときは、`gw-01/sensor-a` のように親から子までを `/` でつないだ ID を書きます。`gw-01/*` と指定されたデプロイでは、ゲートウェイが選んだ子の ID が入ります。子を 1 つも選べなかったときは、このデモではゲートウェイ自身の ID を入れます。

そのデプロイの最初の報告なら `201 Created`、2 回目以降は `200 OK` です。JSON が壊れていると `400 invalid-request` です。

内容がおかしいときは `422 semantic-error` を返します。状態値が不正、`workloadTargetId` がない・形が不正、`deploymentId` がパスと違う、このクライアントのデプロイでない場合が当てはまります。`adoptedManifestVersion` が公開済みの最新値より大きい場合も同じです。`components` に過不足（未知の名前や抜け）がある場合も `422` です。

状態値とエラーコードは[デプロイ状態](deployment-statuses.md)を参照してください。

## 問題詳細（RFC 9457）

エラーのとき、ワークロード管理 API は RFC 9457 の問題詳細を返します。`Content-Type` は `application/problem+json` です（仕様の [Error Responses](https://docs.margo.org/specification/margo-management-interface/api-requirements-and-security/#error-responses)）。

```json
{
  "type": "https://docs.margo.org/specification/problem-types#semantic-error",
  "title": "Semantic Error",
  "status": 422,
  "detail": "Request body includes a semantic error.",
  "instance": "/api/v1/deployments/<UUID>/status",
  "retryable": false,
  "backoffStrategy": "none",
  "errors": [{"field": "components", "message": "missing entry for component hello-web"}]
}
```

`type` は `https://docs.margo.org/specification/problem-types#<種類>` の形です。種類を持たない問題は `about:blank` になります。

`retryable` と `backoffStrategy` は、ステータスで決まります（仕様の [Retry Semantics](https://docs.margo.org/specification/margo-management-interface/api-requirements-and-security/#retry-semantics)）。`429`、`503`、`500` は `retryable: true`、`backoffStrategy: exponential` で、少し待てば成功しうることを示します。`retryAfterSeconds` があれば、`Retry-After` ヘッダーも付けます。そのほかのステータスは `retryable: false`、`backoffStrategy: none` です。

次の表は、ワークロード管理 API で使う問題の種類の一覧です（仕様の [Problem Types](https://docs.margo.org/specification/problem-types/#registry)）。

| `type` の種類 | ステータス | 場面 |
|---|---|---|
| [`not-authorized`](https://docs.margo.org/specification/problem-types/#not-authorized) | 403 | 受け入れポリシーにない、関係が無効 |
| [`invalid-request`](https://docs.margo.org/specification/problem-types/#invalid-request) | 400 | ボディや ID が不正 |
| [`semantic-error`](https://docs.margo.org/specification/problem-types/#semantic-error) | 422 | 意味上の誤り |
| [`gateway-not-found`](https://docs.margo.org/specification/problem-types/#gateway-not-found) | 404 | 子デバイスの親が未登録 |
| [`workload-target-not-found`](https://docs.margo.org/specification/problem-types/#workload-target-not-found) | 404 | デプロイ先・マッピングがない |
| [`server-cannot-generate-response`](https://docs.margo.org/specification/problem-types/#server-cannot-generate-response) | 406 | `Accept` に応えられない |
| [`deployment-not-found`](https://docs.margo.org/specification/problem-types/#deployment-not-found) | 404 | 個別 YAML が見つからない |
| [`invalid-bundle`](https://docs.margo.org/specification/problem-types/#invalid-bundle) | 404 | バンドルが見つからない |
| [`about:blank`](https://docs.margo.org/specification/problem-types/#aboutblank-type-uri) | 404、405、429、503 | 未知のパス、メソッド不可、流量制限、メンテナンス |

## 証明書発行サービスのエンドポイント

証明書発行サービスは、デバイスが管理サーバーを信頼し、管理サーバーに信頼されるようになるまでを受け持ちます。エンドポイントは 3 つです。

`GET /.well-known/margo` はディスカバリ文書を返します（仕様の [Discovery Document Endpoint](https://docs.margo.org/specification/identity/trust-bundle-and-discovery/#discovery-document-endpoint)）。応答は `200` か `304` です。

`GET /.well-known/spiffe/bundle.json` は、SPIFFE トラストバンドル（JSON Web Key Set 形式の鍵セット）を返します（[Trust Bundle Retrieval Endpoint](https://docs.margo.org/specification/identity/trust-bundle-and-discovery/#trust-bundle-retrieval-endpoint)）。応答は `200`、`304`、`404` です。

`POST /enroll/v1/svid` は、PKCS#10 形式の証明書の発行申請を受け取って、身元証明書を返します。enrolled モードで使います。仕様の [証明書の発行申請による発行](https://docs.margo.org/specification/identity/credential-provisioning/#issuance-by-csr) にあたりますが、送り方はこのデモ独自です。応答は `201`、`400`、`401`、`403`、`409`、`429` です。

### GET /.well-known/margo

ディスカバリ文書は、デバイスが最初に読む文書です。トラストドメインの名前と、トラストバンドルの取得先が入っています。

```json
{"trustDomain": "margo.demo", "trustBundleUri": "https://192.168.150.1:9443/.well-known/spiffe/bundle.json"}
```

### GET /.well-known/spiffe/bundle.json

トラストバンドルは、デバイスが管理サーバーの証明書を検証するときに使う CA 証明書の束です。

```json
{
  "spiffe_sequence": 4,
  "spiffe_refresh_hint": 300,
  "keys": [{"kty": "EC", "crv": "P-256", "x": "...", "y": "...", "use": "x509-svid", "x5c": ["<DER の Base64>"]}]
}
```

トラストアンカーのローテーション中は、新旧 2 つのアンカーが入ります。デバイスがどちらの証明書も検証できるようにするためです。アンカーがないときは `404 spiffe-bundle-not-found` です（仕様の [spiffe-bundle-not-found](https://docs.margo.org/specification/problem-types/#spiffe-bundle-not-found)）。

デバイスが身元証明書を提示してバンドルを取ると、Gateway はそのクライアントが見たバンドルの番号を記録します。ローテーションの際に、新しいバンドルが全台に行き渡ったかを確かめるためです。

ディスカバリ文書とバンドルの応答ヘッダーは共通です。`Content-Type` は `application/json`、`ETag` は `"sha256:<本文の SHA-256>"`、`Cache-Control` は `no-cache` です。`If-None-Match` が一致すれば `304` を返します。

### POST /enroll/v1/svid

デバイスが証明書の発行申請を送り、身元証明書を受け取るエンドポイントです。登録を自動化する手順は、仕様ではまだ決まっていません（[Lifecycle Vocabulary の Future work](https://docs.margo.org/specification/identity/identity-lifecycle/#lifecycle-vocabulary)）。そこで、仕様の [証明書の発行申請による発行](https://docs.margo.org/specification/identity/credential-provisioning/#issuance-by-csr) を自動化するために、このデモが独自に用意しました。

要求の `Content-Type` は `application/pkcs10` です。これはクライアントが送る値で、サーバーは確かめません。

本人であることの示し方は、場面によって 3 通りあります。次の図は、TLS で提示された証明書によって認証の方法が分かれる様子です。

```mermaid
flowchart LR
  q{"TLS で提示された証明書"} -->|"なし"| tok["Bearer トークンで認証<br/>（初回）"]
  q -->|"この管理サーバーの身元証明書"| ren["現在の身元証明書で認証<br/>（更新）"]
  q -->|"信頼するメーカーの出荷時証明書"| ztp["受け入れ予約を確認<br/>（ゼロタッチ登録）"]
  tok --> sign["証明書の発行申請に署名<br/>201 とチェーン"]
  ren --> sign
  ztp --> sign
```

初回は `Authorization: Bearer <一回限りの登録トークン>` を付けます。更新のときは `Authorization` を省き、現在の身元証明書を TLS で提示します。ゼロタッチ登録の初回も `Authorization` を省き、メーカーの出荷時証明書（Initial Device Identifier。工場で入れる証明書）を TLS で提示します。ゼロタッチ登録は standalone モードの独自拡張です。

成功すると `201` を返し、`Content-Type: application/pem-certificate-chain` で証明書チェーン（リーフ + 発行 CA）を返します。SPIFFE ID は発行側が決め、証明書の発行申請に書かれた SAN は無視します。デバイスが勝手に別の名前を名乗れないようにするためです。ゼロタッチ登録は [ゼロタッチ登録でデバイスを加える](../using/zero-touch-onboarding.md) を参照してください。

次の表は、失敗したときのステータスと問題の種類の一覧です。

| ステータス | `type` の種類 | 条件 |
|---|---|---|
| `400` | `invalid-csr` | 証明書の発行申請が読めない、署名が不正、鍵の種類・長さが許可外（ECDSA P-256/P-384、Ed25519、RSA 3072 ビット以上だけ許可。仕様の [Cryptographic Requirements](https://docs.margo.org/specification/identity/svids/#cryptographic-requirements)） |
| `401` | `not-authenticated` | 提示した身元証明書が無効、トークンが不明か使用済み、どちらもない |
| `401` | `not-authenticated`（ゼロタッチ登録） | 提示した証明書が身元証明書でも、信頼するメーカーの出荷時証明書でもない |
| `403` | `not-authorized` | 身元証明書のクライアントが受け入れポリシーにない、クライアントが無効 |
| `403` | `device-not-claimed` | 正しい出荷時証明書だが、運用者が受け入れ予約していない（ゼロタッチ登録） |
| `405` | `method-not-allowed` | `POST` 以外（`Allow: POST`） |
| `409` | `acquisition-mode-mismatch` | クライアントが `installed` モード |
| `409` | `client-id-conflict` / `not-supported` | ゼロタッチ登録で、予約した名前を別のデバイスが使っている / flightctl モード |
| `429` | `too-many-requests` | 送信元 IP ごとに 1 分 30 回を超えた |
| `500` | `internal-error` | 内部エラー |

## ベンダー拡張 x-margo-demo-extensions

Margo の文書だけでは運べない設定もあります。ポーリング、ダウンタイム、子デバイス、テレメトリ送信、身元証明書の更新などです。この拡張は、それらを認証済みのクライアントに渡すためのものです。仕様の拡張規則（[Specification Extensions](https://docs.margo.org/specification/extensibility/specification-extensions/)）に従い、`x-<名前>-extensions` の形のキーを使います。

使うのは standalone モードのクライアントです。flightctl モードのデバイスには Margo 管理クライアントがないので、使いません。

### GET /api/v1/x-margo-demo-extensions/client-config

デバイスごとの設定をまとめて取ります。認証はワークロード管理 API と同じで、相互 TLS と受け入れポリシーで確かめます。未知のクライアントには `403 not-authorized` を返します。

応答は `Content-Type: application/json`、`ETag: "sha256:<本文の SHA-256>"`、`Cache-Control: private, no-cache` です。指示書一覧と同じく、`If-None-Match` が一致すれば `304` を返します。そのため、クライアントは設定の変化を安く確かめられます。

本文（`ClientConfigExt`）の例は次のとおりです。

```json
{
  "settings": {
    "pollingIntervalSeconds": 15,
    "pollingWindows": [{"start": "08:00", "end": "18:00"}],
    "downtime": [{"start": "2026-12-11T01:00:00Z", "end": "2026-12-11T03:00:00Z", "reason": "maintenance"}],
    "declaredPeripherals": [],
    "declaredInterfaces": [],
    "children": [{"id": "sensor-a", "vendor": "Northstar Industrial Devices", "model": "NS-IO-200", "serial": "NSA-0001",
                  "cores": 2, "memoryGiB": 2, "storageGiB": 16, "reachable": true,
                  "peripherals": [{"type": "camera", "manufacturer": "Basler"}]}],
    "gatewayHostsWorkloads": false
  },
  "acquisitionMode": "enrolled",
  "renewAfter": "2026-12-11T09:00:00Z",
  "svidChain": "-----BEGIN CERTIFICATE-----...",
  "observability": {
    "export": false,
    "collectorConfig": "<デバイスの OTEL コレクター設定 YAML>",
    "kubernetes": {
      "chart": "192.168.150.1:5050/margo/platform/charts/margo-otel-k8s:0.1.1",
      "namespace": "margo-observability",
      "values": {"image": "...", "config": "...", "revision": "<16 桁の16進>", "deviceId": "edge-02"}
    }
  }
}
```

例の値は、形を示すためのものです。各フィールドの意味は次の表のとおりです。

| フィールド | 内容 |
|---|---|
| `settings` | `ClientSettings`（[設定リファレンス](configuration.md#clientsettings)） |
| `acquisitionMode` | `installed` または `enrolled` |
| `role` | クライアントの役割（`device` / `gateway`）。ゼロタッチ登録のデバイスは、これで自分の役割を知ります |
| `renewAfter` | この時刻より前に発行された身元証明書は更新が必要 |
| `svidChain` | 最後に発行した証明書チェーン（公開情報）。手動の発行申請で署名したチェーンの受け渡しに使います |
| `observability.export` | 中央コレクターへの送信を許可しているか |
| `observability.collectorConfig` | デバイスの OTEL コレクター設定 |
| `observability.kubernetes` | ラベル `margo.org/k8s=true` のデバイスだけ。クラスター内コレクターの Helm チャートと値 |
