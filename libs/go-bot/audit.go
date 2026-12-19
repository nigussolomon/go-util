package gobot

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	goaudit "github.com/nigussolomon/go-util/libs/go-audit"
	goerror "github.com/nigussolomon/go-util/libs/go-error"
)

// auditMutation records an action-only audit entry through go-audit's request
// capture. It never writes payloads, tokens, or secrets.
func (s *Service) auditMutation(c *gin.Context, action string, bot *Bot) {
	goaudit.Observe(c, goaudit.Mutation{
		Action: action,
		Entity: "bot:" + bot.Name,
	})
}

// hAudit serves stored audit records for one bot. The reader is optional: when
// absent the UI receives an explicit unavailable state rather than empty data.
func (s *Service) hAudit(c *gin.Context) {
	if s.opts.AuditReader == nil {
		writeSecureError(c, goerror.Keyed(http.StatusNotImplemented, goerror.BotAuditUnavailable, nil))
		return
	}
	bot, err := s.store.Get(c.Request.Context(), c.Param("id"))
	if err != nil {
		writeSecureError(c, err)
		return
	}
	limit := 100
	if raw := c.Query("limit"); raw != "" {
		if n, convErr := strconv.Atoi(raw); convErr == nil && n > 0 && n <= 200 {
			limit = n
		}
	}
	records, err := s.opts.AuditReader.Read(c.Request.Context(), AuditQuery{
		Entity: "bot:" + bot.Name,
		Limit:  limit,
	})
	if err != nil {
		writeSecureError(c, goerror.Keyed(http.StatusServiceUnavailable, goerror.DBQueryFailed, nil))
		return
	}
	if records == nil {
		records = []goaudit.Record{}
	}
	c.JSON(http.StatusOK, gin.H{"records": records})
}
