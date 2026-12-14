GOLANGCI_LINT_VERSION ?= v2.16.0
NAMEDRETURNS_VERSION  ?= v0.2.3

BIN := bin
GOLANGCI_LINT := $(BIN)/golangci-lint
NAMEDRETURNS  := $(BIN)/namedreturns

.PHONY: all build test lint deps clean

all: lint test build

build:
	mkdir -p $(BIN)
	CGO_ENABLED=0 go build -trimpath -o $(BIN)/aspis .

test:
	go test -race -count=1 -cover ./...

lint: deps
	@echo "Running namedreturns linter..."
	$(NAMEDRETURNS) ./...
	@echo "Running golangci-lint..."
	$(GOLANGCI_LINT) run

deps: $(GOLANGCI_LINT) $(NAMEDRETURNS)

$(GOLANGCI_LINT):
	mkdir -p $(BIN)
	GOBIN=$(abspath $(BIN)) go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION)

$(NAMEDRETURNS):
	mkdir -p $(BIN)
	GOBIN=$(abspath $(BIN)) go install github.com/nikogura/namedreturns@$(NAMEDRETURNS_VERSION)

clean:
	rm -rf $(BIN)
