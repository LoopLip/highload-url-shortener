# Load environment variables from .env file
ifneq (,$(wildcard ./.env))
    include .env
    export
endif

.PHONY: help run worker compose-up compose-down lint test bench migrate-up load-test

help: ## Show help
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | sort | awk 'BEGIN {FS = ":.*?## "}; {printf "\033[36m%-20s\033[0m %s\n", $$1, $$2}'

compose-up: ## Start infrastructure (Postgres, Redis)
	docker compose up -d

compose-down: ## Stop infrastructure
	docker compose down

run: compose-up ## Start API server (with infrastructure)
	go run cmd/api/main.go

worker: compose-up ## Start worker process
	go run cmd/worker/main.go

lint: ## Run linter
	golangci-lint run ./...

test: ## Run all tests
	go test -v -race -count=1 ./...

bench: ## Run benchmarks
	go test -bench=. -benchmem ./...

migrate-up: ## Run database migrations
	migrate -path migrations -database "$(POSTGRES_DSN)" up

load-test: ## Run load test with k6
	k6 run loadtest.js

build: ## Build all binaries
	go build -ldflags="-s -w" -o bin/api cmd/api/main.go
	go build -ldflags="-s -w" -o bin/worker cmd/worker/main.go

clean: ## Clean build artifacts
	rm -rf bin/ tmp/