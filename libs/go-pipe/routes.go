package gopipe

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	goerror "github.com/nigussolomon/go-util/libs/go-error"
)

// RegisterRoutes wires the admin API onto r under the configured group path.
// When opts.Authorizer is set, each endpoint is gated by its permission string
// from opts.Controller.Permissions; an empty permission string means open. A nil
// opts.Controller disables the API.
func (e *Engine) RegisterRoutes(r *gin.RouterGroup, _ RouteOptions) {
	if e.opts.Controller == nil {
		return
	}
	path := e.opts.Controller.Path
	if path == "" {
		path = "pipes"
	}
	grp := r.Group(path)
	p := effectivePermissions(e.opts.Controller.Permissions)

	grp.GET("", e.guard(p.List), e.hList)
	grp.POST("", e.guard(p.Upload), e.hUpload)
	// Read-only endpoints used by the embedded UI. They reuse the read permissions:
	// pipes.read for the pipe/definition, pipes.read (GetRun) for run history.
	grp.GET("/:id", e.guard(p.List), e.hGetPipe)
	grp.GET("/:id/runs", e.guard(p.GetRun), e.hListRuns)
	grp.GET("/:id/definition", e.guard(p.List), e.hGetDefinition)
	grp.PUT("/:id/definition", e.guard(p.Update), e.hUpdateDefinition)
	grp.POST("/:id/enable", e.guard(p.Enable), e.hEnable)
	grp.POST("/:id/disable", e.guard(p.Disable), e.hDisable)
	grp.POST("/:id/run", e.guard(p.Run), e.hRun)
	grp.GET("/:id/runs/:runId", e.guard(p.GetRun), e.hGetRun)
	grp.GET("/:id/audit", e.guard(p.ReadAudit), e.hAudit)
	grp.PUT("/:id/secrets/:key", e.guard(p.Secrets), e.hSetSecret)
	grp.DELETE("/:id/secrets/:key", e.guard(p.Secrets), e.hDeleteSecret)
	grp.GET("/:id/secrets", e.guard(p.Secrets), e.hListSecrets)

	// Read-only data explorer. Separate permission from pipe management.
	dataGrp := r.Group("data")
	dataGrp.GET("/tables", e.guard(p.Data), e.hDataTables)
	dataGrp.GET("/tables/:table/schema", e.guard(p.Data), e.hDataSchema)
	dataGrp.GET("/tables/:table/rows", e.guard(p.Data), e.hDataRows)
	dataGrp.POST("/query", e.guard(p.Data), e.hDataQuery)

	// Projects group pipes; read and write are distinct permissions.
	projectsGrp := r.Group("projects")
	projectsGrp.GET("", e.guard(p.ProjectsRead), e.hListProjects)
	projectsGrp.POST("", e.guard(p.ProjectsWrite), e.hCreateProject)
	projectsGrp.GET("/:id", e.guard(p.ProjectsRead), e.hGetProject)
	projectsGrp.PUT("/:id", e.guard(p.ProjectsWrite), e.hUpdateProject)
	projectsGrp.DELETE("/:id", e.guard(p.ProjectsWrite), e.hDeleteProject)
	grp.PUT("/:id/project", e.guard(p.Update), e.hAssignPipe)
}

// guard returns a middleware that enforces permission perm. When an Authorizer
// is configured and perm is empty, it fails closed with 403.
func (e *Engine) guard(perm string) gin.HandlerFunc {
	if e.opts.Authorizer == nil {
		return func(c *gin.Context) { c.Next() }
	}
	if perm == "" {
		return func(c *gin.Context) { c.AbortWithStatus(http.StatusForbidden) }
	}
	return e.opts.Authorizer.Require(perm)
}

func (e *Engine) hList(c *gin.Context) {
	list, err := e.List(c.Request.Context())
	if projectID := c.Query("projectId"); projectID != "" {
		filtered := make([]Pipe, 0, len(list))
		for _, pipe := range list {
			if pipe.ProjectID == projectID {
				filtered = append(filtered, pipe)
			}
		}
		list = filtered
	}
	if err != nil {
		e.failHTTP(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"pipes": list})
}

// hUpload accepts a YAML (primary) or JSON PipeDefinition body, validates it, and
// registers it (version-stamped, disabled). Validation failures return 400 and
// never land a partial definition.
const defaultMaxUploadBytes = 1 << 20 // 1 MiB

func (e *Engine) maxUploadBytes() int64 {
	if e.opts.MaxUploadBytes > 0 {
		return e.opts.MaxUploadBytes
	}
	return defaultMaxUploadBytes
}

func (e *Engine) hUpload(c *gin.Context) {
	body, err := readCappedBody(c, e.maxUploadBytes())
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			c.JSON(http.StatusRequestEntityTooLarge, gin.H{"error": "upload too large"})
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{"error": "unreadable body"})
		return
	}
	def, err := ParseDefinition(body)
	if err != nil {
		e.failHTTP(c, err)
		return
	}
	info, err := e.Register(c.Request.Context(), def)
	if err != nil {
		e.failHTTP(c, err)
		return
	}
	c.JSON(http.StatusCreated, info)
}

func (e *Engine) hGetPipe(c *gin.Context) {
	pipe, err := e.GetPipe(c.Request.Context(), c.Param("id"))
	if err != nil {
		e.failHTTP(c, err)
		return
	}
	c.JSON(http.StatusOK, pipe)
}

func (e *Engine) hListRuns(c *gin.Context) {
	runs, err := e.ListRuns(c.Request.Context(), c.Param("id"))
	if err != nil {
		e.failHTTP(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"runs": runs})
}

func (e *Engine) hGetDefinition(c *gin.Context) {
	def, err := e.GetDefinition(c.Request.Context(), c.Param("id"))
	if err != nil {
		e.failHTTP(c, err)
		return
	}
	c.JSON(http.StatusOK, def)
}

// hUpdateDefinition validates and stores a replacement definition in place. The
// version is bumped and the current enabled/disabled status is preserved.
func (e *Engine) hUpdateDefinition(c *gin.Context) {
	body, err := readCappedBody(c, e.maxUploadBytes())
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			c.JSON(http.StatusRequestEntityTooLarge, gin.H{"error": "definition too large"})
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{"error": "unreadable body"})
		return
	}
	def, err := ParseDefinition(body)
	if err != nil {
		e.failHTTP(c, err)
		return
	}
	pipe, err := e.Update(c.Request.Context(), c.Param("id"), def)
	if err != nil {
		e.failHTTP(c, err)
		return
	}
	c.JSON(http.StatusOK, pipe)
}

func (e *Engine) hEnable(c *gin.Context) {
	if err := e.Enable(c.Request.Context(), c.Param("id")); err != nil {
		e.failHTTP(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (e *Engine) hDisable(c *gin.Context) {
	if err := e.Disable(c.Request.Context(), c.Param("id")); err != nil {
		e.failHTTP(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// hRun triggers a manual pull. It is synchronous for v1 (idempotent full refresh);
// schedule and webhook triggers are a deferred seam.
func (e *Engine) hRun(c *gin.Context) {
	triggerID := strings.TrimSpace(c.GetHeader("Idempotency-Key"))
	var res Run
	var err error
	if triggerID == "" {
		res, err = e.Run(c.Request.Context(), c.Param("id"))
	} else {
		res, err = e.RunWithTrigger(c.Request.Context(), c.Param("id"), triggerID)
	}
	if err != nil {
		e.failHTTP(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}

func (e *Engine) hGetRun(c *gin.Context) {
	rm, err := e.GetRun(c.Request.Context(), c.Param("runId"))
	if err != nil {
		e.failHTTP(c, err)
		return
	}
	if rm.PipeID != c.Param("id") {
		e.failHTTP(c, keyed(http.StatusNotFound, PipeNotFound, map[string]any{"runId": rm.ID}))
		return
	}
	c.JSON(http.StatusOK, rm)
}

// explorerFor scopes data reads to a pipe's namespace when ?pipeId is supplied.
// Without it, the legacy shared data plane is used. Non-existent pipe IDs are
// rejected before touching the namespace manager so callers cannot trigger
// unbounded namespace creation.
func (e *Engine) explorerFor(c *gin.Context) (*dataExplorer, error) {
	pipeID := c.Query("pipeId")
	if pipeID == "" {
		return e.data, nil
	}
	if _, err := e.control.getPipeModel(c.Request.Context(), pipeID); err != nil {
		return nil, err
	}
	ns, err := e.namespaces.For(c.Request.Context(), pipeID)
	if err != nil {
		return nil, err
	}
	return e.data.forPipe(ns)
}

func (e *Engine) hDataTables(c *gin.Context) {
	ctx := c.Request.Context()
	explorer, err := e.explorerFor(c)
	if err != nil {
		e.failHTTP(c, err)
		return
	}
	tables, err := explorer.ListTables(ctx)
	if err != nil {
		e.failHTTP(c, err)
		return
	}
	e.auditDataQuery(ctx, "data.tables.listed", queryFingerprint("tables"))
	c.JSON(http.StatusOK, gin.H{"tables": tables})
}

func (e *Engine) hDataSchema(c *gin.Context) {
	ctx := c.Request.Context()
	explorer, err := e.explorerFor(c)
	if err != nil {
		e.failHTTP(c, err)
		return
	}
	cols, err := explorer.TableSchema(ctx, c.Param("table"))
	if err != nil {
		e.failHTTP(c, err)
		return
	}
	e.auditDataQuery(ctx, "data.schema.read", queryFingerprint(c.Param("table")))
	c.JSON(http.StatusOK, gin.H{"columns": cols})
}

func (e *Engine) hDataRows(c *gin.Context) {
	ctx := c.Request.Context()
	explorer, err := e.explorerFor(c)
	if err != nil {
		e.failHTTP(c, err)
		return
	}
	limit := atoiSafe(c.Query("limit"))
	offset := atoiSafe(c.Query("offset"))
	result, err := explorer.Rows(ctx, c.Param("table"), limit, offset, c.Query("orderBy"), c.Query("order"))
	if err != nil {
		e.failHTTP(c, err)
		return
	}
	e.auditDataQuery(ctx, "data.rows.read", queryFingerprint(c.Param("table")))
	c.JSON(http.StatusOK, result)
}

func (e *Engine) hDataQuery(c *gin.Context) {
	body, err := readCappedBody(c, e.maxUploadBytes())
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			c.JSON(http.StatusRequestEntityTooLarge, gin.H{"error": "query too large"})
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{"error": "unreadable body"})
		return
	}
	var payload struct {
		SQL string `json:"sql"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid JSON body"})
		return
	}
	ctx := c.Request.Context()
	statement, err := checkReadOnlySQL(payload.SQL)
	if err != nil {
		e.auditDataQuery(ctx, "data.query.denied", queryFingerprint(payload.SQL))
		e.failHTTP(c, err)
		return
	}
	explorer, err := e.explorerFor(c)
	if err != nil {
		e.failHTTP(c, err)
		return
	}
	result, err := explorer.RunQuery(ctx, statement)
	if err != nil {
		e.failHTTP(c, err)
		return
	}
	e.auditDataQuery(ctx, "data.query.ran", queryFingerprint(statement))
	c.JSON(http.StatusOK, result)
}

func (e *Engine) hListProjects(c *gin.Context) {
	projects, err := e.ListProjects(c.Request.Context())
	if err != nil {
		e.failHTTP(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"projects": projects})
}

func (e *Engine) hCreateProject(c *gin.Context) {
	var body struct {
		Name        string `json:"name"`
		Description string `json:"description"`
		Color       string `json:"color"`
	}
	if !e.bindCappedJSON(c, &body) {
		return
	}
	project, err := e.CreateProject(c.Request.Context(), body.Name, body.Description, body.Color)
	if err != nil {
		e.failHTTP(c, err)
		return
	}
	c.JSON(http.StatusCreated, project)
}

func (e *Engine) hGetProject(c *gin.Context) {
	projects, err := e.ListProjects(c.Request.Context())
	if err != nil {
		e.failHTTP(c, err)
		return
	}
	for _, project := range projects {
		if project.ID == c.Param("id") {
			c.JSON(http.StatusOK, project)
			return
		}
	}
	e.failHTTP(c, projectNotFound(c.Param("id")))
}

func (e *Engine) hUpdateProject(c *gin.Context) {
	var body struct {
		Name        string `json:"name"`
		Description string `json:"description"`
		Color       string `json:"color"`
	}
	if !e.bindCappedJSON(c, &body) {
		return
	}
	project, err := e.UpdateProject(c.Request.Context(), c.Param("id"), body.Name, body.Description, body.Color)
	if err != nil {
		e.failHTTP(c, err)
		return
	}
	c.JSON(http.StatusOK, project)
}

func (e *Engine) hDeleteProject(c *gin.Context) {
	if err := e.DeleteProject(c.Request.Context(), c.Param("id")); err != nil {
		e.failHTTP(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (e *Engine) hAssignPipe(c *gin.Context) {
	var body struct {
		ProjectID string `json:"projectId"`
	}
	if !e.bindCappedJSON(c, &body) {
		return
	}
	pipe, err := e.AssignPipe(c.Request.Context(), c.Param("id"), body.ProjectID)
	if err != nil {
		e.failHTTP(c, err)
		return
	}
	c.JSON(http.StatusOK, pipe)
}

// secretStoreUnavailable keeps the store a strict opt-in: without the KEK, no
// secret material is ever accepted or returned.
func (e *Engine) secretStoreUnavailable(c *gin.Context) bool {
	if e.store == nil {
		c.JSON(http.StatusNotImplemented, gin.H{"error": "per-pipe secret store is not configured"})
		return true
	}
	return false
}

func readCappedBody(c *gin.Context, max int64) ([]byte, error) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, max)
	return c.GetRawData()
}

func (e *Engine) bindCappedJSON(c *gin.Context, dst any) bool {
	body, err := readCappedBody(c, e.maxUploadBytes())
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			c.JSON(http.StatusRequestEntityTooLarge, gin.H{"error": "request body too large"})
			return false
		}
		c.JSON(http.StatusBadRequest, gin.H{"error": "unreadable body"})
		return false
	}
	if err := json.Unmarshal(body, dst); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid JSON body"})
		return false
	}
	return true
}

// hSetSecret stores a secret for one pipe. The plaintext never leaves this
// handler except encrypted into the control-plane store; only the key name is
// audited.
func (e *Engine) hSetSecret(c *gin.Context) {
	if e.secretStoreUnavailable(c) {
		return
	}
	ctx := c.Request.Context()
	pm, err := e.control.getPipeModel(ctx, c.Param("id"))
	if err != nil {
		e.failHTTP(c, err)
		return
	}
	key := c.Param("key")
	if key == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "secret key is required"})
		return
	}
	body, err := readCappedBody(c, e.maxUploadBytes())
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			c.JSON(http.StatusRequestEntityTooLarge, gin.H{"error": "secret too large"})
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{"error": "unreadable body"})
		return
	}
	if len(body) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "secret value is required"})
		return
	}
	if err := e.store.Set(pm.ID, key, body); err != nil {
		e.failHTTP(c, err)
		return
	}
	e.definitionAudit(ctx, PipeDefinition{Name: pm.Name, Policy: e.pipeAuditPolicy(ctx, pm.ID)}, pm.ID).
		Record(ctx, "secret.set", "pipe:"+pm.Name, pm.ID, http.StatusOK)
	c.Status(http.StatusNoContent)
}

func (e *Engine) hDeleteSecret(c *gin.Context) {
	if e.secretStoreUnavailable(c) {
		return
	}
	ctx := c.Request.Context()
	pm, err := e.control.getPipeModel(ctx, c.Param("id"))
	if err != nil {
		e.failHTTP(c, err)
		return
	}
	if err := e.store.Delete(pm.ID, c.Param("key")); err != nil {
		e.failHTTP(c, err)
		return
	}
	e.definitionAudit(ctx, PipeDefinition{Name: pm.Name, Policy: e.pipeAuditPolicy(ctx, pm.ID)}, pm.ID).
		Record(ctx, "secret.deleted", "pipe:"+pm.Name, pm.ID, http.StatusOK)
	c.Status(http.StatusNoContent)
}

func (e *Engine) hListSecrets(c *gin.Context) {
	if e.secretStoreUnavailable(c) {
		return
	}
	ctx := c.Request.Context()
	pm, err := e.control.getPipeModel(ctx, c.Param("id"))
	if err != nil {
		e.failHTTP(c, err)
		return
	}
	keys, err := e.store.List(pm.ID)
	if err != nil {
		e.failHTTP(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"secrets": keys})
}

// pipeAuditPolicy loads just the stored definition's audit policy (the def is
// re-parsed; a missing/invalid definition yields zero value, i.e. hashing on).
func (e *Engine) pipeAuditPolicy(ctx context.Context, pipeID string) Policy {
	def, err := e.control.getPipe(ctx, pipeID)
	if err != nil {
		return Policy{}
	}
	return def.Policy
}

// hAudit serves stored audit records for the pipe. It requires the configured
// sink to implement AuditReader; otherwise it returns 501 (the sink persists but
// does not expose reads).
func (e *Engine) hAudit(c *gin.Context) {
	reader := e.opts.AuditReader
	if reader == nil {
		c.JSON(http.StatusNotImplemented, gin.H{"error": "audit sink does not support reads"})
		return
	}
	limit := 100
	if v := c.Query("limit"); v != "" {
		if n := atoiSafe(v); n > 0 {
			limit = n
		}
	}
	// Audit records are tagged with the pipe NAME (Entity = "pipe:<name>"), while
	// this route is keyed by pipe ID. Resolve the definition first so the filter
	// matches what the engine writes.
	def, err := e.control.getPipe(c.Request.Context(), c.Param("id"))
	if err != nil {
		e.failHTTP(c, err)
		return
	}
	recs, err := reader.Read(c.Request.Context(), AuditQuery{
		Entity: "pipe:" + def.Name,
		Limit:  limit,
	})
	if err != nil {
		e.failHTTP(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"records": recs})
}

// failHTTP maps a (possibly go-error) error to a JSON response. The message is the
// go-error translated text - never a raw cause, secret, or query.
func (e *Engine) failHTTP(c *gin.Context, err error) {
	status := http.StatusInternalServerError
	message := "internal error"
	// Only go-error's keyed message is ever rendered. Raw causes (DB details,
	// credential material, hostnames) stay server-side regardless of type.
	if appErr, ok := goerror.As(err); ok {
		status = appErr.StatusCode
		message = appErr.Error()
		// Validation params are safe, server-authored reasons. Surface them so a
		// rejected definition explains what to fix instead of just "Invalid input".
		for _, key := range []string{"reason", "error"} {
			if detail, ok := appErr.Params[key].(string); ok && detail != "" {
				message += ": " + detail
				break
			}
		}
	}
	c.JSON(status, gin.H{"error": message})
}

func atoiSafe(s string) int {
	n := 0
	for _, r := range s {
		if r < '0' || r > '9' {
			return 0
		}
		n = n*10 + int(r-'0')
		if n > 1_000_000 {
			return 0
		}
	}
	return n
}

// effectivePermissions fills unset permission strings with the spec defaults. When no
// Authorizer is configured these are still pass-through; with one configured they are
// enforced so the shipped taxonomy matches the endpoint table.
func effectivePermissions(p PipePermissions) PipePermissions {
	if p.List == "" {
		p.List = PermPipesRead
	}
	if p.Upload == "" {
		p.Upload = PermPipesCreate
	}
	if p.Enable == "" {
		p.Enable = PermPipesEnable
	}
	if p.Disable == "" {
		p.Disable = PermPipesDisable
	}
	if p.Run == "" {
		p.Run = PermPipesRun
	}
	if p.GetRun == "" {
		p.GetRun = PermPipesRead
	}
	if p.ReadAudit == "" {
		p.ReadAudit = PermAuditRead
	}
	if p.Secrets == "" {
		p.Secrets = PermPipesSecrets
	}
	if p.Update == "" {
		p.Update = PermPipesUpdate
	}
	if p.Data == "" {
		p.Data = PermDataRead
	}
	if p.ProjectsRead == "" {
		p.ProjectsRead = PermProjectsRead
	}
	if p.ProjectsWrite == "" {
		p.ProjectsWrite = PermProjectsWrite
	}
	return p
}
