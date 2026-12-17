.PHONY: run build bench-build inventory-build test fmt clean docker-build hygiene container-smoke

VERSION ?= dev
COMMIT ?= $(shell git rev-parse --short=12 HEAD 2>/dev/null || echo unknown)
BUILD_DATE ?= $(shell TZ=UTC date +%Y-%m-%dT%H:%M:%SZ)
LDFLAGS := -s -w -X github.com/jeeftor/transcribe/internal/buildinfo.Version=$(VERSION) -X github.com/jeeftor/transcribe/internal/buildinfo.Commit=$(COMMIT) -X github.com/jeeftor/transcribe/internal/buildinfo.Date=$(BUILD_DATE)

run:
	go run ./cmd/transcribe-server

build:
	CGO_ENABLED=0 go build -ldflags '$(LDFLAGS)' -o transcribe-server ./cmd/transcribe-server

bench-build:
	CGO_ENABLED=0 go build -o transcribe-bench ./cmd/transcribe-bench

inventory-build:
	CGO_ENABLED=0 go build -o transcribe-inventory ./cmd/transcribe-inventory

test:
	go test ./...

fmt:
	gofmt -w ./cmd ./internal

clean:
	rm -f transcribe-server transcribe-bench transcribe-inventory

docker-build:
	docker build --build-arg VERSION=$(VERSION) --build-arg COMMIT=$(COMMIT) --build-arg BUILD_DATE=$(BUILD_DATE) -t transcribe-server:local .

hygiene:
	python3 scripts/hygiene-scan.py

container-smoke: docker-build
	sh scripts/container-smoke.sh transcribe-server:local
