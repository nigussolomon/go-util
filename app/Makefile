.PHONY: run zod tidy swagger check dev-up dev-down dev-logs dev-reset

# Build, run, and (in dev mode) auto-restart on source changes.
run:
	./run.sh

# Generate Zod schemas from every *.dto.go file into web/schemas.
zod:
	./tools/gen zod --out ./web/schemas --dir ./internal/app/modules

dev-up:
	docker compose up -d

dev-down:
	docker compose down

dev-logs:
	docker compose logs -f

dev-reset:
	docker compose exec -T postgres psql -U $${POSTGRES_USER:-postgres} -d postgres -c "SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname='$${POSTGRES_DB:-go_util}' AND pid <> pg_backend_pid();" || true
	docker compose exec -T postgres psql -U $${POSTGRES_USER:-postgres} -d postgres -c "DROP DATABASE IF EXISTS $${POSTGRES_DB:-go_util};"
	docker compose exec -T postgres psql -U $${POSTGRES_USER:-postgres} -d postgres -c "CREATE DATABASE $${POSTGRES_DB:-go_util};"

tidy:
	go mod tidy

swagger:
	swag init -g docs.go -o ./docs -d ./ --parseInternal --parseDependency --parseDependencyLevel 2

check: tidy swagger
	go vet ./...
	go test ./...
	go build -o /dev/null ./...
