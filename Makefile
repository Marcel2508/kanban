.PHONY: build web backend dev-backend dev-frontend docker test test-backend test-web

build: web backend

web:
	cd frontend && npm ci && npm run build
	find backend/web/dist -mindepth 1 ! -name .gitkeep -delete
	cp -R frontend/dist/. backend/web/dist/

backend:
	cd backend && CGO_ENABLED=0 go build -o ../bin/kanban ./cmd/kanban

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
