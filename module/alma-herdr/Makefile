.PHONY: build run test check

build:
	go build ./cmd/alma-herdr

run:
	go run ./cmd/alma-herdr

test:
	go test ./...

check:
	go vet ./...
	go test -race ./...
	go build ./...
