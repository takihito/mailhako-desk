# バージョン管理とリリース戦略

このドキュメントは、`tagpr` と `GoReleaser` を利用して、本プロジェクトのバージョン管理とGitHubリリースのプロセスを自動化するための手順を定義します。

## 1. 概要

開発ブランチが `main` にマージされると、`tagpr` が次期バージョンのプルリクエストを自動で作成します。このプルリクエストがマージされると、指定されたバージョンの `git tag` が作成されます。
`git tag` のプッシュをトリガーとして `GoReleaser` が実行され、クロスプラットフォーム向けのバイナリをビルド・アーカイブし、GitHubに新しいリリースを作成します。

## 2. 全体フロー

```mermaid
graph TD
    A[Feature Branch] -- PR作成 --> B(main Branch);
    B -- マージ --> C{tagpr Action};
    C -- バージョンアップ --> D[Release PR 作成: vX.Y.Z];
    D -- レビュー＆マージ --> E{Git Tag 作成: vX.Y.Z};
    E -- プッシュ --> F{GoReleaser Action};
    F -- ビルド＆リリース --> G[GitHub Release 作成];
```

## 3. 導入手順

### ステップ1: `main.go` の修正

GoReleaserがビルド時にバージョン情報をバイナリに埋め込むため、`main` パッケージに情報を受け取るための変数を定義します。

`cmd/mailhako-desk/main.go` (またはエントリーポイントとなるファイル) に以下を追加してください。

```go
package main

var (
    version = "dev"
    commit  = "none"
    date    = "unknown"
)

func main() {
    // アプリケーションのロジック
    // 例えば、バージョン情報を表示する --version フラグを実装できます
}
```

### ステップ2: `tagpr` ワークフローの作成

`main` ブランチへのマージを検知して、リリースプルリクエストを自動作成するワークフローです。

以下の内容で `.github/workflows/tagpr.yml` を作成してください。

```yaml
name: tagpr
on:
  push:
    branches: ["main"]
jobs:
  tagpr:
    runs-on: ubuntu-latest
    permissions:
      contents: write
      pull-requests: write
      issues: read
    steps:
      - uses: actions/checkout@08c6903cd8c0fde910a37f88322edcfb5dd907a8 # v5.0.0
        with:
          persist-credentials: false
      - uses: Songmu/tagpr@9c294c8b7b1815a5f3b7c61d6ee6aa50ac25b030 # v1.8.4
        env:
          GITHUB_TOKEN: ${{ secrets.GITHUB_TOKEN }}
```

### ステップ3: `GoReleaser` 設定ファイルの作成

ビルド、アーカイブ、リリースに関する設定を定義します。提供いただいた内容を元に、このプロジェクト用に調整しました。

以下の内容で、プロジェクトのルートディレクトリに `.goreleaser.yaml` を作成してください。

```yaml
version: 2

project_name: mailhako-desk

before:
  hooks:
    - go mod tidy

builds:
  - id: mailhako-desk
    main: ./cmd/mailhako-desk/ # main.goのあるディレクトリを指定
    binary: mailhako-desk
    env:
      - CGO_ENABLED=0
    goos:
      - linux
      - windows
      - darwin
    goarch:
      - amd64
      - arm64
    ldflags:
      - -s -w
      - -X main.version={{.Version}}
      - -X main.commit={{.Commit}}
      - -X main.date={{.Date}}

archives:
  - id: default
    name_template: >-
      {{ .ProjectName }}_      {{- .Version }}_      {{- title .Os }}_      {{- if eq .Arch "amd64" }}x86_64
      {{- else }}{{ .Arch }}{{ end }}
    files:
      - README.md
      - LICENSE

checksum:
  name_template: 'checksums.txt'

changelog:
  sort: asc
  filters:
    exclude:
      - "^docs:"
      - "^test:"
      - "Merge pull request"
      - "Merge branch"
```
*注意: `changelog` セクションを追加し、ドキュメント更新などのコミットがリリースノートに含まれないようにしています。*

### ステップ4: `GoReleaser` 実行ワークフローの作成

`git tag` のプッシュをトリガーに `GoReleaser` を実行し、GitHubリリースを作成するワークフローです。

以下の内容で `.github/workflows/release.yml` を作成してください。

```yaml
name: release
on:
  push:
    tags:
      - "v*.*.*"
jobs:
  goreleaser:
    runs-on: ubuntu-latest
    steps:
      - name: Checkout
        uses: actions/checkout@v4
        with:
          fetch-depth: 0
      - name: Set up Go
        uses: actions/setup-go@v5
        with:
          go-version: '1.21' # プロジェクトに合わせたバージョンを指定
      - name: Run GoReleaser
        uses: goreleaser/goreleaser-action@v5
        with:
          version: latest
          args: release --clean
        env:
          GITHUB_TOKEN: ${{ secrets.GITHUB_TOKEN }}
```

以上で、バージョン管理とリリースの自動化に関する設定は完了です。