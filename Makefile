.PHONY: run build bench-build inventory-build test fmt clean docker-build

run:
	go run ./cmd/transcribe-server

build:
	CGO_ENABLED=0 go build -o transcribe-server ./cmd/transcribe-server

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
	docker build -t transcribe-server:local .
