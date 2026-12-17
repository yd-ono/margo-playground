**日本語** | [English](preparing-installation.en.md)

# インストールの準備

この文書は、Margo Playground を自分のホストに構築しようとしている人のためのものです。
構築スクリプトはホストのネットワークとファイアウォールを書き換えます。そのため、実行する前に、何が作られ、どのポートが使われるかを知っておいてください。

読み終えると、ホストが要件を満たしているかを判断でき、構築後の姿（ネットワーク、VM、ポート、生成ファイル）を思い描けるようになります。
準備が整ったら、standalone モードか flightctl モードの構築手順へ進みます。

## ホストの要件

このデモは、1 台の Linux ホストの上に、管理側のコンテナとエッジデバイス役の VM をまとめて載せます。
RHEL である必要はありません。動作を確かめているのは RHEL 9.6（カーネル 5.14）です。OS、CPU、メモリ、ディスクの目安は [README の動作環境](../../../README.md#動作環境) にまとめています。

必要なソフトウェアは `podman`（5.0 以降）、`libvirt` / KVM（`virsh`、`virt-install`、`qemu-img`）、`firewalld`、`genisoimage`、`python3`、`curl`、`ssh` です。
flightctl モードで構築するときは、これに加えて `helm` が必須です。
コンテナはすべて root の podman で動くため、`sudo` を使えるユーザーで作業してください。

Go や Node.js をホストに入れる必要はありません。ビルドはすべてコンテナの中で行うためです。

一方で、インターネット接続は欠かせません。コンテナイメージ、VM のクラウドイメージ、RPM、MicroShift をダウンロードするからです。
ディスクは、VM イメージとコンテナイメージで数十 GiB を使います（空きは最小 50 GiB、推奨 100 GiB）。

### VM の大きさ

CPU とメモリは、作られる VM の合計に、コントロールプレーンの分の余裕を足して見積もります。

`deploy/up.sh` が作る VM は次の 3 台で、合計は 8 vCPU・14 GiB です。

- edge-01: Fedora 44。2 vCPU、メモリ 3 GiB
- edge-02: CentOS Stream 9 + MicroShift。4 vCPU、メモリ 8 GiB
- gw-01: Fedora 44 の see-thru gateway。2 vCPU、メモリ 3 GiB

このほかに、ゼロタッチ登録を試すための edge-03（Fedora 44。2 vCPU、メモリ 2 GiB）があります。
edge-03 は `deploy/70-ztp-device.sh` を実行したときだけ作られます。

## 作られるネットワーク

構築スクリプト（`deploy/10-networks.sh`）は、管理側のコンテナ用とエッジ VM 用に、2 つのネットワークを作ります。
名前はすべて `margo-` で始まります。すでにあれば作り直しません。

次の図は、ホストの中にできるネットワークと、そこにつながるものを描いたものです。

```mermaid
flowchart TB
  subgraph host["ホスト（RHEL 9）"]
    GW["margo-gateway<br/>ワークロード管理 API"]
    subgraph pnet["podman ネットワーク margo-net（10.89.150.0/24）"]
      UI["margo-ui"]
      REG["margo-registry"]
      OBS["margo-otel-central<br/>margo-prometheus"]
      SIM["margo-device-sim<br/>（standalone）"]
      FC["margo-flightctl-*<br/>（flightctl）"]
    end
  end
  subgraph enet["libvirt ネットワーク margo-edge（NAT、192.168.150.0/24）"]
    BR["ブリッジ virbr-margo<br/>ホストは .1、margo-gateway は .2"]
    E1["edge-01 .11"]
    E2["edge-02 .12"]
    G1["gw-01 .21"]
    E3["edge-03 .13<br/>（必要なときだけ）"]
  end
  GW --- pnet
  GW --- BR
  BR --- E1 & E2 & G1 & E3
```

ポイントは、Gateway（`margo-gateway`）だけが両方のネットワークにまたがっていることです。

1 つ目の podman ネットワーク `margo-net`（`10.89.150.0/24`）は、コントロールプレーンのコンテナ同士が話すためのものです。
UI、レジストリ、中央コレクター、Prometheus、そしてモードに応じてデバイスシミュレーターか flightctl のコンテナがここに入ります。

2 つ目の libvirt ネットワーク `margo-edge` は、エッジ VM がつながる NAT ネットワークです。
ブリッジは `virbr-margo`（`192.168.150.0/24`）で、ホストは `.1` です。
VM には DHCP で決まったアドレスが割り当てられます。edge-01 は `.11`、edge-02 は `.12`、gw-01 は `.21`、edge-03 は `.13` です。

ワークロード管理 API（Workload Management API）には、このエッジブリッジ上の専用アドレス `192.168.150.2` を割り当てます。
Gateway のコンテナを、podman ネットワーク `margo-edge-direct` でブリッジにつなぐ仕組みです。
なぜ専用アドレスが必要なのかは、[共有ホストでの注意](#共有ホストでの注意) で説明します。

## 使うポート

次の表は、構築後に待ち受けるポートの一覧です。ファイアウォールを確かめるときや、接続できないときに引いて使ってください。

| ポート | 待ち受け | 用途 | モード |
|---|---|---|---|
| 443 | `192.168.150.2` | Margo のワークロード管理 API（相互 TLS） | 両方 |
| 9443 | ホスト | 証明書発行サービス（Margo Identity Service。discovery、SPIFFE bundle、`/enroll/v1/svid`） | 両方 |
| 5050 | ホスト | Application Registry（OCI、TLS） | 両方 |
| 8800 | ホスト | アプリカタログ UI | 両方 |
| 8480 | `127.0.0.1` | Gateway の管理 API（`/wfm/v1`、UI が nginx 経由で使用） | 両方 |
| 4318 | ホスト | 中央 OTLP/HTTP コレクター（データ送信を許可したデバイスだけが使用） | 両方 |
| 9095 | `127.0.0.1` | Prometheus | 両方 |
| 3443 | ホスト | flightctl API | flightctl のみ |
| 7443 | ホスト | flightctl エージェント用エンドポイント（相互 TLS） | flightctl のみ |

libvirt の firewalld ゾーンは、DHCP・DNS・SSH 以外の通信を拒否します。
そのままでは VM から管理側へ届かないため、`10-networks.sh` が、VM から使うポート（443、9443、5050、4318、3443、7443）を `libvirt` ゾーンに追加します。
この追加は恒久設定にも書き込まれます。

## 共有ホストでの注意

このデモは、ほかのデモと同じホストで動くことを前提にしています。
そのため、構築スクリプトは自分の名前（`margo-`）が付いたもの以外には触れません。

具体的には、次のものはそのまま残ります。

- 別のローカルレジストリ（`:5443`）
- registry-ui（`:8080`）
- `margo-` 以外の名前の libvirt VM とネットワーク
- 別の Kubernetes（ホストのすべてのアドレスで 443/TCP を DNAT しています）

ここで問題になるのが最後の 1 つです。
Margo の仕様は、ワークロード管理 API に 443 番ポートを使うよう求めています（[Transport](https://docs.margo.org/specification/margo-management-interface/api-requirements-and-security/#transport)）。
ところが、ホストの 443 はすでに別の Kubernetes が使っています。

そこで、Gateway にエッジブリッジ上の専用アドレス `192.168.150.2` を与え、そのアドレスで 443 を待ち受けます。
デバイスから見たワークロード管理 API の URL は `https://192.168.150.2` です。
次の図は、2 つの 443 番が互いにぶつからない様子を描いたものです。

```mermaid
flowchart LR
  VM["エッジ VM"] -->|"https://192.168.150.2:443"| GW["margo-gateway<br/>（専用アドレス）"]
  X["ホストの各アドレスの :443"] -->|"DNAT（別のデモ）"| K["別の Kubernetes"]
```

宛先のアドレスが違うため、エッジ VM の通信は DNAT の対象になりません。仕様どおりの 443 番で、Gateway に直接届きます。

## 生成されるファイル

構築で生成されるものは、すべてリポジトリ直下の `.state/` に入ります。証明書の基盤（CA と鍵）、設定、データベース、レジストリの中身、VM の鍵などです。
ホストのほかの場所は汚さないので、片付けるときもこのディレクトリを見れば済みます。

よく参照するのは次のファイルです。

- `.state/mode`: インストール中のモード（`standalone` または `flightctl`）
- `.state/margo/data/`: Gateway のデータ（`state.json`、証明書の基盤、キャッシュ）。root 所有です
- `.state/vms/id_ed25519`: VM にログインするための SSH 鍵（ユーザー `margo`）
- `.state/edge-net.xml`: libvirt ネットワークの定義

`.state/` は、削除しない限り残ります。完全に消す方法は [モードの切り替えとアンインストール](switching-modes-and-uninstalling.md) を参照してください。

## 次の手順

準備ができたら、構成を選んで構築に進みます。

はじめての方には、既定の standalone モードをおすすめします。Margo 仕様を完全に再現するリファレンス構成です。
手順は [standalone モードで構築する](installing-standalone.md) にあります。

もう 1 つの flightctl モードは、既存のソフトウェア（flightctl）を Margo 仕様に準拠させる構成です。
手順は [flightctl モードで構築する](installing-flightctl-mode.md) にあります。
