set shell := ["bash", "-euo", "pipefail", "-c"]

binary := "bin/capataz"

default:
    @just --list

build:
    mkdir -p bin
    CGO_ENABLED=0 go build -trimpath -o {{binary}} ./cmd/capataz

run: build
    ./{{binary}}

install-linux: build
    ./scripts/linux/install-desktop.sh

bump:
    ./scripts/version-bump.sh

mygo-build:
    go tool mygo build

release:
    ./scripts/release.sh

fmt:
    gofmt -w .

fmt-check:
    test -z "$(gofmt -l .)"

vet:
    go vet ./...

lint:
    golangci-lint run ./...

test:
    go test -race ./...

check: vet test

cross-check:
    CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build -o /dev/null ./cmd/capataz
    CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -o /dev/null ./cmd/capataz

ci: fmt-check vet test build cross-check
