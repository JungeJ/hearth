SHELL := /bin/bash
GO ?= go
BASE_URL ?= http://127.0.0.1:8080
SERVER := server

.PHONY: help fmt lint server-test server-cover server-build server-run openapi-lint compose-config smoke load web-install web-check web-test web-build web-embed lint-all

help: ## Show available targets
	@grep -E '^[a-zA-Z_-]+:.*?## ' $(MAKEFILE_LIST) | awk 'BEGIN{FS=":.*?## "}{printf "%-18s %s\n", $$1, $$2}'

fmt: ## gofmt the server
	cd $(SERVER) && $(GO) fmt ./...

lint: ## gofmt check + go vet
	cd $(SERVER) && test -z "$$(gofmt -l .)" || { echo "gofmt needed:"; gofmt -l .; exit 1; }
	cd $(SERVER) && $(GO) vet ./...

server-test: ## Unit + integration tests (-race, coverage)
	cd $(SERVER) && $(GO) test -race -count=1 -coverpkg=./internal/... -coverprofile=coverage.out ./...
	@cd $(SERVER) && $(GO) tool cover -func=coverage.out | tail -1

server-cover: ## Per-package coverage summary
	cd $(SERVER) && $(GO) tool cover -func=coverage.out | sort -t: -k3 -n | tail -20

server-build: ## Static binaries (hearth, hearthctl)
	cd $(SERVER) && CGO_ENABLED=0 $(GO) build -trimpath -o bin/hearth ./cmd/hearth && \
		CGO_ENABLED=0 $(GO) build -trimpath -o bin/hearthctl ./cmd/hearthctl

server-run: ## Run the server locally (dev DB in /tmp)
	cd $(SERVER) && LISTEN_ADDR=:8080 DB_PATH=/tmp/hearth-dev.db DATA_DIR=/tmp \
		JWT_SECRET=dev-secret-dev-secret-dev-secret LOG_LEVEL=debug $(GO) run ./cmd/hearth

openapi-lint: ## Validate the API contract
	npx --yes @redocly/cli@latest lint protocol/openapi.yaml

compose-config: ## Validate docker-compose (requires docker)
	HEARTH_HOST=hearth.example.org JWT_SECRET=x docker compose --profile caddy config >/dev/null && echo "compose OK"

smoke: ## Post-deploy smoke test
	BASE_URL=$(BASE_URL) bash deploy/smoke.sh

load: ## k6 load test (needs k6 + a running test server)
	k6 run tests/load/k6-ingest.js

web-install: ## Install PWA dependencies (npm ci)
	cd web && npm ci

web-check: ## PWA lint + typecheck
	cd web && npm run lint && npm run typecheck

web-test: ## PWA unit tests (vitest)
	cd web && npm test

web-build: ## Build the PWA into web/build
	cd web && npm run build

web-embed: web-build ## Build the PWA and copy it into the server's embed dir (served at /app)
	find $(SERVER)/internal/webapp/dist -mindepth 1 ! -name .placeholder -exec rm -rf {} +
	cp -R web/build/. $(SERVER)/internal/webapp/dist/

lint-all: lint openapi-lint
