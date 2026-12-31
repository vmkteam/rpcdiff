NAME := rpcdiff
VERSION := $(shell git describe --tags --always --dirty)
LDFLAGS := -s -w -X main.version=$(VERSION)

LINT_VERSION := v2.15.0

.PHONY: *

tools:
	@curl -sfL https://raw.githubusercontent.com/golangci/golangci-lint/$(LINT_VERSION)/install.sh | sh -s -- -b $$(go env GOPATH)/bin $(LINT_VERSION)

fmt:
	@golangci-lint fmt

lint:
	@golangci-lint version
	@golangci-lint config verify
	@golangci-lint run

test:
	@go test -count=1 -race ./...

# golden rewrites the expected reports in pkg/diff/testdata: check the diff before a commit.
golden:
	@go test -count=1 ./pkg/diff -run TestGolden -update

build:
	@CGO_ENABLED=0 go build -ldflags "$(LDFLAGS)" -o $(NAME) .

install:
	@CGO_ENABLED=0 go install -ldflags "$(LDFLAGS)" .

mod:
	@go mod tidy
