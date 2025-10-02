# GitHub Actions によるテストワークフロー

GitHub Actions を利用して、`mailhako-desk` のテストを自動化します。CI 環境では以下の手順を実行します。

1. リポジトリのソースコードをチェックアウト。
2. Go 1.23 をセットアップ。
3. `make deps` で依存関係を取得。
4. `make test` でテストを実行。

## ワークフロー定義

`.github/workflows/test.yml` に以下のワークフローを定義しました。

```yaml
name: test

on: [push, pull_request]

jobs:
  test:
    runs-on: ubuntu-latest

    steps:
      - name: Checkout code
        uses: actions/checkout@v4

      - name: Set up Go
        uses: actions/setup-go@v5
        with:
          go-version: "1.23"

      - name: Install dependencies
        run: make deps

      - name: Run tests
        run: make test
```

このワークフローは、リポジトリへの `push` と `pull_request` のトリガーで実行され、CI 上で自動的にテストが行われます。

## Makefile の対応

ワークフロー内で使用する `make deps` ターゲットは `go mod download` を実行して依存関係を取得します。`Makefile` に下記のように定義しています。

```makefile
.PHONY: all build test lint clean tidy deps

deps:
	go mod download
```
