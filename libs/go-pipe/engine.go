package gopipe

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"strings"
	"time"

	goaudit "github.com/nigussolomon/go-audit"
	goerror "github.com/nigussolomon/go-error"
)

// Engine is the pipe runtime. It is constructed once with the two persistence
// planes (data + control), the audit sink, and the secret resolver.
type Engine struct {
	opts      Options
	control   *controlStore
	auditSink goaudit.Sink
	store     *secretStore
	data      *dataExplorer
	projects  *projectStore
}

// New constructs an Engine, auto-migrates the durable control store, and wraps the
// audit sink in an async batcher so audit writes never block a run.
func New(opts Options) (*Engine, error) {
	if opts.DataDB == nil || opts.ControlDB == nil || opts.AuditSink == nil || opts.Secrets == nil {
		return nil, fmt.Errorf("go-pipe: DataDB, ControlDB, AuditSink and Secrets are required")
	}
	control := newControlStore(opts.ControlDB)
	if err := control.autoMigrate(context.Background()); err != nil {
		return nil, err
	}
	// The per-pipe secret store is optional: its master key is resolved through the
	// root env/file Secrets so there is no bootstrap cycle. If unavailable, secret
	// refs continue to resolve globally (v1 behavior).
	var store *secretStore
	keyRef := opts.SecretStoreKeyRef
	if keyRef == "" {
		keyRef = "secret:PIPE_SECRET_KEY"
	}
	if kek, err := opts.Secrets.Get(context.Background(), keyRef); err == nil {
		store, err = newSecretStore(opts.ControlDB, kek)
		if err != nil {
			return nil, err
		}
	}
	explorer, err := newDataExplorer(opts.DataDB)
	if err != nil {
		return nil, err
	}
	auditSink := goaudit.NewAsyncSink(opts.AuditSink, goaudit.AsyncSinkOptions{})
	return &Engine{opts: opts, control: control, auditSink: auditSink, store: store, data: explorer, projects: newProjectStore(opts.ControlDB)}, nil
}

// Close flushes the async audit sink.
func (e *Engine) Close() error {
	if c, ok := e.auditSink.(interface{ Close(context.Context) error }); ok {
		return c.Close(context.Background())
	}
	return nil
}

// Register validates and persists a pipe definition (version-stamped, disabled).
func (e *Engine) Register(ctx context.Context, def PipeDefinition) (*Pipe, error) {
	if err := Validate(def); err != nil {
		return nil, err
	}
	created := !e.control.existsByName(ctx, def.Name)
	pm, err := e.control.savePipe(ctx, def)
	if err != nil {
		return nil, err
	}
	action := "pipe.updated"
	if created {
		action = "pipe.created"
	}
	e.definitionAudit(ctx, def, pm.ID).Record(ctx, action, "pipe:"+def.Name, pm.ID, http.StatusOK)
	return &Pipe{ID: pm.ID, Name: pm.Name, Version: pm.Version, Status: pm.Status, ProjectID: pm.ProjectID}, nil
}

// Update replaces a pipe's definition in place after strict validation. The new
// version is bumped while the pipe's enabled/disabled state is preserved, and the
// change is audited like other admin mutations.
func (e *Engine) Update(ctx context.Context, pipeID string, def PipeDefinition) (*Pipe, error) {
	if err := Validate(def); err != nil {
		return nil, err
	}
	pm, err := e.control.updatePipe(ctx, pipeID, def)
	if err != nil {
		return nil, err
	}
	e.definitionAudit(ctx, def, pipeID).Record(ctx, "pipe.updated", "pipe:"+def.Name, pipeID, http.StatusOK)
	return &Pipe{ID: pm.ID, Name: pm.Name, Version: pm.Version, Status: pm.Status, ProjectID: pm.ProjectID}, nil
}

// List returns all registered pipes.
func (e *Engine) List(ctx context.Context) ([]Pipe, error) {
	models, err := e.control.listPipes(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Pipe, 0, len(models))
	for _, m := range models {
		out = append(out, Pipe{ID: m.ID, Name: m.Name, Version: m.Version, Status: m.Status, ProjectID: m.ProjectID})
	}
	return out, nil
}

// GetPipe returns one registered pipe, or 404 when it does not exist.
func (e *Engine) GetPipe(ctx context.Context, pipeID string) (*Pipe, error) {
	pm, err := e.control.getPipeModel(ctx, pipeID)
	if err != nil {
		return nil, err
	}
	return &Pipe{ID: pm.ID, Name: pm.Name, Version: pm.Version, Status: pm.Status, ProjectID: pm.ProjectID}, nil
}

// ListRuns returns the run history for a pipe, newest first. A missing pipe is a 404
// rather than an empty list, so callers can distinguish the two.
func (e *Engine) ListRuns(ctx context.Context, pipeID string) ([]Run, error) {
	if _, err := e.control.getPipeModel(ctx, pipeID); err != nil {
		return nil, err
	}
	models, err := e.control.listRuns(ctx, pipeID)
	if err != nil {
		return nil, err
	}
	out := make([]Run, 0, len(models))
	for _, m := range models {
		out = append(out, toRun(m))
	}
	return out, nil
}

// GetDefinition returns the stored, re-validated definition for a pipe.
func (e *Engine) GetDefinition(ctx context.Context, pipeID string) (PipeDefinition, error) {
	return e.control.getPipe(ctx, pipeID)
}

// Enable / Disable flip a pipe's status. A missing pipe is a 404, not a silent no-op.
func (e *Engine) Enable(ctx context.Context, pipeID string) error {
	return e.setPipeStatus(ctx, pipeID, "enabled", "pipe.enabled")
}
func (e *Engine) Disable(ctx context.Context, pipeID string) error {
	return e.setPipeStatus(ctx, pipeID, "disabled", "pipe.disabled")
}

func (e *Engine) setPipeStatus(ctx context.Context, pipeID, status, action string) error {
	def, err := e.control.getPipe(ctx, pipeID)
	if err != nil {
		return err
	}
	if err := e.control.setStatus(ctx, pipeID, status); err != nil {
		return err
	}
	e.definitionAudit(ctx, def, pipeID).Record(ctx, action, "pipe:"+def.Name, pipeID, http.StatusOK)
	return nil
}

// definitionAudit builds an Auditor using the definition's own audit policy so
// admin mutations are recorded with the same identifier-hashing rules as runs.
func (e *Engine) definitionAudit(ctx context.Context, def PipeDefinition, pipeID string) *Auditor {
	policy := def.Policy.Audit
	return newAuditor(e.auditSink, policy.ShouldHashIdentifiers(), e.resolveHashKey(ctx, policy, e.secretsFor(pipeID)))
}

// secretsFor binds the root resolver to a pipe, enabling per-pipe secret refs.
func (e *Engine) secretsFor(pipeID string) Secrets {
	return &pipeScopedSecrets{pipeID: pipeID, store: e.store, root: e.opts.Secrets}
}

// CreateProject creates a durable project grouping.
func (e *Engine) CreateProject(ctx context.Context, name, description, color string) (*ProjectInfo, error) {
	p, err := e.projects.create(ctx, name, description, color)
	if err != nil {
		return nil, err
	}
	e.definitionAudit(ctx, PipeDefinition{}, p.ID).Record(ctx, "project.created", "project", p.ID, http.StatusOK)
	return &ProjectInfo{ID: p.ID, Name: p.Name, Description: p.Description, Color: p.Color}, nil
}

// ListProjects returns all projects with their pipe counts.
func (e *Engine) ListProjects(ctx context.Context) ([]ProjectInfo, error) {
	return e.projects.list(ctx)
}

// UpdateProject renames/updates a project.
func (e *Engine) UpdateProject(ctx context.Context, id, name, description, color string) (*ProjectInfo, error) {
	p, err := e.projects.update(ctx, id, name, description, color)
	if err != nil {
		return nil, err
	}
	e.definitionAudit(ctx, PipeDefinition{}, p.ID).Record(ctx, "project.updated", "project", p.ID, http.StatusOK)
	return &ProjectInfo{ID: p.ID, Name: p.Name, Description: p.Description, Color: p.Color}, nil
}

// DeleteProject removes a project; its pipes become ungrouped, never deleted.
func (e *Engine) DeleteProject(ctx context.Context, id string) error {
	if err := e.projects.delete(ctx, id); err != nil {
		return err
	}
	e.definitionAudit(ctx, PipeDefinition{}, id).Record(ctx, "project.deleted", "project", id, http.StatusOK)
	return nil
}

// AssignPipe places a pipe in a project. An empty projectID unassigns it.
func (e *Engine) AssignPipe(ctx context.Context, pipeID, projectID string) (*Pipe, error) {
	if err := e.projects.assign(ctx, pipeID, projectID); err != nil {
		return nil, err
	}
	e.definitionAudit(ctx, PipeDefinition{}, pipeID).Record(ctx, "pipe.project.assigned", "pipe:"+pipeID, pipeID, http.StatusOK)
	pm, err := e.control.getPipeModel(ctx, pipeID)
	if err != nil {
		return nil, err
	}
	return &Pipe{ID: pm.ID, Name: pm.Name, Version: pm.Version, Status: pm.Status, ProjectID: pm.ProjectID}, nil
}

// GetRun returns a run record.
func (e *Engine) GetRun(ctx context.Context, runID string) (Run, error) {
	rm, err := e.control.getRun(ctx, runID)
	if err != nil {
		return Run{}, err
	}
	return toRun(rm), nil
}

// Run is the manual trigger: it pulls the source, maps, lands, and audits. It never
// returns the data that moved — only counts and status.
func (e *Engine) Run(ctx context.Context, pipeID string) (Run, error) {
	def, err := e.control.getPipe(ctx, pipeID)
	if err != nil {
		return Run{}, err
	}
	if err := Validate(def); err != nil {
		return Run{}, err
	}
	// A pipe must be explicitly enabled before it can run. A disabled pipe returns
	// 409 rather than silently pulling.
	pipeStatus, err := e.control.getPipeStatus(ctx, pipeID)
	if err != nil {
		return Run{}, err
	}
	if pipeStatus != "enabled" {
		return Run{}, keyed(http.StatusConflict, PipeDisabled, map[string]any{"pipeId": pipeID})
	}

	// Resolve any secret:NAME anywhere in the definition on a throwaway copy. The
	// stored definition keeps only refs, so no plaintext is ever persisted or logged.
	scoped := e.secretsFor(pipeID)
	runDef, err := resolveSecretRefs(ctx, def, scoped)
	if err != nil {
		return Run{}, err
	}

	hashKey := e.resolveHashKey(ctx, runDef.Policy.Audit, scoped)
	aud := newAuditor(e.auditSink, runDef.Policy.Audit.ShouldHashIdentifiers(), hashKey)
	run := e.control.createRun(ctx, pipeID)
	aud.Record(ctx, "pipe.run.started", "pipe:"+def.Name, pipeID, http.StatusOK)

	// Build the connector once; release its handle (DB pool / file / connection)
	// after the read loop drains. Deferring guarantees closure on every path.
	connector, err := NewConnector(runDef, scoped)
	if err != nil {
		e.failRun(ctx, run, aud, def, err)
		return Run{}, err
	}
	defer connector.Close(ctx)

	// TestConnection is the one transient step worth retrying (source briefly down,
	// token not yet refreshed). The pull itself is resilient per-record.
	probe := func() error { return connector.TestConnection(ctx) }
	if err := e.withRetry(ctx, runDef, probe); err != nil {
		e.failRun(ctx, run, aud, def, err)
		return Run{}, err
	}

	sk := newSink(e.opts.DataDB, runDef, scoped, pipeID)
	if err := sk.EnsureTable(ctx); err != nil {
		e.failRun(ctx, run, aud, def, err)
		return Run{}, err
	}
	q := newQuarantine(e.opts.DataDB)

	stats := runStats{}
	req := ReadRequest{PageSize: pageSizeOf(runDef)}
	ch, err := connector.Read(ctx, req)
	if err != nil {
		e.failRun(ctx, run, aud, def, err)
		return Run{}, err
	}

	for batch := range ch {
		if batch.Err != nil {
			status := "failed"
			action := "pipe.run.failed"
			if stats.Written > 0 {
				status = "partial"
				action = "pipe.run.partial"
			}
			_ = e.control.finishRun(ctx, run, status, stats, safeRunError(batch.Err))
			aud.Record(ctx, action, "pipe:"+def.Name, pipeID, http.StatusBadGateway)
			result := toRun(*run)
			if status == "failed" {
				return Run{}, batch.Err
			}
			return result, nil
		}

		coerced := make([]RawRecord, 0, len(batch.Records))
		rawByIndex := make([]RawRecord, 0, len(batch.Records))
		for _, raw := range batch.Records {
			stats.Pulled++
			record, err := coerceRecord(runDef, raw)
			if err != nil {
				stats.Rejected++
				extID := identityFromRaw(runDef, raw)
				_ = q.write(ctx, pipeID, run.ID, extID, err.Error(), raw)
				aud.Record(ctx, "record.rejected", "pipe:"+def.Name, extID, http.StatusBadRequest)
				continue
			}
			coerced = append(coerced, RawRecord(record))
			rawByIndex = append(rawByIndex, raw)
		}

		processed, err := runPipeline(ctx, scoped, runDef.Pipeline, coerced)
		if err != nil {
			e.failRun(ctx, run, aud, def, err)
			return Run{}, err
		}

		for i, record := range processed {
			row, idVal, err := projectMapping(runDef, map[string]any(record))
			if err != nil {
				extID := toString(idVal)
				if extID == "" && i < len(rawByIndex) {
					extID = identityFromRaw(runDef, rawByIndex[i])
				}
				stats.Rejected++
				_ = q.write(ctx, pipeID, run.ID, extID, err.Error(), record)
				aud.Record(ctx, "record.rejected", "pipe:"+def.Name, extID, http.StatusBadRequest)
				continue
			}
			extID := toString(idVal)
			if uerr := sk.Upsert(ctx, row, idVal); uerr != nil {
				stats.Failed++
				_ = q.write(ctx, pipeID, run.ID, extID, uerr.Error(), row)
				aud.Record(ctx, "record.failed", "pipe:"+def.Name, extID, http.StatusInternalServerError)
				continue
			}
			stats.Written++
			if runDef.Policy.Audit.RecordLevelSuccess {
				aud.Record(ctx, "record.written", "pipe:"+def.Name, extID, http.StatusOK)
			}
		}
		req.Cursor = batch.NextCursor
	}

	status := "succeeded"
	if stats.Failed > 0 || stats.Rejected > 0 {
		status = "partial"
	}
	if err := e.control.finishRun(ctx, run, status, stats, ""); err != nil {
		return Run{}, err
	}
	aud.Record(ctx, "pipe.run.completed", "pipe:"+def.Name, pipeID, http.StatusOK)
	return toRun(*run), nil
}

// failRun finalizes a run as failed and emits a single failure audit event. The
// underlying cause is never placed in the audit ledger.
func (e *Engine) failRun(ctx context.Context, run *runModel, aud *Auditor, def PipeDefinition, cause error) {
	detail := ""
	if cause != nil {
		detail = cause.Error()
	}
	_ = e.control.finishRun(ctx, run, "failed", runStats{}, detail)
	aud.Record(ctx, "pipe.run.failed", "pipe:"+def.Name, run.PipeID, http.StatusInternalServerError)
}

// withRetry runs fn up to MaxAttempts times with the configured backoff between
// attempts. Zero/negative MaxAttempts means a single attempt (no retry).
func (e *Engine) withRetry(ctx context.Context, def PipeDefinition, fn func() error) error {
	attempts := def.Policy.Retry.MaxAttempts
	if attempts <= 0 {
		attempts = 1
	}
	backoff := def.Policy.Retry.Backoff
	if backoff == "" {
		backoff = "exponential"
	}
	var lastErr error
	for i := 0; i < attempts; i++ {
		if i > 0 {
			d := backoffDelay(backoff, i)
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(d):
			}
		}
		if lastErr = fn(); lastErr == nil {
			return nil
		}
	}
	return lastErr
}

func backoffDelay(kind string, attempt int) time.Duration {
	base := 200 * time.Millisecond
	switch kind {
	case "linear":
		return time.Duration(attempt) * base
	case "fixed":
		return base
	default: // exponential
		return time.Duration(1<<uint(attempt-1)) * base
	}
}

func (e *Engine) resolveHashKey(ctx context.Context, policy AuditPolicy, secrets Secrets) []byte {
	if policy.HashKeyRef == "" {
		return nil
	}
	secret, err := secrets.Get(ctx, policy.HashKeyRef)
	if err != nil {
		return nil
	}
	sum := sha256.Sum256(secret)
	return sum[:]
}

// mapRecord coerces a raw record to schema types, validates required/strict-unknown,
// applies field transforms, and produces the landing row plus its identity value.
func coerceRecord(def PipeDefinition, raw RawRecord) (map[string]any, error) {
	schemaSet := def.schemaFieldSet()
	if def.Mapping.StrictUnknownFields {
		for k := range raw {
			if !schemaSet[k] {
				return nil, fmt.Errorf("unmapped remote field %q", k)
			}
		}
	}

	coerced := map[string]any{}
	for _, f := range def.Schema.Fields {
		v, ok := raw[f.Name]
		if !ok || v == nil || isEmptyStringValue(v) {
			if f.Required {
				return nil, fmt.Errorf("missing required field %q", f.Name)
			}
			coerced[f.Name] = nil
			continue
		}
		cv, err := coerceValue(v, f)
		if err != nil {
			return nil, err
		}
		coerced[f.Name] = cv
	}
	return coerced, nil
}

func projectMapping(def PipeDefinition, coerced map[string]any) (map[string]any, any, error) {
	schemaByRemote := map[string]Field{}
	for _, f := range def.Schema.Fields {
		schemaByRemote[f.Name] = f
	}
	// Aggregated fields become part of the schema namespace for mapping.
	for _, stage := range def.Pipeline.Stages {
		for _, agg := range stage.Aggregates {
			schemaByRemote[agg.Name] = Field{Name: agg.Name, Type: "float"}
		}
		if stage.Type == "derive" {
			schemaByRemote[stage.Name] = Field{Name: stage.Name, Type: "string"}
		}
	}

	row := make(map[string]any, len(def.Mapping.Fields))
	for _, m := range def.Mapping.Fields {
		values := make([]any, 0, len(m.Remote))
		scale, precision := 0, 0
		sourceType := ""
		for _, name := range m.Remote {
			values = append(values, coerced[name])
			if sf, ok := schemaByRemote[name]; ok {
				scale, precision = sf.Scale, sf.Precision
				sourceType = sf.Type
			}
		}
		val, err := applyFieldMapTransform(values, m.Transform, coerced)
		if err != nil {
			return nil, nil, fmt.Errorf("field %q: %w", m.Local, err)
		}
		if m.Transform != "" || m.Type != sourceType {
			cv, err := coerceValue(val, Field{Type: m.Type, Scale: scale, Precision: precision})
			if err != nil {
				return nil, nil, fmt.Errorf("field %q: %w", m.Local, err)
			}
			val = cv
		}
		row[m.Local] = val
	}

	idVal, err := extractIdentity(def, row)
	if err != nil {
		return nil, nil, err
	}
	return row, idVal, nil
}

// mapRecord is kept as the single-record convenience wrapper used by tests and
// by callers that do not need pipeline stages.
func mapRecord(def PipeDefinition, raw RawRecord) (map[string]any, any, error) {
	coerced, err := coerceRecord(def, raw)
	if err != nil {
		return nil, nil, err
	}
	return projectMapping(def, coerced)
}

// isEmptyStringValue reports whether v is a blank string — treated as missing for
// required fields (e.g. a CSV column with no value).
func isEmptyStringValue(v any) bool {
	s, ok := v.(string)
	return ok && strings.TrimSpace(s) == ""
}

// safeRunError redacts a connector failure for persistence: keyed errors render
// their stable key, everything else becomes a generic reason.
func safeRunError(err error) string {
	if app, ok := goerror.As(err); ok {
		return app.Error()
	}
	return "source read failed"
}
