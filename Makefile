APP_NAME := multifinance-service
BINARY_PATH := bin/$(APP_NAME)
MAIN_PKG := ./cmd/api

.PHONY: help build run test test-race cover vet tidy swagger docker-up docker-down docker-logs clean

help: ## Show available make targets
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?## "}; {printf "  \033[36m%-15s\033[0m %s\n", $$1, $$2}'

build: ## Build API binary
	@mkdir -p bin
	go build -o $(BINARY_PATH) $(MAIN_PKG)

run: ## Run API server locally
	go run $(MAIN_PKG)

vet: ## Run go vet static analysis
	go vet ./...

test: ## Run unit tests
	go test -v ./...

test-race: ## Run unit & concurrency tests with race detector
	go test -race -v ./...

cover: ## Run tests with race detector and generate coverage report
	go test -race -coverprofile=coverage.out ./...
	go tool cover -func=coverage.out

tidy: ## Tidy and verify go.mod/go.sum
	go mod tidy

swagger: ## Generate OpenAPI/Swagger specs from handler annotations
	go tool swag init -d cmd/api,internal/delivery/http/handler,internal/delivery/http/dto,internal/domain -g main.go -o docs/swagger --packageName swaggerdocs --parseInternal

docker-up: ## Build and start Docker Compose stack (API + MySQL)
	docker compose up --build -d

docker-down: ## Stop Docker Compose stack
	docker compose down

docker-logs: ## Tail Docker Compose logs
	docker compose logs -f

clean: ## Remove build and coverage artifacts
	rm -rf bin coverage.out coverage.html
