**日本語** | [English](installing-flightctl-mode.en.md)

# flightctl モードで構築する

この章では、flightctl モードでデモ環境を組み立てます。
flightctl モードは、既存のソフトウェア（flightctl）を Margo 仕様に準拠させる構成です。
Margo Gateway が上位に立ち、その下で動くサーバーとデバイスのエージェントは flightctl だけです。デバイスに Margo 管理クライアントは入りません。

このモードが示したいのは、すでに使われているフリート管理ソフトを作り替えずに、Margo の入口を被せられるということです。
そのため flightctl のソースは一切変更していません。upstream のイメージに、設定とコンテナ起動パラメータを与えているだけです。

構築は、モードを指定してスクリプトを 1 回実行し、そのあと UI でデバイスの登録申請を承認すれば終わりです。
初回は VM の作成と MicroShift の導入に時間がかかります。
Margo 仕様を完全に再現するリファレンス構成を見たい場合は、既定の [standalone モード](installing-standalone.md) を選んでください。

## flightctl モードの仕組み

手順に入る前に、できあがる構成を見ておきます。
次の図は、UI から flightctl エージェントまで、指示と報告がどう流れるかを描いたものです。

```mermaid
flowchart LR
  UI["アプリカタログ UI"] --> GW
  subgraph GW["Margo Gateway（SOUTHBOUND=flightctl）"]
    AD["flightctl アダプター"]
  end
  AD -->|"指示書 → デバイス設定<br/>部品ごとに m-ID-部品名 のアプリ"| FS["flightctl サーバー"]
  FS -->|"status.systemInfo → Profile<br/>アプリの状態 → Deployment Status"| AD
  FS <--> AG["flightctl エージェント<br/>（デバイス）"]
  AG --> WL["アプリ（Compose / Helm）"]
  AG --> OC["OTEL コレクター<br/>margo-otel-collector"]
```

鍵になるのは、Gateway の中にある flightctl アダプターです。
Gateway は環境変数 `SOUTHBOUND=flightctl` で起動し、このアダプターが、各デバイスの管理クライアント（Workload Fleet Manager Client）の役割を代わりに務めます。
デバイス側で動くのは flightctl エージェント（`references/flightctl` と同じコミットの COPR ビルド）だけです。

アダプターの仕事は、Margo の言葉と flightctl の言葉を行き来させる翻訳です。

まず、flightctl エージェントが報告するデバイス情報（`status.systemInfo`）から、Margo の [Profile](https://docs.margo.org/specification/margo-management-interface/profiles/) を作ります。

次に、Margo の指示書（[ApplicationDeployment](https://docs.margo.org/specification/margo-management-interface/desired-state/#applicationdeployment-yaml-definition)）を flightctl のデバイス設定に変換します。
各コンポーネントは、`m-<デプロイ ID の先頭 8 文字>-<部品名>` という名前の flightctl アプリになります。

さらに、flightctl のアプリの状態を、Margo の [Deployment Status](https://docs.margo.org/specification/margo-management-interface/deployment-status/) に変換して記録します。
状態の対応は [デプロイの状態](../references/deployment-statuses.md#flightctl-モードでの状態の対応) にまとめてあります。

アプリ以外に flightctl で配るのは、デバイス所有者の部品だけです。
具体的には、OTEL コレクター（compose アプリ `margo-otel-collector`）とその設定です。
Kubernetes（MicroShift）のデバイスには、これに加えてクラスタ内のコレクター（Helm アプリ `margo-otel-k8s`）を配ります。

デバイスの身元と通信の保護も、flightctl に任せます。
デバイスに Margo の身元証明書（SPIFFE Verifiable Identity Document）や登録トークンは配りません。登録時の証明書と相互 TLS という flightctl の仕組みが、その役目を担います。

flightctl 本体には、upstream のイメージ `quay.io/flightctl/*-el9:1.5.0-main-120-g21e74d5bb` を使います。
設計の詳細は [flightctl アダプターの設計提案](../../developer/enhancements/mep-002-flightctl-adapter.md) を参照してください。

## 前提条件

構築を始める前に、次の 2 点を確かめてください。

- [インストールの準備](preparing-installation.md) の要件を満たしていること。flightctl モードでは `helm` も必須です。
- standalone モードがインストールされていないこと。入っている場合は、先に `deploy/uninstall.sh` を実行します。

2 つのモードは同時には入れられません。モードが混在すると、デバイスに 2 種類の管理ソフトが入ってしまうからです。

## 手順

ここからが本番です。構築、承認、確認の 3 つの手順で進めます。

1. モードを指定して、構築スクリプトを実行します。

   ```bash
   cd margo-playground   # リポジトリを取得したディレクトリ
   MARGO_MODE=flightctl deploy/up.sh
   ```

   次の図は、スクリプトが実行する段階を順に描いたものです。standalone モードと違う段階に ★ を付けています。

   ```mermaid
   flowchart TB
     S1["1. 10-networks.sh<br/>ネットワーク、ファイアウォール"] --> S2["★ 2. 20-flightctl.sh<br/>flightctl のコントロールプレーン"]
     S2 --> S3["3. 30-margo.sh<br/>Margo 層（Gateway は flightctl アダプター付き）"]
     S3 --> S4["4. .state/mode に flightctl を記録"]
     S4 --> S5["★ 5. 50-edge-vms.sh<br/>VM 作成、flightctl エージェントと登録用の設定"]
     S5 --> S6(["UI で登録申請を承認"])
   ```

   違いは 3 つです。
   まず、`20-flightctl.sh` が flightctl のコントロールプレーン（api、worker、delta-worker、periodic、データベース、KV ストア）を起動します。
   次に、`50-edge-vms.sh` が各 VM に flightctl エージェントと登録用の設定を入れます。すでにある VM は登録し直します。このとき、デバイス所有者の設定として、エージェントの報告内容も足します（[次の節](#flightctl-エージェントの設定デバイス所有者)）。
   最後に、standalone モードで使う `60-standalone-devices.sh` は実行されません。

   途中で「The ... mode is installed. Run deploy/uninstall.sh first」と表示されて止まったときは、standalone モードが入っています。
   [モードの切り替えとアンインストール](switching-modes-and-uninstalling.md) に従って片付けてから、もう一度実行してください。

2. UI（`http://<ホストのアドレス>:8800`）を開き、「デバイス」画面の「承認待ちの登録申請」で、各デバイスを「承認」します。

   flightctl エージェントは、起動すると flightctl サーバーに登録申請を出します。それを人が認めるのがこの手順です。
   承認するときに、管理クライアント ID（Margo の中でのデバイスの名前）を指定します。
   役割は常に device です。see-thru gateway は standalone モードでしか使えないためです。

   次の画面は、3 台の VM から登録申請が届いた「デバイス」画面です。

   ![承認待ちの登録申請の一覧。届いた申請、クライアント ID、承認、拒否に番号を付けている](../../images/screens/ja/flightctl-enrollment.png)

   - ① 届いた登録申請です。flightctl のデバイス名、届いてからの時間、申請に付いたラベル、OS と CPU が表示されます。
   - ② クライアント ID です。構築スクリプトが付けた名前（ラベル `margo.org/provisioned-name`）が入っています。書き換えることもできます。
   - ③ 「承認」を押すと、デバイスが管理対象に加わります。
   - ④ 「拒否」を押すと、申請を断ります。

   毎回の承認を省きたいときは、「管理サーバーの設定」の「登録申請の自動承認」を有効にします。

3. 承認したら、デバイスの Profile が表示されるまで待ちます。

   flightctl アダプターは 10 秒ごとに flightctl のデバイス情報を読み、Profile を作ります。
   Profile が表示されれば準備完了です。
   しばらく待っても Profile ができないときは、[トラブルシューティング](../using/troubleshooting.md) のデバイスの節を参照してください。

次の図は、手順 2 と 3 の裏で起きているやり取りを描いたものです。

```mermaid
sequenceDiagram
  participant AG as flightctl エージェント
  participant FS as flightctl サーバー
  participant AD as flightctl アダプター（Gateway）
  participant Op as 運用者（UI）
  AG->>FS: 登録申請（EnrollmentRequest）
  Op->>AD: 申請を承認し、管理クライアント ID を指定
  AD->>FS: 承認
  loop 10 秒ごと
    AD->>FS: デバイス情報（status.systemInfo）を読む
    AD->>AD: Margo の Profile を作る
  end
```

運用者が承認を伝える相手は、flightctl サーバーではなくアダプターです。アダプターが flightctl に承認を取り次ぎ、そのあとは定期的に情報を読みに行きます。

## flightctl エージェントの設定（デバイス所有者）

Margo の Profile を作るには、CPU コア数、メモリ、空き容量などの情報が必要です。
ところが、flightctl エージェントは標準のままでは、そのすべてを報告しません。

そこで `50-edge-vms.sh` は、各 VM のエージェントに次の 3 つのファイルを置きます。
flightctl のソースには手を入れず、エージェントが持つ設定の仕組みだけを使っています。

- `/etc/flightctl/conf.d/50-margo-system-info.yaml`: 報告するシステム情報の一覧です。`cpuCores`、`cpuProcessors`、`cpuModel`、`memoryTotalKb`、`biosVendor`、`productName`、`netIpDefault` などを並べます。
- `/usr/lib/flightctl/custom-info.d/margoStorageAvailableGiB`: `/var` の空き容量（GiB）を返すスクリプトです。
- `/usr/lib/flightctl/custom-info.d/margoMemoryAvailableGiB`: 使えるメモリ（GiB）を返すスクリプトです。

新しい VM には作成時に置きます。すでに登録されている VM には、`50-edge-vms.sh` を実行したときに置きます。
`deploy/uninstall.sh` を実行すると、これらのファイルは消えます。

## 確認

コマンドラインからも、構築結果を確かめられます。
1 行目で Gateway のモードを、2 行目で flightctl に登録されたデバイスを確認します。

```bash
curl -s http://127.0.0.1:8480/wfm/v1/info          # "mode": "flightctl"
tools/fctl-api.sh GET /api/v1/devices              # flightctl に登録されたデバイス
```

1 行目の結果に `"mode": "flightctl"` が含まれ、2 行目に VM の台数分のデバイスが並べば正常です。

## flightctl モードでだけ使える機能

flightctl の仕組みを借りているからこそ使える機能が、3 つあります。

1 つ目は、登録申請の承認と拒否、そして自動承認です。

2 つ目は、ターミナルです。flightctl のリモートコンソールを使うため、NAT の内側にあるデバイスにも届きます。

3 つ目は、デプロイ詳細の「裏側の flightctl での表現」タブです。
生成された flightctl アプリ、エージェントの状態、flightctl から Margo への状態の対応表を見られます。Margo の指示書が flightctl の中でどう表されたかを、直接確かめられます。

## flightctl モードの制約

既存のソフトウェアの上に Margo を被せる以上、flightctl の性質から来る制約もあります。

もっとも影響が大きいのは、1 台のデバイスの設定がまとめて適用されることです。
起動できないアプリが 1 つあると、そのデバイスへの以降の変更もロールバックされます。
この巻き添えを避けるため、Gateway は、同じデバイスで同じホストポートを使うデプロイを事前に拒否します（409）。

Compose の部品の順序待ち（`wait`）は、flightctl の動きに依存します。
Compose Archive の補助ファイルは、デバイスの設定配信で `/var/lib/margo/components/<app>/` に置きます。

配置制約を満たさないデバイスに強制でデプロイした場合、アダプターは指示を flightctl に渡さずに保留します。
そして `PLACEMENT_CONSTRAINTS_NOT_SATISFIED` の失敗として報告します。

### standalone モードだけで使える機能

次の機能は、デバイスに Margo 管理クライアントがいることを前提にしています。そのため、flightctl モードでは使えません。

- [see-thru gateway](https://docs.margo.org/specification/margo-management-interface/profiles/#see-thru-gateways) と配下の機器（子のワークロードターゲット）。子のターゲットは作られないので、子のターゲットを指定した新しいデプロイは 404 で断られます。すでにある子のターゲット宛てのデプロイは flightctl に渡さず、失敗として報告します。
- ポーリング間隔・時間帯・停止時間（[Extended Workload Fleet Manager Client Downtime](https://docs.margo.org/specification/margo-management-interface/api-requirements-and-security/#extended-wfm-client-downtime)）の設定。flightctl エージェントは、自分の更新方針に従います。
- デバイス用の Margo の身元証明書の発行・更新・取得方式の切り替え・再登録。これらの操作は 409 を返します。

詳しくは [Margo 仕様要件と実装の対応](../references/spec-compliance.md#既知の制約デモ環境としての割り切り) を参照してください。
