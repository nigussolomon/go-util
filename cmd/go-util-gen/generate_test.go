package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func fullProject() Project {
	return Project{
		Name:         "acme-api",
		Module:       "github.com/acme/acme-api",
		Title:        "Acme API",
		LibsVersion:  "v0.1.0",
		LocalLibsDir: "../libs",
		DB:           "postgres",
		Feature:      Feature{Auth: true, Files: true, Notify: true, Pipes: true, Bots: true, Swagger: true},
	}
}

func contains(files []string, want string) bool {
	for _, f := range files {
		if f == want {
			return true
		}
	}
	return false
}

func TestFullPresetExcludesDemoPosts(t *testing.T) {
	p := fullProject()
	p.Feature = Feature{}
	if err := p.applyPreset("full"); err != nil {
		t.Fatal(err)
	}
	if p.Feature.CRUD {
		t.Fatal("full preset must not enable the demo posts entity")
	}
	dir := t.TempDir()
	files, err := Generate(p, dir, false, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, unwanted := range []string{
		"internal/model/post.go",
		"internal/app/modules/posts/posts.dto.go",
		"internal/app/modules/posts/post.service.go",
		"internal/app/modules/posts/post.controller.go",
		"internal/routes/posts.go",
	} {
		if contains(files, unwanted) {
			t.Errorf("full preset unexpectedly generated demo file %s", unwanted)
		}
	}
}

func TestGenerateMinimal(t *testing.T) {
	p := fullProject()
	p.Feature = Feature{Auth: true}
	dir := t.TempDir()
	files, err := Generate(p, dir, false, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"main.go", "go.mod", "skill.md", "AGENTS.md", ".env.example", "README.md",
		"internal/app/app.go", "internal/app/registry.go", "internal/routes/deps.go",
	} {
		if !contains(files, want) {
			t.Errorf("missing %s", want)
		}
	}
	for _, unwanted := range []string{
		"internal/app/modules/posts/post.controller.go",
		"internal/routes/posts.go", "internal/routes/swagger.go",
		"internal/app/util-config/config_pipe.go",
		"internal/app/util-config/config_bot.go",
		"internal/routes/bot.go",
		"internal/routes/notify.go", "internal/app/util-config/config_notify.go",
	} {
		if contains(files, unwanted) {
			t.Errorf("unexpected %s in minimal project", unwanted)
		}
	}
	data, err := os.ReadFile(filepath.Join(dir, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "github.com/nigussolomon/go-util/libs/go-pipe") {
		t.Error("minimal go.mod should not require go-pipe")
	}
	if strings.Contains(string(data), "github.com/nigussolomon/go-util/libs/go-bot") {
		t.Error("minimal go.mod should not require go-bot")
	}
	if !strings.Contains(string(data), "replace github.com/nigussolomon/go-util/libs/go-auth") {
		t.Error("local-libs-dir should emit replace directives")
	}
}

func TestGenerateFull(t *testing.T) {
	p := fullProject()
	p.Client.Enabled = true
	dir := t.TempDir()
	files, err := Generate(p, dir, false, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"internal/app/modules/.gitkeep",
		"internal/routes/files.go", "internal/routes/notify.go", "internal/routes/pipes.go", "internal/routes/bot.go", "internal/routes/swagger.go",
		"internal/app/util-config/config_bot.go",
		"docs/docs.go", "Makefile",
	} {
		if !contains(files, want) {
			t.Errorf("missing %s", want)
		}
	}
	// Module path and feature gating must be rendered, not left as template text.
	for _, rel := range []string{"main.go", "internal/app/registry.go", "internal/routes/deps.go"} {
		data, err := os.ReadFile(filepath.Join(dir, rel))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(data), "{{") {
			t.Errorf("%s contains unrendered template actions", rel)
		}
		if !strings.Contains(string(data), p.Module) && rel != "main.go" {
			t.Errorf("%s does not use the rendered module path", rel)
		}
	}
	skill, err := os.ReadFile(filepath.Join(dir, "skill.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(skill), p.Title) || !strings.Contains(string(skill), "example entity: none") {
		t.Error("skill.md did not reflect project features")
	}
	if strings.Contains(string(skill), "posts") {
		t.Error("fresh project skill.md should not mention the demo entity")
	}

	// Portal access must be fully wired in generated projects: the config field
	// and the Options assignment have to stay in sync with the templates.
	configGo, err := os.ReadFile(filepath.Join(dir, "internal/config/config.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(configGo), "PortalAccessEnabled") {
		t.Error("generated config.go is missing the PortalAccessEnabled field")
	}
	authConfig, err := os.ReadFile(filepath.Join(dir, "internal/app/util-config/config_auth.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(authConfig), "PortalAccess:") {
		t.Error("generated config_auth.go does not wire PortalAccess")
	}
	if !strings.Contains(string(configGo), "VerificationEnabled") {
		t.Error("generated config.go is missing the VerificationEnabled field")
	}
	if !strings.Contains(string(authConfig), "Verification:") {
		t.Error("generated config_auth.go does not wire Verification")
	}
	if !strings.Contains(string(configGo), "RequireCreateIdempotency") {
		t.Error("generated config.go is missing RequireCreateIdempotency")
	}
	databaseGo, err := os.ReadFile(filepath.Join(dir, "internal/config/database.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(databaseGo), "gocrud.MigrateContext") {
		t.Error("generated database.go does not run go-crud versioned migrations")
	}

	// Shared rate-limit store wiring must stay synchronized with the demo app.
	for _, want := range []string{
		"RateLimitStore", "RateLimitOnStoreError",
		"RateLimitCleanupInterval", "RateLimitCleanupBatch",
		"PrincipalRateLimits",
	} {
		if !strings.Contains(string(configGo), want) {
			t.Errorf("generated config.go is missing %s", want)
		}
	}
	if !strings.Contains(string(databaseGo), "MigrateRateLimit") {
		t.Error("generated database.go does not gate the rate-limit migration")
	}
	for _, want := range []string{"GORMRateLimitStore", "StoreErrorClosed", "PrincipalLimits"} {
		if !strings.Contains(string(authConfig), want) {
			t.Errorf("generated config_auth.go is missing %s", want)
		}
	}
	appGo, err := os.ReadFile(filepath.Join(dir, "internal/app/app.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(appGo), "StartRateLimitCleanup") {
		t.Error("generated app.go does not start the rate-limit cleanup job")
	}
	rateLimitUtil, err := os.ReadFile(filepath.Join(dir, "internal/app/util-config/rate_limit.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(rateLimitUtil), "NewRateLimitObserver") {
		t.Error("generated util-config is missing the rate-limit observer")
	}
	envExample, err := os.ReadFile(filepath.Join(dir, ".env.example"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(envExample), "AUTH_RATE_LIMIT_STORE") ||
		!strings.Contains(string(envExample), "AUTH_RATE_LIMIT_ON_STORE_ERROR") ||
		!strings.Contains(string(envExample), "AUTH_PRINCIPAL_RATE_LIMITS") {
		t.Error("generated .env.example is missing rate-limit settings")
	}

	// File retention and quotas must stay synchronized with the demo app.
	for _, want := range []string{
		"FilePendingTTL", "FileMaxPendingPerUser", "FileMaxUserBytes",
		"FileCleanupInterval", "FileCleanupBatch",
	} {
		if !strings.Contains(string(configGo), want) {
			t.Errorf("generated config.go is missing %s", want)
		}
	}
	filesConfig, err := os.ReadFile(filepath.Join(dir, "internal/app/util-config/config_files.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(filesConfig), "MaxPendingPerUser") ||
		!strings.Contains(string(filesConfig), "MaxUserBytes") {
		t.Error("generated config_files.go does not wire file quotas")
	}
	fileCleanup, err := os.ReadFile(filepath.Join(dir, "internal/app/util-config/file_cleanup.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(fileCleanup), "CleanupAbandonedUploads") {
		t.Error("generated file_cleanup.go does not call the cleanup helper")
	}
	if !strings.Contains(string(envExample), "FILE_PENDING_TTL_SECONDS") ||
		!strings.Contains(string(envExample), "FILE_MAX_USER_BYTES") {
		t.Error("generated .env.example is missing file retention settings")
	}

	notifyConfig, err := os.ReadFile(filepath.Join(dir, "internal/app/util-config/config_notify.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(notifyConfig), "gonotify.New") {
		t.Error("generated config_notify.go does not construct go-notify")
	}
	if !strings.Contains(string(configGo), "NotifyWorkersEnabled") {
		t.Error("generated config.go is missing notify worker config")
	}
	if !strings.Contains(string(notifyConfig), "WorkerOptions") {
		t.Error("generated config_notify.go does not wire notify workers")
	}
	if !strings.Contains(string(appGo), "StartWorkers") {
		t.Error("generated app.go does not start notify workers")
	}
	if !strings.Contains(string(envExample), "NOTIFY_WORKERS_ENABLED") {
		t.Error("generated .env.example is missing notify worker settings")
	}
	if !strings.Contains(string(envExample), "ENABLE_BOT") ||
		!strings.Contains(string(envExample), "BOT_TOKEN_ENCRYPTION_KEY") {
		t.Error("generated .env.example is missing go-bot settings")
	}
	goModFull, err := os.ReadFile(filepath.Join(dir, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(goModFull), "github.com/nigussolomon/go-util/libs/go-bot") {
		t.Error("full go.mod should require go-bot")
	}
	clientAPI, err := os.ReadFile(filepath.Join(dir, "clients/packages/api/src/api.ts"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(clientAPI), "createIdempotencyKey") {
		t.Error("generated client SDK does not expose secure idempotency keys")
	}
}

func TestDryRunWritesNothing(t *testing.T) {
	dir := t.TempDir()
	files, err := Generate(fullProject(), dir, false, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatal("dry run produced no file list")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatal("dry run wrote files")
	}
}

func TestGeneratePublishedVersionsByDefault(t *testing.T) {
	p := fullProject()
	p.LocalLibsDir = ""
	dir := t.TempDir()
	if _, err := Generate(p, dir, false, false); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "github.com/nigussolomon/go-util/libs/go-auth v0.1.0") {
		t.Error("expected published version requirement")
	}
	if strings.Contains(string(data), "=> ../libs") {
		t.Error("default generation should not emit replace directives")
	}
}

func TestDemoOverlayIncludesPosts(t *testing.T) {
	p := fullProject()
	p.Feature.CRUD = true // internal --demo switch used by make gen
	dir := t.TempDir()
	files, err := Generate(p, dir, false, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"internal/model/post.go",
		"internal/app/modules/posts/post.service.go",
		"internal/app/modules/posts/post.controller.go",
		"internal/routes/posts.go",
	} {
		if !contains(files, want) {
			t.Errorf("demo overlay missing %s", want)
		}
	}
	skill, err := os.ReadFile(filepath.Join(dir, "skill.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(skill), "example entity: yes (posts module)") {
		t.Error("demo skill.md should report the example entity")
	}
}

func TestGenerateCompose(t *testing.T) {
	withServices := fullProject()
	withServices.DB = "postgres"
	dir := t.TempDir()
	if _, err := Generate(withServices, dir, false, false); err != nil {
		t.Fatal(err)
	}
	compose, err := os.ReadFile(filepath.Join(dir, "docker-compose.yml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"postgres:", "minio:", "createbuckets:", "mailpit:", "postgres_data:", "minio_data:"} {
		if !strings.Contains(string(compose), want) {
			t.Errorf("compose missing %s", want)
		}
	}
	mk, err := os.ReadFile(filepath.Join(dir, "Makefile"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"dev-up:", "dev-down:", "dev-logs:", "dev-reset:"} {
		if !strings.Contains(string(mk), want) {
			t.Errorf("Makefile missing %s", want)
		}
	}
	env, err := os.ReadFile(filepath.Join(dir, ".env.example"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"POSTGRES_DB=go_util", "S3_ENDPOINT=http://localhost:9000", "VERIFICATION_ENABLED=false", "cp .env.example .env"} {
		if !strings.Contains(string(env), want) {
			t.Errorf(".env.example missing %s", want)
		}
	}

	sqliteOnly := fullProject()
	sqliteOnly.DB = "sqlite"
	sqliteOnly.Feature.Files = false
	dir2 := t.TempDir()
	if _, err := Generate(sqliteOnly, dir2, false, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir2, "docker-compose.yml")); !os.IsNotExist(err) {
		t.Error("sqlite project with no files should not generate a compose file")
	}
	env2, err := os.ReadFile(filepath.Join(dir2, ".env.example"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(env2), "DATABASE_DSN=:memory:") {
		t.Error("sqlite .env.example should use in-memory DSN")
	}
}

func TestGenerateDevRunnerAndRoot(t *testing.T) {
	p := fullProject()
	dir := t.TempDir()
	if _, err := Generate(p, dir, false, false); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(dir, "run.sh"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm()&0o100 == 0 {
		t.Error("run.sh should be executable")
	}
	runner, err := os.ReadFile(filepath.Join(dir, "run.sh"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"docker compose up -d", "go build -o", "dev watch enabled", "APP_ENV"} {
		if !strings.Contains(string(runner), want) {
			t.Errorf("run.sh missing %s", want)
		}
	}
	if strings.Contains(string(runner), "[[") {
		t.Error("run.sh contains unrendered template actions")
	}
	mainGo, err := os.ReadFile(filepath.Join(dir, "main.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(mainGo), `slog.Info("acme-api listening"`) {
		t.Error("main.go log should use the project name")
	}
	if strings.Contains(string(mainGo), "go-util demo listening") {
		t.Error("main.go still contains demo log text")
	}
	base, err := os.ReadFile(filepath.Join(dir, "internal/routes/base.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(base), `"name":   "acme-api"`) {
		t.Error("root handler should return project info")
	}
	pipes, err := os.ReadFile(filepath.Join(dir, "internal/routes/pipes.go"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(pipes), "Redirect(") {
		t.Error("go-pipe routes should not redirect the root")
	}
}

func TestSwaggerPersistsAuthorizationInDev(t *testing.T) {
	p := fullProject()
	dir := t.TempDir()
	if _, err := Generate(p, dir, false, false); err != nil {
		t.Fatal(err)
	}
	swagger, err := os.ReadFile(filepath.Join(dir, "internal/routes/swagger.go"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(swagger)
	if !strings.Contains(text, `d.Config.AppEnv == "dev"`) {
		t.Error("swagger route should persist authorization in dev mode")
	}
	if strings.Contains(text, `PersistAuthorization(d.Config.Debug)`) {
		t.Error("swagger route still ties persistence only to Debug")
	}
}

func TestModuleGenerationFromModel(t *testing.T) {
	dir := t.TempDir()
	p := fullProject()
	p.Name = "shop"
	p.Module = "github.com/acme/shop"
	p.Feature.CRUD = false
	if _, err := Generate(p, dir, false, false); err != nil {
		t.Fatal(err)
	}
	modelDir := filepath.Join(dir, "models")
	if err := os.MkdirAll(modelDir, 0o755); err != nil {
		t.Fatal(err)
	}
	model := `package models

// @gen:resource orders
// @gen:owner authorId
// @gen:filters title,status
// @gen:sorts createdAt,title

type Order struct {
	ID        uint   ` + "`gorm:\"primaryKey\" json:\"id\"`" + `
	Title     string ` + "`json:\"title\"`" + `
	Status    string ` + "`json:\"status,omitempty\"`" + `
	AuthorID  uint   ` + "`gorm:\"index\" json:\"authorId\"`" + `
	Secret    string ` + "`json:\"-\"`" + `
}
`
	if err := os.WriteFile(filepath.Join(modelDir, "order.go"), []byte(model), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := runModule([]string{"--project", dir, "./models/order.go"}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"internal/app/modules/orders/orders.dto.go",
		"internal/app/modules/orders/order.service.go",
		"internal/app/modules/orders/order.controller.go",
		"internal/routes/orders.go",
		"web/schemas/orders.ts",
		"go-util-gen.yaml",
	} {
		if _, err := os.Stat(filepath.Join(dir, want)); err != nil {
			t.Errorf("missing generated %s: %v", want, err)
		}
	}
	for _, rel := range []string{"internal/app/registry_modules_gen.go", "internal/routes/routes_modules_gen.go", "internal/config/database_modules_gen.go"} {
		data, err := os.ReadFile(filepath.Join(dir, rel))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(data), "Order") {
			t.Errorf("%s is not wired for Order", rel)
		}
	}
	dto, err := os.ReadFile(filepath.Join(dir, "internal/app/modules/orders/orders.dto.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(dto), "Title") || strings.Contains(string(dto), "Secret") {
		t.Errorf("DTO fields wrong: %s", dto)
	}
	manifest, err := os.ReadFile(filepath.Join(dir, "go-util-gen.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(manifest), "resource: orders") || !strings.Contains(string(manifest), `owner: "authorId"`) {
		t.Errorf("manifest missing module metadata: %s", manifest)
	}
}

func TestModulePermissionsDeclared(t *testing.T) {
	p := fullProject()
	p.Module = "github.com/acme/shop"
	p.Modules = []Module{{
		Name: "Order", Package: "orders", Resource: "orders", Table: "orders",
		ModelPath: "./models/order.go", ModelImport: "github.com/acme/shop/models",
		ModelAlias: "ordermodel", Entity: "ordermodel.Order",
	}}
	dir := t.TempDir()
	if _, err := Generate(p, dir, false, false); err != nil {
		t.Fatal(err)
	}
	registry, err := os.ReadFile(filepath.Join(dir, "internal/app/registry_modules_gen.go"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"changeStatus", "submit", "approve", "reject"} {
		if !strings.Contains(string(registry), `"`+want+`"`) {
			t.Errorf("registry_modules_gen missing permission %q", want)
		}
	}
}

func TestModuleShorthand(t *testing.T) {
	dir := t.TempDir()
	p := fullProject()
	p.Module = "github.com/acme/shop"
	if _, err := Generate(p, dir, false, false); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "models"), 0o755); err != nil {
		t.Fatal(err)
	}
	model := `package models

type Widget struct {
	ID uint ` + "`gorm:\"primaryKey\" json:\"id\"`" + `
	Name string ` + "`json:\"name\"`" + `
}
`
	if err := os.WriteFile(filepath.Join(dir, "models/widget.go"), []byte(model), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := runModule([]string{"--project", dir, "./models/widget.go"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "internal/app/modules/widgets/widgets.dto.go")); err != nil {
		t.Fatal(err)
	}
}

func TestClientGeneratedByDefaultAndCanBeSkipped(t *testing.T) {
	dir := t.TempDir()
	if err := run([]string{"--no-git", "--module", "github.com/acme/shop", "--out", dir, "shop"}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"clients/package.json",
		"clients/apps/admin/src/App.tsx",
		"clients/apps/web/src/App.tsx",
		"clients/packages/api/src/store.ts",
		"clients/packages/auth/src/context.tsx",
		"clients/packages/schemas/src/index.ts",
		"clients/skill.md",
	} {
		if _, err := os.Stat(filepath.Join(dir, want)); err != nil {
			t.Errorf("missing default client file %s: %v", want, err)
		}
	}
	manifest, err := os.ReadFile(filepath.Join(dir, "go-util-gen.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(manifest), "enabled: true") || !strings.Contains(string(manifest), "preset: \"b312h4lnDk\"") {
		t.Errorf("manifest missing client settings: %s", manifest)
	}

	dir2 := t.TempDir()
	if err := run([]string{"--no-git", "--no-client", "--module", "github.com/acme/min", "--out", dir2, "min"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir2, "clients")); !os.IsNotExist(err) {
		t.Error("--no-client should not create clients/")
	}
}

func TestClientCanBeAddedLater(t *testing.T) {
	dir := t.TempDir()
	if err := run([]string{"--no-git", "--no-client", "--module", "github.com/acme/min", "--out", dir, "min"}); err != nil {
		t.Fatal(err)
	}
	if err := runClient([]string{"--project", dir}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"clients/package.json", "clients/packages/api/src/store.ts"} {
		if _, err := os.Stat(filepath.Join(dir, want)); err != nil {
			t.Errorf("client add missing %s: %v", want, err)
		}
	}
}

func TestClientAddRegeneratesExistingModuleEndpoint(t *testing.T) {
	dir := t.TempDir()
	if err := run([]string{"--no-git", "--no-client", "--module", "github.com/acme/shop", "--out", dir, "shop"}); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "models"), 0o755); err != nil {
		t.Fatal(err)
	}
	model := `package models

// @gen:resource orders

type Order struct {
	ID uint ` + "`gorm:\"primaryKey\" json:\"id\"`" + `
	Name string ` + "`json:\"name\"`" + `
}
`
	if err := os.WriteFile(filepath.Join(dir, "models/order.go"), []byte(model), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := runModule([]string{"--project", dir, "./models/order.go"}); err != nil {
		t.Fatal(err)
	}
	if err := runClient([]string{"--project", dir}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "clients/packages/api/src/endpoints/orders.ts")); err != nil {
		t.Fatal(err)
	}
}

func TestModuleGeneratesClientEndpoint(t *testing.T) {
	dir := t.TempDir()
	if err := run([]string{"--no-git", "--module", "github.com/acme/shop", "--out", dir, "shop"}); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "models"), 0o755); err != nil {
		t.Fatal(err)
	}
	model := `package models

// @gen:resource orders

type Order struct {
	ID uint ` + "`gorm:\"primaryKey\" json:\"id\"`" + `
	Name string ` + "`json:\"name\"`" + `
}
`
	if err := os.WriteFile(filepath.Join(dir, "models/order.go"), []byte(model), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := runModule([]string{"--project", dir, "./models/order.go"}); err != nil {
		t.Fatal(err)
	}
	endpoint, err := os.ReadFile(filepath.Join(dir, "clients/packages/api/src/endpoints/orders.ts"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(endpoint), "useGetOrdersQuery") ||
		!strings.Contains(string(endpoint), "taggedApi.injectEndpoints") ||
		!strings.Contains(string(endpoint), "CreateOrder") ||
		!strings.Contains(string(endpoint), "idempotencyHeaders") {
		t.Errorf("client endpoint missing hooks/types: %s", endpoint)
	}
	index, err := os.ReadFile(filepath.Join(dir, "clients/packages/api/src/endpoints/index.ts"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(index), `export * from "./generated"`) {
		t.Errorf("endpoint index missing generated export: %s", index)
	}
	genIndex, err := os.ReadFile(filepath.Join(dir, "clients/packages/api/src/endpoints/generated.ts"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(genIndex), `export * from "./orders"`) {
		t.Errorf("generated endpoint index not updated: %s", genIndex)
	}
}

func TestModulePreservesCustomEditsAndPreviousModules(t *testing.T) {
	dir := t.TempDir()
	if err := run([]string{"--no-git", "--preset", "full", "--module", "github.com/acme/shop", "--out", dir, "shop"}); err != nil {
		t.Fatal(err)
	}
	seedPath := filepath.Join(dir, "internal/app/seed.go")
	customMarker := "\n// CUSTOM_USER_EDIT\n"
	origSeed, err := os.ReadFile(seedPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(seedPath, append(origSeed, []byte(customMarker)...), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "models"), 0o755); err != nil {
		t.Fatal(err)
	}
	orderModel := `package models
import (
	"time"
	"gorm.io/gorm"
)
// @gen:resource orders
type Order struct {
	ID        uint           ` + "`gorm:\"primaryKey\" json:\"id\"`" + `
	Title     string         ` + "`json:\"title\"`" + `
	CreatedAt time.Time      ` + "`json:\"createdAt\"`" + `
	UpdatedAt time.Time      ` + "`json:\"updatedAt\"`" + `
	DeletedAt gorm.DeletedAt ` + "`gorm:\"index\" json:\"deletedAt,omitempty\"`" + `
}
`
	widgetModel := `package models
// @gen:resource widgets
type Widget struct {
	ID   uint   ` + "`gorm:\"primaryKey\" json:\"id\"`" + `
	Name string ` + "`json:\"name\"`" + `
}
`
	if err := os.WriteFile(filepath.Join(dir, "models/order.go"), []byte(orderModel), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "models/widget.go"), []byte(widgetModel), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := runModule([]string{"--project", dir, "./models/order.go"}); err != nil {
		t.Fatal(err)
	}
	if err := runModule([]string{"--project", dir, "./models/widget.go"}); err != nil {
		t.Fatal(err)
	}
	afterSeed, err := os.ReadFile(seedPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(afterSeed), "CUSTOM_USER_EDIT") {
		t.Fatal("runModule overwrote hand-edited seed.go")
	}
	dto, err := os.ReadFile(filepath.Join(dir, "internal/app/modules/orders/orders.dto.go"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(dto), `"time"`) || strings.Contains(string(dto), "DeletedAt") {
		t.Fatalf("orders.dto.go should not import unused time or include DeletedAt:\n%s", dto)
	}
	genIndex, err := os.ReadFile(filepath.Join(dir, "clients/packages/api/src/endpoints/generated.ts"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(genIndex), `./orders`) || !strings.Contains(string(genIndex), `./widgets`) {
		t.Fatalf("generated.ts dropped previous module:\n%s", genIndex)
	}
	manifest, err := loadManifest(filepath.Join(dir, manifestName))
	if err != nil {
		t.Fatal(err)
	}
	if !manifest.Feature.Notify {
		t.Fatal("loadManifest dropped features.notify")
	}
	if !manifest.Feature.Bots {
		t.Fatal("loadManifest dropped features.bots")
	}
}

func TestDryRunWithoutNoGitDoesNotFail(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "never-created")
	if err := run([]string{"--dry-run", "--module", "github.com/acme/dry", "--out", dir, "dry"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("--dry-run should not create output directory")
	}
}

func TestGeneratedPresetsCompileAndTest(t *testing.T) {
	libsDir, err := filepath.Abs("../../libs")
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name string
		args []string
		mod  bool
	}{
		{name: "minimal", args: []string{"--preset", "minimal", "--no-client"}},
		{name: "full", args: []string{"--preset", "full", "--no-client"}, mod: true},
		{name: "sqlite", args: []string{"--preset", "minimal", "--db", "sqlite", "--no-client"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			args := append([]string{"--no-git", "--local-libs-dir", libsDir, "--module", "github.com/acme/" + tc.name, "--out", dir}, tc.args...)
			args = append(args, tc.name+"-api")
			if err := run(args); err != nil {
				t.Fatal(err)
			}
			if tc.mod {
				if err := os.MkdirAll(filepath.Join(dir, "models"), 0o755); err != nil {
					t.Fatal(err)
				}
				model := `package models
import "time"
// @gen:resource orders
type Order struct {
	ID        uint      ` + "`gorm:\"primaryKey\" json:\"id\"`" + `
	Title     string    ` + "`json:\"title\"`" + `
	CreatedAt time.Time ` + "`json:\"createdAt\"`" + `
	UpdatedAt time.Time ` + "`json:\"updatedAt\"`" + `
}
`
				if err := os.WriteFile(filepath.Join(dir, "models/order.go"), []byte(model), 0o644); err != nil {
					t.Fatal(err)
				}
				if err := runModule([]string{"--project", dir, "./models/order.go"}); err != nil {
					t.Fatal(err)
				}
			}
			tidy := exec.Command("go", "mod", "tidy")
			tidy.Dir = dir
			if out, err := tidy.CombinedOutput(); err != nil {
				t.Fatalf("go mod tidy failed: %v\n%s", err, out)
			}
			testCmd := exec.Command("go", "test", "./...")
			testCmd.Dir = dir
			if out, err := testCmd.CombinedOutput(); err != nil {
				t.Fatalf("go test ./... failed: %v\n%s", err, out)
			}
		})
	}
}

func TestClientOnZeroModuleProjectWithoutModulesDir(t *testing.T) {
	dir := t.TempDir()
	if err := run([]string{"--no-git", "--no-client", "--module", "github.com/acme/empty", "--out", dir, "empty"}); err != nil {
		t.Fatal(err)
	}
	modulesDir := filepath.Join(dir, "internal", "app", "modules")
	if err := os.RemoveAll(modulesDir); err != nil {
		t.Fatal(err)
	}
	if err := runZod([]string{"--dir", modulesDir, "--out", filepath.Join(dir, "web", "schemas")}); err != nil {
		t.Fatalf("runZod on missing directory should succeed cleanly, got: %v", err)
	}
	if err := runClient([]string{"--project", dir}); err != nil {
		t.Fatalf("runClient on 0-module project without modules dir failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "clients", "package.json")); err != nil {
		t.Fatalf("expected client workspace to be created: %v", err)
	}
}

func TestManifestForcePreservesModuleClientEndpoints(t *testing.T) {
	dir := t.TempDir()
	if err := run([]string{"--no-git", "--module", "github.com/acme/shop", "--out", dir, "shop"}); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "models"), 0o755); err != nil {
		t.Fatal(err)
	}
	model := `package models

// @gen:resource orders

type Order struct {
	ID   uint   ` + "`gorm:\"primaryKey\" json:\"id\"`" + `
	Name string ` + "`json:\"name\"`" + `
}
`
	if err := os.WriteFile(filepath.Join(dir, "models", "order.go"), []byte(model), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := runModule([]string{"--project", dir, "./models/order.go"}); err != nil {
		t.Fatal(err)
	}

	// Regenerating from the manifest with --force must preserve module endpoints,
	// endpoints/generated.ts exports, and generated Zod schemas.
	if err := run([]string{"--manifest", filepath.Join(dir, manifestName), "--out", dir, "--force"}); err != nil {
		t.Fatal(err)
	}
	endpointPath := filepath.Join(dir, "clients", "packages", "api", "src", "endpoints", "orders.ts")
	if _, err := os.Stat(endpointPath); err != nil {
		t.Fatalf("module client endpoint missing after --manifest --force: %v", err)
	}
	genIndex, err := os.ReadFile(filepath.Join(dir, "clients", "packages", "api", "src", "endpoints", "generated.ts"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(genIndex), `export * from "./orders"`) {
		t.Fatalf("generated.ts lost orders export after --manifest --force:\n%s", genIndex)
	}
	if _, err := os.Stat(filepath.Join(dir, "clients", "packages", "schemas", "src", "orders.ts")); err != nil {
		t.Fatalf("zod schema missing after --manifest --force: %v", err)
	}
}

func TestWriteModuleFilesRefusesOverwriteWithoutModifyingWiring(t *testing.T) {
	dir := t.TempDir()
	p := fullProject()
	p.Name = "shop"
	p.Module = "github.com/acme/shop"
	if _, err := Generate(p, dir, false, false); err != nil {
		t.Fatal(err)
	}

	wiringPaths := []string{
		manifestName,
		"internal/app/registry_modules_gen.go",
		"internal/routes/routes_modules_gen.go",
		"internal/config/database_modules_gen.go",
	}
	before := make(map[string]string, len(wiringPaths))
	for _, rel := range wiringPaths {
		data, err := os.ReadFile(filepath.Join(dir, rel))
		if err != nil {
			t.Fatal(err)
		}
		before[rel] = string(data)
	}

	// Pre-create one target module file so writeModuleFiles without --force fails.
	existingRoute := filepath.Join(dir, "internal", "routes", "orders.go")
	if err := os.WriteFile(existingRoute, []byte("// hand-edited route\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	mod := Module{
		Name: "Order", Package: "orders", Resource: "orders", Table: "orders",
		ModelPath: "./models/order.go", ModelImport: "github.com/acme/shop/models",
		ModelAlias: "ordermodel", Entity: "ordermodel.Order",
	}
	p.Modules = append(p.Modules, mod)

	_, err := writeModuleFiles(p, mod, dir, false, false)
	if err == nil || !strings.Contains(err.Error(), "refusing to overwrite") {
		t.Fatalf("expected refusing to overwrite error, got: %v", err)
	}
	for _, rel := range wiringPaths {
		after, err := os.ReadFile(filepath.Join(dir, rel))
		if err != nil {
			t.Fatal(err)
		}
		if string(after) != before[rel] {
			t.Errorf("%s was modified even though writeModuleFiles failed", rel)
		}
	}
	routeAfter, err := os.ReadFile(existingRoute)
	if err != nil {
		t.Fatal(err)
	}
	if string(routeAfter) != "// hand-edited route\n" {
		t.Errorf("existing module file was modified: %s", routeAfter)
	}
}

func TestTitleWithQuotesRendersValidClientJSON(t *testing.T) {
	dir := t.TempDir()
	p := fullProject()
	p.Title = `Acme "Pro" API`
	p.Client.Enabled = true
	if _, err := Generate(p, dir, false, false); err != nil {
		t.Fatal(err)
	}

	clientCfgRaw, err := os.ReadFile(filepath.Join(dir, "clients", "client.config.json"))
	if err != nil {
		t.Fatal(err)
	}
	var clientCfg struct {
		App struct {
			Name    string `json:"name"`
			Tagline string `json:"tagline"`
		} `json:"app"`
	}
	if err := json.Unmarshal(clientCfgRaw, &clientCfg); err != nil {
		t.Fatalf("client.config.json is invalid JSON: %v\n%s", err, clientCfgRaw)
	}
	if clientCfg.App.Name != `Acme "Pro" API` {
		t.Errorf("unexpected app.name: %q", clientCfg.App.Name)
	}
	if clientCfg.App.Tagline != `Acme "Pro" API workspace` {
		t.Errorf("unexpected app.tagline: %q", clientCfg.App.Tagline)
	}

	portalCfgRaw, err := os.ReadFile(filepath.Join(dir, "clients", "apps", "admin", "portal.config.json"))
	if err != nil {
		t.Fatal(err)
	}
	var portalCfg struct {
		Name       string `json:"name"`
		Workspaces []struct {
			Name string `json:"name"`
		} `json:"workspaces"`
	}
	if err := json.Unmarshal(portalCfgRaw, &portalCfg); err != nil {
		t.Fatalf("portal.config.json is invalid JSON: %v\n%s", err, portalCfgRaw)
	}
	if portalCfg.Name != `Acme "Pro" API Admin` {
		t.Errorf("unexpected portal name: %q", portalCfg.Name)
	}
	if len(portalCfg.Workspaces) == 0 || portalCfg.Workspaces[0].Name != `Acme "Pro" API Admin` {
		t.Errorf("unexpected workspace name: %+v", portalCfg.Workspaces)
	}
}

func TestAdminSidebarPipelinesLinkFeatureFlag(t *testing.T) {
	for _, tc := range []struct {
		name      string
		withPipes bool
	}{
		{name: "with_pipes", withPipes: true},
		{name: "without_pipes", withPipes: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			p := fullProject()
			p.Feature.Pipes = tc.withPipes
			p.Client.Enabled = true
			if _, err := Generate(p, dir, false, false); err != nil {
				t.Fatal(err)
			}

			clientCfgRaw, err := os.ReadFile(filepath.Join(dir, "clients", "client.config.json"))
			if err != nil {
				t.Fatal(err)
			}
			var clientCfg struct {
				Features map[string]bool `json:"features"`
			}
			if err := json.Unmarshal(clientCfgRaw, &clientCfg); err != nil {
				t.Fatalf("client.config.json invalid JSON: %v", err)
			}
			if got := clientCfg.Features["pipes"]; got != tc.withPipes {
				t.Errorf("features.pipes = %v, want %v", got, tc.withPipes)
			}

			portalCfgRaw, err := os.ReadFile(filepath.Join(dir, "clients", "apps", "admin", "portal.config.json"))
			if err != nil {
				t.Fatal(err)
			}
			var portalCfg struct {
				Navigation []struct {
					Items []struct {
						Title      string `json:"title"`
						URL        string `json:"url"`
						External   bool   `json:"external"`
						Permission string `json:"permission"`
					} `json:"items"`
				} `json:"navigation"`
			}
			if err := json.Unmarshal(portalCfgRaw, &portalCfg); err != nil {
				t.Fatalf("portal.config.json invalid JSON: %v", err)
			}
			var found bool
			for _, section := range portalCfg.Navigation {
				for _, item := range section.Items {
					if item.URL == "/api/pipes/ui/" {
						found = true
						if !item.External || item.Permission != "admin.access" {
							t.Errorf("unexpected pipelines item: %+v", item)
						}
					}
				}
			}
			if !found {
				t.Error("portal.config.json missing /api/pipes/ui/ navigation item")
			}
		})
	}
}

func TestAdminSidebarBotsLinkFeatureFlag(t *testing.T) {
	for _, tc := range []struct {
		name     string
		withBots bool
	}{
		{name: "with_bots", withBots: true},
		{name: "without_bots", withBots: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			p := fullProject()
			p.Feature.Bots = tc.withBots
			p.Client.Enabled = true
			if _, err := Generate(p, dir, false, false); err != nil {
				t.Fatal(err)
			}

			clientCfgRaw, err := os.ReadFile(filepath.Join(dir, "clients", "client.config.json"))
			if err != nil {
				t.Fatal(err)
			}
			var clientCfg struct {
				Features map[string]bool `json:"features"`
			}
			if err := json.Unmarshal(clientCfgRaw, &clientCfg); err != nil {
				t.Fatalf("client.config.json invalid JSON: %v", err)
			}
			if got := clientCfg.Features["bots"]; got != tc.withBots {
				t.Errorf("features.bots = %v, want %v", got, tc.withBots)
			}

			portalCfgRaw, err := os.ReadFile(filepath.Join(dir, "clients", "apps", "admin", "portal.config.json"))
			if err != nil {
				t.Fatal(err)
			}
			var portalCfg struct {
				Navigation []struct {
					Items []struct {
						Title      string `json:"title"`
						URL        string `json:"url"`
						External   bool   `json:"external"`
						Permission string `json:"permission"`
					} `json:"items"`
				} `json:"navigation"`
			}
			if err := json.Unmarshal(portalCfgRaw, &portalCfg); err != nil {
				t.Fatalf("portal.config.json invalid JSON: %v", err)
			}
			var found bool
			for _, section := range portalCfg.Navigation {
				for _, item := range section.Items {
					if item.URL == "/api/bots/ui/" {
						found = true
						if !item.External || item.Permission != "admin.access" {
							t.Errorf("unexpected bots item: %+v", item)
						}
					}
				}
			}
			if !found {
				t.Error("portal.config.json missing /api/bots/ui/ navigation item")
			}
		})
	}
}

func TestGeneratedAppBaselineFingerprintIndependentOfLibsVersion(t *testing.T) {
	for _, libsVersion := range []string{"v0.1.22", "v0.9.0"} {
		t.Run(libsVersion, func(t *testing.T) {
			p := fullProject()
			p.LibsVersion = libsVersion
			dir := t.TempDir()
			if _, err := Generate(p, dir, false, false); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(filepath.Join(dir, "internal/config/migrations.go"))
			if err != nil {
				t.Fatal(err)
			}
			content := string(data)
			if !strings.Contains(content, `Fingerprint:          "v0.1.21"`) {
				t.Fatalf("migrations.go did not preserve v0.1.21 baseline fingerprint:\n%s", content)
			}
			if !strings.Contains(content, `AcceptedFingerprints: []string{"v0.1.19", "v0.1.20"}`) {
				t.Fatalf("migrations.go missing v0.1.19/v0.1.20 accepted fingerprints:\n%s", content)
			}
			if strings.Contains(content, libsVersion) {
				t.Fatalf("migrations.go coupled baseline fingerprint to LibsVersion %s:\n%s", libsVersion, content)
			}
		})
	}
}
