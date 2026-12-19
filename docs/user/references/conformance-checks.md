**日本語** | [English](conformance-checks.en.md)

# 適合性チェックリファレンス

Gateway には、45 件の適合性チェックが組み込まれています。チェックは本物の相互 TLS 接続で、ワークロード管理 API（Workload Management API）と証明書発行サービス（Margo Identity Service）を呼び、Margo 仕様どおりに応答するかを確かめます。この章では、チェックの実行方法と、1 件ずつの内容を説明します。

チェックの結果を読み解きたい人や、自分のクライアントが仕様のどこに当たるかを知りたい人に向けた章です。実装は `src/internal/gateway/conformance.go`（`RunConformance`）にあります。

チェックの対象は、Margo 仕様が決めているインタフェースだけです。ゼロタッチ登録やフリートのような独自拡張と管理サーバー（Workload Fleet Manager）の機能は、対象外です。また、どちらのモードでも同じチェックが動きます。flightctl モードでも、ワークロード管理 API と証明書発行サービスは standalone と同じように動いているからです。

45 件は 7 つの分野に分かれます。内訳は、識別情報と TLS が 7 件、プロファイルが 10 件、望ましい状態が 12 件、デプロイ状態が 7 件、再試行の約束が 2 件、トラストバンドルとディスカバリが 2 件、証明書の取得が 5 件です。

## 実行方法

チェックは、UI の適合性チェック画面から実行できます。北向き API を直接呼んでもかまいません。

```console
curl -X POST http://127.0.0.1:8480/wfm/v1/conformance/run
```

応答は、合格数、総数、実行時刻と、チェックごとの結果の配列です。

```json
{
  "passed": 45,
  "total": 45,
  "at": "2026-12-11T09:30:00Z",
  "results": [
    {"id": "tls-1", "area": "Identity & TLS", "title": "...", "spec": "...", "passed": true, "detail": "...", "exchange": ["..."]}
  ]
}
```

`results` の各要素は、次のフィールドを持ちます。

- `id` はチェック ID です。この章の一覧と同じ ID です。
- `area` は分野で、英語の分類名です。
- `title` はチェックの内容（英語）です。
- `spec` は根拠となる仕様の箇所です。
- `passed` は合否です。
- `detail` は結果の説明です。
- `exchange` は、実際に送受信した要求と応答の記録です。

不合格のときは、まず `detail` を読み、次に `exchange` で実際のやりとりを確かめると原因を追えます。

## 実行時の動作

チェックは、本物のクライアントと同じ条件でワークロード管理 API を呼ぶ必要があります。そのため、実行のたびに一時的なクライアントを作り、終わったら片付けます。次の図は、その流れです。

```mermaid
sequenceDiagram
  autonumber
  participant U as UI または curl
  participant G as Gateway（チェック本体）
  participant W as ワークロード管理 API（127.0.0.1:8443）
  participant M as 証明書発行サービス（127.0.0.1:9443）
  U->>G: POST /wfm/v1/conformance/run
  Note over G: 一時クライアントを追加<br/>conformance-probe と conformance-enroll<br/>メンテナンスモードとレート制限を切る
  G->>W: 識別・プロファイル・望ましい状態・状態報告・再試行のチェック
  G->>M: ディスカバリ・バンドル・証明書の取得のチェック
  Note over G: 一時クライアントとそのデプロイ先・デプロイを消し<br/>全体設定を実行前の値に戻す
  G-->>U: 結果（passed、total、results）
```

一時クライアントは 2 つです。`conformance-probe` は有効期間 1 時間の身元証明書（SPIFFE Verifiable Identity Document）を持つ installed 方式のクライアントです。`conformance-enroll` は enrolled 方式で、一回限りのトークンを持ちます。どちらも受け入れポリシーに加えます。接続先は、ワークロード管理 API が `https://127.0.0.1:8443`、証明書発行サービスが `https://127.0.0.1:9443` です。

チェックは初めに、メンテナンスモードとレート制限を切ります。`retry-1` と `retry-2` では、それぞれを一時的に有効にします。終わると、追加したクライアントとそのデプロイ先・デプロイを消し、全体設定を実行前の値に戻します。

実行中は全体設定を一時的に変えるので、同じ時間に通信した実デバイスが短時間 `503` や `429` を受け取ることがあります。

## チェック一覧

ここからは、分野ごとのチェックの一覧です。どの表も「ID」「内容」「仕様」の 3 列で、「仕様」は根拠となる Margo 仕様の見出しへのリンクです。チェック結果の `spec` フィールドにも、同じ箇所を英語で書いています。

### 識別情報と TLS（Identity & TLS）

この分野は、ワークロード管理 API が正しい相手とだけ話すかを確かめます。証明書のない要求、古い TLS、別の名前空間の身元証明書、信頼できない CA の証明書が、それぞれ拒否されるかを見ます。

| ID | 内容 | 仕様 |
|---|---|---|
| `tls-1` | クライアントの身元証明書を提示しない要求は拒否される | [Identity and Authentication](https://docs.margo.org/specification/margo-management-interface/api-requirements-and-security/#identity-and-authentication)、[Certificate Validation](https://docs.margo.org/specification/identity/tls-requirements/#certificate-validation) |
| `tls-2` | TLS 1.2 では接続できない（TLS 1.3 が既定で、下位互換は無効） | [Minimum TLS Baseline](https://docs.margo.org/specification/identity/tls-requirements/#minimum-tls-baseline) |
| `tls-3` | この管理サーバーの名前空間の外にある身元証明書は拒否される（管理サーバーによる識別） | [管理サーバーによる識別](https://docs.margo.org/specification/identity/wfm-identity-profile/#recognition-by-the-wfm) |
| `tls-4` | トラストバンドルにつながらない証明書は拒否される | [身元証明書の検証](https://docs.margo.org/specification/identity/svids/#x509-svid-validation) |
| `tls-5` | クライアントは管理サーバーを SPIFFE ID `spiffe://<td>/margo/wfm/<wfm-id>` で認証する | [管理クライアントによる識別](https://docs.margo.org/specification/identity/wfm-identity-profile/#recognition-by-the-wfm-client) |
| `authz-1` | 有効な身元証明書でも、受け入れポリシーにない場合は `403 not-authorized` になる | [Authorization](https://docs.margo.org/specification/identity/wfm-identity-profile/#authorization)、[not-authorized](https://docs.margo.org/specification/problem-types/#not-authorized) |
| `authz-2` | クライアントの関係を無効化（retire）すると、まだ有効な証明書でも拒否される（`403`） | [Lifecycle](https://docs.margo.org/specification/identity/wfm-identity-profile/#lifecycle) |

### プロファイル（Profile）

この分野は、デバイスが自分の特性（Profile）を報告する API を確かめます。正しい報告の受け付けと置き換えのほか、壊れた報告や重複したキーへの応え方、see-thru gateway の親子の扱いも見ます。

| ID | 内容 | 仕様 |
|---|---|---|
| `prof-1` | プロファイルの `PUT` でデプロイ先が作られる（`201 Created`） | [Profiles の Response Codes](https://docs.margo.org/specification/margo-management-interface/profiles/#response-codes) |
| `prof-2` | もう一度 `PUT` すると、プロファイルが丸ごと置き換わる（`200 OK`） | [Profiles の Route and HTTP Methods](https://docs.margo.org/specification/margo-management-interface/profiles/#route-and-http-methods) |
| `prof-3` | 壊れたボディには `400 invalid-request`（RFC 9457）で応える | [invalid-request](https://docs.margo.org/specification/problem-types/#invalid-request) |
| `prof-4` | 特性キーの重複は意味上の誤り（`422`、`errors[]` 付き） | [Characteristic Attributes](https://docs.margo.org/specification/margo-management-interface/profiles/#characteristic-attributes)、[semantic-error](https://docs.margo.org/specification/problem-types/#semantic-error) |
| `prof-5` | 未知の仕様拡張は無視され、取り込みを失敗させない | [Specification Extensions](https://docs.margo.org/specification/extensibility/specification-extensions/)、[Profiles の Specification Extensions](https://docs.margo.org/specification/margo-management-interface/profiles/#specification-extensions) |
| `prof-6` | 親が登録されていない子プロファイルは `404 gateway-not-found` になる | [See-thru gateways](https://docs.margo.org/specification/margo-management-interface/profiles/#see-thru-gateways) |
| `prof-7` | see-thru gateway: 親を先に、続いて子を `gw%2Fchild` の形で送ると登録でき（`201`）、デコードした `gw/child` として記録される | [Profiles の Route Parameters](https://docs.margo.org/specification/margo-management-interface/profiles/#route-parameters)、[How a see-thru gateway reports profiles](https://docs.margo.org/specification/margo-management-interface/profiles/#how-a-see-thru-gateway-reports-profiles) |
| `prof-8` | workloadTargetId に使えない文字があると拒否される | [Profiles の Route Parameters](https://docs.margo.org/specification/margo-management-interface/profiles/#route-parameters) |
| `prof-9` | 子プロファイルの `DELETE`（`gw%2Fchild`）は `204`、存在しないデプロイ先は `404 workload-target-not-found` | [Profiles の Response Codes](https://docs.margo.org/specification/margo-management-interface/profiles/#response-codes)、[workload-target-not-found](https://docs.margo.org/specification/problem-types/#workload-target-not-found) |
| `map-1` | プロファイルマッピングの `PUT` / `DELETE`（参考情報） | [Profile Mapping](https://docs.margo.org/specification/margo-management-interface/profile-mapping/#route-and-http-methods) |

### 望ましい状態（Desired state）

この分野は、デバイスがあるべき状態（Desired State）を受け取る API を確かめます。指示書一覧（State Manifest）のヘッダーとキャッシュ、個別 YAML とバンドルの digest、削除の伝え方が対象です。

| ID | 内容 | 仕様 |
|---|---|---|
| `ds-1` | 最初の State Manifest は `manifestVersion` 1、`bundle` が `null`、デプロイが空 | [Response Body Attributes](https://docs.margo.org/specification/margo-management-interface/desired-state/#response-body-attributes) |
| `ds-2` | State Manifest のヘッダー: `Content-Type`、本文の digest と一致する強い `ETag`、`Cache-Control: private` | [Protocol: ETag and Caching](https://docs.margo.org/specification/margo-management-interface/desired-state/#protocol-etag-and-caching) |
| `ds-3` | State Manifest は決定的に直列化されている（RFC 8785 JCS） | [State Manifest Endpoint](https://docs.margo.org/specification/margo-management-interface/desired-state/#state-manifest-endpoint) |
| `ds-4` | 現在の ETag を `If-None-Match` に付けると `304 Not Modified` | [Response Codes](https://docs.margo.org/specification/margo-management-interface/desired-state/#response-codes) |
| `ds-5` | 対応していない `Accept` には `406 server-cannot-generate-response` | [Request Headers](https://docs.margo.org/specification/margo-management-interface/desired-state/#request-headers) |
| `ds-6` | デプロイを追加すると、より大きい `manifestVersion` と、バンドル・デプロイへの参照が公開される | [Response Body Attributes](https://docs.margo.org/specification/margo-management-interface/desired-state/#response-body-attributes) |
| `ds-7` | 個別 YAML: 本文の digest が URL の digest と一致し、`ETag` と不変のキャッシュ指定がある | [Individual Deployment YAML](https://docs.margo.org/specification/margo-management-interface/desired-state/#endpoints-individual-deployment-yaml) |
| `ds-12` | 指示書（ApplicationDeployment）は、配置先を `metadata.workloadTargetId` に持つ。値は Profile を報告したルートの値（デコード後）と同じ | [Metadata Attributes](https://docs.margo.org/specification/margo-management-interface/desired-state/#metadata-attributes)、[Profiles の Route Parameters](https://docs.margo.org/specification/margo-management-interface/profiles/#route-parameters) |
| `ds-8` | 未知の digest には `404 deployment-not-found` | [deployment-not-found](https://docs.margo.org/specification/problem-types/#deployment-not-found) |
| `ds-9` | バンドル: 参照された YAML をちょうど含む gzip tar で、digest が一致する | [Deployment Bundle](https://docs.margo.org/specification/margo-management-interface/desired-state/#endpoints-deployment-bundle) |
| `ds-10` | 未知のバンドル digest には `404 invalid-bundle` | [invalid-bundle](https://docs.margo.org/specification/problem-types/#invalid-bundle) |
| `ds-11` | 削除は、新しい State Manifest に載らないことだけで伝えられる | [Individual Deployment YAML の Response Codes](https://docs.margo.org/specification/margo-management-interface/desired-state/#response-codes-1) |

### デプロイ状態（Deployment status）

この分野は、デバイスがデプロイ状況（Deployment Status）を報告する API を確かめます。応答コード、報告の形の検証、全体の状態の集約を見ます。

| ID | 内容 | 仕様 |
|---|---|---|
| `st-1` | 最初の状態報告は `201 Created`、以降は `200 OK` | [Response Codes](https://docs.margo.org/specification/margo-management-interface/deployment-status/#response-codes) |
| `st-2` | `components` にはコンポーネントごとに 1 件ずつ必要（足りなければ `422`） | [Component Attributes](https://docs.margo.org/specification/margo-management-interface/deployment-status/#component-attributes) |
| `st-3` | 不正な状態値は意味上の誤り（`422`） | [Status Attributes](https://docs.margo.org/specification/margo-management-interface/deployment-status/#status-attributes) |
| `st-4` | 壊れたボディは `400 invalid-request` | [Response Codes](https://docs.margo.org/specification/margo-management-interface/deployment-status/#response-codes) |
| `st-5` | 公開済みの番号を超える `adoptedManifestVersion` は拒否される（`422`） | [Adopted Manifest Version](https://docs.margo.org/specification/margo-management-interface/deployment-status/#adopted-manifest-version) |
| `st-7` | 状態報告には `workloadTargetId` が必須（なければ `422`） | [Request Body Attributes](https://docs.margo.org/specification/margo-management-interface/deployment-status/#request-body-attributes) |
| `st-6` | 全体の状態は、最も重いコンポーネントの状態を反映する | [Status Attributes](https://docs.margo.org/specification/margo-management-interface/deployment-status/#status-attributes) |

### 再試行の約束（Retry semantics）

この分野は、Gateway が混んでいるときや止まっているときに、デバイスへ正しく「待ってから再試行して」と伝えるかを確かめます。根拠は 2 件とも [Retry Semantics](https://docs.margo.org/specification/margo-management-interface/api-requirements-and-security/#retry-semantics) です。

`retry-1` は、`503` に `Retry-After`、`retryable=true`、`backoffStrategy=exponential` が付くことを確かめます。`retry-2` は、`429` に同じ 3 つが付くことを確かめます。

### トラストバンドルとディスカバリ（Trust bundle & discovery）

この分野は、デバイスが最初に信頼の情報を手に入れる証明書発行サービスの入口を確かめます。

`mis-1` は、ディスカバリ文書を HTTPS（初期信頼アンカーで検証）で取得でき、`trustDomain` と https の `trustBundleUri` を含むことを確かめます（[Discovery Document Endpoint](https://docs.margo.org/specification/identity/trust-bundle-and-discovery/#discovery-document-endpoint)）。

`mis-2` は、SPIFFE バンドルが x509-svid の CA アンカー、`spiffe_sequence`、リフレッシュヒントを含み、`If-None-Match` で `304` を返すことを確かめます（[Bundle Contents and Distribution](https://docs.margo.org/specification/identity/trust-bundle-and-discovery/#bundle-contents-and-distribution)）。

### 証明書の取得（Credential acquisition）

この分野は、デバイスが身元証明書を手に入れ、更新する流れを確かめます。正しい登録、トークンの再利用、不正な証明書の発行申請（Certificate Signing Request）、認可のない要求、更新の 5 つの場面を見ます。

| ID | 内容 | 仕様 |
|---|---|---|
| `enr-1` | enrolled モード: 証明書の発行申請と一回限りの登録トークンで、デバイス鍵を証明するチェーンが得られる。SPIFFE ID は発行申請ではなく発行側が決める | [証明書の発行申請による発行](https://docs.margo.org/specification/identity/credential-provisioning/#issuance-by-csr)、[Chain Ingestion](https://docs.margo.org/specification/identity/credential-provisioning/#chain-ingestion) |
| `enr-2` | 登録トークンは一回限りで、再利用は拒否される | [Initial-Trust Anchors and Pins](https://docs.margo.org/specification/identity/credential-provisioning/#initial-trust-anchors-and-pins) |
| `enr-3` | 所有の証明（署名）が正しくない発行申請や、Margo の認証・認可フレームワーク（Margo Identity and Authorization Framework）の鍵要件を満たさない発行申請は拒否される | [Cryptographic Requirements](https://docs.margo.org/specification/identity/svids/#cryptographic-requirements) |
| `enr-4` | 認可情報がまったくない要求は拒否される | [Precondition](https://docs.margo.org/specification/identity/credential-provisioning/#precondition) |
| `enr-5` | 更新: 現在の身元証明書で認証した新しい発行申請に署名され、更新後の身元証明書がワークロード管理 API で受け入れられる | [Operator Provisioning Playbook](https://docs.margo.org/specification/identity/identity-lifecycle/#operator-provisioning-playbook) |
