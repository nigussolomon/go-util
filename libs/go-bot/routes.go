package gobot

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	goerror "github.com/nigussolomon/go-util/libs/go-error"
)

const maxSendTextBytes = 64 << 10

// RegisterManagementRoutes mounts the registry and ops API on the configured
// controller path. Every route is guarded by a go-auth permission; an
// unconfigured authorizer denies access.
func (s *Service) RegisterManagementRoutes(rg *gin.RouterGroup) {
	grp := rg.Group(s.opts.Controller.Path)
	p := effectivePermissions(s.opts.Controller.Permissions)

	grp.POST("", s.guard(p.Write), s.hCreateBot)
	grp.GET("", s.guard(p.Read), s.hListBots)
	grp.GET("/:id", s.guard(p.Read), s.hGetBot)
	grp.PATCH("/:id", s.guard(p.Write), s.hUpdateBot)
	grp.DELETE("/:id", s.guard(p.Delete), s.hDeleteBot)
	grp.POST("/:id/rotate-secret", s.guard(p.Write), s.hRotateSecret)
	grp.GET("/:id/queue", s.guard(p.Ops), s.hQueueStatus)
	grp.GET("/:id/updates", s.guard(p.Ops), s.hListUpdates)
	grp.POST("/:id/updates/:updateID/retry", s.guard(p.Ops), s.hRetryUpdate)
	grp.POST("/:id/updates/:updateID/discard", s.guard(p.Ops), s.hDiscardUpdate)
	grp.GET("/:id/audit", s.guard(p.Audit), s.hAudit)
	grp.POST("/:id/send", s.guard(p.Send), s.hSend)
}

// @Summary Create a bot
// @Tags bots
// @Accept json
// @Produce json
// @Success 201 {object} provisioningResponse
// @Router /bots [post]
func (s *Service) hCreateBot(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, s.maxManagementBodyBytes())
	var in createBotRequest
	if err := c.ShouldBindJSON(&in); err != nil {
		writeSecureError(c, bindBodyError(err))
		return
	}
	p, err := s.RegisterBot(c.Request.Context(), RegisterBotInput{
		Name: in.Name, Channel: in.Channel, Token: in.Token, Metadata: in.Metadata,
	})
	if err != nil {
		writeSecureError(c, err)
		return
	}
	s.auditMutation(c, "bot.create", p.Bot)
	c.JSON(http.StatusCreated, provisioningToResponse(p))
}

// @Summary List bots
// @Tags bots
// @Produce json
// @Success 200 {object} listResponse[botResponse]
// @Router /bots [get]
func (s *Service) hListBots(c *gin.Context) {
	ch := Channel(c.Query("channel"))
	if ch != "" && !ValidChannel(ch) {
		writeSecureError(c, invalid("unsupported channel"))
		return
	}
	q := BotQuery{
		Limit:   queryInt(c, "limit", 50, 200),
		Offset:  queryInt(c, "offset", 0, 1_000_000),
		Channel: ch,
	}
	if raw := c.Query("enabled"); raw == "true" || raw == "false" {
		enabled := raw == "true"
		q.Enabled = &enabled
	}
	result, err := s.ListBots(c.Request.Context(), q)
	if err != nil {
		writeSecureError(c, err)
		return
	}
	items := make([]botResponse, 0, len(result.Items))
	for i := range result.Items {
		items = append(items, botToResponse(&result.Items[i]))
	}
	c.JSON(http.StatusOK, listResponse[botResponse]{Items: items, Total: result.Total})
}

// @Summary Get a bot
// @Tags bots
// @Produce json
// @Success 200 {object} botResponse
// @Router /bots/{id} [get]
func (s *Service) hGetBot(c *gin.Context) {
	bot, err := s.GetBot(c.Request.Context(), c.Param("id"))
	if err != nil {
		writeSecureError(c, err)
		return
	}
	c.JSON(http.StatusOK, botToResponse(bot))
}

// @Summary Update a bot
// @Tags bots
// @Accept json
// @Produce json
// @Success 200 {object} botResponse
// @Router /bots/{id} [patch]
func (s *Service) hUpdateBot(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, s.maxManagementBodyBytes())
	var in updateBotRequest
	if err := c.ShouldBindJSON(&in); err != nil {
		writeSecureError(c, bindBodyError(err))
		return
	}
	bot, err := s.UpdateBot(c.Request.Context(), c.Param("id"), UpdateBotInput{
		Name: in.Name, Metadata: in.Metadata, Enabled: in.Enabled,
	})
	if err != nil {
		writeSecureError(c, err)
		return
	}
	s.auditMutation(c, "bot.update", bot)
	c.JSON(http.StatusOK, botToResponse(bot))
}

// @Summary Delete a bot
// @Tags bots
// @Success 204
// @Router /bots/{id} [delete]
func (s *Service) hDeleteBot(c *gin.Context) {
	bot, err := s.GetBot(c.Request.Context(), c.Param("id"))
	if err != nil {
		writeSecureError(c, err)
		return
	}
	if err := s.DeleteBot(c.Request.Context(), c.Param("id")); err != nil {
		writeSecureError(c, err)
		return
	}
	s.auditMutation(c, "bot.delete", bot)
	c.Status(http.StatusNoContent)
}

// @Summary Rotate a bot webhook secret
// @Tags bots
// @Produce json
// @Success 200 {object} provisioningResponse
// @Router /bots/{id}/rotate-secret [post]
func (s *Service) hRotateSecret(c *gin.Context) {
	p, err := s.RotateSecret(c.Request.Context(), c.Param("id"))
	if err != nil {
		writeSecureError(c, err)
		return
	}
	s.auditMutation(c, "bot.rotate", p.Bot)
	c.JSON(http.StatusOK, provisioningToResponse(p))
}

// @Summary Queue status for a bot
// @Tags bots
// @Produce json
// @Success 200 {object} QueueStatus
// @Router /bots/{id}/queue [get]
func (s *Service) hQueueStatus(c *gin.Context) {
	status, err := s.QueueStatus(c.Request.Context(), c.Param("id"))
	if err != nil {
		writeSecureError(c, err)
		return
	}
	c.JSON(http.StatusOK, status)
}

// @Summary Recent queued updates for a bot
// @Tags bots
// @Produce json
// @Success 200 {object} listResponse[UpdateItem]
// @Router /bots/{id}/updates [get]
func (s *Service) hListUpdates(c *gin.Context) {
	result, err := s.ListUpdates(c.Request.Context(), c.Param("id"), UpdateQuery{
		Status: c.Query("status"),
		Limit:  queryInt(c, "limit", 50, 200),
		Offset: queryInt(c, "offset", 0, 1_000_000),
	})
	if err != nil {
		writeSecureError(c, err)
		return
	}
	c.JSON(http.StatusOK, listResponse[UpdateItem]{Items: result.Items, Total: result.Total})
}

// @Summary Retry a failed update
// @Tags bots
// @Success 204
// @Router /bots/{id}/updates/{updateID}/retry [post]
func (s *Service) hRetryUpdate(c *gin.Context) {
	if err := s.RetryUpdate(c.Request.Context(), c.Param("id"), c.Param("updateID")); err != nil {
		writeSecureError(c, err)
		return
	}
	s.observeOps(c, "bot.retry", c.Param("id"))
	c.Status(http.StatusNoContent)
}

// @Summary Discard a failed update
// @Tags bots
// @Success 204
// @Router /bots/{id}/updates/{updateID}/discard [post]
func (s *Service) hDiscardUpdate(c *gin.Context) {
	if err := s.DiscardUpdate(c.Request.Context(), c.Param("id"), c.Param("updateID")); err != nil {
		writeSecureError(c, err)
		return
	}
	s.observeOps(c, "bot.discard", c.Param("id"))
	c.Status(http.StatusNoContent)
}

// @Summary Send a test message
// @Tags bots
// @Accept json
// @Success 200
// @Router /bots/{id}/send [post]
func (s *Service) hSend(c *gin.Context) {
	bot, err := s.GetBot(c.Request.Context(), c.Param("id"))
	if err != nil {
		writeSecureError(c, err)
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, s.maxManagementBodyBytes())
	var in sendRequest
	if err := c.ShouldBindJSON(&in); err != nil {
		writeSecureError(c, bindBodyError(err))
		return
	}
	if len(in.Text) > maxSendTextBytes {
		writeSecureError(c, invalid("message text exceeds maximum size"))
		return
	}
	allowed := false // an empty allowlist disables test sends entirely
	for _, chatID := range s.opts.Controller.SendAllowlist {
		if chatID == in.ChatID {
			allowed = true
			break
		}
	}
	if !allowed {
		writeSecureError(c, goerror.Keyed(http.StatusForbidden, goerror.AuthPermissionDenied, nil))
		return
	}
	if !s.limiter.allow(bot.ID) {
		writeSecureError(c, goerror.Keyed(http.StatusTooManyRequests, goerror.BotRateLimited, nil))
		return
	}
	if err := s.Send(c.Request.Context(), bot.Slug, OutboundMessage{
		ChatID: in.ChatID, Text: in.Text, ParseMode: in.ParseMode,
	}); err != nil {
		writeSecureError(c, err)
		return
	}
	s.auditMutation(c, "bot.send", bot)
	c.Status(http.StatusOK)
}

func (s *Service) observeOps(c *gin.Context, action, botID string) {
	bot, err := s.store.Get(c.Request.Context(), botID)
	if err != nil {
		return
	}
	s.auditMutation(c, action, bot)
}

func (s *Service) maxManagementBodyBytes() int64 {
	const minBody = 128 << 10
	limit := s.opts.MaxMetadataBytes + 64<<10
	if limit < minBody {
		return minBody
	}
	return limit
}

func bindBodyError(err error) error {
	var maxBytesErr *http.MaxBytesError
	if errors.As(err, &maxBytesErr) {
		return goerror.Keyed(http.StatusRequestEntityTooLarge, goerror.BotPayloadTooLarge, nil)
	}
	return invalid("invalid request body")
}

func queryInt(c *gin.Context, key string, fallback, max int) int {
	raw := c.Query(key)
	if raw == "" {
		return fallback
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 0 {
		return fallback
	}
	if n > max {
		return max
	}
	return n
}
