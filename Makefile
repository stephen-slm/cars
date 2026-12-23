# Install all development tools and build artifacts to the project's `bin` directory.
export GOBIN=$(CURDIR)/bin

install-hooks: ## Install git hooks
	@sh ./scripts/install-hooks.sh


BUF_VERSION := v1.76.0
GO_TOOLS_VERSION := v0.54.0
GOLANGCI_LINT_VERSION := $(shell cat .golangci-lint-version)

.PHONY: install-tools install-lint install-buf install-proto install-format install-stringer
install-tools: install-lint install-proto install-format install-stringer ## Install all tools into bin directory.
	@go install github.com/fullstorydev/grpcurl/cmd/grpcurl@v1.9.4

install-lint:
	@go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION)

install-buf:
	@go install github.com/bufbuild/buf/cmd/buf@$(BUF_VERSION)

install-proto: install-buf
	@go install github.com/envoyproxy/protoc-gen-validate@v1.3.4
	@go install google.golang.org/protobuf/cmd/protoc-gen-go@v1.36.12
	@go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@v1.6.2
	@go install github.com/pseudomuto/protoc-gen-doc/cmd/protoc-gen-doc@v1.5.1

install-format:
	@go install golang.org/x/tools/cmd/goimports@$(GO_TOOLS_VERSION)

install-stringer:
	@go install golang.org/x/tools/cmd/stringer@$(GO_TOOLS_VERSION)

.PHONY: build
build: ## Builds all services in this repository.
	go install ./cmd/services/...

.PHONY: build-languages
build-languages: ## Builds the container languages or language
	@go run ./cmd/tools/container-builder/main.go

.PHONY: build-languages/verbose
build-languages/verbose: ## Builds the container languages or language with verbose mode enabled.
	@go run ./cmd/tools/container-builder/main.go -v

.PHONY: clean
clean: ## Remove build artifacts.
	rm -rf $(GOBIN)

.PHONY: generate
generate: install-stringer ## Regenerate Go code.
	@PATH="$(GOBIN):$$PATH" go generate ./...
	@$(MAKE) fmt

.PHONY: fmt
fmt: install-format ## Format code.
	@$(GOBIN)/goimports -w .

.PHONY: lint
lint: install-lint ## Lint code.
	@$(GOBIN)/golangci-lint run --config ./build/.golangci.yml ./...


.PHONY: generate-proto
generate-proto: install-proto ## Generate protobufs and endpoint documentation.
	bash ./proto/gen.sh
	@$(MAKE) fmt

.PHONY: lint-proto
lint-proto: install-buf ## Lint protobufs.
	$(GOBIN)/buf lint

.PHONY: test
test: ## Run all tests.
	go test -race ./...


.PHONY: test/e2e
test/e2e: ## Run all tests.
	go test -race -tags e2e ./...


.PHONY: test-coverage
test-coverage: ## Run all tests and check test coverage
	@go test -coverprofile=coverage.out ./... ; \
	cat coverage.out | \
	awk 'BEGIN {cov=0; stat=0;} $$3!="" { cov+=($$3==1?$$2:0); stat+=$$2; } \
	END {printf("Total coverage: %.2f%% of statements\n", (cov/stat)*100);}'
	@go tool cover -html=coverage.out

.PHONY: tidy
tidy:  ## Tidies-up the code and modules.
	@go mod tidy

.PHONY: help
help:
	@grep -E '^[/a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | sort | awk 'BEGIN {FS = ":.*?## "}; {printf "\033[36m%-20s\033[0m %s\n", $$1, $$2}'
