.PHONY: build web backend dist release-notes dev-backend dev-frontend docker test test-backend test-web

# Version: the tag on a release commit (v1.2.0), else the last tag plus commits since and the commit
# (v1.2.0-3-gabc1234, "-dirty" with uncommitted changes), the commit alone before the first tag, "dev" without git.
GIT_VERSION = git describe --tags --match 'v[0-9]*' --always
VERSION ?= $(shell $(GIT_VERSION) --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X kanban/internal/app.version=$(VERSION)
DIST_PLATFORMS := linux/amd64 linux/arm64 darwin/amd64 darwin/arm64

build: web backend

web:
	cd frontend && npm ci && APP_VERSION=$(patsubst v%,%,$(filter-out dev,$(VERSION))) npm run build
	find backend/web/dist -mindepth 1 ! -name .gitkeep -delete
	cp -R frontend/dist/. backend/web/dist/

backend:
	cd backend && CGO_ENABLED=0 go build -ldflags="$(LDFLAGS)" -o ../bin/kanban ./cmd/kanban

# Release archives: dist/kanban-<version>-<os>-<arch>.tar.gz (binary, LICENSE, README.md) and dist/SHA256SUMS.
# Embeds what backend/web/dist holds, so run `make web VERSION=…` first.
dist:
	@test -f backend/web/dist/index.html || { echo "backend/web/dist is empty: run make web first"; exit 1; }
	set -e; for p in $(DIST_PLATFORMS); do \
	  os=$${p%/*}; arch=$${p#*/}; name=kanban-$(VERSION)-$$os-$$arch; \
	  mkdir -p dist/.stage/$$name; \
	  (cd backend && CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch go build -trimpath -ldflags="$(LDFLAGS)" \
	    -o ../dist/.stage/$$name/kanban ./cmd/kanban); \
	  cp LICENSE README.md dist/.stage/$$name/; \
	  tar -C dist/.stage -czf dist/$$name.tar.gz $$name; \
	done
	cd dist && if command -v sha256sum >/dev/null; then sha256sum kanban-$(VERSION)-*.tar.gz; \
	  else shasum -a 256 kanban-$(VERSION)-*.tar.gz; fi > SHA256SUMS

# Release notes: the commit subjects since the previous release tag (VERSION is the new tag).
release-notes:
	@prev=$$(git describe --tags --abbrev=0 --match 'v[0-9]*' "$(VERSION)^" 2>/dev/null || true); \
	echo "## Changes"; echo; git log --no-merges --format='- %s' $${prev:+$$prev..}$(VERSION)

# Development: run both, open http://localhost:5173 (Vite proxies /api to :8080)
dev-backend:
	cd backend && DATA_DIR=../data go run ./cmd/kanban

dev-frontend:
	cd frontend && npm run dev

docker:
	docker compose up -d --build

# Tests: Go (httptest against the real router, temp SQLite per test) + Vitest unit tests
test: test-backend test-web

test-backend:
	cd backend && go test -race -timeout 30m -count=1 ./...

test-web:
	cd frontend && npm test
