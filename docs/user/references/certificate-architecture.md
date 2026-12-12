**日本語** | [English](certificate-architecture.en.md)

# 証明書アーキテクチャ

この章は、このデモの証明書がどう組み立てられているかを知りたい人のためのものです。認証局（CA）の系統、SPIFFE ID、有効期間、ファイルの置き場所を順に説明します。身元証明書（SPIFFE Verifiable Identity Document）の更新と、トラストアンカー（信頼の起点となるルート CA）のローテーションの手順もここで扱います。

読み終えると、デバイスと管理サーバー（Workload Fleet Manager）がなぜお互いを信じてよいのか、その根拠を証明書のつながりとして説明できるようになります。

鍵の種類は統一しています。すべての CA と身元証明書は ECDSA P-256 で、例外は flightctl 用の OIDC 署名鍵（RSA 3072 ビット）だけです。また、既定の enrolled モードでは、デバイスの秘密鍵はデバイスで作り、外に出しません。

仕様の土台は [Margo Identity and Authorization Framework](https://docs.margo.org/specification/identity/identity-framework/#framework-overview)、[管理サーバーの身元確認プロファイル](https://docs.margo.org/specification/identity/wfm-identity-profile/#identity-model)、[身元証明書](https://docs.margo.org/specification/identity/svids/#x509-svid-profile) の 3 つです。実装は `src/pkg/spiffe/spiffe.go`、`src/internal/gateway/server.go`（`InitPKI`）、`src/internal/gateway/identity.go`、`src/internal/gateway/mis.go`、`src/internal/client/identity.go`、`src/internal/client/client.go` にあります。

## 全体像

このデモには、信頼の系統が 3 つあります。系統を分けるのは、守る対象と信頼が始まる時点がそれぞれ違うからです。次の図は、3 つの系統の CA と、そこから発行される証明書を並べたものです。

```mermaid
flowchart TB
  subgraph infra["インフラ TLS 系統（初期信頼アンカー）"]
    ica["Margo Demo Infrastructure TLS CA<br/>10 年"] --> isrv["margo-infra サーバー証明書<br/>5 年"]
    isrv --> use1["証明書発行サービス :9443<br/>レジストリ :5050"]
  end
  subgraph td["トラストドメイン系統（margo.demo、SPIFFE）"]
    root["Margo Trust Domain Root CA<br/>トラストアンカー、10 年"] --> iss["証明書発行サービスの発行 CA<br/>3 年"]
    iss --> wfm["管理サーバーの身元証明書<br/>spiffe://margo.demo/margo/wfm/flightctl-wfm<br/>30 日"]
    iss --> cli["クライアントの身元証明書<br/>.../flightctl-wfm/client/（ID）<br/>既定 24 時間"]
  end
  subgraph mfr["デバイスメーカー系統（ゼロタッチ登録、トラストドメインの外）"]
    mca["（メーカー名） Device CA<br/>25 年"] --> idev["出荷時証明書<br/>CN=（型番） （シリアル番号）<br/>20 年、clientAuth"]
  end
  idev -.->|"初回の登録で本人確認"| cli
```

3 つの系統は、デバイスの一生の中で出番が違います。

まず、[インフラ TLS 系統](#インフラ-tls-系統)は、デバイスが最初に証明書発行サービス（Margo Identity Service）とレジストリの相手を確かめるために使います。まだ何の身分証明書も持たないデバイスにとって、ここが信頼の出発点です。

次に、[トラストドメイン系統](#トラストドメイン系統)は、ワークロード管理 API（Workload Management API）の相互 TLS を支えます。登録を終えたデバイスは、この系統の身元証明書で管理サーバーと互いに名乗り合います。

最後の[デバイスメーカー系統](#メーカーの-ca-と出荷時証明書ゼロタッチ登録)は、ゼロタッチ登録の最初の本人確認だけに使います。standalone モードで使える、このデモ独自の拡張です。図の点線は、出荷時証明書（Initial Device Identifier）が初回の登録でクライアントの身元証明書を手に入れる「入場券」になることを示しています。

クライアントの身元証明書を持つのは、standalone モードのデバイス上の Margo 管理クライアントです。API プレイグラウンドと適合性チェックが使う一時的なクライアントも持ちます。flightctl モードのデバイスには Margo 管理クライアントがないので、クライアントの身元証明書を発行しません。デバイスの識別には flightctl のエージェント証明書を使います。

このほか flightctl モードでは、flightctl 自身の証明書の基盤（`.state/flightctl/pki/`、flightctl 同梱のスクリプトで生成）と、Gateway の OIDC 署名鍵があります（[flightctl 側の証明書](#flightctl-側の証明書flightctl-モードのみ)）。

## インフラ TLS 系統

工場から届いたばかりのデバイスは、まだ誰も信じられません。それでも最初の 1 回は、どこかの相手を信じて話しかける必要があります。この最初の信頼を与えるのがインフラ TLS 系統です。

インフラ CA は、証明書発行サービスとレジストリのサーバー証明書を発行します。デバイスはこの CA を「初期信頼アンカー（initial-trust anchor）」として持ち、最初のトラストバンドル取得と身元証明書の登録の相手を確かめます。初回接続時に相手を無条件で信じる方式（Trust On First Use）は使いません（仕様の [Initial Trust Bootstrap](https://docs.margo.org/specification/identity/tls-requirements/#initial-trust-bootstrap) と [Initial-Trust Anchors and Pins](https://docs.margo.org/specification/identity/credential-provisioning/#initial-trust-anchors-and-pins)）。

系統の中身は 2 枚だけです。インフラ CA は主体名（CN）が `Margo Demo Infrastructure TLS CA` の自己署名証明書で、有効期間は 10 年、鍵用途は `keyCertSign` と `cRLSign` です。そこから発行するサーバー証明書は CN が `margo-infra` で、有効期間は 5 年、用途は `serverAuth` です。サーバー証明書の SAN は `init-pki -hosts` の値で、`192.168.150.1`、`margo-registry`、`margo-gateway`、`localhost`、`127.0.0.1`、ホスト名が入ります。

インフラ CA の証明書は、使う場所ごとに配ります。

- VM の `/etc/pki/ca-trust/source/anchors/margo-infra-ca.crt` は OS の信頼ストアです。cloud-init で置きます。
- デバイスの `/etc/margo/initial-trust.pem` は、管理クライアントの初期信頼アンカーです。Helm の `--ca-file` にも使います。
- ホストの `/etc/containers/certs.d/192.168.150.1:5050/ca.crt` は、ホストからレジストリへの `podman push` に使います。
- `.state/margo/margo-infra-ca.crt` は、`helm push` などで使う写しです。
- `.state/flightctl/certs-trust/ca-bundle.crt` は、flightctl worker がレジストリから Helm チャートを取るためのものです（flightctl モード）。

## トラストドメイン系統

登録を終えたデバイスと管理サーバーは、トラストドメイン `margo.demo` の住人になります。この系統は、住人同士が SPIFFE の流儀で名乗り合うための身分証明書を発行します。

系統の頂点はルート CA で、CN は `Margo Trust Domain Root CA (margo.demo)` です。自己署名で有効期間は 10 年、O=`margo.demo`、URI SAN は `spiffe://margo.demo` です。これがトラストバンドルに載るアンカーです。

ルート CA は、日々の発行を直接はしません。ルートが署名した発行 CA（CN `Margo MIS Issuing CA`、有効期間 3 年、パス長 0）が身元証明書を発行します。こうしておくと、ルートの鍵を使う機会を減らせます。

ローテーション後に作られる CA には、主体名の末尾に生成時刻（`YYYYMMDD-HHMMSS`、UTC）が付きます。

### 身元証明書の共通の性質

このデモの身元証明書は、管理サーバーのものもクライアントのものも、同じ形をしています。仕様の [身元証明書のプロファイル](https://docs.margo.org/specification/identity/svids/#x509-svid-profile) と [Cryptographic Requirements](https://docs.margo.org/specification/identity/svids/#cryptographic-requirements) に沿った形です。

SAN には URI SAN が 1 つだけあり、それが SPIFFE ID です。主体名は O=`SPIRE-compatible Margo MIS` です。基本制約は `cA=false`、鍵用途は `digitalSignature` と `keyAgreement`、拡張鍵用途は `serverAuth` と `clientAuth` です。チェーンは、リーフと発行 CA の 2 枚で渡します。

`NotBefore` は発行時刻の 5 分前にしています。デバイスの時計が少し遅れていても、受け取った直後の証明書を「まだ有効でない」と判定しないためです。

### 身元証明書の検証

管理サーバーと管理クライアントは、相手の身元証明書を同じ規則で検証します（`VerifySVID`、仕様の [身元証明書の検証](https://docs.margo.org/specification/identity/svids/#x509-svid-validation)）。確かめる項目は次のとおりです。

- チェーンは 6 枚まで、合計 64 KiB までです。
- URI SAN はちょうど 1 つで、ルート以外のパスを持つ SPIFFE ID です。
- トラストドメインは `margo.demo` です。
- リーフは CA でなく、`keyCertSign` も `cRLSign` も持ちません。
- RSA 鍵なら、公開指数が 65537 以上です。
- チェーンが、現在のトラストバンドルのアンカーまでつながります。

形が正しいことを確かめたら、次に相手の名前を確かめます。証明書が本物でも、話したい相手と違えば意味がないからです。

管理サーバーは、クライアントの SPIFFE ID が `spiffe://margo.demo/margo/wfm/flightctl-wfm/client/<id>` の形で、自分の名前空間にあることを確かめます（[管理サーバーによる識別](https://docs.margo.org/specification/identity/wfm-identity-profile/#recognition-by-the-wfm)）。

クライアントは、自分の身元証明書から管理サーバーの SPIFFE ID（`spiffe://<TD>/margo/wfm/<wfm-id>`）を導きます。そして、サーバーの SPIFFE ID がそれと一致するかを確かめます。DNS 名は照合しません（[管理クライアントによる識別](https://docs.margo.org/specification/identity/wfm-identity-profile/#recognition-by-the-wfm-client)）。

## 管理サーバーの身元証明書

管理サーバー自身も身元証明書を持ちます。これがワークロード管理 API（`:443` / `:8443`）のサーバー証明書です。SPIFFE ID は `spiffe://margo.demo/margo/wfm/flightctl-wfm` です（仕様の [管理サーバーの身元](https://docs.margo.org/specification/identity/wfm-identity-profile/#wfm-identity)）。

有効期間は 30 日で、ファイルは `pki/wfm-svid.crt` と `pki/wfm-svid.key` です。Gateway は起動時と 1 時間ごとにこれを確認します。残りが 15 日以下になったときや、現在の発行 CA の署名でないときは作り直します。ローテーションの切替時にも作り直します。

## クライアントの身元証明書

クライアントの身元証明書は、デバイスがワークロード管理 API に名乗るための身分証明書です。SPIFFE ID は `spiffe://margo.demo/margo/wfm/flightctl-wfm/client/<clientId>` です（仕様の [管理クライアントの身元](https://docs.margo.org/specification/identity/wfm-identity-profile/#wfm-client-identity)）。

有効期間は全体設定 `svidLifetimeHours` で決まり、既定は 24 時間、範囲は 1〜2160 です。発行するのは現在の発行 CA で、ローテーションの切替後は後継の発行 CA です。

SPIFFE ID は常に Gateway が決めます。証明書の発行申請（Certificate Signing Request）に別の URI SAN があっても無視し、`mis` チャネルにその旨を記録します。デバイスが勝手に別人を名乗れないようにするためです。

flightctl モードのデバイスには、クライアントの身元証明書を発行しません。承認時に SPIFFE ID を空にし、`rotate-svid`、`acquisition`、`reenroll`、`sign-csr` の操作は `409` になります（[北向き REST API](north-api.md#post-wfmv1clientsidaction)）。

### 取得モード

身元証明書を手に入れる方法として、仕様は取得モード（[Acquisition Modes](https://docs.margo.org/specification/identity/credential-provisioning/#acquisition-modes)）を定めています。違いは、秘密鍵をどこで作り、どう受け渡すかです。

既定の `enrolled` では、デバイスが鍵を作ります。PKCS#10 形式の証明書の発行申請を `POST /enroll/v1/svid` に送り、チェーンを受け取ります。standalone モードで使います。

`installed` では Gateway が鍵を作るので、鍵を安全に届ける配布経路が必要です。そのためデバイスでは使えません。standalone では `409` になり、flightctl モードでは `acquisition` の操作自体が `409` です。

手動（`manual`）では、鍵はデバイスで作ります。デバイスが書き出した証明書の発行申請に運用者が `sign-csr` で署名し、チェーンを `importChain` に置きます。standalone モードで使えます。

#### enrolled モード

enrolled モードは、鍵をデバイスの外に一度も出さずに身元証明書を手に入れる方法です。次の図は、最初の登録とその後の更新の流れです。

```mermaid
sequenceDiagram
  autonumber
  participant B as ブートストラップ<br/>スクリプト
  participant C as 管理クライアント
  participant M as 証明書発行サービス（:9443）
  participant W as ワークロード管理 API（:443）
  B->>C: /etc/margo/enrollment-token を置く
  Note over C: svid.key（ECDSA P-256）を<br/>デバイスで作る
  C->>M: POST /enroll/v1/svid<br/>証明書の発行申請と Authorization: Bearer トークン
  Note over M: トークンの SHA-256 を照合して消す<br/>SPIFFE ID は Gateway が決める
  M-->>C: 201 チェーン（リーフ + 発行 CA）
  Note over C: 自分の鍵の証明か・形・バンドルで<br/>検証してから svid.crt に保存
  C->>W: 相互 TLS でワークロード管理 API を使う
  Note over C: 有効期間の半分を過ぎた<br/>または renewAfter より前の発行
  Note over C: 新しい鍵 svid.key.next を作る
  C->>M: POST /enroll/v1/svid<br/>新しい証明書の発行申請（現在の身元証明書を TLS で提示）
  M-->>C: 201 新しいチェーン
  Note over C: svid.key.next を svid.key に置き換え<br/>再起動せずに相互 TLS を作り直す
```

図の前半が最初の登録、後半が更新です。最初の登録と更新では、本人確認の手段が違う点に注目してください。

最初の登録では、一回限りの登録トークン（`margo-enroll-<48 桁の16進>`）を `Authorization: Bearer` で送ります。トークンは、ブートストラップスクリプトが `/etc/margo/enrollment-token` に置きます。Gateway はトークンの SHA-256 だけを照合し、使ったら消します。

更新ではトークンを使いません。現在の身元証明書を TLS のクライアント証明書として提示し、それで本人確認をします。

秘密鍵はデバイスの `/var/lib/margo/identity/svid.key` にあります。ECDSA P-256 で、ファイルは `0600`、ディレクトリは `0700` です。鍵は外に出しません（仕様の [Key Handling](https://docs.margo.org/specification/identity/credential-provisioning/#key-handling)）。

クライアントは、受け取ったチェーンをすぐには信じません。リーフが自分の鍵を証明していることを確かめます。クライアント用の SPIFFE ID の形で、自分のトラストドメインにあることも確かめます。さらにトラストバンドルで検証できることを確かめてから保存します（仕様の [Chain Ingestion](https://docs.margo.org/specification/identity/credential-provisioning/#chain-ingestion)）。登録の試行は 20 秒に 1 回までです。

クライアントが更新を始める条件は 4 つあります。括弧内は、そのときに表示する理由です。

- 鍵に対応する身元証明書がない（`no SVID for the device key`）
- 期限が切れた（`SVID expired`）
- 有効期間の半分を過ぎた（`SVID past half of its lifetime`）
- `renewAfter` より前に発行された（`operator requested renewal`）

有効期間の考え方は、仕様の [身元証明書の有効期間の指針](https://docs.margo.org/specification/identity/identity-lifecycle/#svid-lifetime-guidance) を参照してください。

#### installed モード

installed モードは、Gateway が鍵と身元証明書を作る方式です。今の flightctl モードのデバイスには Margo 管理クライアントがないので、デバイス向けには使いません。以前の flightctl モードでは、flightctl が鍵を配っていました。

API プレイグラウンドの仮想クライアントは、Gateway が作った鍵の身元証明書を使います。この身元証明書は、取得モード `installed` として記録されます。

### 発行の記録

Gateway は、クライアントごとに発行の記録を `state.json` に残します。記録されるのは、身元証明書の期限・シリアル番号・発行時刻と、つながるアンカーの指紋です。最後のチェーンと証明書の発行申請も残し、手動の受け渡しにも使います。

発行履歴は最近 20 件までです。種類は `installed`、`enrolled`、`renewal`、`manual`、`zero-touch` のいずれかです。

### その他の一時的な身元証明書

デバイス以外にも、短い時間だけ身元証明書を持つクライアントが 2 つあります。

`ui-playground` は API プレイグラウンドのためのクライアントです。有効期間は 4 時間で、残り 1 時間で作り直します。`conformance-probe` は適合性チェックのためのクライアントで、有効期間は 1 時間です。

## トラストバンドル

トラストバンドルは、信頼する CA 証明書の束です。クライアントはこれを手元に持ち、相手の身元証明書がどのアンカーにつながるかを確かめます。証明書発行サービスは、これを `/.well-known/spiffe/bundle.json` で SPIFFE バンドル（鍵セットの形式。JSON Web Key Set）として公開します（仕様の [Trust Bundle Retrieval Endpoint](https://docs.margo.org/specification/identity/trust-bundle-and-discovery/#trust-bundle-retrieval-endpoint)）。

バンドルの `keys[]` には、アンカーごとに `kty: EC`、`crv: P-256`、`use: x509-svid`、`x5c`（DER の Base64）が入ります。`spiffe_sequence` は全体設定 `misSequence` の値で、バンドルの中身が変わるたびに増えます。`spiffe_refresh_hint` は全体設定 `bundleRefreshHint` の値で、既定は 300 秒、範囲は 30〜86400 です。

バンドルは変わることがあるので、クライアントは定期的に取り直します（仕様の [Selecting and Refreshing the Bundle](https://docs.margo.org/specification/identity/trust-bundle-and-discovery/#selecting-and-refreshing-the-bundle)）。間隔は `spiffe_refresh_hint` と `bundleMaxRefreshSeconds`（既定 3600）の小さいほうです。その 90〜100% の間のランダムな時刻に取りに行き、多数のデバイスが同時に押し寄せないようにします。

取得に失敗したときは、ランダムに待って再試行します。待つ時間の上限は失敗回数に応じて倍々に増え、10 秒が基準、最大は再取得間隔です。その間も、手元のバンドルで検証を続けます。停止期間が終わったときは、再取得を早めます。

新しいバンドルを受け取ったら、アンカーを丸ごと置き換えます。足し合わせはしません。`spiffe_sequence` が減ったりなくなったりした場合は、セキュリティログに記録します。

長く更新できないことも見逃しません。最後の取得から `bundleStaleThresholdSeconds`（既定 900 秒）を超えると、セキュリティログとメトリクス `trust_bundle_stale` で知らせます。

## トラストアンカーのローテーション

ルート CA にも寿命があり、鍵が漏れる可能性もあります。そのため、いつかはアンカーを取り替える必要があります。ただし一度に取り替えると、新しいアンカーを知らないデバイスが通信できなくなります。

そこで、新旧のアンカーをしばらく並べて公開し、全員が新しいほうを知ってから切り替えます。手順は仕様の [Trust Anchor Rotation Playbook](https://docs.margo.org/specification/identity/identity-lifecycle/#trust-anchor-rotation-playbook) に沿っています。操作は UI か `POST /wfm/v1/identity/rotation/{step}` で、現在の状態は `GET /wfm/v1/identity/rotation` で確認できます。

ローテーションは 4 段階で進みます。段階の値は `idle` から始まり、`published`、`switched` を経て `idle` に戻ります。

1. 公開（`step` は `publish`）。`idle` のときに実行できます。後継のルート CA と発行 CA を作り（`root-next.*`、`issuing-next.*`）、バンドルに 2 つのアンカーを載せて `spiffe_sequence` を増やします。段階は `published` になります。
2. 伝播（操作はなく、待つだけ）。全クライアントが新しいバンドルを取りに来るのを待ちます。目安は、開始からリフレッシュヒントの時間です。段階は `published` のままです。
3. 切替（`switch`）。`published` で、全クライアントが新しい番号のバンドルを取得済みであることが前提です（`force=true` で省略できます）。発行を後継の発行 CA に切り替え、管理サーバーの身元証明書を作り直します。さらに、有効な全クライアントの `renewAfter` を現在時刻にして、身元証明書の更新を促します。段階は `switched` になります。
4. 廃止（`retire`）。`switched` で、全クライアントと管理サーバーの身元証明書が後継アンカーにつながることが前提です（`force=true` で省略できます）。旧 `root.*`、`issuing.*` を `pki/retired/<時刻>/` に移し、後継を `root.*`、`issuing.*` に改名します。バンドルから旧アンカーを外して `spiffe_sequence` を増やし、段階は `idle` に戻ります。

途中でやめたいときは、中止（`abort`）を使います。これは `published` のときだけ実行できます。後継を捨て、バンドルを元に戻して `spiffe_sequence` を増やし、段階は `idle` に戻ります。

前提を満たさない操作は `409` です。伝播の判定では、無効なクライアント、`conformance-` で始まるクライアント、仮想クライアントを除きます。Gateway は、クライアントが身元証明書を提示してバンドルを取得したときに、そのクライアントが見た番号を記録します。

`force=true` で廃止すると、旧アンカーにつながる身元証明書はすべて使えなくなります。これは鍵が漏れたときの対応を想定したものです。

## メーカーの CA と出荷時証明書（ゼロタッチ登録）

ゼロタッチ登録（[ゼロタッチ登録でデバイスを加える](../using/zero-touch-onboarding.md)）では、登録トークンの代わりに出荷時証明書（メーカーが工場で入れる証明書）を使います。これを最初の登録の本人確認に使えば、現場でトークンを配る手間がなくなります。

仕様は、この「ブートストラップ層」をまだ決めていません（[Identity Layers](https://docs.margo.org/specification/identity/credential-provisioning/#identity-layers-informative)）。そのため、これはこのデモ独自の拡張で、standalone モードだけで使えます。

出荷時証明書は Margo のトラストドメインの外にあり、ワークロード管理 API の通信には使いません。ワークロード管理 API では、登録で受け取ったクライアントの身元証明書を使います。出荷時証明書の役目は、最初の 1 回の本人確認で終わります。

### 誰が何を作り、どう信頼するか

流れは、メーカー、運用者、デバイスの 3 者で進みます。

まず、メーカーが CA を作り、工場でデバイスに出荷時証明書を書き込みます。このデモでは `margo-gateway factory`（`src/pkg/factory`）がメーカー役です。メーカー CA は ECDSA P-256、有効期間 25 年、`MaxPathLen 0` で、中間 CA を作れません。

出荷時証明書は ECDSA P-256、有効期間 20 年、鍵用途 `digitalSignature`、拡張鍵用途 `clientAuth` です。サブジェクトには CN `<型番> <シリアル番号>`、`serialNumber`、メーカーの組織名が入ります。URI SAN（SPIFFE ID）は持ちません。

次に、運用者がメーカーの CA 証明書を受け取り、管理サーバーに「信頼するメーカー」として登録します。CA 証明書は `state.json` に保存し、証明書の基盤のディレクトリには置きません。メーカー ID は、CA 証明書の SHA-256 指紋の先頭 16 桁です。さらに運用者は、受け入れるデバイスを予約します（受け入れ予約）。

最後に、デバイスが出荷時証明書で TLS を張り、証明書発行サービスの `POST /enroll/v1/svid` を呼びます。URI SAN のない証明書がトークンなしで提示されると、証明書発行サービスは出荷時証明書として扱います。信頼するメーカーの CA までパスを検証し、`clientAuth` を確かめてから `serialNumber` を取り出します（`verifyIDevIDLocked`）。

こうして発行される身元証明書は、通常のクライアントの身元証明書と同じです。発行するのは発行 CA で、有効期間は既定 24 時間、取得方式は `enrolled` です。発行の記録の種類だけが `zero-touch` になります。2 回目からは出荷時証明書ではなく、現在の身元証明書で更新します。これも通常の enrolled と同じです。

### 鍵と証明書の置き場所

`deploy/70-ztp-device.sh` が使うメーカー CA は `.state/factory/northstar/ca.crt` と `ca.key`（`0600`）にあります。同じスクリプトが作る出荷時証明書は `.state/factory/northstar/devices/<シリアル番号>/device.crt` と `device.key` で、VM では `/etc/margo/idevid/` に置きます。

デバイスシミュレーターは、別の模擬メーカーを持ちます。模擬メーカー CA は `.state/margo/sim/manufacturer/ca.crt` と `ca.key` です。模擬デバイスの出荷時証明書と身元証明書は `.state/margo/sim/devices/<シリアル番号>/idevid.*` と `svid.*` です。

トラストアンカーのローテーションは、メーカーの系統には関係しません。ローテーションのあとも、ゼロタッチ登録したデバイスは通常のデバイスと同じです。身元証明書の更新で、新しい発行 CA の身元証明書を受け取ります。

## ファイルの一覧（Gateway、.state/margo/data/pki/）

Gateway の証明書と鍵は、すべて `.state/margo/data/pki/` にあります。次の表は、ファイルを探すときに引くための一覧です。「モード」の列はファイルのパーミッションで、証明書と鍵が対になっている行は「証明書 / 鍵」の順に書いています。

| ファイル | 内容 | モード |
|---|---|---|
| `root.crt`、`root.key` | 現在のトラストアンカー | `0644` / `0600` |
| `issuing.crt`、`issuing.key` | 現在の発行 CA | `0644` / `0600` |
| `root-next.*`、`issuing-next.*` | ローテーション中の後継（`published`、`switched` のときだけ） | 同上 |
| `retired/<時刻>/` | 廃止したルート CA と発行 CA | |
| `infra-ca.crt`、`infra-ca.key` | インフラ CA | `0644` / `0600` |
| `margo-infra-ca.crt` | インフラ CA の証明書（配布用） | `0644` |
| `tls-server.crt`、`tls-server.key` | 証明書発行サービスとレジストリのサーバー証明書 | `0644` / `0600` |
| `wfm-svid.crt`、`wfm-svid.key` | 管理サーバーの身元証明書 | `0644` / `0600` |
| `clients/<clientId>.crt`、`.key` | installed モードのクライアントの身元証明書と鍵（以前の flightctl モードで作ったもの。今は作りません） | `0600` |
| `oidc-signing.key` | flightctl 用 JWT の署名鍵（RSA 3072） | `0600` |

## flightctl 側の証明書（flightctl モードのみ）

flightctl モードでは、Margo の系統とは別に flightctl 自身の証明書が加わります。Gateway が flightctl を操作し、エージェントが flightctl に接続するためです。

flightctl の証明書の基盤は `.state/flightctl/pki/` にあり、flightctl 同梱の `generate-certificates.sh` が作ります。API のサーバー証明書の SAN は `192.168.150.1`、`margo-flightctl-api`、`flightctl-api`、`localhost`、`127.0.0.1`、ホスト名です。

エージェントの登録用証明書は、Gateway が用意します。`GET /wfm/v1/provisioning/agent-config` が呼ばれるたびに鍵と証明書の発行申請を作り、flightctl の `flightctl.io/enrollment` 署名者で発行します。有効期間は 365 日です。

Gateway から flightctl への認証には、Gateway の OIDC 発行者が署名した JWT を使います。有効期間は 30 分で、残り 2 分で作り直します。`tools/fctl-api.sh` も同じ鍵で、有効期間 10 分の JWT を作ります。

## 現在の環境について

この環境では、2026-12-10（UTC）にローテーションを一度実行しています。最初のルート CA は廃止済みで、`pki/retired/` にあります。
