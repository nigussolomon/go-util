package gofile

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	goerror "github.com/nigussolomon/go-util/libs/go-error"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func testServiceWithUpload(t *testing.T, upload *UploadOptions) (*Service, *fakeStore, *gorm.DB) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	store := &fakeStore{objects: map[string]bool{}, contents: map[string][]byte{}, sizes: map[string]int64{}}
	service, err := New(Options{DB: db, Store: store, Upload: upload})
	if err != nil {
		t.Fatal(err)
	}
	return service, store, db
}

func requestUpload(t *testing.T, service *Service, idempotencyKey string) *PresignedUploadResult {
	t.Helper()
	c := uploadContext(`{"fileName":"photo.jpg","mimeType":"image/jpeg"}`)
	if idempotencyKey != "" {
		c.Request.Header.Set("Idempotency-Key", idempotencyKey)
	}
	result, err := service.RequestUpload(c, RequestUploadDTO{FileName: "photo.jpg", MimeType: "image/jpeg"}, "7")
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func assertQuotaError(t *testing.T, err error) {
	t.Helper()
	appErr, ok := err.(*goerror.AppError)
	if !ok || appErr.StatusCode != http.StatusRequestEntityTooLarge || appErr.Key != goerror.FileTooLarge {
		t.Fatalf("error = %v, want 413 FILE_TOO_LARGE", err)
	}
}

func TestMaxPendingPerUser(t *testing.T) {
	service, _, _ := testServiceWithUpload(t, &UploadOptions{MaxPendingPerUser: 1})
	requestUpload(t, service, "")

	c := uploadContext(`{"fileName":"photo.jpg","mimeType":"image/jpeg"}`)
	_, err := service.RequestUpload(c, RequestUploadDTO{FileName: "photo.jpg", MimeType: "image/jpeg"}, "7")
	assertQuotaError(t, err)
}

func TestIdempotentReplayBypassesNewSessionQuota(t *testing.T) {
	service, _, _ := testServiceWithUpload(t, &UploadOptions{MaxPendingPerUser: 1})
	requestUpload(t, service, "replay-key")
	// A replay must return the existing session even though the quota is full.
	requestUpload(t, service, "replay-key")
}

func TestMaxUserBytesEnforcedAtConfirm(t *testing.T) {
	service, store, _ := testServiceWithUpload(t, &UploadOptions{MaxUserBytes: 10})
	upload := requestUpload(t, service, "")
	store.objects[upload.Key] = true
	store.sizes[upload.Key] = 20

	_, err := service.ConfirmUpload(uploadContext(""), ConfirmUploadDTO{FileID: upload.FileID, Key: upload.Key})
	assertQuotaError(t, err)
	if store.objects[upload.Key] {
		t.Fatal("over-quota object was not deleted")
	}
	var count int64
	if err := service.db.Model(&File{}).Where("id = ?", upload.FileID).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatal("over-quota session row was not removed")
	}
}

func TestCleanupAbandonedUploads(t *testing.T) {
	service, store, db := testServiceWithUpload(t, nil)
	stale := requestUpload(t, service, "")
	fresh := requestUpload(t, service, "")
	store.objects[stale.Key] = true
	if err := db.Model(&File{}).Where("id = ?", stale.FileID).
		Update("updated_at", time.Now().UTC().Add(-48*time.Hour)).Error; err != nil {
		t.Fatal(err)
	}

	result, err := CleanupAbandonedUploads(context.Background(), db, store, 24*time.Hour, 10)
	if err != nil {
		t.Fatal(err)
	}
	if result.SessionsDeleted != 1 || result.ObjectsDeleted != 1 || result.Errors != 0 {
		t.Fatalf("result = %#v", result)
	}
	var count int64
	if err := db.Model(&File{}).Where("id IN ?", []string{stale.FileID, fresh.FileID}).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("remaining sessions = %d, want 1", count)
	}
}

func TestCleanupLeavesSessionOnStorageError(t *testing.T) {
	service, store, db := testServiceWithUpload(t, nil)
	stale := requestUpload(t, service, "")
	store.objects[stale.Key] = true
	store.deleteErr = errors.New("storage unavailable")
	if err := db.Model(&File{}).Where("id = ?", stale.FileID).
		Update("updated_at", time.Now().UTC().Add(-48*time.Hour)).Error; err != nil {
		t.Fatal(err)
	}

	result, err := CleanupAbandonedUploads(context.Background(), db, store, 24*time.Hour, 10)
	if err != nil {
		t.Fatal(err)
	}
	if result.Errors != 1 || result.SessionsDeleted != 0 {
		t.Fatalf("result = %#v", result)
	}
	var count int64
	if err := db.Model(&File{}).Where("id = ?", stale.FileID).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatal("session must be retained when object deletion fails")
	}
	var row File
	if err := db.First(&row, "id = ?", stale.FileID).Error; err != nil {
		t.Fatal(err)
	}
	if row.Status != StatusPending {
		t.Fatalf("status after storage error = %q, want %q", row.Status, StatusPending)
	}
}

func TestCleanupClaimsDeletingPreventsConcurrentConfirm(t *testing.T) {
	service, store, db := testServiceWithUpload(t, nil)
	stale := requestUpload(t, service, "")
	store.objects[stale.Key] = true
	if err := db.Model(&File{}).Where("id = ?", stale.FileID).
		Update("updated_at", time.Now().UTC().Add(-48*time.Hour)).Error; err != nil {
		t.Fatal(err)
	}

	var confirmErr error
	store.onDelete = func(key string) {
		if key == stale.Key {
			_, confirmErr = service.ConfirmUpload(uploadContext(""), ConfirmUploadDTO{
				FileID: stale.FileID, Key: stale.Key,
			})
		}
	}

	result, err := CleanupAbandonedUploads(context.Background(), db, store, 24*time.Hour, 10)
	if err != nil {
		t.Fatal(err)
	}
	if confirmErr == nil {
		t.Fatal("concurrent ConfirmUpload must fail while cleanup holds StatusDeleting")
	}
	if result.SessionsDeleted != 1 || result.ObjectsDeleted != 1 {
		t.Fatalf("result = %#v", result)
	}
}

func TestCleanupOrdersOldestFirstAndHonorsContext(t *testing.T) {
	service, store, db := testServiceWithUpload(t, nil)
	if !db.Migrator().HasIndex(&File{}, "idx_files_status_updated") {
		t.Fatal("missing composite index idx_files_status_updated on files")
	}

	older := requestUpload(t, service, "")
	newer := requestUpload(t, service, "")
	_ = db.Model(&File{}).Where("id = ?", older.FileID).Update("updated_at", time.Now().UTC().Add(-72*time.Hour)).Error
	_ = db.Model(&File{}).Where("id = ?", newer.FileID).Update("updated_at", time.Now().UTC().Add(-36*time.Hour)).Error

	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := CleanupAbandonedUploads(canceled, db, store, 24*time.Hour, 1); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled cleanup err = %v, want context.Canceled", err)
	}

	res, err := CleanupAbandonedUploads(context.Background(), db, store, 24*time.Hour, 1)
	if err != nil || res.SessionsDeleted != 1 {
		t.Fatalf("res = %#v, err = %v", res, err)
	}
	var remaining File
	if err := db.First(&remaining).Error; err != nil {
		t.Fatal(err)
	}
	if remaining.ID != newer.FileID {
		t.Fatalf("expected newer session %s to remain, got %s", newer.FileID, remaining.ID)
	}
}
