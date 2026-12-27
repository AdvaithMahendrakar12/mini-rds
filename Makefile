.PHONY: build run test race vet fmt-check check

build:
	go build -o bin/ ./cmd/...

run:
	go run ./cmd/minirds

test:
	go test ./...

# Needs cgo and a C compiler; run it in Linux/WSL or CI.
race:
	go test -race ./...

vet:
	go vet ./...

fmt-check:
	@test -z "$$(gofmt -l .)" || (gofmt -l . && exit 1)

check: fmt-check vet test
