VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X github.com/wett1988/cloud-ca/internal/version.Version=$(VERSION)

.PHONY: build test vet tidy release clean

build:
	go build -trimpath -ldflags "$(LDFLAGS)" -o bin/cloud-ca ./cmd/cloud-ca

test:
	go test ./...

vet:
	go vet ./...

tidy:
	go mod tidy

release:
	rm -rf dist
	mkdir -p dist
	GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "$(LDFLAGS)" -o dist/cloud-ca-linux-amd64 ./cmd/cloud-ca
	GOOS=linux GOARCH=arm64 go build -trimpath -ldflags "$(LDFLAGS)" -o dist/cloud-ca-linux-arm64 ./cmd/cloud-ca
	GOOS=darwin GOARCH=arm64 go build -trimpath -ldflags "$(LDFLAGS)" -o dist/cloud-ca-darwin-arm64 ./cmd/cloud-ca
	GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "$(LDFLAGS)" -o dist/cloud-ca-windows-amd64.exe ./cmd/cloud-ca

clean:
	rm -rf bin dist
