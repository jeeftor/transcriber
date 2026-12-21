.PHONY: help run build bench-build inventory-build test test-browser fmt clean docker-build hygiene container-smoke release

VERSION ?= dev
COMMIT ?= $(shell git rev-parse --short=12 HEAD 2>/dev/null || echo unknown)
BUILD_DATE ?= $(shell TZ=UTC date +%Y-%m-%dT%H:%M:%SZ)
LDFLAGS := -s -w -X github.com/jeeftor/transcriber/internal/buildinfo.Version=$(VERSION) -X github.com/jeeftor/transcriber/internal/buildinfo.Commit=$(COMMIT) -X github.com/jeeftor/transcriber/internal/buildinfo.Date=$(BUILD_DATE)

help:
	@printf '%s\n' \
	  'make run              Start the local server' \
	  'make build            Build the server' \
	  'make bench-build      Build the backend benchmark' \
	  'make inventory-build  Build the library inventory tool' \
	  'make test             Check formatting and run Go tests' \
	  'make test-browser     Run the browser integration test' \
	  'make fmt              Format Go code' \
	  'make clean            Remove local binaries' \
	  'make docker-build     Build the container image' \
	  'make hygiene          Scan for private deployment details' \
	  'make container-smoke  Test the read-only container with disposable volumes' \
	  'make release VERSION=x.y.z  Verify, changelog-rename, pin, tag, and push a release'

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

test-browser: build
	node tests/browser/smoke.cjs ./transcriber-server

fmt:
	gofmt -w ./cmd ./internal

clean:
	rm -f transcriber-server transcriber-bench transcriber-inventory

docker-build:
	docker build --build-arg VERSION=$(VERSION) --build-arg COMMIT=$(COMMIT) --build-arg BUILD_DATE=$(BUILD_DATE) -t transcriber-server:local .

release:
	@scripts/release.sh $(VERSION)

hygiene:
	python3 scripts/hygiene-scan.py

container-smoke: docker-build
	sh scripts/container-smoke.sh transcriber-server:local
