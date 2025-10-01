# 認証処理設計

このドキュメントは、`mailhako-desk` の認証処理、特にGoogleのOAuth 2.0を利用したフローに関する詳細設計を定義します。

## 1. 概要

Gmail APIやIMAP/POP3でのXOAUTH2認証を利用するため、OAuth 2.0の認証フローを実装します。
初回実行時にユーザーの同意を得てアクセストークンとリフレッシュトークンを取得し、ローカルに安全に保管します。2回目以降はリフレッシュトークンを使ってアクセストークンを再取得します。

## 2. コンポーネント

- **CredentialManager**: トークンの取得、保存、読み込み、更新を管理する。
- **OAuthClient**: Googleの認証サーバーとの通信を担当する。

## 3. トークンの保存

- **保存場所**: `~/.config/mailhako-desk/credentials.json`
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
        CredentialManager->>CredentialManager: 新しいアクセントークンを保存
    end
    CredentialManager-->>CLI: credentials (有効なアクセストークンを含む)
```

## 6. XOAUTH2での利用

IMAPやSMTPでXOAUTH2認証を行う場合、`CredentialManager` から取得したアクセストークンを以下の形式の文字列に組み立てて送信します。

`user=<email>\x01auth=Bearer <access_token>\x01\x01`
