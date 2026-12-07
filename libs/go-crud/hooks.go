package gocrud

import (
	"context"
	"database/sql"
	"strings"

	"gorm.io/gorm"
)

// HookContext is passed to every lifecycle hook. Payload is a snapshot of the
// original DTO before relation resolution; Entity is the saved/loaded entity.
type HookContext[E any] struct {
	Payload any
	Entity  *E
	ID      any
	Deleted bool
	DB      *gorm.DB
}

// Hook is a lifecycle callback. Transaction=true runs the hook and the whole
// operation inside one DB transaction; a returning error rolls back both.
type Hook[E any] struct {
	Handler     func(*HookContext[E]) error
	Transaction bool
}

// Hooks lists every supported lifecycle hook.
type Hooks[E any] struct {
	BeforeCreate  Hook[E]
	AfterCreate   Hook[E]
	BeforeUpdate  Hook[E]
	AfterUpdate   Hook[E]
	BeforeRemove  Hook[E]
	AfterRemove   Hook[E]
	BeforeFindOne Hook[E]
	AfterFindOne  Hook[E]
}

func (s *Service[E, C, U]) runHook(hook Hook[E], ctx *HookContext[E], tx *gorm.DB) error {
	if hook.Handler == nil {
		return nil
	}
	if tx != nil {
		ctx.DB = tx
	}
	return hook.Handler(ctx)
}

func (s *Service[E, C, U]) hasTransactionalHooks() bool {
	h := s.opts.Hooks
	return h.BeforeCreate.Transaction || h.AfterCreate.Transaction ||
		h.BeforeUpdate.Transaction || h.AfterUpdate.Transaction ||
		h.BeforeRemove.Transaction || h.AfterRemove.Transaction ||
		h.BeforeFindOne.Transaction || h.AfterFindOne.Transaction
}

func (s *Service[E, C, U]) transaction(fn func(*gorm.DB) error) error {
	return s.transactionWithContext(context.Background(), fn)
}

func (s *Service[E, C, U]) transactionWithContext(parent context.Context, fn func(*gorm.DB) error) error {
	if parent == nil {
		parent = context.Background()
	}
	level := strings.ToUpper(strings.ReplaceAll(s.opts.TransactionConfig.IsolationLevel, " ", "-"))
	var isolation sql.IsolationLevel
	switch level {
	case "READ-UNCOMMITTED":
		isolation = sql.LevelReadUncommitted
	case "READ-COMMITTED":
		isolation = sql.LevelReadCommitted
	case "REPEATABLE-READ":
		isolation = sql.LevelRepeatableRead
	case "SERIALIZABLE":
		isolation = sql.LevelSerializable
	default:
		isolation = sql.LevelDefault
	}
	opts := &sql.TxOptions{Isolation: isolation}
	if s.opts.TransactionConfig.Timeout > 0 {
		ctx, cancel := context.WithTimeout(parent, s.opts.TransactionConfig.Timeout)
		defer cancel()
		return s.db.WithContext(ctx).Transaction(fn, opts)
	}
	return s.db.WithContext(parent).Transaction(fn, opts)
}
