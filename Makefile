.PHONY: run build test fmt vet

run:
	go run ./cmd/requanta

build:
	go build -o bin/requanta ./cmd/requanta

test:
	go test ./...

fmt:
	gofmt -w ./cmd ./internal

vet:
	go vet ./...

