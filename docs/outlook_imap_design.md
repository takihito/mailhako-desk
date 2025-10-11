### 1. 概要

Outlook (Office 365) メールサービスにIMAPとOAuth2を用いて接続し、メールを取得する機能を追加する。これにより、GmailだけでなくOutlookアカウントのメールもアプリケーションで一元管理できるようになる。

### 2. 設計方針

既存の `fetch` と `auth` パッケージの構造を踏襲し、Outlookを新しいメールソースとして追加する。

*   **設定**: `config.go` にOutlook用の設定構造体を追加する。
*   **認証**: 既存のOAuth2フローを再利用し、Microsoft Identity Platformに対応させる。
*   **メール取得**: 既存のIMAPコネクタを参考に、OAuth2認証部分をカスタマイズしたOutlook用コネクタを実装する。

### 3. 設計詳細

#### 3.1. 設定 (`internal/config/config.go`)

`Config` 構造体に `Outlook` フィールドを追加する。設定ファイル (`config.yaml`) には以下のような `outlook` セクションが追加される。

```go
// Config represents top-level application configuration.
type Config struct {
    // ... existing fields
    Outlook  OutlookConfig  `yaml:"outlook"`
}

// OutlookConfig contains settings for Outlook integration.
type OutlookConfig struct {
    Enabled         bool     `yaml:"enabled"`
    ClientID        string   `yaml:"clientId"`
    ClientSecret    string   `yaml:"clientSecret"`
    TenantID        string   `yaml:"tenantId"`
    RedirectURI     string   `yaml:"redirectUri"`
    Scopes          []string `yaml:"scopes"`
    CredentialsPath string   `yaml:"credentialsPath"`
    Account         string   `yaml:"account"`
}
```

#### 3.2. 認証 (`internal/auth`, `internal/authflow`)

既存のOAuth2クライアント (`internal/auth/oauth_client.go`) は `golang.org/x/oauth2` を利用しており、エンドポイントURLやスコープを渡すことで再利用可能。

1.  **OAuthエンドポイント**: `OutlookConfig` の `TenantID` を元に、Microsoft Identity Platformのv2エンドポイントを動的に構築する。
    *   AuthURL: `https://login.microsoftonline.com/{tenant}/oauth2/v2.0/authorize`
    *   TokenURL: `https://login.microsoftonline.com/{tenant}/oauth2/v2.0/token`
2.  **スコープ**: デフォルトスコープとして `openid`, `offline_access`, `https://outlook.office.com/IMAP.AccessAsUser.All` を使用する。
3.  **認証フロー**: `internal/authflow` パッケージはそのまま再利用し、Outlook用の設定を渡して認証URLの表示とコールバック処理を行う。

#### 3.3. メール取得 (`internal/fetch/outlook`)

`internal/fetch/outlook/connector.go` を新しく作成する。

このコネクタは `fetch.Connector` インターフェースを実装し、以下の責務を持つ。

1.  `internal/auth` を通じて有効なOAuth2アクセストークンを取得する。
2.  取得したアクセストークンとユーザーのメールアドレスを使い、SASL XOAUTH2認証文字列を生成する。
3.  `outlook.office365.com:993` にTLSで接続し、XOAUTH2認証を用いてIMAPセッションを確立する。
4.  メールの取得処理自体は、既存の `internal/fetch/imap/connector.go` のIMAP操作ロジックを参考に実装する。

#### 3.4. 統合 (`internal/fetch/fetcher.go`)

`Fetcher` は設定を読み込み、`OutlookConfig.Enabled` が `true` の場合に `outlook.NewConnector()` を呼び出してコネクタを初期化し、取得対象に加える。

### 4. Azure ADでのアプリケーション設定手順

ユーザーは事前にAzure Active Directoryでアプリケーションを登録する必要がある。

1.  **Azure Portal**で「アプリの登録」を行う。
2.  **リダイレクトURI**を設定する（例: `http://localhost:3017`）。
3.  **クライアントシークレット**を生成し、控えておく。
4.  **APIのアクセス許可**で以下の委任されたアクセス許可を追加し、管理者の同意を与える。
    *   `IMAP.AccessAsUser.All`
    *   `offline_access`
    *   `openid`
5.  取得した「アプリケーション（クライアント）ID」「テナントID」「クライアントシークレット」を `config.yaml` に設定する。

```