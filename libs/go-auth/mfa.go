package goauth

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	goerror "github.com/nigussolomon/go-util/libs/go-error"
	"gorm.io/gorm"
)

// ErrMFARequired is returned by Login when the account has MFA enrolled. The
// handler turns it into a 200 challenge response; no tokens are issued until
// the email OTP code is confirmed through /auth/otp/login.
var ErrMFARequired = errors.New("mfa required")

// SecurityQuestionOption is one entry in the preset recovery catalog.
type SecurityQuestionOption struct {
	Key    string `json:"key"`
	Prompt string `json:"prompt"`
}

// DefaultSecurityQuestions is the preset catalog. Answers are hashed; the
// catalog itself contains no user data and is safe to return publicly.
func DefaultSecurityQuestions() []SecurityQuestionOption {
	return []SecurityQuestionOption{
		{Key: "first_pet", Prompt: "What was the name of your first pet?"},
		{Key: "childhood_city", Prompt: "In which city did you grow up?"},
		{Key: "first_school", Prompt: "What was the name of your first school?"},
		{Key: "favorite_teacher", Prompt: "Who was your favorite teacher?"},
		{Key: "first_car", Prompt: "What was your first car?"},
	}
}

// SecurityAnswer stores only a bcrypt hash of a normalized answer.
type SecurityAnswer struct {
	ID          uint      `gorm:"primaryKey" json:"id"`
	UserID      string    `gorm:"index;uniqueIndex:idx_user_question" json:"-"`
	QuestionKey string    `gorm:"uniqueIndex:idx_user_question" json:"questionKey"`
	AnswerHash  string    `json:"-"`
	CreatedAt   time.Time `json:"createdAt"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

func (SecurityAnswer) TableName() string { return "security_answers" }

type MFAStatusView struct {
	Enabled   bool     `json:"enabled"`
	Questions []string `json:"questions"`
}

type SecurityAnswerInput struct {
	QuestionKey string `json:"questionKey"`
	Answer      string `json:"answer"`
}

func normalizeAnswer(answer string) string {
	return strings.ToLower(strings.TrimSpace(answer))
}

func questionCatalog() map[string]bool {
	allowed := map[string]bool{}
	for _, question := range DefaultSecurityQuestions() {
		allowed[question.Key] = true
	}
	return allowed
}

func (s *Service) mfaField() string {
	if name, ok := s.schema.resolve("MFAEnabled"); ok {
		return name
	}
	return s.schema.mustResolve("", "mfa_enabled")
}

func (s *Service) mfaEnabled(user any) bool {
	return s.schema.boolField(user, s.mfaField())
}

// MFAStatus reports enrollment and which recovery questions are configured.
func (s *Service) MFAStatus(userID string) MFAStatusView {
	status := MFAStatusView{Enabled: false, Questions: []string{}}
	var user any
	user = s.schema.newUser()
	if err := s.db.First(user, s.schema.pkDBName+" = ?", userID).Error; err == nil {
		status.Enabled = s.mfaEnabled(user)
	}
	var answers []SecurityAnswer
	if err := s.db.Where("user_id = ?", userID).Find(&answers).Error; err == nil {
		for _, answer := range answers {
			status.Questions = append(status.Questions, answer.QuestionKey)
		}
	}
	return status
}

// EnableMFA confirms an email OTP code and turns MFA on for the user.
func (s *Service) EnableMFA(user any, code string) error {
	if s.opts.OTP == nil || !s.opts.OTP.Enabled {
		return goerror.Keyed(http.StatusBadRequest, goerror.AuthPermissionDenied, nil)
	}
	if !s.verifyAndConsumeOTP(user, code) {
		return invalidCredentials()
	}
	if err := s.schema.setBool(user, s.mfaField(), true); err != nil {
		return err
	}
	return s.db.Save(user).Error
}

// DisableMFA confirms an email OTP code and turns MFA off.
func (s *Service) DisableMFA(user any, code string) error {
	if s.opts.OTP == nil || !s.opts.OTP.Enabled {
		return goerror.Keyed(http.StatusBadRequest, goerror.AuthPermissionDenied, nil)
	}
	if !s.verifyAndConsumeOTP(user, code) {
		return invalidCredentials()
	}
	if err := s.schema.setBool(user, s.mfaField(), false); err != nil {
		return err
	}
	return s.db.Save(user).Error
}

// SaveSecurityAnswers stores hashed answers to at least two preset questions.
func (s *Service) SaveSecurityAnswers(userID string, inputs []SecurityAnswerInput) error {
	allowed := questionCatalog()
	seen := map[string]bool{}
	hashes := map[string]string{}
	for _, input := range inputs {
		answer := normalizeAnswer(input.Answer)
		if !allowed[input.QuestionKey] || answer == "" || seen[input.QuestionKey] {
			return goerror.Keyed(http.StatusBadRequest, goerror.ValidationFailed, nil)
		}
		seen[input.QuestionKey] = true
		hash, err := hashPassword(answer)
		if err != nil {
			return err
		}
		hashes[input.QuestionKey] = hash
	}
	if len(hashes) < 2 {
		return goerror.Keyed(http.StatusBadRequest, goerror.ValidationFailed, nil)
	}
	return s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("user_id = ?", userID).Delete(&SecurityAnswer{}).Error; err != nil {
			return err
		}
		for key, hash := range hashes {
			row := SecurityAnswer{UserID: userID, QuestionKey: key, AnswerHash: hash}
			if err := tx.Create(&row).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

// RecoverMFA verifies one configured answer and disables MFA. It does not
// issue tokens: the caller still signs in normally (or resets a password).
func (s *Service) RecoverMFA(identifier, questionKey, answer string) bool {
	normalized := normalizeAnswer(answer)
	if normalized == "" || !questionCatalog()[questionKey] {
		return false
	}
	user, err := s.findByIdentifier(identifier)
	if err != nil {
		return false
	}
	userID := s.schema.primaryKey(user)
	var row SecurityAnswer
	if err := s.db.Where("user_id = ? AND question_key = ?", fmt.Sprint(userID), questionKey).First(&row).Error; err != nil {
		return false
	}
	if !secretMatches(row.AnswerHash, normalized) {
		return false
	}
	return s.db.Model(s.schema.newUser()).
		Where(s.schema.pkDBName+" = ?", userID).
		Update(s.schema.column(s.mfaField()), false).Error == nil
}
