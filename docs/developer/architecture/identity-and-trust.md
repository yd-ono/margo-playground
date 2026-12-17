**日本語** | [English](identity-and-trust.en.md)

# アイデンティティと信頼

この文書は、ゲートウェイの証明書まわりを読んだり直したりする開発者のためのものです。読み終えると、どの証明書がどこで作られ、デバイスがどうやって身分証明書を手に入れ、ルート CA をどう無停止で入れ替えるかがわかります。

Margo では、アプリを配る管理サーバー（Workload Fleet Manager）と、デバイスで動く管理クライアント（Workload Fleet Manager Client）が、互いに身分証明書を見せ合ってから話します。その決まりが、Margo の認証・認可フレームワーク（Margo Identity and Authorization Framework、[仕様](https://docs.margo.org/specification/identity/identity-framework/#framework-overview)）です。このデモはそれに従い、身元証明書（SPIFFE Verifiable Identity Document）を使う相互 TLS で通信します。

実装は `src/internal/gateway/identity.go`、`mis.go`、`src/internal/client/identity.go`、`src/pkg/spiffe` にあります。

## 2 つのモードでの位置付け

まず、どのモードで何が動くかを押さえておきます。クライアントの身元証明書を持つのは、standalone モードの管理クライアントだけです。

flightctl モードのデバイスには Margo 管理クライアントがなく、Margo の資格情報も持ちません。そのため身元は、flightctl 自身の仕組み（エージェントの登録と管理用証明書）で確かめます。

一方で、管理サーバーの身元証明書、トラストバンドル（信頼する CA 証明書の束）、証明書発行サービス（Margo Identity Service）、ローテーションはどちらのモードでも動いています。API プレイグラウンド、準拠テスト、外部のクライアントがワークロード管理 API（Workload Management API）を使うときに、これらが必要になるからです。

## 証明書の基盤の構成

ゲートウェイの証明書の基盤は、目的の違う 2 系統に分かれています。1 つは身元証明書を発行するためのトラストドメインの CA 階層です。もう 1 つは、クライアントが証明書発行サービスとレジストリを最初に検証するためのインフラ TLS の CA です。

どちらも `margo-gateway init-pki` が最初に一度だけ作り、ゲートウェイの `/data/pki`（ホストでは `.state/margo/data/pki`）に置きます。次の図は、3 つの系統の CA と、そこから発行される証明書の関係を描いたものです。

```mermaid
flowchart TD
    subgraph td["トラストドメイン margo.demo（身元証明書用）"]
        root["ルート CA（トラストアンカー）<br/>root.crt / root.key<br/>Margo Trust Domain Root CA（10 年）"]
        iss["発行用中間 CA（証明書発行サービス）<br/>issuing.crt / issuing.key<br/>（3 年）"]
        wfm["管理サーバーの身元証明書<br/>wfm-svid.crt / .key（30 日）"]
        cli["クライアントの身元証明書<br/>（既定 24 時間）"]
        root --> iss --> wfm
        iss --> cli
    end
    subgraph infra["インフラ TLS（初期信頼アンカー）"]
        ica["インフラ CA<br/>infra-ca.crt / infra-ca.key<br/>Margo Demo Infrastructure TLS CA（10 年）"]
        tls["サーバー証明書<br/>tls-server.crt / .key<br/>証明書発行サービスとレジストリ"]
        ica --> tls
    end
    subgraph mfr["メーカー（ゼロタッチ登録）"]
        mca["メーカー CA（25 年）"]
        idev["出荷時証明書（20 年）"]
        mca --> idev
    end
```

身元証明書は短命で、ルート CA と中間 CA は長命です。つまり、日々入れ替わるのは末端の証明書だけで、CA の入れ替えはまれな大仕事になります。その大仕事を安全に進める手順が、後で述べるローテーションです。

図では省きましたが、発行用中間 CA の証明書名は `Margo MIS Issuing CA` です（ローテーションで作る後継には世代の番号が付きます）。

図の「メーカー」のまとまりにあるメーカー CA と出荷時証明書（Initial Device Identifier。メーカーが工場で入れる証明書）は、ゲートウェイの証明書の基盤には含まれません。メーカー役（`src/pkg/factory`）が作ります（[zero-touch-and-fleet.md](zero-touch-and-fleet.md#メーカー役srcpkgfactory)）。

### 初期信頼アンカー

インフラ CA は、クライアントが証明書発行サービスとレジストリに初めてつなぐときの「初期信頼アンカー」（Initial-Trust Anchor）です。デバイスでは `/etc/margo/initial-trust.pem` に置きます。

初めて会う相手をどう信じるかは、身分証明の仕組みでいちばん弱いところです。このデモでは、初めて接続した相手をそのまま信じる方式（Trust On First Use）は使いません（[Initial Trust Bootstrap](https://docs.margo.org/specification/identity/tls-requirements/#initial-trust-bootstrap)、[Initial-Trust Anchors and Pins](https://docs.margo.org/specification/identity/credential-provisioning/#initial-trust-anchors-and-pins)）。

### ファイル一覧

次の表は、`/data/pki` に置かれるファイルの一覧です。コード（`InitPKI`、`loadPKI`、`ensureWFMSVID`、`clientSVID`、`rotPublish`、`rotRetire`、`newOIDCIssuer`）から読み取ったもので、調べものの際に引いて使ってください。

| ファイル | 内容 |
|---|---|
| `root.crt`、`root.key` | 現在のトラストアンカー |
| `issuing.crt`、`issuing.key` | 現在の発行用中間 CA（証明書発行サービス） |
| `root-next.*`、`issuing-next.*` | ローテーション中の後継 CA（`published` と `switched` の間だけ存在） |
| `retired/<日時>/` | ローテーションで退役した旧 CA |
| `wfm-svid.crt`、`wfm-svid.key` | 管理サーバー自身の身元証明書。期限まで 15 日を切るか、発行 CA が変わると再発行します |
| `clients/<client-id>.crt`、`.key` | installed モードのクライアント用に管理サーバーが作った鍵と身元証明書（`clientSVID`。今は呼び出し元がなく、デバイスでは使いません） |
| `infra-ca.crt`、`infra-ca.key` | インフラ TLS の CA |
| `tls-server.crt`、`tls-server.key` | 証明書発行サービス（`:9443`）とレジストリのサーバー証明書。SAN は `init-pki -hosts` で指定します |
| `margo-infra-ca.crt` | インフラ CA の証明書（公開用）。`30-margo.sh` がホストとデバイスの信頼アンカーとして配ります |
| `oidc-signing.key` | flightctl 向け OIDC トークンの署名鍵 |

## SPIFFE ID

身元証明書には、持ち主が誰かを表す SPIFFE ID が URI として入っています。その形は `pkg/spiffe` で決めています（[身元の表し方（管理サーバーの身元確認プロファイル）](https://docs.margo.org/specification/identity/wfm-identity-profile/#identity-representation)）。

このデモのトラストドメインは `margo.demo`、`wfm-id` は `flightctl-wfm` です（`deploy/env.sh` の `MARGO_TRUST_DOMAIN`、`MARGO_WFM_ID`）。したがって管理サーバーの ID は `spiffe://margo.demo/margo/wfm/flightctl-wfm` です。管理クライアントは、その下に自分の ID を付けた `spiffe://margo.demo/margo/wfm/flightctl-wfm/client/<client-id>` になります。

ゲートウェイは TLS ハンドシェイクで、クライアント証明書の SPIFFE ID が自分のトラストドメインと `wfm-id` の下にあることを確かめます。さらに、受け入れ済みクライアントの一覧（`state.json` の `clients`）と照合して認可します（[gateway.md](gateway.md#認証と認可)）。

身元証明書の SPIFFE ID は、申請者ではなく発行者が決めます。証明書の発行申請（Certificate Signing Request）の SAN に別の ID が書かれていても無視し、イベントに記録するだけです。デバイスが自分で名乗った ID をそのまま信じない、ということです。

## 証明書発行サービスのエンドポイント

証明書発行サービス（[仕様での役割](https://docs.margo.org/specification/identity/identity-framework/#the-mis-role)）は、身元証明書の発行とトラストバンドルの配布を受け持つ窓口です。ゲートウェイの `:9443`（ホストの `192.168.150.1:9443`）で、インフラ CA のサーバー証明書を使って HTTPS で動きます。

まだ身元証明書を持たないデバイスも訪れる窓口なので、クライアント証明書は任意です（`RequestClientCert`）。エンドポイントは次の 3 つです。

- `GET /.well-known/margo` はディスカバリー文書です。`trustDomain` と `trustBundleUri` を返します（[Discovery Document Endpoint](https://docs.margo.org/specification/identity/trust-bundle-and-discovery/#discovery-document-endpoint)）。
- `GET /.well-known/spiffe/bundle.json` は SPIFFE のトラストバンドル（鍵セットの形式。JSON Web Key Set）です。`spiffe_sequence` と `spiffe_refresh_hint`（既定 300 秒）を含み、ETag と 304 に対応します（[Trust Bundle Retrieval Endpoint](https://docs.margo.org/specification/identity/trust-bundle-and-discovery/#trust-bundle-retrieval-endpoint)）。
- `POST /enroll/v1/svid` は、enrolled モードの発行申請に署名します。要求は `Content-Type: application/pkcs10` で、応答は `application/pem-certificate-chain` の 201 です（[発行申請による発行](https://docs.margo.org/specification/identity/credential-provisioning/#issuance-by-csr)）。

バンドルの取得時にクライアントが身元証明書を提示すると、ゲートウェイはそのクライアントがどの `spiffe_sequence` を受け取ったかを記録します（`noteBundleFetch`）。この記録は、ローテーションの伝播を確かめるときに使います。

## 身元証明書の取得方法

デバイスが身元証明書を手に入れる方法（[Acquisition Modes](https://docs.margo.org/specification/identity/credential-provisioning/#acquisition-modes)）は、`enrolled` と `installed` の 2 つです。違いは、秘密鍵をどこで作るかにあります。既定は `enrolled` です（`GlobalSettings.DefaultAcquisition`）。

`enrolled` では、デバイス自身が鍵（ECDSA P-256）を作り、`/var/lib/margo/identity` に 0600 で保存します。そのうえで発行申請を `/enroll/v1/svid` に送り、証明書チェーンを受け取ります。更新のときは、現在の身元証明書で認証した発行申請を送り、鍵も新しくします。秘密鍵がデバイスの外に出ないので、standalone のデバイスはこちらを使います。

`installed` では、管理サーバーが鍵を作り（`clients/<id>.*`）、運用者の配布経路で `/etc/margo/svid.crt` と `svid.key` に置く想定です。更新も管理サーバーが作り直して配り直します。

ただし、このデモのデバイスでは `installed` を使えません。理由はモードで違います。standalone には鍵を安全に届ける配布経路がないため、`POST /wfm/v1/clients/{id}/acquisition` で `installed` を選ぶと 409 を返します。flightctl ではデバイスに Margo の資格情報そのものがないため、`acquisition`、`rotate-svid`、`reenroll`、`sign-csr` がどれも 409 を返します。

### 登録の流れ（enrolled）

ここでは、standalone のデバイスが初めて身元証明書を受け取るまでを追います。鍵になるのは、一度しか使えない登録トークンです。次の図は、運用者がクライアントを登録してから、デバイスが相互 TLS でワークロード管理 API につなぐまでのやりとりです。

```mermaid
sequenceDiagram
    autonumber
    participant OP as 運用者 / デプロイスクリプト
    participant GW as Margo Gateway
    participant CL as 管理クライアント

    OP->>GW: POST /wfm/v1/clients（standalone）
    GW->>GW: 受け入れリストに追加し、使い捨ての登録トークンを作成<br/>（state.json にトークンとハッシュを保存し、消費したら消す）
    GW-->>CL: 登録トークンを配布（ブートストラップスクリプト）
    CL->>CL: ECDSA P-256 の鍵を作り、発行申請を作成
    CL->>GW: POST :9443/enroll/v1/svid<br/>Authorization: Bearer（登録トークン）
    GW->>GW: トークンのハッシュでクライアントを特定し、状態と取得方法を確認
    GW->>GW: 発行 CA で身元証明書を発行し、トークンを消費
    GW-->>CL: 201 証明書チェーン（PEM）
    CL->>CL: 鍵との一致、SPIFFE ID、バンドルまでの検証を確認して保存
    CL->>GW: ワークロード管理 API へ相互 TLS で接続
```

ポイントは、トークンが一度で消えることと、クライアントが受け取ったチェーンを自分でも検証することです。ゲートウェイ側だけでなく、デバイス側も相手を疑ってかかります。

### 要求の見分け方

`POST /enroll/v1/svid` には、初回の登録、身元証明書の更新、ゼロタッチ登録の 3 種類の要求が届きます。`EnrollCSR` は、何で認証してきたかを見て、これらを見分けます。次の図はその判断の順序と、失敗したときに返す状態コードです。

```mermaid
flowchart TD
    A["POST /enroll/v1/svid"] --> B{"クライアント証明書があり<br/>URI SAN なし・トークンなしか"}
    B -- "はい" --> Z["ゼロタッチ登録<br/>出荷時証明書を検証（ztpOnboardLocked）"]
    B -- "いいえ" --> C{"URI SAN のある<br/>クライアント証明書か"}
    C -- "はい" --> R0{"身元証明書として有効か"}
    R0 -- "いいえ" --> X2["401"]
    R0 -- "はい" --> R{"受け入れリストにあるか"}
    R -- "はい" --> RN["更新（renewal）"]
    R -- "いいえ" --> X3["403"]
    C -- "いいえ" --> D{"Bearer トークンの sha256 が<br/>EnrollTokenHash と一致するか"}
    D -- "はい" --> FI["初回の登録"]
    D -- "いいえ・なし" --> X1["401"]
    RN & FI --> E{"active か"}
    E -- "いいえ" --> X4["403"]
    E -- "はい" --> F{"取得方法が enrolled か"}
    F -- "いいえ" --> X5["409"]
    F -- "はい" --> OK["身元証明書を発行（201）"]
```

URI SAN のない証明書は身元証明書ではなく、メーカーの出荷時証明書とみなします。これがゼロタッチ登録の入り口です。ゼロタッチ登録は standalone の独自拡張で、信頼するメーカーの出荷時証明書として検証し、受け入れ予約からクライアントを作ります（[zero-touch-and-fleet.md](zero-touch-and-fleet.md#ゼロタッチ登録)）。

証明書発行サービスでの登録は、総当たりを防ぐため、アドレスごとに毎分 30 回までに制限しています。なお、flightctl モードで登録申請を承認するときは、登録トークンを作らず、SPIFFE ID も空にします。

### 手動での往復

デバイスがネットワーク越しに証明書発行サービスへ届かない場合もあります。そのために、発行申請とチェーンを人の手で運ぶ往復（[Chain Ingestion](https://docs.margo.org/specification/identity/credential-provisioning/#chain-ingestion)）も用意しています。

1. デバイスが発行申請を `/var/lib/margo/identity/svid.csr` に書き出します。
2. 運用者が UI に貼り付けると、`POST /wfm/v1/clients/{id}/sign-csr` で署名します。
3. チェーンを配布経路（`importChain`）でデバイスへ届けます。クライアントは、自分の鍵を証明するチェーンだけを取り込みます。

### 更新のきっかけ

身元証明書は既定で 24 時間しか持たないので、クライアントは自分で早めに更新します。クライアントの `ensureIdentity` は、次のどれかに当てはまると登録をやり直します（[身元証明書の有効期間の目安](https://docs.margo.org/specification/identity/identity-lifecycle/#svid-lifetime-guidance)）。

- 鍵に対応する身元証明書がない
- 身元証明書の期限が切れた
- 有効期間の半分を過ぎた
- 運用者が更新を求めた（`renewAfter`。UI の `rotate-svid` やローテーションの切り替えで設定されます）

半分を過ぎた時点で更新するのは、ゲートウェイが一時的に止まっていても、期限切れまでに再挑戦する余裕を残すためです。

## トラストアンカーのローテーション

ルート CA を入れ替えるのは、走っている車のタイヤを替えるような作業です。いきなり新しい CA に切り替えると、まだ古いバンドルしか持たないクライアントは、新しい証明書を信じられずに通信が切れてしまいます。

そこでゲートウェイは、新旧の CA を一時的に並べて信頼させ、全員に行き渡ってから切り替える手順（[Trust Anchor Rotation Playbook](https://docs.margo.org/specification/identity/identity-lifecycle/#trust-anchor-rotation-playbook)）を実装しています。状態は `settings.rotation.phase` に保存し、`idle`、`published`、`switched` の 3 つを行き来します。次の図はその状態遷移です。

```mermaid
stateDiagram-v2
    [*] --> idle
    idle --> published: publish
    published: published
    published: 伝播を待つ（各クライアントが新しいバンドルを取得）
    published --> idle: abort
    published --> switched: switch
    switched --> idle: retire
```

それぞれの操作で行うことは次のとおりです。

- publish: 後継 CA を作り、バンドルに新旧両方を載せます。
- abort: 後継 CA を取り下げます。
- switch: 発行を後継 CA に切り替え、全クライアントに更新を求めます。
- retire: 旧 CA を退役させ、後継を現行にします。

引き返せるのは `published` の間だけで、`switched` に進んだあとは前へ進むしかありません。操作は `POST /wfm/v1/identity/rotation/{step}`（`step` は `publish`、`switch`、`retire`、`abort`）で、現在の状況は `GET /wfm/v1/identity/rotation` で取得します。

### 手順の中身

各段階でゲートウェイがすることは次のとおりです。

1. publish（`rotPublish`、`idle` のときだけ）では、`root-next` と `issuing-next` を作ります。バンドルに新旧両方のアンカーを載せ、`spiffe_sequence` を 1 増やします。
2. 次に、各クライアントが新しいバンドルを取得するのを待ちます。伝播したかどうかは `RotationState` の `Propagated` で確かめます。退役したクライアント、準拠テストと仮想のクライアント、flightctl アダプターが受け持つクライアント（`Adapted()`）は数えません。
3. switch（`rotSwitch`）では、新しい身元証明書の発行を後継 CA に切り替えます。全クライアントの `RenewAfter` を設定し、管理サーバーの身元証明書も再発行します。前提は `published` かつ伝播済みであることです。
4. retire（`rotRetire`）では、旧 CA を `retired/<日時>/` に移し、後継を `root` / `issuing` にします。バンドルから旧アンカーを外し、`spiffe_sequence` を 1 増やします。前提は `switched` かつすべての身元証明書が新しい CA 由来であることです。

途中でやめたいときは、abort（`rotAbort`）で後継 CA を削除し、バンドルを元に戻します。これは `published` のときだけ使えます。

switch と retire の前提は、`force=true` で省略できます。これは鍵が漏れたときのように、伝播や更新を待っていられない場面を想定したものです。その代わり、旧 CA 由来の身元証明書はその場で使えなくなります。

### つまずきやすい点

デモのリセット（`POST /wfm/v1/demo/reset`）は、ローテーションが `idle` でなければ `abort` を試みます。しかし `abort` は `published` でしか成功しません。そのため、`switched` まで進んだローテーションはリセットでは戻りません。
