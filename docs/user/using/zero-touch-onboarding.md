**日本語** | [English](zero-touch-onboarding.en.md)

# ゼロタッチ登録でデバイスを加える

工場に新しいデバイスを 100 台入れるとします。1 台ずつログインして、デバイスごとのインストールスクリプトを流すのは大変です。しかも、現地にはその作業をできる人がいないかもしれません。ゼロタッチ登録は、デバイスの電源を入れるだけでフリートに加える仕組みです。現地では誰もデバイスにログインせず、デバイスごとのスクリプトも配りません。

この文書は、デバイスを大量に、手間なく加えたい運用者のためのものです。読み終えると、ゼロタッチ登録の仕組みと Margo 仕様との境目がわかり、UI・実機（VM）・シミュレーター・API で試せるようになります。なお、ゼロタッチ登録は standalone モードだけの機能で、このデモ独自の拡張（ベンダー拡張）です。

## 考え方

ゼロタッチ登録でデバイスに要るのは、2 つだけです。メーカーが工場で入れた出荷時証明書（Initial Device Identifier）と、全台共通のソフトウェアイメージです。イメージにはデバイスごとの名前もトークンも入っていないので、同じものを全台に焼けます。

では、管理サーバー（Workload Fleet Manager。アプリを配る管理側）はどうやって「自分のデバイスだ」と見分けるのでしょうか。その鍵が出荷時証明書です。登場するのは次の 3 者です。

- デバイスメーカーは、工場でデバイスごとの出荷時証明書を入れます。出荷時証明書はメーカーの CA が発行し、サブジェクトにシリアル番号が入っています。
- 運用者（プラントオペレーター）は、管理サーバーでメーカーの CA を信頼し、買ったデバイスのシリアル番号を受け入れ予約（claim）します。予約には、管理サーバーでの名前（クライアント ID）、役割、ラベル（`site`、`line` など）を付けます。
- デバイスは、電源を入れると出荷時証明書を TLS のクライアント証明書として提示し、証明書の発行申請を `POST /enroll/v1/svid` に送ります。登録トークンは送りません。

つまり、「信頼するメーカーの証明書を持ち、予約済みのシリアル番号を名乗るデバイス」だけを受け入れます。たとえるなら、メーカーが発行した製品保証書と、購入者が事前に届けた購入記録を突き合わせて本人確認をするようなものです。

## Margo 仕様との関係

Margo の認証・認可フレームワーク（Margo Identity and Authorization Framework）は、証明書の受け取り方として installed と enrolled の 2 つを決めています（[Acquisition Modes](https://docs.margo.org/specification/identity/credential-provisioning/#acquisition-modes)）。しかし、その手前で最初の入力をデバイスにどう届けるか（ブートストラップ層）は、運用者の配布経路か、イメージへの組み込みを前提にしています（[Identity Layers (informative)](https://docs.margo.org/specification/identity/credential-provisioning/#identity-layers-informative)）。メーカーが工場で入れた証明書で自動登録する仕組み（FDO、BRSKI など）は、「まだ規定していない」と明記されています。

このデモは、その空いている層を独自に埋めています。土台にしているのは、仕様の enrolled 方式（証明書の発行申請を `POST /enroll/v1/svid` に送る）です。身元証明書（SPIFFE Verifiable Identity Document。デバイスの身分証明書）の発行、受け入れリスト（accepted-client policy）、ワークロード管理 API の使い方は、通常の登録と同じです。

次の表は、ゼロタッチ登録の各段階が仕様のどこに当たるかを示したものです。

| 段階 | このデモでの実装 | 仕様での位置付け |
|---|---|---|
| メーカーが工場で入れる証明書（出荷時証明書） | `margo-gateway factory`、`deploy/70-ztp-device.sh`、シミュレーター | 仕様の外（ブートストラップ層、未規定） |
| 運用者による受け入れ（メーカーの信頼と受け入れ予約） | `/wfm/v1/ztp/*`、UI の「ゼロタッチ登録」 | 仕様の外（管理サーバーの機能） |
| 身元証明書の取得 | `POST /enroll/v1/svid`（出荷時証明書を TLS のクライアント証明書として提示） | enrolled 方式での証明書の発行申請のやり取り（[証明書の発行申請による発行](https://docs.margo.org/specification/identity/credential-provisioning/#issuance-by-csr)）。認証方法（出荷時証明書）は独自拡張 |
| 以後の通信と身元証明書の更新 | ワークロード管理 API（相互 TLS）、身元証明書による更新 | 仕様どおり |

独自なのは、最初の 1 回の申請を出荷時証明書で認証する部分だけです。身元証明書を受け取ったあとは、普通の Margo デバイスと何も変わりません。

## UI の「ゼロタッチ登録」画面

操作は、メニューの「ゼロタッチ登録」（`#/onboarding`）で行います。画面の上から順に説明します。

「受け入れ待ちのデバイス」には、予約のないデバイスからの申請が並びます。シリアル番号、メーカー、最後の申請が表示されます。受け入れるときは、「名前（クライアント ID）」、`site`、`line` を入れて「受け入れる」を押します。名前を空にすると `dev-<シリアル番号>` になります。

「信頼するデバイスメーカー」には、信頼しているメーカーの CA の一覧と「自動で受け入れ」のスイッチがあります。新しいメーカーを加えるときは、「メーカーの CA を追加」で PEM を貼り付け、「信頼する」を押します。

「共通の出荷イメージ用スクリプト」からは、`GET /wfm/v1/ztp/image` のスクリプトをダウンロードできます。全台同じもので、トークンも名前も入っていません。

「デバイスシミュレーター（規模の体験）」では、模擬デバイスの追加と「すべて削除」ができ、状態別（登録済み・受け入れ待ち・起動中・エラー）の台数も見られます。

「受け入れ予約」は予約の一覧です。シリアル番号、名前、ラベル、状態（`claimed` / `onboarded`）、予約した人（`operator` / `auto`）が出ます。「取り消す」で予約を消せます。予約を取り消しても、すでに登録したデバイスの記録と身元証明書はそのままです。そのデバイスを外すときは、「デバイス」画面で「廃止」してください。

## 実機（VM）で試す

`deploy/70-ztp-device.sh` は、メーカー・運用者・デバイスの 3 役を順に演じ、VM `edge-03`（Fedora 44、`192.168.150.13`）をゼロタッチで加えるスクリプトです。予約の有無で 2 通りの見せ方ができます。

```bash
deploy/70-ztp-device.sh                                  # 予約せずに起動し、UI で受け入れる
deploy/70-ztp-device.sh --claim --site Tokyo --line test-line   # 先に予約してから起動する
```

スクリプトは、次の順に進みます。

1. メーカーの役として、`.state/factory/northstar` にメーカー「Northstar Industrial Devices」の CA を作ります（2 回目以降は使い回します）。そして、シリアル番号 `NS-EC300-<6 桁の16進>` の出荷時証明書を発行します。
2. 運用者の役として、管理サーバーでメーカーの CA を信頼します。`--claim` のときは、そのシリアル番号を名前 `edge-03`、ラベル `site`（既定 `Tokyo`）と `line` で予約します。
3. 共通イメージとして、`GET /wfm/v1/ztp/image` の共通スクリプトと出荷時証明書を合わせ、初回起動スクリプト `.state/vms/edge-03-firstboot.sh` を作ります。
4. 電源を入れる役として、`deploy/50-edge-vms.sh edge-03` で VM を作ります。cloud-init の最後に初回起動スクリプトが動き、Margo 管理クライアントが自分で登録します。

`--claim` を付けたときは、そのまま自動で登録が終わります。付けなかったときは、「受け入れ待ちのデバイス」に `NS-EC300-...` が表示されます。名前（例: `edge-03`）と `site`・`line` を入れて「受け入れる」を押すと、数十秒で登録が終わり、デバイス一覧に現れます。

いくつか注意があります。このスクリプトは standalone モードだけで使えます。また、`margo-edge-03` がまだないときだけ動きます。作り直すときは、先に VM を消してください（`deploy/uninstall.sh --vms`、または `sudo virsh destroy margo-edge-03` と `sudo virsh undefine margo-edge-03 --remove-all-storage`）。

実行するたびに、新しいシリアル番号を発行します。デバイスの `/etc/margo/client.yaml` の `clientId` は空のままで、名前は管理サーバーが決めます。

## シミュレーターで大量に試す

数百台の規模を体験したいときは、デバイスシミュレーターを使います。

1. 「ゼロタッチ登録」の「デバイスシミュレーター（規模の体験）」で、台数・拠点（`site`）・ライン（`line`）を入れます。
2. 「購入して電源を入れる」を押します。模擬デバイスがゼロタッチで登録します。

模擬デバイスは 1 台ずつが本物の Margo 管理クライアントとして、証明書発行サービスとワークロード管理 API を使います。詳しくは [フリートを管理する](managing-fleets.md#デバイスシミュレーター) を参照してください。

## API で操作する

UI と同じことは API でもできます。次は、メーカーを信頼し、シリアル番号を予約し、状態を見るまでの例です。

```bash
# 1. メーカーの CA を信頼する（応答の "id" がメーカー ID）
python3 -c 'import json,sys; print(json.dumps({"certPem": open(sys.argv[1]).read()}))' ca.crt \
  | curl -s -X POST -H 'Content-Type: application/json' -d @- http://127.0.0.1:8480/wfm/v1/ztp/manufacturers

# 2. シリアル番号を予約する（複数台は clientPrefix で <prefix><シリアル番号> の名前になる）
curl -s -X POST -H 'Content-Type: application/json' \
  -d '{"manufacturer":"<メーカー ID>","serials":["SN-0001","SN-0002"],"clientPrefix":"press-","labels":{"site":"Osaka","line":"line-2"}}' \
  http://127.0.0.1:8480/wfm/v1/ztp/claims

# 3. 状態を見る（メーカー、予約、受け入れ待ち）
curl -s http://127.0.0.1:8480/wfm/v1/ztp
```

API の詳細は [Gateway の管理 API](../references/north-api.md#ゼロタッチ登録) を参照してください。

## 手元のマシンで試す

デモ VM 以外のマシンも、出荷時証明書と共通イメージでゼロタッチ登録できます。マシンの条件は [デバイスを準備する](../installing/provisioning-devices.md#手元のマシンに入れる) と同じです。

1. メーカーの役として、出荷時証明書を作ります。Gateway のイメージに入っている `margo-gateway factory` を使います。

   ```bash
   mkdir -p ~/factory
   sudo podman run --rm -v ~/factory:/factory:Z localhost/margo/gateway:1.0.0 \
     factory idevid -dir /factory -name "My Devices" -serial MY-0001 -model "Test Box" -out /factory/devices/MY-0001
   ```

   `-dir` にメーカーの CA（`ca.crt`、`ca.key`）がなければ作ります。出荷時証明書は `-out` の `device.crt` と `device.key` に書き出します。

2. 運用者の役として、`~/factory/ca.crt` を信頼し、`MY-0001` を予約します。上の API の例か、UI を使います。
3. デバイスで、出荷時証明書を置いてから共通イメージのスクリプトを root で実行します。

   ```bash
   mkdir -p /etc/margo/idevid && chmod 700 /etc/margo/idevid
   cp device.crt device.key /etc/margo/idevid/ && chmod 600 /etc/margo/idevid/device.key
   curl -fsS http://<ホスト>:8800/wfm/v1/ztp/image | bash
   ```

   Kubernetes（MicroShift）のデバイスでは `.../ztp/image?k8s=true` を使います。

## 裏側で起きていること

ここでは、デバイスの電源が入ってからワークロード管理 API を使い始めるまでを追います。次の図は、予約より先にデバイスの電源が入った場合の流れです。

```mermaid
sequenceDiagram
  autonumber
  participant MF as デバイスメーカー
  participant OP as 運用者（UI / API）
  participant GW as 管理サーバー（証明書発行サービス）
  participant DV as デバイス
  MF->>DV: 工場で出荷時証明書と共通イメージを入れる
  OP->>GW: メーカーの CA を信頼（POST /wfm/v1/ztp/manufacturers）
  DV->>GW: POST /enroll/v1/svid（出荷時証明書を提示、証明書の発行申請、トークンなし）
  GW-->>DV: 403 device-not-claimed
  GW->>GW: 「受け入れ待ちのデバイス」に記録
  Note over DV: 少し待って申請を繰り返す
  OP->>GW: 「受け入れる」（POST /wfm/v1/ztp/claims）
  DV->>GW: POST /enroll/v1/svid（もう一度）
  GW->>GW: 出荷時証明書を検証し、予約からクライアントを作成
  GW-->>DV: 201 身元証明書チェーン
  DV->>GW: ワークロード管理 API（身元証明書による相互 TLS）で Profile を報告し、State Manifest を確認
```

予約がないうちは 403 で断られますが、デバイスはあきらめずに申請を繰り返します。そのため、運用者が受け入れた直後の申請で登録が終わります。予約が先にあれば、手順 4〜7 は起きず、最初の申請で登録が終わります。

登録が終わると、デバイスは身元証明書の SPIFFE ID から自分の名前（クライアント ID）を知ります。役割はベンダー拡張 `client-config` から受け取ります。条件に合うフリートのポリシーがあれば、アプリも自動で入ります（[フリートを管理する](managing-fleets.md)）。

### 出荷時証明書として受け付ける証明書

管理サーバーが出荷時証明書として扱うのは、次の条件をすべて満たす証明書です（`src/internal/gateway/ztp.go`、`identity.go`）。

- URI SAN（SPIFFE ID）を持たない X.509 証明書で、登録トークンなしで提示されたこと
- 信頼しているメーカーの CA につながること
- 拡張鍵用途に `clientAuth` を持つこと
- サブジェクトの `serialNumber` にシリアル番号が入っていること

### 登録されたデバイスに付くもの

登録されたデバイスの SPIFFE ID は、通常の登録と同じ `spiffe://margo.demo/margo/wfm/flightctl-wfm/client/<クライアント ID>` です。取得方式は `enrolled` です。

ラベルには、予約のラベルに加えて `margo.org/client-id`、`margo.org/role`、`margo.org/onboarding=zero-touch` が付きます。さらに、メーカー、シリアル番号、登録時刻が、デバイスの記録の `ztp` に残ります。

### デバイスの状態の移り変わり

デバイスから見ると、ゼロタッチ登録は次のような状態をたどります。

```mermaid
stateDiagram-v2
  [*] --> 出荷: 工場で出荷時証明書を入れる
  出荷 --> 受け入れ待ち: 電源を入れる（予約なし）
  出荷 --> 登録済み: 電源を入れる（予約あり）
  受け入れ待ち --> 登録済み: 運用者が「受け入れる」
  登録済み --> 受け入れ待ち: デモのリセット（身元証明書を捨てて申請し直す）
  登録済み --> 廃止: 「デバイス」画面で「廃止」
  廃止 --> [*]
```

受け入れ待ちのデバイスは、「ゼロタッチ登録」の「受け入れ待ちのデバイス」に、シリアル番号・メーカー・最後の申請とともに表示されます。登録済みのデバイスは、「デバイス」画面に「ゼロタッチ」のタグ付きで表示され、受け入れ予約の状態は `onboarded` になります。

## 予約していないデバイス

正しい出荷時証明書を持っていても、予約がないデバイスは `403`（problem type `device-not-claimed`）で断られます。メーカーの証明書だけで受け入れてしまうと、同じメーカーの製品なら誰のものでも入れてしまうからです。

管理サーバーはその申請を「受け入れ待ちのデバイス」として記録します。記録するのは、シリアル番号、メーカー、最後の申請の時刻と回数、送信元アドレスです。デバイスは申請を繰り返すので、運用者が UI で受け入れれば、次の申請で登録が終わります。

## 自動で受け入れる

台数が多く、1 台ずつ予約するのも手間なときは、メーカーごとに「自動で受け入れ」（`autoClaim`）をオンにできます。すると、そのメーカーの出荷時証明書を持つデバイスは、予約なしで受け入れられます。

自動で受け入れたデバイスの名前は、`<clientPrefix><シリアル番号>` を小文字にし、英数字と `.`、`-`、`_` 以外を `-` に置き換えたものです。ラベルはメーカーの `defaultLabels`、役割は `device` になります。

便利な反面、前の節で説明した防御を外すことになります。そのメーカーのデバイスなら誰のものでも受け入れてしまう点に注意してください（[セキュリティ上の注意](../references/security-guidelines.md)）。

## デモのリセットで最初に戻す

右上の「デモをリセット」を押すと、ゼロタッチ登録したデバイスを登録前の状態に戻せます。デモで、受け入れの場面をもう一度見せたいときに使います。次の図は、実機の edge-03 がリセット後にたどる流れです。

```mermaid
sequenceDiagram
  autonumber
  participant OP as 運用者
  participant GW as 管理サーバー
  participant DV as 実機（edge-03）
  OP->>GW: 「デモをリセット」
  GW->>GW: デプロイを指示書一覧から外す
  DV->>GW: State Manifest を確認、アプリを削除
  DV->>GW: removed を報告
  GW->>GW: 登録と受け入れ予約を消す（最長 3 分）
  DV->>GW: ワークロード管理 API の要求
  GW-->>DV: 受け入れリストにないので拒否
  DV->>DV: 身元証明書を捨てる
  DV->>GW: 出荷時証明書で POST /enroll/v1/svid
  GW-->>DV: 403 device-not-claimed
  Note over GW: 数十秒で「受け入れ待ちのデバイス」に現れる
```

実機の場合、管理サーバーはアプリの削除が終わるのを待ってから、登録と受け入れ予約を消します（最長 3 分）。外された実機は、自分で身元証明書を捨て、出荷時証明書でもう一度登録を申請します。そのため、数十秒で「受け入れ待ちのデバイス」に現れます。VM を作り直す必要はありません。

模擬デバイスは、リセットですぐにすべて削除されます。

## flightctl モードでは

flightctl モードは、既存のソフトウェア（flightctl）を Margo 仕様に準拠させる構成です。デバイスには Margo 管理クライアントがないので、ゼロタッチ登録は使えません。API は次のように応答します。

- `GET /wfm/v1/ztp` は `"available": false` を返します。
- `GET /wfm/v1/ztp/image` と、シミュレーターへの追加は `409` を返します。
- 出荷時証明書での登録は `409`（`not-supported`）を返します。

flightctl モードで人の操作なしにデバイスを加えたいときは、「管理サーバーの設定」の「登録申請の自動承認」を使います。flightctl エージェントの登録申請が自動で受け入れられます。

## 関連する文書

- [フリートを管理する](managing-fleets.md)
- [ユーザーストーリーを体験する](user-stories.md)
- [証明書の構成](../references/certificate-architecture.md#メーカーの-ca-と出荷時証明書ゼロタッチ登録)
- [ゼロタッチ登録とフリート管理の設計](../../developer/architecture/zero-touch-and-fleet.md)
