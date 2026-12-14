package goauth

import (
	"fmt"
	"time"
)

// claimDeliverySlot atomically enforces a per-user cooldown. It prevents two
// replicas from both observing an expired cooldown and sending duplicate codes.
func (s *Service) claimDeliverySlot(user any, lastSentField string, cooldown time.Duration) (bool, error) {
	primaryKey := s.schema.primaryKey(user)
	if primaryKey == nil {
		return false, fmt.Errorf("goauth: cannot claim delivery slot without a user primary key")
	}
	now := time.Now().UTC()
	result := s.db.Model(user).
		Where(s.schema.pkDBName+" = ?", primaryKey).
		Where(s.schema.column(lastSentField)+" IS NULL OR "+s.schema.column(lastSentField)+" < ?", now.Add(-cooldown)).
		Updates(map[string]any{s.schema.column(lastSentField): now})
	return result.RowsAffected == 1, result.Error
}

// consumeOneTimeCode atomically validates and clears a code. The stored hash
// is used in the WHERE clause so concurrent callers cannot both consume it.
func (s *Service) consumeOneTimeCode(user any, codeField, expiresField, attemptsField, lockField string, extra map[string]any) (bool, error) {
	primaryKey := s.schema.primaryKey(user)
	if primaryKey == nil {
		return false, fmt.Errorf("goauth: cannot consume code without a user primary key")
	}
	codeColumn := s.schema.column(codeField)
	expiresColumn := s.schema.column(expiresField)
	lockColumn := s.schema.column(lockField)
	now := time.Now().UTC()
	updates := map[string]any{
		codeColumn:                     "",
		expiresColumn:                  nil,
		s.schema.column(attemptsField): 0,
		lockColumn:                     nil,
	}
	for column, value := range extra {
		updates[column] = value
	}
	result := s.db.Model(user).
		Where(s.schema.pkDBName+" = ?", primaryKey).
		Where(codeColumn+" = ?", s.schema.stringField(user, codeField)).
		Where(expiresColumn+" > ?", now).
		Where(lockColumn+" IS NULL OR "+lockColumn+" <= ?", now).
		Updates(updates)
	return result.RowsAffected == 1, result.Error
}
