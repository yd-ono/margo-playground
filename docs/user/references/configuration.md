**日本語** | [English](configuration.en.md)

# 設定リファレンス

この文書は、デモの設定がどこにあり、どうすれば変えられるかをまとめたリファレンスです。Gateway の環境変数、デプロイスクリプトの固定値、デバイス側の設定ファイル `client.yaml`、Gateway が保存する設定（`ClientSettings`、`GlobalSettings`）を扱います。後半では、Gateway とデバイスが置くファイルとパスも一覧にします。

設定は、変える頻度によって置き場所が分かれています。Gateway の起動時に決まる設定は、環境変数だけで与えます（`deploy/30-margo.sh` が指定します）。運用中に変える設定は、管理サーバー（Workload Fleet Manager）全体の `GlobalSettings` とデバイスごとの `ClientSettings` です。この 2 つは `state.json` に保存し、UI や北向き REST で変えます。

デバイス側の設定はモードで違います。standalone モードでは、Gateway が `client.yaml` をブートストラップスクリプトで配り、`ClientSettings` をベンダー拡張で届けます。flightctl モードのデバイスには管理クライアント（Workload Fleet Manager Client）がないので、`client.yaml` も `ClientSettings` もありません。

## 設定の流れ

次の図は、それぞれの設定がどこで決まり、どこへ届くかを描いたものです。

```mermaid
flowchart LR
  env["deploy/env.sh<br/>（固定値）"] --> sh["deploy/30-margo.sh"]
  sh -->|"環境変数"| gw["margo-gateway"]
  ui["UI・北向き REST"] -->|"PUT /wfm/v1/settings"| gs[("GlobalSettings<br/>state.json")]
  ui -->|"PUT /wfm/v1/clients/{id}/settings"| cs[("ClientSettings<br/>state.json")]
  gw --- gs
  gw --- cs
  gw -->|"ブートストラップスクリプト<br/>（standalone）"| cy["デバイスの<br/>/etc/margo/client.yaml"]
  cs -->|"client-config 拡張<br/>（standalone）"| cl["管理クライアント"]
  cy --> cl
```

図の左側は、構築のときに決まる設定です。[デプロイスクリプトの固定値](#デプロイスクリプトの固定値deployenvsh)は `deploy/env.sh` を編集して変えます。[Gateway の環境変数](#gateway-の環境変数)は `deploy/30-margo.sh` で Gateway を起動し直すと反映されます。[デバイスシミュレーターの環境変数](#デバイスシミュレーターの環境変数)は `deploy/30-margo.sh --only sim` で反映されます。

図の右側は、運用中に変える設定です。[GlobalSettings](#globalsettings) は UI か `PUT /wfm/v1/settings` で、[ClientSettings](#clientsettings) は UI か `PUT /wfm/v1/clients/{id}/settings` で変えます。デバイスの `/etc/margo/` に置く [client.yaml](#clientyamlデバイス側) は、利用者が書くものではなく、Gateway が生成して配ります。

## Gateway の環境変数

`margo-gateway serve` は、環境変数だけで設定します（`src/internal/gateway/server.go` の `ConfigFromEnv`）。空の値は未設定として扱い、既定値を使います。次の表は、Gateway が読む環境変数の一覧です。

| 変数 | 既定値 | 意味 |
|---|---|---|
| `DATA_DIR` | `/data` | 状態ファイル、証明書の基盤のファイル、blob の置き場所 |
| `TRUST_DOMAIN` | `margo.demo` | SPIFFE トラストドメイン |
| `WFM_ID` | `flightctl-wfm` | 管理サーバーの ID（SPIFFE ID `spiffe://<TD>/margo/wfm/<WFM_ID>` の一部） |
| `EXTERNAL_HOST` | `192.168.150.1` | デバイスから見たホストのアドレス |
| `WFM_HOST` | `EXTERNAL_HOST` の値 | デバイスから見たワークロード管理 API（Workload Management API）のアドレス |
| `WFM_PORT` | `443` | 公開しているワークロード管理 API のポート |
| `MIS_PORT` | `9443` | 公開している証明書発行サービス（Margo Identity Service）のポート |
| `REGISTRY_HOST` | `<EXTERNAL_HOST>:5050` | デバイスから見たレジストリ |
| `REGISTRY_API` | `margo-registry:5000` | Gateway 自身が使うレジストリの接続先 |
| `SOUTHBOUND` | `none` | `none`（standalone）または `flightctl` |
| `SSH_KEY` | `/ssh/id_ed25519` | standalone の端末機能で使う SSH 秘密鍵 |
| `SSH_USER` | `margo` | 同じく SSH ユーザー |
| `FLIGHTCTL_API` | `https://margo-flightctl-api:3443` | flightctl API（flightctl モード） |
| `FLIGHTCTL_CA` | `/flightctl/ca.crt` | flightctl API の CA（flightctl モード） |
| `FLIGHTCTL_AGENT` | `https://<EXTERNAL_HOST>:7443` | デバイスから見た flightctl エージェント用エンドポイント |
| `OIDC_ISSUER` | `http://margo-gateway:8090/oidc` | Gateway が名乗る OIDC 発行者 |
| `CLIENT_IMAGE` | `<REGISTRY_HOST>/margo/platform/margo-wfm-client:1.0.0` | デバイスで動かす管理クライアントのイメージ |
| `OTEL_IMAGE` | `<REGISTRY_HOST>/margo/platform/otel-collector:0.115.1` | デバイスで動かす OTEL コレクターのイメージ |
| `OTEL_K8S_CHART` | `<REGISTRY_HOST>/margo/platform/charts/margo-otel-k8s:0.1.1` | Kubernetes デバイス用コレクターのチャート |
| `CENTRAL_OTLP` | `http://<EXTERNAL_HOST>:4318` | 送信を許可したデバイスの送信先 |
| `PROMETHEUS_URL` | `http://margo-prometheus:9090` | `GET /wfm/v1/metrics` の中継先 |
| `UI_URL` | `http://<EXTERNAL_HOST>:8800` | UI の URL |
| `SIMULATOR_URL` | `http://margo-device-sim:8099` | デバイスシミュレーターの制御 API（`simulator.go` が直接読みます） |

`deploy/30-margo.sh` は `EXTERNAL_HOST=192.168.150.1`、`WFM_HOST=192.168.150.2`、`REGISTRY_HOST=192.168.150.1:5050` などを明示して起動します。

## デバイスシミュレーターの環境変数

`margo-device-sim`（`src/cmd/margo-device-sim/main.go`）も、環境変数で設定します。standalone モードで `deploy/30-margo.sh` が起動します。次の表は、その一覧です。

| 変数 | 既定値 | 意味 |
|---|---|---|
| `POLL_SECONDS` | `20`（`30-margo.sh` は `10` を渡します） | 模擬デバイスが State Manifest を確認する間隔（秒）。毎回 0〜4 秒の揺らぎを足します |
| `MIS_URL` | `https://margo-gateway:9443` | ゼロタッチ登録とトラストバンドルの取得先 |
| `WFM_URL` | `https://margo-gateway:8443` | ワークロード管理 API（コンテナ網の中のリスナー） |
| `INITIAL_TRUST` | `/pki/margo-infra-ca.crt` | 証明書発行サービスを確かめる初期トラストアンカー（`30-margo.sh` がインフラ CA をマウント） |
| `STATE_DIR` | `/state` | 模擬メーカーの CA（`manufacturer/`）と模擬デバイスごとの出荷時証明書（Initial Device Identifier）・身元証明書（SPIFFE Verifiable Identity Document）・状態（`devices/<シリアル番号>/`）。ホストでは `.state/margo/sim` |
| `MANUFACTURER` | `Kestrel Edge Systems (simulated)` | 模擬メーカーの名前 |

制御 API はコンテナの `:8099` で、`margo-net` の中からだけ届きます。`GET /ca`、`GET /devices`、`POST /devices`、`DELETE /devices` を持ち、Gateway の `/wfm/v1/simulator` が使います。

## デプロイスクリプトの固定値（deploy/env.sh）

すべての `deploy/*.sh` が読み込む固定値です。ネットワークやポートを変えたいときは、このファイルを編集します。次の表は、その一覧です。

| 変数 | 値 | 意味 |
|---|---|---|
| `STATE_DIR` | `<リポジトリ>/.state` | 生成した証明書・設定・秘密情報 |
| `MARGO_TRUST_DOMAIN` | `margo.demo` | トラストドメイン |
| `MARGO_WFM_ID` | `flightctl-wfm` | 管理サーバーの ID |
| `PODMAN_NET` / `PODMAN_SUBNET` | `margo-net` / `10.89.150.0/24` | コンテナのネットワーク |
| `EDGE_NET` / `EDGE_BRIDGE` | `margo-edge` / `virbr-margo` | VM のネットワーク |
| `EDGE_HOST_IP` | `192.168.150.1` | VM から見たホスト |
| `WFM_IP` | `192.168.150.2` | ワークロード管理 API 専用アドレス |
| `PORT_FCTL_API` | `3443` | flightctl ユーザー API |
| `PORT_FCTL_AGENT` | `7443` | flightctl エージェント用（相互 TLS） |
| `PORT_MARGO_WFM` | `443` | Margo のワークロード管理 API |
| `PORT_MARGO_MIS` | `9443` | 証明書発行サービス |
| `PORT_REGISTRY` | `5050` | OCI レジストリ |
| `PORT_UI` | `8800` | UI |
| `PORT_GW_ADMIN` | `8480` | 北向き REST（`127.0.0.1` のみ） |
| `PORT_OTEL` | `4318` | 中央 OTLP/HTTP |
| `PORT_PROM` | `9095` | Prometheus（`127.0.0.1` のみ） |
| `FCTL_TAG` / `FCTL_REG` | `1.5.0-main-120-g21e74d5bb` / `quay.io/flightctl` | flightctl のイメージ |
| `MARGO_VMS` | 3 台の定義 | VM の名前、OS、メモリ、vCPU、MAC、役割、Kubernetes の有無、IP の末尾 |
| `MARGO_ZTP_VMS` | `edge-03 fedora-44 2048 2 52:54:00:15:00:13 device false 13` | ゼロタッチ登録の VM（形式は `MARGO_VMS` と同じ）。`deploy/70-ztp-device.sh` で名前を指定したときだけ作ります。IP（`.13`）は `10-networks.sh` が DHCP で固定します |

## client.yaml（デバイス側）

デバイス上の管理クライアントが最初に読む設定ファイルです。既定のパスは `/etc/margo/client.yaml` で、形は `src/internal/client/client.go` の `Config` で決まっています。

standalone モードでは、Gateway がこのファイルを生成し、ブートストラップスクリプトで配ります。利用者が手で書く必要はありません。flightctl モードのデバイスには管理クライアントがないので、このファイルはありません。

次の表は、キーと、Gateway が生成する値の一覧です。

| キー | 生成される値 | 意味 |
|---|---|---|
| `clientId` | `edge-01` など（ゼロタッチ登録の共通イメージでは空） | 管理クライアントの ID。空なら、受け取った身元証明書の SPIFFE ID から決めます |
| `workloadTargetId` | `clientId` と同じ | 自デバイスの workloadTargetId。空なら `clientId` と同じにします |
| `role` | `device` / `gateway` | `gateway` なら see-thru gateway として子デバイスを扱います。拡張エンドポイントの `role` で上書きされます |
| `wfmUrl` | `https://192.168.150.2:443` | ワークロード管理 API |
| `discoveryUrl` | `https://192.168.150.1:9443/.well-known/margo` | ディスカバリ文書 |
| `trustDomain` | `margo.demo` | ディスカバリ文書の `trustDomain` と一致しなければ拒否します |
| `svidCert` / `svidKey` | 下の「ファイルとパス」を参照 | 自分の身元証明書と秘密鍵 |
| `initialTrust` | `/etc/margo/initial-trust.pem` | 証明書発行サービスとレジストリを検証する初期信頼アンカー（インフラ CA） |
| `stateDir` | `/var/lib/margo` | クライアントの状態ディレクトリ |
| `registryHost` | `192.168.150.1:5050` | レジストリ |
| `settings` | `ClientSettings` | ポーリングなどの設定（下記）。standalone では拡張エンドポイントの値で上書きされます |
| `flightctlManaged` | `false` | `false` ならクライアント自身がワークロードを入れます。`true` は、以前の flightctl モード（flightctl がクライアントを配っていた構成）の名残です |
| `otlpEndpoint` | `http://127.0.0.1:4318` | クライアント自身のメトリクスの送信先 |
| `acquisitionMode` | `enrolled` | 身元証明書の取得方法 |
| `enrollmentUrl` | `https://192.168.150.1:9443/enroll/v1/svid` | enrolled モードで証明書の発行申請（Certificate Signing Request）を送る先 |
| `enrollmentToken` | `/etc/margo/enrollment-token` | 一回限りの登録トークンのファイル（ゼロタッチ登録の共通イメージでは空） |
| `idevidCert` / `idevidKey` | `/etc/margo/idevid/device.crt` / `device.key`（ゼロタッチ登録の共通イメージだけ） | メーカーが工場で入れた出荷時証明書。登録トークンがないとき、初回の登録でこれを TLS のクライアント証明書として提示します。身元証明書を持つまでは、証明書発行サービスへの接続にも使います |
| `csrPath` | `/var/lib/margo/identity/svid.csr` | 証明書の発行申請の書き出し先（手動の受け渡し用） |
| `importChain` | `/var/lib/margo/import/svid-chain.pem` | 運用者が署名したチェーンの取り込み元 |
| `trustBundle` | `/etc/margo/trust-bundle.json` | 静的に渡すトラストバンドル（取得できるまでの初期値） |
| `trustBundleUri` | （生成しません） | ディスカバリを使わずにバンドルを取りに行く場合の URL |
| `renewAfter` | 運用者が更新を要求した時刻 | これより前に発行された身元証明書を更新します |
| `bundleMaxRefreshSeconds` | `3600` | バンドル再取得間隔の上限（0 以下なら 1 時間） |
| `bundleStaleThresholdSeconds` | リフレッシュヒントの 3 倍（既定 900） | この時間を超えて更新できないとセキュリティログと `trust_bundle_stale` メトリクスで知らせます |

`settings.pollingIntervalSeconds` が 0 以下のときは、15 秒を使います。

## ClientSettings

デバイスごとに、エンドユーザーが決める設定です（`src/internal/gateway/store.go`）。いつ管理サーバーに問い合わせるか、いつ止まるか、どんな子デバイスを持つか、といったデバイスの事情を表します。

`PUT /wfm/v1/clients/{id}/settings` で変え、standalone モードではベンダー拡張（[client-config](wm-api.md#get-apiv1x-margo-demo-extensionsclient-config)）でデバイスに届きます。flightctl モードのデバイスでは変えられません（`409`）。flightctl エージェントは自分の更新方針に従い、see-thru gateway の子デバイスも使えないためです。

次の表は、フィールドの一覧です。

| フィールド | 型 | 既定値 | 意味 |
|---|---|---|---|
| `pollingIntervalSeconds` | 整数 | `15` | ポーリングの間隔（秒）。最小 5 |
| `pollingWindows` | `[{start, end}]` | 空（いつでも） | State Manifest を取りに行く時間帯（`HH:MM`、日をまたぐ指定も可） |
| `downtime` | `[{start, end, reason}]` | 空 | 前もってわかっている停止期間（RFC 3339）。この間は管理サーバーと通信せず、通信エラーも無視します |
| `declaredPeripherals` | オブジェクトの配列 | 空 | プロファイルで申告する周辺機器 |
| `declaredInterfaces` | 文字列の配列 | 空 | プロファイルで申告するインタフェース |
| `children` | `ChildTarget` の配列 | 役割 `gateway` なら `sensor-a`、`sensor-b` | see-thru gateway の子デバイス |
| `gatewayHostsWorkloads` | 真偽値 | `false` | see-thru gateway 自身もワークロードを受け入れるか |

`pollingIntervalSeconds`、`pollingWindows`、`downtime` は、仕様の [Extended Workload Fleet Manager Client Downtime](https://docs.margo.org/specification/margo-management-interface/api-requirements-and-security/#extended-wfm-client-downtime) にあたる設定です。工場の夜間停止のように、デバイスがしばらく管理サーバーと話せない事情を前もって伝えるためのものです。子デバイスの考え方は、仕様の [See-thru gateways](https://docs.margo.org/specification/margo-management-interface/profiles/#see-thru-gateways) を参照してください。

`ChildTarget` のフィールドは `id`、`vendor`、`model`、`serial`、`cores`、`memoryGiB`、`storageGiB`、`peripherals`、`reachable` です。既定の子デバイスは 2 台あります。`sensor-a` は型番 NS-IO-200 で、2 コア、メモリ 2 GiB、ストレージ 16 GiB、周辺機器としてカメラを持ちます。`sensor-b` は型番 NS-IO-100 で、1 コア、メモリ 1 GiB、ストレージ 8 GiB、周辺機器はありません。

`reachable: false` の子デバイスへのデプロイは、エラーコード `102` になります（[デプロイ状態](deployment-statuses.md#予約済みのエラーコード101102103)）。

## GlobalSettings

管理サーバー全体の設定です。`GET` / `PUT /wfm/v1/settings` で扱います。一部のフィールドは、`PUT /wfm/v1/identity/settings` とローテーションの操作でも変わります。次の表は、フィールドの一覧です。

| フィールド | 既定値 | 意味 |
|---|---|---|
| `autoApproveEnrollment` | `false` | flightctl モードで、ラベル `margo.org/provisioned-name` を持つ登録要求を 10 秒ごとに自動承認 |
| `maintenanceMode` | `false` | 有効ならワークロード管理 API が `503`（`Retry-After: 30`）を返します |
| `rateLimitPerMinute` | 新規作成時 `120` | クライアントごとの 1 分あたりの上限。`0` で無制限。デモのリセットで `0` になります |
| `misSequence` | `1` | トラストバンドルの `spiffe_sequence` |
| `bundleRefreshHint` | `300` | トラストバンドルの `spiffe_refresh_hint`（秒） |
| `defaultAcquisition` | `enrolled` | クライアントの既定の取得モード |
| `svidLifetimeHours` | `24` | クライアントの身元証明書の有効期間（時間） |
| `rotation` | `phase: idle` | トラストアンカーのローテーション状態（段階、開始・切替時刻、履歴） |

## Gateway のデータ（/data）

Gateway は、状態をすべてコンテナの `/data` に保存します。ホストでは `.state/margo/data` にあたります。

中心になるのは `state.json`（モード `0600`）です。パッケージ、クライアント、デプロイ先、デプロイ、全体設定、フリートのポリシーが入っています。ゼロタッチ登録の情報（信頼するメーカー、受け入れ予約、受け入れ待ち）もここです。

ほかに、内容アドレスの blob（デプロイバンドル、パッケージのリソースなど）を置く `blobs/` と、CA と証明書を置く `pki/` があります。`pki/` の中身は[証明書アーキテクチャ](certificate-architecture.md)を参照してください。

## デバイス上のファイルとパス

デバイスに置かれるファイルは、モードで大きく違います。standalone モードでは Margo 管理クライアントのための一式を置き、flightctl モードでは flightctl エージェントのための設定だけを置きます。

### standalone モード（ブートストラップスクリプトが作成）

ブートストラップスクリプトは、管理クライアントと OTEL コレクターを動かすためのファイルを置きます。次の表は、その一覧です。

| パス | モード | 内容 |
|---|---|---|
| `/etc/margo/client.yaml` | `0644` | クライアント設定 |
| `/etc/margo/initial-trust.pem` | `0644` | インフラ CA |
| `/etc/margo/trust-bundle.json` | `0644` | 発行時点のトラストバンドル |
| `/etc/margo/enrollment-token` | `0600` | 一回限りの登録トークン（ゼロタッチ登録の共通イメージでは置きません） |
| `/etc/margo/idevid/device.crt`、`device.key` | `0644` / `0600`（ディレクトリ `0700`） | ゼロタッチ登録の出荷時証明書。共通イメージのスクリプトではなく、メーカー（`deploy/70-ztp-device.sh` の初回起動スクリプト）が置きます |
| `/var/lib/margo/otel/otel-collector.yaml` | | OTEL コレクター設定（なければ作成。以後はクライアントが拡張エンドポイントの値で更新） |
| `/etc/containers/containers.conf.d/50-margo-otel.conf` | `0644` | すべてのコンテナに OTLP の接続先を注入 |
| `/etc/containers/systemd/margo-wfm-client.container` | `0644` | クライアントの Quadlet |
| `/etc/containers/systemd/margo-otel-collector.container` | `0644` | コレクターの Quadlet |

`50-margo-otel.conf` は、デバイス上のすべてのコンテナに次の環境変数を注入します。アプリ側で送信先を設定しなくても、テレメトリがデバイスのコレクターに届くようにするためです。

```toml
[containers]
env = [
  "HTTP_OTEL_EXPORTER_OTLP_ENDPOINT=http://host.containers.internal:4318",
  "GRPC_OTEL_EXPORTER_OTLP_ENDPOINT=http://host.containers.internal:4317",
  "OTEL_EXPORTER_OTLP_PROTOCOL=http/protobuf",
]
```

`margo-wfm-client.container` の要点は次のとおりです。

- `Image=<CLIENT_IMAGE>`、`Pull=newer`、`Network=host`、`SecurityLabelDisable=true`、`PodmanArgs=--privileged`
- マウント: `/etc/margo`（読み取り専用）、`/var/lib/margo`、`/run/podman/podman.sock`、`/etc/os-release` → `/run/host/os-release`
- Kubernetes デバイスでは `/var/lib/microshift/resources/kubeadmin` をマウントし、`KUBECONFIG=/var/lib/microshift/resources/kubeadmin/kubeconfig` を設定
- `Label=io.containers.autoupdate=registry`、`Restart=always`、`RestartSec=5`

`margo-otel-collector.container` の要点は次のとおりです。

- `Image=<OTEL_IMAGE>`、`Network=host`、`User=0`、`PodmanArgs=--privileged`
- `Exec=--config=/var/lib/margo/otel/otel-collector.yaml`
- マウント: `/var/lib/margo/otel`（読み取り専用）、`/run/podman/podman.sock`、`/` → `/hostfs`（読み取り専用）

スクリプトは最後に `podman.socket` と `podman-restart.service` を有効にし、2 つのサービスを再起動します。

### flightctl モード

flightctl モードのデバイスには Margo 管理クライアントがありません。そのため、`client.yaml`、身元証明書、登録トークン、トラストバンドルは置きません。flightctl が配るのは、デバイス所有者のプラットフォーム部品（OTEL コレクター）とワークロードだけです。

`deploy/50-edge-vms.sh` が置くファイルは 4 つです。1 つ目は、flightctl エージェントの登録設定 `/etc/flightctl/config.yaml`（`0600`）です。残りの 3 つは、デバイス所有者の設定です。

- `/etc/flightctl/conf.d/50-margo-system-info.yaml`: エージェントが報告するシステム情報の一覧です。`hostname`、`kernel`、`distroName`、`productName`、`productSerial`、`biosVendor`、`netIpDefault`、`cpuCores`、`cpuProcessors`、`cpuModel`、`memoryTotalKb` などを含みます。
- `/usr/lib/flightctl/custom-info.d/margoStorageAvailableGiB`: `/var` の空き容量（GiB）を出すスクリプトです。Profile の `margo.org/resource/storage` になります。
- `/usr/lib/flightctl/custom-info.d/margoMemoryAvailableGiB`: 使えるメモリ（GiB）を出すスクリプトです。Profile の `margo.org/resource/memory` になります。

これらの設定があるおかげで、Gateway は flightctl の情報だけからデバイスの特性（Profile）を組み立てられます。

flightctl 自身が置くファイルは 3 つです。OTEL コレクター設定 `/etc/margo/otel-collector.yaml`、standalone と同じ `/etc/containers/containers.conf.d/50-margo-otel.conf`、そして `/var/lib/margo/components/<アプリ名>/` です。最後のディレクトリには、Compose アーカイブのうち `compose.yaml` 以外のファイルが入ります。

flightctl のアプリケーションとして、OTEL コレクターの compose アプリ `margo-otel-collector` も配ります。Kubernetes デバイスには、Helm アプリ `margo-otel-k8s` も配ります。`deploy/uninstall.sh` は、上の `/etc/flightctl/conf.d/50-margo-system-info.yaml` と `custom-info.d/margo*` も削除します。

### クライアントの状態ディレクトリ（/var/lib/margo、standalone モード）

standalone モードの管理クライアントは、動きながら得た情報を `/var/lib/margo` に保存します。再起動しても、前回の続きから動けるようにするためです。次の表は、その中身です。

| パス | 内容 |
|---|---|
| `client-state.json` | 採用した `manifestVersion`、ETag、デプロイの記録、拡張の最新値など（`0600`） |
| `trust-bundle.json` | 最後に取得したトラストバンドル |
| `identity/svid.key` | デバイスで生成した秘密鍵（ECDSA P-256、`0600`、ディレクトリ `0700`）。enrolled モード |
| `identity/svid.crt` | 取得した身元証明書のチェーン |
| `identity/svid.csr` | 最後に作った証明書の発行申請 |
| `identity/svid.key.next` | 更新中の新しい鍵（チェーンを受け取ると `svid.key` に置き換え） |
| `workloads/<deploymentId>/<コンポーネント>/` | standalone で入れた Compose ファイルと `.env`、Helm の `values.json` |
| `children/<子>/<deploymentId>/<コンポーネント>/` | see-thru gateway が子デバイス向けに入れた Compose ファイル |
| `otel/k8s-values.json` | Kubernetes 用コレクターチャートの値（standalone） |

### ワークロードの命名

デバイスの上で `podman ps` や `kubectl get ns` を見たとき、どのコンテナがどのデプロイのものかがわかるように、名前には決まりがあります。多くの名前に `deploymentId` の先頭 8 文字が入ります。

- Compose プロジェクト（standalone）: `m-<deploymentId 先頭8文字>-<コンポーネント>` を整形したもの
- Compose プロジェクト（flightctl）: 同じアプリ名を flightctl エージェントの規則で整形し、CRC32 の 6 桁を付けたもの
- Helm リリース: `m-<deploymentId 先頭8文字>-<コンポーネント>`
- Helm 名前空間: `margo-<deploymentId 先頭8文字>`
- 子デバイスの Compose プロジェクト: `child-<子>-<deploymentId 先頭8文字>-<コンポーネント>`

Compose のコンテナには、環境変数 `MARGO_DEPLOYMENT_ID`、`MARGO_COMPONENT`、`MARGO_APPLICATION_ID` と、パラメーターの値（ポインター名 = 値）が渡ります。子デバイス向けには `MARGO_DEPLOYMENT_ID` と `MARGO_CHILD_DEVICE` が渡ります。
