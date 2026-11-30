SHELL := bash

TEST_COMPOSE := docker compose -f docker-compose.test.yml

STATICCHECK_VERSION := 2026.2.2


.PHONY: all
all: build


.PHONY: help
help: ## Show this help
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | sort | awk 'BEGIN {FS = ":.*?## "}; {printf "  \033[36m%-12s\033[0m %s\n", $$1, $$2}'


.PHONY: build
build: ## Build the provider binary
	go build -trimpath -o terraform-provider-uptime-kuma .


.PHONY: install
install: ## Install the provider binary into GOBIN, for dev_overrides
	go install -trimpath .


.PHONY: lint
lint: ## gofmt, go vet, staticcheck and the Terraform files' formatting
	@unformatted="$$(gofmt -l .)"; if [ -n "$${unformatted}" ]; then echo "Not gofmt'd:"; echo "$${unformatted}"; exit 1; fi
	go vet -tags e2e ./...
	go run honnef.co/go/tools/cmd/staticcheck@$(STATICCHECK_VERSION) -tags e2e ./...
	terraform fmt -check -recursive examples e2e/testdata


.PHONY: docs
docs: ## Generate docs/ from the schema and examples/
	go generate ./...


.PHONY: test-up
test-up: ## Start the Uptime Kuma the tests run against (docker-compose.test.yml)
ifndef CI
	$(TEST_COMPOSE) up -d --wait
endif


.PHONY: test-down
test-down: ## Remove the tests' Uptime Kuma
	$(TEST_COMPOSE) down -v


.PHONY: test
test: test-up ## Run the unit and acceptance tests
	go test ./...


.PHONY: cover
cover: test-up ## Run the tests gated at 100% coverage, writing coverage.out
	bash scripts/cover-gate.sh


# The built binary, driven by the terraform CLI. A missing Uptime Kuma or
# terraform fails the run instead of skipping it.
.PHONY: e2e
e2e: test-up ## Build the provider binary and apply, plan, import and destroy with terraform
	UPTIME_KUMA_TEST_STRICT=1 go test -tags e2e -count=1 ./e2e/...
