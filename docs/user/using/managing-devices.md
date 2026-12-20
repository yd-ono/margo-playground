**日本語** | [English](managing-devices.en.md)

# デバイスを管理する

アプリを配るには、まず管理サーバー（Workload Fleet Manager。アプリを配る管理側）が「どんなデバイスがあり、それぞれ何ができるか」を知っている必要があります。Margo では、デバイスが自分の特性を管理サーバーに報告し、管理サーバーはその内容でアプリを置けるかどうかを判定します。

この文書は、「デバイス」画面でデバイスを扱う人のためのものです。読み終えると、デバイスを加え、状態を確かめ、ラベルや確認の間隔を設定し、通信を止めたり廃止したりできるようになります。

## デバイスと特性（Profile）

Margo のデバイスは、管理クライアントというソフトウェアを通じて管理サーバーとやり取りします。管理クライアントは、CPU、メモリ、ストレージ、通信インタフェース、使えるデプロイ方式などを、デバイスの特性（[Profile](https://docs.margo.org/specification/margo-management-interface/profiles/)）として報告します。

管理サーバーはこの Profile を、アプリ記述（`margo.yaml`）の配置条件と照らし合わせます。たとえば「メモリが 0.5 GiB 以上空いている」「カメラを持っている」といった条件です。つまり、Profile はデバイスの自己紹介であり、アプリの置き場所を決める材料です。

一方で、誰でも管理サーバーと話せるわけではありません。standalone モードの管理サーバーは、通信を許可するクライアントの受け入れリスト（accepted-client policy）を持っています。リストに載るのは `spiffe://margo.demo/margo/wfm/flightctl-wfm/client/<ID>` という形の SPIFFE ID です。リストにないクライアントは、有効な証明書を持っていても 403 で断られます。これは仕様の [管理サーバーの身元確認プロファイルの認可](https://docs.margo.org/specification/identity/wfm-identity-profile/#authorization) に当たります。

## デバイスを加える

デバイスを加える方法は、モードと、デバイスがメーカーの証明書（出荷時証明書）を持っているかどうかで決まります。次の図で、自分に合う方法を選んでください。

```mermaid
flowchart TD
  start(["デバイスを加えたい"]) --> mode{"モードは？"}
  mode -- "standalone" --> how{"デバイスに<br/>出荷時証明書がある？"}
  how -- "ない" --> reg["「デバイスを登録」<br/>→ インストールスクリプトを実行"]
  how -- "ある" --> ztp["「ゼロタッチ登録」で<br/>受け入れる"]
  mode -- "flightctl" --> fc["「登録申請」を<br/>「承認」"]
  reg --> ok(["一覧に「オンライン」で表示"])
  ztp --> ok
  fc --> ok
```

どの道を通っても、最後はデバイス一覧に「オンライン」で表示されます。それぞれの方法を順に説明します。

### standalone モードで登録する

standalone モードの基本の方法です。「デバイスを登録」でクライアント ID や役割などを入れ、「登録してインストールスクリプトを発行」を押します。発行されたスクリプトを、デバイスで root で実行してください。

このとき管理サーバーは受け入れリストにクライアントを加え、デバイスには Margo の身元証明書（SPIFFE Verifiable Identity Document。デバイスの身分証明書）を発行します。詳しくは [デバイスを準備する](../installing/provisioning-devices.md) を参照してください。

### ゼロタッチ登録で受け入れる

デバイスに出荷時証明書（Initial Device Identifier。メーカーが工場で入れる証明書）が入っているなら、ゼロタッチ登録を使えます。電源を入れたデバイスを「ゼロタッチ登録」画面で受け入れるだけで、現地での作業は要りません。standalone モードだけの機能です。詳しくは [ゼロタッチ登録でデバイスを加える](zero-touch-onboarding.md) を参照してください。

### flightctl モードで承認する

flightctl モードは、既存のソフトウェア（flightctl）を Margo 仕様に準拠させる構成です。デバイスには flightctl エージェントだけがあり、Margo 管理クライアントはありません。

そのため、デバイスを加える入口も flightctl の登録申請です。「承認待ちの登録申請」に表示された申請を、クライアント ID を指定して「承認」します。役割は常に device です。人の操作を省きたいときは、「管理サーバーの設定」の「登録申請の自動承認」も選べます。

申請が届くと、「デバイス」画面の上部に次のように表示されます。

![承認待ちの登録申請の一覧。届いた申請、クライアント ID、承認、拒否に番号を付けている](../../images/screens/ja/flightctl-enrollment.png)

- ① 届いた登録申請です。flightctl のデバイス名、届いてからの時間、申請に付いたラベル、OS と CPU が表示されます。
- ② クライアント ID です。Margo の中でこのデバイスを表す名前になります。
- ③ 「承認」を押すと、デバイスが管理対象に加わり、しばらくすると Profile が作られます。申請に付いた `site` と `line` は、初めて承認するデバイスのラベルの初期値になります。承認し直すデバイスでは、運用者が付けたラベルを残します。
- ④ 「拒否」を押すと、申請を断ります。

このモードでは受け入れリストを使わず、Margo の証明書も発行しません。デバイスの身元は、登録時に flightctl が発行する証明書が担います。そのため、デバイスの詳細に出る ID も SPIFFE ID ではなく flightctl のデバイス名です。構築の手順は [flightctl モードで構築する](../installing/installing-flightctl-mode.md) を参照してください。

## 一覧と状態

デバイス一覧には、デバイスごとに状態、役割、デプロイの数、最後の通信が表示されます。

![デバイスの一覧。デバイスを登録のボタンとデバイスのカードに番号を付けている](../../images/screens/ja/devices.png)

- ① 「デバイスを登録」は、デバイスを受け入れリストに加え、インストールスクリプトを発行します（standalone モード）。
- ② デバイスのカードです。オンラインかどうか、OS、デプロイの方式、デプロイの数、最後の通信、証明書の受け取り方が表示されます。押すと詳細が開きます。

standalone モードでは、最後の通信から 3 分以内のデバイスを「オンライン」と表示します。flightctl モードでは、flightctl が報告するデバイスの状態もあわせて表示し、最後の通信には flightctl の `lastSeen` を使います。

モードを切り替えると、前のモードでだけ登録したデバイスも一覧に残ります。flightctl モードでは、flightctl に登録していないデバイス（停止したゼロタッチ登録の VM、edge-03 など）がそれにあたり、「このモードでは使えません（standalone モードで登録）」と表示されます。このデバイスは、ポリシーの対象にもデプロイ先にもなりません。記録とラベルは残してあるので、登録したモードに戻すと元どおり使えます。いまのモードで使いたいときは、このモードで登録し直してください。

このデバイスの詳細画面には、いまのモードで使えない操作のボタンを出しません。ターミナル、通信の停止（retire）と再開、証明書の更新、確認の間隔と停止時間、配下の機器の設定がそれにあたり、モニタリングデータの送信のスイッチも変えられません。代わりに「登録したモードに戻すと使えます」と表示します。ラベルの編集と「廃止」は、管理サーバーの記録だけを変えるので使えます。逆向き（standalone モードで、flightctl モードでだけ登録したデバイス）も同じです。

カードには、`site`・`line` のラベルがあれば表示されます。ゼロタッチ登録で加わったデバイスには「ゼロタッチ」のタグが付きます。

デバイスシミュレーターの模擬デバイス（ラベル `margo.org/simulated=true`）は数が多いため、1 台ずつは並べません。拠点ごとの台数とオンライン数を 1 枚の要約にまとめます（[デバイスシミュレーター](managing-fleets.md#デバイスシミュレーター)）。

## ラベルを付ける

ラベルは、デバイスを拠点や製造ラインで分けるための目印です。フリートのポリシーはこのラベルで対象を選ぶので、ラベルを付けるだけで、そのデバイスに入るアプリが決まります。

1. デバイスの詳細を開きます。上部にそのデバイスのラベルが表示されます。
2. 「編集」を押し、`site`（拠点）と `line`（製造ライン）を入れて保存します。
3. 条件に合うフリートのポリシーが、このデバイスにも自動で適用されます。逆に、合わなくなったポリシーのデプロイは削除されます（[フリートを管理する](managing-fleets.md)）。

API では `PUT /wfm/v1/clients/{id}/labels` を使い、本文にラベルのオブジェクト（例: `{"site": "Osaka", "line": "line-2"}`）を送ります。

このとき、送ったラベルで利用者のラベルがすべて置き換わる点に注意してください。送らなかったキーは消えます。ただし、`margo.org/` で始まるラベルは管理サーバーが管理するものなので、送っても無視され、そのまま残ります。なお、API プレイグラウンドの仮想クライアントには、ラベルの編集欄が出ません。

flightctl モードでは、変えたラベルは 10 秒ほどで flightctl のデバイスのラベルにも反映されます。管理サーバーの記録が正で、flightctl 側だけに残ったラベルは消えます。

## デバイスの詳細を見る

デバイスを開くと、そのデバイスのすべてがタブに分かれて表示されます。

![edge-01 の詳細画面。上部の 4 つのボタン、ラベルの編集、タブに番号を付けている](../../images/screens/ja/device-detail.png)

- ① 「ターミナルを開く」は、このデバイスにログインします（[ターミナル](terminal.md)）。
- ② 「通信を停止（retire）」は、このデバイスを受け入れリストから外します（[通信を停止・再開する](#通信を停止再開する)）。
- ③ 「証明書を更新」は、デバイスに身元証明書の更新を求めます。
- ④ 「廃止」は、デバイスの登録を消します（[デバイスを廃止する](#デバイスを廃止する)）。
- ⑤ 「編集」で、ラベルを変えます（[ラベルを付ける](#ラベルを付ける)）。
- ⑥ タブで、表示する内容を切り替えます。

ここでは、よく見るタブから順に説明します。

「プロファイル（能力）」タブには、デバイスが報告した Profile が出ます。使えるデプロイ方式（`margo.org/deployment/compose`・`helm`）、CPU、メモリ、ストレージ、周辺機器、インタフェースなどです。これらの項目は、本体の仕様ではなく、デプロイ技術ごとの仕様が決めています（[Compose Profile Characteristics](https://github.com/margo/deployment-specification-compose/blob/pre-draft/specification/margo-management-interface/compose-profile-characteristics.md)、[Helm Profile Characteristics](https://github.com/margo/deployment-specification-helm/blob/pre-draft/specification/margo-management-interface/helm-profile-characteristics.md)）。銘板（`x-margo-demo/nameplate`）とサービス（`x-margo-demo/services`）は、この Playground が独自に足している項目です。仕様は、アプリの配置先を Workload Target と呼びます。この画面の「デバイス」と「配下の機器」が、それぞれ 1 つの Workload Target です。flightctl モードでは、アダプターが作った Profile が出ます（[下の節](#flightctl-モードの-profile)）。

「デプロイ」タブは、このデバイスへのデプロイの一覧です。開くとデプロイの詳細に移ります。

「State Manifest」タブには、いまの指示書一覧（[State Manifest](https://docs.margo.org/specification/margo-management-interface/desired-state/#endpoints-state-manifest)）と「指示書のバージョンの履歴」が出ます。standalone モードでは、「最後に返した ETag」と「最後に取りに来た時刻」も表示します。デバイスがきちんと確認に来ているかを見るのに便利です。

「モニタリング」タブには、「モニタリングデータの送信」のスイッチがあります（[モニタリング](observability.md)、仕様は [Exporting Observability Data](https://docs.margo.org/specification/observability/collecting-workload-observability-data/#exporting-observability-data)）。

standalone モードのデバイスには、さらに次のタブがあります。

- 「確認の間隔と停止時間」: [下の節](#確認の間隔と停止時間を設定する) で説明します。
- 「配下の機器」: ゲートウェイ型のデバイスだけにあります。[下の節](#配下の機器see-thru-gateway) で説明します。
- 「証明書」: 受け取り方、身元証明書の期限、更新の指示、持っている CA の一覧です（[証明書と信頼を管理する](managing-identity.md)、仕様は [管理クライアントの身元](https://docs.margo.org/specification/identity/wfm-identity-profile/#wfm-client-identity)）。
- 「ホスト」: OS、カーネル、CPU 数、アドレスです。クライアントが Profile の拡張 `x-margo-demo-extensions.host` で報告します。表示だけに使い、配置の判定には使いません。

flightctl モードのデバイスには、これらの代わりに「flightctl」タブがあります。flightctl のシステム情報、エージェントが報告したアプリ、flightctl のデバイス情報（spec と status）を確かめられます。

右上の「ターミナルを開く」を押すと、そのデバイスにログインできます（[ターミナル](terminal.md)）。

## 確認の間隔と停止時間を設定する

工場の機器には、生産中は邪魔をされたくない時間帯や、計画停止の時間があります。仕様の [Extended Workload Fleet Manager Client Downtime](https://docs.margo.org/specification/margo-management-interface/api-requirements-and-security/#extended-wfm-client-downtime) は、こうした事情に合わせて、デバイスが管理サーバーに問い合わせる頻度と時間帯を決められるようにしています。

設定できるのは次の 3 つです。

- 確認の間隔（秒）: State Manifest を確認する間隔（`pollingIntervalSeconds`）です。
- 確認する時間帯: 確認してよい時間帯を `HH:MM` から `HH:MM` の形で決めます。「時間帯を追加」で足せます。指定しなければ、いつでも確認します。
- 予定された停止時間（ダウンタイム）: 既知のダウンタイムです。この間、クライアントは管理サーバーと一切通信せず、エラーも無視します。既定ではありません。

手順は次のとおりです。

1. デバイスの詳細の「確認の間隔と停止時間」タブを開きます。
2. 値を変えて「保存」を押します。
3. クライアントは次の確認のときに、ベンダー拡張 `client-config` で設定を受け取ります。ETag と 304 を使うので、変化がなければ本文は返りません。

![確認の間隔と停止時間のタブ。確認の間隔、時間帯を追加、停止の追加に番号を付けている](../../images/screens/ja/device-polling.png)

- ① 確認の間隔（秒）を入れます。
- ② 「時間帯を追加」で、確認してよい時間帯を足します。上の帯に、1 日のうち確認する時間が色で表示されます。
- ③ 「今から 5 分間の停止を追加」で、すぐに試せる停止時間を足します。

変えた値は、タブの下の「保存」を押すまで反映されません。「変更を破棄」で元に戻せます。

すぐに試したいときは、「今から 5 分間の停止を追加」を押してください。「通信モニター」で、そのデバイスの通信が止まることを確かめられます。API は `PUT /wfm/v1/clients/{id}/settings` です。

この設定は standalone モードだけで使えます。flightctl モードではタブがなく、API も 409 を返します。flightctl エージェントは、自分の更新方針に従うためです。

## 配下の機器（see-thru gateway）

工場には、自分ではネットワークにつながらないセンサーやカメラもあります。Margo では、ゲートウェイがそうした機器の代わりに管理サーバーと話す see-thru gateway の形を決めています（[See-thru gateways](https://docs.margo.org/specification/margo-management-interface/profiles/#see-thru-gateways)）。

このデモの gw-01 がその例です。gw-01 は自分ではアプリを動かさず、配下の機器（`gw-01/sensor-a`、`gw-01/sensor-b`）にアプリを配ります。配下の機器は、gw-01 の上のコンテナとして模擬しています。次の図はその構成です。

```mermaid
flowchart LR
  wfm["管理サーバー"] <-- "ワークロード管理 API" --> gw["gw-01<br/>(ゲートウェイ・能力は空)"]
  gw --> a["gw-01/sensor-a<br/>(カメラあり)"]
  gw --> b["gw-01/sensor-b"]
```

管理サーバーから見えるのは gw-01 だけですが、配下の機器もそれぞれ Profile を持ちます。ゲートウェイは自分の Profile を先に報告し、続けて子の Profile を報告します。子の ID は `gw-01/sensor-a` のように親と子を `/` でつないだもので、URL では `/` を `%2F` に置き換えて送ります（[How a see-thru gateway reports profiles](https://docs.margo.org/specification/margo-management-interface/profiles/#how-a-see-thru-gateway-reports-profiles)）。

子は「配下の機器」タブの「配下の機器を追加」で足します。子ごとに ID、メーカー、型番、シリアル番号、「周辺機器（JSON 配列）」、「追加の通信インタフェース」、到達できるかどうかを設定できます。

![gw-01 の配下の機器のタブ。配下の機器のカードに番号を付けている](../../images/screens/ja/device-children.png)

- ① 配下の機器のカードです。カードごとに能力と周辺機器が表示され、「到達可能」のスイッチと「削除」があります。右端の「配下の機器を追加」で子を足します。

「到達可能」をオフにすると、子は「到達不能（102）」になります。その子へのデプロイは、予約コード 102（配下の機器と通信できない）で失敗します。子を消すと、ゲートウェイがその子の Profile を削除します（`DELETE /api/v1/profile/gw-01%2F<子>`。URL では、ID の区切りの `/` を `%2F` にします）。

この機能は standalone モードだけで使えます。see-thru gateway には Margo 管理クライアントが要るためです。

## 通信を停止・再開する

デバイスの詳細のボタンで、管理サーバーとクライアントの関係を操作できます。API は `POST /wfm/v1/clients/{id}/{action}` です。次の表は、UI のボタンと API の `action` の対応です。

| UI のボタン | action | 結果 |
|---|---|---|
| 「通信を停止（retire）」 | `retire` | 受け入れリストから外します。証明書が有効でも、以後の要求は 403 `not-authorized` になります。動いているアプリは止まりません |
| 「通信を再開」 | `reinstate` | 受け入れリストに戻します |
| 「証明書を更新」 | `rotate-svid` | クライアントに身元証明書の更新を求めます |
| 「デバイスが鍵を作る方式（enrolled）に切り替え」 | `acquisition` | enrolled / installed を切り替えます。standalone モードでは installed に切り替えられません（409） |
| 「新しい登録トークンを発行」 | `reenroll` | 新しい登録トークンを発行し、証明書を取り直させます（デバイスを入れ替えたときなど）。インストールスクリプトを取り直して実行します |
| 「モニタリングデータの送信」 | `observability` | 本文 `{"export": true}` で送信を許可します |

retire は、デバイスを盗まれたり怪しい動きをしたりしたときの最初の手です。仕様には証明書を自動で失効させる仕組みがないため、受け入れリストから外して通信を断ちます。この考え方は仕様の [Operator Revocation Playbook](https://docs.margo.org/specification/identity/identity-lifecycle/#operator-revocation-playbook) に当たります。

flightctl モードでは、通信を停止すると、Gateway がそのデバイスの flightctl のデバイス設定を更新しなくなります。動いているアプリはそのまま残ります。また、デバイスは Margo の証明書を持たないので、`rotate-svid`、`acquisition`、`reenroll`、`sign-csr` は 409 を返します。

## デバイスを廃止する

デバイスを使わなくなったら、「廃止」を押します。管理サーバーは受け入れリストとそのデバイスのデプロイ記録を消します（`DELETE /wfm/v1/clients/{id}`）。

デバイス上のソフトウェアの扱いはモードで違います。standalone モードでは、デバイスにソフトウェアが残るので、`deploy/uninstall.sh` で消してください。flightctl モードでは、flightctl からもデバイスを削除します。

## 裏側で起きていること

最後に、standalone モードのデバイスと管理サーバーが、普段どんなやり取りをしているかを見ておきます。次の図は、起動してからの流れです。

```mermaid
sequenceDiagram
  autonumber
  participant C as 管理クライアント（デバイス）
  participant W as 管理サーバー
  C->>W: PUT /api/v1/profile/{workloadTargetId}（能力の報告）
  W-->>C: 201（初回）/ 200（置き換え）
  loop 確認の間隔ごと（停止時間中は一切通信しない）
    C->>W: GET /api/v1/x-margo-demo-extensions/client-config（ETag）
    W-->>C: 200 設定 / 304 変化なし
    opt 確認する時間帯の中だけ
      C->>W: GET /api/v1/deployments（If-None-Match）
      W-->>C: 200 State Manifest / 304 変化なし
    end
    C->>W: POST /api/v1/deployments/{id}/status（変化があれば）
  end
```

デバイスはまず Profile を報告し、そのあとは確認の間隔ごとに管理サーバーへ問い合わせます。指示書一覧の確認は、決めた時間帯の中だけです。停止時間の間は、一切通信しません。

途中で取りに来ている `client-config` は、このデモのベンダー拡張です。確認の間隔、停止時間、配下の機器、データ送信、証明書の更新の指示をデバイスに届けます。これも ETag で、変化がなければ 304 だけが返ります。

### flightctl モードの Profile

flightctl モードのデバイスには管理クライアントがないので、Profile を報告する人がいません。そこで、Gateway の flightctl アダプターが 10 秒ごとに flightctl のデバイス情報（`status.systemInfo`）を読み、Profile を作ります。形式は `PUT /api/v1/profile/{workloadTargetId}` で報告されるものと同じで、配置の判定もこの内容で行います。

次の表は、Profile の各項目を flightctl のどの情報から作るかの対応です。配置条件がうまく合わないときに引いてください。

| Profile の項目 | 元にする flightctl の情報 |
|---|---|
| 銘板（`x-margo-demo/nameplate`、独自の項目） | `biosVendor`、`productName`、`productSerial`（なければ `productUuid`） |
| CPU | `architecture`、`cpuCores` と `cpuProcessors` の大きい方 |
| メモリ | デバイス所有者の追加情報 `margoMemoryAvailableGiB`（なければ `memoryTotalKb`） |
| ストレージ | デバイス所有者の追加情報 `margoStorageAvailableGiB` |
| 周辺機器 | flightctl からは分からないので、空の一覧を報告します |
| インタフェース | `netInterfaceDefault` |
| サービス（`x-margo-demo/services` の `otelCollector`、独自の項目） | flightctl アプリ `margo-otel-collector` が Running かどうか |
| デプロイ方式 | Compose は常に対応。ラベル `margo.org/k8s=true` のデバイスは Helm にも対応 |

ホスト名、カーネル、OS、アドレス、エージェントのバージョンは、Profile の拡張 `x-margo-demo-extensions.host` に入れます。エージェント名は `flightctl-agent (via Margo Gateway adapter)` です。追加情報を報告させるエージェントの設定は、[flightctl モードで構築する](../installing/installing-flightctl-mode.md#flightctl-エージェントの設定デバイス所有者) を参照してください。
