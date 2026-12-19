package gobot

import (
	"context"
	"errors"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	goerror "github.com/nigussolomon/go-util/libs/go-error"
)

func runWorkerFor(t *testing.T, service *Service, until func() bool) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- service.RunWorker(ctx) }()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if until() {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("worker did not stop after cancellation")
	}
}

func TestWorkerProcessesUpdateOnce(t *testing.T) {
	ctx := context.Background()
	service, adapter, _ := newTestService(t)
	service.opts.Worker.PollInterval = 5 * time.Millisecond
	p, err := service.RegisterBot(ctx, RegisterBotInput{Name: "Bot", Channel: ChannelTelegram, Token: "token"})
	if err != nil {
		t.Fatal(err)
	}
	var calls int32
	service.handler = func(ctx context.Context, bot *Bot, update *UpdateEnvelope) error {
		atomic.AddInt32(&calls, 1)
		if bot.ID != p.Bot.ID || update.ID != "11" || update.Channel != ChannelTelegram {
			return errors.New("unexpected envelope")
		}
		_ = adapter
		return nil
	}
	if _, err := service.queue.Enqueue(ctx, WorkItem{
		BotID: p.Bot.ID, Channel: ChannelTelegram, UpdateID: "11",
		Payload: []byte(`{"update_id":11}`),
	}); err != nil {
		t.Fatal(err)
	}
	runWorkerFor(t, service, func() bool {
		status, _ := service.QueueStatus(ctx, p.Bot.ID)
		return status != nil && status.Done == 1
	})
	if got := atomic.LoadInt32(&calls); got != 1 {
		t.Fatalf("handler called %d times", got)
	}
}

func TestWorkerDeadlettersAfterMaxAttempts(t *testing.T) {
	ctx := context.Background()
	service, _, _ := newTestService(t)
	service.opts.Worker.PollInterval = 5 * time.Millisecond
	service.opts.Worker.BaseBackoff = time.Millisecond
	service.opts.Worker.MaxBackoff = 2 * time.Millisecond
	service.opts.Worker.MaxAttempts = 2
	service.handler = func(ctx context.Context, bot *Bot, update *UpdateEnvelope) error {
		return goerror.Keyed(http.StatusInternalServerError, goerror.InternalError, nil)
	}
	p, err := service.RegisterBot(ctx, RegisterBotInput{Name: "Bot", Channel: ChannelTelegram, Token: "token"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.queue.Enqueue(ctx, WorkItem{
		BotID: p.Bot.ID, Channel: ChannelTelegram, UpdateID: "12",
		Payload: []byte(`{"update_id":12}`),
	}); err != nil {
		t.Fatal(err)
	}
	runWorkerFor(t, service, func() bool {
		status, _ := service.QueueStatus(ctx, p.Bot.ID)
		return status != nil && status.Failed == 1
	})
	listed, _ := service.ListUpdates(ctx, p.Bot.ID, UpdateQuery{})
	items := listed.Items
	if len(items) != 1 || items[0].Attempts != 2 {
		t.Fatalf("unexpected retry history %#v", items)
	}
}

func TestWorkerDeadlettersPermanentErrorImmediately(t *testing.T) {
	ctx := context.Background()
	service, _, _ := newTestService(t)
	service.opts.Worker.PollInterval = 5 * time.Millisecond
	service.opts.Worker.MaxAttempts = 5
	service.handler = func(ctx context.Context, bot *Bot, update *UpdateEnvelope) error {
		return goerror.Keyed(http.StatusBadRequest, goerror.ValidationFailed, nil)
	}
	p, err := service.RegisterBot(ctx, RegisterBotInput{Name: "Bot", Channel: ChannelTelegram, Token: "token"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.queue.Enqueue(ctx, WorkItem{
		BotID: p.Bot.ID, Channel: ChannelTelegram, UpdateID: "13",
		Payload: []byte(`{"update_id":13}`),
	}); err != nil {
		t.Fatal(err)
	}
	runWorkerFor(t, service, func() bool {
		status, _ := service.QueueStatus(ctx, p.Bot.ID)
		return status != nil && status.Failed == 1
	})
	listed, _ := service.ListUpdates(ctx, p.Bot.ID, UpdateQuery{})
	items := listed.Items
	if len(items) != 1 || items[0].Attempts != 1 {
		t.Fatalf("permanent error was retried: %#v", items)
	}
}

func TestWorkerRecoversHandlerPanic(t *testing.T) {
	ctx := context.Background()
	service, _, _ := newTestService(t)
	service.opts.Worker.PollInterval = 5 * time.Millisecond
	service.opts.Worker.MaxAttempts = 1
	service.handler = func(ctx context.Context, bot *Bot, update *UpdateEnvelope) error {
		panic("boom")
	}
	p, err := service.RegisterBot(ctx, RegisterBotInput{Name: "Bot", Channel: ChannelTelegram, Token: "token"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.queue.Enqueue(ctx, WorkItem{
		BotID: p.Bot.ID, Channel: ChannelTelegram, UpdateID: "14",
		Payload: []byte(`{"update_id":14}`),
	}); err != nil {
		t.Fatal(err)
	}
	runWorkerFor(t, service, func() bool {
		status, _ := service.QueueStatus(ctx, p.Bot.ID)
		return status != nil && status.Failed == 1
	})
}

func TestWorkerHonorsShutdownGraceOnAck(t *testing.T) {
	ctx := context.Background()
	service, _, _ := newTestService(t)
	service.opts.Worker.ShutdownGrace = time.Second
	p, err := service.RegisterBot(ctx, RegisterBotInput{Name: "Bot", Channel: ChannelTelegram, Token: "token"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.queue.Enqueue(ctx, WorkItem{
		BotID: p.Bot.ID, Channel: ChannelTelegram, UpdateID: "15",
		Payload: []byte(`{"update_id":15}`),
	}); err != nil {
		t.Fatal(err)
	}
	claims, err := service.queue.Claim(ctx, 1, time.Minute, "w-1")
	if err != nil || len(claims) != 1 {
		t.Fatalf("claim failed: %v", err)
	}

	workCtx, cancel := context.WithCancel(ctx)
	service.handler = func(hctx context.Context, bot *Bot, update *UpdateEnvelope) error {
		cancel() // simulate shutdown while handler completes cleanly
		return nil
	}
	service.process(workCtx, "w-1", claims[0])

	status, err := service.QueueStatus(ctx, p.Bot.ID)
	if err != nil || status.Done != 1 {
		t.Fatalf("expected item to be Acked under ShutdownGrace, got %#v (err=%v)", status, err)
	}
}

func TestWorkerDoesNotDeadletterOnShutdown(t *testing.T) {
	ctx := context.Background()
	service, _, _ := newTestService(t)
	service.opts.Worker.MaxAttempts = 1
	p, err := service.RegisterBot(ctx, RegisterBotInput{Name: "Bot", Channel: ChannelTelegram, Token: "token"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.queue.Enqueue(ctx, WorkItem{
		BotID: p.Bot.ID, Channel: ChannelTelegram, UpdateID: "16",
		Payload: []byte(`{"update_id":16}`),
	}); err != nil {
		t.Fatal(err)
	}
	claims, err := service.queue.Claim(ctx, 1, time.Minute, "w-1")
	if err != nil || len(claims) != 1 {
		t.Fatalf("claim failed: %v", err)
	}

	workCtx, cancel := context.WithCancel(ctx)
	service.handler = func(hctx context.Context, bot *Bot, update *UpdateEnvelope) error {
		cancel()
		return context.Canceled
	}
	service.process(workCtx, "w-1", claims[0])

	status, err := service.QueueStatus(ctx, p.Bot.ID)
	if err != nil || status.Failed != 0 || status.Processing != 1 {
		t.Fatalf("shutdown should not dead-letter item, got %#v (err=%v)", status, err)
	}
}

type transientErrorStore struct {
	Store
	err error
}

func (s transientErrorStore) Get(ctx context.Context, id string) (*Bot, error) {
	return nil, s.err
}

func TestWorkerStoreGetTransientErrorRequeues(t *testing.T) {
	ctx := context.Background()
	service, _, _ := newTestService(t)
	service.opts.Worker.BaseBackoff = time.Millisecond
	service.opts.Worker.MaxBackoff = 2 * time.Millisecond
	p, err := service.RegisterBot(ctx, RegisterBotInput{Name: "Bot", Channel: ChannelTelegram, Token: "token"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.queue.Enqueue(ctx, WorkItem{
		BotID: p.Bot.ID, Channel: ChannelTelegram, UpdateID: "17",
		Payload: []byte(`{"update_id":17}`),
	}); err != nil {
		t.Fatal(err)
	}
	claims, err := service.queue.Claim(ctx, 1, time.Minute, "w-1")
	if err != nil || len(claims) != 1 {
		t.Fatalf("claim failed: %v", err)
	}
	realStore := service.store
	service.store = transientErrorStore{
		Store: realStore,
		err:   goerror.Keyed(http.StatusInternalServerError, goerror.DBQueryFailed, nil),
	}
	service.process(ctx, "w-1", claims[0])
	service.store = realStore

	status, err := service.QueueStatus(ctx, p.Bot.ID)
	if err != nil || status.Pending != 1 || status.Failed != 0 {
		t.Fatalf("transient store.Get error should requeue, got %#v (err=%v)", status, err)
	}
}

func TestRetryDelayDoesNotOverflow(t *testing.T) {
	service, _, _ := newTestService(t)
	service.opts.Worker.BaseBackoff = time.Hour
	service.opts.Worker.MaxBackoff = 24 * time.Hour
	for _, attempt := range []int{0, 1, 5, 30, 1000} {
		d := service.retryDelay(attempt)
		if d <= 0 || d > service.opts.Worker.MaxBackoff {
			t.Fatalf("attempt %d: invalid delay %v", attempt, d)
		}
	}
}
