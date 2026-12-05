.PHONY: frontend backend build dev-backend dev-frontend test agent-image up

frontend:
	cd frontend && npm ci && npm run build
	rm -rf backend/internal/web/dist && mkdir -p backend/internal/web/dist
	cp -R frontend/out/. backend/internal/web/dist/
	touch backend/internal/web/dist/.gitkeep

backend:
	cd backend && CGO_ENABLED=0 go build -o ../bin/orchestra ./cmd/orchestra

build: frontend backend

test:
	cd backend && go vet ./... && go test ./...
	cd frontend && npx tsc --noEmit

# local development: backend on :8080 (CORS enabled), UI on :3000
dev-backend:
	cd backend && ORCHESTRA_DEV=1 ORCHESTRA_DATA_DIR=../data go run ./cmd/orchestra

dev-frontend:
	cd frontend && NEXT_PUBLIC_API_URL=http://localhost:8080 npm run dev

agent-image:
	docker build -t orchestra-agent:latest agent-image

up:
	docker compose -f deploy/docker-compose.yml --profile build build
	docker compose -f deploy/docker-compose.yml up -d
