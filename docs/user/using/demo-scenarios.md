**日本語** | [English](demo-scenarios.en.md)

# デモシナリオ

この文書は、説明や発表でデモを見せる人のための台本です。
Margo 仕様の領域ごとに章を立て、各章で「操作の手順」と「見せどころ」を順に書いています。
台本どおりに進めれば、聞き手に Margo の流れと、仕様のどこを確かめているのかを伝えられます。
操作の詳しい説明は、各章からリンクした文書を参照してください。

章は、アプリの公開から始まり、デバイスの登録、デプロイ、更新と進みます。
そのあとでエラー、停止時間、証明書、再試行、可観測性、仕様準拠テストを取り上げ、最後にユーザーストーリーを通しで見せます。
次の図は、章の流れを示したものです。

```mermaid
flowchart LR
  c1["1. パッケージ"] --> c2["2. デバイスの登録"] --> c3["3. デプロイ"] --> c4["4. 更新・削除"]
  c4 --> c5["5. エラー"]
  c4 --> c6["6. 停止時間"]
  c4 --> c7["7. 証明書"]
  c7 --> c8["8. 再試行"] --> c9["9. 可観測性"] --> c10["10. 準拠テスト"]
  c10 --> c11["11. ユーザーストーリー<br/>(通しのシナリオ)"]
```

第 1 章から第 4 章が基本の流れで、ここだけでも Margo の骨格は伝わります。
時間が限られているときは、第 1 章から第 4 章と第 11 章を選んでください。

## 前提

この節では、デモを始める前に押さえておくことをまとめます。

UI は `http://<host>:8800` で開きます。
既定の standalone モードは、Margo 仕様を完全に再現するリファレンス構成です。デバイスは「デバイスを登録」とインストールスクリプトで加えます（[デバイスを準備する](../installing/provisioning-devices.md)）。
flightctl モードは、既存のソフトウェア（flightctl）を Margo 仕様に準拠させる構成です。デバイスに Margo クライアントはなく、Gateway の flightctl アダプターがその役割を務めます。

standalone モードでしか見せられない内容もあります。
第 5 章の配下の機器、第 6 章、第 7 章のデバイスの証明書、第 11 章（ゼロタッチ登録・拠点ごとの更新時間帯・デバイスシミュレーター）です。
モードを切り替えるときは、`deploy/uninstall.sh` を実行してから `MARGO_MODE=<mode> deploy/up.sh` を実行します。

各手順の裏の通信は、「通信モニター」でリアルタイムに見せられます。
通信は次のチャネルに分かれて表示されます。

- `margo-wm`: デバイスの管理クライアント↔管理サーバー
- `mis`: discovery、bundle、証明書の発行
- `registry`: OCI レジストリ
- `flightctl`: flightctl への指示と、flightctl アダプターの導出（`ADAPT`）
- `gateway`: 内部のイベント

各操作の詳しい説明は [利用者向けドキュメント](../README.md) の「使い方」を参照してください。

## 0. UI の使い方

最初に UI の歩き方を見せ、聞き手が画面に迷わないようにします。詳しくは [UI の概要](ui-overview.md) を参照してください。

UI の既定の言語は日本語です。右上の「日本語」「EN」で英語に切り替えられます。フォントは Red Hat Display（日本語は Noto Sans JP）です。
ホームには「はじめての方へ — 4 つのステップ」、デバイス一覧とデプロイ状態の要約、クリックできる構成図が並びます。

「Margo 仕様ツアー」（`#/tour`）は、全体を案内する入口です。
margo.org のユーザーストーリー（11 項目）と仕様の全領域（29 項目）、合わせて 40 項目があります。
「体験する」で該当の画面へ移動でき、進み具合はブラウザに保存されます。

各画面の青い枠「Margo 仕様ではこう決まっています」は、その画面が仕様のどこに当たるかを示しています。
画面では平易な言葉を使っています。たとえば desired state は「指示書」、トラストアンカーは「ルート CA」、配置制約は「動かせるデバイスの条件」です。
管理サーバーが英語で返す配置判定の理由も、日本語にして表示します。

右上の「デモをリセット」を押すと、最初からやり直せます（[デモをリセットする](ui-overview.md#デモをリセットする)）。
このほか、検証用の画面が 2 つあります。
「API プレイグラウンド」（`#/playground`）では、仮想クライアント `ui-playground` として本物の相互 TLS でワークロード管理 API を呼べます（[API プレイグラウンド](api-playground.md)）。
「ターミナル」（`#/terminal`）では、エッジデバイスにブラウザからログインし、アプリが動いているかを確かめられます（[ターミナル](terminal.md)）。

モードによって、デバイスで動くものが変わる点も最初に伝えておきます。
standalone モードのデバイスでは、Margo 管理クライアントと OTEL コレクターが systemd の Quadlet で動きます。
アプリを入れるのはクライアント自身です（Compose は podman-compose、Helm は helm）。部品の順序・`wait`・`timeout` を守り、失敗は他のアプリに波及しません。
Profile と状態の報告もクライアントがします。
デバイスの設定（確認の間隔・停止時間・配下の機器・データ送信・証明書更新の指示）は、ワークロード管理 API と同じ相互 TLS 上のベンダー拡張 `GET /api/v1/x-margo-demo-extensions/client-config`（ETag/304）で届きます。

一方、flightctl モードのデバイスで動くのは flightctl エージェントだけで、アプリを入れるのもエージェントです。
Profile はアダプターが flightctl のデバイス情報から作り、状態の報告はアダプターが flightctl のアプリの状態から変換します。
`client-config` は使いません。

ホスト情報（OS・カーネル・アドレス）は、どちらのモードでも Profile の拡張 `x-margo-demo-extensions.host` に入ります。
standalone ではクライアントが報告し、flightctl ではアダプターが入れます。表示だけに使う情報です。

### ポートの重なりを事前に断る理由

同じデバイスで同じホストポートを使うデプロイは、管理サーバーがデプロイ前に検出して拒否し（409）、空いているポートを提案します。
これは Margo 仕様の外の、管理サーバー独自のチェックです。

事前に断るのは、flightctl モードの事情があるためです。
flightctl はデバイスの設定をまとめて適用します。そのため、起動できないアプリが 1 つあると、そのデバイスへの以降の変更もすべてロールバックされてしまいます。
失敗したデプロイの画面には、ポートの重なりと（flightctl モードでは）flightctl のロールバックの内容が表示されます。

## 1. アプリケーションパッケージ（Application Registry → カタログ）

この章では、アプリがどのような形で管理サーバーに届くのかを見せます（[Application Registry](https://docs.margo.org/specification/applications/application-registry/)）。どちらのモードでも同じです。

1. 「アプリのレジストリ」を開きます。OCI レジストリのリポジトリが種類付きで表示されます（Margo アプリケーションパッケージ / Compose Archive の部品 / Helm chart / コンテナイメージ）。
2. 未登録の Application Package の「管理サーバーに登録」を押します。
3. 「アプリケーションパッケージを公開」で `margo.yaml` と付属ファイルをアップロードし、「レジストリへ push」を押します。
4. 「アプリカタログ」でアプリを開き、各タブを見せます。

最初の見せどころは、管理サーバーが仕様どおりの順序でパッケージを読み込むことです。
管理サーバーは `GET /v2/{name}/tags/list`（`n`/`last` でページング）、`GET /v2/{name}/manifests/{tag}`、`GET /v2/{name}/blobs/{digest}` の順に要求します（[Retrieving an Application Package](https://docs.margo.org/specification/applications/application-registry/#retrieving-an-application-package)）。

読み込むときには、中身の検証もします。
`artifactType = application/vnd.margo.app.v1+json`、空の config、`application/vnd.margo.app.description.v1+yaml` レイヤ、icon・descriptionFile・licenseFile・releaseNotes のメディアタイプを確かめます。
なかでも大事なのは、タグが metadata.version と一致することです。

手順 3 の公開では、アプリ開発者側の push の手順（blob の push → manifest の push）を実行します（[Uploading an Application Package](https://docs.margo.org/specification/applications/application-registry/#uploading-an-application-package)）。
アプリの詳細では、説明（Markdown）、デプロイプロファイル、配置条件、パラメータとスキーマ、リリースノート、ライセンス、Application Description の YAML、OCI マニフェストを見せられます。

独自拡張の扱いも見せどころです。
Line Monitor の `x-margo-demo-wfm-extensions`（管理サーバー向け）は使わず、デバイスにも渡しません。
`x-margo-demo-device-extensions`（デバイス向け）は ApplicationDeployment に入ります（[Specification extensions](https://docs.margo.org/specification/applications/application-description/#specification-extensions)）。

詳しくは [アプリカタログを管理する](managing-catalog.md) を参照してください。

## 2. デバイスの登録

この章では、デバイスが管理サーバーに加わり、自分の特性（[Profile](https://docs.margo.org/specification/margo-management-interface/profiles/)）を伝えるまでを見せます。
どちらのモードでも試せますが、見え方が違います。

### standalone モード（Margo 管理クライアントとの関係）

standalone モードでは、デバイスの中の Margo クライアントが自分で証明書を取り、管理サーバーに名乗り出ます。

1. 「デバイス」→「デバイスを登録」で登録します（デモ VM では `deploy/60-standalone-devices.sh` が SSH で同じことをします）。
2. 発行されたインストールスクリプトをデバイスで実行します。
3. デバイス詳細の「プロファイル（能力）」を見せます。

次の図は、この手順の裏で交わされるやり取りです。

```mermaid
sequenceDiagram
  autonumber
  participant O as 運用者（UI）
  participant W as 管理サーバー / 証明書発行サービス
  participant C as Margo クライアント（デバイス）
  O->>W: 「デバイスを登録」（受け入れリストに追加）
  W-->>O: インストールスクリプト（1 回限りの登録トークン入り）
  O->>C: スクリプトを root で実行
  C->>W: GET /.well-known/margo と SPIFFE bundle（初期トラストアンカーで確かめる）
  C->>W: POST /enroll/v1/svid（デバイス内で作った鍵の証明書の発行申請）
  W-->>C: 身元証明書
  C->>W: 身元証明書による相互 TLS で PUT /api/v1/profile/{id}
```

クライアントが身元証明書（SPIFFE Verifiable Identity Document）を受け取ってから、はじめて Profile を報告している点を伝えてください。

手順 1 を実行すると、受け入れリストに `spiffe://margo.demo/margo/wfm/flightctl-wfm/client/<id>` が追加されます。
インストールスクリプトは `GET /wfm/v1/clients/{id}/bootstrap` で配られ、Margo クライアントと OTEL コレクターを systemd（Quadlet）で起動します。

クライアントは身元証明書で管理サーバー（`spiffe://margo.demo/margo/wfm/flightctl-wfm`）と相互 TLS 接続し、相手が本物の管理サーバーであることを確かめます（[管理クライアントによる識別](https://docs.margo.org/specification/identity/wfm-identity-profile/#recognition-by-the-wfm-client)）。
報告される Profile には、deployment/compose・helm、cpu、memory、storage、peripherals、interfaces などが入ります。何を報告するかは、デプロイ技術ごとの仕様が決めています（[Deployment Technology Specifications Registry](https://docs.margo.org/deployment-technology-specifications/registry)）。

gw-01 は see-thru gateway なので、報告の内容が少し違います。
自分はアプリを動かさないので空の能力を報告し、あわせて子の `gw-01/sensor-a`・`gw-01/sensor-b` を報告します（[See-thru gateways](https://docs.margo.org/specification/margo-management-interface/profiles/#see-thru-gateways)）。

デバイスごとのスクリプトを使わない方法として、ゼロタッチ登録（独自拡張）も紹介できます。
工場で入れた出荷時証明書で `POST /enroll/v1/svid` から身元証明書を受け取り、名前は管理サーバーが決めます（[ゼロタッチ登録でデバイスを加える](zero-touch-onboarding.md)、第 11 章）。

### flightctl モード（flightctl の登録 → flightctl アダプター）

flightctl モードでは、デバイスは flightctl の仕組みで登録され、Margo の Profile はアダプターが作ります。

1. VM は cloud-init で flightctl エージェントを入れ、Gateway が発行した登録設定で flightctl に登録申請を出します。
2. 「デバイス」の「承認待ちの登録申請」で管理サーバーのクライアント ID を指定して「承認」します。役割は常に device です。「管理サーバーの設定」の「登録申請の自動承認」も使えます。
3. デバイス詳細の「プロファイル（能力）」に、アダプターが導出した能力が表示されます。

Profile の元になる情報は、デバイス所有者の設定で集めます。
`/etc/flightctl/conf.d/50-margo-system-info.yaml` と `custom-info.d` のスクリプトで、CPU コア数・メモリ・空き容量なども報告させます。

このモードでは、デバイスに Margo クライアント・身元証明書・登録トークンを配りません。
flightctl のデバイス設定に入るのは、OTEL コレクターとその設定だけです。

アダプターは 10 秒ごとに flightctl のデバイス情報（`status.systemInfo`）を読み、`PUT /api/v1/profile/<id>` と同じ形で保存します。
この導出は、通信モニターの `flightctl` チャネルに `ADAPT` として記録されます。
なお、flightctl モードに see-thru gateway はありません。

詳しくは [デバイスを管理する](managing-devices.md) を参照してください。

## 3. デプロイ

この章では、配置制約の評価から ApplicationDeployment、State Manifest へと進む流れを見せます（[Desired State](https://docs.margo.org/specification/margo-management-interface/desired-state/#deployment-workflow)）。
flightctl モードでは、その先で flightctl へ渡すところまで見せられます。

1. 「アプリカタログ」でアプリを開き、「このバージョンをデプロイ」を押します。
2. 「インストール方法」で Compose か Helm を選びます。
3. 「デプロイ先」で、管理サーバーの判定結果と理由を見せます。
4. 「設定」で、`configuration.sections` から作られたフォームに入力します。
5. 「確認」で「デプロイする」を押します。
6. デプロイ詳細のタブを順に見せます。

手順 3 の判定では、キーの Exists 判定と placementConstraints を評価します。
ルールセットは OR、式は AND で結び、全演算子に対応しています。式ごとの結果と理由が表示されます（[PlacementConstraints Attributes](https://docs.margo.org/specification/applications/application-description/#placementconstraints-attributes)）。
standalone モードでは、see-thru gateway が「ゲートウェイ · 配下の機器からおまかせで選択」としても出ます。

手順 4 の入力チェックでは、`schema` に沿って値を検証します。
必須 / allowEmpty、長さ、正規表現、範囲、精度、選択肢、複数選択、boolean が対象です。

手順 6 では、まず「設定内容と YAML」タブで ApplicationDeployment の YAML を見せます。
このバイト列の sha256 がダイジェストです（[Protocol: Digest](https://docs.margo.org/specification/margo-management-interface/desired-state/#protocol-digest)）。
「状態」タブには、クライアント（flightctl モードではアダプター）が報告した `pending → installing → installed`、部品の状態、`adoptedManifestVersion`、履歴が出ます。

残りのタブはモードによって違います。
standalone モードの「デバイスでのインストール」では、クライアントによる部品ごとのインストールの様子を見せられます。
flightctl モードの「裏側の flightctl での表現」では、生成した flightctl アプリ（`m-<id>-<component>`）、エージェントの状態、flightctl → Margo の状態の対応表を見せられます（[デプロイの状態とエラーコード](../references/deployment-statuses.md#flightctl-モードでの状態の対応)）。

見せるアプリとデプロイ先には、次の組み合わせがおすすめです。

- Hello World を Compose で edge-01 に入れ、`http://192.168.150.11:<hostPort>` で応答を見せます。
- Line Monitor を Compose（2 部品、`env_file` 付き Compose Archive）で edge-01 に入れ、部品のインストール順を見せます。
- Line Monitor を Helm で edge-02（MicroShift）に入れ、`http://192.168.150.12:<nodePort>` を開きます。同じパッケージが別の方式で動くことが伝わります。
- Vision Inspector を Compose で gw-01/\* に入れます（standalone）。カメラを持つ子をゲートウェイが選び、報告の `workloadTargetId` が `gw-01/sensor-a` になります（[Example: Gateway Autonomous Deployment Specification](https://docs.margo.org/specification/margo-management-interface/desired-state/#example-gateway-autonomous-deployment-specification)）。

なかでも Line Monitor を Helm で edge-02 に入れる組み合わせは、「一度作れば、どのデバイスでも動く」を目で見せられる場面です。

詳しくは [アプリをデプロイする](deploying-applications.md) を参照してください。

## 4. 更新・アップグレード・削除

この章では、一度入れたアプリを変える操作を見せます（[Deployment Workflow](https://docs.margo.org/specification/margo-management-interface/desired-state/#deployment-workflow)）。どちらのモードでも試せます。

「設定変更 / アップグレード」で設定値やバージョン（Hello World 1.0.0 → 1.1.0）を変えると、新しいダイジェストと新しい `manifestVersion` が出ます。
指示書が変われば一覧のバージョンも上がり、デバイスはそれを見て変化に気づきます。

ポートなどの immutable な設定値は変更できません。UI でロックしているうえに、管理サーバー側でも 422 で拒否します。

「削除」では、State Manifest から外れることだけが削除の合図です。
クライアントは `removing → removed` を報告します。
flightctl モードでは、flightctl アプリが残っている間は `removing`、消えたら `removed` をアダプターが記録します。

## 5. エラーと予約コード

この章では、失敗したときにデバイスが何を報告するかを見せます（[Error Attributes](https://docs.margo.org/specification/margo-management-interface/deployment-status/#error-attributes)）。
配下の機器を使う例だけは standalone モード専用です。

standalone モードでは、ゲートウェイの予約コードを見せられます。
デバイス詳細の「配下の機器」で `sensor-b` を「到達不能（102）」にし、`gw-01/sensor-b` へデプロイします。
すると、コード 102（配下の機器と通信できない、source = gw-01）が報告されます。

デバイス側の配置判定による失敗も見せられます。
ウィザードで「条件を満たさないデバイスも選べるようにする」をオンにし、条件に合わないデバイスへデプロイすると、`PLACEMENT_CONSTRAINTS_NOT_SATISFIED` になります。
flightctl モードでは、アダプター（デバイスの管理クライアントの役）が判定します。flightctl に渡さずに保留し、同じコードを記録します。

このほか、flightctl モードで flightctl がデバイス設定を受け付けないときは `FLEET_MANAGER_REJECTED` になります。
Helm の部品の `timeout` を超えたときは `TIMEOUT`、コンテナが異常終了したときは `CONTAINER_EXITED` です。

コードの一覧は [デプロイの状態とエラーコード](../references/deployment-statuses.md) を参照してください。

## 6. 管理クライアントの長い停止時間

工場のデバイスには、通信してほしくない時間帯があります。
この章では、デバイスが管理サーバーと通信する間隔と時間帯、停止時間を決める仕組みを見せます。

これは standalone モードだけの機能です。flightctl モードのデバイスには管理クライアントがなく、設定 API は 409 を返します。

1. デバイス詳細の「確認の間隔と停止時間」を開きます。
2. 「確認の間隔（秒）」（rate）、「確認する時間帯」（period）、「予定された停止時間（ダウンタイム）」を設定して保存します。
3. 「通信モニター」で、停止時間中にそのデバイスの通信が止まることを見せます。

設定はベンダー拡張 `client-config` でクライアントに届きます。
停止時間中、クライアントは管理サーバーと一切通信しません（[Extended Workload Fleet Manager Client Downtime](https://docs.margo.org/specification/margo-management-interface/api-requirements-and-security/#extended-wfm-client-downtime)）。
すぐに試したいときは、「今から 5 分間の停止を追加」を押してください。

## 7. 証明書と信頼

この章では、通信の相手を確かめる仕組み（[Identity Lifecycle](https://docs.margo.org/specification/identity/identity-lifecycle/)）を見せます。
デバイスの証明書に関わる操作は standalone モードだけです。

まず「証明書と信頼」の「概要」を開きます。
トラストドメイン、管理サーバーの身元証明書、発行用 CA（中間 CA を身元証明書のチェーンに同梱）、SPIFFE bundle（鍵セット、`spiffe_sequence`、`spiffe_refresh_hint`）、受け入れリスト、初期トラストアンカーを見せます。

次に、デバイス詳細の「通信を停止（retire）」を押します。
するとクライアントの要求は 403 `not-authorized` で拒否されます。証明書が有効でも拒否される点が大事です。
それでもアプリは止まりません。「通信を再開」で元に戻せます。

「証明書を更新」では、enrolled のクライアントが新しい鍵で証明書の発行申請を作り、いまの身元証明書で認証して証明書発行サービスに送り、証明書を更新します。
クライアントは再起動なしで再接続します。

flightctl モードでは、デバイスに Margo クライアントがないので、デバイスの身元証明書は発行しません（身元は flightctl の証明書です）。
管理サーバーの身元証明書・bundle・切り替えは、API プレイグラウンド・仕様準拠テスト・外部の Margo クライアント向けのワークロード管理 API に使います。

### 7.1 証明書の取得方式（証明書と信頼 › 証明書の受け取り方 / デバイス詳細 › 証明書）

この節では、デバイスがどのように証明書を手に入れるかを掘り下げます。

既定の方式は enrolled です。
クライアントが ECDSA P-256 の鍵を作り（`/var/lib/margo/identity/svid.key`）、PKCS#10 の証明書の発行申請（`svid.csr`）を証明書発行サービスの `POST /enroll/v1/svid` に送ります（[証明書の発行申請による発行](https://docs.margo.org/specification/identity/credential-provisioning/#issuance-by-csr)）。
鍵はデバイスの外に出ません。

最初の申請では、1 回限りの登録トークンで本人を確かめます。トークンはインストールスクリプトが `/etc/margo/enrollment-token` に置き、使用後に削除します。
更新のときは、いまの身元証明書による TLS クライアント認証を使います。
証明書の発行申請の SAN は無視し、SPIFFE ID は発行者が決めます。

身元証明書の寿命は既定で 24 時間です。寿命の半分で自動更新し、「発行履歴」に記録します。

証明書の発行申請を手動でやり取りすることもできます。
デバイスの `/var/lib/margo/identity/svid.csr` を「証明書の発行申請に手動で署名」に貼って署名します。
チェーンは `client-config` で `/var/lib/margo/import/svid-chain.pem` に届き、クライアントは自分の鍵を証明するチェーンだけを取り込みます（[Chain Ingestion](https://docs.margo.org/specification/identity/credential-provisioning/#chain-ingestion)）。

証明書発行サービスが鍵を作る installed 方式には切り替えられません。
standalone は鍵を届ける経路がないため 409 になり、flightctl モードでは操作そのものが 409 になります。

仕様準拠テストでは、enr-1〜5 がこの部分を検査します。
登録トークンの再利用の拒否、PoP の不正・弱い鍵（P-224）の拒否、身元証明書による更新です。

### 7.2 トラストアンカーのローテーション（証明書と信頼 › ルート CA の切り替え）

ルート CA は、いつか入れ替える必要があります。期限切れや、万一の漏えいに備えるためです。
この節では、通信を止めずにルート CA を入れ替える 4 段階の手順を見せます（[Trust Anchor Rotation Playbook](https://docs.margo.org/specification/identity/identity-lifecycle/#trust-anchor-rotation-playbook)）。
先に「証明書の受け取り方」で `spiffe_refresh_hint` を 60 秒にしておくと、待ち時間が短くなります。

```mermaid
flowchart LR
  s1["① 切り替えを開始<br/>新旧のルート CA を公開"] --> s2["② 全デバイスに<br/>行き渡るのを待つ"]
  s2 --> s3["③ 新しい CA で<br/>発行を開始"]
  s3 --> s4["④ 古いルート CA を外す"]
  s2 -. "切り替えを中止" .-> s0(["元の状態"])
```

図のとおり、新旧の CA を同時に信頼する期間を挟むのが要点です。各段階では次のことが起きます。

1. 切り替えを開始すると、後継のルート CA と発行用 CA を作り、bundle に新旧両方を載せます（`spiffe_sequence` が増えます）。
2. 全デバイスに行き渡るのを待ちます。「各デバイスの進み具合」の「持っている一覧」が、全クライアントで最新になるまで待ちます。クライアントは bundle を取るときに身元証明書を任意で提示するので、証明書発行サービスは各クライアントの sequence を把握できます。
3. 新しい CA で発行を開始します。以後の身元証明書は新しいアンカーにつながります。管理サーバーの身元証明書を作り直し、クライアントに更新を求めます。「新しい証明書」と「管理サーバーの証明書は発行中の CA のもの」がすべて「はい」になります。
4. 古いルート CA を外します。古いアンカーにつながる身元証明書が残っていれば拒否します。侵害への対応として「待たずに外す（残りは無効になる）」も選べます。

手順を飛ばす操作は 409 で拒否されます。③ の前なら「切り替えを中止」で取りやめられます。

全手順の間、アプリとワークロード管理 API の通信は止まりません。詳しくは [証明書と信頼を管理する](managing-identity.md) を参照してください。

## 8. 再試行

管理サーバーが忙しいときや保守中のとき、デバイスがやみくもに要求を繰り返すと、管理サーバーはさらに苦しくなります。
この章では、管理サーバーが「いつ再試行してよいか」を伝える仕組みを見せます（[Retry Semantics](https://docs.margo.org/specification/margo-management-interface/api-requirements-and-security/#retry-semantics)）。

「管理サーバーの設定」でスイッチを入れ、デバイスや API プレイグラウンドからの要求への応答を見せます。

「メンテナンスモード（503 を返す）」をオンにすると、管理サーバーは 503 + `Retry-After` + `retryable: true` + `backoffStrategy: exponential` を返します。
クライアントは `Retry-After` まで再試行しません。
「アクセス回数の制限（429 を返す）」（例: 2 回/分）をオンにすると、管理サーバーは 429 + `Retry-After` を返します。

## 9. 可観測性

この章では、デバイスとアプリの様子を中央で見る仕組みを見せます（[Collecting Workload Observability Data](https://docs.margo.org/specification/observability/collecting-workload-observability-data/)）。

既定では、データを外へ送りません。
「モニタリング」でデバイスごとに「送信」をオンにすると、中央のコレクター → Prometheus に届き、グラフに出ます。
データを外に出すかどうかを、利用者がデバイスごとに決められる点が見せどころです。

各デバイスでは OTEL コレクターが動き、OTLP の受信、hostmetrics、podman stats を集めます。
アプリのコンテナには、送り先を自動で設定します。
デバイス所有者として、`HTTP_OTEL_EXPORTER_OTLP_ENDPOINT` / `GRPC_OTEL_EXPORTER_OTLP_ENDPOINT` / `OTEL_EXPORTER_OTLP_PROTOCOL` を注入します（containers.conf.d）（[Connecting to the OpenTelemetry Collector](https://docs.margo.org/specification/observability/collecting-workload-observability-data/#connecting-to-the-opentelemetry-collector)）。
グラフには、ホストの CPU・メモリ、コンテナの統計、アプリ自身の OTLP メトリクス（`demo_app_*`）、Margo クライアントのメトリクスが出ます。

edge-02（MicroShift）では、Kubernetes ならではの計測も見せられます。
edge-02 にはクラスタ内コレクター（`margo-otel-k8s`、名前空間 `margo-observability`）を置きます。standalone ではクライアントが `helm` で入れ、flightctl モードでは flightctl の Helm アプリとして入れます。
このコレクターは、`k8s_cluster`（クラスタ）、`k8s_events`（イベント）、`kubeletstats`（ノード・Pod・コンテナ）、`k8sattributes`（メタデータ）を既定の設定で使います（[Kubernetes Platform Observability Requirements](https://github.com/margo/deployment-specification-helm/blob/pre-draft/specification/observability/collecting-workload-observability-data.md#kubernetes-platform-observability-requirements)）。
Pod には MutatingAdmissionPolicy が OTLP の変数を注入し、送り先はクラスタ内コレクター（`http://otlp.margo-observability.svc:4318`）になります。

edge-02 の送信をオンにすると、Prometheus に `k8s_*`・`container_*` が届きます。
Line Monitor の Helm Pod の `demo_app_*` も、`k8s_namespace_name`・`k8s_pod_name`・`k8s_deployment_name` などのラベル付きで届きます。

詳しくは [モニタリング](observability.md) を参照してください。

## 10. 仕様準拠テスト

この章では、管理サーバーが仕様を守っているかを自動で確かめる様子を見せます。

「仕様準拠テスト」→「テストを実行」を押します。
Gateway が専用の検査用クライアント（独自の身元証明書）で、自分のワークロード管理 API と証明書発行サービスに本物の相互 TLS で要求を送ります。
検査は、たとえば次の領域にわたります。

- TLS と認可: TLS 1.3 だけ、名前空間外の身元証明書・不正なチェーンの拒否、403、retire
- Profile: 201/200/400/422/404、拡張の無視
- State Manifest: version、bundle null、JCS、ETag、304、406、YAML・バンドルのダイジェストとキャッシュのヘッダー、404 の problem type、削除の合図
- Status: 201/200/422/400
- 再試行: 503/429
- 証明書発行サービス: discovery、bundle、証明書の発行申請による発行・更新、不正な証明書の発行申請の拒否

画面には 45 項目の結果と、要求・応答が表示されます。詳しくは [仕様準拠テスト](conformance-testing.md) を参照してください。

## 11. ユーザーストーリー（プラントオペレーターの 1 日）

この章は、margo.org のユーザーストーリー（[margo.org/about](https://margo.org/about/#interoperability)）を、プラントオペレーターの立場で通しで見せる台本です（standalone モード）。
所要時間は、VM の起動を除いて 10 分ほどです。
各場面と仕様の関係は [ユーザーストーリーを体験する](user-stories.md) を参照してください。

次の図は、通しのシナリオの流れです。

```mermaid
flowchart TD
  a["① 2 社のアプリ<br/>アプリカタログ"] --> b["② テストラインの PoC<br/>edge-03 をゼロタッチで受け入れ"]
  b --> c["ポリシーで test-line に配る<br/>ターミナルで確かめる"]
  c --> d["③ 全工場へ展開<br/>シミュレーターで Osaka 10 台・Nagoya 6 台"]
  d --> e["site=Osaka にポリシー<br/>(1 組 4 台)"]
  e --> f["④ 段階的な更新<br/>2.1.0 → 2.2.0"]
  f --> g["⑤ シングルペイン<br/>拠点ごとの状態"]
  g --> h["更新の時期を拠点ごとに<br/>拠点ごとの更新時間帯"]
  h --> i["再利用できるパターン<br/>書き出し・読み込み"]
  i --> j["後片付け<br/>デモをリセット"]
  j -. "もう一度" .-> a
```

小さく試し、広げ、まとめて運用するという物語の流れを意識して進めてください。各手順の操作と見せどころは次のとおりです。

1. 2 社のアプリ: 「アプリカタログ」で Line Monitor（Kaizen Analytics）と Vision Inspector（OptiSense Vision）を開きます（どちらも架空の会社）。ベンダー名は Application Description の `metadata.catalog.organization` から表示されることを伝えます。
2. テストラインの PoC: `deploy/70-ztp-device.sh` で edge-03 を起動します（予約なし）。「受け入れ待ちのデバイス」に `NS-EC300-...` が現れたら、名前 `edge-03`、`site=Tokyo`、`line=test-line` で「受け入れる」を押します。数十秒で、edge-03 がデバイス一覧に「ゼロタッチ」のタグ付きで現れます。通信モニターの `mis` には、受け入れ前の `403`（`device-not-claimed`）と受け入れ後の `ZTP` のイベントが並びます。
3. 続けて「フリート」→「ポリシーを作成」で、対象のライン `test-line`、アプリ Hello World 1.1.0（または Line Monitor）、一度に更新する台数 1 を選び、「保存して展開」を押します。edge-03 にデプロイが作られ、「ターミナル」で `curl` するとアプリが応答します。
4. 全工場へ展開: 「軽量シミュレーター（規模の体験）」で、`site=Osaka`・`line=line-2` を 10 台、`site=Nagoya`・`line=line-1` を 6 台、「購入して電源を入れる」を押します。模擬デバイスは自分で登録し、「拠点ごとの状態」に Osaka 10 台、Nagoya 6 台が並びます。
5. 続けて「フリート」で、`site=Osaka` を対象に Line Monitor 2.1.0（Compose、一度に更新する台数 4）のポリシーを作ります。4 台ずつ順に稼働中になる様子を、ポリシーの進み具合と「デバイスごとの状態」で見せます。
6. 段階的な更新: ポリシーの「編集 / バージョンアップ」で 2.2.0 に上げます。4 台ずつ順に入れ替わります。失敗があれば自動で一時停止すること、「一時停止」「再開」で手で止められることを説明します。
7. シングルペイン: 「拠点ごとの状態（シングルペイン）」を見せます。オンライン台数、状態別のデプロイ数、動いているバージョンが一か所にまとまっています。
8. 更新の時期を拠点ごとに: 「拠点ごとの更新時間帯」で拠点 Tokyo を選び、時間帯を設定します。実機（edge-03）は、時間帯の外では State Manifest を取りに来なくなります（通信モニターで確認）。模擬デバイスはこの設定を読みません。
9. 再利用できるパターン: ポリシーの「パターンとして書き出す」を押し、書き出した内容を「デプロイパターンの読み込み」に貼って「読み込む」を押します。ポリシーが一時停止の状態で作られることを見せます。
10. 後片付け: 右上の「デモをリセット」を押します。ポリシーとデプロイを消し、模擬デバイスを削除し、edge-03 を「受け入れ待ち」に戻します。手順 1 からもう一度始められます。
