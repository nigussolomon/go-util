package gofile

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	goerror "github.com/nigussolomon/go-error"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

type fakeStore struct {
	objects map[string]bool
	sizes   map[string]int64
	deleted []string
}

func (f *fakeStore) GeneratePresignedUploadURL(key, contentType string, expires time.Duration) (*PresignedUploadResult, error) {
	return &PresignedUploadResult{UploadURL: "https://storage.test/upload?key=" + key, Key: key}, nil
}
func (f *fakeStore) GeneratePresignedDownloadURL(key string, expires time.Duration) (string, error) {
	return "https://storage.test/download?key=" + key, nil
}
func (f *fakeStore) UploadBuffer(key string, buffer []byte, contentType string) error {
	f.objects[key] = true
	return nil
}
func (f *fakeStore) DeleteObject(key string) error {
	delete(f.objects, key)
	f.deleted = append(f.deleted, key)
	return nil
}
func (f *fakeStore) ObjectExists(key string) (bool, error) { return f.objects[key], nil }
func (f *fakeStore) ObjectSize(key string) (int64, error) {
	if f.sizes != nil {
		if sz, ok := f.sizes[key]; ok {
			return sz, nil
		}
	}
	if f.objects[key] {
		return 0, nil
	}
	return 0, fmt.Errorf("object %q not found", key)
}
func (f *fakeStore) Bucket() string    { return "test-bucket" }
func (f *fakeStore) PublicURL() string { return "https://storage.test" }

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
	service, err := New(Options{
		DB: db,
		S3: S3Options{Region: "us-east-1", Bucket: "test-bucket", AccessKeyID: "key", SecretAccessKey: "secret"},
	})
	if err != nil {
		t.Fatal(err)
	}
	store := &fakeStore{objects: map[string]bool{}, sizes: map[string]int64{}}
	service.s3 = store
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
	key := GenerateS3Key("avatars", name)
	if !strings.HasPrefix(key, "avatars/") {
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
		RequestUploadDTO{FileName: "photo.jpg", MimeType: "image/jpeg"}, "7")
	if err != nil {
		t.Fatal(err)
	}
	if upload.FileID == "" || !strings.HasPrefix(upload.Key, "uploads/") || upload.UploadURL == "" {
		t.Fatalf("upload = %#v", upload)
	}

	store.objects[upload.Key] = true
	confirmed, err := service.ConfirmUpload(uploadContext(""), ConfirmUploadDTO{FileID: upload.FileID, Key: upload.Key})
	if err != nil || confirmed.URL == "" {
		t.Fatalf("confirm = %#v, %v", confirmed, err)
	}

	url, err := service.GetDownloadURL(testContextForFile(), upload.FileID)
	if err != nil || !strings.Contains(url, upload.Key) {
		t.Fatalf("download = %q, %v", url, err)
	}

	all, err := service.FindAll(testContextForFile(), ListQuery{Page: 1, Limit: 10})
	if err != nil || len(all.Data) != 1 {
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

	deleted, err := service.DeleteFile(uploadContext(""), upload.FileID)
	if err != nil || !deleted || len(store.deleted) != 1 {
		t.Fatalf("delete = %v, %v, %v", deleted, err, store.deleted)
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

// ctxWithFileUser builds a gin context carrying a go-auth-style user (ID + permissions)
// so file ownership checks resolve against a chosen identity.
func ctxWithFileUser(id any, perms []string) *gin.Context {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/files", nil)
	c.Set("goauth.user", &struct {
		ID          any
		Permissions []string
	}{ID: id, Permissions: perms})
	return c
}

// TestFileMaxSizeEnforced verifies P1-4a: an upload whose S3 object exceeds
// MaxFileSize is rejected at confirm (413 / FILE_TOO_LARGE) and the orphaned object
// is removed.
func TestFileMaxSizeEnforced(t *testing.T) {
	service, store := testService(t)
	service.opts.Upload.MaxFileSize = 10
	upload, err := service.RequestUpload(uploadContext(`{"fileName":"big.bin","mimeType":"application/octet-stream"}`),
		RequestUploadDTO{FileName: "big.bin", MimeType: "application/octet-stream"}, "7")
	if err != nil {
		t.Fatal(err)
	}
	store.objects[upload.Key] = true
	store.sizes[upload.Key] = 100 // exceeds MaxFileSize (10)
	_, err = service.ConfirmUpload(uploadContext(""), ConfirmUploadDTO{FileID: upload.FileID, Key: upload.Key})
	appErr, ok := goerror.As(err)
	if !ok || appErr.Key != goerror.FileTooLarge || appErr.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("confirm err = %#v", err)
	}
	if store.objects[upload.Key] {
		t.Fatal("over-size object should have been deleted from storage")
	}
}

// TestFileDeleteOwnership verifies P1-4b: owner can delete; a non-owner without a
// bypass permission gets 404; a user holding the bypass permission succeeds; an
// unauthenticated caller gets 401.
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

	// Re-create and attempt a non-owner delete (no bypass) → 404, storage untouched.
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

	// Bypass user (id 8 with admin.access) can delete.
	if _, err := service.DeleteFile(ctxWithFileUser(uint(8), []string{"admin.access"}), upload2.FileID); err != nil {
		t.Fatalf("bypass delete err = %v", err)
	}
	if len(store.deleted) != 2 {
		t.Fatalf("bypass delete should reach storage, deleted = %v", store.deleted)
	}

	// Unauthenticated → 401. Use a fresh, still-existing file so GetFile succeeds
	// and the missing-user (not missing-file) path is what returns 401.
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

// TestFileUpdateOwnership verifies P1-4b: UpdateFile enforces the same owner-or-bypass
// rule as DeleteFile.
func TestFileUpdateOwnership(t *testing.T) {
	service, store := testService(t)
	service.opts.SuperAdminPermission = "admin.access"
	service.opts.OwnershipBypassPermissions = []string{"admin.access"}

	upload, err := service.RequestUpload(uploadContext(`{"fileName":"a.png","mimeType":"image/png"}`),
		RequestUploadDTO{FileName: "a.png", MimeType: "image/png"}, "7")
	if err != nil {
		t.Fatal(err)
	}
	store.objects[upload.Key] = true

	if _, err := service.UpdateFile(ctxWithFileUser(uint(8), nil), upload.FileID, UpdateFileDTO{Description: "x"}); err == nil {
		t.Fatal("non-owner update should be denied")
	}
	if _, err := service.UpdateFile(ctxWithFileUser(uint(8), []string{"admin.access"}), upload.FileID, UpdateFileDTO{Description: "ok"}); err != nil {
		t.Fatalf("bypass update err = %v", err)
	}
	// Unauthenticated update → 401 (same fail-closed rule as DeleteFile).
	_, err = service.UpdateFile(testContextForFile(), upload.FileID, UpdateFileDTO{Description: "x"})
	appErr, ok := goerror.As(err)
	if !ok || appErr.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated update err = %#v", err)
	}
}
