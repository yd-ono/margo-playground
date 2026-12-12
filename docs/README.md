**日本語** | [English](README.en.md)

# Margo Playground ドキュメント

Margo Playground は、Margo 仕様に沿ってエッジのアプリケーションを管理するデモ環境です。
アプリの公開からデバイスへのインストールまでを一通り体験しながら、仕様の流れを学べます。

この文書は、すべての文書への入口です。
2 つのモードの違いを押さえたうえで、目的に合った文書へ進んでください。

## 2 つのモードの位置付け

このデモには、目的の違う 2 つのモードがあります。

standalone モード（既定）は、Margo 仕様を完全に再現するリファレンス構成です。
管理サーバー（Workload Fleet Manager）とデバイスの Margo 管理クライアントは、Margo のワークロード管理 API（Workload Management API）、証明書発行サービス（Margo Identity Service）、Application Registry だけでつながります。アプリはクライアント自身がインストールします。
仕様そのものを学びたい、確かめたいときに向いています。

flightctl モードは、既存のソフトウェア（flightctl）を Margo 仕様に準拠させる構成です。
Margo Gateway が上位に立ち、その下で flightctl サーバーと flightctl エージェントが動きます。
デバイスに Margo 管理クライアントはなく、Gateway の flightctl アダプターがその役割を務めます。
既存の管理基盤に Margo を載せる方法を見せたいときに向いています。

次の図は、同じ Gateway の下で 2 つのモードがどう分かれるかを示したものです。

```mermaid
flowchart TB
  UI["アプリカタログ UI"] --> GW["Margo Gateway"]
  GW -->|"standalone<br/>ワークロード管理 API（相互 TLS）"| CL["デバイスの<br/>Margo 管理クライアント"]
  GW -->|"flightctl<br/>flightctl アダプター"| FS["flightctl サーバー"]
  FS --> AG["デバイスの<br/>flightctl エージェント"]
```

UI と Gateway は共通で、その先だけが入れ替わることがわかります。

詳しくは [はじめに](user/introduction.md#2-つのモード) を、設計の経緯は [設計提案 001](developer/enhancements/mep-001-standalone-mode.md) と [設計提案 002](developer/enhancements/mep-002-flightctl-adapter.md) を参照してください。

## 目的別の読み方

どの文書から読めばよいかは、何をしたいかで決まります。
次の図は、目的ごとの入口を示したものです。

```mermaid
flowchart LR
  S(["はじめに<br/>Margo の基本と全体像"]) --> Q{"何をしたいか"}
  Q -->|"動かしたい"| I["インストール<br/>準備 → 構築 → デバイス"]
  Q -->|"操作したい"| U["使い方<br/>UI・デプロイ・フリート"]
  Q -->|"アプリを作りたい"| B["アプリの作り方<br/>Application Package"]
  Q -->|"値や API を調べたい"| R["リファレンス"]
  Q -->|"改修したい"| D["開発者向け<br/>アーキテクチャ・設計提案"]
  I --> U
```

どの目的でも、最初に「はじめに」を読んでおくと、ほかの文書の用語がすっと入ってきます。

## 利用者向け（docs/user）

利用者向けの文書は、デモの構築・操作・アプリの作り方・リファレンスです。入口は [user/README.md](user/README.md) です。

最初に読むのは [はじめに](user/introduction.md) です。Margo の基本概念と、このデモの全体像を説明しています。
動かすための手順は [インストール](user/README.md#インストール) にまとまっています。ホストの準備、2 つのモード（standalone / flightctl）の構築、切り替えと削除です。

日々の操作は [使い方](user/README.md#使い方) にあります。
UI の操作、カタログ、デバイス、ゼロタッチ登録、フリート、デプロイ、証明書、モニタリング、ターミナルを扱います。
なかでも [ユーザーストーリーを体験する](user/using/user-stories.md) は、[margo.org のユーザーストーリー](https://margo.org/about/#interoperability)の各場面と、このデモの操作を対応付けた文書です。

自分のアプリを作るときは [アプリの作り方](user/building/building-application-packages.md) で、Application Package・Compose Archive・Helm chart の作り方を確かめてください。
API、コマンド、設定、状態とエラーコード、仕様との対応表は [リファレンス](user/README.md#リファレンス) にあります。

## 開発者向け（docs/developer）

開発者向けの文書は、ソースの構成、ビルド、テスト、内部設計です。入口は [developer/README.md](developer/README.md) です。

全体の作りを知るには、まず [全体のアーキテクチャ](developer/architecture/architecture.md) と [デプロイのモード](developer/architecture/deployment-modes.md) を読んでください。
部品ごとの設計は、[Gateway](developer/architecture/gateway.md)、[管理クライアント](developer/architecture/wfm-client.md)、[ID と信頼](developer/architecture/identity-and-trust.md)、[リモートターミナル](developer/architecture/remote-terminal.md)、[UI](developer/architecture/ui.md)、[ゼロタッチ登録とフリート管理](developer/architecture/zero-touch-and-fleet.md) にあります。

設計上の大きな判断は、設計提案（Margo Playground Enhancement Proposal）として残しています。

- [設計提案 001: standalone モードを既定にする](developer/enhancements/mep-001-standalone-mode.md)
- [設計提案 002: flightctl モードを flightctl アダプター方式にする](developer/enhancements/mep-002-flightctl-adapter.md)
- [設計提案 003: ユーザーストーリーを体験できるようにする（ゼロタッチ登録とフリート管理）](developer/enhancements/mep-003-user-stories-ztp-fleet.md)

