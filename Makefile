.PHONY: all generate build run test lint

all: lint test build

generate:
	go tool templ generate

build: generate
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o chan ./cmd/chan

run: generate
	set -a && . ./.env && set +a && go run ./cmd/chan

# Set TEST_DATABASE_URL to a server where tests may create databases. CI=1 turns skipped tests into failures.
test: generate
	CI=1 go test -race ./...

lint: generate
	golangci-lint run
	go tool templ fmt -fail internal/web/view

.PHONY: browser
browser: generate
	CI=1 go test -tags browser -count=1 -run '^TestBrowser$$' ./internal/web
