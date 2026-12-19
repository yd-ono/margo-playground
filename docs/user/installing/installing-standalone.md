**日本語** | [English](installing-standalone.en.md)

# standalone モードで構築する（既定）

この章では、既定の standalone モードでデモ環境を組み立てます。
standalone モードは、Margo 仕様を完全に再現するリファレンス構成です。管理側とデバイスが、Margo の仕様だけでつながります。

手順そのものは、構築スクリプトを 1 回実行するだけです。
ただし初回は、VM の作成と MicroShift の導入に時間がかかります。気長に待ってください。

始める前に、[インストールの準備](preparing-installation.md) でホストの要件を確かめておいてください。
構築が終わると、エッジ VM 3 台（edge-01、edge-02、gw-01）がデバイスとして管理サーバー（Workload Fleet Manager）に登録され、ブラウザの UI から操作できるようになります。

## standalone モードの仕組み

手順に入る前に、できあがる構成を見ておきます。
次の図は、ホスト側の管理部品と、デバイスの中で動くものの関係を描いたものです。

```mermaid
flowchart LR
  subgraph host["ホスト"]
    GW["Margo Gateway<br/>SOUTHBOUND=none"]
    REG["Application Registry"]
  end
  subgraph dev["デバイス（systemd Quadlet）"]
    CL["margo-wfm-client.container"]
    OC["margo-otel-collector.container"]
    WL["アプリ<br/>podman-compose / helm"]
  end
  CL -->|"ワークロード管理 API（相互 TLS）"| GW
  CL -->|"証明書発行サービス（discovery・bundle・enroll）"| GW
  CL -->|"ベンダー拡張 client-config"| GW
  CL -->|"部品の宣言順にインストール"| WL
  WL -->|"pull"| REG
```

図で注目してほしいのは、矢印がすべてデバイスの側から出ていることです。デバイスの管理クライアントが自分から管理側へ問い合わせ、アプリを自分でインストールします。

管理側の Gateway は、環境変数 `SOUTHBOUND=none` で起動します。
つまり、下にフリート管理ソフトを持たず、Margo のワークロード管理 API（Workload Management API）、証明書発行サービス（Margo Identity Service）、レジストリからの取り込みだけを提供します（ほかに UI 向けの管理 API があります）。

デバイスには、管理サーバーが発行するインストールスクリプトで、Margo 管理クライアントと OpenTelemetry コレクターを入れます。
どちらも systemd の Quadlet ユニット（`margo-wfm-client.container`、`margo-otel-collector.container`）として動きます。

アプリをインストールするのは、管理クライアント自身です。
クライアントは指示書（ApplicationDeployment）の部品を宣言順にインストールします。Compose Archive には `podman-compose` を、Helm chart には `helm upgrade --install` を使い、`wait` と `timeout` を守ります（[Application Description Property Handling（Compose）](https://github.com/margo/deployment-specification-compose/blob/pre-draft/specification/applications/application-description.md#application-description-property-handling)、[Workload Target Requirements](https://docs.margo.org/specification/workload-targets/workload-target-requirements/)）。

確認の間隔や停止時間のように、仕様の文書では運べない設定もあります。
これらは、ワークロード管理 API と同じ相互 TLS の上でベンダー拡張 `GET /api/v1/x-margo-demo-extensions/client-config` を使って配ります。
名前を `x-<name>-extensions` の形にしているのは、仕様の拡張規則に沿うためです（[Specification Extensions](https://docs.margo.org/specification/extensibility/specification-extensions/)）。

## 前提条件

構築を始める前に、次の 2 点を確かめてください。

- [インストールの準備](preparing-installation.md) の要件を満たしていること。
- 別のモード（flightctl）がインストールされていないこと。`.state/mode` がないか、中身が `standalone` なら問題ありません。

2 つ目の条件が必要なのは、モードの混在を防ぐためです。flightctl モードが入っていると、構築スクリプトは途中で止まります。

## 手順

ここからが本番です。3 つの手順で、構築から動作確認までを進めます。

1. リポジトリのディレクトリで、構築スクリプトを実行します。

   ```bash
   cd margo-playground   # リポジトリを取得したディレクトリ
   deploy/up.sh
   ```

   `MARGO_MODE` を指定しなければ、standalone モードになります。
   スクリプトは、内部で次の順に小さなスクリプトを呼び出します。

   ```mermaid
   flowchart TB
     S1["1. 10-networks.sh<br/>podman・libvirt ネットワーク、ファイアウォール"] --> S2["2. 30-margo.sh<br/>証明書の基盤、レジストリ、中央コレクター、Prometheus、<br/>Gateway、デバイスシミュレーター、UI、<br/>サンプルの公開（40-publish-samples.sh）"]
     S2 --> S3["3. .state/mode に standalone を記録"]
     S3 --> S4["4. 50-edge-vms.sh<br/>edge-01、edge-02、gw-01 を作成"]
     S4 --> S5["5. 60-standalone-devices.sh<br/>各 VM を登録し、インストールスクリプトを実行"]
     S5 --> S6(["UI の URL を表示"])
   ```

   まずネットワークとファイアウォールを整え、次に管理側の部品をそろえます。
   `30-margo.sh` が起動するのは、証明書の基盤（CA と鍵）、レジストリ、中央コレクター、Prometheus、Gateway、デバイスシミュレーター（`margo-device-sim`）、UI です。サンプルアプリの公開（`40-publish-samples.sh`）もここで行います。

   続いて `.state/mode` に `standalone` を記録し、`50-edge-vms.sh` が edge-01、edge-02、gw-01 を作ります。
   VM の中は cloud-init で準備され、podman、podman-compose、MicroShift が入ります。
   最後に `60-standalone-devices.sh` が、各 VM をデバイスとして登録し、インストールスクリプトを実行します。

   成功すると、最後に `Demo ready (standalone mode). Open http://...` という行が表示されます。
   途中で「The ... mode is installed. Run deploy/uninstall.sh first」と表示されて止まったときは、別のモードが入っています。
   [モードの切り替えとアンインストール](switching-modes-and-uninstalling.md) に従って片付けてから、もう一度実行してください。

2. 最後に表示された URL（`http://<ホストのアドレス>:8800`）を、ブラウザで開きます。

   UI のホーム画面が表示されれば、管理側は動いています。
   右上に「Margo ゲートウェイに接続できません」と出るときは、Gateway が動いていません。[トラブルシューティング](../using/troubleshooting.md) の「まず確かめること」から調べてください。

3. 「デバイス」画面で、edge-01、edge-02、gw-01 が報告中になっていることを確かめます。

   gw-01 の配下には、`gw-01/sensor-a` と `gw-01/sensor-b` も表示されます。
   これで、デバイスのクライアントが証明書を受け取り、管理サーバーと話せるようになったことがわかります。
   デバイスが現れない、またはオンラインにならないときは、[トラブルシューティング](../using/troubleshooting.md) のデバイスの節を参照してください。

### 手順 1 の最後でデバイスに起きること

構築の最終段階で、`60-standalone-devices.sh` は VM ごとに一連のやり取りをします。
次の図はその流れを順に描いたものです。詳しくは [デバイスを準備する](provisioning-devices.md) を参照してください。

```mermaid
sequenceDiagram
  participant S as 60-standalone-devices.sh
  participant GW as Gateway（管理 API）
  participant VM as VM（root）
  participant CL as 管理クライアント
  S->>VM: cloud-init と podman.socket の準備を待つ
  S->>GW: デバイスを登録（POST /wfm/v1/clients）
  S->>GW: インストールスクリプトを取得（GET .../bootstrap）
  S->>VM: SSH でスクリプトを実行
  VM->>CL: Quadlet ユニットを置いて起動
  CL->>GW: 証明書発行サービスから discovery と SPIFFE bundle を取得
  CL->>GW: 証明書の発行申請と登録トークンで身元証明書を取得（POST /enroll/v1/svid）
  CL->>GW: Profile を報告し、State Manifest の確認を開始
  S->>GW: 全台の Profile とホスト情報が届くまで待つ
```

スクリプトが手を貸すのは、登録とインストールスクリプトの実行までです。
その先の証明書の取得や Profile の報告は、デバイスのクライアントが自分で進めます。

## 確認

UI だけでなく、コマンドラインからも構築結果を確かめられます。
Gateway のモードが `standalone` であることと、デバイスでクライアントが動いていることを見ます。

```bash
# Gateway のモード（"mode": "standalone" であること）
curl -s http://127.0.0.1:8480/wfm/v1/info

# デバイスのクライアントが動いていること
ssh -i .state/vms/id_ed25519 margo@192.168.150.11 systemctl is-active margo-wfm-client margo-otel-collector
```

2 つ目のコマンドで、`active` が 2 行表示されれば正常です。

さらに確かめたいときは、UI の「仕様準拠テスト」で「テストを実行」を押します。45 項目がすべて合格すれば、Gateway が仕様どおりに応答しています。

## 一部だけ作り直す

構築後に Gateway や UI だけを直したいとき、全体を作り直す必要はありません。
次の表は、部品ごとの作り直し方の一覧です。必要な行を探して使ってください。

| したいこと | コマンド |
|---|---|
| Gateway だけをビルドし直して再起動する | `deploy/30-margo.sh --only gateway`（デバイスシミュレーターも同じイメージで再起動します） |
| デバイスシミュレーターだけを起動し直す | `deploy/30-margo.sh --only sim` |
| UI だけをビルドし直して再起動する | `deploy/30-margo.sh --only ui` |
| デバイス所有者の Helm chart（`margo-otel-k8s`）をレジストリに公開し直す | `deploy/30-margo.sh --only charts` |
| クライアントのイメージを作り直して配る | `deploy/30-margo.sh --only client` のあと `deploy/60-standalone-devices.sh --update` |
| 特定の VM だけを作る | `deploy/50-edge-vms.sh edge-02` のあと `deploy/60-standalone-devices.sh edge-02` |
| ビルド済みのイメージを使って速く再構築する | `SKIP_BUILD=1 deploy/up.sh` |

## ゼロタッチ登録のデバイスを加える

`deploy/up.sh` が作るのは、edge-01、edge-02、gw-01 の 3 台だけです。
電源を入れるだけで登録される 4 台目の VM `edge-03`（Fedora 44、`192.168.150.13`）は、試したくなったときに作ります。

作り方は 2 通りです。
予約せずに起動し、あとから UI の「ゼロタッチ登録」で受け入れるなら、次のコマンドを実行します。

```bash
deploy/70-ztp-device.sh
```

先に受け入れ予約をしてから起動するなら、拠点（site）とライン（line）を添えて実行します。

```bash
deploy/70-ztp-device.sh --claim --site Tokyo --line test-line
```

たくさんのデバイスで試したいときは、VM を作らずに、UI の「ゼロタッチ登録」にあるデバイスシミュレーターを使います。
詳しくは [ゼロタッチ登録でデバイスを加える](../using/zero-touch-onboarding.md) と [フリートを管理する](../using/managing-fleets.md) を参照してください。

## 次の手順

これで、Margo のデモ環境ができあがりました。

まず画面に慣れたい方は、[UI の概要](../using/ui-overview.md) から読み進めてください。
margo.org のユーザーストーリーに沿って体験したい方は、[ユーザーストーリーを体験する](../using/user-stories.md) へ進みます。
手元の別のマシンをデバイスとして加えたいときは、[デバイスを準備する](provisioning-devices.md) を参照してください。
