# 認証処理設計

このドキュメントは、`mailhako-desk` の認証処理、特にGoogleのOAuth 2.0を利用したフローに関する詳細設計を定義します。

## 1. 概要

Gmail APIやIMAP/POP3でのXOAUTH2認証を利用するため、OAuth 2.0の認証フローを実装します。
初回実行時にユーザーの同意を得てアクセストークンとリフレッシュトークンを取得し、ローカルに安全に保管します。2回目以降はリフレッシュトークンを使ってアクセストークンを再取得します。

## 2. コンポーネント

- **CredentialManager**: トークンの取得、保存、読み込み、更新を管理する。
- **OAuthClient**: Googleの認証サーバーとの通信を担当する。

## 3. トークンの保存

- **保存場所**: `~/.config/mailhako-desk/credentials.json` （`config.yaml` の `gmail.credentialsPath` で変更可能）
- **保存内容**: Google CloudのクライアントID/シークレット、取得したリフレッシュトークンなどを保存します。
- **セキュリティ**: ファイルのパーミッションをユーザーのみ読み書き可能 (`600`) に設定し、第三者による閲覧を防ぎます。

## 4. 認証シーケンス（初回）

```mermaid
sequenceDiagram
    participant User
    participant CLI
    participant CredentialManager
    participant OAuthClient
    participant Browser
    participant GoogleAuthServer

    User->>CLI: `mailhako-desk pull` (初回実行)
    CLI->>CredentialManager: getCredentials()
    CredentialManager->>CredentialManager: ローカルの `credentials.json` を確認
    alt 存在しない、またはリフレッシュトークンがない場合
        CredentialManager->>OAuthClient: startFlow()
        OAuthClient->>OAuthClient: 認証URLを生成
        OAuthClient->>CLI: 認証URLを返す
        CLI->>User: 「以下のURLにアクセスして認証してください」と表示
        User->>Browser: URLにアクセス
        Browser->>GoogleAuthServer: 認証リクエスト
        GoogleAuthServer->>User: Googleログインと同意画面を表示
        User->>Browser: 同意する
        Browser->>GoogleAuthServer: 同意情報を送信
        GoogleAuthServer->>OAuthClient: 認証コードをリダイレクトURI経由で送信
        OAuthClient->>GoogleAuthServer: 認証コードをアクセストークンと交換
        GoogleAuthServer-->>OAuthClient: アクセストークンとリフレッシュトークン
        OAuthClient->>CredentialManager: saveTokens(accessToken, refreshToken)
        CredentialManager->>CredentialManager: トークンを `credentials.json` に保存
        CredentialManager-->>CLI: credentials
    end
```


- 認証URL
  - 認証URLは自動でブラウザで開きます(Windows: `start`、macOS: `open`、Linux: `xdg-open` コマンドを使用)。
  - 認証URLを手動でコピーしてブラウザに貼り付けることも可能です。 
- ローカルサーバの利用
  - リダイレクトURLは `http://127.0.0.1:8888/` です。
  - ローカルで一時的にHTTPサーバーを立て、認証コードを受け取ります。
  - ポート番号は `config.yaml` の `gmail.redirectUri` で変更可能です。
  - セキュリティ上、外部からアクセスできないローカルホストを使用します。
  - 受け取った認証コード画面に表示されるます。認証コードは自動でcredential managerに渡されます。 `credentials.json`にも保存されます
  - 保存後はサーバーを停止します。


## 5. 認証シーケンス（2回目以降）

```mermaid
sequenceDiagram
    participant CLI
    participant CredentialManager
    participant OAuthClient
    participant GoogleAuthServer

    CLI->>CredentialManager: getCredentials()
    CredentialManager->>CredentialManager: `credentials.json` からリフレッシュトークンを読み込む
    alt アクセストークンが有効期限切れの場合
        CredentialManager->>OAuthClient: refreshToken(refreshToken)
        OAuthClient->>GoogleAuthServer: リフレッシュトークンを送信
        GoogleAuthServer-->>OAuthClient: 新しいアクセストークン
        OAuthClient->>CredentialManager: saveToken(newAccessToken)
        CredentialManager->>CredentialManager: 新しいアクセストークンを保存
    end
    CredentialManager-->>CLI: credentials (有効なアクセストークンを含む)
```

## 6. XOAUTH2での利用

IMAPやSMTPでXOAUTH2認証を行う場合、`CredentialManager` から取得したアクセストークンを以下の形式の文字列に組み立てて送信します。

`user=<email>\x01auth=Bearer <access_token>\x01\x01`

## 7. IMAP（ユーザー名 / パスワード）による接続

- 汎用 IMAP サーバーへ接続する場合は、`config.yaml` の `imap` セクションに `server`、`port`、`useTLS`、`username`、`password` を指定します。
- 認証方式は `LOGIN` を使用します。外部公開されたメールサーバーではアプリパスワードの利用を推奨します。
- 取得対象フォルダ（`mailbox`）は省略時に `INBOX` が利用されます。
- 将来的に `XOAUTH2` 認証が必要な IMAP サーバーにも対応できるよう、認証方式は拡張予定です。

## 8. スコープ管理 (権限管理)

- **方針**: このアプリケーションは単一ユーザーによるデスクトップ利用を想定しており、ユーザーごとの動的な権限管理機能は持ちません。
- **スコープ定義**: アプリケーションが必要とする権限スコープは、設定ファイル (`config.yaml`) にリストとして定義します。
  - デフォルトのスコープ:
    - `https://www.googleapis.com/auth/gmail.readonly` (Gmail API用)
    - `https://mail.google.com/` (IMAP/SMTP XOAUTH2用)
- **同意画面への反映**: 認証フローを開始する際、設定ファイルで定義されたスコープを要求します。ユーザーはGoogleの同意画面で、これらの権限について承諾する必要があります。

## 9. トークンの失効と再取得

### 9.1. 失効の検知

- リフレッシュトークンを使用して新しいアクセストークンを取得しようとした際に、Google認証サーバーから `invalid_grant` エラーが返された場合、リフレッシュトークンが失効したと判断します。
- これは、ユーザーがGoogleアカウントの設定ページでアプリケーション連携を明示的に解除した場合などに発生します。

### 9.2. 再取得フロー

リフレッシュトークンの失効を検知した場合、以下のフローで再認証を促します。

```mermaid
sequenceDiagram
    participant CLI
    participant CredentialManager
    participant OAuthClient
    participant GoogleAuthServer
    participant User

    CLI->>CredentialManager: getCredentials()
    CredentialManager->>OAuthClient: refreshToken(古いrefreshToken)
    OAuthClient->>GoogleAuthServer: トークン更新リクエスト
    GoogleAuthServer-->>OAuthClient: error: "invalid_grant"
    OAuthClient-->>CredentialManager: TokenRevokedError
    CredentialManager->>CredentialManager: ローカルの `credentials.json` からリフレッシュトークンを削除
    CredentialManager-->>CLI: ReAuthenticationRequiredError
    CLI->>User: 「認証の有効期限が切れました。再認証が必要です。」
    Note over User,CLI: この後、ユーザーが再度コマンドを実行すると、 初回の認証シーケンスが開始される。
```

## 10. 認証状況のログ出力

- 認証成功、失敗、トークン更新、リフレッシュトークンの失効など、主要な認証イベントはログに記録します。
- ログレベルは `INFO` または `ERROR` を使用し、詳細なデバッグ情報は `DEBUG` レベルで出力します。
- ログには機密情報（アクセストークン、リフレッシュトークン、パスワードなど）は含めません。
- 認証タイプ（Gmail API, IMAP XOAUTH2, IMAP LOGINなど） の詳細をログに記録します。

## 11. CLI コマンドとの関係（変更点概要）

- **Login コマンド (`mailhako-desk login`)**
  - 認証フローは `login` コマンドでのみ実行されます。`pull` や `view` は対話的なフローを起動しません。
  - ブラウザ・ローカルリダイレクトの処理は `internal/authflow` に分離され、Windows/macOS/Linux で自動起動を試みます。失敗／タイムアウト時は URL とコード入力のフォールバックを案内します。
  - 認証完了後、`credentials.json` にトークンが保存されます。
  - 認証URLは OS に応じて `xdg-open` / `open` / `start` コマンドで自動起動し、起動できない場合は手動で開くための URL を表示します。
  - `redirectUri`（デフォルト: `http://127.0.0.1:8888/`）でローカルHTTPサーバを立ち上げ、Googleからのリダイレクトを受け取って認証コードを自動取得します。取得したコードは完了ページに表示され、必要に応じて手動でもコピーできます。

- **Logout コマンド (`mailhako-desk logout`)**
  - `credentials.json` を削除し、保存済みトークンを無効化します。ファイルが存在しない場合は何もしません。

- **Pull / View コマンド**
  - 実行時に認証ファイルの存在をチェックし、見つからない場合は `mailhako-desk login` の実行を促すエラーを返します。
  - 認証に必要なトークンはストアから読み込み済みであることが前提です。
