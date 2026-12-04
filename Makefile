SHELL := /bin/bash
VERSION := $(shell cat VERSION)
GO_LDFLAGS := -X github.com/yexca/dltree/backend/internal/buildinfo.Version=$(VERSION)
DOCKER_IMAGE ?= dltree:local
DEV_DIR := $(CURDIR)/.dev

.PHONY: check backend-check backend-fmt backend-vet backend-test backend-test-full backend-build \
	frontend-install frontend-check frontend-build dev-backend dev-frontend docker-build smoke

## Everything portable
check: backend-check frontend-check

## Backend
backend-check: backend-fmt backend-vet backend-test

backend-fmt:
	@cd backend && out="$$(gofmt -l .)"; if [ -n "$$out" ]; then echo "gofmt needed:"; echo "$$out"; exit 1; fi

backend-vet:
	cd backend && go vet ./...

backend-test:
	cd backend && go test -short ./...

# Includes the slow performance tests skipped under -short.
backend-test-full:
	cd backend && go test ./...

backend-build:
	cd backend && CGO_ENABLED=0 go build -ldflags "$(GO_LDFLAGS)" -o ../bin/dltree ./cmd/dltree

dev-backend:
	mkdir -p $(DEV_DIR)/config $(DEV_DIR)/cache
	cd backend && DLTREE_HTTP_ADDR=127.0.0.1:7648 \
		DLTREE_CONFIG_DIR=$(DEV_DIR)/config DLTREE_CACHE_DIR=$(DEV_DIR)/cache \
		DLTREE_STATIC_DIR=$(CURDIR)/frontend/dist \
		go run -ldflags "$(GO_LDFLAGS)" ./cmd/dltree serve

## Frontend (scripts defined in frontend/package.json)
frontend-install:
	cd frontend && npm ci

frontend-check:
	cd frontend && npm run lint && npm run format:check && npm run typecheck && npm run test

frontend-build:
	cd frontend && npm run build

dev-frontend:
	cd frontend && npm run dev

## Docker (owned by the deployment task)
docker-build:
	docker build -t $(DOCKER_IMAGE) .

smoke:
	@echo "smoke: not implemented yet" && exit 1
