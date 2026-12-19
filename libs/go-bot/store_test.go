package gobot

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/glebarez/sqlite"
	goerror "github.com/nigussolomon/go-util/libs/go-error"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func testDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "bot.db")), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestGORMStoreCRUD(t *testing.T) {
	ctx := context.Background()
	store := NewGORMStore(testDB(t))
	bot := &Bot{ID: "bot-1", Channel: ChannelTelegram, Name: "Main", Slug: "abcdefghijklmnopqrstuvwx", Enabled: true}

	if err := store.Create(ctx, bot, []byte("cipher"), []byte("hash")); err != nil {
		t.Fatal(err)
	}
	if bot.CreatedAt.IsZero() {
		t.Fatal("Create did not populate timestamps")
	}
	got, err := store.Get(ctx, "bot-1")
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "Main" || got.Slug != bot.Slug {
		t.Fatalf("unexpected bot %#v", got)
	}
	byRoute, err := store.GetByRoute(ctx, ChannelTelegram, bot.Slug)
	if err != nil || byRoute.ID != "bot-1" {
		t.Fatalf("GetByRoute failed: %#v %v", byRoute, err)
	}
	ct, err := store.TokenCipherText(ctx, "bot-1")
	if err != nil || string(ct) != "cipher" {
		t.Fatalf("TokenCipherText failed: %q %v", ct, err)
	}
	hash, err := store.SecretHash(ctx, "bot-1")
	if err != nil || string(hash) != "hash" {
		t.Fatalf("SecretHash failed: %q %v", hash, err)
	}
	if err := store.SetSecretHash(ctx, "bot-1", []byte("new-hash")); err != nil {
		t.Fatal(err)
	}
	hash, _ = store.SecretHash(ctx, "bot-1")
	if string(hash) != "new-hash" {
		t.Fatal("SetSecretHash did not persist")
	}

	got.Name = "Renamed"
	got.Enabled = false
	if err := store.Update(ctx, got); err != nil {
		t.Fatal(err)
	}
	reloaded, _ := store.Get(ctx, "bot-1")
	if reloaded.Name != "Renamed" || reloaded.Enabled {
		t.Fatalf("Update did not persist: %#v", reloaded)
	}
	enabled := false
	items, total, err := store.List(ctx, BotQuery{Limit: 1, Enabled: &enabled})
	if err != nil || total != 1 || len(items) != 1 {
		t.Fatalf("List failed: %d %d %v", total, len(items), err)
	}
	if err := store.Delete(ctx, "bot-1"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Get(ctx, "bot-1"); err == nil {
		t.Fatal("deleted bot was still found")
	}
}

func TestGORMStoreDeleteRemovesQueuedUpdates(t *testing.T) {
	ctx := context.Background()
	db := testDB(t)
	store := NewGORMStore(db)
	bot := &Bot{ID: "bot-del", Channel: ChannelTelegram, Name: "Bot", Slug: "abcdefghijklmnopqrstuvwx", Enabled: true}
	if err := store.Create(ctx, bot, nil, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := NewGORMQueue(db).Enqueue(ctx, WorkItem{
		BotID: bot.ID, Channel: ChannelTelegram, UpdateID: "1", Payload: []byte(`{}`),
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.Delete(ctx, bot.ID); err != nil {
		t.Fatal(err)
	}
	var count int64
	if err := db.Model(&updateRecord{}).Where("bot_id = ?", bot.ID).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("queued updates survived delete: %d %v", count, err)
	}
}

func TestGORMStoreErrorMapping(t *testing.T) {
	ctx := context.Background()
	store := NewGORMStore(testDB(t))
	first := &Bot{ID: "bot-1", Channel: ChannelTelegram, Name: "One", Slug: "abcdefghijklmnopqrstuvwx", Enabled: true}
	second := &Bot{ID: "bot-2", Channel: ChannelTelegram, Name: "Two", Slug: first.Slug, Enabled: true}
	if err := store.Create(ctx, first, nil, nil); err != nil {
		t.Fatal(err)
	}
	err := store.Create(ctx, second, nil, nil)
	appErr, ok := goerror.As(err)
	if !ok || appErr.Key != goerror.BotSlugConflict {
		t.Fatalf("duplicate was not mapped to BotSlugConflict: %v", err)
	}
	_, err = store.Get(ctx, "missing")
	appErr, ok = goerror.As(err)
	if !ok || appErr.Key != goerror.NotFound {
		t.Fatalf("missing row was not mapped to NotFound: %v", err)
	}
}

func TestGORMStoreUpdatePreservesRotatedSecretAndChecksNotFound(t *testing.T) {
	ctx := context.Background()
	store := NewGORMStore(testDB(t))
	bot := &Bot{ID: "bot-1", Channel: ChannelTelegram, Name: "One", Slug: "abcdefghijklmnopqrstuvwx", Enabled: true}
	if err := store.Create(ctx, bot, []byte("cipher"), []byte("old-hash")); err != nil {
		t.Fatal(err)
	}
	// Simulate concurrent RotateSecret after caller loaded bot.
	stale, err := store.Get(ctx, "bot-1")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SetSecretHash(ctx, "bot-1", []byte("rotated-hash")); err != nil {
		t.Fatal(err)
	}
	stale.Name = "Updated"
	stale.Enabled = false
	if err := store.Update(ctx, stale); err != nil {
		t.Fatal(err)
	}
	hash, err := store.SecretHash(ctx, "bot-1")
	if err != nil || string(hash) != "rotated-hash" {
		t.Fatalf("Update reverted rotated secret hash: %q %v", hash, err)
	}
	ct, err := store.TokenCipherText(ctx, "bot-1")
	if err != nil || string(ct) != "cipher" {
		t.Fatalf("Update altered token cipher: %q %v", ct, err)
	}

	err = store.Update(ctx, &Bot{ID: "missing", Name: "Nope"})
	appErr, ok := goerror.As(err)
	if !ok || appErr.Key != goerror.NotFound {
		t.Fatalf("missing update was not mapped to NotFound: %v", err)
	}
}

func TestMigrateCreatesCompositeIndexes(t *testing.T) {
	db := testDB(t)
	for _, idx := range []string{
		"idx_bot_updates_status_available",
		"idx_bot_updates_status_lease",
		"idx_bot_updates_bot_status_created",
	} {
		if !db.Migrator().HasIndex(&updateRecord{}, idx) {
			t.Fatalf("missing composite index %q", idx)
		}
	}
}
