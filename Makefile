APP_NAME := mailhako-desk
VERSION ?= 0.1.0
BUILD_TIME := $(shell date -u +"%Y-%m-%dT%H:%M:%SZ")
GIT_COMMIT := $(shell git rev-parse --short HEAD 2>/dev/null || echo "unknown")
LDFLAGS := -X main.version=$(VERSION) -X main.buildTime=$(BUILD_TIME) -X main.gitCommit=$(GIT_COMMIT)
GO_FILES := $(shell find . -type f -name '*.go' -not -path "./vendor/*")

.PHONY: all build test lint clean tidy

all: build

build:
	GO111MODULE=on go build -ldflags "$(LDFLAGS)" -o bin/$(APP_NAME) ./cmd/mailhako-desk

test:
	GO111MODULE=on go test ./...

lint:
	GO111MODULE=on golangci-lint run ./...

clean:
	rm -rf bin

 tidy:
	GO111MODULE=on go mod tidy
