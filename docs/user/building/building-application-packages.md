**日本語** | [English](building-application-packages.en.md)

# アプリケーションパッケージを作る

アプリを Margo のデバイスに配るには、そのアプリが「何で、どう入れ、どんなデバイスで動き、何を設定できるか」を、どの管理サーバー（Workload Fleet Manager。アプリを配る管理側）でも読める形で書いておく必要があります。その入れ物がアプリケーションパッケージ（Application Package）です。一度この形で作れば、Margo に準拠したどの管理サーバーからでもデプロイできます。

この文書は、Margo Playground で動くアプリを自分で作りたいアプリ開発者のためのものです。サンプルの `margo.yaml` を 1 行ずつ読みながら書き方を説明し、部品（Compose Archive、Helm chart、コンテナイメージ）の作り方と、レジストリへの公開までを扱います。サンプルは `packages/` にあり、公開の手本は `deploy/40-publish-samples.sh` です。

## アプリケーションパッケージとは

アプリケーションパッケージの中心は、アプリケーション記述（Application Description）と呼ばれる `margo.yaml` です（[Application Description](https://docs.margo.org/specification/applications/application-description/#top-level-attributes)）。そこにアイコンや説明文などの付属ファイルが加わります。

ただし、アプリの本体（コンテナの定義や Helm chart）はパッケージには入りません。本体は部品として別に公開し、`margo.yaml` からはその場所を指すだけです。部品には、Compose Archive（`margo-gateway push-compose` で作ります）と Helm chart（Chart API v2）の 2 種類があります。

公開先は、このデモの Margo のレジストリ `192.168.150.1:5050` です。1 つのレジストリが、パッケージを置くアプリケーションレジストリと、部品を置くコンポーネントレジストリを兼ねています。次の図は、作ってからデバイスに届くまでの流れです。

```mermaid
flowchart LR
  subgraph dev["アプリ開発者"]
    y["margo.yaml と<br/>resources/ を書く"]
    c["Compose の部品<br/>または Helm chart を作る"]
  end
  subgraph reg["レジストリ :5050"]
    rc["margo/components/*<br/>margo/charts/*"]
    ra["margo/apps/*"]
  end
  c -->|"1. push-compose / helm push"| rc
  y -->|"2. margo-gateway publish"| ra
  ra -->|"3. カタログに登録<br/>POST /wfm/v1/catalog"| cat["管理サーバーのカタログ"]
  cat -->|"4. デプロイ"| devc["デバイス"]
  devc -->|"部品を取得"| rc
```

図の番号の順に進みます。まず、部品（Compose Archive や Helm chart）をレジストリに push します（[Compose Component Registry](https://github.com/margo/deployment-specification-compose/blob/pre-draft/specification/applications/application-registry.md#compose-component-registry)）。次に、`margo.yaml` とリソースをパッケージとして push します。このときのタグは `metadata.version` です（[Uploading an Application Package](https://docs.margo.org/specification/applications/application-registry/#uploading-an-application-package)）。

続いて、管理サーバーのカタログに登録します。管理サーバーはパッケージを取得して検証します（[Retrieving an Application Package](https://docs.margo.org/specification/applications/application-registry/#retrieving-an-application-package)）。最後に、UI のウィザードか北向き REST でデプロイします（[デプロイ](../references/north-api.md#デプロイ)）。

注目してほしいのは、部品を取りに行くのがデバイス自身だという点です。管理サーバーが渡すのは部品の場所だけで、中身はデバイスがレジストリから直接取得します。

## パッケージの構成

サンプルは、どれも次のディレクトリ構成です。

```text
packages/<アプリ>/
├── package/
│   ├── margo.yaml               Application Description（必須）
│   └── resources/
│       ├── icon.svg             アイコン
│       ├── description.md       説明（Markdown）
│       ├── release-notes.md     リリースノート
│       └── license.md           ライセンス
├── components/<部品名>/          Compose Archive の中身（compose.yaml と補助ファイル）
└── charts/<chart 名>/            Helm chart（Chart API v2）
```

`package/` の中身がアプリケーションパッケージとして公開され、`components/` と `charts/` の中身が部品として公開されます。

サンプルは 3 つあり、それぞれ見どころが違います。`hello-world` は Compose の部品 1 つだけの最小の例で、パラメーター、選択肢、インストール後に変えられない（immutable な）ポートを学べます。`line-monitor` は Compose（2 部品）と Helm の両方を持つ例です。部品の順番と `wait`、`env_file`、独自拡張、同じパラメーターを Compose と Helm の両方に渡す書き方を学べます。`vision-inspector` は Compose の例で、配下の機器（カメラ付き）を条件にした配置を学べます。

`deploy/40-publish-samples.sh` は、公開のときにこれらをもとに新しいバージョンも作ります（Hello World 1.1.0、Line Monitor 2.2.0）。アップグレードと段階的な展開を試すためのものです。

Line Monitor と Vision Inspector の `metadata.catalog.organization` には、架空のベンダー（Kaizen Analytics、OptiSense Vision）を書いています。

## margo.yaml を読む

ここからは、`packages/hello-world/package/margo.yaml` を上から順に読んでいきます。最初に、ファイル全体の地図を見ておきます。

```mermaid
flowchart TB
  ad["margo.yaml<br/>（Application Description）"] --> meta["metadata<br/>名前・バージョン・カタログ情報"]
  ad --> dp["deploymentProfiles<br/>（Compose か Helm ごとに 1 つ）"]
  ad --> par["parameters<br/>（値と渡し先）"]
  ad --> conf["configuration<br/>（画面の設定項目と検証規則）"]
  dp --> comp["components<br/>（部品の場所と順番）"]
  dp --> pc["placementConstraints<br/>（動かせるデバイスの条件）"]
  meta --> res["resources/<br/>アイコン・説明・ライセンス"]
```

大きく分けると、アプリが何かを書く `metadata`、どう入れるかを書く `deploymentProfiles`、何を設定できるかを書く `parameters` と `configuration` の 3 つです。

### アプリの名前とカタログ情報

ファイルの冒頭は、アプリの身元とカタログに出す情報です（[Metadata Attributes](https://docs.margo.org/specification/applications/application-description/#metadata-attributes)、[Catalog Attributes](https://docs.margo.org/specification/applications/application-description/#catalog-attributes)）。

```yaml
apiVersion: v1
id: com-margo-demo-hello-world
metadata:
  name: Hello World
  description: A minimal Margo application deployed as a Compose component.
  version: "1.0.0"
  catalog:
    application:
      icon: ./resources/icon.svg
      tagline: Greets the plant floor — the smallest possible Margo workload.
      descriptionFile: ./resources/description.md
      releaseNotes: ./resources/release-notes.md
      licenseFile: ./resources/license.md
      site: https://margo.org
      tags: ["demo", "getting-started"]
    author:
      - name: Margo Connect Japan User Group
        email: demo@margo.demo
    organization:
      - name: Margo Demo Applications
        site: https://margo.org
```

`id` はアプリを見分ける ID で、小文字・数字・ハイフンで書きます。`metadata.version` はアプリのバージョンです。公開するときのレジストリのタグと一致させなければなりません。一致しないと、管理サーバーは登録を断ります。

`catalog.application` の下には、カタログ画面に出す情報を書きます。アイコンや説明文は `./resources/` のファイルを相対パスで指します。`organization` は提供する会社で、カタログにベンダー名として表示されます。

### デプロイプロファイルと部品

次は、アプリをどう入れるかです。`deploymentProfiles` には、Compose や Helm の方式ごとに 1 つずつプロファイルを書きます（[DeploymentProfile Attributes](https://docs.margo.org/specification/applications/application-description/#deploymentprofile-attributes)）。

```yaml
deploymentProfiles:
  - key: margo.org/deployment/compose
    id: hello-world-compose
    description: Single container web page. Requires an amd64 or arm64 CPU and 0.5 GiB of memory.
    components:
      - name: hello-web
        properties:
          repository: oci://${REGISTRY}/margo/components/hello-web
          revision: 1.0.0
          wait: true
          timeout: 3m0s
```

`key` は方式です。Compose なら `margo.org/deployment/compose`、Helm なら `margo.org/deployment/helm` と書きます。`id` は、デプロイのときにプロファイルを選ぶ名前になります。

`components` には部品を並べます。デバイスは、ここに書かれた順に部品をインストールします。`properties` の `repository` が部品の場所、`revision` がそのバージョンです（[ComponentProperties Attributes](https://docs.margo.org/specification/applications/application-description/#componentproperties-attributes)）。`wait: true` にすると、デバイスはこの部品の起動を待ってから次の部品に進みます。`timeout` はその待ち時間の上限です。

`${REGISTRY}` は、公開のときに `deploy/40-publish-samples.sh` がレジストリのアドレス（`192.168.150.1:5050`）に置き換えます。

### 配置条件

プロファイルには、そのアプリを動かせるデバイスの条件も書きます。これが `placementConstraints` です（[PlacementConstraints Attributes](https://docs.margo.org/specification/applications/application-description/#placementconstraints-attributes)）。Hello World は、次のように「amd64 か arm64 の CPU を持ち、メモリが 0.5 GiB 以上空いている」ことを求めています。

```yaml
    placementConstraints:
      - matchExpressions:
          - key: margo.org/resource/cpu
            property: /cpus
            operator: ContainsAny
            itemSelector:
              matchExpressions:
                - property: /architecture
                  operator: In
                  values: ["amd64", "arm64"]
          - key: margo.org/resource/memory
            property: /available
            operator: GtEq
            values: [0.5]
```

1 つの式は、`key`、`property`、`operator`、`values` の 4 つでできています。`key` はデバイスの特性（Profile）のキー（`margo.org/resource/cpu` など）で、`property` はその値の中を指す JSON Pointer です。つまり 2 つ目の式は、「`margo.org/resource/memory` の `/available` が 0.5 以上（`GtEq`）」と読みます。使えるキーは、デプロイ技術ごとの仕様にあります（[Compose Profile Characteristics](https://github.com/margo/deployment-specification-compose/blob/pre-draft/specification/margo-management-interface/compose-profile-characteristics.md)、[Helm Profile Characteristics](https://github.com/margo/deployment-specification-helm/blob/pre-draft/specification/margo-management-interface/helm-profile-characteristics.md)）。どちらも CPU、メモリ、ストレージ、周辺機器、インタフェースを定めています。

式の組み合わせ方には決まりがあります。`placementConstraints` の各要素（ルールセット）同士は OR、ルールセットの中の `matchExpressions` は AND で評価します。上の例はルールセットが 1 つだけなので、2 つの式を両方満たす必要があります。

演算子は、`In`、`NotIn`、`Exists`、`DoesNotExist`、`Gt`、`GtEq`、`Lt`、`LtEq`、`ContainsAll`、`ContainsAny` の 10 個です。CPU のように値が配列のときは、1 つ目の式のように `ContainsAll` か `ContainsAny` と `itemSelector` を組み合わせて、配列の要素を条件にします。なお、値の大文字と小文字は区別します。

Vision Inspector は、この仕組みで「`margo.org/peripherals` に `type` が `camera` の周辺機器を持つ」ことを求めています。そのため、カメラを持つ配下の機器にだけ置かれます。規則の詳細は、仕様の [Match expression rules](https://docs.margo.org/specification/applications/application-description/#match-expression-rules) と [Object Array Item Matching](https://docs.margo.org/specification/applications/application-description/#object-array-item-matching) を参照してください。

### パラメーターと渡し先

アプリに渡す値は `parameters` に書きます（[Parameter Attributes](https://docs.margo.org/specification/applications/application-description/#parameter-attributes)）。Hello World のホストポートは、次のように定義されています。

```yaml
parameters:
  hostPort:
    value: 8081
    targets:
      - pointer: HOST_PORT
        components: ["hello-web"]
```

`value` は既定値です。`targets` には、その値をどの部品のどこに渡すかを書きます（[Target Attributes](https://docs.margo.org/specification/applications/application-description/#target-attributes)）。`pointer` の意味は方式で変わります。Compose では `compose.yaml` で参照する環境変数名（例: `HOST_PORT`）で、Helm では values のパス（例: `settings.plantId`）です。

`targets` は配列なので、1 つのパラメーターを複数の部品や方式に渡せます。Line Monitor の `plantId` がその例です。同じ値を、Compose の部品 `monitor-web` には環境変数 `APP_PLANT_ID` として、Helm の部品 `line-monitor` には `settings.plantId` として渡しています。

```yaml
  plantId:
    targets:
      - pointer: APP_PLANT_ID
        components: ["monitor-web"]
      - pointer: settings.plantId
        components: ["line-monitor"]
```

こう書いておけば、利用者はどちらの方式を選んでも、同じ「Plant ID」の欄に入力するだけで済みます。

### 画面の設定項目と入力ルール

最後の `configuration` は、デプロイのときに UI に出す設定項目と、値の検証規則です（[Configuration Attributes](https://docs.margo.org/specification/applications/application-description/#configuration-attributes)、[Schema Attributes](https://docs.margo.org/specification/applications/application-description/#schema-attributes)）。Hello World のホストポートの部分を見てみます。

```yaml
    - name: Networking
      settings:
        - parameter: hostPort
          name: Host port
          description: Port published on the device.
          immutable: true
          schema: port
```

```yaml
    - name: port
      dataType: integer
      minValue: 1024
      maxValue: 65535
      allowEmpty: false
```

`sections` は画面の見出しで、その下の `settings` が 1 つ 1 つの入力欄です。`parameter` でどのパラメーターの欄かを指し、`name` と `description` が画面に出る名前と説明になります。`immutable: true` は、インストール後に変えられない項目という意味です。ポートのように、あとから変えると困る値に付けます。

`schema` は、入力ルールの名前です。ルールの中身は `configuration.schema` にまとめて書きます。上の `port` は、「1024 以上 65535 以下の整数で、空欄は不可」というルールです。ほかにも、文字列の長さ（`maxLength`）、正規表現（`regexMatch`）、選択肢（`options`）、複数選択（`multiselect`）、小数の桁数（`maxPrecision`）などを書けます。Line Monitor の `margo.yaml` に、それぞれの例があります。

### 独自拡張

仕様の拡張規則に沿って、`x-<名前>-extensions` の形で独自の情報を足せます（[Specification extensions](https://docs.margo.org/specification/applications/application-description/#specification-extensions)）。Line Monitor には 2 種類が入っています。

`x-margo-demo-wfm-extensions` は管理サーバー向けの拡張で、ファイルの最上位に書きます。管理サーバーだけが読み、デバイスには渡りません。`x-margo-demo-device-extensions` はデバイス向けの拡張で、デプロイプロファイルや部品に書きます。指示書（ApplicationDeployment）に含めてデバイスに渡ります。

```yaml
  - key: margo.org/deployment/compose
    id: line-monitor-compose
    description: Two Compose components installed in order (cache first, then the dashboard). Needs 1 GiB of memory and 2 GiB of storage.
    x-margo-demo-device-extensions:
      restartPolicy: always
```

知らない拡張は無視されます。そのため、拡張を足しても、それに対応していない管理サーバーやデバイスでエラーになることはありません。

## Compose の部品を作る

Compose の部品は、`components/<部品名>/compose.yaml` に書きます。デバイスは、指示書のパラメーターと Margo の変数を `.env` に書き出し、`podman-compose up -d` を実行します。

`.env` に入る変数は次のとおりです。

- `MARGO_DEPLOYMENT_ID`: デプロイの ID
- `MARGO_COMPONENT`: 部品名
- `MARGO_APPLICATION_ID`: アプリの ID
- パラメーターの `pointer`: パラメーターの値（例: `HOST_PORT`）

Hello World の `compose.yaml` は、これらを次のように受け取っています。`HOST_PORT` が、先ほど `parameters` で定義したホストポートです。

```yaml
services:
  web:
    image: ${REGISTRY}/margo/images/demo-app:1.0.0
    restart: always
    ports:
      - "${HOST_PORT:-8081}:8080"
    environment:
      APP_TITLE: "Hello World (Margo)"
      APP_SUBTITLE: "Deployment ${MARGO_DEPLOYMENT_ID}"
      APP_GREETING: "${APP_GREETING:-Hello}"
      APP_ADDRESSEE: "${APP_ADDRESSEE:-World}"
      APP_COLOR: "${APP_COLOR:-#ee0000}"
      MARGO_DEPLOYMENT_ID: "${MARGO_DEPLOYMENT_ID}"
      MARGO_COMPONENT: "hello-web"
      MARGO_APPLICATION_ID: "com-margo-demo-hello-world"
```

`compose.yaml` を書くときは、3 つの決まりを守ってください。

まず、`env_file` などの補助ファイルは部品のディレクトリの中に置き、相対パスで参照します。Compose Archive に一緒に入れるためです。Line Monitor の `monitor-web` は、`config/monitor.env` をこの形で使っています。

次に、イメージはデバイスから取得できるレジストリ（`${REGISTRY}/...`）を指定します。イメージはデバイスが自分で取得するためです。

最後に、OTLP の送り先をアプリに書き込まないでください。送り先は、デバイスの所有者が環境変数（`HTTP_OTEL_EXPORTER_OTLP_ENDPOINT` など）で渡します。

部品は、Compose Archive（1 レイヤーの tar.gz で、最上位に部品名のディレクトリを置いたもの）として公開します。`margo-gateway push-compose` が、この形式どおりに作ります。デバイスは展開の前にダイジェストを検証し、パスやリンクの安全性も確かめます（[Compose Archive Structure](https://github.com/margo/deployment-specification-compose/blob/pre-draft/specification/applications/application-registry.md#compose-archive-structure)、[Security Constraints](https://github.com/margo/deployment-specification-compose/blob/pre-draft/specification/applications/application-registry.md#security-constraints)）。

`wait: true` の部品は、起動を待ってから次の部品に進みます（[Application Description Property Handling（Compose）](https://github.com/margo/deployment-specification-compose/blob/pre-draft/specification/applications/application-description.md#application-description-property-handling)）。Line Monitor で、キャッシュの `monitor-db` を先に、ダッシュボードの `monitor-web` を後に並べているのはこのためです。

## Helm chart を作る

Helm chart は Chart API v2 で作ります。パラメーターは、values（`settings.*` など）で受け取ります。

Margo のデバイスで使えない Helm の機能もあります。hooks、`lookup`、CRD は使わないでください（[Special Constraints（Helm）](https://github.com/margo/deployment-specification-helm/blob/pre-draft/README.md#special-constraints)）。OTLP の変数は、`margo-` で始まる名前空間の Pod に自動で注入されるので、chart に書く必要はありません。

standalone モードでは、デバイスが次のように chart を導入します。`wait` が `true` のときは、`--wait --timeout <timeout>` も付けます。

```console
helm upgrade --install m-<デプロイ ID の先頭 8 文字>-<部品名> oci://<repository> --version <revision> \
  -n margo-<デプロイ ID の先頭 8 文字> --create-namespace -f values.json
```

Helm を使うデバイスの要件は、仕様の [Workload Target Requirements Supplemental Material（Helm）](https://github.com/margo/deployment-specification-helm/blob/pre-draft/specification/margo-workload-targets/workload-target-requirements.md) を参照してください。

## 公開する

部品とパッケージができたら、レジストリに公開します。サンプルの公開は `deploy/40-publish-samples.sh` が行い、自作のパッケージも同じ手順で公開できます。使うツールは、Gateway のイメージに入っている `margo-gateway` です（[コマンドリファレンス](../references/cli-commands.md#margo-gateway)）。

次の図は、公開からカタログ登録までのやり取りです。

```mermaid
sequenceDiagram
  autonumber
  participant D as 開発者（ホスト）
  participant T as margo-gateway<br/>（ツール用コンテナ）
  participant R as レジストリ :5050
  participant W as 管理サーバー（北向き REST）
  D->>T: push-compose（部品のディレクトリ）
  T->>R: Compose Archive を push（タグ = revision）
  D->>R: helm push（chart の tgz）
  D->>T: publish（package/ ディレクトリ）
  T->>R: Application Package を push（タグ = metadata.version）
  D->>W: POST /wfm/v1/catalog（リポジトリ名）
  W->>R: マニフェストと margo.yaml を取得して検証
  W-->>D: 201（失敗なら 422 と理由）
```

部品のタグは `revision`、パッケージのタグは `metadata.version` です。この 2 つを `margo.yaml` の記述と合わせることが、公開でいちばん大事な点です。実際のコマンドは次のとおりです。

```bash
source deploy/env.sh
tool() { sudo podman run --rm --network "$PODMAN_NET" -v "$STATE_DIR/margo/data:/data:ro,z" \
  -v "$PWD/packages:/work:ro,z" localhost/margo/gateway:1.0.0 "$@"; }

# 1. Compose の部品（タグ = revision）
tool push-compose -repo margo/components/hello-web -version 1.0.0 \
  -dir /work/hello-world/components/hello-web -name hello-web -description "Hello World web page"

# 2. Helm chart
helm package packages/line-monitor/charts/line-monitor -d /tmp/charts
helm push /tmp/charts/line-monitor-2.1.0.tgz oci://192.168.150.1:5050/margo/charts \
  --ca-file "$STATE_DIR/margo/margo-infra-ca.crt"

# 3. Application Package（タグ = metadata.version）
tool publish -repo margo/apps/hello-world -dir /work/hello-world/package

# 4. 管理サーバーのカタログに登録
gw_api POST /catalog '{"repository":"margo/apps/hello-world"}'
```

> `margo.yaml` に `${REGISTRY}` を書いた場合は、公開の前に実際のアドレスに置き換えてください（`40-publish-samples.sh` は一時ディレクトリにコピーして置き換えています）。

UI の「アプリのレジストリ」の「アプリケーションパッケージを公開」からも公開できます（`POST /wfm/v1/registry/publish`）。

## 確かめる

公開と登録が終わったら、意図どおりに書けているかを確かめます。

登録に失敗したときは、管理サーバーが理由を返します。よくあるのは、メディアタイプの誤り、タグとバージョンの不一致、記述の誤りです。

登録できても、記述に注意点が残っていることがあります。カタログでアプリを開き、「margo.yaml の注意点」に警告が出ていないかを見てください。

配置条件が意図どおりかは、デプロイのウィザードで確かめられます。デプロイ先の選択で、各デバイスの判定理由が表示されます。

仕様上の要求の一覧は、[Margo 仕様要件と実装の対応](../references/spec-compliance.md#application-description--application-package--registry) を参照してください。
