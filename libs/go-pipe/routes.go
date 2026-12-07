package gopipe

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	goerror "github.com/nigussolomon/go-error"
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
	grp.POST("/:id/enable", e.guard(p.Enable), e.hEnable)
	grp.POST("/:id/disable", e.guard(p.Disable), e.hDisable)
	grp.POST("/:id/run", e.guard(p.Run), e.hRun)
	grp.GET("/:id/runs/:runId", e.guard(p.GetRun), e.hGetRun)
	grp.GET("/:id/audit", e.guard(p.ReadAudit), e.hAudit)
}

// guard returns a middleware that enforces permission perm, or a pass-through when
// no Authorizer is configured or perm is empty (public endpoint).
func (e *Engine) guard(perm string) gin.HandlerFunc {
	if e.opts.Authorizer == nil || perm == "" {
		return func(c *gin.Context) { c.Next() }
	}
	return e.opts.Authorizer.Require(perm)
}

func (e *Engine) hList(c *gin.Context) {
	list, err := e.List(c.Request.Context())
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

func (e *Engine) hUpload(c *gin.Context) {
	max := e.opts.MaxUploadBytes
	if max <= 0 {
		max = defaultMaxUploadBytes
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, max)
	body, err := c.GetRawData()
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
	res, err := e.Run(c.Request.Context(), c.Param("id"))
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
	return p
}
