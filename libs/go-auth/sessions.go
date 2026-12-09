package goauth

import (
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	goerror "github.com/nigussolomon/go-util/libs/go-error"
)

// SessionView is the sanitized session representation returned by the admin
// session endpoints. Nonce hashes are never included.
type SessionView struct {
	ID         string     `json:"id"`
	UserID     string     `json:"userId"`
	CreatedAt  time.Time  `json:"createdAt"`
	ExpiresAt  time.Time  `json:"expiresAt"`
	LastUsedAt *time.Time `json:"lastUsedAt,omitempty"`
	RevokedAt  *time.Time `json:"revokedAt,omitempty"`
}

// LogoutAll invalidates every session for the current user. In single-session
// mode the stored user-row nonces are cleared; in multi-session mode all session
// rows are revoked.
func (s *Service) LogoutAll(c *gin.Context) error {
	user, err := userFromContext(c)
	if err != nil {
		return err
	}
	userID := fmt.Sprint(user.ID)
	if s.multiSession() {
		return s.revokeAllSessions(userID)
	}
	stored, err := s.userByID(convertID(s.schema, userID))
	if err != nil {
		return invalidCredentials()
	}
	return s.clearTokens(stored)
}

// ListUserSessions returns all sessions belonging to a user (including revoked
// ones), newest first. Only safe metadata is exposed.
func (s *Service) ListUserSessions(userID string) ([]SessionView, error) {
	var sessions []Session
	if err := s.db.Where("user_id = ?", userID).Order("id DESC").Find(&sessions).Error; err != nil {
		return nil, err
	}
	views := make([]SessionView, 0, len(sessions))
	for _, session := range sessions {
		views = append(views, SessionView{
			ID:         fmt.Sprint(session.ID),
			UserID:     session.UserID,
			CreatedAt:  session.CreatedAt,
			ExpiresAt:  session.ExpiresAt,
			LastUsedAt: session.LastUsedAt,
			RevokedAt:  session.RevokedAt,
		})
	}
	return views, nil
}

// RevokeUserSession revokes one session of a user. Unknown, foreign, or already
// revoked sessions return a 404.
func (s *Service) RevokeUserSession(userID, sessionID string) error {
	id, err := strconv.ParseUint(sessionID, 10, 64)
	if err != nil {
		return goerror.Keyed(http.StatusNotFound, goerror.NotFound, nil)
	}
	now := time.Now().UTC()
	result := s.db.Model(&Session{}).
		Where("id = ? AND user_id = ? AND revoked_at IS NULL", uint(id), userID).
		Update("revoked_at", &now)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return goerror.Keyed(http.StatusNotFound, goerror.NotFound, nil)
	}
	return nil
}
