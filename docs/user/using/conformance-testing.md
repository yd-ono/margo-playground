**日本語** | [English](conformance-testing.en.md)

# 仕様準拠テスト

この文書では、Gateway が Margo 仕様の要求を守っているかを、45 項目の自動検査で確かめる方法を説明します。

API プレイグラウンドでは要求を 1 つずつ手で試しました。仕様準拠テストは、それをまとめて自動で行うものです。
画面の操作は 1 回押すだけで、約 10 秒で結果が出ます。構築直後の確認や、設定を変えたあとの確認に使ってください。

## 実行する

UI から実行する手順は、次のとおりです。

1. UI の「仕様準拠テスト」（`#/conformance`）を開きます。
2. 「テストを実行」を押します。約 10 秒で結果が表示されます。
3. 各項目を開き、「実際に送った内容と返ってきた内容」を確かめます。

次の画面は、テストを実行して、最初の項目を開いたところです。

![仕様準拠テストの結果。テストを実行、合格の割合、開いた項目に番号を付けている](../../images/screens/ja/conformance.png)

- ① 「テストを実行」で、すべての項目を検査します。
- ② 合格した項目の数と割合です。
- ③ 開いた項目です。合否と理由、仕様の該当箇所、実際に送った内容と返ってきた内容が表示されます。

すべての項目が合格すれば、Gateway は検査した範囲で仕様どおりに応答しています。
失敗した項目があるときは、[失敗したとき](#失敗したとき) を参照してください。

同じ検査は API でも実行できます。次の例では、合格数と項目数だけを表示します。

```bash
curl -s -X POST http://127.0.0.1:8480/wfm/v1/conformance/run | python3 -c \
  'import json,sys; r=json.load(sys.stdin); print(r["passed"], "/", r["total"])'
```

応答の `passed` は合格数、`total` は項目数です。
`results` には項目ごとの結果が並び、`id`、`area`、`title`、`spec`、`passed`、`detail`、`exchange` が入っています。

## 仕組み

検査は、テスト専用のクライアントが本物のデバイスになりきって行います。
次の図は、「テストを実行」を押してから結果が出るまでの流れを描いたものです。

```mermaid
sequenceDiagram
  autonumber
  participant U as 利用者
  participant G as Gateway
  participant P as 検査用クライアント（probe client）
  participant W as ワークロード管理 API（192.168.150.2:443）
  participant M as 証明書発行サービス（:9443）
  U->>G: 「テストを実行」
  G->>P: 検査用クライアントと身元証明書を作る
  P->>W: 相互 TLS の本物の要求（プロファイル、指示書、状態など）
  P->>M: discovery、bundle、証明書の発行
  G->>G: 応答を仕様の要求と照らし合わせる
  G->>G: 検査用のデータを片付ける
  G-->>U: 項目ごとの合否、仕様の箇所、要求と応答
```

図からわかるとおり、検査用クライアントはワークロード管理 API と証明書発行サービスの両方に、本物の相互 TLS で要求を送ります。
模擬の応答ではなく、実際の入口を通った応答を仕様と照らし合わせるので、結果を信頼できます。

検査用のデータは、検査が終わると片付けられます。実際のデバイスやデプロイには影響しません。

## 検査する領域

45 項目は、仕様の領域ごとに 7 つに分かれています。
次の表は、領域ごとの項目 ID と主な検査内容、仕様の該当箇所の一覧です。失敗した項目の ID から、何を検査しているかを引くときに使ってください。

| 領域 | 項目 | 主な内容 | 仕様の該当箇所 |
|---|---|---|---|
| 本人確認と TLS | tls-1〜5、authz-1〜2 | TLS 1.3 のみ、証明書なし・名前空間外・不正なチェーンの拒否、管理サーバーの SPIFFE ID、受け入れリスト外と retire の 403 | [Minimum TLS Baseline](https://docs.margo.org/specification/identity/tls-requirements/#minimum-tls-baseline)、[Authorization](https://docs.margo.org/specification/identity/wfm-identity-profile/#authorization) |
| プロファイル | prof-1〜9、map-1 | 201/200、400、422（キーの重複）、拡張の無視、親子の順序、子の ID の `%2F` とデコード、ID の文字、削除、mapping | [Profiles](https://docs.margo.org/specification/margo-management-interface/profiles/)、[Profile Mapping](https://docs.margo.org/specification/margo-management-interface/profile-mapping/) |
| 指示書（desired state） | ds-1〜12 | 初回のバージョンと bundle null、ヘッダー、JCS、304、406、バージョンの増加、YAML とバンドルのダイジェスト、`metadata.workloadTargetId`、404、削除の合図 | [Desired State](https://docs.margo.org/specification/margo-management-interface/desired-state/#endpoints-state-manifest) |
| 状態の報告 | st-1〜7 | 201/200、部品の網羅、状態の列挙、400、`adoptedManifestVersion` の範囲、必須の `workloadTargetId`、全体の状態 | [Deployment Status](https://docs.margo.org/specification/margo-management-interface/deployment-status/) |
| 再試行 | retry-1〜2 | 503 と 429 の `Retry-After` と再試行の指示 | [Retry Semantics](https://docs.margo.org/specification/margo-management-interface/api-requirements-and-security/#retry-semantics) |
| Trust bundle と discovery | mis-1〜2 | discovery 文書、bundle の内容と 304 | [Trust Bundle and Discovery](https://docs.margo.org/specification/identity/trust-bundle-and-discovery/) |
| 証明書の取得 | enr-1〜5 | 証明書の発行申請による発行、トークンの再利用の拒否、不正な証明書の発行申請の拒否、トークンなしの拒否、身元証明書による更新 | [証明書の発行申請による発行](https://docs.margo.org/specification/identity/credential-provisioning/#issuance-by-csr) |

全項目の一覧は [仕様準拠テストの項目](../references/conformance-checks.md) を参照してください。

## 失敗したとき

項目が失敗しても、Gateway が壊れているとは限りません。
デモのために動きを変えるスイッチが入っていると、検査の前提が崩れることがあるからです。まず次の 2 つを確かめてください。

1 つ目は、「管理サーバーの設定」のメンテナンスモードやアクセス回数の制限がオンのままになっていないかです。
オンのままだと、管理サーバーが 503 や 429 を返すため、一部の項目が失敗することがあります。オフにしてから実行し直してください。

2 つ目は、ルート CA の切り替えの途中でないかです。
切り替えの途中では、TLS の項目の結果が変わることがあります。切り替えを終えてから実行してください。

どちらにも当てはまらず理由がわからないときは、失敗した項目を開き、「実際に送った内容と返ってきた内容」で要求と応答を確かめます。
仕様の該当箇所と見比べれば、どこが食い違っているかがわかります。
