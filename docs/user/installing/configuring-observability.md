**日本語** | [English](configuring-observability.en.md)

# モニタリング基盤を設定する

この章では、デバイスのメトリクスを集める仕組みの構成と、設定を変えるときの場所を説明します。
対象は、デバイスのコレクター、中央コレクター、Prometheus の 3 つです。画面での使い方ではなく、裏側の組み立てを知りたい人に向けた内容です。

最初に押さえておきたいのは、デバイスのデータは、利用者が送信を許可したときだけ外に出るということです。
これは Margo 仕様の決まりです（[Exporting Observability Data](https://docs.margo.org/specification/observability/collecting-workload-observability-data/#exporting-observability-data)）。
デバイスの持ち主の知らないところでデータが流れ出さないよう、既定では何も送りません。

## 構成

モニタリングの部品は、デバイスの中とホストの上に分かれています。
次の図は、メトリクスがどこで生まれ、どこを通って UI のグラフに届くかを描いたものです。

```mermaid
flowchart LR
  subgraph dev["デバイス"]
    APP["アプリのコンテナ / Pod"] -->|"OTLP"| COL["OTEL コレクター<br/>margo-otel-collector"]
    HOST["hostmetrics / podman_stats"] --> COL
    K8S["クラスタ内コレクター<br/>margo-otel-k8s（Kubernetes のみ）"]
  end
  COL -.->|"送信を許可したときだけ<br/>OTLP/HTTP"| CEN["中央コレクター<br/>margo-otel-central :4318"]
  K8S -.-> CEN
  CEN -->|":8889"| PROM["Prometheus<br/>margo-prometheus 127.0.0.1:9095"]
  PROM --> UI["UI のモニタリング画面"]
```

点線の矢印が、送信を許可したときだけ流れる部分です。
デバイスの中では常にデータが集まっていますが、ホストに届くのは許可したデバイスの分だけです。

次の表は、図に出てくる部品の一覧です。イメージのバージョンを確かめるときに使ってください。

| 部品 | 場所 | イメージ | 役割 |
|---|---|---|---|
| デバイスの OTEL コレクター | 各デバイス（Quadlet `margo-otel-collector`） | `192.168.150.1:5050/margo/platform/otel-collector:0.115.1` | OTLP の受信（4317/4318）、ホストのメトリクス、コンテナの統計 |
| クラスタ内コレクター | Kubernetes のデバイス（namespace `margo-observability`） | 同上（Helm chart `margo-otel-k8s`） | クラスタ、クラスタイベント、kubelet の統計、Pod のメタデータ |
| 中央コレクター | ホスト（`margo-otel-central`） | `docker.io/otel/opentelemetry-collector-contrib:0.115.1` | 送られてきたデータを受け、Prometheus 形式で公開 |
| Prometheus | ホスト（`margo-prometheus`） | `docker.io/prom/prometheus:v2.55.1` | メトリクスの保存と検索。UI のグラフが使います |

ホスト側の中央コレクターと Prometheus は、`deploy/30-margo.sh` が起動します。
設定ファイルは `.state/margo/otel/config.yaml` と `.state/margo/prometheus/prometheus.yml` に作られます。

## デバイスのコレクター設定

デバイスのコレクターの設定（`/var/lib/margo/otel/otel-collector.yaml`）は、管理サーバー（Workload Fleet Manager）がデバイスごとに作ります。
管理サーバーが作るのは、送信の許可をデバイスごとに切り替えられるようにするためです。

設定は、受信、処理、送信先の 3 段階でできています。

受信では、アプリからの `otlp`（gRPC 4317、HTTP 4318）を受け付けます。
あわせて、`hostmetrics` で CPU、メモリ、負荷、ファイルシステム、ネットワークを 30 秒ごとに集め、`podman_stats` でコンテナの統計を集めます。
ホストのメトリクスは、仕様の本体がすべての配置先に求めているものです（[General](https://docs.margo.org/specification/observability/collecting-workload-observability-data/#general)）。
コンテナの統計は、Compose のデプロイ技術の仕様が求めているものです（[Compose Platform Observability Requirements](https://github.com/margo/deployment-specification-compose/blob/pre-draft/specification/observability/collecting-workload-observability-data.md#compose-platform-observability-requirements)）。

処理では、`resource` で `margo.device.id` 属性を付け、`batch` でまとめます。
この属性があるので、中央に集めたあとでも、どのデバイスのデータかを見分けられます。

送信先は、既定では `nop` です。つまり、どこにも送りません。
送信を許可すると、送信先が `otlphttp/wfm`（中央コレクター `http://192.168.150.1:4318`）に変わります。

### 設定の届け方

作った設定をデバイスに届ける方法は、モードによって違います。

standalone モードでは、デバイスの管理クライアントが、ベンダー拡張 `client-config` の `observability.collectorConfig` を受け取ります。
クライアントはファイルを書き換え、コレクターを再起動します。

flightctl モードでは、デバイスに Margo クライアントがいません。
そこで Gateway が、flightctl のデバイス設定として、コレクターの compose アプリ `margo-otel-collector`、`/etc/margo/otel-collector.yaml`、`50-margo-otel.conf` を配ります。
flightctl で配るのはこのデバイス所有者の部品だけで、Margo クライアントは配りません。

## アプリへの接続先の注入

アプリがメトリクスを送るには、コレクターの場所を知っている必要があります。
しかし、アプリの開発者は、どのデバイスで動くかを前もって知りません。

そこで仕様は、デバイス所有者がすべてのコンテナに、OTLP の接続先を環境変数で渡すよう求めています（[Connecting to the OpenTelemetry Collector](https://docs.margo.org/specification/observability/collecting-workload-observability-data/#connecting-to-the-opentelemetry-collector)）。
アプリは、渡された変数の先へ送るだけで済みます。

podman（Compose）のデバイスでは、`/etc/containers/containers.conf.d/50-margo-otel.conf` で、すべてのコンテナに次の変数を入れます。

```text
HTTP_OTEL_EXPORTER_OTLP_ENDPOINT=http://host.containers.internal:4318
GRPC_OTEL_EXPORTER_OTLP_ENDPOINT=http://host.containers.internal:4317
OTEL_EXPORTER_OTLP_PROTOCOL=http/protobuf
```

Kubernetes のデバイスでは、MutatingAdmissionPolicy（chart の `otlp-env-injection.yaml`）を使います。
`margo-` で始まる namespace のすべての Pod の、すべてのコンテナに、クラスタ内コレクター `http://otlp.margo-observability.svc:4318` を注入します。

> Kubernetes では Pod の作成時に注入します。コレクターを入れる前から動いていた Pod には、作り直すまで変数が入りません。

## Kubernetes のデバイス

Kubernetes のデバイスでは、ホストの統計だけでなく、クラスタや Pod の状態も集めたくなります。
そのために用意したのが、Helm chart `platform/charts/margo-otel-k8s` です。デバイス所有者のプラットフォーム部品として、Kubernetes のデバイスに入れます（仕様の要件は [Kubernetes Platform Observability Requirements](https://github.com/margo/deployment-specification-helm/blob/pre-draft/specification/observability/collecting-workload-observability-data.md#kubernetes-platform-observability-requirements)）。

chart は、レジストリに `oci://192.168.150.1:5050/margo/platform/charts/margo-otel-k8s:0.1.1` として公開されます。
次の表は、chart が受け取る値の一覧です。

| 値 | 意味 |
|---|---|
| `image` | コレクターのイメージ |
| `config` | 管理サーバーが作ったコレクター設定（送信先を含む） |
| `revision` | 設定のバージョン。変わると Deployment が更新されます |
| `deviceId` | デバイス ID |
| `workloadNamespacePrefix` | OTLP 変数を注入する namespace の接頭辞（既定 `margo-`） |

chart の入れ方も、モードによって違います。
standalone モードでは、デバイスのクライアントが `helm upgrade --install margo-otel-k8s` を実行します。
flightctl モードでは、Gateway が flightctl の Helm アプリ `margo-otel-k8s` として配ります。

## 送信を許可する

送信の許可は、デバイスごとに UI の「モニタリング」画面で切り替えます。API では `POST /wfm/v1/clients/{id}/observability` です。
次の図は、スイッチを入れてから、メトリクスが中央に届くまでの流れを描いたものです。

```mermaid
sequenceDiagram
  participant U as 利用者（UI）
  participant GW as Gateway
  participant D as デバイス
  participant C as 中央コレクター
  U->>GW: 送信を許可（POST /wfm/v1/clients/{id}/observability）
  GW->>GW: 送信先を nop から otlphttp/wfm に変えた設定を作る
  GW-->>D: 新しいコレクター設定<br/>（standalone: client-config、flightctl: デバイス設定）
  D->>D: コレクターを再起動
  D->>C: メトリクスを送る（OTLP/HTTP）
```

Gateway が直接デバイスに設定を押し込むわけではありません。新しい設定を用意しておき、デバイスがそれを受け取ってコレクターを再起動します。

画面での操作とグラフの見方は、[モニタリング](../using/observability.md) を参照してください。
