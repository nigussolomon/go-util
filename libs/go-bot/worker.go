package gobot

import (
	"context"
	"errors"
	"fmt"
	"math/rand"
	"net/http"
	"sync"
	"time"

	goerror "github.com/nigussolomon/go-util/libs/go-error"
)

// RunWorker starts the bounded worker pool and blocks until ctx is canceled.
// Callers typically run it in a goroutine and cancel on shutdown. Leases let
// another instance recover work abandoned by a crashed process.
func (s *Service) RunWorker(ctx context.Context) error {
	prefix, err := randomID()
	if err != nil {
		return err
	}
	var wg sync.WaitGroup
	for i := 0; i < s.opts.Worker.PoolSize; i++ {
		wg.Add(1)
		go func(workerID string) {
			defer wg.Done()
			s.work(ctx, workerID)
		}(fmt.Sprintf("%s-%d", prefix, i))
	}
	wg.Wait()
	return nil
}

func (s *Service) work(ctx context.Context, workerID string) {
	for {
		if ctx.Err() != nil {
			return
		}
		claims, err := s.queue.Claim(ctx, s.opts.Worker.BatchSize, s.opts.Worker.LeaseTTL, workerID)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			s.logger.Warn("bot queue claim failed", "outcome", queueSafeError(err))
			if !sleepContext(ctx, s.opts.Worker.PollInterval) {
				return
			}
			continue
		}
		if len(claims) == 0 {
			if !sleepContext(ctx, s.opts.Worker.PollInterval) {
				return
			}
			continue
		}
		for _, item := range claims {
			if ctx.Err() != nil {
				return
			}
			s.process(ctx, workerID, item)
		}
	}
}

func (s *Service) process(ctx context.Context, workerID string, item WorkItem) {
	channel := string(item.Channel)
	bot, err := s.store.Get(ctx, item.BotID)
	if err != nil {
		if ctx.Err() != nil {
			return
		}
		if appErr, ok := goerror.As(err); ok && (appErr.Key == goerror.NotFound || appErr.StatusCode == http.StatusNotFound) {
			s.failItem(ctx, workerID, item, "bot unavailable")
			return
		}
		delay := s.retryDelay(item.Attempts)
		if rerr := s.queue.Requeue(ctx, item.ID, workerID, delay, item.Attempts, safeCategory(err)); rerr != nil {
			s.logger.Error("bot queue requeue failed", "outcome", queueSafeError(rerr))
		}
		s.metrics.Observe("update", "retried", channel)
		return
	}
	adapter, ok := s.adapters[item.Channel]
	if !ok {
		s.failItem(ctx, workerID, item, "channel unavailable")
		return
	}
	_, parsed, err := adapter.ParseUpdate(item.Payload)
	if err != nil {
		s.failItem(ctx, workerID, item, "invalid update")
		return
	}
	envelope := &UpdateEnvelope{
		Channel: item.Channel,
		ID:      item.UpdateID,
		Raw:     item.Payload,
		Parsed:  parsed,
	}
	if err := s.invokeHandler(ctx, bot, envelope); err != nil {
		if ctx.Err() != nil {
			return
		}
		if !isRetryable(err) || item.Attempts >= s.opts.Worker.MaxAttempts {
			s.failItem(ctx, workerID, item, safeCategory(err))
			s.metrics.Observe("update", "deadletter", channel)
			return
		}
		delay := s.retryDelay(item.Attempts)
		if err := s.queue.Requeue(ctx, item.ID, workerID, delay, item.Attempts, safeCategory(err)); err != nil {
			s.logger.Error("bot queue requeue failed", "outcome", queueSafeError(err))
		}
		s.metrics.Observe("update", "retried", channel)
		return
	}
	ackCtx := context.WithoutCancel(ctx)
	var cancel context.CancelFunc
	if s.opts.Worker.ShutdownGrace > 0 {
		ackCtx, cancel = context.WithTimeout(ackCtx, s.opts.Worker.ShutdownGrace)
		defer cancel()
	}
	if err := s.queue.Ack(ackCtx, item.ID, workerID); err != nil {
		s.logger.Error("bot queue ack failed", "outcome", queueSafeError(err))
		return
	}
	s.metrics.Observe("update", "processed", channel)
}

func (s *Service) invokeHandler(ctx context.Context, bot *Bot, envelope *UpdateEnvelope) (err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			s.logger.Error("bot handler panic recovered", "bot_id", bot.ID, "channel", envelope.Channel)
			err = errors.New("handler panic")
		}
	}()
	return s.handler(ctx, bot, envelope)
}

func (s *Service) failItem(ctx context.Context, workerID string, item WorkItem, category string) {
	if ctx.Err() != nil {
		return
	}
	if err := s.queue.Fail(ctx, item.ID, workerID, category); err != nil {
		s.logger.Error("bot queue fail failed", "outcome", queueSafeError(err))
	}
	s.metrics.Observe("update", "failed", string(item.Channel))
}

func (s *Service) retryDelay(attempt int) time.Duration {
	delay := s.opts.Worker.BaseBackoff
	maxBackoff := s.opts.Worker.MaxBackoff
	if delay <= 0 {
		delay = time.Second
	}
	if maxBackoff < delay {
		maxBackoff = delay
	}
	for i := 1; i < attempt && delay < maxBackoff; i++ {
		if delay > maxBackoff/2 {
			delay = maxBackoff
			break
		}
		delay *= 2
	}
	// Full jitter bounded by the current backoff window.
	return time.Duration(rand.Int63n(int64(delay/2)+1)) + delay/2
}

func isRetryable(err error) bool {
	var appErr *goerror.AppError
	if errors.As(err, &appErr) {
		status := appErr.StatusCode
		if status >= 400 && status < 500 && status != http.StatusTooManyRequests {
			return false
		}
	}
	return true
}

func safeCategory(err error) string {
	var appErr *goerror.AppError
	if errors.As(err, &appErr) {
		return string(appErr.Key)
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return "context"
	}
	return "handler_error"
}

func queueSafeError(err error) string {
	return safeCategory(err)
}

func sleepContext(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
