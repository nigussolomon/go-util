package gopipe

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	goaudit "github.com/nigussolomon/go-util/libs/go-audit"
	goerror "github.com/nigussolomon/go-util/libs/go-error"
	migrate "github.com/nigussolomon/go-util/libs/go-migrate"
)

// Engine is the pipe runtime. It is constructed once with the two persistence
// planes (data + control), the audit sink, and the secret resolver.
type Engine struct {
	opts       Options
	control    *controlStore
	auditSink  goaudit.Sink
	store      *secretStore
	data       *dataExplorer
	projects   *projectStore
	namespaces *namespaceManager
}

// New constructs an Engine, auto-migrates the durable control store, and wraps the
// audit sink in an async batcher so audit writes never block a run.
func New(opts Options) (*Engine, error) {
	if opts.DataDB == nil || opts.ControlDB == nil || opts.AuditSink == nil || opts.Secrets == nil {
		return nil, fmt.Errorf("go-pipe: DataDB, ControlDB, AuditSink and Secrets are required")
	}
	control := newControlStore(opts.ControlDB)
	if err := MigrateContext(context.Background(), opts.ControlDB); err != nil {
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
	return &Engine{
		opts: opts, control: control, auditSink: auditSink, store: store,
		data: explorer, projects: newProjectStore(opts.ControlDB),
		namespaces: newNamespaceManager(opts.DataDB, opts.NamespaceDir, opts.Namespaces),
	}, nil
}

// Close flushes the async audit sink and closes cached SQLite namespace handles.
func (e *Engine) Close() error {
	var auditErr, nsErr error
	if c, ok := e.auditSink.(interface{ Close(context.Context) error }); ok {
		auditErr = c.Close(context.Background())
	}
	if e.namespaces != nil {
		nsErr = e.namespaces.Close()
	}
	return errors.Join(auditErr, nsErr)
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

const maxParallelStreams = 8

// Run is the manual trigger: it pulls every stream, maps, lands, and audits. It
// never returns the data that moved — only counts and status.
func (e *Engine) Run(ctx context.Context, pipeID string) (Run, error) {
	return e.run(ctx, pipeID, "")
}

// RunWithTrigger runs a pipe for a caller-supplied business trigger ID.
// Repeating the same trigger returns the existing durable run instead of
// starting another active execution.
func (e *Engine) RunWithTrigger(ctx context.Context, pipeID, triggerID string) (Run, error) {
	return e.run(ctx, pipeID, triggerID)
}

func (e *Engine) run(ctx context.Context, pipeID, triggerID string) (Run, error) {
	def, err := e.control.getPipe(ctx, pipeID)
	if err != nil {
		return Run{}, err
	}
	if err := Validate(def); err != nil {
		return Run{}, err
	}
	// A pipe must be explicitly enabled before it can run.
	pipeStatus, err := e.control.getPipeStatus(ctx, pipeID)
	if err != nil {
		return Run{}, err
	}
	if pipeStatus != "enabled" {
		return Run{}, keyed(http.StatusConflict, PipeDisabled, map[string]any{"pipeId": pipeID})
	}

	// Resolve secret:NAME anywhere on a throwaway copy; the stored definition
	// keeps only refs, so no plaintext is persisted, logged, or audited.
	scoped := e.secretsFor(pipeID)
	runDef, err := resolveSecretRefs(ctx, def, scoped)
	if err != nil {
		return Run{}, err
	}
	hashKey := e.resolveHashKey(ctx, runDef.Policy.Audit, scoped)
	aud := newAuditor(e.auditSink, runDef.Policy.Audit.ShouldHashIdentifiers(), hashKey)
	run, execute, err := e.control.reserveRun(ctx, pipeID, strings.TrimSpace(triggerID))
	if err != nil {
		return Run{}, err
	}
	if !execute {
		return toRun(*run), nil
	}

	pseudoKeys, err := resolvePseudonymKeys(ctx, runDef, scoped)
	if err != nil {
		e.failRun(ctx, run, aud, def, err)
		return Run{}, err
	}
	ns, err := e.namespaces.For(ctx, pipeID)
	if err != nil {
		e.failRun(ctx, run, aud, def, err)
		return Run{}, err
	}
	aud.Record(ctx, "pipe.run.started", "pipe:"+def.Name, pipeID, http.StatusOK)

	q := newQuarantine(e.opts.DataDB)
	if err := q.ensure(ctx); err != nil {
		e.failRun(ctx, run, aud, def, err)
		return Run{}, err
	}
	if err := migrate.Baseline(e.opts.DataDB.WithContext(ctx), &identityMapRow{}); err != nil {
		e.failRun(ctx, run, aud, def, err)
		return Run{}, err
	}
	streams := runDef.ExpandedStreams()
	stats := runStats{}
	var runErr error

	for _, level := range streamLevels(streams) {
		if run.LeaseOwner != "" {
			if err := e.control.heartbeat(ctx, run); err != nil {
				e.failRun(ctx, run, aud, def, err)
				return Run{}, err
			}
		}
		type result struct {
			stats runStats
			err   error
		}
		results := make([]result, len(level))
		var wg sync.WaitGroup
		sem := make(chan struct{}, maxParallelStreams)
		for i, stream := range level {
			wg.Add(1)
			go func(i int, stream StreamDef) {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()
				results[i].stats, results[i].err = e.runStream(ctx, pipeID, run.ID, def.Name, runDef, stream, scoped, aud, ns, pseudoKeys, q)
			}(i, stream)
		}
		wg.Wait()
		for _, r := range results {
			stats.Pulled += r.stats.Pulled
			stats.Written += r.stats.Written
			stats.Rejected += r.stats.Rejected
			stats.Failed += r.stats.Failed
			if r.err != nil && runErr == nil {
				runErr = r.err
			}
		}
		if runErr != nil {
			break
		}
	}

	if runErr == nil {
		runErr = e.handleOrphans(ctx, ns, runDef, streams, q, pipeID, run.ID, aud)
	}

	if runErr != nil {
		status, action, code := "failed", "pipe.run.failed", http.StatusInternalServerError
		if stats.Written > 0 {
			status, action = "partial", "pipe.run.partial"
		}
		_ = e.control.finishRun(ctx, run, status, stats, safeRunError(runErr))
		aud.Record(ctx, action, "pipe:"+def.Name, pipeID, code)
		if status == "failed" {
			return Run{}, runErr
		}
		return toRun(*run), nil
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

// runStream pulls, coerces, transforms, and lands one stream. It is invoked in
// parallel with sibling streams that have no FK dependency on it.
func (e *Engine) runStream(ctx context.Context, pipeID, runID, pipeName string, def PipeDefinition, stream StreamDef,
	scoped Secrets, aud *Auditor, ns *namespace, pseudoKeys map[string][]byte, q *quarantine) (runStats, error) {
	stats := runStats{}
	sd := def.StreamDefinition(stream)
	connector, err := NewConnector(sd, scoped)
	if err != nil {
		return stats, err
	}
	defer connector.Close(ctx)

	probe := func() error { return connector.TestConnection(ctx) }
	if err := e.withRetry(ctx, sd, probe); err != nil {
		return stats, err
	}

	sk := newSink(e.opts.DataDB, sd, scoped, pipeID, ns)
	if err := sk.EnsureTable(ctx); err != nil {
		return stats, err
	}

	req := ReadRequest{PageSize: pageSizeOf(sd)}
	ch, err := connector.Read(ctx, req)
	if err != nil {
		return stats, err
	}
	for batch := range ch {
		if batch.Err != nil {
			return stats, batch.Err
		}
		coerced := make([]RawRecord, 0, len(batch.Records))
		rawByIndex := make([]RawRecord, 0, len(batch.Records))
		for _, raw := range batch.Records {
			applyPseudonymDomains(def, stream, raw, pseudoKeys)
			stats.Pulled++
			record, err := coerceRecord(sd, raw)
			if err != nil {
				stats.Rejected++
				extID := identityFromRaw(sd, raw)
				_ = q.write(ctx, pipeID, runID, extID, err.Error(), raw)
				aud.Record(ctx, "record.rejected", "pipe:"+pipeName, extID, http.StatusBadRequest)
				continue
			}
			coerced = append(coerced, RawRecord(record))
			rawByIndex = append(rawByIndex, raw)
		}

		processed, err := runPipeline(ctx, scoped, sd.Pipeline, coerced)
		if err != nil {
			return stats, err
		}
		items := make([]upsertItem, 0, len(processed))
		for i, record := range processed {
			row, idVal, err := projectMapping(sd, map[string]any(record))
			if err != nil {
				extID := toString(idVal)
				if extID == "" && i < len(rawByIndex) {
					extID = identityFromRaw(sd, rawByIndex[i])
				}
				stats.Rejected++
				_ = q.write(ctx, pipeID, runID, extID, err.Error(), record)
				aud.Record(ctx, "record.rejected", "pipe:"+pipeName, extID, http.StatusBadRequest)
				continue
			}
			items = append(items, upsertItem{row: row, idVal: idVal, extID: toString(idVal)})
		}
		written, failures := sk.UpsertBatch(ctx, items)
		stats.Written += len(written)
		if sd.Policy.Audit.RecordLevelSuccess {
			for _, extID := range written {
				aud.Record(ctx, "record.written", "pipe:"+pipeName, extID, http.StatusOK)
			}
		}
		for _, f := range failures {
			stats.Failed++
			_ = q.write(ctx, pipeID, runID, f.extID, f.err.Error(), f.row)
			aud.Record(ctx, "record.failed", "pipe:"+pipeName, f.extID, http.StatusInternalServerError)
		}
		req.Cursor = batch.NextCursor
	}
	return stats, nil
}

// streamLevels orders streams so parents land before children. Streams at the
// same level have no dependency on each other and can run in parallel.
func streamLevels(streams []StreamDef) [][]StreamDef {
	positions := map[string]int{}
	for i, s := range streams {
		positions[s.Mapping.Target.Table] = i
	}
	levels := make([]int, len(streams))
	for iter := 0; iter < len(streams); iter++ {
		changed := false
		for i, s := range streams {
			for _, ref := range s.Mapping.References {
				if parent, ok := positions[ref.Table]; ok && parent != i && levels[i] < levels[parent]+1 {
					levels[i] = levels[parent] + 1
					changed = true
				}
			}
		}
		if !changed {
			break
		}
	}
	max := 0
	for _, l := range levels {
		if l > max {
			max = l
		}
	}
	out := make([][]StreamDef, max+1)
	for i, s := range streams {
		out[levels[i]] = append(out[levels[i]], s)
	}
	return out
}

// handleOrphans applies the declared parent-filter semantics to each child
// stream after all parents have landed. It uses SQL NOT EXISTS so parent key
// sets are never materialized in memory or constrained by bind-parameter limits.
func (e *Engine) handleOrphans(ctx context.Context, ns *namespace, def PipeDefinition, streams []StreamDef,
	q *quarantine, pipeID, runID string, aud *Auditor) error {
	const orphanBatchSize = 500
	for _, s := range streams {
		if s.Orphans == "" || s.Orphans == OrphansTolerate {
			continue
		}
		for _, ref := range s.Mapping.References {
			parent, ok := streamByTable(streams, ref.Table)
			if !ok {
				continue
			}
			_, parentCols := identityColumns(def.StreamDefinition(parent))
			parentKey := ref.ParentKey
			if parentKey == "" && len(parentCols) > 0 {
				parentKey = parentCols[0]
			}
			if parentKey == "" {
				continue
			}
			parentSQL := ns.table(parent.Mapping.Target.Table)
			childSQL := ns.table(s.Mapping.Target.Table)
			orphanCond := fmt.Sprintf(
				"NOT EXISTS (SELECT 1 FROM %s __p WHERE __p.%s = %s.%s)",
				parentSQL, quoteIdent(parentKey), childSQL, quoteIdent(ref.Key),
			)
			switch s.Orphans {
			case OrphansFlag:
				flagged := false
				_, childCols := identityColumns(def.StreamDefinition(s))
				orderParts := make([]string, 0, len(childCols)+1)
				for _, col := range childCols {
					if col != "" {
						orderParts = append(orderParts, quoteIdent(col)+" ASC")
					}
				}
				if len(orderParts) == 0 {
					orderParts = append(orderParts, quoteIdent(ref.Key)+" ASC")
				}
				orderClause := strings.Join(orderParts, ", ")
				for offset := 0; ; offset += orphanBatchSize {
					var batch []map[string]any
					if err := ns.db.WithContext(ctx).
						Table(ns.gormTable(s.Mapping.Target.Table)).
						Where(orphanCond).
						Order(orderClause).
						Limit(orphanBatchSize).
						Offset(offset).
						Find(&batch).Error; err != nil {
						return err
					}
					if len(batch) == 0 {
						break
					}
					flagged = true
					for _, row := range batch {
						_ = q.write(ctx, pipeID, runID, toString(row[ref.Key]), "orphaned_reference", row)
					}
					if len(batch) < orphanBatchSize {
						break
					}
				}
				if flagged {
					aud.Record(ctx, "record.orphaned", "pipe:"+def.Name, pipeID, http.StatusBadRequest)
				}
			case OrphansCascade:
				sqlText := fmt.Sprintf("DELETE FROM %s WHERE %s", childSQL, orphanCond)
				if err := ns.db.WithContext(ctx).Exec(sqlText).Error; err != nil {
					return err
				}
			}
		}
	}
	return nil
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
