**日本語** | [English](components.en.md)

# 構成要素リファレンス

この章では、Margo Playground を形づくるコンテナ、サービス、仮想マシンを 1 つずつ紹介します。インストールした環境の中身を知りたい人や、トラブルの原因を探す人に向けた章です。

読み終えると、どの部品がなぜ存在し、互いにどうつながるのかがわかります。イメージ名やポート番号も、ここで確かめられます。

中心にいるのは Margo Gateway（`margo-gateway`）です。これは Margo の管理サーバー（Workload Fleet Manager）、つまりアプリを配る管理側の本体です。ほかの部品は、この Gateway を支えるか、Gateway から指示を受けるかのどちらかです。

記述の出典は `deploy/env.sh`、`deploy/10-networks.sh`、`deploy/20-flightctl.sh`、`deploy/30-margo.sh`、`deploy/50-edge-vms.sh`、`deploy/70-ztp-device.sh` と、Gateway が配るブートストラップスクリプト（`src/internal/gateway/standalone.go`）です。

## 全体の構成

まず、全体を 1 枚の図で眺めます。ホストの上でコンテナが動き、その隣の仮想ネットワークにエッジ VM が並んでいます。

```mermaid
flowchart LR
  subgraph host["ホスト（rootful podman、margo-net 10.89.150.0/24）"]
    ui["margo-ui<br/>:8800"]
    gw["margo-gateway<br/>北向き REST 127.0.0.1:8480<br/>証明書発行サービス :9443"]
    reg["margo-registry<br/>:5050"]
    otel["margo-otel-central<br/>:4318"]
    prom["margo-prometheus<br/>127.0.0.1:9095"]
    sim["margo-device-sim<br/>（standalone のみ）"]
    fctl["margo-flightctl-*<br/>:3443 / :7443<br/>（flightctl のみ）"]
  end
  wmip["ワークロード管理 API 専用アドレス<br/>192.168.150.2:443"]
  subgraph edge["margo-edge 192.168.150.0/24（libvirt）"]
    e1["edge-01 .11"]
    e2["edge-02 .12<br/>MicroShift"]
    g1["gw-01 .21<br/>see-thru gateway"]
    e3["edge-03 .13<br/>ゼロタッチ登録"]
  end
  ui -->|"/wfm/"| gw
  gw --- wmip
  gw --> reg
  gw --> prom
  prom -->|":8889 を取得"| otel
  gw --> sim
  gw -->|"flightctl モード"| fctl
  edge -->|"相互 TLS"| wmip
  edge -->|"登録・バンドル"| gw
  edge -->|"部品の取得"| reg
  edge -->|"テレメトリ（許可時）"| otel
  edge -.->|"エージェント（flightctl モード）"| fctl
```

図から読み取ってほしいのは、デバイスが話しかける相手が大きく 3 つあることです。1 つ目は Gateway（登録と指示書の受け取り）、2 つ目はレジストリ（アプリの部品の取得）、3 つ目は中央コレクター（テレメトリの送信）です。flightctl モードでは、これに flightctl のエージェント用の口が加わります。

## 2 つのモードで変わるもの

このデモには 2 つのモードがあります。既定の standalone は、Margo 仕様を完全に再現するリファレンス構成です。もう 1 つの flightctl は、既存のソフトウェア（flightctl）を Margo 仕様に準拠させる構成です。

どちらのモードでも、Gateway、UI（`margo-ui`）、レジストリ（`margo-registry`）、中央 OTLP コレクター（`margo-otel-central`）、Prometheus（`margo-prometheus`）は同じように動きます。違うのは、Gateway の南側に何がいるかです。Gateway はこの違いを環境変数で切り替え、standalone では `SOUTHBOUND=none`、flightctl では `SOUTHBOUND=flightctl` で起動します。

standalone モードでは、各デバイスで Margo 管理クライアントが Quadlet（systemd）として動きます。デバイス上の OTEL コレクターも Quadlet です。ホストではデバイスシミュレーター（`margo-device-sim`）が動き、模擬デバイスを増やせます。flightctl のコントロールプレーンとエージェントはありません。

一方の flightctl モードでは、ホストで flightctl のコントロールプレーン（`margo-flightctl-*`）が動き、各デバイスには flightctl エージェントが入ります。デバイスに Margo 管理クライアントはありません。その代わりに、Gateway の flightctl アダプターが flightctl の状態からデバイスの特性（Profile）とデプロイ状況（Deployment Status）を作ります。デバイス上の OTEL コレクターは flightctl の compose アプリとして起動し、エージェントにはデバイス所有者の設定を追加します。デバイスシミュレーターは動きません。

インストール済みのモードは `.state/mode` に記録されます。モードを切り替えるときは、先に `deploy/uninstall.sh` を実行します（[コマンドリファレンス](cli-commands.md#deployuninstallsh)）。

## ネットワークとポート

部品同士は 3 つのネットワークでつながります。役割を分けているのは、コンテナ同士の内輪の通信と、エッジ VM から入ってくる通信を分けるためです。

- `margo-net` は podman ネットワーク（`10.89.150.0/24`）です。コントロールプレーンのコンテナ同士が、ここで話します。
- `margo-edge` は libvirt の NAT ネットワーク（ブリッジ `virbr-margo`）です。ホスト側のアドレスは `192.168.150.1/24` で、DHCP の範囲は `.100`〜`.199`、ドメインは `edge.margo.demo` です。エッジ VM はここにつながります。
- `margo-edge-direct` は podman の unmanaged bridge（`/etc/containers/networks/margo-edge-direct.json`）です。Margo のワークロード管理 API（Workload Management API）専用の固定アドレス `192.168.150.2` を持ち、ブリッジ `virbr-margo` に直接つながります。

ワークロード管理 API にだけ専用のアドレスを用意しているのは、デバイスから `:443` への通信を、ホスト自身の `443` 番ポートに頼らずに届けるためです。共有ホストでは、ホストの `443` をほかのソフトウェアが使っていることがあります。`deploy/10-networks.sh` は、firewalld の `libvirt` ゾーンで `7443`、`3443`、`443`、`9443`、`5050`、`4318` を開けます。

ホストに公開するポートを次の表にまとめます。「バインド」はどのアドレスで待ち受けるか、括弧内はコンテナ内のポートです。最後の列は、そのポートがどちらのモードで使われるかを示します。

| ポート | バインド | コンテナ | 内容 | モード |
|---|---|---|---|---|
| `443` | `192.168.150.2` | `margo-gateway` | Margo のワークロード管理 API（相互 TLS、TLS 1.3） | 両方 |
| `9443` | `0.0.0.0` | `margo-gateway` | 証明書発行サービス（Margo Identity Service）: ディスカバリ、トラストバンドル、身元証明書（SPIFFE Verifiable Identity Document）の登録 | 両方 |
| `8480` | `127.0.0.1` | `margo-gateway`（`:8080`） | 北向き REST `/wfm/v1/*` | 両方 |
| `8800` | `0.0.0.0` | `margo-ui`（`:8080`） | UI | 両方 |
| `5050` | `0.0.0.0` | `margo-registry`（`:5000`） | OCI レジストリ（HTTPS） | 両方 |
| `4318` | `0.0.0.0` | `margo-otel-central` | 中央 OTLP/HTTP | 両方 |
| `9095` | `127.0.0.1` | `margo-prometheus`（`:9090`） | Prometheus | 両方 |
| `3443` | `0.0.0.0` | `margo-flightctl-api` | flightctl のユーザー API | flightctl |
| `7443` | `0.0.0.0` | `margo-flightctl-api` | flightctl のエージェント用（相互 TLS） | flightctl |

公開しないポート（`margo-gateway` の `8443` と `8090`、`margo-device-sim` の `8099` など）は、次の節でそれぞれのコンテナと一緒に説明します。

## コントロールプレーンのコンテナ

ホストで動くコンテナは、どれも rootful podman で `--restart=always` を付けて起動し、`margo-net` に接続します。ここでは Gateway から順に、各コンテナが何のためにあるかを見ていきます。

### margo-gateway

Gateway は Margo の管理サーバーの本体です。北側では、デバイス向けのワークロード管理 API と、登録の窓口である証明書発行サービスを提供します。flightctl モードでは南側で flightctl を操作し、flightctl アダプター（`src/internal/gateway/adapter.go`）が各デバイスの管理クライアント（Workload Fleet Manager Client）の役割を担います。

イメージは `localhost/margo/gateway:1.0.0` です。`images/gateway/Containerfile` で UBI 9 minimal をもとに作ります。ネットワークは `margo-net` と `margo-edge-direct`（`ip=192.168.150.2`）の 2 つにつながります。両方のモードで動きます。

Gateway の記憶は、ホストの `.state/margo/data` にあります。これをコンテナの `/data` にマウントし、`state.json`、`pki/`、`blobs/` を置きます。そのため、コンテナを作り直しても登録済みのデバイスや証明書は消えません。

Gateway は、コンテナの中で 5 つの口を開けます（`src/internal/gateway/server.go` の `Run`）。

- `443` は Margo のワークロード管理 API（相互 TLS、TLS 1.3）です。`margo-edge-direct` 上の `192.168.150.2:443` として公開します。
- `8443` も Margo のワークロード管理 API で、ハンドラーは `443` と同じです。公開せず、適合性チェック、API プレイグラウンド、デバイスシミュレーターが使います。
- `9443` は証明書発行サービス（ディスカバリ文書、SPIFFE トラストバンドル、身元証明書の登録）です。ホストの `0.0.0.0:9443` に公開します。
- `8080` は UI 用の北向き REST `/wfm/v1/*` です。ホストの `127.0.0.1:8480` に公開します。
- `8090` は OIDC 発行者 `http://margo-gateway:8090/oidc` です。flightctl の認証に使い、`margo-net` の中だけで使います。

モードによって追加のマウントがあります。standalone では、UI の端末機能のために、ホストの `.state/vms/id_ed25519` を `/ssh/id_ed25519` に読み取り専用でマウントします。flightctl では、flightctl の CA（`.state/flightctl/pki/ca.crt`）を `/flightctl/ca.crt` にマウントします。

### margo-ui

UI は、アプリケーションカタログの画面です。Red Hat Design System で作り、nginx で配信します。イメージは `localhost/margo/ui:1.0.0`（`images/ui/Containerfile`、`ubi9/nginx-124`）です。ホストの `8800` をコンテナの `8080` につなぎ、`margo-net` に接続します。両方のモードで動きます。

UI 自体はデータを持ちません。nginx が `/wfm/` を `http://margo-gateway:8080` に中継し、`/wfm/v1/clients/{id}/console` は WebSocket として中継します（`ui/nginx.conf`）。画面は `GET /wfm/v1/info` の `mode` を見て、モードに合わせて表示を切り替えます。

### margo-registry

レジストリは、アプリケーションレジストリ（Application Registry）とコンポーネントレジストリ（Component Registry）を兼ねる OCI レジストリです（仕様の [Application Registry](https://docs.margo.org/specification/applications/application-registry/#overview-of-api-endpoints)）。デバイスは、アプリを入れるときにここから部品を取ってきます。

イメージは `docker.io/library/registry:2` です。ホストの `5050` をコンテナの `5000` につなぎ、HTTPS で提供します。TLS にはインフラ CA が発行した `tls-server.crt` と `tls-server.key` を使い、データは `.state/margo/registry` に置きます。`REGISTRY_STORAGE_DELETE_ENABLED=true` で起動するので、イメージの削除もできます。両方のモードで動きます。

中に入っているものは、大きく 3 種類に分かれます。1 つ目はプラットフォームの部品で、管理クライアントのイメージ `margo/platform/margo-wfm-client:1.0.0`（standalone モードで使います）があります。OTEL コレクター `margo/platform/otel-collector:0.115.1`（`otel/opentelemetry-collector-contrib:0.115.1` の複製）と、Kubernetes デバイス用コレクターの Helm チャート `margo/platform/charts/margo-otel-k8s`（`0.1.1`）もここです。

2 つ目はアプリの部品です。サンプルワークロードのイメージ `margo/images/demo-app:1.0.0` と `margo/images/redis:7`、Margo Compose Archive のコンポーネント `margo/components/*`、Helm チャート `margo/charts/line-monitor` があります。3 つ目はアプリケーションパッケージ `margo/apps/*` で、`hello-world`、`line-monitor`、`vision-inspector` の 3 つです。

### margo-otel-central

中央コレクターは、エンドユーザーが送信を許可したデバイスから OTLP を受け取ります。許可がないデバイスのテレメトリは、ここには届きません。

イメージは `docker.io/otel/opentelemetry-collector-contrib:0.115.1` です。公開するのはホストの `4318`（OTLP/HTTP）だけで、`4317`（gRPC）と `8889`（Prometheus エクスポーター）は公開しません。設定は `.state/margo/otel/config.yaml` です。両方のモードで動きます。

### margo-prometheus

Prometheus は、中央コレクターが受け取ったメトリクスを集めて保存します。`margo-otel-central:8889` を 15 秒ごとに取得し、その設定は `.state/margo/prometheus/prometheus.yml` にあります。

イメージは `docker.io/prom/prometheus:v2.55.1` です。ホストの `127.0.0.1:9095` をコンテナの `9090` につなぎます。両方のモードで動きます。

### margo-device-sim

デバイスシミュレーターは、模擬デバイスを動かします。VM を増やさずに、多数のデバイスからなるフリート（デバイスの集まり）を試すためのものです。standalone モードだけで動き、flightctl モードでは `30-margo.sh` がコンテナを削除します。

模擬デバイスは、それぞれ自分の出荷時証明書（Initial Device Identifier。メーカーが工場で入れる証明書）でゼロタッチ登録します。そのあとは、本物の Margo 管理クライアントと同じように証明書発行サービスとワークロード管理 API（相互 TLS）を使います。ただしコンテナやアプリは動かさず、インストールを模擬するだけです（[フリートを管理する](../using/managing-fleets.md#デバイスシミュレーター)）。

イメージは Gateway と同じ `localhost/margo/gateway:1.0.0` で、`--entrypoint /usr/local/bin/margo-device-sim` で起動します。接続先は、証明書発行サービスが `https://margo-gateway:9443`、ワークロード管理 API が `https://margo-gateway:8443` です。ポートは公開しません。制御 API はコンテナの `:8099` にあり、Gateway が `margo-net` の中から `http://margo-device-sim:8099` として使います。

模擬デバイスの記憶は、ホストの `.state/margo/sim` を `/state` にマウントして保ちます。ここには模擬メーカーの CA と、模擬デバイスごとの出荷時証明書・身元証明書・状態が入ります。コンテナを再起動すると、ここに残っている模擬デバイスを起動し直します。環境変数は `POLL_SECONDS=10` です（[設定リファレンス](configuration.md#デバイスシミュレーターの環境変数)）。

模擬メーカーの名前は「Kestrel Edge Systems (simulated)」、模擬デバイスの型番は `KE-100 Edge Node` です。

## flightctl コントロールプレーン（flightctl モードのみ）

flightctl モードでは、Gateway の南側に flightctl のコントロールプレーンが加わります。`deploy/20-flightctl.sh` が upstream のイメージを改変せずに起動します。タグは `FCTL_TAG=1.5.0-main-120-g21e74d5bb`、レジストリは `quay.io/flightctl` です。設定と秘密情報は `.state/flightctl/` に置きます。

中心は `margo-flightctl-api`（`quay.io/flightctl/flightctl-api-el9:<FCTL_TAG>`）です。ホストの `3443` でユーザー API を、`7443` でエージェント用の相互 TLS を提供します。Gateway は JWT を付けて `3443` の REST を呼び、デバイスの flightctl エージェントは `7443` に相互 TLS でつなぎます。

API の裏では、3 つのバックグラウンド処理が動きます。

- `margo-flightctl-worker`（`quay.io/flightctl/flightctl-worker-el9:<FCTL_TAG>`）。Margo レジストリの CA を信頼するよう、CA バンドルを差し替えています。
- `margo-flightctl-delta-worker`（`quay.io/flightctl/flightctl-delta-worker-el9:<FCTL_TAG>`）。flightctl 1.5 では、スタンドアロンデバイスのレンダリングに必要です。
- `margo-flightctl-periodic`（`quay.io/flightctl/flightctl-periodic-el9:<FCTL_TAG>`）。

API とこれらの処理は、2 つの保存先を共有します。PostgreSQL の `margo-flightctl-db`（`quay.io/sclorg/postgresql-16-c9s:20250214`、ボリューム `margo-flightctl-db`）と、パスワード付きの valkey `margo-flightctl-kv`（`quay.io/sclorg/valkey-8-c10s:20260121`）です。さらに、起動時に一度だけ db-setup（`quay.io/flightctl/flightctl-db-setup-el9:<FCTL_TAG>`）が動き、DB ユーザーの作成とマイグレーションを済ませて終了します。

認証のしくみは単純です。flightctl API は Gateway の OIDC 発行者（`http://margo-gateway:8090/oidc`）を信頼し、トークンを持つ利用者にはすべて `flightctl-admin` ロールを与えます。

## エッジ VM

エッジ VM は、工場や現場に置かれるエッジデバイスの代わりです。`deploy/50-edge-vms.sh` が libvirt（KVM）で作ります。VM 名には `margo-` が付き、SSH ユーザーは `margo` です。

次の表は、4 台の VM の仕様です。IP アドレスは `deploy/10-networks.sh` が DHCP の固定割り当てで決めるので、MAC と IP の組は毎回同じです。

| VM | OS | メモリ / vCPU | MAC | IP | 役割 | Kubernetes |
|---|---|---|---|---|---|---|
| `margo-edge-01` | Fedora 44 Cloud | 3072 MB / 2 | `52:54:00:15:00:11` | `192.168.150.11` | device | なし |
| `margo-edge-02` | CentOS Stream 9 | 8192 MB / 4 | `52:54:00:15:00:12` | `192.168.150.12` | device | MicroShift |
| `margo-gw-01` | Fedora 44 Cloud | 3072 MB / 2 | `52:54:00:15:00:21` | `192.168.150.21` | gateway（see-thru） | なし |
| `margo-edge-03` | Fedora 44 Cloud | 2048 MB / 2 | `52:54:00:15:00:13` | `192.168.150.13` | device（ゼロタッチ登録） | なし |

`edge-03` だけは扱いが違います。`deploy/up.sh` では作らず、`deploy/70-ztp-device.sh` を実行したときだけ作ります（`MARGO_ZTP_VMS`）。

### すべての VM に共通する準備

どの VM も、ディスクは `/var/lib/libvirt/images/margo/` に 30 GB の qcow2 として作ります。パッケージは `podman`、`podman-compose`、`jq` を入れ、`podman.socket` を有効にします。

さらに、インフラ CA を `/etc/pki/ca-trust/source/anchors/margo-infra-ca.crt` に置いて、システムで信頼させます。これでデバイスは、レジストリや Gateway の TLS サーバー証明書を正しく検証できます。

### VM ごとの準備

`edge-02` は、Kubernetes のデバイスを再現するための VM です。MicroShift（`microshift-io` の upstream RPM、`MICROSHIFT_TAG` で固定）、`lvm2`、`cri-tools`、`kubectl` v1.33.4、`helm` v3.16.4 を入れます。firewalld の `public` ゾーンで `30000-32767/tcp` と `8000-9999/tcp` を開けます。また、kindnet の Pod サブネットを `10.42.0.0/16` に直すオーバーレイを `/etc/microshift/manifests.d/010-margo-kindnet-pod-subnet/` に置きます。

`edge-03` は、工場から届いたばかりのデバイスを再現します。cloud-init で初回起動スクリプト（`/usr/local/sbin/margo-firstboot.sh`、中身は `.state/vms/edge-03-firstboot.sh`）を置き、準備の最後にこれが動きます。スクリプトはメーカーの出荷時証明書（`/etc/margo/idevid/`）と、全台共通のソフトウェアイメージ（Margo 管理クライアントと OTEL コレクター）を入れます。あとはクライアントが自分でゼロタッチ登録します（[ゼロタッチ登録でデバイスを加える](../using/zero-touch-onboarding.md)）。

`gw-01` は、standalone モードでは Margo の see-thru gateway として働き、仮想の子デバイス（既定は `sensor-a`、`sensor-b`）を持ちます。子デバイスへのワークロードは、`gw-01` 上のコンテナとして動きます。flightctl モードでは see-thru gateway を使えず、役割 `device` の 1 台として扱います。子デバイスには Margo 管理クライアントが必要だからです。see-thru gateway の考え方は、仕様の [See-thru gateways](https://docs.margo.org/specification/margo-management-interface/profiles/#see-thru-gateways) を参照してください。

## コンテナデバイス

コンテナデバイスは、ゼロタッチ登録で加えるデバイスです。既定のデバイスが仮想マシンなのに対して、こちらは bootc の OS イメージを podman のコンテナとして起動します。`deploy/up.sh` では作らず、UI か `deploy/container-devices.sh add` で加えたときだけできます（[コンテナデバイスで試す](../using/zero-touch-onboarding.md#コンテナデバイスで試す)）。

イメージ `localhost/margo/device:1.0.0` は、`images/device/Containerfile` から作ります。ベースは `quay.io/fedora/fedora-bootc:44` で、podman-compose と flightctl エージェントを加えています。コンテナの中では、ネットワークの管理（NetworkManager）や OS の自動更新など、起動ディスクを前提にしたサービスを止めています。デバイス固有の情報はイメージに入れず、工場の役が `/usr/lib/margo-factory` に置いたものを、初回起動のサービス `margo-factory.service` が当てます。

コンテナは `margo-ztp-NN` という名前で、特権モードと `--systemd=always` で起動します。ネットワークは `margo-edge-direct` で、アドレスは `192.168.150.31`〜`40` です。デバイスの中の podman が使うストレージは、ボリューム `margo-ztp-NN-storage` に置きます。メモリは 1 台あたり 2 GB までに制限します。

デバイスの中で動くものは、仮想マシンのデバイスと同じです。standalone モードでは Margo 管理クライアントと OTEL コレクターが、flightctl モードでは flightctl エージェントが動きます。Kubernetes はないので、アプリのインストール方法は Compose だけです。

## デバイス上のサービス

デバイスの中で動くものは、モードによって大きく違います。次の図は、2 つのモードでワークロードを入れる主体とテレメトリの流れを並べたものです。

```mermaid
flowchart TB
  subgraph sa["standalone モードのデバイス"]
    q1["margo-wfm-client<br/>（Quadlet）"] -->|"podman-compose・helm"| wl1["ワークロード"]
    q2["margo-otel-collector<br/>（Quadlet）"]
    wl1 -->|"OTLP"| q2
  end
  subgraph fc["flightctl モードのデバイス"]
    ag["flightctl-agent"] -->|"compose・Helm アプリ"| wl2["ワークロード"]
    ag --> oc2["margo-otel-collector<br/>（compose アプリ）"]
    wl2 -->|"OTLP"| oc2
  end
```

standalone では Margo 管理クライアントがワークロードを入れ、flightctl ではエージェントがその役を担います。どちらでも、ワークロードはデバイス上の OTEL コレクターに OTLP でテレメトリを送ります。

### Margo 管理クライアント（standalone モードのみ）

管理クライアントは、Gateway から指示書を受け取り、ワークロードを入れるデバイス側の担い手です。Quadlet `/etc/containers/systemd/margo-wfm-client.container` として起動し、サービス名は `margo-wfm-client.service` です。

イメージは `192.168.150.1:5050/margo/platform/margo-wfm-client:1.0.0` で、`Pull=newer` を指定します。ホストネットワークを使い、privileged で動きます。ワークロードの導入はクライアント自身がします。Compose は `podman-compose` で、Helm は `helm` で入れます。デバイスの要件は仕様の [Workload Target Requirements](https://github.com/margo/deployment-specification-compose/blob/pre-draft/specification/margo-workload-targets/workload-target-requirements.md) にあります。

クライアントのイメージ（`images/client/Containerfile`）は Fedora minimal 44 をもとにしています。`podman-remote`、`podman-compose`、`kubectl` v1.31.4、`helm` v3.16.4 を含みます。

flightctl モードでは、デバイスに Margo 管理クライアントを入れません。Gateway の flightctl アダプターが、flightctl の状態から Profile と Deployment Status を作ります（[flightctl アダプターの設計提案](../../developer/enhancements/mep-002-flightctl-adapter.md)）。

### OTEL コレクター

デバイス上の OTEL コレクターは、ワークロードのテレメトリを受け取る窓口です。どちらのモードでも、イメージは `192.168.150.1:5050/margo/platform/otel-collector:0.115.1` です。ホストネットワークで `4317`（gRPC）と `4318`（HTTP）を受け付けます。

違いは起動のしかたと設定ファイルの場所です。standalone では Quadlet `/etc/containers/systemd/margo-otel-collector.container` として起動し、設定は `/var/lib/margo/otel/otel-collector.yaml` です。flightctl では compose アプリ `margo-otel-collector` として起動し、同じイメージを digest で固定します。設定は `/etc/margo/otel-collector.yaml` です。

### Kubernetes 用コレクター（edge-02 のみ）

Kubernetes のデバイスでは、コレクターも Kubernetes の流儀で動かします。Helm チャート `margo-otel-k8s`（`platform/charts/margo-otel-k8s`、バージョン `0.1.1`）を、名前空間 `margo-observability` に入れます。standalone ではクライアントが `helm upgrade --install` し、flightctl では flightctl の Helm アプリとして入ります。

ワークロード側に接続先を書かせないための工夫もあります。`MutatingAdmissionPolicy` が、`margo-` で始まる名前空間の Pod に OTLP の接続先を注入します。

### flightctl エージェント（flightctl モードのみ）

flightctl モードで、デバイスに Margo のワークロードを入れるのはこのエージェントだけです。COPR `@redhat-et/flightctl-dev` から `flightctl-agent-1.5.0~main~120~g21e74d5bb` を入れます。登録設定 `/etc/flightctl/config.yaml` は、Gateway の `GET /wfm/v1/provisioning/agent-config` から取得します。

Gateway はエージェントが報告する値から Margo の Profile を作ります。ただし、そのままでは Profile に必要な値が足りません。そこで `deploy/50-edge-vms.sh` が、デバイス所有者の設定として次の 3 つのファイルを置きます（flightctl のソースは変えません）。

- `/etc/flightctl/conf.d/50-margo-system-info.yaml` は、エージェントが報告するシステム情報の一覧です（`cpuCores`、`cpuProcessors`、`cpuModel`、`memoryTotalKb`、`biosVendor`、`productName`、`productSerial`、`netIpDefault` など）。
- `/usr/lib/flightctl/custom-info.d/margoStorageAvailableGiB` は、`/var` の空き容量（GiB）を報告するスクリプトです。
- `/usr/lib/flightctl/custom-info.d/margoMemoryAvailableGiB` は、使えるメモリ（GiB、`/proc/meminfo` の `MemAvailable`）を報告するスクリプトです。

これらはデバイスの準備のときに置き、登録済みの VM にもあとから追加します。`deploy/uninstall.sh` で削除します。

## サンプルワークロード

最後に、デモで配るアプリの中身を紹介します。

`margo-demo-app` は、受け取った Margo のパラメーターを表示する Web アプリです。イメージは `localhost/margo/demo-app:1.0.0` で、UBI 9 micro をもとに、ポート `8080`、UID 1001 で動きます。`/healthz` を持ち、OTLP でメトリクスを送ります。

Redis は Line Monitor のキャッシュです。イメージは `docker.io/library/redis:7-alpine` で、レジストリには `margo/images/redis:7` として置いて配ります。
