**日本語** | [English](managing-catalog.en.md)

# アプリカタログを管理する

工場のデバイスに入れるアプリは、さまざまなベンダーが作ります。ベンダーごとに配り方が違えば、運用者はそのたびに別の手順を覚えなければなりません。Margo はこれを避けるため、アプリの公開先と取り込み方を標準化しています。アプリ開発者はアプリケーションレジストリ（Application Registry）にパッケージを公開し、管理サーバー（Workload Fleet Manager。アプリを配る管理側）はそこから読み込んでカタログに載せます（[Application Registry](https://docs.margo.org/specification/applications/application-registry/)）。

この文書は、管理サーバーのカタログを管理する人のためのものです。読み終えると、レジストリの中身を確かめ、パッケージを公開してカタログに登録し、アプリの詳細を読み解けるようになります。

## 全体の流れ

アプリがカタログに載り、デプロイされるまでには 4 つの段階があります。次の図はその流れです。

```mermaid
flowchart LR
  devr["アプリ開発者"] -- "1. 公開（push）" --> reg[("アプリのレジストリ<br/>OCI レジストリ")]
  reg -- "2. 管理サーバーに登録<br/>（読み込みと検証）" --> wfm["管理サーバーのカタログ"]
  wfm -- "3. 詳細を確かめる" --> ui["アプリカタログ画面"]
  ui -- "4. デプロイする" --> dep["デプロイ"]
```

1. 公開します。アプリ開発者がパッケージをレジストリに push します。UI では「アプリのレジストリ」の「アプリケーションパッケージを公開」を使います（[Uploading an Application Package](https://docs.margo.org/specification/applications/application-registry/#uploading-an-application-package)）。
2. カタログに登録します。管理サーバーがレジストリからパッケージを読み込み、検証します。UI では「アプリのレジストリ」の「管理サーバーに登録」を使います（[Retrieving an Application Package](https://docs.margo.org/specification/applications/application-registry/#retrieving-an-application-package)）。
3. 詳細を確かめます。「アプリカタログ」でアプリを開き、アプリケーション記述（Application Description）の中身を見ます（[Application Description](https://docs.margo.org/specification/applications/application-description/)）。
4. デプロイします。アプリの詳細から始めます（[アプリをデプロイする](deploying-applications.md)）。

公開と登録が別の段階になっている点が大事です。レジストリはアプリを置いておく倉庫で、カタログは管理サーバーが「この現場で使ってよい」と取り込んだ品目の一覧です。

## レジストリの中身を見る

「アプリのレジストリ」画面には、OCI レジストリ（`192.168.150.1:5050`）のリポジトリが種類付きで表示されます。

種類は 4 つです。Margo アプリケーションパッケージ（例: `margo/apps/hello-world`）、Compose Archive の部品（例: `margo/components/hello-web`）、Helm chart（例: `margo/charts/line-monitor`）、コンテナイメージ（例: `margo/images/demo-app`）です。カタログに登録できるのは、このうち Margo アプリケーションパッケージです。ほかの 3 つは、パッケージから参照される部品です。

構築直後には、サンプルの 3 つのアプリがカタログに登録されています。Hello World（1.0.0 / 1.1.0）、Line Monitor（2.1.0 / 2.2.0）、Vision Inspector（1.0.0）です。Line Monitor のベンダーは Kaizen Analytics、Vision Inspector のベンダーは OptiSense Vision で、どちらも架空の会社です。ベンダー名は `margo.yaml` の `metadata.catalog.organization` から表示します（[Organization Attributes](https://docs.margo.org/specification/applications/application-description/#organization-attributes)）。

## パッケージを公開する

UI からパッケージを公開する手順は次のとおりです。まず「アプリのレジストリ」画面を開きます。次の画面の番号は、この節と次の節の手順の中で示します。

![アプリのレジストリ画面。登録の欄、公開の欄、リポジトリの一覧に番号を付けている](../../images/screens/ja/registry.png)

1. 「アプリケーションパッケージを公開」の欄（②）を使います。
2. 「リポジトリ」を入れ、`margo.yaml` と「付属ファイル（アイコン・説明・リリースノート・ライセンス）」を選びます。
3. 「レジストリへ push」を押します。アプリ開発者側の push の手順（blob の push、続いて manifest の push）を実行します。
4. 公開できたら、次の節の手順で「管理サーバーに登録」します。

コマンドで公開する方法は、[Application Package を作る](../building/building-application-packages.md) を参照してください。

## カタログに登録する

公開したパッケージをカタログに取り込みます。

1. 「アプリのレジストリ」画面の一覧（前の節の画面の③）で、未登録のパッケージの「管理サーバーに登録」を押します。登録済みのパッケージには、代わりに「カタログで開く」が出ます。リポジトリ名を入れて、「リポジトリを管理サーバーに登録」の欄（①）の「登録」を押す方法もあります。
2. 管理サーバーが、仕様の手順どおりにレジストリを読みます。
3. 管理サーバーが内容を検証します。合わなければ「管理サーバーがパッケージを拒否しました」と表示され、登録されません。

API では `POST /wfm/v1/catalog`（本文 `{"repository": "margo/apps/hello-world"}`）を使います。登録を外すには `DELETE /wfm/v1/catalog/{repo}` を使います。なお、「アプリカタログ」画面の「レジストリから追加」からも、「アプリのレジストリ」画面に移れます。

### 裏側で起きていること

「管理サーバーに登録」を押すと、管理サーバーは OCI レジストリの標準の API でパッケージを読み込みます。次の図は、その順番です。

```mermaid
sequenceDiagram
  autonumber
  participant W as 管理サーバー
  participant R as アプリのレジストリ（OCI）
  W->>R: GET /v2/{name}/tags/list（n と last でページング）
  R-->>W: タグ（バージョン）の一覧
  W->>R: GET /v2/{name}/manifests/{tag}
  R-->>W: OCI マニフェスト（layers の一覧）
  W->>R: GET /v2/{name}/blobs/{digest}
  R-->>W: Application Description、アイコン、説明など
  W->>W: 内容を検証してカタログに載せる
```

管理サーバーはまずタグの一覧でバージョンを知り、次にバージョンごとのマニフェストを読みます。マニフェストには、パッケージに含まれるファイル（レイヤー）の一覧が書かれています。最後に、そのファイルを 1 つずつ取り出します。

つまり、Margo のパッケージはコンテナイメージと同じ OCI の形で保管されます。そのため、特別なサーバーを用意しなくても、普通の OCI レジストリをアプリケーションレジストリとして使えます。

### 管理サーバーが確かめること

取り出したパッケージは、仕様の決まりに合うかを確かめてからカタログに載せます（[Application Package Manifest](https://docs.margo.org/specification/applications/application-registry/#application-package-manifest)、[Margo-Specific Media Types](https://docs.margo.org/specification/applications/application-registry/#margo-specific-media-types)）。確かめるのは次の点です。

- パッケージの種類: `artifactType` が `application/vnd.margo.app.v1+json` で、config が空であること
- アプリケーション記述: Application Description のレイヤー（`application/vnd.margo.app.description.v1+yaml`）があること
- 付属ファイル: アイコン・説明・リリースノート・ライセンスのメディアタイプが正しいこと
- バージョン: タグが `metadata.version` と一致すること（[List Margo Application Package Versions](https://docs.margo.org/specification/applications/application-registry/#list-margo-application-package-versions)）
- アプリケーション記述の中身: id、パターン、配置条件の書き方、パラメーターの参照先などが、仕様の構造と規則に合うこと

どれかが合わなければ登録は拒否され、理由が表示されます。

## アプリの詳細を確かめる

「アプリカタログ」画面には、登録されたアプリがカードで並びます。

![アプリカタログの画面。レジストリから追加、絞り込み、アプリのカードに番号を付けている](../../images/screens/ja/catalog.png)

- ① 「レジストリから追加」は、「アプリのレジストリ」画面を開きます。
- ② インストール方法やタグで、カードを絞り込みます。検索欄に名前を入れても絞り込めます。
- ③ カードを押すと、アプリの詳細が開きます。カードの「デプロイ」を押すと、最新のバージョンのデプロイを始めます。

アプリを開くと、パッケージの中身がタブに分かれて表示されます。

![Line Monitor の詳細画面。バージョンの選択、デプロイのボタン、タブ、詳細の欄に番号を付けている](../../images/screens/ja/catalog-detail.png)

- ① デプロイするバージョンを選びます。
- ② 「このバージョンをデプロイ」で、選んだバージョンのデプロイを始めます（[アプリをデプロイする](deploying-applications.md)）。
- ③ タブで、表示する中身を切り替えます。各タブの内容は、このあと順に説明します。
- ④ 「詳細」には、アプリ ID、バージョン、提供組織、取り込んだ日時、独自拡張が出ます。

左のタブから順に見ていきます。

「概要」タブには、Markdown の説明、提供組織、作者、サイト、タグと、このアプリのデプロイの一覧が出ます。これらはアプリケーション記述のカタログ情報から表示しています（[Catalog Attributes](https://docs.margo.org/specification/applications/application-description/#catalog-attributes)）。

「インストール方法（デプロイプロファイル）」タブには、Compose や Helm のプロファイルが並びます。プロファイルごとに、部品（インストール順）と、動かせるデバイスの条件（配置制約）がわかります（[DeploymentProfile Attributes](https://docs.margo.org/specification/applications/application-description/#deploymentprofile-attributes)、[PlacementConstraints Attributes](https://docs.margo.org/specification/applications/application-description/#placementconstraints-attributes)）。

「設定項目（パラメータ）」タブには、パラメーターの既定値、渡し先（場所と部品）、画面の項目と入力ルールが出ます（[Defining configurable application parameters](https://docs.margo.org/specification/applications/application-description/#defining-configurable-application-parameters)）。デプロイのときのフォームは、ここに書かれた内容から作られます。

「Application Description」タブでは、`margo.yaml` の YAML そのものと、各項目の意味を切り替えて見比べられます。

![Application Description タブ。表示の切り替えと、構造の説明に番号を付けている](../../images/screens/ja/catalog-description.png)

- ① 「構造の説明」と「margo.yaml」を切り替えます。
- ② 構造の説明では、主な項目ごとに、意味と中身の要約が出ます。

「リリースノート」と「ライセンス」のタブには、付属ファイルの中身が出ます。

「OCI パッケージ」タブには、レジストリに保管された形が出ます。目録（イメージマニフェスト）と、各ファイルの種類（メディアタイプ）を確かめられます（[Application Package Manifest](https://docs.margo.org/specification/applications/application-registry/#application-package-manifest)）。

アプリケーション記述に気になる点があれば、「margo.yaml の注意点」に警告が出ます。

### 独自拡張の扱い

仕様は、ベンダーが独自の情報を足せるように拡張の決まりを用意しています（[Specification extensions](https://docs.margo.org/specification/applications/application-description/#specification-extensions)）。Line Monitor には、その例として 2 種類の独自拡張が入っています。

`x-margo-demo-wfm-extensions` は管理サーバー向けの拡張です。この管理サーバーは対応していないため使わず、デバイスにも渡しません。UI には「管理サーバー向けの独自拡張」として表示されます。

`x-margo-demo-device-extensions` はデバイス向けの拡張です。指示書（ApplicationDeployment）に含めてデバイスに渡します。UI には「デバイス向けの独自拡張（デプロイ指示に含めて渡す）」として表示されます。

知らない拡張があっても、エラーにはせずに読み飛ばします。そのため、ほかの管理サーバー向けに書かれたパッケージも、このカタログに取り込めます。

## 関連する文書

- [アプリをデプロイする](deploying-applications.md)
- [Application Package を作る](../building/building-application-packages.md)
