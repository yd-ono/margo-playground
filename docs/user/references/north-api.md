**日本語** | [English](north-api.en.md)

# 北向き REST API リファレンス（/wfm/v1）

この文書は、Margo Gateway が管理画面向けに出している REST API `/wfm/v1/*` のリファレンスです。UI の裏で何が起きているかを知りたい人や、`curl` やスクリプトからデモを操作したい人に向けて書いています。

管理サーバー（Workload Fleet Manager）は、アプリを配る管理側です。この API は、その管理サーバーを運用者が操作するための窓口です。Margo 仕様が定める API ではなく、このデモ独自の管理用 API です。ただし、やり取りする文書の多くはアプリケーション記述（`margo.yaml`）や指示書（ApplicationDeployment）など、Margo の文書そのものです。

呼び出すのは UI（ブラウザー）、デプロイスクリプト、運用者の `curl` です。デバイスが使う API はこれとは別で、Margo のワークロード管理 API（Workload Management API）と証明書発行サービス（Margo Identity Service）です（[ワークロード管理 API と証明書発行サービス](wm-api.md)）。実装は `src/internal/gateway/north.go` で、ルートは `northHandler` にまとまっています。各処理の中身は `standalone.go`、`deployments.go`、`playground.go`、`demo.go`、`console.go`、`conformance.go`、`ztp.go`、`fleet.go`、`simulator.go` にあります。

## 全体像

次の図は、北向き REST がだれから呼ばれ、どこにつながっているかを描いたものです。

```mermaid
flowchart LR
  user["運用者のブラウザー"] -->|"http :8800"| ui["UI（nginx）<br/>margo-ui"]
  script["deploy/*.sh や curl"] -->|"http 127.0.0.1:8480"| north
  ui -->|"/wfm/ を中継"| north["北向き REST<br/>/wfm/v1（:8080）"]
  subgraph gw["margo-gateway"]
    north --> store[("state.json<br/>カタログ・デバイス・デプロイ")]
    north --> wm["ワークロード管理 API と証明書発行サービス<br/>（デバイス向け）"]
  end
  north -->|"取得・公開"| reg["レジストリ<br/>margo-registry"]
  north -->|"PromQL を中継"| prom["Prometheus"]
  north -->|"flightctl モードのみ"| fctl["flightctl API"]
  north -->|"standalone モードのみ"| sim["デバイスシミュレーター"]
```

ブラウザーもスクリプトも、最後は同じ `/wfm/v1` にたどり着きます。北向き REST は状態を `state.json` に保存し、デバイスにはワークロード管理 API を通じてその結果を届けます。モードによって、裏で呼ぶ相手が flightctl API かデバイスシミュレーターかに分かれます。

この文書は、作業の流れに沿って API をまとめています。まず管理サーバーの情報と設定、次にアプリをカタログに入れるレジストリとカタログを説明します。続いてデバイスを加えるデバイスとクライアント、ゼロタッチ登録、フリートを扱います。そのあとにデプロイ、API プレイグラウンド、識別情報、監視と運用が続きます。一覧表の中のパスは、先頭の `/wfm/v1` を省いて書いています。

## 接続先と共通の約束

北向き REST は `margo-gateway` コンテナの `:8080` で、平文の HTTP で待ち受けます。ホストからは `http://127.0.0.1:8480/wfm/v1/...` で呼べます。UI 経由なら `http://<ホスト>:8800/wfm/v1/...` で、nginx が `margo-gateway:8080` に中継します。

認証はありません（理由と注意は[セキュリティガイドライン](security-guidelines.md)にあります）。要求も応答も JSON です。例外は、各エンドポイントの説明に書きます。

エラーのときは、次の形の JSON が返ります。

```json
{"error": "メッセージ", "errors": [{"field": "...", "message": "..."}]}
```

ステータスコードの意味は、どのエンドポイントでも共通です。

- `400`: JSON が壊れている、または必須項目がない
- `404`: 対象がない
- `409`: 状態が競合している。standalone モードで flightctl 専用の操作を呼んだときもこれです
- `422`: 意味上の誤り（検証エラー、配置制約を満たさないなど）
- `500`: 内部エラー
- `502`: flightctl の呼び出しに失敗した（`"error": "flightctl: ..."`）か、メトリクス基盤に届かない

## 管理サーバーの情報と設定

まずは管理サーバーそのものを確かめる API です。接続を確かめるときや、いまどちらのモードで動いているかを知りたいときに使います。

`GET /wfm/v1/info` は管理サーバーの基本情報を返します。`GET /wfm/v1/overview` は件数の集計で、アプリ数、有効なクライアント数、デプロイ先数、デプロイ数と状態別の件数、設定をまとめて返します。全体設定（`GlobalSettings`）は `GET /wfm/v1/settings` で読み、`PUT /wfm/v1/settings` で更新します。`PUT` は送ったフィールドだけを上書きします。どれも成功すると `200` です。

たとえば、ホストから基本情報を取り出すと次のようになります（standalone モードの例）。

```console
curl -s http://127.0.0.1:8480/wfm/v1/info
```

```json
{
  "specification": "Margo pre-draft (Preview Release 4: Workload Management API 1.0.0-rc.4, Trust Bundle API 1.0.0-rc.4)",
  "trustDomain": "margo.demo",
  "wfmId": "flightctl-wfm",
  "wfmSpiffeId": "spiffe://margo.demo/margo/wfm/flightctl-wfm",
  "wfmEndpoint": "https://192.168.150.2:443",
  "discoveryUrl": "https://192.168.150.1:9443/.well-known/margo",
  "registry": "192.168.150.1:5050",
  "mode": "standalone",
  "southbound": "",
  "flightctlAgent": "https://192.168.150.1:7443",
  "centralOtlp": "http://192.168.150.1:4318"
}
```

`mode` は `standalone` か `flightctl` です。flightctl モードでは、`southbound` に flightctl API の URL が入ります。`GlobalSettings` のフィールドは[設定リファレンス](configuration.md#globalsettings)にあります。

## レジストリとカタログ

アプリ開発者が公開したアプリケーションパッケージ（Application Package）を、管理サーバーのカタログに取り込むための API です。Margo では、パッケージはアプリケーションレジストリ（[Application Registry](https://docs.margo.org/specification/applications/application-registry/#overview-of-api-endpoints)）に置かれます。管理サーバーはそこから取ってきて、デプロイできるアプリの一覧に加えます。

流れは「公開する → カタログに登録する → デバイスに合うかを評価する」の順です。次の表は、この流れで使う API の一覧です。

| メソッド | パス | 目的 | 主な応答 |
|---|---|---|---|
| `GET` | `/registry/repositories` | レジストリのリポジトリ一覧。種類（`application`、`compose-component`、`helm-chart`、`container-image`、`unknown`）、タグ、登録済みかどうか | `200` |
| `POST` | `/registry/publish` | アプリケーションパッケージをレジストリに公開（multipart） | `201`、`400`、`422` |
| `GET` | `/catalog` | カタログに登録したパッケージの一覧 | `200` |
| `POST` | `/catalog` | リポジトリをカタログに登録 | `201`、`422` |
| `GET` | `/catalog/{repo...}` | 登録済みパッケージの詳細（全バージョン、アプリケーション記述、リソース） | `200`、`404` |
| `DELETE` | `/catalog/{repo...}` | カタログから登録を解除 | `204`、`409`（有効なデプロイがある） |
| `GET` | `/resources/{digest}` | パッケージのリソース（アイコン、説明、ライセンス、リリースノート）。`?type=<メディアタイプ>` で `Content-Type` を決めます | `200`、`404` |
| `POST` | `/evaluate` | あるアプリのバージョンの全デプロイプロファイルを、報告済みの全デプロイ先に対して評価 | `200` |

`POST /registry/publish` は multipart フォームで送ります。`repository` が必須で、ファイルフィールド `description` に `margo.yaml` を入れます（これも必須）。そのほかのファイルはリソースとして扱います。成功すると `201` と `{"repository","tag","manifestDigest"}` が返り、検証に失敗すると `422` です。

カタログへの登録は、リポジトリ名を 1 つ送るだけです。Gateway がレジストリからパッケージを取ってきて検証し、成功すれば `201` を返します。取得や検証に失敗したときは `422` です。サンプルの Hello World なら、次のように登録できます。

```console
curl -s -X POST http://127.0.0.1:8480/wfm/v1/catalog \
  -H 'Content-Type: application/json' \
  -d '{"repository": "margo/apps/hello-world"}'
```

`POST /evaluate` には `{"repository": "...", "version": "..."}` を送ります。応答は、デプロイ先ごとの `{clientId, workloadTargetId, parent, isGateway, results}` の配列です。`results` には、プロファイル ID ごとの配置評価の結果が入ります。ID のないプロファイルは `#0` などの番号で表します。

パッケージの作り方は [Application Package を作る](../building/building-application-packages.md) を参照してください。

## デバイスとクライアント

管理サーバーにデバイスを加え、その後の面倒を見るための API です。デバイス上で管理サーバーとやり取りする部品を管理クライアント（Workload Fleet Manager Client）と呼び、北向き REST ではデバイスを「クライアント」として扱います。

モードによって、使える API がはっきり分かれます。standalone は Margo 仕様を完全に再現するリファレンス構成で、デバイスには Margo 管理クライアントがあります。flightctl は既存のソフトウェア（flightctl）を Margo 仕様に準拠させる構成で、デバイスには flightctl エージェントだけがあります。そのため、次の表では各 API がどちらのモードで使えるかを「モード」の列に示しています。

| メソッド | パス | 目的 | 主な応答 | モード |
|---|---|---|---|---|
| `GET` | `/devices` | 管理クライアントの一覧（デプロイ先、設定、身元証明書の期限、ホスト情報、flightctl の状態、`registeredInOtherMode` など） | `200` | 両方 |
| `GET` | `/enrollments` | flightctl の EnrollmentRequest の一覧 | `200`（standalone では常に空配列） | flightctl |
| `POST` | `/enrollments/{name}/approve` | 登録要求を承認し、受け入れポリシーに追加 | `200`、`422`、`409`（standalone） | flightctl |
| `POST` | `/enrollments/{name}/reject` | 登録要求を拒否 | `204`、`409`（standalone） | flightctl |
| `POST` | `/clients` | デバイスを登録（受け入れポリシーに追加） | `200`、`422`、`409`（flightctl） | standalone |
| `GET` | `/clients/{id}/bootstrap` | デバイス用のブートストラップスクリプト | `200`、`404`、`409`（flightctl） | standalone |
| `GET` | `/clients/{id}` | クライアントの詳細、現在の指示書一覧（State Manifest）、flightctl のデバイス | `200`、`404` | 両方 |
| `PUT` | `/clients/{id}/settings` | クライアント設定（ポーリング、ダウンタイム、子デバイスなど）を更新 | `200`、`422`、`409`（flightctl のデバイス） | standalone |
| `POST` | `/clients/{id}/{action}` | クライアントへの操作（[下表](#post-wfmv1clientsidaction)） | `200`、`201`、`404`、`409`、`422` | 両方（一部制限） |
| `DELETE` | `/clients/{id}` | クライアントの関係と、そのデプロイ先・デプロイの記録を削除。flightctl モードでは flightctl のデバイスも廃止 | `204`、`404` | 両方 |
| `GET` | `/clients/{id}/console` | デバイスの端末（WebSocket） | `101`、`404`、`409` | 両方（方式が違います） |
| `PUT` | `/clients/{id}/labels` | 利用者のラベル（`site`、`line` など）を置き換える | `200`、`404` | 両方 |
| `GET` | `/provisioning/agent-config` | flightctl エージェントの登録設定（YAML） | `200`、`400`、`409`（standalone） | flightctl |

`GET /devices` の `registeredInOtherMode` は、いまのモードに登録されていないデバイスにだけ付き、登録したモード（`standalone` か `flightctl`）を表します。flightctl モードでは flightctl のデバイスがないもの、standalone モードでは flightctl のデバイスしかないものです。このデバイスはポリシーの対象にならず、`POST /evaluate` の結果にも出ません。デプロイを作ろうとすると `409` です。

デバイスを加える流れも、モードで違います。次の図は、それぞれのモードで呼ぶ API の順番を並べたものです。

```mermaid
flowchart TB
  subgraph sa["standalone モード"]
    a1["POST /clients<br/>（受け入れポリシーに追加）"] --> a2["GET /clients/{id}/bootstrap<br/>（一回限りの登録トークン入り）"]
    a2 --> a3["デバイスでスクリプトを実行"]
    a3 --> a4["管理クライアントが証明書発行サービスで身元証明書を取得し<br/>ワークロード管理 API で Profile を報告"]
  end
  subgraph fc["flightctl モード"]
    b1["GET /provisioning/agent-config"] --> b2["flightctl エージェントが登録を申請"]
    b2 --> b3["POST /enrollments/{name}/approve"]
    b3 --> b4["Gateway の flightctl アダプターが<br/>flightctl の状態から Profile を作る"]
  end
```

standalone モードでは、運用者が先にデバイスを登録し、デバイスが自分で身元証明書（SPIFFE Verifiable Identity Document）を取りに来ます。一方で flightctl モードでは、デバイスの申請を運用者が承認します。デバイスの特性（Profile）は、Gateway が flightctl の情報から代わりに作ります。

### POST /wfm/v1/enrollments/{name}/approve（flightctl）

flightctl エージェントからの登録申請を承認し、そのデバイスを管理サーバーの受け入れポリシーに加えます。要求の例は次のとおりです。

```json
{"clientId": "edge-01", "labels": {"margo.org/k8s": "true"}}
```

`clientId` は必須で、英数字と `.`、`-`、`_` だけが使えます。不正な名前なら `422` です。`labels` は flightctl のデバイスに付けるラベルです。`margo.org/k8s: "true"` を付けたデバイスは、Helm を使えるものとして Profile に載ります。

申請そのものに付いたラベルも、自動の承認と同じように使います。`margo.org/k8s` と `margo.org/serial` はこの登録を表すラベルとして付け直します。`site` と `line` は初期値です。初めて承認するデバイスにはそのまま付き、利用者のラベルがすでにあるデバイス（モードの切り替えで承認し直すものなど）では、利用者のラベルを残します。

`role` は指定しても、flightctl モードでは常に `device` になります。see-thru gateway として動くには Margo 管理クライアントが要るためです。同じ理由で、承認しても Margo の資格情報（SPIFFE ID、身元証明書、登録トークン）は作りません。代わりに flightctl のデバイス識別を使います。

承認先の flightctl デバイスが前回と違うときは、以前のデプロイ先（Profile）を消して作り直します。応答は `200` とクライアントの記録です。

### POST /wfm/v1/clients（standalone）

standalone モードで、デバイスを管理サーバーに登録します。登録しただけではデバイスはまだ何も知らないので、続けてブートストラップスクリプトを取り出してデバイスで実行します。

```console
curl -s -X POST http://127.0.0.1:8480/wfm/v1/clients \
  -H 'Content-Type: application/json' \
  -d '{"clientId": "edge-01", "role": "device", "k8s": false, "address": "192.168.150.11"}'
```

`clientId` は必須で、規則は承認のときと同じです。`role` は `gateway` 以外をすべて `device` として扱います。`k8s` は Kubernetes（MicroShift）を持つかどうかで、ラベル `margo.org/k8s` になります。`address` は端末機能で使う保守用アドレスで、省略できます。

クライアントは取得モード `enrolled` で登録します。ラベル `margo.org/client-id`、`margo.org/role`、`margo.org/k8s` を付け直します。同じ名前で登録し直したデバイスでは、以前の利用者のラベル（`site`、`line` など）を残します。応答は `200` とクライアントの記録です。

### GET /wfm/v1/clients/{id}/bootstrap（standalone）

登録したデバイスで実行するシェルスクリプトを返します。応答は `Content-Type: text/x-shellscript`、`Cache-Control: no-store` です。

呼ぶたびに、新しい一回限りの登録トークンを発行してスクリプトに埋め込みます。スクリプトがデバイスに書くファイルは[設定リファレンス](configuration.md#standalone-モードブートストラップスクリプトが作成)にあります。未登録のクライアントは `404` です。

### PUT /wfm/v1/clients/{id}/settings

デバイスごとの設定 `ClientSettings`（[設定リファレンス](configuration.md#clientsettings)）のうち、送ったフィールドを上書きします。

`pollingIntervalSeconds` が 5 未満なら、5 に切り上げます。`pollingWindows[].start` と `end` が `HH:MM` の形でなければ `422` です。

flightctl モードのデバイスでは `409` になります。ポーリング、ダウンタイム、子デバイスは管理クライアントの設定であり、flightctl エージェントは自分の更新方針に従うためです。

### POST /wfm/v1/clients/{id}/{action}

クライアントに対する操作を、パスの最後の `action` で選びます。証明書の更新や関係の停止など、運用中によく使う操作がここに集まっています。次の表は、使える `action` の一覧です。

| `action` | 要求ボディ | 内容 | 成功 | flightctl のデバイス |
|---|---|---|---|---|
| `retire` | なし | 関係を無効化（`status=retired`）。ワークロード管理 API は `403` を返すようになります | `200` | 使えます |
| `reinstate` | なし | 関係を再び有効化（`status=active`） | `200` | 使えます |
| `rotate-svid` | なし | 身元証明書の更新を要求（`renewAfter` を現在時刻にする） | `200` | `409` |
| `acquisition` | `{"mode": "installed" \| "enrolled"}` | 取得モードを変更。不正な値は `422`。standalone で `installed` は `409`（鍵を届ける配布経路がないため） | `200` | `409` |
| `reenroll` | なし | 新しい一回限りの登録トークンを発行し、保存した証明書チェーンを消去 | `200` | `409` |
| `sign-csr` | `{"csr": "<PEM>"}` | 運用者が証明書の発行申請（Certificate Signing Request）に手動で署名。失敗は `422` | `201` と `{chain, serial, spiffeId, notAfter}` | `409` |
| `observability` | `{"export": true \| false}` | デバイスから中央コレクターへのテレメトリ送信を許可・停止 | `200` | 使えます |

表にない `action` は `404` です。`sign-csr` 以外は、更新後のクライアントの記録を返します。

flightctl モードのデバイスで `409` になる操作は、どれも Margo の資格情報にかかわるものです。デバイスでは flightctl エージェントだけが動き、Margo クライアントの資格情報を持たないためです。たとえば edge-01 の身元証明書をすぐに更新させたいときは、次のように呼びます。

```console
curl -s -X POST http://127.0.0.1:8480/wfm/v1/clients/edge-01/rotate-svid
```

### GET /wfm/v1/clients/{id}/console

UI の端末画面が使う、ブラウザーとの WebSocket です。クエリの `cols`（既定 120、最大 500）と `rows`（既定 32、最大 200）で端末の大きさを決めます。

フレームは `v5.channel.k8s.io` 形式で、先頭の 1 バイトがチャネル番号です。接続の状態は、テキストフレームの JSON `{"status": "connecting" | "connected" | "error", "message": ...}` で知らせます。

つなぎ方はモードで違います。standalone モードでは、Gateway が SSH（ユーザー `margo`、鍵 `/ssh/id_ed25519`）でデバイスの `:22` に接続します。保守用アドレスがわからないデバイス（see-thru gateway の子デバイスなど）は `409` です。flightctl モードでは、flightctl の `/ws/v1/devices/{name}/console` を中継します。flightctl のデバイスがなければ `409` です。

### PUT /wfm/v1/clients/{id}/labels

デバイスに `site` や `line` などのラベルを付けます。ラベルは、フリートのポリシーや拠点の設定で対象を選ぶのに使います。

```json
{"site": "Osaka", "line": "line-2"}
```

送ったラベルで、利用者のラベルをすべて置き換えます。送らなかったキーは消えます。`margo.org/` で始まるキーと空のキーは無視し、既存の `margo.org/*` ラベルは残します。応答は `200` と置き換えたあとのラベル全体で、未登録のクライアントは `404` です。

flightctl モードでは、管理サーバーが 10 秒ごとに flightctl のデバイスのラベルを確かめ、管理サーバーの記録と違えば記録に合わせて置き換えます（`PATCH /api/v1/devices/{name}`）。flightctl は、承認したデバイスに登録申請のラベルをそのまま付けるため、管理サーバーで消したラベルが flightctl 側に残ることがあるからです。

### GET /wfm/v1/provisioning/agent-config（flightctl）

flightctl エージェントに渡す登録設定を作ります。クエリ `name`（必須）、`role`、`k8s=true` を受け取り、`Content-Type: application/yaml` で設定を返します。エッジ VM を作る `deploy/50-edge-vms.sh` が使います。コンテナデバイスを作る `deploy/container-devices.sh` は、さらに `serial`、`site`、`line` を渡します。これらは、登録申請のラベル `margo.org/serial`、`site`、`line` になります。

## ゼロタッチ登録

ゼロタッチ登録は、工場で証明書を入れたデバイスを、電源を入れるだけで管理サーバーに加える仕組みです。このデモ独自の拡張です（`ztp.go`）。出荷時証明書での登録は standalone モードの機能ですが、受け入れ予約とコンテナデバイスは flightctl モードでも使えます。使い方は [ゼロタッチ登録でデバイスを加える](../using/zero-touch-onboarding.md) を参照してください。

運用者は、まずメーカーの CA を信頼し、次に受け入れるデバイスのシリアル番号を予約します。次の表は、そのための API の一覧です。

| メソッド | パス | 目的 | 主な応答 |
|---|---|---|---|
| `GET` | `/ztp` | 信頼するメーカー、受け入れ予約、受け入れ待ちのデバイス、登録 URL | `200` |
| `GET` | `/ztp/image` | 全台共通のソフトウェアイメージ用スクリプト | `200`、`409`（flightctl） |
| `POST` | `/ztp/manufacturers` | メーカーの CA を信頼する | `200`、`422` |
| `PUT` | `/ztp/manufacturers/{id}` | メーカーの設定（自動で受け入れ、名前の接頭辞、既定のラベル）を変える | `200`、`404` |
| `DELETE` | `/ztp/manufacturers/{id}` | メーカーの信頼をやめる | `204` |
| `POST` | `/ztp/claims` | シリアル番号を受け入れ予約する | `200`、`422` |
| `DELETE` | `/ztp/claims/{key}` | 予約と、そのデバイスの受け入れ待ちの記録を消す | `204` |

`DELETE /ztp/claims/{key}` の `{key}` は、`<メーカー ID>|<シリアル番号>` を URL エンコードしたものです（`|` は `%7C`）。この操作では、登録済みのデバイスの記録と身元証明書は消しません。

次の図は、運用者の準備からデバイスが身元証明書を受け取るまでのやり取りです。

```mermaid
sequenceDiagram
  autonumber
  participant Op as 運用者（UI）
  participant N as 北向き REST
  participant Iss as 証明書発行サービス（:9443）
  participant Dev as デバイス<br/>（出荷時証明書入り）
  Op->>N: POST /ztp/manufacturers（メーカー CA）
  Op->>N: POST /ztp/claims（シリアル番号と名前）
  Dev->>Iss: POST /enroll/v1/svid<br/>出荷時証明書を TLS で提示し証明書の発行申請を送る
  alt 予約あり（または自動で受け入れ）
    Iss-->>Dev: 201 と身元証明書のチェーン
    Note over Dev: 以後は身元証明書でワークロード管理 API を使う
  else 予約なし
    Iss-->>Dev: 403 device-not-claimed
    Note over N: 受け入れ待ち（attempts）に記録
  end
```

デバイスが提示するのは出荷時証明書（Initial Device Identifier。メーカーが工場で入れる証明書）です。管理サーバーは、その発行元が信頼するメーカーか、シリアル番号が予約済みかを確かめます。予約がなければ断りますが、試行は記録するので、運用者はあとから UI で受け入れられます。

### GET /wfm/v1/ztp

ゼロタッチ登録の状態をまとめて返します。信頼するメーカー、受け入れ予約、受け入れ待ちのデバイスを一度に取り出せます。

```json
{"available": true, "manufacturers": [...], "claims": [...], "attempts": [...],
 "enrollmentUrl": "https://192.168.150.1:9443/enroll/v1/svid"}
```

`available` は、standalone モードなら `true` です。

`manufacturers[]` は信頼するメーカーの一覧です。各要素は `id`、`name`、`certPem`、`autoClaim`、`clientPrefix`、`defaultLabels`、`addedAt` を持ちます。`id` は、CA 証明書の SHA-256 指紋の先頭 16 桁です。

`claims[]` は受け入れ予約の一覧です。各要素は `key`（`<メーカー ID>|<シリアル番号>`）、`manufacturer`、`serial`、`clientId`、`role`、`labels`、`source`、`status`、`claimedAt`、`onboardedAt` を持ちます。`source` は `operator` か `auto`、`status` は `claimed` か `onboarded` です。

`attempts[]` は、予約のないデバイスの試行を新しい順に並べたものです。各要素は `key`、`manufacturer`、`serial`、`subject`、`from`（送信元アドレス）、`first`、`last`、`count` を持ちます。

### POST /wfm/v1/ztp/manufacturers

メーカーの CA 証明書を送り、そのメーカーが発行した出荷時証明書を信頼します。

```json
{"certPem": "-----BEGIN CERTIFICATE-----\n...", "name": "Northstar Industrial Devices", "autoClaim": false}
```

`certPem` が CA 証明書でなければ `422` です。`name` を省くと、証明書の CN を使います。

同じ CA をもう一度送ると上書きします。このとき、追加した時刻は前の値を残します。送らなかった `autoClaim`、`clientPrefix`、`defaultLabels` も前の値のままです。応答は `200` とメーカーの記録です。

### PUT /wfm/v1/ztp/manufacturers/{id}

メーカーごとの受け入れ方を変えます。送ったフィールドだけを変え、未知の ID は `404` です。

```json
{"autoClaim": true, "clientPrefix": "ns-", "defaultLabels": {"site": "Tokyo"}}
```

`autoClaim` を `true` にすると、そのメーカーの出荷時証明書を持つデバイスを予約なしで受け入れます。名前は `<clientPrefix><シリアル番号>` で、小文字にし、使えない文字を `-` に置き換えたものです。ラベルには `defaultLabels` を付けます。

### POST /wfm/v1/ztp/claims

受け入れるデバイスのシリアル番号を予約します。予約しておくと、そのデバイスは最初の接続で身元証明書を受け取れます。

```json
{"manufacturer": "e7a9ea8226f29bda", "serials": ["NS-EC300-6257BB"], "clientId": "edge-03",
 "role": "device", "labels": {"site": "Tokyo", "line": "test-line"}}
```

必須なのは `manufacturer` と `serials` です。`manufacturer` には信頼しているメーカーの ID を入れ、違えば `422` です。`serials` には 1 つ以上のシリアル番号を入れます。

名前の決め方は 2 通りあります。1 台だけなら `clientId` で名前を直接決めます。ただし、複数のシリアル番号と一緒には使えません（`422`）。`clientId` がないときは `clientPrefix` を使い、名前は `<clientPrefix><シリアル番号>` になります。

`role` は `device`（既定）か `gateway` で、ほかの値は `422` です。`labels` はデバイスに付けるラベルです。

名前が SPIFFE ID のセグメントとデバイス ID の規則に合わないときも `422` です。登録済みのデバイスを同じ名前でもう一度予約すると、送ったラベルをそのデバイスに加えます。応答は `200` と予約の配列です。

### GET /wfm/v1/ztp/image

全台に同じものを焼き込むソフトウェアイメージ用のシェルスクリプトを返します。応答は `Content-Type: text/x-shellscript`、`Cache-Control: no-store` です。

中身は `GET /wfm/v1/clients/{id}/bootstrap` と同じ形です。違うのは、1 台ごとの情報を含まない点です。登録トークンを含まず、`client.yaml` の `clientId` は空です。その代わりに、`idevidCert: /etc/margo/idevid/device.crt` と `idevidKey: /etc/margo/idevid/device.key` を指定します。Kubernetes 用にするかどうかは、登録時の `k8s` ではなくクエリ `k8s=true` で決めます。

出荷時証明書そのものはスクリプトに含まれません。出荷時証明書は、メーカーが 1 台ずつ置くものだからです。

### コンテナデバイス

コンテナデバイス（bootc の OS イメージを podman のコンテナとして起動したデバイス）を、画面から買って電源を入れるための API です（`containerdevices.go`）。どちらのモードでも使えます。コンテナを作るのはホストの仕事なので、Gateway は依頼のファイルを `<データ>/container-devices/requests/` に置くだけです。ホストの `deploy/container-devices.sh` が依頼を処理し、結果を `inventory.json` に書きます（[deploy/container-devices.sh](cli-commands.md#deploycontainer-devicessh)）。

| メソッド | パス | 目的 | 主な応答 |
|---|---|---|---|
| `GET` | `/container-devices` | コンテナデバイスの一覧、処理の状態、ホストのログ | `200` |
| `POST` | `/container-devices` | `{"count", "site", "line", "claim"}` の台数を買って電源を入れる | `202`、`422`、`503` |
| `DELETE` | `/container-devices/{name}` | 1 台（`all` ならすべて）を外す | `202`、`404`、`503` |

`GET` の応答は `{"mode", "available", "devices", "max", "status", "pending", "log"}` です。`available` は、ホスト側の仕組み（`margo-container-devices.path`）が入っていれば `true` です。`devices[]` の各要素は、`name`、`address`、`serial`、`site`、`line`、`claimed`、`mode`、`state`（コンテナの状態）に加えて、Gateway が調べた `clientId` と `phase` を持ちます。`phase` は `booting`、`waiting-for-claim`、`waiting-for-approval`（flightctl モード）、`onboarded`、`stopped` のどれかです。

`POST` の `count` は 1 以上で、合計が `max`（10 台）を超えると `422` です。`site` と `line` はラベルの値として使える文字（英数字、`.`、`-`、`_`）だけを受け付けます。`claim: true` なら、シリアル番号をデバイスの名前で受け入れ予約します。ホスト側の仕組みがないときは、`POST` と `DELETE` は `503` を返します。

flightctl モードでは、管理サーバーが 10 秒ごとに flightctl の登録申請を確かめます。申請のラベル `margo.org/serial` が受け入れ予約のシリアル番号と一致すれば、予約の名前とラベルで自動で承認します。予約のラベルと、登録申請のラベル `site`、`line` は初期値です。利用者のラベルがすでにあるデバイス（モードの切り替えで登録し直したものなど）では、利用者のラベルを残します。ゼロタッチ登録（standalone モード）でも同じです。

### 証明書発行サービスでの登録（参考）

デバイス側から見た登録の応答も、ここにまとめておきます。デバイスは出荷時証明書を TLS のクライアント証明書として提示し、登録トークンなしで証明書発行サービスの `POST /enroll/v1/svid` に証明書の発行申請を送ります（詳しくは [ワークロード管理 API と証明書発行サービス](wm-api.md#post-enrollv1svid)）。

予約がある（または自動で受け入れる）ときは、受け入れリストにクライアントを加えて身元証明書を発行し、`201` と証明書チェーンを返します。正しい出荷時証明書でも予約がなければ `403` `device-not-claimed` を返し、受け入れ待ちとして記録します。

ほかの失敗は次のとおりです。信頼するメーカーの CA につながらない、`clientAuth` がない、シリアル番号がない場合は `401` `not-authenticated` です。予約した名前を別のデバイスが使っていれば `409` `client-id-conflict`、flightctl モードでは `409` `not-supported` です。

## フリート

フリート（デバイスの集まり）をまとめて扱う API です。1 台ずつデプロイを作る代わりに、「このラベルのデバイスにはこのアプリ」というポリシーを書くと、管理サーバーが対象のデバイス全部にデプロイを作ります。フリートの管理は管理サーバーの機能（`fleet.go`）で、デバイスシミュレーター（`simulator.go`）の API も同じ節にまとめています。使い方は [フリートを管理する](../using/managing-fleets.md) を参照してください。

次の表は、フリートとシミュレーターの API の一覧です。

| メソッド | パス | 目的 | 主な応答 | モード |
|---|---|---|---|---|
| `GET` | `/fleet` | ポリシー、拠点ごとの状態、使われているラベルの値 | `200` | 両方 |
| `POST` | `/fleet/policies` | ポリシーを作る | `200`、`404`、`422` | 両方 |
| `PUT` | `/fleet/policies/{id}` | ポリシーを置き換える。バージョンか設定値が変わると、一時停止を解いて新しい展開を始めます | `200`、`404`、`422` | 両方 |
| `DELETE` | `/fleet/policies/{id}` | ポリシーと、そのデプロイを削除 | `204` | 両方 |
| `POST` | `/fleet/policies/{id}/{action}` | `pause`（一時停止）または `resume`（再開） | `200`、`404` | 両方 |
| `GET` | `/fleet/policies/{id}/export` | デプロイパターンとして書き出す（`Content-Disposition: attachment`） | `200`、`404` | 両方 |
| `POST` | `/fleet/import` | デプロイパターンを読み込む（一時停止の状態で作ります） | `200`、`422` | 両方 |
| `PUT` | `/fleet/settings` | 条件に合うデバイスに、確認の間隔・時間帯・停止時間をまとめて設定 | `200` | standalone（flightctl のデバイスは `skipped`） |
| `GET` | `/simulator` | 模擬デバイスの一覧と状態 | `200` | standalone（`available`） |
| `POST` | `/simulator/devices` | 模擬デバイスを予約して電源を入れる | `200`、`422`、`503`、`409`（flightctl） | standalone |
| `DELETE` | `/simulator/devices` | 模擬デバイスをすべて消す | `204` | standalone |

### POST /wfm/v1/fleet/policies

ポリシーを作ります。次の例は、大阪のデバイス全部に Line Monitor 2.1.0 を 4 台ずつ入れるポリシーです。

```json
{"name": "Line Monitor Osaka", "selector": {"site": "Osaka"},
 "repository": "margo/apps/line-monitor", "version": "2.1.0", "profileId": "line-monitor-compose",
 "values": {"plantId": "OSK-01"}, "batchSize": 4}
```

`name` は必須で、空なら `422` です。`description` には説明を書けます（省略可）。

`selector` は対象を選ぶラベルの条件です。すべてのキーと値が一致するデバイスが対象になり、空ならすべてのデバイスが対象です。`repository`、`version`、`profileId` は、カタログのアプリ、バージョン、デプロイプロファイルを指します。見つからなければ `404` または `422` です。`values` にはパラメーターの値を入れます。

`batchSize` は 1 組で更新する台数です。`0` なら全台を一度に更新し、負の値は `422` です。`paused` は一時停止の状態を表します。

応答は `200` とポリシーです。管理サーバーはポリシーに `id`（8 文字）、`createdAt`、`updatedAt`、`status` を付けます。

`status` には展開の進み具合が入ります。`matched` は条件に合う台数で、`deployed`、`upToDate`、`installed`、`failed`、`inProgress` は状態ごとの台数です。デプロイできなかったデバイスは `ineligible[]` に `clientId` と `reason` で並びます。`message` は展開の状況（待ち、自動停止の理由など）です。`devices[]` は 1 台ごとの `clientId`、`deploymentId`、`version`、`state`、`upToDate` で、`at` は評価した時刻です。

管理サーバーは約 8 秒ごとにポリシーを評価します。条件に合うデバイスごとに指示書（ApplicationDeployment）を作り、バージョンと設定値を合わせます。条件に合わなくなったデバイスのデプロイは削除します。

デプロイの名前は `<ポリシー名>-<クライアント ID>` です。ポリシー名は小文字にし、使えない文字を `-` に置き換え、40 文字までにしたものを使います。

対象になるのは有効なデバイスだけです。仮想クライアントと、`conformance-`・`ui-` で始まるクライアントは除きます。なお、ポリシーは管理サーバーの中だけの仕組みです。デバイスから見えるのは、普通の指示書一覧（State Manifest）だけです。

`batchSize` が 1 以上のときは、段階的に展開します。次の図は、評価のたびに管理サーバーが下す判断を描いたものです。

```mermaid
flowchart TD
  start(["評価（約 8 秒ごと）"]) --> failed{"失敗したデバイスがあり<br/>まだ更新が残っている"}
  failed -->|"はい"| pause["自動で一時停止<br/>（message に理由）"]
  failed -->|"いいえ"| paused{"一時停止中"}
  paused -->|"はい"| wait0["作成・更新はしない<br/>（削除だけ行う）"]
  paused -->|"いいえ"| budget{"導入中の台数が<br/>batchSize 未満"}
  budget -->|"はい"| next["次のデバイスの<br/>デプロイを作成・更新"]
  budget -->|"いいえ"| wait["前の組が installed になるまで待つ"]
```

ポイントは、失敗が出た時点で自動的に止まることです。不具合のあるバージョンが全台に広がる前に、運用者が気づいて対処できます。

### GET /wfm/v1/fleet

ポリシーと拠点ごとの状態をまとめて返します。UI のフリート画面が使います。

```json
{"policies": [...],
 "sites": [{"site": "Osaka", "lines": ["line-2"], "devices": 10, "online": 10,
            "deployments": {"installed": 10}, "versions": {"com-margo-demo-line-monitor@2.1.0": 10}, "simulated": 10}],
 "labels": {"line": ["line-1", "line-2", "test-line"], "site": ["Nagoya", "Osaka", "Tokyo"]}}
```

`sites[].site` は `site` ラベルの値です。ラベルのないデバイスは `"(未設定)"` にまとめます。`sites[].online` は、最後の通信から 3 分以内のデバイスの数です。`labels` は、`margo.org/` 以外のラベルのキーと値の一覧です。

### デプロイパターン

ポリシーは、ファイルに書き出して別の環境に持ち込めます。この持ち運べる形をデプロイパターンと呼びます。

`GET /wfm/v1/fleet/policies/{id}/export` は、ポリシーから ID と状態を除いた次の文書を返します。`POST /wfm/v1/fleet/import` に同じ文書を送ると、一時停止のポリシーとして作ります。読み込んだ直後に展開が始まらないので、内容を確かめてから再開できます。`kind` が違うと `422` です。

```json
{"kind": "x-margo-demo-deployment-pattern", "name": "...", "description": "...", "selector": {...},
 "repository": "...", "version": "...", "profileId": "...", "values": {...}, "batchSize": 4}
```

### PUT /wfm/v1/fleet/settings

条件に合うデバイスに、ポーリングの設定をまとめて届けます。たとえば東京の拠点だけ、確認を深夜 2 時から 4 時に限るには次のように送ります。

```json
{"selector": {"site": "Tokyo"}, "pollingWindows": [{"start": "02:00", "end": "04:00"}]}
```

`selector` は対象のラベルの条件で、空ならすべてのデバイスです。`pollingIntervalSeconds` は、1 以上のときだけ確認の間隔を変えます。`pollingWindows` を送ると、確認してよい時間帯を置き換えます（空の配列で制限なし）。`downtime` を送ると、停止時間を置き換えます。

応答は `{"changed": [...], "skipped": [...]}` です。flightctl モードのデバイスは変えずに `skipped` に入れます。変えたデバイスには、すぐに設定を届けます。

これらの設定項目は、仕様の [Extended Workload Fleet Manager Client Downtime](https://docs.margo.org/specification/margo-management-interface/api-requirements-and-security/#extended-wfm-client-downtime) にあたります。

### POST /wfm/v1/simulator/devices

実機がなくてもフリートを試せるように、模擬デバイスをまとめて作ります。次の例は、大阪の line-2 に 10 台を加えます。

```json
{"count": 10, "site": "Osaka", "line": "line-2"}
```

`count` は 1〜200 で、範囲外は `422` です。`site` は必須で、`line` は省略できます。`model` は型番で、省くとシミュレーターの既定の `KE-100 Edge Node` になります。

Gateway は次の順に処理し、`{"serials": [...]}` を返します。シミュレーター（`SIMULATOR_URL`、既定 `http://margo-device-sim:8099`）に届かないときは `503` です。

1. シミュレーターから模擬メーカーの CA を受け取り、信頼するメーカーに加えます。
2. シリアル番号 `KE-<拠点（大文字）>-<4 桁>` を、名前 `sim-<拠点（小文字）>-<4 桁>`、ラベル `site`、`line`、`margo.org/simulated=true` で予約します。
3. シミュレーターにデバイスの起動を頼みます。

つまり模擬デバイスも、実機と同じゼロタッチ登録の道筋で管理サーバーに加わります。

ほかの 2 つのシミュレーター API も見ておきます。`DELETE /wfm/v1/simulator/devices` は、シミュレーターの全デバイスを止めます。そのうえで、ラベル `margo.org/simulated=true` のクライアントとそのデプロイ先・デプロイ、模擬デバイスの予約と試行の記録を消します。

`GET /wfm/v1/simulator` は、シミュレーターの `{"manufacturer", "devices": [{serial, model, clientId, phase, error, manifestVersion, deployments, lastPoll}]}` に `available` を加えて返します。シミュレーターに届かないときは `{"available": false, "error": ..., "devices": []}` です。

## デプロイ

アプリをデバイスに入れる指示書（ApplicationDeployment）を作る API です。指示書は「1 つのアプリをどのデバイスにどう入れるか」を書いた文書で、形は仕様の [ApplicationDeployment YAML Definition](https://docs.margo.org/specification/margo-management-interface/desired-state/#applicationdeployment-yaml-definition) で決まっています。作った指示書は、対象デバイスの指示書一覧（State Manifest）に載り、デバイスが次のポーリングで受け取ります。

次の表は、デプロイを作る・変える・消す API の一覧です。

| メソッド | パス | 目的 | 主な応答 |
|---|---|---|---|
| `GET` | `/deployments` | デプロイ（`DeploymentRecord`）の一覧（新しい順） | `200` |
| `POST` | `/deployments` | デプロイを作成 | `201`、`404`、`409`、`422` |
| `POST` | `/deployments/yaml` | 利用者が書いた ApplicationDeployment YAML を解析・プレビュー・作成 | `200`、`201`、`400`、`422` |
| `GET` | `/deployments/{id}` | デプロイの詳細。ポート競合、flightctl の更新状態とアプリ状態を含むことがあります | `200`、`404` |
| `PUT` | `/deployments/{id}` | バージョンやパラメーターを変更（`?dryRun=true` でプレビュー） | `200`、`404`、`422` |
| `DELETE` | `/deployments/{id}` | デプロイを削除 | `204` |

### POST /wfm/v1/deployments

カタログのアプリを、指定したデバイスにデプロイします。UI のカタログ画面からデプロイするときも、この API を呼んでいます。次の表は、要求に入れるフィールドの一覧です。

| フィールド | 内容 |
|---|---|
| `repository` | アプリケーションパッケージのリポジトリ（例 `margo/apps/hello-world`） |
| `version` | バージョン |
| `profileId` | デプロイプロファイルの ID（ID がなければ `#0` などの番号） |
| `workloadTargetId` | デプロイ先。`edge-01`、子デバイス `gw-01/sensor-a`、自律配置 `gw-01/*` |
| `clientId` | 同じ `workloadTargetId` が複数のクライアントにあるときの指定（省略可） |
| `name` / `namespace` | `metadata.name` / `metadata.namespace`（省略時は `<アプリID>-<ID先頭8文字>` と `margo`） |
| `values` | パラメーターの値 |
| `force` | 配置制約を満たさない場合や、ポート競合がある場合も作成する |
| `dryRun` | 作成せずに ApplicationDeployment を組み立てて返す（`phase` は `preview`） |

たとえば、Hello World 1.0.0 を edge-01 に入れるには次のように送ります。成功すると `201` と、作ったデプロイの記録（`DeploymentRecord`）が返ります。

```console
curl -s -X POST http://127.0.0.1:8480/wfm/v1/deployments \
  -H 'Content-Type: application/json' \
  -d '{"repository": "margo/apps/hello-world", "version": "1.0.0",
       "profileId": "hello-world-compose", "workloadTargetId": "edge-01",
       "values": {"greeting": "Hello", "addressee": "Osaka"}}'
```

失敗の理由は、ステータスで見分けられます。`404` は、パッケージやバージョンがないか、デプロイ先がプロファイルを報告していないときです。

`409` は、デプロイ先のクライアントが有効でないときや、`workloadTargetId` が複数のクライアントにまたがるときです。ホストのポートが使用中のときも `409` で、これは `force` で回避できます。

`422` は、プロファイルがない、`workloadTargetId` が不正、パラメーターの検証エラーのときです。自律配置の先が see-thru gateway でない場合も含みます。配置制約を満たさない場合も `422` で、これも `force` で回避できます。

### POST /wfm/v1/deployments/yaml

フォームではなく、指示書の YAML を直接書いてデプロイするための API です。

```json
{"yaml": "<ApplicationDeployment YAML>", "mode": "parse" | "preview" | "create", "force": false, "clientId": ""}
```

`mode` で、どこまで進めるかを選びます。`parse` は YAML をフォームの要求に変換し、`200` と `{request, warnings}` を返します。`preview` は管理サーバーが公開する正規の文書を組み立て、`200` と `{deployment, request, warnings}` を返します。それ以外（`create` など）はデプロイを作成し、`201` と `{deployment, request, warnings}` を返します。

YAML が読めないと `400` です。内容が足りないときや、該当するパッケージやプロファイルがないときは `422` です。

### PUT /wfm/v1/deployments/{id}

既存のデプロイのバージョンやパラメーターを変えます。アップグレードはこの API で行い、`?dryRun=true` を付けると変更後の姿をプレビューできます。

```json
{"version": "1.1.0", "values": {"...": "..."}}
```

### DELETE /wfm/v1/deployments/{id}

デプロイを削除します。Margo では、削除は「指示書一覧に載せないこと」で伝えます。そのため、有効なデプロイは `phase` を `deleting` にし、指示書一覧から外します。デバイスが `removed` を報告すると `deleted` になります。すでに有効でない記録は、その場で消します。

段階の移り方は [デプロイ状態リファレンス](deployment-statuses.md#gateway-側のデプロイの段階phase) を参照してください。

## API プレイグラウンド

API プレイグラウンドは、UI からデバイスになりきってワークロード管理 API を試すための仕組みです。`POST /wfm/v1/playground` を呼ぶと、Gateway が仮想クライアント `ui-playground` として、ワークロード管理 API に本物の相互 TLS の要求を送ります。成功すると `200`、要求が不正なら `400` です。

```json
{"identity": "client", "method": "GET", "path": "/api/v1/deployments", "headers": {"Accept": "application/vnd.margo.manifest.v1+json"}, "body": ""}
```

`identity` で、どの証明書を名乗るかを選びます。既定の `client` は正しい身元証明書です。`none` は証明書なし、`foreign` は別の管理サーバーの名前空間の身元証明書、`rogue` は信頼されない CA が発行した身元証明書です。わざと不正な証明書を名乗ることで、ワークロード管理 API がきちんと断るかを確かめられます。

`method` は `GET`、`POST`、`PUT`、`DELETE`、`HEAD` のいずれかで、ほかは `400` です。`path` は `/api/v1/` で始まる必要があり、違うと `400` です。

## 識別情報

管理サーバーの証明書と、トラストアンカーのローテーションを扱う API です。身元証明書の寿命を変えたり、ルート CA を安全に入れ替えたりするときに使います。

`GET /wfm/v1/identity` は、トラストドメイン、管理サーバーの身元証明書、トラストアンカー、発行 CA、ローテーションの段階、バンドル、登録 URL などを返します。

`PUT /wfm/v1/identity/settings` では、次の 3 つを変えられます。範囲外の値は `422`、壊れた JSON は `400` です。

- `refreshHint`: トラストバンドルのリフレッシュヒント（30〜86400 秒）
- `defaultAcquisition`: 既定の取得モード（`installed` / `enrolled`）
- `svidLifetimeHours`: 身元証明書の有効期間（1〜2160 時間）

ローテーションの状態は `GET /wfm/v1/identity/rotation` で確かめます。進めるときは `POST /wfm/v1/identity/rotation/{step}` を呼び、`step` には `publish`、`switch`、`retire`、`abort` のどれかを入れます。前提条件を満たさないと `409` で、`?force=true` を付けると前提条件を無視します。

ローテーションの手順は[証明書アーキテクチャ](certificate-architecture.md#トラストアンカーのローテーション)を参照してください。

## 監視と運用

デモの様子を見たり、初期状態に戻したりする API です。

`GET /wfm/v1/events` は、インタフェースモニターのイベントを返します（[イベント](events.md)）。`GET /wfm/v1/metrics` は、Prometheus への問い合わせを中継します（[メトリクス](metrics.md)）。Prometheus に届かないときは `502` です。`POST /wfm/v1/conformance/run` は適合性チェックを実行します（[適合性チェック](conformance-checks.md)）。

### POST /wfm/v1/demo/reset

デモを初期状態に戻します。デモを何度も見せるときや、モードを切り替える前に使います。

```json
{"catalog": false, "keepDevices": false}
```

Gateway は次の順に処理し、`{deploymentsRemoved, packagesRemoved, clientsReset, simulatedRemoved, zeroTouchRemoved, steps}` を返します。

1. 進行中のトラストアンカーのローテーションを中止します。シミュレーターの模擬デバイスをすべて消します（`DELETE /wfm/v1/simulator/devices` と同じ処理）。
2. フリートのポリシーをすべて削除します（残すと、ポリシーがデプロイを作り直すためです）。
3. すべてのデプロイを `deleting` にします。デバイスが `removed` を報告した時点で記録を消し、3 分たっても残っている記録も消します。
4. 仮想クライアント（API プレイグラウンド用）とそのデプロイ先を消します。
5. 各クライアントの設定と送信の許可を既定値に戻し、retire したクライアントも有効に戻します。
6. ゼロタッチ登録した実機（`zeroTouchRemoved`）は、デプロイの記録がなくなってから（最長 3 分）、クライアント、デプロイ先、受け入れ予約、登録の試行を消します。デバイスはそのあと出荷時証明書で登録をやり直し、受け入れ待ちになります。`keepDevices: true` のときは消さずに残します。`deploy/uninstall.sh` はこの指定でリセットするので、モードを切り替えても、ゼロタッチ登録したデバイスは同じ名前のまま登録し直します。
7. メンテナンスモードとレート制限を切り、バンドルのリフレッシュヒントを 300 秒にします。
8. `catalog: true` のときは、カタログの登録もすべて解除します。
9. イベントログを消去します。

リセットのあとも、デバイスの登録（ゼロタッチ登録の実機を除く）、ラベル、証明書の基盤、ゼロタッチ登録の設定（信頼するメーカー）は残ります。消えるのは、デプロイ、フリートのポリシー、模擬デバイス、仮想クライアント、ゼロタッチ登録の実機、イベントログです。つまり、デバイスを登録し直す手間をかけずに、アプリが何も入っていない状態から始め直せます。
