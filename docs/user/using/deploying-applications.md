**日本語** | [English](deploying-applications.en.md)

# アプリをデプロイする

工場のデバイスにアプリを入れるとき、現地に行って 1 台ずつ作業するのは現実的ではありません。Margo では、管理サーバー（Workload Fleet Manager。アプリを配る管理側）が「どのデバイスに何を入れるか」を書いた指示書を用意し、デバイスがそれを取りに来て自分でインストールします。

この文書は、カタログにあるアプリをデバイスにデプロイしたい人のためのものです。読み終えると、UI のウィザードや API でデプロイし、状態を確かめ、設定変更・アップグレード・削除ができるようになります。あわせて、その裏で Margo の仕様どおりに何が起きているかもわかります。

## デプロイの考え方

最初に、デプロイで登場する 3 つの文書を押さえておきます。どれも Margo 仕様の [Desired State](https://docs.margo.org/specification/margo-management-interface/desired-state/#endpoints-state-manifest) で決められたものです。

1 つ目は指示書（ApplicationDeployment）です。「1 つのアプリを、どのデバイスに、どの方式と設定値で入れるか」を書いた YAML です。管理サーバーはデプロイのたびにこれを作り、YAML のバイト列から sha256 のダイジェストを計算します（[Protocol: Digest](https://docs.margo.org/specification/margo-management-interface/desired-state/#protocol-digest)）。デバイスはダイジェストを照らし合わせて、受け取った指示書が改ざんされていないことを確かめます。

2 つ目は指示書一覧（State Manifest）です。デバイスごとに、いま有効な指示書を並べた一覧で、変わるたびに `manifestVersion` が 1 つ増えます。デバイスはこの一覧を定期的に確かめます。このとき ETag を使うので、変化がなければ管理サーバーは本文を返さずに 304 だけを返します（[Protocol: ETag and Caching](https://docs.margo.org/specification/margo-management-interface/desired-state/#protocol-etag-and-caching)）。

3 つ目はデプロイ状況（[Deployment Status](https://docs.margo.org/specification/margo-management-interface/deployment-status/)）です。デバイスがインストールの進み具合と結果を管理サーバーに報告するものです。

この仕組みで大事なのは、管理サーバーがデバイスに「入れろ」と命令するのではない点です。管理サーバーは**あるべき状態（Desired State）**を書いておくだけで、デバイスがそれに自分を合わせます。そのため、削除にも専用の命令はありません。指示書一覧からそのデプロイが消えることだけが削除の合図です（[Deployment Workflow](https://docs.margo.org/specification/margo-management-interface/desired-state/#deployment-workflow)）。

UI では、これらをそれぞれ次の場所で見られます。指示書一覧はデプロイ詳細の「デバイスへの届け方（State Manifest）」とデバイス詳細の「State Manifest」、指示書とダイジェストはデプロイ詳細の「設定内容と YAML」、デプロイ状況はデプロイ詳細の「状態」です。ETag と 304 のやり取りは、通信モニターの `margo-wm` チャネルに流れます。

## ウィザードでデプロイする

UI のウィザードは、アプリのバージョン、インストール方法、デプロイ先、設定値を順に選ぶだけで指示書を作ってくれます。次の手順で進めます。

1. 「アプリカタログ」でアプリを開き、バージョンを選んで「このバージョンをデプロイ」を押します。
2. インストール方法として、Compose か Helm のデプロイプロファイルを選び、「次へ」を押します。
3. デプロイ先を選びます。管理サーバーが各デバイスを判定した結果が理由付きで表示されるので、「デプロイできます」のデバイスを選びます。
4. 設定のフォームに入力します。フォームはアプリ記述（`margo.yaml`）の `configuration.sections` から作られ、入力ルールはその場で確かめられます。
5. 右側の「できあがるデプロイ指示書（ApplicationDeployment）」と「ダイジェスト（予定）」を確かめ、「デプロイする」を押します。

次の画面は、Hello World 1.1.0 のウィザードを開いたところです（手順 2）。

![デプロイのウィザードの最初の画面。入力方法、進み具合、インストール方法、次へ、できあがる指示書に番号を付けている](../../images/screens/ja/deploy-profile.png)

- ① 入力方法です。「フォームで入力」と「YAML で入力」を切り替えます（[YAML で入力する](#yaml-で入力する)）。
- ② ウィザードの進み具合です。「インストール方法」「デプロイ先」「設定」「確認」の順に進みます。
- ③ インストール方法の候補です。押して選びます。デプロイできるデバイスの数も表示されます。
- ④ 「次へ」で次の段階に進みます。「戻る」で前の段階に戻れます。
- ⑤ できあがるデプロイ指示書です。デプロイ先を選ぶと、管理サーバーが作る実際の内容に変わります。

### デプロイ先の判定

手順 3 で管理サーバーが確かめるのは、アプリ記述の配置条件です（[PlacementConstraints Attributes](https://docs.margo.org/specification/applications/application-description/#placementconstraints-attributes)）。

まず、選んだ方式にデバイスが対応しているかを見ます。たとえば Helm を選んだなら、デバイスの特性（Profile）に `margo.org/deployment/helm` のキーがあるか（Exists）を確かめます。次に、アプリが求める条件を評価します。ルールセット同士は OR、ルールセットの中の式は AND で組み合わせます。`In`、`GtEq`、`ContainsAny` など、仕様のすべての演算子に対応しています。

ゲートウェイ型のデバイスは、「ゲートウェイ · 配下の機器からおまかせで選択」という候補としても表示されます。これを選ぶとデプロイ先は `gw-01/*` になります。

次の画面は、カメラを必要とする Vision Inspector のデプロイ先を選ぶところです。

![デプロイ先を選ぶ画面。アプリの条件、条件を満たさないデバイス、満たさない式に番号を付けている](../../images/screens/ja/deploy-target.png)

- ① アプリが求める条件です。条件セットの中の式をすべて満たす必要があります。
- ② 条件を満たさないデバイスは「条件を満たしていません」と表示され、選べません。
- ③ 満たしていない式には ✗ が付き、理由が添えられます。この例では、デバイスがカメラを報告していません。

画面の下の「条件を満たさないデバイスも選べるようにする」をオンにすると、条件を満たさないデバイスも選べます。デバイス側で拒否される様子を確かめるためのものです。

### 設定値の入力ルール

手順 4 のフォームは、アプリ記述に書かれた入力ルールでその場で値を確かめます（[Schema Attributes](https://docs.margo.org/specification/applications/application-description/#schema-attributes)）。確かめるのは、必須、空欄の可否、長さ、正規表現、範囲、精度、選択肢、複数選択、オン/オフです。

次の画面は、Hello World の設定を edge-03 向けに入力するところです。

![設定の画面。デプロイメントの名前、アプリの設定項目、できあがる指示書に番号を付けている](../../images/screens/ja/deploy-settings.png)

- ① デプロイメントの名前と名前空間です。空欄のままなら、管理サーバーが名前を付けます。
- ② アプリの設定項目です。`margo.yaml` の設定画面の定義から作られ、項目ごとに入力ルールが表示されます。
- ③ 入力に合わせて、管理サーバーが実際に作る YAML とダイジェストが表示されます。入力ルールに合わない値があると、ここに理由が出ます。

選んだデバイスで同じホストポートがすでに使われていると、フォームの上に「ポートが重なっています」と表示されます。「空いているポート … を使う」を押すと、空いている番号に変わります。

### YAML で入力する

フォームの代わりに、指示書を直接書くこともできます。「入力方法」を「YAML で入力」に切り替えてください。

![YAML で入力する画面。入力方法の切り替えと YAML の編集欄に番号を付けている](../../images/screens/ja/deploy-yaml.png)

- ① 「YAML で入力」に切り替えたところです。
- ② 指示書の YAML を書く欄です。最初はアプリに合わせたひな形が入っています。右側の「各項目の意味」で、項目ごとの説明を確かめられます。

YAML を書き換えたら、「チェックしてフォームに反映」で内容を検査できます。問題がなければフォームの内容が YAML に合わせて更新されます。そのまま「この YAML でデプロイ」を押すと、YAML の内容でデプロイします。

ただし、`components` と `targets` は管理サーバーがアプリ記述から作り直します。そのため、YAML でここを書き換えても反映されません。部品の構成はアプリ側で決まるものだからです。

### デプロイ先の書き方

デプロイ先は、普通はデバイスの名前（例: `edge-01`）です。ゲートウェイの配下の機器に入れるときは、次の 2 通りの書き方があります。

1 つは、配下の機器を自分で指定する書き方です。`gw-01/sensor-b` と書くと、gw-01 の配下の sensor-b にデプロイします（[Example: Gateway Directed Deployment Specification](https://docs.margo.org/specification/margo-management-interface/desired-state/#example-gateway-directed-deployment-specification)）。

もう 1 つは、ゲートウェイに任せる書き方です。`gw-01/*` と書くと、ゲートウェイが条件に合う配下の機器を選びます。どの機器を選んだかは、報告の `workloadTargetId` でわかります（[Example: Gateway Autonomous Deployment Specification](https://docs.margo.org/specification/margo-management-interface/desired-state/#example-gateway-autonomous-deployment-specification)）。

配下の機器への書き方は standalone モードだけで使えます。flightctl モードには see-thru gateway がないためです。

### 試すのにおすすめの組み合わせ

サンプルのアプリで試すなら、次の組み合わせがわかりやすいです。ホストポートや NodePort は、デプロイのときの設定値と結果に合わせて読み替えてください。

- Hello World を Compose で edge-01 に入れ、`http://192.168.150.11:<ホストポート>` を開きます。
- Line Monitor を Compose で edge-01 に入れます。2 つの部品と `env_file` を使う例で、確かめ方は Hello World と同じです。
- Line Monitor を Helm で edge-02（MicroShift）に入れ、`http://192.168.150.12:<NodePort>` を開きます。
- Vision Inspector を Compose で `gw-01/*` に入れます（standalone モード）。カメラを持つ子（sensor-a）が選ばれることを確かめられます。

## 状態を確かめる

デプロイしたら、「デプロイメント」画面でそのデプロイを開きます。

![デプロイメントの一覧。カタログからデプロイ、状態で絞り込む、デプロイのカードに番号を付けている](../../images/screens/ja/deployments.png)

- ① 「カタログからデプロイ」は、アプリカタログを開きます。
- ② 「状態で絞り込む」で、表示するデプロイを状態で絞れます。
- ③ デプロイのカードです。デバイスが報告した状態が、「待機中 → インストール中 → 稼働中」の線で表されます。押すと詳細が開きます。

詳細は次のように表示されます。

![デプロイの詳細画面。デバイスで動作を確かめる、設定変更、削除、状態の進み具合に番号を付けている](../../images/screens/ja/deployment-detail.png)

- ① 「デバイスで動作を確かめる」は、デプロイ先のターミナルを開きます。
- ② 「設定変更 / アップグレード」は、設定値やバージョンを変えます（[設定を変える・アップグレードする](#設定を変えるアップグレードする)）。
- ③ 「削除」は、デプロイを指示書一覧から外します（[削除する](#削除する)）。
- ④ デバイスが報告した状態の進み具合です。下のタブで、より詳しい内容を確かめます。

詳細画面の「状態」タブには、デバイスが報告した全体と部品ごとの状態、採用した一覧のバージョン（`adoptedManifestVersion`）、状態の履歴、エラーが表示されます。「設定内容と YAML」タブには指示書の YAML が出ます。このバイト列の sha256 がダイジェストです。「デバイスへの届け方（State Manifest）」タブでは、一覧に載っているか、取得先の URL、現在のダイジェストを見られます。

モードによって、もう 1 つタブが増えます。standalone モードでは「デバイスでのインストール」でデバイス側のインストールの様子を、flightctl モードでは「裏側の flightctl での表現」で生成した flightctl アプリ、エージェントの報告、flightctl から Margo への状態の対応を確かめられます。「デバイスで動作を確かめる」を押すと、ターミナルが開いて確認コマンドを実行できます（[ターミナル](terminal.md)）。

### 状態の移り変わり

デプロイの状態は、仕様の [Status Attributes](https://docs.margo.org/specification/margo-management-interface/deployment-status/#status-attributes) で決まっています。次の図は、指示書を作ってから記録を消すまでの移り変わりです。

```mermaid
stateDiagram-v2
  direction LR
  [*] --> pending: 指示書を作成
  pending --> installing: デバイスが受け取る
  installing --> installed: 成功
  installing --> failed: 失敗
  installed --> installing: 設定変更・更新
  failed --> installing: 直して再適用
  installed --> removing: 一覧から外す
  failed --> removing: 一覧から外す
  removing --> removed: 片付け完了
  removed --> [*]: 記録を消す
```

設定変更やアップグレードのときは `installed` から `installing` に戻る点に注目してください。失敗した場合も、設定を直して適用し直せばもう一度インストールに進みます。

UI は状態を日本語で表示します。次の表は、状態の値と UI の表示の対応です。

| 状態 | UI の表示 | 意味 |
|---|---|---|
| `pending` | 待機中 | 指示書を採用した直後で、まだ動きがない |
| `installing` | インストール中 | デバイスがインストールしている |
| `installed` | 稼働中 | すべての部品が動いている |
| `failed` | 失敗 | インストールに失敗した。エラーコードが付きます |
| `removing` | 削除中 | 指示書一覧から外れ、デバイスが片付けている |
| `removed` | 削除済み | 片付けが終わった |

エラーコードの意味は [デプロイの状態とエラーコード](../references/deployment-statuses.md) を参照してください。

## 設定を変える・アップグレードする

動いているアプリの設定値を変えたり、新しいバージョンに上げたりするときは、同じデプロイを更新します。

1. デプロイの詳細で「設定変更 / アップグレード」を押します。
2. 設定値や「アプリのバージョン」を変えて「適用する」を押します。
3. 管理サーバーは新しい指示書（新しいダイジェスト）を作り、指示書一覧の `manifestVersion` を増やします。デバイスは次の確認でそれに気づき、インストールし直します。

すべてを自由に変えられるわけではありません。インストール後に変更できない項目（`immutable`、たとえばホストポート）は、画面で編集できません。API で変えようとしても 422 になります。

また、内容が何も変わらないときは「変更なし（同じダイジェスト）」と表示され、一覧のバージョンは増えません。デバイスに無駄な作業をさせないためです。

デプロイ先のデバイスは変更できません。別のデバイスに移したいときは、新しくデプロイしてから古いものを削除してください。

## 削除する

先に説明したとおり、Margo の削除は「一覧から外す」ことで伝わります。手順は次のとおりです。

1. デプロイの詳細で「削除」を押します。管理サーバーは指示書一覧からそのデプロイを外します。
2. デバイスは一覧の変化に気づき、`removing`（削除中）、`removed`（削除済み）と報告しながらアプリを片付けます。
3. 削除済みになった記録は、「記録を消す」で一覧から消せます。

デバイスが `removed` を報告するのは、自分が知っているデプロイだけです。たとえば、管理クライアントを入れ直している間に作って消したデプロイは、デバイスが一度も受け取っていません。そのままでは、いつまでも削除中に残ってしまいます。

そこで管理サーバーは、デバイスがそのデプロイを含まない一覧を取りに来続けているのに、削除のあと何も報告しないときは、削除済みとして扱います。待つ時間は 2 分か、確認の間隔の 4 倍の長いほうです。状態の履歴には「settled by the management server」と記録され、通信モニターの `gateway` チャネルにも残ります。デバイスが `removing` を報告していれば、これまでどおりデバイスの報告を待ちます。

## 裏側で起きていること

ここでは、「デプロイする」を押してからアプリが動き出すまでのやり取りを追います。これは仕様の [Deployment Workflow](https://docs.margo.org/specification/margo-management-interface/desired-state/#deployment-workflow) そのものです。次の図は standalone モードでの流れです。

```mermaid
sequenceDiagram
  autonumber
  participant U as 利用者（UI）
  participant W as 管理サーバー（Gateway）
  participant C as 管理クライアント（デバイス）
  U->>W: デプロイ（アプリ・方式・デバイス・設定値）
  W->>W: 配置判定、指示書を作成（ダイジェスト）、manifestVersion を +1
  loop 確認の間隔ごと
    C->>W: GET /api/v1/deployments（If-None-Match: 前回の ETag）
    alt 変化なし
      W-->>C: 304 Not Modified
    else 変化あり
      W-->>C: 200 State Manifest（新しい manifestVersion）
    end
  end
  C->>W: GET 指示書の YAML またはバンドル（ダイジェストを検証）
  C->>C: 配置条件を確かめ、部品を書かれた順にインストール
  C->>W: POST /api/v1/deployments/{id}/status（installing → installed）
```

図から読み取ってほしいのは、通信を始めるのがいつもデバイスの側だという点です。管理サーバーはデバイスに接続しません。デバイスは一覧を確かめ、変化があったときだけ指示書を取りに来ます。受け取った指示書はダイジェストで検証し、配置条件を自分でも確かめてから、部品を書かれた順にインストールします。

インストールの方法は方式で決まります。Compose なら `podman-compose up -d`、Helm なら `helm upgrade --install` をデバイスの管理クライアントが自分で実行します。終わると `POST .../status` で状態を報告します。

### flightctl モードでの流れ

standalone モードは、Margo 仕様を完全に再現するリファレンス構成です。一方の flightctl モードは、既存のソフトウェア（flightctl）を Margo 仕様に準拠させる構成です。デバイスにあるのは flightctl エージェントだけで、Margo 管理クライアントはありません。

そのため flightctl モードでは、指示書を受け取る役を Gateway の flightctl アダプターが務めます。次の図はその流れです。

```mermaid
sequenceDiagram
  autonumber
  participant W as Margo Gateway
  participant A as flightctl アダプター
  participant F as flightctl サーバー
  participant E as flightctl エージェント（デバイス）
  W->>A: 指示書（ApplicationDeployment）
  A->>F: 部品ごとの flightctl アプリ m-デプロイID-部品名 をデバイス設定に書く
  E->>F: デバイス設定を受け取る
  E->>E: アプリをインストール
  E->>F: アプリの状態を報告
  loop 10 秒ごと
    A->>F: アプリの状態を読む
    A->>W: Margo の Deployment Status として記録
  end
```

アダプターは指示書を部品ごとの flightctl アプリに書き換え、インストールは flightctl エージェントに任せます。状態の報告も、アダプターが 10 秒ごとに flightctl のアプリの状態を読み、デプロイ状況に変換して記録します。記録の処理は `POST .../status` と同じです。

変換の結果は、デプロイの詳細の「裏側の flightctl での表現」タブで確かめられます。次の画面は、Hello World を edge-01 にデプロイしたときの例です。

![裏側の flightctl での表現のタブ。状態の対応表、変換の結果、Margo の指示書、flightctl のアプリ設定に番号を付けている](../../images/screens/ja/flightctl-representation.png)

- ① flightctl のアプリの状態と、Margo の状態の対応表です。
- ② 変換の結果です。採用したバージョンとして報告する `manifestVersion`、flightctl のデバイス名、生成した flightctl アプリの名前、flightctl に渡し終えたかどうかが表示されます。
- ③ Margo の指示書（ApplicationDeployment）です。
- ④ 同じ内容を flightctl のデバイス設定（`spec.applications`）に書き換えたものです。その下に、flightctl エージェントが報告したアプリの状態が続きます。

利用者から見れば、どちらのモードでも UI の操作と見える状態は同じです。flightctl の状態と Margo の状態の対応は、[デプロイの状態とエラーコード](../references/deployment-statuses.md#flightctl-モードでの状態の対応) にまとめています。

## 管理サーバーが事前に拒否する場合

デバイスに届く前に、管理サーバーがデプロイを断ることがあります。よくある 3 つの場合を説明します。

### 配置条件を満たさない

デバイスがアプリの配置条件を満たさないとき、管理サーバーは 422 を返します。それでもデバイス側で拒否される様子を見たいときは、「条件を満たさないデバイスも選べるようにする」（`force`）を使うと送れます。

この場合、デバイスが自分で判定して `PLACEMENT_CONSTRAINTS_NOT_SATISFIED` を報告します。flightctl モードでは、アダプターが flightctl に渡さずに保留し、同じコードで報告します。

### ホストポートが重なる

同じデバイスで同じホストポートを使おうとすると、409 になります。これは仕様ではなく、この管理サーバー独自のチェックです。画面には「ポートが重なっています」と表示され、空いているポートが提案されます。

### 設定値が入力ルールに合わない

設定値がアプリ記述の入力ルールに合わないときは、422 になります。応答には項目ごとのエラーが入るので、どの値を直せばよいかがわかります。

## API でデプロイする

UI と同じことは、`POST /wfm/v1/deployments` でもできます。次は Hello World を edge-01 にデプロイする例です。

```bash
curl -s -X POST -H 'Content-Type: application/json' http://127.0.0.1:8480/wfm/v1/deployments -d '{
  "repository": "margo/apps/hello-world",
  "version": "1.0.0",
  "profileId": "hello-world-compose",
  "workloadTargetId": "edge-01",
  "values": {"addressee": "Margo", "hostPort": 8081}
}'
```

本文の主な項目は次のとおりです。

- `profileId`: デプロイプロファイルの id、または `#0` のような番号（必須）
- `workloadTargetId`: デプロイ先（[デプロイ先の書き方](#デプロイ先の書き方) を参照）
- `values`: パラメーターの値
- `dryRun`: `true` なら作成せずに指示書だけを返します
- `force`: 配置条件を満たさなくても作成します

YAML から作るときは `POST /wfm/v1/deployments/yaml` を使います。`mode` には `parse`、`preview`、`create` のいずれかを指定します。すべての API は [Gateway の管理 API](../references/north-api.md) を参照してください。
