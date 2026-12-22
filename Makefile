SHELL := /bin/bash
VERSION := $(shell cat VERSION)
GO_LDFLAGS := -X github.com/yexca/dltree/backend/internal/buildinfo.Version=$(VERSION)
DOCKER_IMAGE ?= dltree:local
DEV_DIR := $(CURDIR)/.dev

.PHONY: check sensitive-check sensitive-check-history docs-check commits-check \
	backend-check backend-fmt backend-vet backend-test backend-test-full backend-build \
	frontend-install frontend-check frontend-build dev-backend dev-frontend \
	docker-build docker-build-multiarch smoke

## Everything portable
check: sensitive-check docs-check commits-check backend-check frontend-check

## Real data in Git (rules in scripts/check-sensitive.mjs)
# The self-test, then every file in the index.
sensitive-check:
	node --test scripts/check-sensitive.test.mjs
	node scripts/check-sensitive.mjs

# Every commit reachable from REVS, e.g. REVS=--branches.
REVS ?= HEAD
sensitive-check-history:
	node scripts/check-sensitive.mjs --history $(REVS)

## Links to files and headings, in Markdown and in code comments
# The self-test, then every file in the working tree.
docs-check:
	node --test scripts/check-doc-links.test.mjs
	node scripts/check-doc-links.mjs

## Commit subjects (format in docs/design/deployment.md#commit-format)
# The self-test, then every commit reachable from REVS that holds the check.
commits-check:
	node --test scripts/check-commits.test.mjs
	node scripts/check-commits.mjs $(REVS)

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
	mkdir -p $(DEV_DIR)/config $(DEV_DIR)/cache $(DEV_DIR)/downloads
	cd backend && DLTREE_HTTP_ADDR=127.0.0.1:7648 \
		DLTREE_CONFIG_DIR=$(DEV_DIR)/config DLTREE_CACHE_DIR=$(DEV_DIR)/cache \
		DLTREE_DOWNLOADS_DIR=$(DEV_DIR)/downloads \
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
# DOCKER_PLATFORM builds another platform, e.g. DOCKER_PLATFORM=linux/amd64.
DOCKER_PLATFORM ?=
DOCKER_PLATFORMS ?= linux/amd64,linux/arm64
# More docker build options, e.g. the layer cache in CI.
DOCKER_BUILD_FLAGS ?=

docker-build:
	docker build $(if $(DOCKER_PLATFORM),--platform $(DOCKER_PLATFORM)) $(DOCKER_BUILD_FLAGS) -t $(DOCKER_IMAGE) .

# Builds every published platform into the build cache without loading it.
docker-build-multiarch:
	docker buildx build --platform $(DOCKER_PLATFORMS) -t $(DOCKER_IMAGE) .

# Starts the image on a free local port with temporary (tmpfs) config, cache,
# downloads, and MEGAcmd directories, waits for Docker's health check, checks
# /healthz, GET /api/session, the Work Index health endpoint (without and with
# a token), and that the download queue is available (last, since it needs the
# downloads backend), then removes the container. MSYS2_ARG_CONV_EXCL keeps
# Git Bash on Windows from rewriting the container paths into Windows paths;
# other shells ignore it.
SMOKE_TOKEN := smoke-test-token
smoke: docker-build
	@set -euo pipefail; \
	body="$$(mktemp)"; cid=""; ok=""; \
	cleanup() { \
		if [ -n "$$cid" ]; then \
			[ -n "$$ok" ] || docker logs "$$cid" 2>&1 | tail -n 40; \
			docker rm -f "$$cid" >/dev/null; \
		fi; \
		rm -f "$$body"; \
	}; \
	trap cleanup EXIT; \
	cid="$$(MSYS2_ARG_CONV_EXCL='/config;/cache;/downloads;/root' docker run -d -p 127.0.0.1::7648 -e DLTREE_INDEX_TOKEN=$(SMOKE_TOKEN) \
		--tmpfs /config --tmpfs /cache --tmpfs /downloads --tmpfs /root/.megaCmd $(DOCKER_IMAGE))"; \
	echo "smoke: container $${cid:0:12} started"; \
	for i in $$(seq 60); do \
		health="$$(docker inspect -f '{{if .State.Health}}{{.State.Health.Status}}{{end}}/{{.State.Status}}' "$$cid")"; \
		case "$$health" in healthy/*) break ;; */exited|*/dead) echo "smoke: container stopped"; exit 1 ;; esac; \
		[ "$$i" -lt 60 ] || { echo "smoke: not healthy after 60s ($$health)"; exit 1; }; \
		sleep 1; \
	done; \
	base="http://$$(docker port "$$cid" 7648/tcp | head -n 1)"; \
	echo "smoke: healthy at $$base"; \
	check() { \
		want="$$1"; path="$$2"; shift 2; \
		code="$$(curl -sS -o "$$body" -w '%{http_code}' "$$@" "$$base$$path")"; \
		[ "$$code" = "$$want" ] || { echo "smoke: GET $$path: $$code, want $$want"; cat "$$body"; echo; exit 1; }; \
		echo "smoke: GET $$path -> $$code"; \
	}; \
	check 200 /healthz; \
	check 200 /; grep -q 'DLTree' "$$body"; \
	check 200 /api/session; grep -q '"authRequired"' "$$body"; \
	check 401 /work-index/v1/health; \
	check 200 /work-index/v1/health -H "Authorization: Bearer $(SMOKE_TOKEN)"; grep -q '"work-index"' "$$body"; \
	check 200 /api/downloads/queue; \
	grep -Eq '"available": ?true' "$$body" || { echo "smoke: downloads unavailable"; cat "$$body"; echo; exit 1; }; \
	ok=1; echo "smoke: ok"
