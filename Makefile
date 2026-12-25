MODULES := ./libs/go-error ./libs/go-audit ./libs/go-auth ./libs/go-bot ./libs/go-crud ./libs/go-file ./libs/go-migrate ./libs/go-notify ./libs/go-pipe ./app ./cmd/go-util-gen

# e2e harness connection defaults (override to match your local/CI infra).
POSTGRES_USER      ?= postgres
POSTGRES_PASSWORD  ?= postgres
POSTGRES_DB        ?= go_util
POSTGRES_PORT      ?= 5432
MINIO_ROOT_USER    ?= minioadmin
MINIO_ROOT_PASSWORD ?= minioadmin
MINIO_PORT         ?= 9000
S3_BUCKET          ?= go-util
E2E_S3_ENDPOINT   ?= http://localhost:$(MINIO_PORT)

.PHONY: build test vet fmt fmt-check security-check check db-up db-down db-logs swagger swagger-check e2e-reset e2e e2e-pipe e2e-bot ui-build ui-check bot-ui-build bot-ui-check gen gen-check hooks-install hooks-uninstall

hooks-install:
	git config core.hooksPath .githooks
	chmod +x .githooks/pre-commit .githooks/pre-push
	@echo "Installed git hooks at $$(git rev-parse --show-toplevel)/.githooks"

hooks-uninstall:
	git config --unset core.hooksPath 2>/dev/null || true
	@echo "Removed the repository git hooks path"

# Run a go command once per workspace module. `./...` is not resolvable from the
# workspace root (no module there), so each module is entered explicitly.
define per-module
	@for m in $(MODULES); do \
		echo "==> $$m: $(1)"; \
		(cd $$m && $(1)) || exit 1; \
	done
endef

build:
	$(call per-module,go build -o /dev/null ./...)

test:
	$(call per-module,go test ./...)

vet:
	$(call per-module,go vet ./...)

fmt:
	gofmt -w .

fmt-check:
	@test -z "$$(gofmt -l .)" || (echo "gofmt needed:"; gofmt -l .; exit 1)

# Guard the demo/generated file wiring: without this flag, any files.read
# holder can list and download another user's files (read-side ownership gap).
security-check:
	@files=$$(grep -rlE 'gofile\.Options[[:space:]]*\{' app cmd/go-util-gen/templates \
	          --include='*.go' --include='*.tmpl' | grep -v '_test\.' || true); \
	if [ -z "$$files" ]; then \
		echo "security-check: no gofile.Options literals found; guard did not verify anything"; exit 1; \
	fi; \
	for f in $$files; do \
		opts=$$(grep -oE 'gofile\.Options[[:space:]]*\{' "$$f" | wc -l); \
		flags=$$(grep -oE 'EnforceReadOwnership:[[:space:]]+true' "$$f" | wc -l); \
		if [ "$$flags" -lt "$$opts" ]; then \
			echo "$$f: $$opts gofile.Options literal(s) but only $$flags EnforceReadOwnership: true"; exit 1; \
		fi; \
	done

# Local gate: mirrors CI (formatting, vet, tests, build, security, template drift).
check: fmt-check vet test build security-check gen-check

db-up:
	docker compose -f db/docker-compose.yml up -d

db-down:
	docker compose -f db/docker-compose.yml down

db-logs:
	docker compose -f db/docker-compose.yml logs -f

# Generate the OpenAPI/Swagger document for the demo app. Parses the demo app and
# the local library modules (via --parseDependency, which honors the go.mod replace
# directives) so library endpoints are documented automatically.
swagger:
	cd app && swag init -g docs.go -o ./docs \
	  -d ./,../libs/go-auth,../libs/go-crud,../libs/go-file,../libs/go-notify,../libs/go-error \
	  --parseInternal --parseDependency

# Fail CI if the committed docs are out of date with the source annotations.
swagger-check: swagger
	@git diff --exit-code -- app/docs || (echo "swagger docs are stale - run 'make swagger'"; exit 1)

# Drop and recreate the e2e database so every run starts from a known state.
# The demo app re-applies migrations + seed on boot, so no fixture loading is
# needed. Existing connections are terminated first so the drop cannot block.
e2e-reset:
	@PGPASSWORD=$(POSTGRES_PASSWORD) psql -h localhost -p $(POSTGRES_PORT) -U $(POSTGRES_USER) -d postgres -qc "SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname='$(POSTGRES_DB)' AND pid <> pg_backend_pid();" >/dev/null 2>&1 || true
	@PGPASSWORD=$(POSTGRES_PASSWORD) psql -h localhost -p $(POSTGRES_PORT) -U $(POSTGRES_USER) -d postgres -qc "DROP DATABASE IF EXISTS $(POSTGRES_DB);" >/dev/null 2>&1 || true
	@PGPASSWORD=$(POSTGRES_PASSWORD) psql -h localhost -p $(POSTGRES_PORT) -U $(POSTGRES_USER) -d postgres -qc "CREATE DATABASE $(POSTGRES_DB);" >/dev/null 2>&1

# Black-box verification gate: run the real `app` binary against fresh
# Postgres + MinIO and assert every claimed library feature. `e2e/` is a
# stdlib-only module kept OUT of $(MODULES) so `make check` never runs it.
e2e: e2e-reset
	cd e2e && E2E_DB_DSN="host=localhost user=$(POSTGRES_USER) password=$(POSTGRES_PASSWORD) dbname=$(POSTGRES_DB) port=$(POSTGRES_PORT) sslmode=disable" \
	  E2E_S3_ENDPOINT="$(E2E_S3_ENDPOINT)" \
	  E2E_S3_REGION=us-east-1 \
	  E2E_S3_BUCKET=$(S3_BUCKET) \
	  E2E_S3_ACCESS_KEY=$(MINIO_ROOT_USER) \
	  E2E_S3_SECRET_KEY=$(MINIO_ROOT_PASSWORD) \
	  E2E_S3_PUBLIC_URL="http://localhost:$(MINIO_PORT)/$(S3_BUCKET)" \
	  go test ./... -count=1 -timeout 600s

# Black-box end-to-end suite for go-pipe: real REST/DB/CSV sources, two GORM DBs,
# and a durable audit sink. Tagged so it stays out of the fast `make check` loop.
e2e-pipe:
	cd libs/go-pipe && go test -tags e2e ./e2e/... -count=1 -timeout 300s

# Black-box verification gate for go-bot: real demo binary, Postgres, durable
# webhook routing, deduplication, RBAC management, and secret rotation.
e2e-bot: e2e-reset
	cd e2e && E2E_DB_DSN="host=localhost user=$(POSTGRES_USER) password=$(POSTGRES_PASSWORD) dbname=$(POSTGRES_DB) port=$(POSTGRES_PORT) sslmode=disable" \
	  go test -count=1 -timeout 600s -run '^TestBot' ./...

# Build the embedded go-pipe React UI into libs/go-pipe/webui (committed output).
ui-build:
	cd libs/go-pipe/ui && npm ci && npm run build

# Fail if the committed webui output is stale relative to the React source. The
# copy-then-rebuild diff is git-state-independent, so it also works before the
# assets have been committed.
ui-check:
	@tmp=$$(mktemp -d); trap 'rm -rf "$$tmp"' EXIT; \
	cp -R libs/go-pipe/webui/. "$$tmp/"; \
	$(MAKE) ui-build; \
	diff -r "$$tmp" libs/go-pipe/webui || { echo "webui is stale - run 'make ui-build'"; exit 1; }

# Build the embedded go-bot React UI into libs/go-bot/webui (committed output).
bot-ui-build:
	cd libs/go-bot/ui && npm ci && npm run build

# Fail if the committed go-bot webui output is stale relative to its source.
bot-ui-check:
	@tmp=$$(mktemp -d); trap 'rm -rf "$$tmp"' EXIT; \
	cp -R libs/go-bot/webui/. "$$tmp/"; \
	$(MAKE) bot-ui-build; \
	diff -r "$$tmp" libs/go-bot/webui || { echo "go-bot webui is stale - run 'make bot-ui-build'"; exit 1; }

# Regenerate the demo app from the go-util-gen templates (single source of truth).
# go.mod/go.sum and docs/docs.go are tool output and are normalized afterwards.
gen:
	cd cmd/go-util-gen && go run . new \
	  --module github.com/nigussolomon/go-util-demo \
	  --title 'go-util demo API' \
	  --preset full \
	  --local-libs-dir ../libs \
	  --demo --force --out ../../app go-util-demo
	cd app && go mod tidy
	$(MAKE) swagger

# Fail if app/ has drifted from the generator templates (source files only).
gen-check:
	@tmp=$$(mktemp -d); trap 'rm -rf "$$tmp"' EXIT; \
	(cd cmd/go-util-gen && go run . new \
	  --module github.com/nigussolomon/go-util-demo \
	  --title 'go-util demo API' \
	  --preset full \
	  --local-libs-dir ../libs \
	  --demo --no-git --out "$$tmp/app" go-util-demo >/dev/null); \
	diff -r -x go.sum -x go.mod -x docs.go -x swagger.json -x swagger.yaml -x node_modules -x dist -x .turbo -x .env "$$tmp/app" app \
	  || { echo "app/ is stale - run 'make gen'"; exit 1; }
