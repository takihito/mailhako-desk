# メール取得処理設計

このドキュメントは、`mailhako-desk` のメール取得処理に関する詳細設計を定義します。

## 1. 概要

メール取得処理は、`pull` コマンドによって起動されます。
設定ファイルに基づき、指定されたメールサーバー（汎用 IMAP、Outlook IMAP、Gmail API）に接続し、メールを取得してローカルに保存します。

## 2. コンポーネント

メール取得処理は、以下の主要コンポーネントで構成されます。

- **Fetcher**: 取得処理全体を管理するコントローラー。
- **Connector**: 各プロバイダ（汎用 IMAP、Outlook IMAP、Gmail API）の接続と認証を管理する。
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
    opt OAuth provider (Gmail / Outlook)
        Fetcher->>CredentialManager: getCredentials()
        CredentialManager-->>Fetcher: credentials
    end
    Fetcher->>Connector: connect(credentials/設定)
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

`Connector` は、設定に応じて内部で利用するクライアントを切り替えます。`config.yaml` 内で以下の優先順位を採用します。

1. `imap.server` が指定されている場合は汎用 IMAP コネクタ（ユーザー名＋パスワード、または IMAP OAuth2 設定）
2. `outlook.enabled: true` の場合は Outlook 専用 IMAP コネクタ（Microsoft 365 / Exchange Online）
3. 上記に該当しない場合は Gmail API コネクタ

### 4.1. IMAP

- `github.com/emersion/go-imap`/`client` を用いて接続します。
- 認証は `LOGIN`（ユーザー名／パスワード）と `XOAUTH2`（OAuth 2.0 アクセストークン）をサポートします。
  - XOAUTH2 ではリフレッシュトークンからアクセストークンを取得し、`AUTHENTICATE XOAUTH2` を実行します。
  - パスワード認証を利用する場合はアプリパスワード等の利用を推奨します。
- `SEARCH` コマンドで `SINCE` オプションを使い、指定期間内のメールを検索します。
- `FETCH` コマンド（`RFC822`）でメール全体を取得し、Message-ID と本文を抽出します。
- `fetch.markAsRead`（または `pull --read/--unread`）に応じて `FETCH BODY[]` もしくは `FETCH BODY.PEEK[]` を使い分け、必要に応じてサーバー上の既読フラグを付けたり未読のまま取得したりします。
- 指定されたメールボックス（既定は `INBOX`）単位で取得を行います。

### 4.2. Outlook IMAP (Microsoft 365)

- `internal/fetch/outlook` コネクタを使用し、`outlook.office365.com:993` へ TLS 接続します。
- 認証は `CredentialManager` から取得したアクセストークンで `AUTHENTICATE XOAUTH2` を実行します。通信直前にリフレッシュ処理を行い、有効なアクセストークンを確保します。
- 既定のメールボックスは `INBOX` です。取得したメッセージの UID をキャッシュし、Message-ID から再取得する際にも活用します。
- 設定値（アカウント名やリダイレクト URI、スコープなど）は `outlook` セクションから読み込みます。
- IMAP の挙動は 4.1 と共通であり、`fetch.markAsRead` / `--read` / `--unread` によって `BODY[]` と `BODY.PEEK[]` を切り替え、既読フラグの付与を制御します。

### 4.3. Gmail API

- `google.golang.org/api/gmail/v1` ライブラリを使用します。
- 認証は `OAuth 2.0` を使用します (`CredentialManager` と連携)。
- `users.messages.list` エンドポイントを `q` パラメータ（例: `in:inbox after:YYYY/MM/DD`）付きで呼び出し、メールIDリストを取得します。
- `users.messages.get` エンドポイントを `format=raw` で呼び出し、メール本文を取得します。
- `fetch.markAsRead`（および `pull --read/--unread`）の値に応じて、取得後に `users.messages.modify` API を呼び出し `UNREAD` ラベルを外すことで Gmail 側の既読フラグを制御します（`--unread` の場合は追加操作を行わず、既存ラベルを維持します）。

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

現行実装は単一スレッドで動作し、並列取得やアカウントごとの同時処理は行っていません。（将来的な改善候補）

### 6.3. 再実行ポリシー

現行実装では自動リトライを行っていません。失敗時はエラーを報告し、ユーザーが再度 `pull` を実行する運用を想定しています。
