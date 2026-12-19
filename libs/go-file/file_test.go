package gofile

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	goerror "github.com/nigussolomon/go-util/libs/go-error"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

type fakeStore struct {
	objects         map[string]bool
	contents        map[string][]byte
	sizes           map[string]int64
	deleted         []string
	infoErr         error
	deleteErr       error
	getObjectCalls  int
	presignCalls    []presignCall
	onPresignUpload func(key, contentType string)
	onDelete        func(key string)
}

type presignCall struct {
	key         string
	contentType string
}

func (f *fakeStore) GeneratePresignedUploadURL(_ context.Context, key, contentType string, expires time.Duration) (*PresignedUploadResult, error) {
	f.presignCalls = append(f.presignCalls, presignCall{key: key, contentType: contentType})
	if f.onPresignUpload != nil {
		f.onPresignUpload(key, contentType)
	}
	return &PresignedUploadResult{UploadURL: "https://storage.test/upload?key=" + key + "&ct=" + contentType, Key: key}, nil
}
func (f *fakeStore) GeneratePresignedDownloadURL(_ context.Context, key string, expires time.Duration) (string, error) {
	return "https://storage.test/download?key=" + key, nil
}
func (f *fakeStore) UploadBuffer(_ context.Context, key string, buffer []byte, contentType string) error {
	f.objects[key] = true
	return nil
}
func (f *fakeStore) DeleteObject(_ context.Context, key string) error {
	if f.onDelete != nil {
		f.onDelete(key)
	}
	if f.deleteErr != nil {
		return f.deleteErr
	}
	delete(f.objects, key)
	f.deleted = append(f.deleted, key)
	return nil
}
func (f *fakeStore) ObjectInfo(_ context.Context, key string) (bool, int64, error) {
	if f.infoErr != nil {
		return false, 0, f.infoErr
	}
	if !f.objects[key] {
		return false, 0, nil
	}
	if f.sizes != nil {
		if sz, ok := f.sizes[key]; ok {
			return true, sz, nil
		}
	}
	return true, 0, nil
}
func (f *fakeStore) GetObject(_ context.Context, key string) (io.ReadCloser, error) {
	f.getObjectCalls++
	return io.NopCloser(bytes.NewReader(f.contents[key])), nil
}
func (f *fakeStore) Bucket() string    { return "test-bucket" }
func (f *fakeStore) PublicURL() string { return "https://storage.test" }

func strPtr(s string) *string { return &s }

func testService(t *testing.T) (*Service, *fakeStore) {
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
	service, err := New(Options{
		DB:    db,
		Store: store,
	})
	if err != nil {
		t.Fatal(err)
	}
	return service, store
}

func uploadContext(body string) *gin.Context {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/files/upload-url", strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Set("goauth.user", &struct {
		ID uint
	}{ID: 7})
	return c
}

func TestHelpers(t *testing.T) {
	name := GenerateStoredName("../../evil photo?.jpg")
	if strings.Contains(name, "/") || strings.Contains(name, "?") || strings.Contains(name, " ") {
		t.Fatalf("unsafe stored name: %q", name)
	}
	key := GenerateS3Key("../../avatars/bad?dir", name)
	if !strings.HasPrefix(key, "avatars/bad_dir/") {
		t.Fatalf("key = %q", key)
	}
	if !IsImageMime("image/jpeg") || IsImageMime("text/plain") {
		t.Fatal("IsImageMime wrong")
	}
	if extension := GetMimeTypeExtension("image/jpeg"); extension != "jpg" {
		t.Fatalf("extension = %q", extension)
	}
	if extension := GetMimeTypeExtension("application/x-custom"); extension != "bin" {
		t.Fatalf("fallback extension = %q", extension)
	}
}

func TestUploadConfirmDownloadDelete(t *testing.T) {
	service, store := testService(t)

	upload, err := service.RequestUpload(uploadContext(`{"fileName":"photo.jpg","mimeType":"image/jpeg"}`),
		RequestUploadDTO{FileName: "photo.jpg", MimeType: "image/jpeg", Folder: "avatars"}, "7")
	if err != nil {
		t.Fatal(err)
	}
	if upload.FileID == "" || !strings.HasPrefix(upload.Key, "uploads/avatars/") || upload.UploadURL == "" {
		t.Fatalf("upload = %#v", upload)
	}

	// Unconfirmed uploads must not appear in listings.
	pendingList, err := service.FindAll(testContextForFile(), ListQuery{Page: 1, Limit: 10})
	if err != nil || len(pendingList.Data) != 0 {
		t.Fatalf("unconfirmed upload leaked into list: %#v, %v", pendingList, err)
	}

	store.objects[upload.Key] = true
	confirmed, err := service.ConfirmUpload(uploadContext(""), ConfirmUploadDTO{FileID: upload.FileID, Key: upload.Key})
	if err != nil || confirmed.URL == "" || confirmed.Status != StatusConfirmed {
		t.Fatalf("confirm = %#v, %v", confirmed, err)
	}

	url, err := service.GetDownloadURL(testContextForFile(), upload.FileID)
	if err != nil || !strings.Contains(url, upload.Key) {
		t.Fatalf("download = %q, %v", url, err)
	}

	all, err := service.FindAll(testContextForFile(), ListQuery{Page: 1, Limit: 99999})
	if err != nil || len(all.Data) != 1 || all.Meta["limit"] != maxFileListLimit {
		t.Fatalf("all = %#v, %v", all, err)
	}
	mine, err := service.FindMine(testContextForFile(), "7", ListQuery{Page: 1, Limit: 10})
	if err != nil || len(mine.Data) != 1 {
		t.Fatalf("mine = %#v, %v", mine, err)
	}
	other, err := service.FindMine(testContextForFile(), "8", ListQuery{Page: 1, Limit: 10})
	if err != nil || len(other.Data) != 0 {
		t.Fatalf("other mine = %#v, %v", other, err)
	}

	// Fail-closed delete: S3 failure must keep DB row intact.
	store.deleteErr = errors.New("s3 outage")
	if _, err := service.DeleteFile(uploadContext(""), upload.FileID); err == nil {
		t.Fatal("expected S3 error to fail closed on delete")
	}
	store.deleteErr = nil

	deleted, err := service.DeleteFile(uploadContext(""), upload.FileID)
	if err != nil || !deleted || len(store.deleted) != 1 {
		t.Fatalf("delete = %v, %v, %v", deleted, err, store.deleted)
	}
}

func TestUploadInitializationReplaysByIdempotencyKey(t *testing.T) {
	service, _ := testService(t)
	firstContext := uploadContext(`{"fileName":"photo.jpg","mimeType":"image/jpeg"}`)
	firstContext.Request.Header.Set("Idempotency-Key", "upload-1")
	first, err := service.RequestUpload(firstContext,
		RequestUploadDTO{FileName: "photo.jpg", MimeType: "image/jpeg", Folder: "avatars"}, "7")
	if err != nil {
		t.Fatal(err)
	}

	secondContext := uploadContext(`{"fileName":"photo.jpg","mimeType":"image/jpeg"}`)
	secondContext.Request.Header.Set("Idempotency-Key", "upload-1")
	second, err := service.RequestUpload(secondContext,
		RequestUploadDTO{FileName: "photo.jpg", MimeType: "image/jpeg", Folder: "avatars"}, "7")
	if err != nil {
		t.Fatal(err)
	}
	if second.FileID != first.FileID || second.Key != first.Key {
		t.Fatalf("replay = %#v, first = %#v", second, first)
	}

	var count int64
	if err := service.db.Model(&File{}).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("file rows = %d, want 1", count)
	}
}

func TestUploadInitializationRejectsChangedMetadata(t *testing.T) {
	service, _ := testService(t)
	firstContext := uploadContext(`{"fileName":"photo.jpg","mimeType":"image/jpeg"}`)
	firstContext.Request.Header.Set("Idempotency-Key", "upload-2")
	if _, err := service.RequestUpload(firstContext,
		RequestUploadDTO{FileName: "photo.jpg", MimeType: "image/jpeg"}, "7"); err != nil {
		t.Fatal(err)
	}

	secondContext := uploadContext(`{"fileName":"other.jpg","mimeType":"image/jpeg"}`)
	secondContext.Request.Header.Set("Idempotency-Key", "upload-2")
	_, err := service.RequestUpload(secondContext,
		RequestUploadDTO{FileName: "other.jpg", MimeType: "image/jpeg"}, "7")
	appErr, ok := goerror.As(err)
	if !ok || appErr.Key != goerror.IdempotencyConflict {
		t.Fatalf("error = %#v, want conflict", err)
	}
}

func TestConfirmUploadIsIdempotent(t *testing.T) {
	service, store := testService(t)
	upload, err := service.RequestUpload(uploadContext(""),
		RequestUploadDTO{FileName: "photo.jpg", MimeType: "image/jpeg"}, "7")
	if err != nil {
		t.Fatal(err)
	}
	store.objects[upload.Key] = true

	first, err := service.ConfirmUpload(uploadContext(""),
		ConfirmUploadDTO{FileID: upload.FileID, Key: upload.Key})
	if err != nil {
		t.Fatal(err)
	}
	second, err := service.ConfirmUpload(uploadContext(""),
		ConfirmUploadDTO{FileID: upload.FileID, Key: upload.Key})
	if err != nil {
		t.Fatal(err)
	}
	if first.ID != second.ID || second.Status != StatusConfirmed {
		t.Fatalf("first = %#v, second = %#v", first, second)
	}
}

func testContextForFile() *gin.Context {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodGet, "/files", nil)
	return c
}

func TestMimeValidation(t *testing.T) {
	service, _ := testService(t)
	service.opts.Upload.AllowedMimeTypes = []string{"image/*"}
	_, err := service.RequestUpload(uploadContext(""),
		RequestUploadDTO{FileName: "note.txt", MimeType: "text/plain"}, "7")
	appErr, ok := goerror.As(err)
	if !ok || appErr.Key != goerror.FileInvalidMime {
		t.Fatalf("err = %#v", err)
	}
	// Case-insensitive + parameters normalized
	if _, err := service.RequestUpload(uploadContext(""),
		RequestUploadDTO{FileName: "a.png", MimeType: "IMAGE/PNG; charset=utf-8"}, "7"); err != nil {
		t.Fatalf("normalized mime rejected: %v", err)
	}
}

func TestFileRoutes(t *testing.T) {
	service, store := testService(t)
	router := gin.New()
	router.Use(goerror.LocalizedErrorHandler(goerror.Options{}))
	router.Use(func(c *gin.Context) {
		c.Set("goauth.user", &struct{ ID uint }{ID: 7})
		c.Next()
	})
	RegisterRoutes(router.Group("/api"), service)

	request := func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, req)
		return recorder
	}

	created := request(http.MethodPost, "/api/files/upload-url", `{"fileName":"a.png","mimeType":"image/png"}`)
	if created.Code != http.StatusOK {
		t.Fatalf("upload-url status = %d, body = %q", created.Code, created.Body.String())
	}
	var payload struct {
		Data PresignedUploadResult `json:"data"`
	}
	if err := json.Unmarshal(created.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}

	store.objects[payload.Data.Key] = true
	confirm := request(http.MethodPost, "/api/files/confirm",
		fmt.Sprintf(`{"fileId":%q,"key":%q}`, payload.Data.FileID, payload.Data.Key))
	if confirm.Code != http.StatusOK {
		t.Fatalf("confirm status = %d, body = %q", confirm.Code, confirm.Body.String())
	}
	mine := request(http.MethodGet, "/api/files/mine", "")
	if mine.Code != http.StatusOK || !strings.Contains(mine.Body.String(), payload.Data.FileID) {
		t.Fatalf("mine status = %d, body = %q", mine.Code, mine.Body.String())
	}
	download := request(http.MethodGet, "/api/files/"+payload.Data.FileID+"/download", "")
	if download.Code != http.StatusOK || !strings.Contains(download.Body.String(), "downloadUrl") {
		t.Fatalf("download status = %d, body = %q", download.Code, download.Body.String())
	}
}

func ctxWithFileUser(id any, perms []string) *gin.Context {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/files", nil)
	c.Set("goauth.user", &struct {
		ID          any
		Permissions []string
	}{ID: id, Permissions: perms})
	return c
}

func TestFileMaxSizeEnforcedAndFailClosed(t *testing.T) {
	service, store := testService(t)
	service.opts.Upload.MaxFileSize = 10
	upload, err := service.RequestUpload(uploadContext(`{"fileName":"big.bin","mimeType":"application/octet-stream"}`),
		RequestUploadDTO{FileName: "big.bin", MimeType: "application/octet-stream"}, "7")
	if err != nil {
		t.Fatal(err)
	}
	store.objects[upload.Key] = true
	store.sizes[upload.Key] = 100

	// Transient S3 error during confirm must fail closed (not bypass MaxFileSize).
	store.infoErr = errors.New("s3 timeout")
	if _, err := service.ConfirmUpload(uploadContext(""), ConfirmUploadDTO{FileID: upload.FileID, Key: upload.Key}); err == nil {
		t.Fatal("expected confirm to fail closed on ObjectInfo error")
	}
	store.infoErr = nil

	// Unauthenticated confirm must fail closed with 401.
	_, err = service.ConfirmUpload(testContextForFile(), ConfirmUploadDTO{FileID: upload.FileID, Key: upload.Key})
	if appErr, ok := goerror.As(err); !ok || appErr.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauth confirm err = %#v", err)
	}

	_, err = service.ConfirmUpload(uploadContext(""), ConfirmUploadDTO{FileID: upload.FileID, Key: upload.Key})
	appErr, ok := goerror.As(err)
	if !ok || appErr.Key != goerror.FileTooLarge || appErr.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("confirm err = %#v", err)
	}
	if store.objects[upload.Key] {
		t.Fatal("over-size object should have been deleted from storage")
	}
}

func TestFileDeleteOwnership(t *testing.T) {
	service, store := testService(t)
	service.opts.SuperAdminPermission = "admin.access"
	service.opts.OwnershipBypassPermissions = []string{"admin.access"}

	upload, err := service.RequestUpload(uploadContext(`{"fileName":"a.png","mimeType":"image/png"}`),
		RequestUploadDTO{FileName: "a.png", MimeType: "image/png"}, "7")
	if err != nil {
		t.Fatal(err)
	}
	store.objects[upload.Key] = true

	if deleted, err := service.DeleteFile(ctxWithFileUser(uint(7), nil), upload.FileID); err != nil || !deleted {
		t.Fatalf("owner delete = %v, %v", deleted, err)
	}
	if len(store.deleted) != 1 {
		t.Fatalf("owner delete should reach storage, deleted = %v", store.deleted)
	}

	upload2, err := service.RequestUpload(uploadContext(`{"fileName":"b.png","mimeType":"image/png"}`),
		RequestUploadDTO{FileName: "b.png", MimeType: "image/png"}, "7")
	if err != nil {
		t.Fatal(err)
	}
	store.objects[upload2.Key] = true
	_, err = service.DeleteFile(ctxWithFileUser(uint(8), nil), upload2.FileID)
	appErr, ok := goerror.As(err)
	if !ok || appErr.Key != goerror.FileNotFound || appErr.StatusCode != http.StatusNotFound {
		t.Fatalf("non-owner delete err = %#v", err)
	}
	if len(store.deleted) != 1 {
		t.Fatalf("non-owner must not delete, storage deleted = %v", store.deleted)
	}

	if _, err := service.DeleteFile(ctxWithFileUser(uint(8), []string{"admin.access"}), upload2.FileID); err != nil {
		t.Fatalf("bypass delete err = %v", err)
	}
	if len(store.deleted) != 2 {
		t.Fatalf("bypass delete should reach storage, deleted = %v", store.deleted)
	}

	fresh, err := service.RequestUpload(uploadContext(`{"fileName":"c.png","mimeType":"image/png"}`),
		RequestUploadDTO{FileName: "c.png", MimeType: "image/png"}, "7")
	if err != nil {
		t.Fatal(err)
	}
	store.objects[fresh.Key] = true
	_, err = service.DeleteFile(testContextForFile(), fresh.FileID)
	appErr, ok = goerror.As(err)
	if !ok || appErr.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated delete err = %#v", err)
	}
}

func TestFileUpdatePartialPatchAndReadOwnership(t *testing.T) {
	service, store := testService(t)
	service.opts.SuperAdminPermission = "admin.access"
	service.opts.OwnershipBypassPermissions = []string{"admin.access"}
	service.opts.EnforceReadOwnership = true

	upload, err := service.RequestUpload(uploadContext(`{"fileName":"a.png","mimeType":"image/png"}`),
		RequestUploadDTO{FileName: "a.png", MimeType: "image/png"}, "7")
	if err != nil {
		t.Fatal(err)
	}
	store.objects[upload.Key] = true
	if _, err := service.ConfirmUpload(ctxWithFileUser(uint(7), nil), ConfirmUploadDTO{FileID: upload.FileID, Key: upload.Key}); err != nil {
		t.Fatal(err)
	}

	// Read ownership blocks non-owner
	if _, err := service.GetFile(ctxWithFileUser(uint(8), nil), upload.FileID); err == nil {
		t.Fatal("non-owner GetFile should be denied when EnforceReadOwnership is true")
	}

	if _, err := service.UpdateFile(ctxWithFileUser(uint(8), nil), upload.FileID, UpdateFileDTO{Description: strPtr("x")}); err == nil {
		t.Fatal("non-owner update should be denied")
	}
	updated, err := service.UpdateFile(ctxWithFileUser(uint(8), []string{"admin.access"}), upload.FileID,
		UpdateFileDTO{Description: strPtr("ok"), Tags: strPtr("v1")})
	if err != nil || updated.Tags != "v1" {
		t.Fatalf("bypass update = %#v, %v", updated, err)
	}
	// Partial PATCH updating only Description must preserve Tags.
	patched, err := service.UpdateFile(ctxWithFileUser(uint(7), nil), upload.FileID,
		UpdateFileDTO{Description: strPtr("new-desc")})
	if err != nil || patched.Description != "new-desc" || patched.Tags != "v1" {
		t.Fatalf("partial patch wiped tags: %#v, %v", patched, err)
	}
	_, err = service.UpdateFile(testContextForFile(), upload.FileID, UpdateFileDTO{Description: strPtr("x")})
	appErr, ok := goerror.As(err)
	if !ok || appErr.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated update err = %#v", err)
	}
}

func TestFileListReadOwnershipAndSortAllowlist(t *testing.T) {
	service, store := testService(t)
	service.opts.SuperAdminPermission = "admin.access"
	service.opts.OwnershipBypassPermissions = []string{"admin.access"}
	service.opts.EnforceReadOwnership = true

	uploadAndConfirm := func(name, userID string, owner uint) string {
		t.Helper()
		u, err := service.RequestUpload(uploadContext(fmt.Sprintf(`{"fileName":%q,"mimeType":"image/png"}`, name)),
			RequestUploadDTO{FileName: name, MimeType: "image/png"}, userID)
		if err != nil {
			t.Fatal(err)
		}
		store.objects[u.Key] = true
		if _, err := service.ConfirmUpload(ctxWithFileUser(owner, nil), ConfirmUploadDTO{FileID: u.FileID, Key: u.Key}); err != nil {
			t.Fatal(err)
		}
		return u.FileID
	}
	seven := uploadAndConfirm("seven.png", "7", 7)
	eight := uploadAndConfirm("eight.png", "8", 8)

	assertIDs := func(c *gin.Context, want ...string) {
		t.Helper()
		result, err := service.FindAll(c, ListQuery{Page: 1, Limit: 10})
		if err != nil {
			t.Fatalf("FindAll -> %v", err)
		}
		if len(result.Data) != len(want) {
			t.Fatalf("FindAll returned %d files, want %d: %#v", len(result.Data), len(want), result.Data)
		}
		got := make([]string, 0, len(result.Data))
		for _, file := range result.Data {
			got = append(got, file.ID)
		}
		sort.Strings(got)
		expected := append([]string(nil), want...)
		sort.Strings(expected)
		for i := range expected {
			if got[i] != expected[i] {
				t.Errorf("file[%d] = %q, want %q", i, got[i], expected[i])
			}
		}
	}

	assertIDs(ctxWithFileUser(uint(7), nil), seven)
	assertIDs(ctxWithFileUser(uint(8), nil), eight)
	assertIDs(ctxWithFileUser(uint(9), nil))
	// Admin bypass sees every user's files.
	assertIDs(ctxWithFileUser(uint(9), []string{"admin.access"}), seven, eight)

	// No caller in the context fails closed when read ownership is enforced.
	_, err := service.FindAll(testContextForFile(), ListQuery{})
	appErr, ok := goerror.As(err)
	if !ok || appErr.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated list err = %#v", err)
	}

	// M2 regression: sort fields are allowlisted before reaching GORM Order().
	if _, err := service.FindAll(ctxWithFileUser(uint(7), nil),
		ListQuery{Page: 1, Limit: 10, OrderBy: "id); DROP TABLE files--"}); err == nil {
		t.Fatal("expected invalid orderBy to be rejected")
	} else {
		appErr, ok := goerror.As(err)
		if !ok || appErr.Key != goerror.FileInvalidSort {
			t.Fatalf("invalid orderBy err = %#v", err)
		}
	}
	if _, err := service.FindAll(ctxWithFileUser(uint(7), nil),
		ListQuery{Page: 1, Limit: 10, OrderBy: "createdAt"}); err != nil {
		t.Fatalf("valid orderBy rejected: %v", err)
	}
}

func TestS3ServiceObjectInfoDistinguishes404From500(t *testing.T) {
	var status int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			if status == http.StatusOK {
				w.Header().Set("Content-Length", "42")
			}
			w.WriteHeader(status)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	s3svc, err := NewS3Service(S3Options{
		Endpoint:        srv.URL,
		Region:          "us-east-1",
		Bucket:          "b",
		AccessKeyID:     "k",
		SecretAccessKey: "s",
		ForcePathStyle:  true,
		HTTPClient:      srv.Client(),
	})
	if err != nil {
		t.Fatal(err)
	}

	status = http.StatusOK
	exists, size, err := s3svc.ObjectInfo(context.Background(), "k1")
	if err != nil || !exists || size != 42 {
		t.Fatalf("200 ObjectInfo = (%v, %d, %v)", exists, size, err)
	}

	status = http.StatusNotFound
	exists, size, err = s3svc.ObjectInfo(context.Background(), "missing")
	if err != nil || exists || size != 0 {
		t.Fatalf("404 ObjectInfo = (%v, %d, %v)", exists, size, err)
	}

	status = http.StatusInternalServerError
	if _, _, err := s3svc.ObjectInfo(context.Background(), "err"); err == nil {
		t.Fatal("500 ObjectInfo must propagate error, not return (false, 0, nil)")
	}
}

// checksumHex is the test-only in-memory counterpart of objectChecksumHex.
func checksumHex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func TestChecksumVerification(t *testing.T) {
	service, store := testService(t)
	data := []byte("hello checksum")
	sum := checksumHex(data)
	if normalizeChecksum(strings.ToUpper(sum)) != sum {
		t.Fatal("normalizeChecksum should accept uppercase hex")
	}
	if normalizeChecksum("not-a-digest") != "" {
		t.Fatal("normalizeChecksum should reject invalid digests")
	}

	file := File{
		ID: "f1", Key: "objects/f1", Status: StatusConfirmed,
		UserID: "7", Checksum: sum, ChecksumVerified: true,
	}
	if err := service.db.Create(&file).Error; err != nil {
		t.Fatal(err)
	}
	store.objects[file.Key] = true
	store.contents[file.Key] = data

	c := uploadContext("{}")
	valid, checksum, err := service.VerifyFile(c, "f1")
	if err != nil || !valid || checksum != sum {
		t.Fatalf("verify failed: valid=%v checksum=%q err=%v", valid, checksum, err)
	}

	store.contents[file.Key] = []byte("tampered")
	valid, _, err = service.VerifyFile(c, "f1")
	if err != nil || valid {
		t.Fatalf("tampered file should fail: valid=%v err=%v", valid, err)
	}
}

// TestConfirmChecksSizeBeforeChecksum ensures an oversized upload is rejected
// from ObjectInfo metadata without downloading the object body to hash it. This
// guards against a caller forcing a large read during confirmation.
func TestConfirmChecksSizeBeforeChecksum(t *testing.T) {
	service, store := testService(t)
	service.opts.Upload.MaxFileSize = 10
	data := []byte("some data")
	sum := checksumHex(data)
	upload, err := service.RequestUpload(uploadContext(""),
		RequestUploadDTO{FileName: "big.bin", MimeType: "application/octet-stream", Checksum: sum}, "7")
	if err != nil {
		t.Fatal(err)
	}
	store.objects[upload.Key] = true
	store.sizes[upload.Key] = 100
	store.contents[upload.Key] = data

	_, err = service.ConfirmUpload(uploadContext(""), ConfirmUploadDTO{FileID: upload.FileID, Key: upload.Key})
	appErr, ok := goerror.As(err)
	if !ok || appErr.Key != goerror.FileTooLarge || appErr.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("confirm err = %#v", err)
	}
	if store.getObjectCalls != 0 {
		t.Fatalf("oversized confirm must not read the object body, getObject calls = %d", store.getObjectCalls)
	}
}

func TestAttachments(t *testing.T) {
	service, _ := testService(t)
	file := File{
		ID: "f2", Key: "objects/f2", Status: StatusConfirmed,
		UserID: "7", OriginalName: "report.pdf",
	}
	if err := service.db.Create(&file).Error; err != nil {
		t.Fatal(err)
	}
	c := uploadContext("{}")

	view, err := service.Attach(c, AttachFileDTO{
		EntityType: "business", EntityID: "42", FileID: file.ID,
	})
	if err != nil || view == nil || view.FileID != file.ID {
		t.Fatalf("attach failed: view=%+v err=%v", view, err)
	}

	items, err := service.ListAttachments(c, "business", "42")
	if err != nil || len(items) != 1 || items[0].File == nil {
		t.Fatalf("list failed: items=%+v err=%v", items, err)
	}

	if err := service.Detach(c, view.ID); err != nil {
		t.Fatal(err)
	}
	items, err = service.ListAttachments(c, "business", "42")
	if err != nil || len(items) != 0 {
		t.Fatalf("detach failed: items=%+v err=%v", items, err)
	}
}

func TestRequestUploadNormalizesMimeAndRejectsBadChecksum(t *testing.T) {
	service, store := testService(t)
	if service.opts.Upload.PendingTTL != 24*time.Hour {
		t.Fatalf("default PendingTTL = %v, want 24h", service.opts.Upload.PendingTTL)
	}

	dto := RequestUploadDTO{FileName: "pic.png", MimeType: "IMAGE/PNG; charset=utf-8"}
	upload, err := service.RequestUpload(uploadContext(""), dto, "7")
	if err != nil {
		t.Fatal(err)
	}
	if len(store.presignCalls) != 1 || store.presignCalls[0].contentType != "image/png" {
		t.Fatalf("presign contentType = %#v, want image/png", store.presignCalls)
	}
	var saved File
	if err := service.db.First(&saved, "id = ?", upload.FileID).Error; err != nil {
		t.Fatal(err)
	}
	if saved.MimeType != "image/png" {
		t.Fatalf("saved mimeType = %q, want image/png", saved.MimeType)
	}

	_, err = service.RequestUpload(uploadContext(""), RequestUploadDTO{
		FileName: "pic.png", MimeType: "image/png", Checksum: "not-a-sha256",
	}, "7")
	appErr, ok := goerror.As(err)
	if !ok || appErr.StatusCode != http.StatusBadRequest || appErr.Key != goerror.ValidationFailed {
		t.Fatalf("bad checksum err = %#v, want 400 VALIDATION_FAILED", err)
	}
}

func TestRequestUploadConcurrentIdempotencyRepresignsExisting(t *testing.T) {
	service, store := testService(t)
	dto := RequestUploadDTO{FileName: "photo.png", MimeType: "IMAGE/PNG; charset=utf-8"}
	hash := uploadRequestHash(dto, "7")
	idemKey := "race-key"
	existing := File{
		ID: "existing-id", OriginalName: dto.FileName, StoredName: "stored.png",
		MimeType: "image/png", Bucket: "test-bucket", Key: "uploads/existing-key",
		UserID: "7", Status: StatusPending, UploadIdempotencyKey: &idemKey,
		UploadRequestHash: hash, CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	}
	inserted := false
	store.onPresignUpload = func(_, _ string) {
		if !inserted {
			inserted = true
			if err := service.db.Create(&existing).Error; err != nil {
				t.Errorf("failed to simulate concurrent insert: %v", err)
			}
		}
	}

	c := uploadContext("")
	c.Request.Header.Set("Idempotency-Key", idemKey)
	res, err := service.RequestUpload(c, dto, "7")
	if err != nil {
		t.Fatal(err)
	}
	if res.FileID != existing.ID || res.Key != existing.Key {
		t.Fatalf("replayed result = %#v, want existing id/key", res)
	}
	if !strings.Contains(res.UploadURL, existing.Key) || !strings.Contains(res.UploadURL, "ct=image/png") {
		t.Fatalf("replayed UploadURL was not re-presigned for existing key/mime: %q", res.UploadURL)
	}
	if len(store.presignCalls) != 2 {
		t.Fatalf("presign calls = %d, want 2 (initial + replay)", len(store.presignCalls))
	}
}

func TestDeleteFileRemovesAttachments(t *testing.T) {
	service, store := testService(t)
	u, err := service.RequestUpload(uploadContext(""), RequestUploadDTO{FileName: "a.pdf", MimeType: "application/pdf"}, "7")
	if err != nil {
		t.Fatal(err)
	}
	store.objects[u.Key] = true
	if _, err := service.ConfirmUpload(uploadContext(""), ConfirmUploadDTO{FileID: u.FileID, Key: u.Key}); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Attach(uploadContext(""), AttachFileDTO{
		EntityType: "invoice", EntityID: "1", FileID: u.FileID,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := service.DeleteFile(uploadContext(""), u.FileID); err != nil {
		t.Fatal(err)
	}
	var count int64
	if err := service.db.Model(&Attachment{}).Where("file_id = ?", u.FileID).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("remaining attachments = %d, want 0", count)
	}
}

func TestListAttachmentsOwnershipEnforcement(t *testing.T) {
	service, _ := testService(t)
	service.opts.EnforceReadOwnership = true
	service.opts.OwnershipBypassPermissions = []string{"admin.access"}

	files := []File{
		{ID: "f-user7", Key: "uploads/u7", Status: StatusConfirmed, UserID: "7", OriginalName: "u7.pdf"},
		{ID: "f-user8", Key: "uploads/u8", Status: StatusConfirmed, UserID: "8", OriginalName: "u8.pdf"},
	}
	for i := range files {
		if err := service.db.Create(&files[i]).Error; err != nil {
			t.Fatal(err)
		}
		att := Attachment{ID: fmt.Sprintf("att-%d", i), EntityType: "doc", EntityID: "100", FileID: files[i].ID, CreatedAt: time.Now().UTC().Add(time.Duration(i) * time.Second)}
		if err := service.db.Create(&att).Error; err != nil {
			t.Fatal(err)
		}
	}

	if _, err := service.ListAttachments(testContextForFile(), "doc", "100"); err == nil {
		t.Fatal("unauthenticated ListAttachments must fail closed when EnforceReadOwnership is true")
	} else if appErr, ok := goerror.As(err); !ok || appErr.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauth err = %#v, want 401", err)
	}

	items7, err := service.ListAttachments(ctxWithFileUser(uint(7), nil), "doc", "100")
	if err != nil || len(items7) != 1 || items7[0].FileID != "f-user7" {
		t.Fatalf("user 7 attachments = %#v, err = %v", items7, err)
	}

	itemsAdmin, err := service.ListAttachments(ctxWithFileUser(uint(9), []string{"admin.access"}), "doc", "100")
	if err != nil || len(itemsAdmin) != 2 {
		t.Fatalf("admin attachments = %#v, err = %v", itemsAdmin, err)
	}
}

func TestS3ServiceDefaultHTTPClientHasTransportTimeouts(t *testing.T) {
	s3svc, err := NewS3Service(S3Options{
		Endpoint:        "http://127.0.0.1:9000",
		Region:          "us-east-1",
		Bucket:          "bucket",
		AccessKeyID:     "k",
		SecretAccessKey: "s",
		ForcePathStyle:  true,
	})
	if err != nil {
		t.Fatal(err)
	}
	client, ok := s3svc.Client().Options().HTTPClient.(*http.Client)
	if !ok {
		t.Fatalf("expected *http.Client, got %T", s3svc.Client().Options().HTTPClient)
	}
	if client.Timeout != 0 {
		t.Fatalf("default S3 http.Client.Timeout = %v, want 0 (transport-level timeouts only)", client.Timeout)
	}
	tr, ok := client.Transport.(*http.Transport)
	if !ok || tr.ResponseHeaderTimeout <= 0 || tr.TLSHandshakeTimeout <= 0 {
		t.Fatalf("expected transport-level timeouts, got %#v", client.Transport)
	}
}
