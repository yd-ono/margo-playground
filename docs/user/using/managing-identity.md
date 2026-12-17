**日本語** | [English](managing-identity.en.md)

# 証明書と信頼を管理する

工場のネットワークでは、「この通信の相手は本当に自分のデバイスか」「この指示は本当に自分の管理サーバーから来たのか」を確かめられなければなりません。Margo は、デバイスと管理サーバー（Workload Fleet Manager。アプリを配る管理側）の双方が証明書を見せ合う相互 TLS で、この問題を解いています。

この文書は、その証明書を運用する人のためのものです。「証明書と信頼」画面を使って、デバイスの身元証明書（SPIFFE Verifiable Identity Document）の取得方式を選び、更新し、証明書の発行申請に手動で署名し、ルート CA を切り替える方法を説明します。読み終えると、Margo の信頼の仕組みを理解したうえで、通信を止めずに証明書を入れ替えられるようになります。

## 信頼の仕組み

Margo の通信は、[Margo の認証・認可フレームワーク](https://docs.margo.org/specification/identity/identity-framework/)（Margo Identity and Authorization Framework）と[管理サーバーの身元確認プロファイル](https://docs.margo.org/specification/identity/wfm-identity-profile/)に沿った SPIFFE の証明書で守られています。登場する要素は多いので、「証明書と信頼」画面の「概要」タブに並ぶ順に見ていきます。

![証明書と信頼の画面の概要タブ。タブ、管理サーバーの証明書、受け入れリストに番号を付けている](../../images/screens/ja/identity.png)

- ① タブで、「概要」「ルート CA の切り替え」「証明書の受け取り方」を切り替えます。
- ② 管理サーバー自身の証明書です。SPIFFE ID、発行者、有効期限、信頼の起点（ルート CA）などが並びます。
- ③ 受け入れリストです。通信を許可するクライアントと、受け取り方、証明書の期限、状態が並びます。

まず、トラストドメインです。このデモでは `margo.demo` で、すべての SPIFFE ID はこの名前で始まります（[Identity Model](https://docs.margo.org/specification/identity/identity-framework/#identity-model)）。管理サーバー自身も証明書を持ち、その ID は `spiffe://margo.demo/margo/wfm/flightctl-wfm` です。これがワークロード管理 API のサーバー証明書です（[管理サーバーの身元](https://docs.margo.org/specification/identity/wfm-identity-profile/#wfm-identity)）。

次に、証明書を発行する側です。信頼の起点となるルート CA と、実際に署名する発行用 CA があります。中間 CA である発行用 CA は、証明書と一緒にチェーンで届けます（[X.509 身元証明書のプロファイル](https://docs.margo.org/specification/identity/svids/#x509-svid-profile)）。

検証する側は、どのルート CA を信頼すればよいかを知る必要があります。そのための信頼する CA の一覧が、SPIFFE bundle（トラストバンドル）です。鍵セット（JSON Web Key Set）の形で、`spiffe_sequence` と `spiffe_refresh_hint` を持ち、証明書発行サービスの `/.well-known/spiffe/bundle.json` で公開しています（[Trust Bundle Retrieval Endpoint](https://docs.margo.org/specification/identity/trust-bundle-and-discovery/#trust-bundle-retrieval-endpoint)）。

証明書が正しいだけでは、通信は許されません。管理サーバーは、通信を許可するクライアントの SPIFFE ID を受け入れリストに持っています（[Authorization](https://docs.margo.org/specification/identity/wfm-identity-profile/#authorization)）。最後に、初期トラストアンカーがあります。デバイスが最初に証明書発行サービスとレジストリを確かめるための CA です（[Initial-Trust Anchors and Pins](https://docs.margo.org/specification/identity/credential-provisioning/#initial-trust-anchors-and-pins)）。

構成の詳細は [証明書の構成](../references/certificate-architecture.md) を参照してください。

## 証明書の受け取り方

デバイスが自分の身元証明書（デバイスの身分証明書）をどう受け取るかを、受け取り方（acquisition mode）と呼びます。仕様は 2 つの方式を決めています（[Acquisition Modes](https://docs.margo.org/specification/identity/credential-provisioning/#acquisition-modes)）。

1 つは enrolled です。デバイスが自分で鍵を作り、証明書の発行申請（Certificate Signing Request）を証明書発行サービス（Margo Identity Service）に送って署名してもらいます。このデモでは、クライアントが ECDSA P-256 の鍵を `/var/lib/margo/identity/svid.key`（0600）に作り、その申請を証明書発行サービスの `POST /enroll/v1/svid` に送ります。秘密鍵がデバイスの外に出ないので、既定で推奨の方式です。

もう 1 つは installed です。証明書発行サービスが鍵と証明書を作り、運用者の経路でデバイスに配ります。このデモのデバイスは installed を使えません（[下の節](#installed-方式について)）。

### enrolled 方式で起きていること

次の図は、enrolled 方式で最初に証明書を受け取り、のちに更新するまでの流れです。

```mermaid
sequenceDiagram
  autonumber
  participant C as 管理クライアント（デバイス）
  participant M as 証明書発行サービス
  C->>C: 鍵を作る（鍵はデバイスの外に出ない）
  C->>M: POST /enroll/v1/svid（証明書の発行申請と 1 回限りの登録トークン）
  M->>M: SPIFFE ID を決め、身元証明書に署名
  M-->>C: 身元証明書チェーン
  C->>C: 登録トークンを消す
  Note over C,M: 有効期間の半分が過ぎたら
  C->>C: 新しい鍵を作る
  C->>M: POST /enroll/v1/svid（新しい証明書の発行申請、いまの身元証明書で TLS 認証）
  M-->>C: 新しい身元証明書チェーン
  C->>C: 再起動せずに新しい証明書でつなぎ直す
```

最初の申請と更新の申請では、本人確認の方法が違う点に注目してください。最初の申請では、1 回だけ使える登録トークン（`/etc/margo/enrollment-token`）で認証します。トークンはインストールスクリプトに入れて届け、使い終わると消えます。更新の申請では、いまの身元証明書を使った TLS クライアント認証で本人を確かめます。

また、SPIFFE ID を決めるのは発行する側の証明書発行サービスです。証明書の発行申請に書かれた SAN は参考にとどめます（[証明書の発行申請による発行](https://docs.margo.org/specification/identity/credential-provisioning/#issuance-by-csr)）。デバイスが勝手に別の名前を名乗れないようにするためです。

### 設定

受け取り方と寿命は、「証明書の受け取り方」タブで設定し、「保存」を押します。API は `PUT /wfm/v1/identity/settings` です。

![証明書の受け取り方タブ。既定の受け取り方、申請を貼る欄、署名するに番号を付けている](../../images/screens/ja/identity-enrollment.png)

- ① 新しく登録するクライアントの受け取り方を選びます。
- ② 証明書の発行申請を貼り付ける欄です（[証明書の発行申請に手動で署名する](#証明書の発行申請に手動で署名する)）。
- ③ 「署名する」で、選んだクライアントの申請に署名します。

「新しいデバイスの受け取り方（既定）」は、新しく登録するクライアントの方式で、既定は enrolled です。「証明書の有効期間（時間）」は身元証明書の寿命で、既定は 24 時間です。「一覧を取り直す間隔の目安（spiffe_refresh_hint・秒）」は bundle の `spiffe_refresh_hint` です。ルート CA の切り替えを試すときは 60 秒にすると、待ち時間が短くなります。

クライアントは、寿命の半分が過ぎると自動で更新します。すぐに更新させたいときは、デバイスの詳細の「証明書」タブで「更新を指示」を押してください。更新では鍵も新しくなります。寿命の目安は、仕様の [身元証明書の有効期間の目安](https://docs.margo.org/specification/identity/identity-lifecycle/#svid-lifetime-guidance) を参照してください。

### installed 方式について

デバイスを installed 方式に切り替えることは、どちらのモードでもできません。

standalone モードでは、管理サーバーが作った鍵をデバイスへ安全に届ける経路がないためです。`acquisition` 操作で installed を指定すると 409 になります。flightctl モードでは、そもそもデバイスが Margo の証明書を持たないため、`acquisition` 操作そのものが 409 になります。

## 証明書の発行申請に手動で署名する

自動の申請を使わず、運用者が証明書の発行申請に署名して証明書を届ける手順も試せます（standalone モード）。署名済みのチェーンをあとから取り込む流れで、仕様の [Chain Ingestion](https://docs.margo.org/specification/identity/credential-provisioning/#chain-ingestion) に当たります。次の図は、その流れです。

```mermaid
flowchart LR
  a["デバイスの<br/>svid.csr をコピー"] --> b["「証明書の発行申請に<br/>手動で署名」に貼る"]
  b --> c["クライアント ID を選び<br/>「署名する」"]
  c --> d["client-config の svidChain で<br/>デバイスに届く"]
  d --> e{"クライアントが<br/>チェーンを検証"}
  e -- "合う" --> f(["取り込む"])
  e -- "合わない" --> g(["理由をログに記録"])
```

手順は次のとおりです。

1. デバイスの `/var/lib/margo/identity/svid.csr` の中身をコピーします。ターミナルで `sudo cat` を使うと表示できます。
2. 「証明書の受け取り方」タブの「証明書の発行申請に手動で署名」で、クライアント ID を選びます。申請を貼り付け（[設定](#設定) の画面の②）、「署名する」（同じ画面の③）を押します。
3. 署名したチェーンが、ベンダー拡張 `client-config` の `svidChain` で、デバイスの `/var/lib/margo/import/svid-chain.pem` に届きます。
4. クライアントは、自分の鍵を証明しているチェーンだけを取り込みます。

取り込む前に、クライアントは 3 つのことを確かめます。証明書が自分の鍵を証明していること、SPIFFE ID が管理クライアントの形で自分のトラストドメインであること、bundle のルート CA まで RFC 5280 のパス検証が通ることです。どれかが合わなければ、理由がわかるエラーを記録します。

flightctl モードのデバイスへの署名は 409 になります。

## ルート CA を切り替える

ルート CA（トラストアンカー）も、いつかは入れ替える必要があります。期限が来たときや、鍵が漏れたおそれがあるときです。ただし、いきなり入れ替えると、新しい CA をまだ知らないデバイスとの通信が切れてしまいます。

そこで仕様の [Trust Anchor Rotation Playbook](https://docs.margo.org/specification/identity/identity-lifecycle/#trust-anchor-rotation-playbook) は、4 つの手順で少しずつ入れ替える方法を決めています。このデモでは「ルート CA の切り替え」タブで操作し、すべての手順の間、アプリとワークロード管理 API の通信は止まりません。次の図は、切り替えの状態の移り変わりです。

```mermaid
stateDiagram-v2
  idle: 未開始（ルート CA は 1 つ）
  published: 新 CA を公開済み（新旧の 2 つ）
  published: ② 全デバイスに行き渡るのを待つ
  switched: 発行を切り替え済み（新しい CA で発行）
  [*] --> idle
  idle --> published: ① 切り替えを開始
  published --> idle: 切り替えを中止
  published --> switched: ③ 新しい CA で発行を開始
  switched --> idle: ④ 古いルート CA を外す
```

図のとおり、新旧 2 つの CA を同時に信頼する期間を設けるのがこの方法の要です。手順は次のとおりです。

1. 「切り替えを開始」を押します。新しいルート CA と発行用 CA を作り、bundle に新旧両方を載せます。このとき `spiffe_sequence` が増えます。
2. 待ちます。「各デバイスの進み具合」の「持っている一覧」が、全クライアントで「最新」になれば次に進めます。
3. 「新しい CA で発行を開始」を押します。以後の身元証明書は新しいルート CA につながります。管理サーバーの身元証明書を作り直し、クライアントに更新を求めます。「新しい証明書」と「管理サーバーの証明書は発行中の CA のもの」がすべて「はい」になれば次に進めます。
4. 「古いルート CA を外す」を押します。bundle から古いルート CA を消します。古いルート CA につながる身元証明書が残っていれば、拒否されます。

次の画面は、切り替えを始める前の「ルート CA の切り替え」タブです。

![ルート CA の切り替えタブ。手順の一覧と切り替えを開始のボタンに番号を付けている](../../images/screens/ja/identity-rotation.png)

- ① 4 つの手順の一覧です。いまの手順が青い枠で示され、その手順のボタンだけが押せます。
- ② 「切り替えを開始」を押すと、手順 1 が始まります。手順が進むと、次の手順のボタンが現れます。

画面の下の「各デバイスの進み具合」で、手順 2 と 3 の待ち状態を確かめます。

手順 2 で進み具合がわかるのは、クライアントが bundle を取りに来るときに身元証明書を提示するからです。そのため証明書発行サービスは、各クライアントが持っている bundle のバージョンを把握できます。flightctl モードのデバイスは Margo クライアントを持たないので、進み具合の対象に入りません。

切り替え中、検証する側は、bundle に載っているどちらのルート CA につながる証明書も受け入れます。API は `GET /wfm/v1/identity/rotation` と `POST /wfm/v1/identity/rotation/{step}` です（`step` は `publish`、`switch`、`retire`、`abort`）。

### 手順どおりに進められないとき

手順を飛ばそうとすると、409 で拒否されます。どうしても先に進めたいときは、「待たずに進める」で強制できます。

侵害への対応などで急ぐときは、「待たずに外す（残りは無効になる）」を使います。その名のとおり、古いルート CA につながる残りの証明書は無効になります。

切り替えを取りやめたいときは、「切り替えを中止」を押します。新 CA を公開済みの間、つまり手順 3 の前なら取りやめられます。

## 通信を停止して確かめる

デバイスの詳細で「通信を停止（retire）」を押すと、有効な証明書を持っていてもワークロード管理 API が 403 `not-authorized` を返すことを確かめられます。

これは、Margo が証明書の失効をどう扱うかに関わります。仕様には、自動で失効させる仕組みがありません。その代わりに、受け入れリストからの除外、ルート CA の切り替え、短い寿命の 3 つを挙げています（[Operator Revocation Playbook](https://docs.margo.org/specification/identity/identity-lifecycle/#operator-revocation-playbook)）。このデモも、この 3 つで失効の代わりにしています。

## flightctl モードでは

flightctl モードは、既存のソフトウェア（flightctl）を Margo 仕様に準拠させる構成です。デバイスに Margo クライアントがないため、デバイス用の Margo 証明書（身元証明書）は発行しません。デバイスの身元と、Gateway とデバイスの間の通信は、flightctl の仕組み（登録時に flightctl が発行する証明書と相互 TLS）が担います。

それでも、管理サーバーの証明書、トラストバンドル、ルート CA の切り替えは意味を持ちます。flightctl モードでは、これらをワークロード管理 API を使う相手（API プレイグラウンド、仕様準拠テスト、外部の Margo クライアント）のために使います。一方、この文書の大半を占めるデバイスの証明書の手順は使えません。画面の上部にも、その説明が出ます。

## 関連する文書

- [証明書の構成](../references/certificate-architecture.md)
- [デバイスを管理する](managing-devices.md#通信を停止再開する)
- [証明書と信頼の設計](../../developer/architecture/identity-and-trust.md)
