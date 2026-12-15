**日本語** | [English](provisioning-devices.en.md)

# デバイスを準備する

この章では、standalone モードで、デバイスに Margo 管理クライアントを入れる方法を説明します。
デモ VM 以外のマシンを加えたい人や、`deploy/up.sh` が裏で何をしているかを知りたい人に向けた内容です。

まず前提として、デバイスの準備は Margo 仕様の範囲の外にあります。ソフトウェアを入れるのは、デバイス所有者の仕事です。
そこでこのデモの管理サーバー（Workload Fleet Manager）は、所有者の手間を減らすために「インストールスクリプト」を発行します。これをデバイスで実行すれば、クライアントが入って動き始めます。

読み終えると、4 つの加え方の違いがわかり、自分の状況に合った方法でデバイスを加えられるようになります。

> **flightctl モードではこの手順を使いません。** デバイスには Margo 管理クライアントを入れず、flightctl エージェントだけが動きます。
> デバイスは flightctl エージェントの登録申請を承認して加え、管理クライアント（Workload Fleet Manager Client）の役割は Gateway の flightctl アダプターが務めます（[flightctl モードで構築する](installing-flightctl-mode.md)）。
> standalone 以外のモードでは、登録とスクリプトの API は 409 を返します。

## 方法を選ぶ

デバイスの加え方は 4 通りあります。どれを選ぶかは、加えたいデバイスの種類で決まります。
次の図は、その選び方を描いたものです。

```mermaid
flowchart TB
  Q{"どのデバイスを加えるか"}
  Q -->|"デモ VM（edge-01・edge-02・gw-01）"| A["デモ VM にまとめて入れる<br/>deploy/60-standalone-devices.sh"]
  Q -->|"1 台ずつ、自分で"| B["UI から登録する<br/>スクリプトを発行して実行"]
  Q -->|"同じネットワークの別マシン"| C["手元のマシンに入れる<br/>条件を満たしてから B の手順"]
  Q -->|"電源を入れるだけで"| D["ゼロタッチ登録で加える<br/>deploy/70-ztp-device.sh"]
```

最初の 3 つは、どれも同じインストールスクリプトを使います。違うのは、だれがどこで実行するかだけです。
スクリプトには、1 回だけ使える登録トークンが入っています。

- [UI から登録する](#ui-から登録する): 1 台ずつ、自分で登録します。
- [デモ VM にまとめて入れる](#デモ-vm-にまとめて入れる): `deploy/up.sh` で作った VM に入れます。構築時に自動で実行されます。
- [手元のマシンに入れる](#手元のマシンに入れる): デモ VM 以外のマシンに入れます。

4 つ目の [ゼロタッチ登録で加える](#ゼロタッチ登録で加える) だけは、しくみが違います。
出荷時証明書（Initial Device Identifier。メーカーが工場で入れる証明書）で自動的に登録するこのデモ独自の拡張で、登録トークンは使いません。

## インストールスクリプトの中身

スクリプトを実行する前に、何がデバイスに置かれるのかを知っておくと安心です。
スクリプトは `GET /wfm/v1/clients/{id}/bootstrap` で取得でき、中身は bash です。root で実行すると、次のものを置きます。

この表は、デバイスに置かれるファイルの一覧です。デバイスを調べるときの手がかりとして使ってください。

| 置くもの | パス | 内容 |
|---|---|---|
| クライアント設定 | `/etc/margo/client.yaml` | ワークロード管理 API（Workload Management API）と証明書発行サービス（Margo Identity Service）の URL、トラストドメイン、証明書の置き場所、取得方式 `enrolled` |
| 初期トラストアンカー | `/etc/margo/initial-trust.pem` | 証明書発行サービスとレジストリの TLS を確かめる CA（[Initial-Trust Anchors and Pins](https://docs.margo.org/specification/identity/credential-provisioning/#initial-trust-anchors-and-pins)） |
| 静的 Trust Bundle | `/etc/margo/trust-bundle.json` | 最初の接続に使う SPIFFE bundle（[Trust Material](https://docs.margo.org/specification/identity/credential-provisioning/#trust-material)） |
| 登録トークン | `/etc/margo/enrollment-token`（0600） | 1 回だけ使える登録の許可。使用後に削除されます |
| コレクター設定 | `/var/lib/margo/otel/otel-collector.yaml` | すでにあれば上書きしません |
| OTLP の接続先 | `/etc/containers/containers.conf.d/50-margo-otel.conf` | デバイス上の全コンテナに OTLP の環境変数を入れます |
| Quadlet ユニット | `/etc/containers/systemd/margo-wfm-client.container` | Margo 管理クライアント（`Pull=newer`、自動更新ラベル付き） |
| Quadlet ユニット | `/etc/containers/systemd/margo-otel-collector.container` | OpenTelemetry コレクター |

ファイルを置き終えると、スクリプトは `podman.socket` と `podman-restart.service` を有効にし、2 つのサービスを起動します。
Kubernetes（MicroShift）のデバイスでは、クライアントに kubeconfig（`/var/lib/microshift/resources/kubeadmin/kubeconfig`）も渡します。

> **注意**: スクリプトには 1 回だけ使える登録トークンが入っています。実行したら破棄してください。
> スクリプトを取得するたびに新しいトークンが発行され、古いトークンは使えなくなります。

### 起動したクライアントの動き

起動したクライアントは、証明書を持たない状態から、自力で管理サーバーと相互 TLS で話せるところまで進みます。
次の図は、その順序を描いたものです。

```mermaid
sequenceDiagram
  participant CL as 管理クライアント（デバイス）
  participant IS as 証明書発行サービス（:9443）
  participant WM as ワークロード管理 API（192.168.150.2:443）
  CL->>IS: discovery（/.well-known/margo）を取得
  CL->>IS: SPIFFE bundle を取得
  Note over CL: デバイス内で ECDSA P-256 の鍵を作る<br/>（鍵は外に出ない）
  CL->>IS: 証明書の発行申請と登録トークン（POST /enroll/v1/svid）
  IS-->>CL: 身元証明書（X.509）
  CL->>WM: Profile を報告（相互 TLS）
  loop 定期的に
    CL->>WM: State Manifest を確認
  end
```

流れは大きく 3 段階です。

1. 初期トラストアンカーを使って、証明書発行サービスから接続情報（discovery、`/.well-known/margo`）と SPIFFE bundle を取得します（[Discovery Document Endpoint](https://docs.margo.org/specification/identity/trust-bundle-and-discovery/#discovery-document-endpoint)、[Trust Bundle Retrieval Endpoint](https://docs.margo.org/specification/identity/trust-bundle-and-discovery/#trust-bundle-retrieval-endpoint)）。
2. デバイスの中で ECDSA P-256 の鍵を作り、証明書の発行申請（Certificate Signing Request）と登録トークンを `POST /enroll/v1/svid` に送って、身元証明書（SPIFFE Verifiable Identity Document）を受け取ります。これは Margo の認証・認可フレームワーク（Margo Identity and Authorization Framework）が定める enrolled 方式です（[Acquisition Modes](https://docs.margo.org/specification/identity/credential-provisioning/#acquisition-modes)、[証明書の発行申請による発行](https://docs.margo.org/specification/identity/credential-provisioning/#issuance-by-csr)）。
3. デバイスの特性（[Profile](https://docs.margo.org/specification/margo-management-interface/profiles/)）を報告し、指示書一覧（[State Manifest](https://docs.margo.org/specification/margo-management-interface/desired-state/#endpoints-state-manifest)）の定期確認を始めます。

2 段階目で大事なのは、秘密鍵がデバイスの外に一度も出ないことです。管理サーバーが受け取るのは発行申請だけなので、鍵が途中で漏れる心配がありません。

## UI から登録する

もっとも基本的な方法は、UI でデバイスを 1 台登録し、発行されたスクリプトを自分で実行することです。
次の手順で進めます。

1. 「デバイス」画面で「デバイスを登録」を開きます。

2. フォームに次の項目を入力し、「登録してインストールスクリプトを発行」を押します。

   - 「クライアント ID」: 管理サーバーの中でのデバイスの名前です。SPIFFE ID `spiffe://margo.demo/margo/wfm/flightctl-wfm/client/<ID>` の末尾になります（[管理クライアントの身元](https://docs.margo.org/specification/identity/wfm-identity-profile/#wfm-client-identity)）。
   - 「役割」: アプリを動かすなら `device` を選びます。配下の機器にアプリを配る [see-thru gateway](https://docs.margo.org/specification/margo-management-interface/profiles/#see-thru-gateways) なら `gateway` を選びます。
   - 「Kubernetes（MicroShift）がある」: MicroShift などの Kubernetes を持つデバイスなら、チェックを入れます。
   - 「保守用アドレス（任意）」: ターミナルで SSH 接続するときのアドレスです。省略すると、クライアントが報告したアドレスを使います。

   この時点で、デバイスは受け入れリストに加わります。まだデバイス側には何も入っていません。

3. 表示されたリンクからスクリプトをダウンロードし、デバイスで root として実行します。

   ```bash
   curl -fsS http://<ホスト>:8800/wfm/v1/clients/<ID>/bootstrap | ssh root@<デバイス> bash
   ```

   うまくいけば、クライアントが証明書を受け取り、デバイスの Profile が「デバイス」画面に表示されます。
   表示されないときは、デバイスで `systemctl status margo-wfm-client` を確かめてください。
   登録トークンが使用済みになっている場合は、スクリプトを取得し直して実行します。

同じことは API でもできます。
1 つ目のコマンドでデバイスを登録し、2 つ目のコマンドでスクリプトをファイルに保存します。

```bash
curl -s -X POST -H 'Content-Type: application/json' \
  -d '{"clientId":"edge-03","role":"device","k8s":false,"address":"192.168.150.13"}' \
  http://127.0.0.1:8480/wfm/v1/clients
curl -s http://127.0.0.1:8480/wfm/v1/clients/edge-03/bootstrap -o margo-bootstrap-edge-03.sh
```

## デモ VM にまとめて入れる

デモ VM（edge-01、edge-02、gw-01）には、上の手順を 1 台ずつ行う必要はありません。
`deploy/60-standalone-devices.sh` が、同じことを SSH で自動的に行います。`deploy/up.sh` の最後でも自動で実行されます。

スクリプトは、引数によって対象を変えられます。

```bash
deploy/60-standalone-devices.sh            # 3 台すべて
deploy/60-standalone-devices.sh edge-02    # 指定した VM だけ
deploy/60-standalone-devices.sh --update   # クライアントを再起動して新しいイメージを取り込む
```

スクリプトの中では、VM ごとに次の順で処理が進みます。

1. VM で podman と `podman.socket` が使えるようになり、cloud-init が終わるまで待ちます。
2. VM で flightctl エージェントが動いていないかを確かめます。動いていれば中止します。その場合は、先に `deploy/uninstall.sh --mode flightctl` を実行してください。
3. デバイスを登録し、インストールスクリプトを SSH で実行します。
4. 各デバイスの Profile とホスト情報が届くまで待ちます。

2 番目の確認があるのは、flightctl モードの名残があるまま Margo クライアントを入れると、1 台のデバイスを 2 つの管理ソフトが奪い合うことになるからです。

## 手元のマシンに入れる

デモ VM 以外のマシンも、デバイスとして加えられます。
ただし、クライアントが動き、管理サーバーに届くための条件があります。次の条件を満たしてから、[UI から登録する](#ui-から登録する) の手順を行ってください。

1 つ目は実行環境です。root で実行でき、`podman` と systemd（Quadlet 対応の podman 4.4 以降）が入っている必要があります。

2 つ目はネットワークです。ワークロード管理 API（`192.168.150.2:443`）、証明書発行サービス（`192.168.150.1:9443`）、レジストリ（`192.168.150.1:5050`）に届かなければなりません。
既定の設定では、どれもエッジブリッジ `virbr-margo` 上のアドレスです。そのため、実際に加えられるのは、同じ libvirt ネットワークにつないだ VM です。

3 つ目は、レジストリの CA を信頼していることです。信頼していないと、コンテナイメージを取得できません。
この CA は、スクリプトが置く `/etc/margo/initial-trust.pem` と同じものです。

4 つ目は、アプリの実行環境です。Compose のアプリを動かすなら `podman-compose` が、Helm のアプリを動かすなら Kubernetes が必要です。

3 つ目の条件は、スクリプトを実行したあとに、次のように設定します。
CA をコンテナの証明書ディレクトリに置き、サービスを再起動します。

```bash
mkdir -p /etc/containers/certs.d/192.168.150.1:5050
cp /etc/margo/initial-trust.pem /etc/containers/certs.d/192.168.150.1:5050/ca.crt
systemctl restart margo-wfm-client margo-otel-collector
```

## ゼロタッチ登録で加える

ここまでの方法では、デバイスごとにスクリプトを配る必要がありました。台数が増えると、これは大きな手間です。
ゼロタッチ登録は、デバイスの電源を入れるだけで加える方法です。このデモ独自の拡張です。

使うのは、デバイスメーカーが工場で入れた出荷時証明書と、全台共通のソフトウェアイメージです。
運用者がすることは、管理サーバーでメーカーを信頼し、シリアル番号を受け入れることだけです。

実は、Margo の認証・認可フレームワークは、メーカーが入れた証明書から登録に必要なものを作る仕組み（FDO、BRSKI など）を、まだ規定していません（[Identity Layers](https://docs.margo.org/specification/identity/credential-provisioning/#identity-layers-informative)）。
このデモは、その空白を独自に埋めています。

次の図は、メーカー、運用者、デバイスの 3 者が、どの順に何をするかを描いたものです。

```mermaid
sequenceDiagram
  participant Mfr as デバイスメーカー
  participant Op as プラントオペレーター（管理サーバー）
  participant Dev as デバイス（ztp-01）
  Mfr->>Dev: 工場で出荷時証明書と共通イメージを入れる
  Op->>Op: メーカーの CA を信頼する
  opt --claim のとき
    Op->>Op: シリアル番号を受け入れ予約（名前・ラベル）
  end
  Dev->>Op: 電源オン、出荷時証明書を証明書発行サービスに示す
  Note over Op: 予約が無ければ「未受け入れ」に出るので UI で受け入れる
  Op-->>Dev: 身元証明書と名前
  Dev->>Op: Profile を報告し、動き始める
```

図から読み取ってほしいのは、受け入れの予約が先でも後でもよいことです。
予約がなければ、デバイスは受け入れ待ちとして現れ、運用者が UI で受け入れます。

このデモでは、コンテナデバイスでこの流れを試せます。コンテナデバイスは、bootc の OS イメージを podman のコンテナとして起動したデバイスで、どちらのモードでも使えます。
UI の「ゼロタッチ登録」の「コンテナデバイスを追加」で加えるか、次のコマンドを実行します。予約せずに作ると、UI で受け入れる場面を見せられます。

```bash
deploy/70-ztp-device.sh                                  # 予約せずに作る
deploy/70-ztp-device.sh --claim --site Tokyo --line test-line   # 先に予約してから作る
```

仮想マシンでこの流れを試すときは `--vm` を付けます。edge-03 という VM ができます（standalone モードのみ）。

共通イメージのスクリプトは `GET /wfm/v1/ztp/image` で取得します。
中身は上の [インストールスクリプトの中身](#インストールスクリプトの中身) とほぼ同じですが、全台共通にするために 3 点が違います。

まず、登録トークンが入っていません。
次に、`client.yaml` の `clientId` が空です。デバイスの名前は、登録時に管理サーバーから受け取ります。
そして、出荷時証明書を `/etc/margo/idevid/device.crt` と `device.key` に置きます。

仕組みと手順の詳細は [ゼロタッチ登録でデバイスを加える](../using/zero-touch-onboarding.md) を参照してください。

## デバイスを外す

使わなくなったデバイスは、UI のデバイス詳細で「廃止」を押して外します。API では `DELETE /wfm/v1/clients/{id}` を呼びます。

廃止すると、受け入れリストとそのデバイスのデプロイ記録が消えます。以後、そのデバイスからの要求は 403 になります。
ただし、デバイス上のクライアントやアプリは残ります。これらも消すには、[モードの切り替えとアンインストール](switching-modes-and-uninstalling.md) の手順を使います。
