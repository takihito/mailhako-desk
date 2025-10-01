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

`Connector` は、設定に応じて内部で利用するクライアントを切り替えます。

### 4.1. IMAP

- `imaplib` (Python標準ライブラリ) などのライブラリを使用します。
- 認証は `LOGIN` または `XOAUTH2` をサポートします。
- `SEARCH` コマンドで `SINCE` オプションを使い、指定期間内のメールを検索します。
- `FETCH` コマンドで `RFC822` を指定し、メール全体を取得します。

### 4.2. POP3

- `poplib` (Python標準ライブラリ) などのライブラリを使用します。
- 認証は `USER`/`PASS` または `XOAUTH2` をサポートします。
- POP3はサーバーにメールを残す設定 (`UIDL`) を前提としますが、複数端末での利用は非推奨です。
- 全メールを取得後、クライアント側で期間によるフィルタリングを行います。

### 4.3. Gmail API

- `google-api-python-client` ライブラリを使用します。
- 認証は `OAuth 2.0` を使用します (`CredentialManager` と連携)。
- `users.messages.list` エンドポイントを `q` パラメータ（例: `in:inbox after:YYYY/MM/DD`）付きで呼び出し、メールIDリストを取得します。
- `users.messages.get` エンドポイントを `format=raw` で呼び出し、メール本文を取得します。

## 5. エラーハンドリング

- ネットワークエラー、認証失敗、パースエラーなど、各ステップで発生しうる例外を適切に捕捉し、ログに記録します。
- 処理が中断された場合でも、それまでに取得したメールは保存されるようにトランザクションを管理します。
