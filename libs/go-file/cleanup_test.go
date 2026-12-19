package gofile

import (
	"context"
	"errors"
	"fmt"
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

func TestCleanupRestoresRowWhenParentContextCanceled(t *testing.T) {
	service, store, db := testServiceWithUpload(t, nil)
	stale := requestUpload(t, service, "")
	store.objects[stale.Key] = true
	if err := db.Model(&File{}).Where("id = ?", stale.FileID).
		Update("updated_at", time.Now().UTC().Add(-48*time.Hour)).Error; err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	store.onDelete = func(key string) {
		if key == stale.Key {
			cancel()
			store.deleteErr = context.Canceled
		}
	}

	result, err := CleanupAbandonedUploads(ctx, db, store, 24*time.Hour, 10)
	if err != nil {
		t.Fatal(err)
	}
	if result.Errors != 1 || result.SessionsDeleted != 0 {
		t.Fatalf("result = %#v, want Errors=1 SessionsDeleted=0", result)
	}

	var row File
	if err := db.First(&row, "id = ?", stale.FileID).Error; err != nil {
		t.Fatal(err)
	}
	if row.Status != StatusPending {
		t.Fatalf("status after canceled delete = %q, want %q", row.Status, StatusPending)
	}
}

func TestListAttachmentsOwnershipJoinBeforeLimit(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	store := &fakeStore{objects: map[string]bool{}, contents: map[string][]byte{}, sizes: map[string]int64{}}
	service, err := New(Options{DB: db, Store: store, EnforceReadOwnership: true})
	if err != nil {
		t.Fatal(err)
	}

	base := time.Now().UTC().Add(-time.Hour)
	for i := 0; i < maxFileListLimit+5; i++ {
		f := File{
			ID: fmt.Sprintf("other-file-%d", i), OriginalName: "other.txt", StoredName: fmt.Sprintf("other-%d.txt", i),
			MimeType: "text/plain", Bucket: "test-bucket", Key: fmt.Sprintf("uploads/other-%d.txt", i),
			UserID: "other-user", Status: StatusConfirmed, CreatedAt: base.Add(time.Duration(i) * time.Second), UpdatedAt: base,
		}
		if err := db.Create(&f).Error; err != nil {
			t.Fatal(err)
		}
		att := Attachment{
			ID: fmt.Sprintf("other-att-%d", i), EntityType: "doc", EntityID: "1", FileID: f.ID,
			CreatedAt: base.Add(time.Duration(i) * time.Second),
		}
		if err := db.Create(&att).Error; err != nil {
			t.Fatal(err)
		}
	}

	ownFile := File{
		ID: "own-file", OriginalName: "mine.txt", StoredName: "mine.txt",
		MimeType: "text/plain", Bucket: "test-bucket", Key: "uploads/mine.txt",
		UserID: "7", Status: StatusConfirmed, CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	}
	if err := db.Create(&ownFile).Error; err != nil {
		t.Fatal(err)
	}
	ownAtt := Attachment{
		ID: "own-att", EntityType: "doc", EntityID: "1", FileID: ownFile.ID, CreatedAt: time.Now().UTC(),
	}
	if err := db.Create(&ownAtt).Error; err != nil {
		t.Fatal(err)
	}

	got, err := service.ListAttachments(uploadContext(""), "doc", "1")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ID != ownAtt.ID || got[0].File == nil || got[0].File.ID != ownFile.ID {
		t.Fatalf("ListAttachments = %#v, want 1 attachment (%s)", got, ownAtt.ID)
	}
}

type hookObjectStore struct {
	ObjectStore
	onObjectInfo func(key string)
}

func (h *hookObjectStore) ObjectInfo(ctx context.Context, key string) (bool, int64, error) {
	if h.onObjectInfo != nil {
		h.onObjectInfo(key)
	}
	return h.ObjectStore.ObjectInfo(ctx, key)
}

func TestConfirmUploadReturnsNotFoundWhenRowDeletedConcurrently(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	baseStore := &fakeStore{objects: map[string]bool{}, contents: map[string][]byte{}, sizes: map[string]int64{}}
	store := &hookObjectStore{ObjectStore: baseStore}
	service, err := New(Options{DB: db, Store: store})
	if err != nil {
		t.Fatal(err)
	}

	upload := requestUpload(t, service, "")
	baseStore.objects[upload.Key] = true
	baseStore.sizes[upload.Key] = 10

	store.onObjectInfo = func(key string) {
		if key == upload.Key {
			_ = db.Where("id = ?", upload.FileID).Delete(&File{}).Error
		}
	}

	_, err = service.ConfirmUpload(uploadContext(""), ConfirmUploadDTO{FileID: upload.FileID, Key: upload.Key})
	appErr, ok := err.(*goerror.AppError)
	if !ok || appErr.StatusCode != http.StatusNotFound || appErr.Key != goerror.FileNotFound {
		t.Fatalf("ConfirmUpload err = %v, want 404 FILE_NOT_FOUND", err)
	}
}
