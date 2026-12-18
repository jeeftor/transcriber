.PHONY: run build bench-build inventory-build test fmt clean docker-build hygiene container-smoke

VERSION ?= dev
COMMIT ?= $(shell git rev-parse --short=12 HEAD 2>/dev/null || echo unknown)
BUILD_DATE ?= $(shell TZ=UTC date +%Y-%m-%dT%H:%M:%SZ)
LDFLAGS := -s -w -X github.com/jeeftor/transcriber/internal/buildinfo.Version=$(VERSION) -X github.com/jeeftor/transcriber/internal/buildinfo.Commit=$(COMMIT) -X github.com/jeeftor/transcriber/internal/buildinfo.Date=$(BUILD_DATE)

run:
	go run ./cmd/transcriber-server

build:
	CGO_ENABLED=0 go build -ldflags '$(LDFLAGS)' -o transcriber-server ./cmd/transcriber-server

bench-build:
	CGO_ENABLED=0 go build -o transcriber-bench ./cmd/transcriber-bench

inventory-build:
	CGO_ENABLED=0 go build -o transcriber-inventory ./cmd/transcriber-inventory

test:
	@test -z "$$(gofmt -l cmd internal)" || { echo "gofmt needed:"; gofmt -l cmd internal; exit 1; }
	go test ./...

fmt:
	gofmt -w ./cmd ./internal

clean:
	rm -f transcriber-server transcriber-bench transcriber-inventory

docker-build:
	docker build --build-arg VERSION=$(VERSION) --build-arg COMMIT=$(COMMIT) --build-arg BUILD_DATE=$(BUILD_DATE) -t transcriber-server:local .

hygiene:
	python3 scripts/hygiene-scan.py

container-smoke: docker-build
	sh scripts/container-smoke.sh transcriber-server:local
