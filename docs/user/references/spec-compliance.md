**日本語** | [English](spec-compliance.en.md)

# Margo 仕様要件と実装の対応

この章は、Margo 仕様の要件ごとに、このデモのどこで実装し、どう確かめたかを示す対応表です。「このデモは本当に仕様どおりなのか」を確かめたい人や、仕様の一節がコードのどこに当たるかを探す人に向けています。

対象の仕様は Preview Release 4 です。`references/specification`（コミット `21f6129`、2026-12-15）にある文書群で、Workload Management API 1.0.0-rc.4、Trust Bundle API 1.0.0-rc.4 と、pre-draft の文書を含みます。Preview Release 4 では、Compose と Helm に固有の要件が本体から切り出され、デプロイ技術ごとの仕様になりました（[Deployment Technology Specifications Registry](https://docs.margo.org/deployment-technology-specifications/registry)）。この 2 つも対象で、`references/deployment-specification-compose`（コミット `86b0f84`）と `references/deployment-specification-helm`（コミット `37de1f2`）に取得します。どちらも仕様の版は 1.0.0-rc.4 です。表の「仕様」の列が github.com を指している行は、この 2 つの仕様の要件です。検証の方法は、自動の検査（`go test`、UI の適合性チェック）か、このデモの実機での確認のどちらかです。表に出てくる `tls-1` などの ID は、45 件ある適合性チェックの ID で、[適合性チェックリファレンス](conformance-checks.md)で意味を引けます。

このデモには 2 つのモードがあります。standalone は Margo 仕様を完全に再現するリファレンス構成、flightctl は既存のソフトウェア（flightctl）を Margo 仕様に準拠させる構成です。両者で仕様との関係がどう違うかは、最後の[デプロイモードと仕様の関係](#デプロイモードと仕様の関係)で説明します。

## 全体像

対応表に入る前に、仕様の各領域がデモのどこに現れるかを 1 枚の図で見ておきます。アプリ開発者が作ったパッケージが、レジストリと管理サーバー（Workload Fleet Manager）を通ってデバイスに届くまでの流れです。

```mermaid
flowchart LR
  subgraph dev["アプリ開発者"]
    pkg["Application Package<br/>（margo.yaml と部品）"]
  end
  reg["Application Registry<br/>（OCI レジストリ）"]
  subgraph wfm["管理サーバー（margo-gateway）"]
    cat["カタログと配置の判定"]
    wm["ワークロード管理 API"]
    mis["証明書発行サービス（識別情報）"]
  end
  subgraph device["デバイス"]
    cli["管理クライアント"]
    otel["OTEL コレクター"]
  end
  pkg -->|"push"| reg
  reg -->|"取得・検証"| cat
  cat --> wm
  cli <-->|"Profile・State Manifest・状態"| wm
  cli <-->|"トラストバンドル・身元証明書"| mis
  cli -->|"部品の取得"| reg
  otel -->|"許可したときだけ"| central["中央コレクター"]
```

図の左から順に、仕様の領域とこの章の節が対応しています。

- アプリの記述とパッケージは、`src/pkg/margo/validate.go`、`src/pkg/oci`、カタログが担います（[Application Description・Package・Registry](#application-description--application-package--registry)）。
- 配置の判定は、`src/pkg/margo/match.go` と `EvaluatePlacement` です（[配置（Placement）](#配置placement)）。
- 管理サーバー側のワークロード管理 API（Workload Management API）は、`src/internal/gateway/wfmapi.go` です（[Workload Management API](#workload-management-api管理サーバー側--gateway)）。
- デバイス側の管理クライアント（Workload Fleet Manager Client）は、`src/internal/client` です（[管理クライアント](#管理クライアントデバイス側)）。
- 識別情報は、`src/pkg/spiffe`、`identity.go`、`mis.go` です（[Identity](#identitymargo-の認証認可フレームワーク)）。
- 可観測性は、デバイスの OTEL コレクターと `margo-otel-k8s` です（[可観測性](#可観測性)）。

以降の対応表は、どれも同じ読み方をします。「要件」は仕様が求めることの要約、「仕様」は公式ドキュメント（[docs.margo.org](https://docs.margo.org/)）の該当する見出しへのリンクです。「実装」は関数名やファイル名、「検証」はそれをどう確かめたかです。

## Application Description / Application Package / Registry

アプリを配るには、まずアプリを正しく記述し、決まった形で包み、レジストリに置く必要があります。この節の要件は、アプリケーション記述（`margo.yaml`）の検証と、アプリケーションパッケージ（Application Package）とレジストリの扱いです。

検証の多くは `go test` で、仕様に載っている正しい例と誤った例を使っています。

| 要件 | 仕様 | 実装 | 検証 |
|---|---|---|---|
| Application Description の構造、必須属性、id・revision・timeout・email の形、`apiVersion` v1 | [Top-level Attributes](https://docs.margo.org/specification/applications/application-description/#top-level-attributes) | `pkg/margo/validate.go` `ParseApplicationDescription` | 仕様の正しい例 2 件を受理し、誤った例を拒否（`go test`） |
| 条件式の演算子ごとの規則（values・property・itemSelector の要否、型の一致、単一の数値） | [Match expression rules](https://docs.margo.org/specification/applications/application-description/#match-expression-rules) | `validateMatchExpression` | 同上 |
| parameters の targets が実在するコンポーネントを指すこと、configuration の parameter・schema の参照 | [Parameter Attributes](https://docs.margo.org/specification/applications/application-description/#parameter-attributes)、[Configuration Attributes](https://docs.margo.org/specification/applications/application-description/#configuration-attributes) | 同上 | 同上 |
| 値の検証（Text、Boolean、Integer、Double、Select、allowEmpty、min/max、precision、regex、multiselect）。値がなければデプロイ仕様から省く | [Schema Attributes](https://docs.margo.org/specification/applications/application-description/#schema-attributes) | `CoerceAndValidate`、`buildParameters` | ウィザードと API で `422` と項目ごとのエラー |
| immutable の設定はインストール後に変えられない | [Setting Attributes](https://docs.margo.org/specification/applications/application-description/#setting-attributes) | `buildParameters(prev)` と UI のロック | 実機で `422` を確認 |
| 管理サーバー向けの拡張は無視して伝えない。デバイス向けの拡張（deploymentProfile・component）は伝える | [Specification extensions](https://docs.margo.org/specification/applications/application-description/#specification-extensions) | `WFMExtensions` / `Extensions` inline | Line Monitor のサンプル |
| Registry: タグ一覧（n/last）、マニフェスト、blob、digest の検証 | [List Margo Application Package Versions](https://docs.margo.org/specification/applications/application-registry/#list-margo-application-package-versions) | `pkg/oci`、`RegisterPackage` | インタフェースモニターの registry チャネル |
| マニフェストの artifactType、空の config、Margo のメディアタイプ、タグ = `metadata.version` | [Application Package Manifest](https://docs.margo.org/specification/applications/application-registry/#application-package-manifest)、[Margo-Specific Media Types](https://docs.margo.org/specification/applications/application-registry/#margo-specific-media-types) | `fetchVersion` | 合わなければ登録を拒否 |
| アプリ開発者の push の手順 | [Uploading an Application Package](https://docs.margo.org/specification/applications/application-registry/#uploading-an-application-package) | `PublishPackage`（UI / `margo-gateway publish`） | サンプルの公開 |
| Compose Archive: artifactType、単一レイヤー、アノテーション、最上位ディレクトリが 1 つ、`compose.yaml`、パスとリンクの安全性、setuid の除去、展開前の digest 検証 | [Compose Archive Structure](https://github.com/margo/deployment-specification-compose/blob/pre-draft/specification/applications/application-registry.md#compose-archive-structure)、[Security Constraints](https://github.com/margo/deployment-specification-compose/blob/pre-draft/specification/applications/application-registry.md#security-constraints)、[Integrity Verification](https://github.com/margo/deployment-specification-compose/blob/pre-draft/specification/applications/application-registry.md#integrity-verification) | `FetchComposeComponent`、`ValidateComposeArchive`（管理サーバーとデバイスの両方） | `push-compose` で作成・検証 |
| Helm（Chart API v2、hooks・lookup・CRD を使わない） | [Special Constraints（Helm）](https://github.com/margo/deployment-specification-helm/blob/pre-draft/README.md#special-constraints)、[Workload Target Requirements Supplemental Material（Helm）](https://github.com/margo/deployment-specification-helm/blob/pre-draft/specification/margo-workload-targets/workload-target-requirements.md) | サンプルの chart。standalone はクライアントの `helm upgrade --install`、flightctl は flightctl の Helm アプリ（どちらも MicroShift） | edge-02 で `installed`（両モード） |

## UI での体験

仕様は API を決めるものなので、画面については何も言いません。それでもこのデモでは、仕様の考え方を画面で体験できるようにしています。

指示書（ApplicationDeployment）は、デプロイ画面のフォームと YAML を切り替えて作れます（仕様の [ApplicationDeployment YAML Definition](https://docs.margo.org/specification/margo-management-interface/desired-state/#applicationdeployment-yaml-definition)）。プレビューは `POST /wfm/v1/deployments`（`dryRun`）、YAML の解釈は `POST /wfm/v1/deployments/yaml`（parse / preview / create）でします。

[Workload Management API](https://docs.margo.org/specification/margo-management-interface/workload-management-api-1.0.0-rc.4/) 全般は、API プレイグラウンド（`POST /wfm/v1/playground`）で試せます。仮想クライアント `ui-playground` の身元証明書（SPIFFE Verifiable Identity Document）のほか、証明書なし、他の管理サーバーの身元証明書、不正な CA の身元証明書の 4 通りで、本物の相互 TLS の要求を送ります。

全領域の案内役は、Margo 仕様ツアーと、各画面の「Margo 仕様のポイント」です。ツアーは [margo.org のユーザーストーリー](https://margo.org/about/#interoperability) 11 項目と、仕様の全領域 29 項目の、合わせて 40 項目です。

## 配置（Placement）

配置とは、アプリをどのデバイスに入れてよいかの判定です。アプリケーション記述には、アプリが必要とするデバイスの条件（配置制約）を書けます。仕様は、この条件の評価方法と、評価する場所を定めています。

まず、`deploymentProfile.key` は Exists で評価します。つまり、キーがあるかどうかだけでデプロイ技術を判定します（[DeploymentProfile Attributes](https://docs.margo.org/specification/applications/application-description/#deploymentprofile-attributes)）。実装は `EvaluatePlacement` で、ウィザードと API が `422` を返すことで確かめています。

次に、条件式の組み合わせ方です。ルールセット同士は OR、式同士は AND で結びます。すべての演算子、ContainsAll・ContainsAny の itemSelector、JSON Pointer に対応します。オブジェクト配列への In は false で、大文字と小文字は区別します（[PlacementConstraints Attributes](https://docs.margo.org/specification/applications/application-description/#placementconstraints-attributes)、[Object Array Item Matching](https://docs.margo.org/specification/applications/application-description/#object-array-item-matching)）。実装は `pkg/margo/match.go` で、`go test` の 12 ケースで確かめています。

最後に、デバイスもデプロイ前に配置制約を評価します（[ApplicationDeployment の PlacementConstraints Attributes](https://docs.margo.org/specification/margo-management-interface/desired-state/#placementconstraints-attributes)）。管理サーバーの判定をすり抜けた指示書が届いても、デバイスが自分で断れるようにするためです。

standalone では、クライアントの `Runtime.Adopt` が `PLACEMENT_CONSTRAINTS_NOT_SATISFIED` を報告します。flightctl では、管理クライアント役の flightctl アダプターが flightctl への適用を保留し、同じコードを報告します（`SyncClient`、`adaptDevice`）。どちらも、強制デプロイで確かめています（両モード）。

## Workload Management API（管理サーバー側 = Gateway）

ワークロード管理 API は、管理サーバーとデバイスが話すための唯一の窓口です。この節の要件は、Gateway がサーバーとして守るべきことです。通信の方式、相手の確かめ方、各エンドポイントの応答、エラーの形が含まれます。

最後の列は、その要件を確かめる適合性チェックの ID です。UI の適合性チェックを実行すると、同じ ID で結果が表示されます。

| 要件 | 仕様 | 実装 | 検証（適合性チェックの ID） |
|---|---|---|---|
| HTTP/1.1、ポート 443、相互 TLS（TLS 1.3 が既定、1.2 への後退は無効） | [Transport](https://docs.margo.org/specification/margo-management-interface/api-requirements-and-security/#transport)、[Minimum TLS Baseline](https://docs.margo.org/specification/identity/tls-requirements/#minimum-tls-baseline) | `serveWFM`（`:443`、専用アドレス 192.168.150.2） | `tls-1`、`tls-2` |
| 身元証明書の検証（URI SAN 1 個、cA=false、keyCertSign なし、チェーン 6 枚・64 KiB まで、バンドルへのつながり）。管理サーバーの名前空間の client の形だけを受け入れる | [身元証明書の検証](https://docs.margo.org/specification/identity/svids/#x509-svid-validation)、[管理サーバーによる識別](https://docs.margo.org/specification/identity/wfm-identity-profile/#recognition-by-the-wfm) | `spiffe.VerifySVID`、`wfmTLSConfig` | `tls-3`、`tls-4` |
| 呼び出し元は SPIFFE ID だけから決め、そのクライアントの範囲に限る | [Identity and Authentication](https://docs.margo.org/specification/margo-management-interface/api-requirements-and-security/#identity-and-authentication) | `wfmHandler` | `ds-8`、`ds-10`（範囲外は同じ `404`） |
| 受け入れポリシー、retire で `403 not-authorized` | [Authorization](https://docs.margo.org/specification/identity/wfm-identity-profile/#authorization) | `ClientRecord.Status` | `authz-1`、`authz-2` |
| Profile の `PUT` は 201/200（丸ごと置換）、`DELETE` は 204/404（`workload-target-not-found`）、400/422、キーの重複、子より親が先（`404 gateway-not-found`）、拡張の無視。子の ID は `/` を `%2F` にした 1 つの区切りで受け取り、デコードして登録する | [Profiles](https://docs.margo.org/specification/margo-management-interface/profiles/#response-codes)、[Route Parameters](https://docs.margo.org/specification/margo-management-interface/profiles/#route-parameters)、[See-thru gateways](https://docs.margo.org/specification/margo-management-interface/profiles/#see-thru-gateways) | `handleProfile`、`margo.ParseProfile` | `prof-1`〜`prof-9` |
| Profile mapping（意図を示すページ） | [Profile Mapping](https://docs.margo.org/specification/margo-management-interface/profile-mapping/#route-and-http-methods) | `handleMapping` | `map-1` |
| State Manifest: クライアントごとに 1 から増える `manifestVersion`、デプロイがなければ `bundle=null`、JCS、強い ETag、`Cache-Control: private`、`304`、`406` | [State Manifest](https://docs.margo.org/specification/margo-management-interface/desired-state/#endpoints-state-manifest)、[Protocol: ETag and Caching](https://docs.margo.org/specification/margo-management-interface/desired-state/#protocol-etag-and-caching) | `recomputeManifestLocked`、`handleManifest` | `ds-1`〜`ds-6` |
| 個別 YAML / バンドル: 内容アドレス、ETag = ダイジェスト、immutable のキャッシュ、Vary、gzip、404 の問題の種類 | [Individual Deployment YAML](https://docs.margo.org/specification/margo-management-interface/desired-state/#endpoints-individual-deployment-yaml)、[Deployment Bundle](https://docs.margo.org/specification/margo-management-interface/desired-state/#endpoints-deployment-bundle)、[Protocol: Digest](https://docs.margo.org/specification/margo-management-interface/desired-state/#protocol-digest) | `handleDeploymentYAML`、`handleBundle`、`BuildBundle`（決定的な tar.gz） | `ds-7`〜`ds-10` |
| 指示書の `metadata.workloadTargetId` は、Profile を報告したルートの値（デコード後、階層を含む）と同じにする | [Route Parameters](https://docs.margo.org/specification/margo-management-interface/profiles/#route-parameters)、[Metadata Attributes](https://docs.margo.org/specification/margo-management-interface/desired-state/#metadata-attributes) | `CreateDeployment`、`resolveTarget` | `ds-12` |
| 削除は State Manifest から外すことだけで伝える | [Individual Deployment YAML の Response Codes](https://docs.margo.org/specification/margo-management-interface/desired-state/#response-codes-1) | `DeleteDeployment` | `ds-11`、実機で removing→removed |
| Deployment Status: 201/200、400/422、必須の `workloadTargetId`、components の網羅、状態の列挙、`adoptedManifestVersion` | [Deployment Status](https://docs.margo.org/specification/margo-management-interface/deployment-status/#request-body-attributes) | `handleStatus`、`ValidateStatus` | `st-1`〜`st-5`、`st-7` |
| 状態の集約（failed > removing > installing > pending > removed > installed） | [Status Attributes](https://docs.margo.org/specification/margo-management-interface/deployment-status/#status-attributes) | `AggregateState` | `st-6` |
| RFC 9457 の問題詳細と、Margo の問題の種類の URI | [Error Responses](https://docs.margo.org/specification/margo-management-interface/api-requirements-and-security/#error-responses)、[Problem Types](https://docs.margo.org/specification/problem-types/#registry) | `margo.NewProblem` | 各チェック |
| 再試行: 429/503 に Retry-After・retryable・exponential、それ以外は none | [Retry Semantics](https://docs.margo.org/specification/margo-management-interface/api-requirements-and-security/#retry-semantics) | `NewProblem`、流量制限、メンテナンス | `retry-1`、`retry-2` |

## 管理クライアント（デバイス側）

この節は、デバイス側で管理クライアントが守るべき要件です。対象は standalone モードのデバイス上の Margo 管理クライアント（`src/internal/client`）の実装です。

flightctl モードではデバイスに管理クライアントを置きません。Gateway の flightctl アダプターが、クライアントの役割（Profile と Deployment Status）を担います（[デプロイモードと仕様の関係](#デプロイモードと仕様の関係)）。

クライアントの要件の中心は、相手を信じる根拠をどう保つかと、指示書一覧（State Manifest）をどう安全に受け取るかです。表は、ほぼその順に並んでいます。

| 要件 | 仕様 | 実装 |
|---|---|---|
| 初期信頼アンカーでディスカバリとバンドルを HTTPS で取得（初めて接続した相手をそのまま信じる方式は使わない。https だけ、同じオリジン、trustDomain の照合） | [Initial Trust Bootstrap](https://docs.margo.org/specification/identity/tls-requirements/#initial-trust-bootstrap)、[Discovery Document Endpoint](https://docs.margo.org/specification/identity/trust-bundle-and-discovery/#discovery-document-endpoint) | `fetchBundle` |
| 静的なトラストバンドル（`/etc/margo/trust-bundle.json`）の受け入れと、取得したバンドルの手元への保存（オフラインでの検証用） | [Bundle Contents and Distribution](https://docs.margo.org/specification/identity/trust-bundle-and-discovery/#bundle-contents-and-distribution) | `loadStaticBundle`、`acceptBundle` |
| バンドルは置き換える（足し合わせない）、アンカーがなければ拒否、sequence の後退・欠落を記録 | [Selecting and Refreshing the Bundle](https://docs.margo.org/specification/identity/trust-bundle-and-discovery/#selecting-and-refreshing-the-bundle) | `acceptBundle` |
| 更新の間隔 = min(`spiffe_refresh_hint`, 運用の上限)、90〜100% のランダム化、失敗時はランダム化した指数バックオフ（上限 = 更新間隔）、HTTP キャッシュで更新を遅らせない、オフラインから戻ったらすぐ更新 | [Selecting and Refreshing the Bundle](https://docs.margo.org/specification/identity/trust-bundle-and-discovery/#selecting-and-refreshing-the-bundle) | `refreshBundle`、`refreshInterval`、`Run` |
| バンドルを最後に受け入れた時刻を記録し、しきい値を超えたら運用者に知らせる（セキュリティログとメトリクス `trust_bundle_stale`）。手元のバンドルでの検証は続ける | [Selecting and Refreshing the Bundle](https://docs.margo.org/specification/identity/trust-bundle-and-discovery/#selecting-and-refreshing-the-bundle) | `checkBundleAge` |
| 管理サーバーの SPIFFE ID を自分の身元証明書から導いて検証する（DNS 名ではなく） | [管理クライアントによる識別](https://docs.margo.org/specification/identity/wfm-identity-profile/#recognition-by-the-wfm-client) | `wfmClient` |
| If-None-Match、`manifestVersion` の厳密な増加（後退はセキュリティイベント）、ETag = 本文のダイジェスト、全ダイジェストの検証、失敗時は前の状態を保つ、version と ETag の保存 | [Client Validation Rules](https://docs.margo.org/specification/margo-management-interface/desired-state/#client-validation-rules) | `poll`、`fetchDeployments` |
| 初回や大きな更新はバンドル、差分は個別に取得 | [Deployment Workflow](https://docs.margo.org/specification/margo-management-interface/desired-state/#deployment-workflow) | `fetchDeployments` |
| 変化ごとの状態報告と、`adoptedManifestVersion` の意味 | [Adopted Manifest Version](https://docs.margo.org/specification/margo-management-interface/deployment-status/#adopted-manifest-version) | `reconcile`、`reportStatuses` |
| エラーの `source`（コンポーネント名、`metadata.name`、gateway の ID） | [Error Attributes](https://docs.margo.org/specification/margo-management-interface/deployment-status/#error-attributes) | `Runtime.Observe` |
| Profile で報告する特性: 対応するデプロイ技術のキーと、Compose・Helm の仕様が求める CPU、メモリ、ストレージ、周辺機器、インタフェース | [Compose Profile Characteristics](https://github.com/margo/deployment-specification-compose/blob/pre-draft/specification/margo-management-interface/compose-profile-characteristics.md)、[Helm Profile Characteristics](https://github.com/margo/deployment-specification-helm/blob/pre-draft/specification/margo-management-interface/helm-profile-characteristics.md) | `hostCharacteristics`、`childCharacteristics`（flightctl モードは `adapterProfile`） |
| see-thru gateway: 自分→子の順で Profile、子の ID はルートで `/` を `%2F` にエンコード、子の削除、指定配置と自律配置、状態報告の `workloadTargetId` に子の階層つきの ID、予約コード 101（未知の子）・102（到達不能）。自律配置に対応しているので 103 は出ない | [How a see-thru gateway reports profiles](https://docs.margo.org/specification/margo-management-interface/profiles/#how-a-see-thru-gateway-reports-profiles)、[Reserved codes](https://docs.margo.org/specification/margo-management-interface/deployment-status/#reserved-codes-for-gateway-generated-errors) | `profiles`、`reportProfiles`（`margo.TargetRouteParam`）、`Runtime.Adopt`、`Runtime.Observe` |
| wait と timeout（子デバイスでも順に wait し、タイムアウトで failed） | [Application Description Property Handling（Compose）](https://github.com/margo/deployment-specification-compose/blob/pre-draft/specification/applications/application-description.md#application-description-property-handling) | `applyChild`、`componentState` |
| 長い停止期間への対応（ポーリング間隔・時間帯・ダウンタイムの期間、ダウンタイム中のエラーを無視） | [Extended Workload Fleet Manager Client Downtime](https://docs.margo.org/specification/margo-management-interface/api-requirements-and-security/#extended-wfm-client-downtime) | `Run`、`inDowntime`、`inPollingWindow` |
| 識別情報に障害があってもワークロードを止めない | [Identity Failure and Deployed Workloads](https://docs.margo.org/specification/identity/wfm-identity-profile/#identity-failure-and-deployed-workloads) | 通信エラーはログだけ |
| 管理クライアント自身の可観測性データを OTLP で送る | [管理クライアントの可観測性の要件](https://docs.margo.org/specification/observability/collecting-workload-observability-data/#workload-fleet-management-client-observability-requirements) | `metricsLoop` |

## Identity（Margo の認証・認可フレームワーク）

この節は、仕様の Margo の認証・認可フレームワーク（Margo Identity and Authorization Framework）と、管理サーバーの身元確認プロファイルにあたります。識別情報の要件は、誰が誰であるかを証明書で保証するしくみです。SPIFFE ID の形、鍵と証明書の作り方、身元証明書の受け渡し、トラストアンカーのローテーションが含まれます。

背景の説明は[証明書アーキテクチャ](certificate-architecture.md)にあります。この表は、その説明が仕様のどの要件に当たるかを引くためのものです。

| 要件 | 仕様 | 実装 |
|---|---|---|
| SPIFFE ID の形 `.../margo/wfm/<wfm-id>` と `.../client/<client-id>`、セグメントの規則 | [Identity Representation](https://docs.margo.org/specification/identity/wfm-identity-profile/#identity-representation) | `pkg/spiffe` |
| ECDSA P-256 / SHA-256、中間 CA をチェーンで提示 | [Cryptographic Requirements](https://docs.margo.org/specification/identity/svids/#cryptographic-requirements) | `NewRootCA`、`NewIntermediate`、`IssueSVID` |
| ディスカバリ文書（trustDomain、trustBundleUri）と SPIFFE バンドル（JSON Web Key Set 形式の鍵セット、x509-svid、x5c） | [Discovery Document Endpoint](https://docs.margo.org/specification/identity/trust-bundle-and-discovery/#discovery-document-endpoint)、[Trust Bundle Retrieval Endpoint](https://docs.margo.org/specification/identity/trust-bundle-and-discovery/#trust-bundle-retrieval-endpoint) | `serveMIS`、`NewBundle` |
| 受け入れポリシーの明示的な一覧、retire、身元証明書の再発行 | [Authorization](https://docs.margo.org/specification/identity/wfm-identity-profile/#authorization)、[Operator Revocation Playbook](https://docs.margo.org/specification/identity/identity-lifecycle/#operator-revocation-playbook) | `ClientRecord`、UI |
| 取得モード: クライアントは **installed と enrolled の両方を実装し、enrolled を推奨**。デモのデバイスは enrolled だけを使います（standalone での installed への切り替えは `409`、flightctl モードのデバイスは Margo の資格情報を持ちません） | [Declaring Acquisition Modes](https://docs.margo.org/specification/identity/credential-provisioning/#declaring-acquisition-modes) | `internal/client/identity.go`（冒頭のコメントが製品ドキュメント相当の宣言）、UI「Identity › Credential acquisition」 |
| enrolled: デバイスで ECDSA P-256 鍵を作る（crypto/rand、PKCS#8 PEM、`/var/lib/margo/identity/svid.key` 0600、ディレクトリ 0700）。鍵はデバイスの外に出ない | [Key Handling](https://docs.margo.org/specification/identity/credential-provisioning/#key-handling) | `deviceKey` |
| PKCS#10 形式の証明書の発行申請（Certificate Signing Request）を出力する（`/var/lib/margo/identity/svid.csr`）。発行申請の SAN は参考扱いで、SPIFFE ID は発行側が決める | [Interchange Formats](https://docs.margo.org/specification/identity/credential-provisioning/#interchange-formats)、[証明書の発行申請による発行](https://docs.margo.org/specification/identity/credential-provisioning/#issuance-by-csr) | `NewCSR`、`EnrollCSR`（発行申請の SAN を無視してイベントに記録） |
| 発行申請の往復の自動化: 証明書発行サービス（Margo Identity Service）の `POST /enroll/v1/svid`（HTTPS、初期信頼アンカーで認証）。初回はブートストラップスクリプト（provisioning channel）で届ける一回限りの登録トークン、更新は現在の身元証明書による TLS クライアント認証。所有の証明、鍵のパラメーター（P-256/P-384/Ed25519/RSA≥3072）、流量制限、RFC 9457 のエラー | [証明書の発行申請による発行](https://docs.margo.org/specification/identity/credential-provisioning/#issuance-by-csr)、[Precondition](https://docs.margo.org/specification/identity/credential-provisioning/#precondition) | `handleEnroll`、`ParseCSR`、`CheckKey` |
| 発行申請の手動の往復: 運用者が UI で発行申請に署名 → チェーンを client-config 拡張でデバイスに届けて `importChain`（`/var/lib/margo/import/svid-chain.pem`）に置く → クライアントは自分の鍵を証明するチェーンだけを取り込む | [Chain Ingestion](https://docs.margo.org/specification/identity/credential-provisioning/#chain-ingestion) | `SignManualCSR`、`ensureIdentity` |
| チェーンを取り込むときの検証: リーフが自分の鍵を証明、管理クライアントの形の SPIFFE ID、自分のトラストドメイン、バンドルへの RFC 5280 のパス検証。失敗は区別できるエラーで記録 | [Chain Ingestion](https://docs.margo.org/specification/identity/credential-provisioning/#chain-ingestion) | `verifyChain` |
| 再起動せずに身元証明書を差し替える（ファイルの更新を検知して相互 TLS クライアントを作り直す）。更新では鍵も入れ替える | [Chain Ingestion](https://docs.margo.org/specification/identity/credential-provisioning/#chain-ingestion)、[Session Lifetime and Re-validation](https://docs.margo.org/specification/identity/tls-requirements/#session-lifetime-and-re-validation) | `installChain`、`wfmClient`、`enroll` |
| 寿命の短い身元証明書（既定 24 時間、UI で変更可）と、寿命の半分での自動更新、運用者による更新の要求（`renewAfter`） | [身元証明書の有効期間の指針](https://docs.margo.org/specification/identity/identity-lifecycle/#svid-lifetime-guidance) | `svidLifetime`、`ensureIdentity` |
| トラストアンカーのローテーション（4 手順）: ①新旧のアンカーをバンドルに公開 ②伝播を待つ（クライアントがバンドルの取得時に任意で提示する身元証明書から、各クライアントが持つ sequence を確かめる）③発行元の切り替え（管理サーバーの身元証明書を再発行し、クライアントに更新を求める）④旧アンカーの撤去（旧アンカーにつながる身元証明書が残れば拒否、侵害への対応として強制も可）。終わっていない手順を飛ばす操作は `409`、②の前なら中止できる | [Trust Anchor Rotation Playbook](https://docs.margo.org/specification/identity/identity-lifecycle/#trust-anchor-rotation-playbook) | `identity.go` `RotationStep`、UI「Identity › Trust anchor rotation」 |
| 検証する側は、バンドル内のどのアンカーへのつながりも受け入れる（ローテーション中の重なりの期間） | [身元証明書の検証](https://docs.margo.org/specification/identity/svids/#x509-svid-validation) | `VerifySVID`（`go test` `TestCSRRoundTripAndRotation`） |

## 可観測性

可観測性の要件は、デバイスで動くアプリの様子をどう集めるかです。仕様は、デバイス所有者が OTEL コレクターを用意し、送り先は利用者が決める、という役割分担を求めています。

| 要件 | 仕様 | 実装 |
|---|---|---|
| ワークロードを動かすホストに OTEL コレクター（OTLP の受信とホストのメトリクスは本体の仕様、コンテナの統計は Compose の仕様） | [General](https://docs.margo.org/specification/observability/collecting-workload-observability-data/#general)、[Compose Platform Observability Requirements](https://github.com/margo/deployment-specification-compose/blob/pre-draft/specification/observability/collecting-workload-observability-data.md#compose-platform-observability-requirements) | デバイス所有者のプラットフォームとしてのコレクター（hostmetrics + podman_stats + otlp）。standalone はブートストラップスクリプトの Quadlet、flightctl は flightctl の compose アプリ `margo-otel-collector` |
| Kubernetes のデバイス: クラスター（k8s_cluster）、クラスターのイベント（k8s_events）、ノード・Pod・コンテナ（kubeletstats）、メタデータの付与（k8sattributes）をすべて既定の設定で集める | [Kubernetes Platform Observability Requirements](https://github.com/margo/deployment-specification-helm/blob/pre-draft/specification/observability/collecting-workload-observability-data.md#kubernetes-platform-observability-requirements)、[Kubernetes Attributes Processor](https://github.com/margo/deployment-specification-helm/blob/pre-draft/specification/observability/collecting-workload-observability-data.md#kubernetes-attributes-processor) | クラスター内のコレクターを、デバイス所有者のプラットフォームとして配る（standalone はクライアントの helm、flightctl は flightctl の Helm アプリ `margo-otel-k8s`。`platform/charts/margo-otel-k8s`、名前空間 `margo-observability`、Deployment の形、最小権限の ClusterRole） |
| OTLP の接続先の環境変数を全コンテナに注入する | [Connecting to the OpenTelemetry Collector](https://docs.margo.org/specification/observability/collecting-workload-observability-data/#connecting-to-the-opentelemetry-collector) | Compose: `/etc/containers/containers.conf.d/50-margo-otel.conf`。Kubernetes: MutatingAdmissionPolicy（Webhook サーバーのいらない CEL）で `margo-*` 名前空間の全 Pod の全コンテナに注入。サイドカーや自動計装は使わない |
| エクスポーターを最初から設定しない。送るかどうかは利用者が決める | [Exporting Observability Data](https://docs.margo.org/specification/observability/collecting-workload-observability-data/#exporting-observability-data) | 既定は `nop`、UI で許可 |
| コレクターの有無をプロファイルで知らせる（このデモ独自の特性 `x-margo-demo/services` の `otelCollector`。仕様に報告の項目はありません） | [Workload Target Requirements](https://docs.margo.org/specification/workload-targets/workload-target-requirements/) | standalone: クライアントがコレクターに届くかで判定。flightctl: アダプターが flightctl のアプリ `margo-otel-collector` が `Running` かで判定 |

## ユーザーストーリーとの対応

仕様のリポジトリにはユーザーストーリーがありません。仕様の `system-design/index.md` がリンクする [margo.org の About ページ](https://margo.org/about/#interoperability) に、登場人物ごとのユーザーストーリーがあります。

このデモは、その各場面を体験できるように、仕様の外の機能を加えています。場面ごとの対応は [ユーザーストーリーを体験する](../using/user-stories.md) を参照してください。ここでは、加えた機能が仕様とどういう関係にあるかを説明します。

### ゼロタッチ登録

ゼロタッチ登録（出荷時証明書による登録、受け入れ予約、共通イメージ）は、standalone モードの独自拡張です（`ztp.go`）。仕様が「まだ決めていない」とするブートストラップ層を埋めるものです。ブートストラップ層とは、メーカーが入れた証明書からの自動登録のことで、FDO や BRSKI などの方式があります（[Identity Layers](https://docs.margo.org/specification/identity/credential-provisioning/#identity-layers-informative)）。

それでも仕様から外れないよう、身元証明書の取得は仕様の enrolled 方式の証明書の発行申請の往復（`POST /enroll/v1/svid`）のままです。変えたのは、初回の認証に登録トークンの代わりに出荷時証明書（Initial Device Identifier）を使う点だけです。身元証明書の形、受け入れリスト、ワークロード管理 API の使い方は変えません。

### フリートのポリシーと段階的な展開

フリートのポリシー、段階的な展開、拠点ごとの状態、デプロイパターンは、管理サーバーの機能です（`fleet.go`）。仕様は管理サーバーとデバイスの間のインタフェースを決め、「どのデバイスに何を入れるか」の決め方は管理サーバーに任せています。

ポリシーは、普通の ApplicationDeployment を作るだけです。そのため、デバイスからは State Manifest しか見えません。ただし、デプロイパターンの形（`x-margo-demo-deployment-pattern`）は独自です。

### 拠点ごとの更新時間帯

拠点ごとの更新時間帯も管理サーバーの機能です。設定項目そのものは、仕様の [Extended Workload Fleet Manager Client Downtime](https://docs.margo.org/specification/margo-management-interface/api-requirements-and-security/#extended-wfm-client-downtime)（確認の間隔・時間帯・停止時間）です。複数のデバイスにまとめて入れるのが管理サーバーの機能で、デバイスへの届け方は既存のベンダー拡張 `client-config` です。

### デバイスシミュレーター

デバイスシミュレーター（`margo-device-sim`）は、デモの道具です。模擬デバイスは、ゼロタッチ登録、身元証明書による相互 TLS、Profile、Deployment Status を本物の通信で使います。State Manifest も、ETag、`manifestVersion`、ダイジェストの検証まで本物です。トラストバンドルの更新と、ルート CA の切り替えに伴う証明書の更新も行います。インストールだけが模擬で、`client-config` 拡張から読むのは証明書の更新の指示だけです。

### サンプルアプリの提供元

サンプルアプリには、架空の提供元を設定しています。Line Monitor は Kaizen Analytics、Vision Inspector は OptiSense Vision です。これは Application Description の `metadata.catalog.organization`（[Organization Attributes](https://docs.margo.org/specification/applications/application-description/#organization-attributes)）に書いています。

## 既知の制約（デモ環境としての割り切り）

このデモは、仕様の全体を体験できることを優先しています。そのため、仕様がまだ決めていない部分や、既存のソフトウェアの都合に合わせた部分があります。ここでは、そうした割り切りを正直に書いておきます。

### 識別情報まわり

登録のプロトコルは、仕様ではまだ決まっていません（future work、[Lifecycle Vocabulary](https://docs.margo.org/specification/identity/identity-lifecycle/#lifecycle-vocabulary)）。`/enroll/v1/svid` はこのデモ独自の自動化で、PKCS#10 を運ぶだけの薄いものです。一回限りの登録トークンは、デバイス所有者のブートストラップスクリプト（provisioning channel）で届けます（standalone）。

ゼロタッチ登録は、仕様の外の独自拡張です（[ユーザーストーリーとの対応](#ユーザーストーリーとの対応)、[Identity Layers](https://docs.margo.org/specification/identity/credential-provisioning/#identity-layers-informative)）。FDO や BRSKI などの標準の方式は実装していません。出荷時証明書はソフトウェアの鍵で、失効も確かめません。standalone モードだけで使え、flightctl モードでは flightctl の登録申請と自動承認を使います。

身元証明書の失効には、仕様にプロトコルがありません（[Operator Revocation Playbook](https://docs.margo.org/specification/identity/identity-lifecycle/#operator-revocation-playbook)）。そのため、受け入れポリシーからの除外（retire）、ローテーション（強制 retire）、短い寿命で代わりにしています。

### フリートのポリシー

フリートのポリシーは管理サーバーの機能で、動作は standalone モードで確かめました。拠点ごとの更新時間帯は、flightctl モードのデバイスには使えません。クライアント設定が使えないのと同じ理由です。

### Kubernetes のデバイス

MicroShift の kindnet には、食い違いが 1 つあります。microshift-io の `microshift-kindnet` は、マスカレード除外に kind の Pod サブネット 10.244.0.0/16 を前提にしています。これが MicroShift の 10.42.0.0/16 と食い違い、Pod 間の通信が送信元 NAT されます。その結果、k8sattributes が Pod を特定できません。

そこで、デバイス所有者の OS 設定として、`/etc/microshift/manifests.d/010-margo-kindnet-pod-subnet` の kustomize オーバーレイで `POD_SUBNET` を直しています。MicroShift 自体は改変していません。

また、OTLP の変数は admission の時点で注入します。そのため、コレクターを入れる前から動いていた Pod には入りません。Pod を作り直すと反映されます（[Connecting to the OpenTelemetry Collector](https://docs.margo.org/specification/observability/collecting-workload-observability-data/#connecting-to-the-opentelemetry-collector)）。

### flightctl モードの制約

flightctl モードの割り切りは、どれも flightctl の流儀に合わせた結果です。

Compose の `wait: false` について。flightctl モードでは、コンポーネントは独立した flightctl アプリとして適用され、順序待ちは flightctl 次第です。standalone では仕様どおり順に wait します（[Application Description Property Handling（Compose）](https://github.com/margo/deployment-specification-compose/blob/pre-draft/specification/applications/application-description.md#application-description-property-handling)）。

Compose Archive の補助ファイルについて。flightctl には、インラインの Compose アプリには Compose ファイルしか置けないという制約があります。そこで、デバイスの設定配信で `/var/lib/margo/components/<app>/…` に置き、`compose.yaml` の参照を絶対パスに書き換えます（[Compose Archive Structure](https://github.com/margo/deployment-specification-compose/blob/pre-draft/specification/applications/application-registry.md#compose-archive-structure)）。

Profile と Deployment Status について。flightctl モードでは、デバイスの管理クライアントの報告ではなく、Gateway の flightctl アダプターが flightctl の状態から作ります。Profile の値は、エージェントのシステム情報と、デバイス所有者のカスタム情報（`margoStorageAvailableGiB`、`margoMemoryAvailableGiB`）から作ります。

状態の細かさは flightctl のアプリ状態に従います。`TIMEOUT`、`UNHEALTHY`、Pod の待機理由は出ません。代わりに `CONTAINER_EXITED`、`INSTALL_FAILED`、`FLEET_MANAGER_REJECTED` に対応付けます（[Profiles](https://docs.margo.org/specification/margo-management-interface/profiles/#request-body-attributes)、[Deployment Status](https://docs.margo.org/specification/margo-management-interface/deployment-status/#status-attributes)）。

see-thru gateway と Extended downtime は、flightctl モードでは使いません。子デバイスとポーリング・ダウンタイムの設定は管理クライアントの機能で、flightctl エージェントは自分の更新方針に従うためです。クライアント設定の変更は `409` です。デバイスに Margo クライアントの身元証明書も発行しません（[See-thru gateways](https://docs.margo.org/specification/margo-management-interface/profiles/#see-thru-gateways)、[Extended Workload Fleet Manager Client Downtime](https://docs.margo.org/specification/margo-management-interface/api-requirements-and-security/#extended-wfm-client-downtime)）。

### その他

Profile mapping は、仕様では「意図だけ」のページです。そのため、受け入れ・保存・表示にとどめています（[Profile Mapping](https://docs.margo.org/specification/margo-management-interface/profile-mapping/#route-and-http-methods)）。

子デバイスの sensor-a と sensor-b は、gw-01 上のコンテナとして模擬しています（standalone モード、[See-thru gateways](https://docs.margo.org/specification/margo-management-interface/profiles/#see-thru-gateways)）。

## デプロイモードと仕様の関係

2 つのモードは、同じ Margo Gateway を上位に置きながら、デバイスまでの運び方が違います。次の図は、それぞれのモードで Gateway からワークロードまで何が通るかを並べたものです。

```mermaid
flowchart TB
  subgraph sa["standalone モード（仕様を完全に再現するリファレンス構成）"]
    g1["Margo Gateway（管理サーバー）"] <-->|"ワークロード管理 API・証明書発行サービス"| c1["デバイスの<br/>Margo 管理クライアント"]
    c1 -->|"podman-compose・helm"| w1["ワークロード"]
  end
  subgraph fc["flightctl モード（既存のソフトウェアを仕様に準拠させる構成）"]
    g2["Margo Gateway（管理サーバー）<br/>flightctl アダプター"] -->|"デバイス仕様に変換"| f2["flightctl サーバー"]
    f2 <--> a2["デバイスの<br/>flightctl エージェント"]
    a2 --> w2["ワークロード"]
  end
```

standalone モードは、Margo 仕様を完全に再現するリファレンス構成です。デバイスで Margo 管理クライアントが動き、管理サーバーとデバイスの間は Margo のワークロード管理 API・証明書発行サービス・Application Registry だけで話します。

クライアントは `PUT /api/v1/profile` で Profile を報告し、State Manifest を自分で取りに来ます。部品は宣言の順に導入します。Compose Archive は podman-compose で、Helm chart は `helm upgrade --install` で入れ、`wait` と `timeout` を守ります。結果は `POST .../status` で報告します。

デバイスの設定には、ベンダー拡張 `/api/v1/x-margo-demo-extensions/client-config` を使います。これは仕様の拡張規則 `x-<name>-extensions` に沿った形です。身元証明書は enrolled 方式だけで取得し、初回の登録トークンはブートストラップスクリプトで届けます。

flightctl モードは、既存のソフトウェア（flightctl）を Margo 仕様に準拠させる構成です。デバイスで動くのは flightctl エージェントだけで、Margo 管理クライアントはありません。管理サーバーとデバイスの間は flightctl の通信です。

その代わりに、Gateway の flightctl アダプターがクライアントの役を引き受けます。Profile は、flightctl のデバイス状態（`status.systemInfo`、デバイス所有者のカスタム情報、導入済みのアプリ）から作り、同じ形で保存します。あるべき状態は、State Manifest の ApplicationDeployment を flightctl のデバイス仕様に変換して渡します（`translate.go`）。ワークロードは flightctl のアプリとして導入されます。

Deployment Status も、アダプターが flightctl のアプリ状態から作り、同じ処理で保存します（[状態の対応](deployment-statuses.md#flightctl-モードでの状態の対応)）。デバイスの設定（client-config）は使えず `409` になり、デバイスには身元証明書を発行しません。

それでも flightctl モードは、Margo の意味を保ちます。状態の値、集約、`adoptedManifestVersion`、エラーコード、State Manifest から外すことによる削除は standalone と同じです。管理サーバーとデバイスの間の運び方だけが flightctl のものです。

ワークロード管理 API と証明書発行サービスは、API プレイグラウンド、適合性チェック、外部のクライアントのために、flightctl モードでも同じように動きます。設計は [flightctl アダプターの設計提案](../../developer/enhancements/mep-002-flightctl-adapter.md) を参照してください。
