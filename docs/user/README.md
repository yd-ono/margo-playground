**日本語** | [English](README.en.md)

# 利用者向けドキュメント

この文書は、Margo Playground を動かす人と使う人のための案内板です。
構築から UI の操作、アプリの作り方、リファレンスまで、どの文書に何が書いてあるかを目的別に紹介します。

はじめての人は、まず [はじめに](introduction.md) を読んでください。
Margo がなぜ生まれたのか、どんな役割と流れでアプリが届くのか、このデモで何ができるのかがわかります。

## 読む順番

次の図は、はじめての人におすすめの読み順です。

```mermaid
flowchart LR
  A["はじめに"] --> B["インストールの準備"]
  B --> C{"モード"}
  C -->|"既定"| D["standalone モードで構築"]
  C -->|"flightctl"| E["flightctl モードで構築"]
  D --> F["UI の概要"]
  E --> F
  F --> G["デプロイ・フリート・<br/>ユーザーストーリー"]
```

構築が終わったら UI の概要で画面に慣れ、そのあとは興味のある機能から読み進めてかまいません。

## インストール

この節の文書は、デモ環境の構築と後片付けの方法を説明します。

最初に [インストールの準備](installing/preparing-installation.md) で、ホストの要件、ネットワーク、ポート、共有ホストでの注意点を確かめてください。
次に、モードを選んで構築します。

既定は [standalone モードで構築する](installing/installing-standalone.md) です。Margo 仕様を完全に再現するリファレンス構成を作ります。
もう 1 つの [flightctl モードで構築する](installing/installing-flightctl-mode.md) は、既存のソフトウェア（flightctl）を Margo 仕様に準拠させる構成を作ります。
こちらは Margo Gateway が上位の層になり、デバイスでは flightctl エージェントだけが動きます。

standalone モードでは、[デバイスを準備する](installing/provisioning-devices.md) で、インストールスクリプトを使ってデバイスに Margo クライアントを入れます。
入れ方は 4 とおりあります。
[UI から登録する](installing/provisioning-devices.md#ui-から登録する)、[デモ VM にまとめて入れる](installing/provisioning-devices.md#デモ-vm-にまとめて入れる)、[手元のマシンに入れる](installing/provisioning-devices.md#手元のマシンに入れる)、[ゼロタッチ登録で加える](installing/provisioning-devices.md#ゼロタッチ登録で加える) です。

モードを切り替えたいとき、部分的または完全に削除したいとき、一時停止したいときは、[モードの切り替えとアンインストール](installing/switching-modes-and-uninstalling.md) を参照してください。
中央コレクターと Prometheus、デバイスのコレクターの設定は、[モニタリング基盤を設定する](installing/configuring-observability.md) にあります。
この 2 つは、どちらのモードにも当てはまります。

## 使い方

この節の文書は、UI と API を使った日々の操作を説明します。

まず [UI の概要](using/ui-overview.md) で、画面構成、言語、ツアー、デモのリセットを確かめてください。

アプリとデバイスを扱う基本の操作は、次の 3 つの文書にあります。
[アプリカタログを管理する](using/managing-catalog.md) は、レジストリからの登録、公開、カタログの確認を説明します。
[デバイスを管理する](using/managing-devices.md) は、登録、ラベル、Profile、確認の間隔と停止時間、配下の機器、関係の停止と再開を説明します。
[アプリをデプロイする](using/deploying-applications.md) は、配置判定、パラメータ、更新、アップグレード、削除を説明します。

たくさんのデバイスを扱うときは、2 つの文書が役に立ちます。
[ゼロタッチ登録でデバイスを加える](using/zero-touch-onboarding.md) では、メーカーが工場で入れた出荷時証明書を使い、電源を入れるだけでデバイスを登録します（standalone モード）。
[フリートを管理する](using/managing-fleets.md) は、ラベル、ポリシーによる一括配布、段階的な更新、拠点ごとの更新時間帯、デプロイパターン、デバイスシミュレーターを扱います。

証明書と運用の様子を見る文書もあります。
[証明書と信頼を管理する](using/managing-identity.md) は、証明書の取得方式、身元証明書の更新、証明書の発行申請への手動の署名、ルート CA の入れ替えを説明します。
[モニタリング](using/observability.md) は、データ送信の許可とメトリクスの確認を説明します。

仕様どおりに動いているかを自分の目で確かめるための道具は 3 つあります。
[ターミナルでデバイスを確かめる](using/terminal.md) では、ブラウザからデバイスにログインし、アプリの動きを確かめます。
[API プレイグラウンド](using/api-playground.md) では、ワークロード管理 API に相互 TLS の本物の要求を送ります。
[仕様準拠テスト](using/conformance-testing.md) は、45 項目を自動で検査します。

人に見せる、通しで体験するための文書もあります。
[ユーザーストーリーを体験する](using/user-stories.md) は、[margo.org のユーザーストーリー](https://margo.org/about/#interoperability)の各場面と、このデモの操作を対応付けます。
[デモシナリオ](using/demo-scenarios.md) は、説明や発表で使う手順の詳細です。

うまく動かないときは、[トラブルシューティング](using/troubleshooting.md) でよくある問題と対処を確かめてください。

## アプリの作り方

自分のアプリを Margo の形式で包みたいときは、[Application Package を作る](building/building-application-packages.md) を読んでください。
`margo.yaml`、Compose Archive、Helm chart の書き方と、公開と登録の手順を説明しています。

## リファレンス

この節の文書は、値や API を調べるときに引く参照資料です。

API は 2 つに分かれています。
UI が使う north API は [Gateway の管理 API（/wfm/v1）](references/north-api.md) に、デバイスと管理サーバーの間の API は [ワークロード管理 API と証明書発行サービス](references/wm-api.md) にあります。

構築と設定については、[構成要素](references/components.md) がコンポーネントの一覧と役割を、[コマンド](references/cli-commands.md) が構築スクリプトと補助ツールを、[設定](references/configuration.md) が環境変数と設定ファイルをまとめています。

動いている様子を読み解くための資料もあります。
[デプロイの状態とエラーコード](references/deployment-statuses.md) は Deployment Status の状態とエラーを、[イベント（通信モニター）](references/events.md) は通信モニターに出るイベントを、[メトリクス](references/metrics.md) は集めるメトリクスを説明します。
[仕様準拠テストの項目](references/conformance-checks.md) には、45 項目の検査内容があります。

証明書と安全性については、[証明書の構成](references/certificate-architecture.md) が CA と証明書の関係を、[セキュリティ上の注意](references/security-guidelines.md) がデモ環境で気をつけることを説明します。
最後に、[Margo 仕様要件と実装の対応](references/spec-compliance.md) では、仕様の要件ごとの実装状況を確かめられます。
