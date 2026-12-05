package gofile

import (
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"time"
	"unicode"

	"github.com/gin-gonic/gin"
	goerror "github.com/nigussolomon/go-error"
	"gorm.io/gorm"
)

type RequestUploadDTO struct {
	FileName string `json:"fileName" validate:"required" example:"avatar.png"`
	MimeType string `json:"mimeType" validate:"required" example:"image/png"`
	Folder   string `json:"folder,omitempty" example:"uploads"`
}

type ConfirmUploadDTO struct {
	FileID string `json:"fileId" validate:"required" example:"9f1c2e3a-6b7d-4c8e-9f01-2a3b4c5d6e7f"`
	Key    string `json:"key" validate:"required" example:"uploads/avatar.png"`
}

type UpdateFileDTO struct {
	Description string `json:"description,omitempty" example:"Profile picture"`
	Tags        string `json:"tags,omitempty" example:"avatar,profile"`
}

type ListQuery struct {
	Page           int    `form:"page" example:"1"`
	Limit          int    `form:"limit" example:"20"`
	OrderBy        string `form:"orderBy" example:"createdAt"`
	OrderDirection string `form:"orderDirection" example:"desc"`
}

type ListResult struct {
	Data []File         `json:"data"`
	Meta map[string]any `json:"meta"`
}

type Service struct {
	db   *gorm.DB
	opts Options
	s3   ObjectStore
}

func New(opts Options) (*Service, error) {
	if opts.DB == nil {
		return nil, errors.New("gofile: DB is required")
	}
	storage, err := NewS3Service(opts.S3)
	if err != nil {
		return nil, err
	}
	if opts.Upload == nil {
		opts.Upload = &UploadOptions{}
	}
	if opts.Upload.PathPrefix == "" {
		opts.Upload.PathPrefix = "uploads"
	}
	if opts.Upload.PresignedURLExpiresIn == 0 {
		opts.Upload.PresignedURLExpiresIn = time.Hour
	}
	if opts.Controller == nil {
		opts.Controller = &ControllerOptions{Enable: true, Path: "files"}
	}
	if opts.Controller.Path == "" {
		opts.Controller.Path = "files"
	}
	return &Service{db: opts.DB, opts: opts, s3: storage}, nil
}

func (s *Service) S3() ObjectStore { return s.s3 }

func (s *Service) expiresIn() time.Duration { return s.opts.Upload.PresignedURLExpiresIn }

func (s *Service) publicURL(key string) string {
	base := s.s3.PublicURL()
	if base == "" {
		return ""
	}
	return trimSlash(base) + "/" + key
}

func (s *Service) mimeAllowed(mime string) bool {
	allowed := s.opts.Upload.AllowedMimeTypes
	if len(allowed) == 0 {
		return true
	}
	for _, candidate := range allowed {
		if candidate == mime {
			return true
		}
		if strings.HasSuffix(candidate, "/*") && strings.HasPrefix(mime, strings.TrimSuffix(candidate, "*")) {
			return true
		}
	}
	return false
}

// RequestUpload validates metadata, creates a pending File row, and presigns a PUT.
func (s *Service) RequestUpload(c *gin.Context, dto RequestUploadDTO, userID string) (*PresignedUploadResult, error) {
	if dto.FileName == "" || dto.MimeType == "" {
		return nil, goerror.Keyed(http.StatusBadRequest, goerror.ValidationFailed, nil)
	}
	if !s.mimeAllowed(dto.MimeType) {
		return nil, goerror.Keyed(http.StatusBadRequest, goerror.FileInvalidMime, nil)
	}

	storedName := GenerateStoredName(dto.FileName)
	prefix := dto.Folder
	if prefix == "" {
		prefix = s.opts.Upload.PathPrefix
	}
	key := GenerateS3Key(prefix, storedName)
	file := &File{
		ID: newUUID(), OriginalName: dto.FileName, StoredName: storedName,
		MimeType: dto.MimeType, Bucket: s.s3.Bucket(), Key: key,
		URL: s.publicURL(key), UserID: userID,
		CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	}
	if err := s.db.Create(file).Error; err != nil {
		return nil, err
	}

	presigned, err := s.s3.GeneratePresignedUploadURL(key, dto.MimeType, s.expiresIn())
	if err != nil {
		return nil, err
	}
	presigned.FileID = file.ID
	return presigned, nil
}

// ConfirmUpload finalizes an upload after the client PUTs directly to S3.
func (s *Service) ConfirmUpload(c *gin.Context, dto ConfirmUploadDTO) (*File, error) {
	var file File
	if err := s.db.Where("id = ?", dto.FileID).First(&file).Error; err != nil {
		return nil, goerror.Keyed(http.StatusNotFound, goerror.FileNotFound, nil)
	}
	if file.Key != dto.Key {
		return nil, goerror.Keyed(http.StatusBadRequest, goerror.FileUploadNotConfirmed, nil)
	}
	exists, err := s.s3.ObjectExists(file.Key)
	if err != nil || !exists {
		return nil, goerror.Keyed(http.StatusBadRequest, goerror.FileUploadNotConfirmed, nil)
	}
	// Ownership: only the uploader (or a bypass/admin) may finalize the upload.
	// When no user is resolved (e.g. an unauthenticated mount), the route's own
	// authorization is the only gate, mirroring go-crud's best-effort ownership.
	if user := s.currentUser(c); user != nil && !s.isOwnershipBypass(user) && fmt.Sprint(user.ID) != file.UserID {
		return nil, goerror.Keyed(http.StatusNotFound, goerror.FileNotFound, nil)
	}

	if s.opts.Upload != nil && s.opts.Upload.MaxFileSize > 0 {
		size, sizeErr := s.s3.ObjectSize(file.Key)
		if sizeErr == nil {
			file.Size = size
			if size > s.opts.Upload.MaxFileSize {
				// Reject over-size uploads fail-closed: drop the orphaned object AND the
				// pending metadata row so neither lingers, then report 413.
				_ = s.s3.DeleteObject(file.Key)
				_ = s.db.Delete(&file).Error
				return nil, goerror.Keyed(http.StatusRequestEntityTooLarge, goerror.FileTooLarge, nil)
			}
		}
	} else if size, sizeErr := s.s3.ObjectSize(file.Key); sizeErr == nil {
		file.Size = size
	}

	file.URL = s.publicURL(file.Key)
	file.UpdatedAt = time.Now().UTC()
	if err := s.db.Save(&file).Error; err != nil {
		return nil, err
	}
	return &file, nil
}

func (s *Service) GetDownloadURL(c *gin.Context, fileID string) (string, error) {
	file, err := s.GetFile(c, fileID)
	if err != nil {
		return "", err
	}
	return s.s3.GeneratePresignedDownloadURL(file.Key, s.expiresIn())
}

func (s *Service) GetFile(c *gin.Context, fileID string) (*File, error) {
	var file File
	if err := s.db.Where("id = ?", fileID).First(&file).Error; err != nil {
		return nil, goerror.Keyed(http.StatusNotFound, goerror.FileNotFound, nil)
	}
	return &file, nil
}

func (s *Service) DeleteFile(c *gin.Context, fileID string) (bool, error) {
	file, err := s.GetFile(c, fileID)
	if err != nil {
		return false, err
	}
	user := s.currentUser(c)
	if user == nil {
		return false, goerror.Keyed(http.StatusUnauthorized, goerror.AuthUnauthorized, nil)
	}
	if !s.isOwnershipBypass(user) && fmt.Sprint(user.ID) != file.UserID {
		return false, goerror.Keyed(http.StatusNotFound, goerror.FileNotFound, nil)
	}
	// Fail-closed: only remove the DB row after the S3 object is actually gone. If
	// the object exists but deletion fails, keep the metadata so the file remains
	// recoverable rather than leaving an orphan reference.
	if exists, existsErr := s.s3.ObjectExists(file.Key); existsErr == nil && exists {
		if delErr := s.s3.DeleteObject(file.Key); delErr != nil {
			return false, delErr
		}
	}
	if err := s.db.Delete(file).Error; err != nil {
		return false, err
	}
	return true, nil
}

func (s *Service) FindAll(c *gin.Context, query ListQuery) (ListResult, error) {
	return s.list(c, query, "")
}

func (s *Service) FindMine(c *gin.Context, userID string, query ListQuery) (ListResult, error) {
	if userID == "" {
		return ListResult{}, goerror.Keyed(http.StatusUnauthorized, goerror.AuthUnauthorized, nil)
	}
	return s.list(c, query, userID)
}

func (s *Service) list(c *gin.Context, query ListQuery, userID string) (ListResult, error) {
	if query.Page <= 0 {
		query.Page = 1
	}
	if query.Limit <= 0 {
		query.Limit = 20
	}
	db := s.db.Model(&File{})
	if userID != "" {
		db = db.Where("user_id = ?", userID)
	}
	var total int64
	if err := db.Session(&gorm.Session{}).Count(&total).Error; err != nil {
		return ListResult{}, err
	}
	order := "created_at DESC"
	if query.OrderBy != "" {
		// Accept camelCase (the documented DTO shape, e.g. "createdAt") and normalize
		// to the snake_case DB column before validating, so clients are not forced to
		// know the column naming.
		column := camelToSnake(query.OrderBy)
		allowed := map[string]bool{"created_at": true, "original_name": true, "size": true, "mime_type": true}
		if !allowed[column] {
			return ListResult{}, goerror.Keyed(http.StatusBadRequest, goerror.FileInvalidSort, nil)
		}
		direction := strings.ToUpper(query.OrderDirection)
		if direction != "ASC" && direction != "DESC" {
			direction = "DESC"
		}
		order = column + " " + direction
	}
	var files []File
	if err := db.Order(order).Offset((query.Page - 1) * query.Limit).Limit(query.Limit).Find(&files).Error; err != nil {
		return ListResult{}, err
	}
	meta := map[string]any{"page": query.Page, "limit": query.Limit, "total": total,
		"totalPages": int((total + int64(query.Limit) - 1) / int64(query.Limit))}
	return ListResult{Data: files, Meta: meta}, nil
}

// camelToSnake converts a camelCase identifier to snake_case so API consumers can
// sort by the documented DTO field names (e.g. "createdAt") while the query hits
// the underlying snake_case columns.
func camelToSnake(s string) string {
	var b strings.Builder
	for i, r := range s {
		if unicode.IsUpper(r) {
			if i > 0 {
				b.WriteByte('_')
			}
			b.WriteRune(unicode.ToLower(r))
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func (s *Service) UpdateFile(c *gin.Context, fileID string, dto UpdateFileDTO) (*File, error) {
	file, err := s.GetFile(c, fileID)
	if err != nil {
		return nil, err
	}
	user := s.currentUser(c)
	if user == nil {
		return nil, goerror.Keyed(http.StatusUnauthorized, goerror.AuthUnauthorized, nil)
	}
	if !s.isOwnershipBypass(user) && fmt.Sprint(user.ID) != file.UserID {
		return nil, goerror.Keyed(http.StatusNotFound, goerror.FileNotFound, nil)
	}
	file.Description = dto.Description
	file.Tags = dto.Tags
	file.UpdatedAt = time.Now().UTC()
	if err := s.db.Save(file).Error; err != nil {
		return nil, err
	}
	return file, nil
}

func (s *Service) currentUser(c *gin.Context) *OwnershipUser {
	if s.opts.CurrentUserResolver != nil {
		return s.opts.CurrentUserResolver(c)
	}
	if c == nil {
		return nil
	}
	value, ok := c.Get("goauth.user")
	if !ok || value == nil {
		return nil
	}
	reflected := reflect.ValueOf(value)
	for reflected.Kind() == reflect.Ptr {
		if reflected.IsNil() {
			return nil
		}
		reflected = reflected.Elem()
	}
	if reflected.Kind() != reflect.Struct {
		return nil
	}
	user := &OwnershipUser{Raw: value}
	id := reflected.FieldByName("ID")
	if id.IsValid() && id.CanInterface() {
		user.ID = id.Interface()
	}
	perms := reflected.FieldByName("Permissions")
	if perms.IsValid() && perms.CanInterface() {
		if slice, ok := perms.Interface().([]string); ok {
			user.Permissions = slice
		}
	}
	return user
}

// isOwnershipBypass reports whether the user may act on any file regardless of
// ownership, via an explicit super-admin permission or a listed bypass permission.
func (s *Service) isOwnershipBypass(user *OwnershipUser) bool {
	if user == nil {
		return false
	}
	if s.opts.SuperAdminPermission != "" {
		for _, p := range user.Permissions {
			if p == s.opts.SuperAdminPermission {
				return true
			}
		}
	}
	for _, required := range s.opts.OwnershipBypassPermissions {
		for _, granted := range user.Permissions {
			if granted == required {
				return true
			}
		}
	}
	return false
}
