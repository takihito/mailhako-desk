# メール取得処理設計

このドキュメントは、`mailhako-desk` のメール取得処理に関する詳細設計を定義します。

## 1. 概要

メール取得処理は、`pull` コマンドによって起動されます。
設定ファイルに基づき、指定されたメールサーバー（IMAP, POP3, Gmail API）に接続し、メールを取得してローカルに保存します。

## 2. コンポーネント

メール取得処理は、以下の主要コンポーネントで構成されます。

- **Fetcher**: 取得処理全体を管理するコントローラー。
- **Connector**: 各プロトコル（IMAP, POP3, Gmail API）の接続と認証を管理する。
- **Processor**: 取得したメールを解析し、DBとファイルシステムに保存する。
- **CredentialManager**: 認証情報（トークンなど）を安全に管理する。

## 3. 処理シーケンス

```mermaid
sequenceDiagram
    participant User
    participant CLI
    participant Fetcher
    participant Connector
    participant CredentialManager
    participant MailServer
    participant Processor
    participant DB
    participant FileSystem

    User->>CLI: `mailhako-desk pull --ago 30d`
    CLI->>Fetcher: start(ago="30d")
    Fetcher->>CredentialManager: getCredentials()
    CredentialManager-->>Fetcher: credentials
    Fetcher->>Connector: connect(credentials)
    Connector->>MailServer: 接続・認証
    MailServer-->>Connector: 接続成功
    Connector-->>Fetcher: connection
    Fetcher->>Connector: getMailIDs(since="...")
    Connector->>MailServer: メールIDリストを検索
    MailServer-->>Connector: mailIDs
    Connector-->>Fetcher: mailIDs
    Fetcher->>Processor: filterNewMails(mailIDs)
    Processor->>DB: 既存IDを検索
    DB-->>Processor: 既存IDリスト
    Processor-->>Fetcher: newMailIDs
    loop 各newMailID
        Fetcher->>Connector: getMail(mailID)
        Connector->>MailServer: メール本文を取得
        MailServer-->>Connector: rawMail
        Connector-->>Fetcher: rawMail
        Fetcher->>Processor: save(rawMail)
        Processor->>Processor: メタ情報と本文をパース
        Processor->>DB: saveMetadata(metadata)
        DB-->>Processor: 保存成功
        Processor->>FileSystem: saveBody(body)
        FileSystem-->>Processor: 保存成功
    end
    Fetcher->>CLI: 処理結果（取得件数）を報告
    CLI->>User: 「XX件のメールを取得しました」
```

## 4. プロトコル別実装

`Connector` は、設定に応じて内部で利用するクライアントを切り替えます。`config.yaml` 内で

- `gmail.clientId` などの Gmail 設定が有効な場合は Gmail API コネクタ
- `imap.server` が指定されている場合は IMAP コネクタ

の順に選択されます。

### 4.1. IMAP

- `github.com/emersion/go-imap`/`client` を用いて接続します。
- 認証は `LOGIN`（ユーザー名／パスワード）と `XOAUTH2`（OAuth 2.0 アクセストークン）をサポートします。
  - XOAUTH2 ではリフレッシュトークンからアクセストークンを取得し、`AUTHENTICATE XOAUTH2` を実行します。
  - パスワード認証を利用する場合はアプリパスワード等の利用を推奨します。
- `SEARCH` コマンドで `SINCE` オプションを使い、指定期間内のメールを検索します。
- `FETCH` コマンド（`RFC822`）でメール全体を取得し、Message-ID と本文を抽出します。
- 指定されたメールボックス（既定は `INBOX`）単位で取得を行います。

### 4.2. Gmail API

- `google.golang.org/api/gmail/v1` ライブラリを使用します。
- 認証は `OAuth 2.0` を使用します (`CredentialManager` と連携)。
- `users.messages.list` エンドポイントを `q` パラメータ（例: `in:inbox after:YYYY/MM/DD`）付きで呼び出し、メールIDリストを取得します。
- `users.messages.get` エンドポイントを `format=raw` で呼び出し、メール本文を取得します。

## 5. エラーハンドリング

- ネットワークエラー、認証失敗、パースエラーなど、各ステップで発生しうる例外を適切に捕捉し、ログに記録します。
- 処理が中断された場合でも、それまでに取得したメールは保存されるようにトランザクションを管理します。

## 6. 高度な仕様

### 6.1. 取得サイクル

- **基本動作**: メールの取得は、ユーザーが `mailhako-desk pull` コマンドを実行した際に手動で行われます。
- **自動実行**: 本アプリケーション自体はデーモン機能やスケジューリング機能を持ちません。定期的な自動実行が必要な場合は、`cron` (Linux/macOS) やタスクスケジューラ (Windows) などのOS標準の機能を利用して、`pull` コマンドを呼び出すことを想定しています。

  ```bash
  # 例: 毎時0分にメールを取得するcron設定
  0 * * * * /path/to/mailhako-desk pull --ago 1h >> /var/log/mailhako-desk.log 2>&1
  ```

### 6.2. 並列度

- **デフォルト**: 並列実行数は `1` です。処理はシングルスレッドで順次実行されます。
- **並列実行**: 複数のメールアカウントを設定している場合、設定ファイルで並列数を `2` 以上に指定することで、アカウントごとに並列でメール取得処理を実行できます。
  - `config.yaml` で `concurrency: 4` のように指定します。
- **制限**: サーバーへの過剰な負荷を避けるため、単一アカウント内での複数接続による並列取得は行いません。並列処理は、あくまで異なるアカウント間での処理を同時に進めるために使用します。

### 6.3. 再実行ポリシー

- **目的**: ネットワークの一時的な切断や、メールサーバーの一時的なエラーからの自動復旧を目指します。
- **アルゴリズム**: 指数バックオフ（Exponential Backoff with Jitter）を用いたリトライ処理を実装します。
- **対象**: メールサーバーへの接続、メールIDリストの取得、メール本文の取得など、外部リソースへのアクセス全般を対象とします。
- **設定**: 以下のパラメータを設定ファイル (`config.yaml`) で変更可能とします。
  - `retry.max_attempts`: 最大リトライ回数（デフォルト: `5`）
  - `retry.initial_delay_ms`: 初回リトライの待機時間（ミリ秒、デフォルト: `1000`）
  - `retry.max_delay_ms`: 最大待機時間（ミリ秒、デフォルト: `60000`）
  - `retry.multiplier`: 待機時間の乗数（デフォルト: `2.0`）
