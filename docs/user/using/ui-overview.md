**日本語** | [English](ui-overview.en.md)

# UI の概要

この文書は、Margo Playground の UI をはじめて開く人のための案内です。
画面がどう並んでいるかを、実際の作業の流れに沿って紹介します。あわせて、どの画面からでも使える共通の操作（言語の切り替え、仕様ツアー、通信モニター、デモのリセット）も説明します。

読み終えると、やりたいことがどの画面でできるかがわかり、迷わずに操作を始められるようになります。
UI は、ブラウザで `http://<ホストのアドレス>:8800` を開くと表示されます。

## 最初に開く画面

UI を開くと、まず「ホーム」が表示されます。
はじめての方は、ここにある「はじめての方へ — 4 つのステップ」から始めてください。「アプリを選ぶ」「デバイスを登録する」「デプロイする」「結果を確かめる」の 4 つを順にたどると、Margo の基本の流れをひととおり体験できます。

ホームには、デバイスとデプロイの要約と、クリックできる「システム構成」の図もあります。図の箱をクリックすると、その部品を扱う画面へ移動します。

仕様を体系的に学びたい方は、「Margo 仕様ツアー」から始める方法もあります。
ツアーには、ユーザーストーリー（11 項目）と仕様の全領域（29 項目）、合わせて 40 項目が並んでいます。
各項目の「体験する」を押すと、該当する画面へ移動します。進み具合はブラウザに保存されるので、途中でやめても続きから再開できます（[ユーザーストーリーを体験する](user-stories.md)）。

どの画面でも、青い枠の「Margo 仕様ではこう決まっています」に、その画面の操作が仕様のどこに当たるかが書いてあります。
操作に迷ったら、まずこの枠を読んでください。

## 画面の地図

左のメニューは、「はじめに」「アプリケーション」「デバイス管理」「Margo プラットフォーム」の 4 つのグループに分かれています。
URL はハッシュ（`#/...`）で表されるので、よく使う画面はブックマークできます。

次の図は、メニューの全画面と、作業の流れでつながる画面どうしの関係を描いたものです。

```mermaid
flowchart LR
  subgraph G1["はじめに"]
    home["ホーム<br/>#/"]
    tour["Margo 仕様ツアー<br/>#/tour"]
  end
  subgraph G2["アプリケーション"]
    cat["アプリカタログ<br/>#/catalog"]
    dep["デプロイメント<br/>#/deployments"]
  end
  subgraph G3["デバイス管理"]
    fleet["フリート<br/>#/fleet"]
    dev["デバイス<br/>#/devices"]
    ztp["ゼロタッチ登録<br/>#/onboarding"]
    term["ターミナル<br/>#/terminal"]
    obs["モニタリング<br/>#/observability"]
  end
  subgraph G4["Margo プラットフォーム"]
    reg["アプリのレジストリ<br/>#/registry"]
    idt["証明書と信頼<br/>#/identity"]
    pg["API プレイグラウンド<br/>#/playground"]
    mon["通信モニター<br/>#/monitor"]
    conf["仕様準拠テスト<br/>#/conformance"]
    set["管理サーバーの設定<br/>#/settings"]
  end
  reg -- "管理サーバーに登録" --> cat
  cat -- "デプロイする" --> dep
  dep -- "デバイスで動作を確かめる" --> term
  ztp -- "受け入れる" --> dev
  fleet -- "ポリシーで配る" --> dep
  dev -- "ターミナルを開く" --> term
```

矢印をたどると、アプリが開発者の手を離れてからデバイスで動くまでの道筋が見えます。
以下では、この道筋に沿って画面を順に紹介します。

### アプリを用意する

アプリの旅は「アプリのレジストリ」（`#/registry`）から始まります。
ここでは、OCI レジストリの中身を見たり、アプリ開発者の立場でパッケージを公開したりできます。公開されたリポジトリを管理サーバーに登録すると、アプリがカタログに加わります。

登録したアプリは「アプリカタログ」（`#/catalog`）に並びます。
アプリの詳細では、内容、設定項目、動かせるデバイスの条件を確かめられます。そこからデプロイのウィザードを開き、どのデバイスに入れるかを決めます。
詳しくは [アプリカタログを管理する](managing-catalog.md) を参照してください。

### デバイスをそろえる

アプリを届けるには、届け先のデバイスが管理サーバーに登録されている必要があります。

「デバイス」（`#/devices`）は、管理しているデバイスの一覧です。
デバイスの登録、ラベルの編集、Profile の確認、デバイスごとの設定、配下の機器、証明書の状態を扱います（[デバイスを管理する](managing-devices.md)）。

電源を入れるだけでデバイスを加えたいときは、「ゼロタッチ登録」（`#/onboarding`）を使います。
信頼するメーカーの設定、受け入れ待ちのデバイス、受け入れ予約、そして standalone モードで使えるデバイスシミュレーターがここにあります（[ゼロタッチ登録でデバイスを加える](zero-touch-onboarding.md)）。

デバイスどうしの通信を守る証明書は、「証明書と信頼」（`#/identity`）で管理します。
トラストドメイン、CA、証明書の取得方式を確かめられ、ルート CA の切り替えもここで行います（[証明書と信頼を管理する](managing-identity.md)）。

### アプリを届けて確かめる

デプロイしたアプリは、「デプロイメント」（`#/deployments`）に並びます。
一覧から詳細を開くと、デバイスが報告した状態を確かめられます。設定の変更、アップグレード、削除もここで行います（[アプリをデプロイする](deploying-applications.md)）。

たくさんのデバイスにまとめて届けたいときは、「フリート」（`#/fleet`）を使います。
拠点ごとの状態を一覧でき、ポリシーによる一括配布や段階的な更新ができます。拠点ごとの更新時間帯とデプロイパターンもここで設定します（[フリートを管理する](managing-fleets.md)）。

アプリが本当に動いているかは、「ターミナル」（`#/terminal`）で確かめます。
ブラウザからデバイスにログインし、コンテナの状態やログを見られます（[ターミナルでデバイスを確かめる](terminal.md)）。

動き続けるアプリの様子は、「モニタリング」（`#/observability`）で見ます。
デバイスごとにデータ送信を許可すると、メトリクスがグラフで表示されます（[モニタリング](observability.md)）。

### 仕様を深く確かめる

残りの画面は、Margo の通信そのものを観察し、試すためのものです。

「API プレイグラウンド」（`#/playground`）では、ワークロード管理 API に相互 TLS の本物の要求を送り、応答を確かめられます（[API プレイグラウンド](api-playground.md)）。

「通信モニター」（`#/monitor`）は、管理サーバーを通る通信をチャネル別にリアルタイムで表示します（[下の節](#通信モニター)）。

「仕様準拠テスト」（`#/conformance`）は、Gateway が仕様を守っているかを 43 項目の自動検査で確かめます（[仕様準拠テスト](conformance-testing.md)）。

「管理サーバーの設定」（`#/settings`）には、仕様で決められた動きを体験するためのスイッチが並びます。
メンテナンスモード、アクセス回数の制限、登録申請の自動承認（flightctl モード）、デモのリセットがここにあります（[API プレイグラウンド](api-playground.md#再試行の挙動を試す)）。

## モードによる表示の違い

同じ UI でも、インストールしたモードによって見え方が少し変わります。
UI は起動時に `GET /wfm/v1/info` でモードを読み、説明文、構成図、表示するタブを切り替えます。

standalone モードは、Margo 仕様を完全に再現するリファレンス構成です。
flightctl モードは、既存のソフトウェア（flightctl）を Margo 仕様に準拠させる構成で、デバイスに Margo 管理クライアントはありません。
表示の違いは、ほとんどがこの「デバイスに Margo クライアントがいるかどうか」から生まれます。

いちばん目に付くのは、デバイスの加え方です。
standalone モードでは「デバイスを登録」でデバイスを加えます。flightctl モードでは、「登録申請」に届いた申請を「承認」します。このとき役割は選べません。

デプロイ詳細のタブも違います。
standalone モードでは「デバイスでのインストール」タブが表示されます。flightctl モードでは代わりに「裏側の flightctl での表現」タブが表示され、flightctl から Margo への状態の対応表も見られます。

デバイス詳細の「証明書」「確認の間隔と停止時間」「配下の機器」タブは、standalone モードでだけ表示されます。
flightctl モードでは、デバイスに Margo クライアントがないため表示されません。

同じ理由で、flightctl モードでは「ゼロタッチ登録」画面が使えません。代わりに、flightctl の登録申請と自動承認を使う旨の案内が表示されます。
フリートの拠点ごとの更新時間帯も、standalone モードでだけ使えます。

ホームの説明と構成図も、モードに合わせて変わります。
standalone モードでは Margo だけで動かす構成を、flightctl モードでは Margo Gateway が上位に立ち、その下に flightctl のサーバーとエージェントがいる構成を描きます。

## 言語と表記

表示の言語は、既定では日本語です。右上の「日本語」「EN」で英語に切り替えられます。

画面の部品には Red Hat Design System（RHDS）を使っています。
フォントは Red Hat Display / Text / Mono で、日本語には Noto Sans JP を使います。
管理サーバーが英語で返す配置判定の理由も、UI が日本語に訳して表示します。

仕様の専門用語は、なるべく平易な言葉に言い換えています。
次の表は、仕様の用語と UI での言い方の対応です。仕様書と画面を見比べるときに使ってください。

| 仕様の用語 | UI での言い方 | 仕様の該当箇所 |
|---|---|---|
| desired state / ApplicationDeployment | 指示書 / デプロイ指示書 | [Desired State](https://docs.margo.org/specification/margo-management-interface/desired-state/#applicationdeployment-yaml-definition) |
| State Manifest | 指示書一覧（State Manifest） | [Endpoints: State Manifest](https://docs.margo.org/specification/margo-management-interface/desired-state/#endpoints-state-manifest) |
| trust anchor | ルート CA | [Trust Anchor Rotation Playbook](https://docs.margo.org/specification/identity/identity-lifecycle/#trust-anchor-rotation-playbook) |
| placement constraints | 動かせるデバイスの条件 | [PlacementConstraints Attributes](https://docs.margo.org/specification/applications/application-description/#placementconstraints-attributes) |
| deployment profile | インストール方法 | [DeploymentProfile Attributes](https://docs.margo.org/specification/applications/application-description/#deploymentprofile-attributes) |
| Extended device downtime | 確認の間隔と停止時間 | [Extended Device Downtime](https://docs.margo.org/specification/margo-management-interface/api-requirements-and-security/#extended-device-downtime) |

## 通信モニター

Margo の理解を深めるうえで、もっとも役に立つのが「通信モニター」です。
画面の操作の裏で、デバイスと管理サーバーが実際に何をやり取りしているかが見えるからです。

通信モニターは、管理サーバーを通るすべての通信とイベントを時系列で表示します。行をクリックすると、要求と応答の本文、ヘッダーも確認できます。
流れが速すぎるときは「一時停止」で表示を止め、「再開」で戻します。

通信は、出どころによって 5 つのチャネルに分かれます。次の図は、それぞれのチャネルがどこからどこへの通信かを描いたものです。

```mermaid
flowchart LR
  dev["デバイスの<br/>管理クライアント"] -- "margo-wm<br/>(ワークロード管理 API・相互 TLS)" --> gw["Margo Gateway"]
  dev -- "mis<br/>(接続情報・CA 一覧・証明書)" --> gw
  gw -- "registry<br/>(OCI)" --> reg["アプリのレジストリ"]
  gw -- "flightctl<br/>(flightctl モードのみ)" --> fc["flightctl サーバー"]
  gw -. "gateway<br/>(内部の出来事)" .-> gw
```

`margo-wm` は、デバイスの管理クライアントと管理サーバーの通信（ワークロード管理 API、相互 TLS）です。
ただし flightctl モードでは、デバイスからのワークロード管理 API 通信はありません。API プレイグラウンド、仕様準拠テスト、外部のクライアントの通信だけが流れます。

`mis` には、接続情報（discovery）、信頼する CA の一覧（bundle）、証明書の発行が流れます。
`registry` は、OCI レジストリとの通信です。

`flightctl` は flightctl モードだけのチャネルです。flightctl への指示と、flightctl アダプターによる Profile・状態の導出（`ADAPT`）が流れます。
`gateway` には、ゲートウェイ内部の出来事（ターミナルの接続、デモのリセットなど）が記録されます。

イベントの詳しい一覧は [イベント（通信モニター）](../references/events.md) を参照してください。

## デモをリセットする

いろいろ試したあとで、最初の状態からやり直したくなることがあります。そのときは、右上の「デモをリセット」を押します。
同じボタンは「管理サーバーの設定」画面にもあります。確認の画面で「やり直す」を押すと、リセットが始まります。

リセットで消えるのは、デモの途中で行った操作の結果です。

- すべてのデプロイを削除します。デバイス上のアプリも削除されます。
- フリートのポリシーを削除します。ポリシーが作ったデプロイも消えます。
- ゼロタッチ登録したデバイスを削除します。模擬デバイスはすぐに消えます。実機（edge-03 など）は、アプリを削除し終えてから登録と受け入れ予約を消します（最長 3 分）。
- デバイスごとの設定（確認の間隔・停止時間・配下の機器・データ送信）を初期値に戻します。
- 通信を停止したデバイスの通信を再開します。
- メンテナンスモードとアクセス回数の制限をオフにし、通信モニターを空にします。
- API プレイグラウンドの仮想デバイスを削除します。

確認の画面には、2 つの選択肢があります。
「仕様ツアーのチェックも消す」は既定でオンで、ツアーの進み具合を消します。
「アプリカタログも空にする」を選んだときだけ、カタログも空にします。レジストリからの登録から始めたいときに使います。

一方で、ゼロタッチ登録以外のデバイスの登録とラベルは残ります。証明書（ルート CA）と、信頼するメーカーの設定も残ります。
デバイスを登録し直したり、証明書を配り直したりせずに、すぐにデモを始め直せるようにするためです。

ゼロタッチ登録した実機は、外されたあと、自分で工場出荷時の状態に戻ります。
そのあと、「ゼロタッチ登録」画面の「受け入れ待ちのデバイス」にもう一度現れます（[デモのリセットで最初に戻す](zero-touch-onboarding.md#デモのリセットで最初に戻す)）。

API では `POST /wfm/v1/demo/reset` です。本文に `{"catalog": true}` を付けると、カタログも空にします。

## 関連する文書

- [デモシナリオ](demo-scenarios.md)
- [Gateway の管理 API（/wfm/v1）](../references/north-api.md)
- [UI の設計](../../developer/architecture/ui.md)
