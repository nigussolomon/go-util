package gofile

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"reflect"
	"strings"
	"time"
	"unicode"

	"github.com/gin-gonic/gin"
	goerror "github.com/nigussolomon/go-util/libs/go-error"
	"gorm.io/gorm"
)

const (
	StatusPending    = "pending"
	StatusCompleting = "completing"
	StatusConfirmed  = "confirmed"
	StatusDeleting   = "deleting"

	maxFileListLimit = 100
)

type RequestUploadDTO struct {
	FileName string `json:"fileName" validate:"required" example:"avatar.png"`
	MimeType string `json:"mimeType" validate:"required" example:"image/png"`
	Folder   string `json:"folder,omitempty" example:"uploads"`
	Checksum string `json:"checksum,omitempty" example:"sha256-hex"`
}

type ConfirmUploadDTO struct {
	FileID string `json:"fileId" validate:"required" example:"9f1c2e3a-6b7d-4c8e-9f01-2a3b4c5d6e7f"`
	Key    string `json:"key" validate:"required" example:"uploads/avatar.png"`
}

type AttachFileDTO struct {
	EntityType string `json:"entityType" validate:"required" example:"business"`
	EntityID   string `json:"entityId" validate:"required" example:"42"`
	FileID     string `json:"fileId" validate:"required" example:"9f1c2e3a"`
	Kind       string `json:"kind,omitempty" example:"document"`
}

type AttachmentView struct {
	ID         string `json:"id"`
	EntityType string `json:"entityType"`
	EntityID   string `json:"entityId"`
	FileID     string `json:"fileId"`
	Kind       string `json:"kind,omitempty"`
	File       *File  `json:"file,omitempty"`
	CreatedAt  string `json:"createdAt"`
}

type UpdateFileDTO struct {
	Description *string `json:"description,omitempty" example:"Profile picture"`
	Tags        *string `json:"tags,omitempty" example:"avatar,profile"`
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
	var storage ObjectStore
	if opts.Store != nil {
		storage = opts.Store
	} else {
		var err error
		storage, err = NewS3Service(opts.S3)
		if err != nil {
			return nil, err
		}
	}
	// Copy caller-provided option structs so defaults never mutate caller state.
	uploadOpts := UploadOptions{PathPrefix: "uploads", PresignedURLExpiresIn: time.Hour, PendingTTL: 24 * time.Hour}
	if opts.Upload != nil {
		uploadOpts = *opts.Upload
		if uploadOpts.PathPrefix == "" {
			uploadOpts.PathPrefix = "uploads"
		}
		if uploadOpts.PresignedURLExpiresIn == 0 {
			uploadOpts.PresignedURLExpiresIn = time.Hour
		}
		if uploadOpts.PendingTTL <= 0 {
			uploadOpts.PendingTTL = 24 * time.Hour
		}
	}
	opts.Upload = &uploadOpts

	ctrlOpts := ControllerOptions{Enable: true, Path: "files"}
	if opts.Controller != nil {
		ctrlOpts = *opts.Controller
		if ctrlOpts.Path == "" {
			ctrlOpts.Path = "files"
		}
	}
	opts.Controller = &ctrlOpts

	return &Service{db: opts.DB, opts: opts, s3: storage}, nil
}

func (s *Service) S3() ObjectStore { return s.s3 }

func (s *Service) logger() *slog.Logger {
	if s.opts.Logger != nil {
		return s.opts.Logger
	}
	return slog.Default()
}

func requestContext(c *gin.Context) context.Context {
	if c != nil && c.Request != nil {
		return c.Request.Context()
	}
	return context.Background()
}

func (s *Service) dbWithContext(c *gin.Context) *gorm.DB {
	return s.db.WithContext(requestContext(c))
}

func (s *Service) expiresIn() time.Duration { return s.opts.Upload.PresignedURLExpiresIn }

func (s *Service) publicURL(key string) string {
	base := s.s3.PublicURL()
	if base == "" {
		return ""
	}
	return trimSlash(base) + "/" + key
}

func normalizeMime(raw string) string {
	mediaType, _, err := mime.ParseMediaType(raw)
	if err != nil {
		return strings.ToLower(strings.TrimSpace(raw))
	}
	return strings.ToLower(strings.TrimSpace(mediaType))
}

func (s *Service) mimeAllowed(raw string) bool {
	allowed := s.opts.Upload.AllowedMimeTypes
	if len(allowed) == 0 {
		return true
	}
	normalized := normalizeMime(raw)
	for _, candidate := range allowed {
		cand := strings.ToLower(strings.TrimSpace(candidate))
		if cand == normalized {
			return true
		}
		if strings.HasSuffix(cand, "/*") && strings.HasPrefix(normalized, strings.TrimSuffix(cand, "*")) {
			return true
		}
	}
	return false
}

// RequestUpload validates metadata, presigns a PUT, and creates a pending File row.
func (s *Service) RequestUpload(c *gin.Context, dto RequestUploadDTO, userID string) (*PresignedUploadResult, error) {
	if strings.TrimSpace(dto.FileName) == "" || strings.TrimSpace(dto.MimeType) == "" {
		return nil, goerror.Keyed(http.StatusBadRequest, goerror.ValidationFailed, nil)
	}
	if !s.mimeAllowed(dto.MimeType) {
		return nil, goerror.Keyed(http.StatusBadRequest, goerror.FileInvalidMime, nil)
	}
	checksum := ""
	if strings.TrimSpace(dto.Checksum) != "" {
		checksum = normalizeChecksum(dto.Checksum)
		if checksum == "" {
			return nil, goerror.Keyed(http.StatusBadRequest, goerror.ValidationFailed, nil)
		}
	}
	mimeType := normalizeMime(dto.MimeType)
	idempotencyKey := ""
	if c != nil && c.Request != nil {
		idempotencyKey = strings.TrimSpace(c.GetHeader("Idempotency-Key"))
	}
	if len(idempotencyKey) > 128 || strings.IndexFunc(idempotencyKey, func(r rune) bool {
		return r < 0x21 || r > 0x7e
	}) >= 0 {
		return nil, goerror.Keyed(http.StatusBadRequest, goerror.IdempotencyInvalidKey, nil)
	}
	requestHash := uploadRequestHash(dto, userID)
	if idempotencyKey != "" {
		var existing File
		err := s.dbWithContext(c).Where("user_id = ? AND upload_idempotency_key = ?", userID, idempotencyKey).First(&existing).Error
		if err == nil {
			if existing.UploadRequestHash != requestHash {
				return nil, goerror.Keyed(http.StatusConflict, goerror.IdempotencyConflict, nil)
			}
			// Never re-sign a presigned PUT URL for an already-confirmed object,
			// otherwise the caller can overwrite it and bypass size/quota/checksum checks.
			if existing.Status != StatusPending {
				return nil, goerror.Keyed(http.StatusConflict, goerror.IdempotencyConflict, nil)
			}
			presigned, signErr := s.s3.GeneratePresignedUploadURL(requestContext(c), existing.Key, existing.MimeType, s.expiresIn())
			if signErr != nil {
				return nil, signErr
			}
			presigned.FileID = existing.ID
			presigned.Key = existing.Key
			return presigned, nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, err
		}
	}

	// Quotas apply to new sessions only; an idempotent replay above returns the
	// existing session without consuming additional budget.
	if pendingLimit := s.opts.Upload.MaxPendingPerUser; pendingLimit > 0 {
		var pending int64
		if err := s.dbWithContext(c).Model(&File{}).
			Where("user_id = ? AND status IN ?", userID, []string{StatusPending, StatusCompleting}).
			Count(&pending).Error; err != nil {
			return nil, err
		}
		if pending >= int64(pendingLimit) {
			return nil, goerror.Keyed(http.StatusRequestEntityTooLarge, goerror.FileTooLarge, nil)
		}
	}
	if quota := s.opts.Upload.MaxUserBytes; quota > 0 {
		var total int64
		if err := s.dbWithContext(c).Model(&File{}).
			Where("user_id = ? AND status = ?", userID, StatusConfirmed).
			Select("COALESCE(SUM(size), 0)").Scan(&total).Error; err != nil {
			return nil, err
		}
		if total >= quota {
			return nil, goerror.Keyed(http.StatusRequestEntityTooLarge, goerror.FileTooLarge, nil)
		}
	}

	storedName := GenerateStoredName(dto.FileName)
	// Always nest caller-supplied Folder under PathPrefix so callers cannot
	// escape into arbitrary top-level bucket prefixes.
	prefix := s.opts.Upload.PathPrefix
	if strings.TrimSpace(dto.Folder) != "" {
		prefix = prefix + "/" + dto.Folder
	}
	key := GenerateS3Key(prefix, storedName)

	ctx := requestContext(c)
	presigned, err := s.s3.GeneratePresignedUploadURL(ctx, key, mimeType, s.expiresIn())
	if err != nil {
		return nil, err
	}

	file := &File{
		ID: newUUID(), OriginalName: dto.FileName, StoredName: storedName,
		MimeType: mimeType, Bucket: s.s3.Bucket(), Key: key,
		URL: s.publicURL(key), UserID: userID, Status: StatusPending,
		Checksum:             checksum,
		UploadIdempotencyKey: stringPointer(idempotencyKey),
		UploadRequestHash:    requestHash,
		CreatedAt:            time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	}
	if err := s.dbWithContext(c).Create(file).Error; err != nil {
		if idempotencyKey != "" {
			var existing File
			if lookupErr := s.dbWithContext(c).Where("user_id = ? AND upload_idempotency_key = ?", userID, idempotencyKey).First(&existing).Error; lookupErr == nil {
				if existing.UploadRequestHash != requestHash {
					return nil, goerror.Keyed(http.StatusConflict, goerror.IdempotencyConflict, nil)
				}
				replayed, signErr := s.s3.GeneratePresignedUploadURL(ctx, existing.Key, existing.MimeType, s.expiresIn())
				if signErr != nil {
					return nil, signErr
				}
				replayed.FileID = existing.ID
				replayed.Key = existing.Key
				return replayed, nil
			}
		}
		return nil, err
	}
	presigned.FileID = file.ID
	return presigned, nil
}

// ConfirmUpload finalizes an upload after the client PUTs directly to S3.
func (s *Service) ConfirmUpload(c *gin.Context, dto ConfirmUploadDTO) (*File, error) {
	if strings.TrimSpace(dto.FileID) == "" || strings.TrimSpace(dto.Key) == "" {
		return nil, goerror.Keyed(http.StatusBadRequest, goerror.ValidationFailed, nil)
	}
	user := s.currentUser(c)
	if user == nil {
		return nil, goerror.Keyed(http.StatusUnauthorized, goerror.AuthUnauthorized, nil)
	}

	ctx := requestContext(c)
	db := s.dbWithContext(c)

	var file File
	if err := db.Where("id = ?", dto.FileID).First(&file).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, goerror.Keyed(http.StatusNotFound, goerror.FileNotFound, nil)
		}
		return nil, err
	}
	if !s.isOwnershipBypass(user) && fmt.Sprint(user.ID) != file.UserID {
		return nil, goerror.Keyed(http.StatusNotFound, goerror.FileNotFound, nil)
	}
	if file.Key != dto.Key {
		return nil, goerror.Keyed(http.StatusBadRequest, goerror.FileUploadNotConfirmed, nil)
	}
	if file.Status == StatusConfirmed {
		return &file, nil
	}
	if file.Status == StatusCompleting && file.UpdatedAt.After(time.Now().UTC().Add(-5*time.Minute)) {
		return nil, goerror.Keyed(http.StatusTooEarly, goerror.IdempotencyInProgress, nil)
	}
	claim := db.Model(&File{}).
		Where("id = ? AND key = ? AND user_id = ? AND (status = ? OR (status = ? AND updated_at < ?))",
			file.ID, file.Key, file.UserID, StatusPending, StatusCompleting, time.Now().UTC().Add(-5*time.Minute)).
		Updates(map[string]any{"status": StatusCompleting, "updated_at": time.Now().UTC()})
	if claim.Error != nil {
		return nil, claim.Error
	}
	if claim.RowsAffected != 1 {
		var current File
		err := db.First(&current, "id = ?", file.ID).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, goerror.Keyed(http.StatusNotFound, goerror.FileNotFound, nil)
		}
		if err == nil && current.Status == StatusConfirmed {
			return &current, nil
		}
		return nil, goerror.Keyed(http.StatusTooEarly, goerror.IdempotencyInProgress, nil)
	}
	retryPending := func() {
		_ = db.Model(&File{}).Where("id = ? AND status = ?", file.ID, StatusCompleting).
			Updates(map[string]any{"status": StatusPending, "updated_at": time.Now().UTC()}).Error
	}

	exists, size, err := s.s3.ObjectInfo(ctx, file.Key)
	if err != nil {
		retryPending()
		return nil, err
	}
	if !exists {
		retryPending()
		return nil, goerror.Keyed(http.StatusBadRequest, goerror.FileUploadNotConfirmed, nil)
	}
	// Enforce the size limit before reading the object body so a caller cannot
	// force a large read during confirmation by uploading an oversized object.
	if s.opts.Upload != nil && s.opts.Upload.MaxFileSize > 0 && size > s.opts.Upload.MaxFileSize {
		// Reject over-size uploads fail-closed: drop the orphaned object AND the
		// pending metadata row so neither lingers, then report 413.
		if delErr := s.s3.DeleteObject(ctx, file.Key); delErr != nil {
			s.logger().ErrorContext(ctx, "gofile: failed to delete oversized s3 object", "key", file.Key, "error", delErr)
		}
		if dbErr := db.Delete(&file).Error; dbErr != nil {
			s.logger().ErrorContext(ctx, "gofile: failed to delete oversized file row", "id", file.ID, "error", dbErr)
		}
		return nil, goerror.Keyed(http.StatusRequestEntityTooLarge, goerror.FileTooLarge, nil)
	}
	if file.Checksum != "" {
		object, err := s.s3.GetObject(ctx, file.Key)
		if err != nil {
			retryPending()
			return nil, err
		}
		actual, hashErr := objectChecksumHex(object)
		closeErr := object.Close()
		if hashErr != nil {
			retryPending()
			return nil, hashErr
		}
		if closeErr != nil {
			retryPending()
			return nil, closeErr
		}
		if file.Checksum != actual {
			_ = s.s3.DeleteObject(ctx, file.Key)
			_ = db.Delete(&file).Error
			return nil, goerror.Keyed(http.StatusBadRequest, goerror.FileChecksumMismatch, nil)
		}
		file.ChecksumVerified = true
	}

	file.Size = size
	// Recheck byte quota once the real object size is known. Reject fail-closed
	// by dropping the orphaned object and its session, as for oversized objects.
	if quota := s.opts.Upload.MaxUserBytes; quota > 0 {
		var total int64
		if err := db.Model(&File{}).
			Where("user_id = ? AND status = ? AND id <> ?", file.UserID, StatusConfirmed, file.ID).
			Select("COALESCE(SUM(size), 0)").Scan(&total).Error; err != nil {
			retryPending()
			return nil, err
		}
		if total+size > quota {
			if delErr := s.s3.DeleteObject(ctx, file.Key); delErr != nil {
				s.logger().ErrorContext(ctx, "gofile: failed to delete over-quota s3 object", "error", delErr)
			}
			if dbErr := db.Delete(&file).Error; dbErr != nil {
				s.logger().ErrorContext(ctx, "gofile: failed to delete over-quota file row", "error", dbErr)
			}
			return nil, goerror.Keyed(http.StatusRequestEntityTooLarge, goerror.FileTooLarge, nil)
		}
	}

	now := time.Now().UTC()
	publicURL := s.publicURL(file.Key)
	confirmUpdate := db.Model(&File{}).
		Where("id = ? AND status = ?", file.ID, StatusCompleting).
		Updates(map[string]any{
			"size":              size,
			"status":            StatusConfirmed,
			"url":               publicURL,
			"checksum_verified": file.ChecksumVerified,
			"updated_at":        now,
		})
	if confirmUpdate.Error != nil {
		retryPending()
		return nil, confirmUpdate.Error
	}
	if confirmUpdate.RowsAffected != 1 {
		var current File
		err := db.First(&current, "id = ?", file.ID).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, goerror.Keyed(http.StatusNotFound, goerror.FileNotFound, nil)
		}
		if err == nil && current.Status == StatusConfirmed {
			return &current, nil
		}
		return nil, goerror.Keyed(http.StatusTooEarly, goerror.IdempotencyInProgress, nil)
	}
	file.Status = StatusConfirmed
	file.URL = publicURL
	file.UpdatedAt = now
	return &file, nil
}

func stringPointer(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}

func uploadRequestHash(dto RequestUploadDTO, userID string) string {
	canonical := struct {
		UserID   string `json:"userId"`
		FileName string `json:"fileName"`
		MimeType string `json:"mimeType"`
		Folder   string `json:"folder"`
		Checksum string `json:"checksum"`
	}{
		UserID:   userID,
		FileName: strings.TrimSpace(dto.FileName),
		MimeType: normalizeMime(dto.MimeType),
		Folder:   strings.TrimSpace(dto.Folder),
		Checksum: normalizeChecksum(dto.Checksum),
	}
	body, _ := json.Marshal(canonical)
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}

func (s *Service) GetDownloadURL(c *gin.Context, fileID string) (string, error) {
	file, err := s.GetFile(c, fileID)
	if err != nil {
		return "", err
	}
	return s.s3.GeneratePresignedDownloadURL(requestContext(c), file.Key, s.expiresIn())
}

func (s *Service) GetFile(c *gin.Context, fileID string) (*File, error) {
	var file File
	if err := s.dbWithContext(c).Where("id = ? AND status = ?", fileID, StatusConfirmed).First(&file).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, goerror.Keyed(http.StatusNotFound, goerror.FileNotFound, nil)
		}
		return nil, err
	}
	if s.opts.EnforceReadOwnership {
		user := s.currentUser(c)
		if user == nil {
			return nil, goerror.Keyed(http.StatusUnauthorized, goerror.AuthUnauthorized, nil)
		}
		if !s.isOwnershipBypass(user) && fmt.Sprint(user.ID) != file.UserID {
			return nil, goerror.Keyed(http.StatusNotFound, goerror.FileNotFound, nil)
		}
	}
	return &file, nil
}

func (s *Service) DeleteFile(c *gin.Context, fileID string) (bool, error) {
	user := s.currentUser(c)
	if user == nil {
		return false, goerror.Keyed(http.StatusUnauthorized, goerror.AuthUnauthorized, nil)
	}
	db := s.dbWithContext(c)
	var file File
	if err := db.Where("id = ?", fileID).First(&file).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return false, goerror.Keyed(http.StatusNotFound, goerror.FileNotFound, nil)
		}
		return false, err
	}
	if !s.isOwnershipBypass(user) && fmt.Sprint(user.ID) != file.UserID {
		return false, goerror.Keyed(http.StatusNotFound, goerror.FileNotFound, nil)
	}
	// Fail-closed: delete the S3 object directly (S3 DeleteObject is idempotent)
	// before removing the DB row so transient S3 failures never orphan objects.
	if delErr := s.s3.DeleteObject(requestContext(c), file.Key); delErr != nil {
		return false, delErr
	}
	if err := db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("file_id = ?", file.ID).Delete(&Attachment{}).Error; err != nil {
			return err
		}
		return tx.Delete(&file).Error
	}); err != nil {
		return false, err
	}
	return true, nil
}

func (s *Service) FindAll(c *gin.Context, query ListQuery) (ListResult, error) {
	if !s.opts.EnforceReadOwnership {
		return s.list(c, query, "")
	}
	// Read ownership is opt-in for library users. When enabled, list like GetFile:
	// fail closed without a caller, let bypass users see everything, and scope
	// everyone else to their own files.
	user := s.currentUser(c)
	if user == nil {
		return ListResult{}, goerror.Keyed(http.StatusUnauthorized, goerror.AuthUnauthorized, nil)
	}
	if s.isOwnershipBypass(user) {
		return s.list(c, query, "")
	}
	return s.list(c, query, fmt.Sprint(user.ID))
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
	if query.Limit > maxFileListLimit {
		query.Limit = maxFileListLimit
	}
	db := s.dbWithContext(c).Model(&File{}).Where("status = ?", StatusConfirmed)
	if userID != "" {
		db = db.Where("user_id = ?", userID)
	}
	var total int64
	if err := db.Session(&gorm.Session{}).Count(&total).Error; err != nil {
		return ListResult{}, err
	}
	order := "created_at DESC"
	if query.OrderBy != "" {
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
	user := s.currentUser(c)
	if user == nil {
		return nil, goerror.Keyed(http.StatusUnauthorized, goerror.AuthUnauthorized, nil)
	}
	file, err := s.GetFile(c, fileID)
	if err != nil {
		return nil, err
	}
	if !s.isOwnershipBypass(user) && fmt.Sprint(user.ID) != file.UserID {
		return nil, goerror.Keyed(http.StatusNotFound, goerror.FileNotFound, nil)
	}
	if dto.Description != nil {
		file.Description = *dto.Description
	}
	if dto.Tags != nil {
		file.Tags = *dto.Tags
	}
	file.UpdatedAt = time.Now().UTC()
	if err := s.dbWithContext(c).Save(file).Error; err != nil {
		return nil, err
	}
	return file, nil
}

func (s *Service) currentUser(c *gin.Context) *OwnershipUser {
	if s.opts.CurrentUserResolver != nil {
		u := s.opts.CurrentUserResolver(c)
		if u == nil || u.ID == nil || fmt.Sprint(u.ID) == "" {
			return nil
		}
		return u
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
	id := reflected.FieldByName("ID")
	if !id.IsValid() || !id.CanInterface() || id.Interface() == nil {
		return nil
	}
	if fmt.Sprint(id.Interface()) == "" {
		return nil
	}
	user := &OwnershipUser{ID: id.Interface(), Raw: value}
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
	for _, bypass := range s.opts.OwnershipBypassPermissions {
		for _, p := range user.Permissions {
			if p == bypass {
				return true
			}
		}
	}
	return false
}

// normalizeChecksum accepts only a 64-character SHA-256 hex digest.
func normalizeChecksum(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	if len(value) != 64 {
		return ""
	}
	for _, r := range value {
		if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f')) {
			return ""
		}
	}
	return value
}

// objectChecksumHex streams r through SHA-256 so large objects are never fully
// buffered in memory.
func objectChecksumHex(r io.Reader) (string, error) {
	hash := sha256.New()
	if _, err := io.Copy(hash, r); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

// VerifyFile re-hashes the stored object and compares it with the recorded
// checksum. Files without a checksum cannot be verified.
func (s *Service) VerifyFile(c *gin.Context, fileID string) (bool, string, error) {
	file, err := s.GetFile(c, fileID)
	if err != nil {
		return false, "", err
	}
	if file.Checksum == "" {
		return false, "", goerror.Keyed(http.StatusBadRequest, goerror.ValidationFailed, nil)
	}
	object, err := s.s3.GetObject(requestContext(c), file.Key)
	if err != nil {
		return false, "", err
	}
	actual, hashErr := objectChecksumHex(object)
	closeErr := object.Close()
	if hashErr != nil {
		return false, "", hashErr
	}
	if closeErr != nil {
		return false, "", closeErr
	}
	return actual == file.Checksum, file.Checksum, nil
}

// Attach links a confirmed file to an entity. Only the file owner (or an
// ownership bypass) may attach it.
func (s *Service) Attach(c *gin.Context, dto AttachFileDTO) (*AttachmentView, error) {
	user := s.currentUser(c)
	if user == nil {
		return nil, goerror.Keyed(http.StatusUnauthorized, goerror.AuthUnauthorized, nil)
	}
	dto.EntityType = strings.TrimSpace(dto.EntityType)
	dto.EntityID = strings.TrimSpace(dto.EntityID)
	dto.FileID = strings.TrimSpace(dto.FileID)
	if dto.EntityType == "" || dto.EntityID == "" || dto.FileID == "" {
		return nil, goerror.Keyed(http.StatusBadRequest, goerror.ValidationFailed, nil)
	}
	var file File
	if err := s.dbWithContext(c).Where("id = ? AND status = ?", dto.FileID, StatusConfirmed).First(&file).Error; err != nil {
		return nil, goerror.Keyed(http.StatusNotFound, goerror.FileNotFound, nil)
	}
	if !s.isOwnershipBypass(user) && fmt.Sprint(user.ID) != file.UserID {
		return nil, goerror.Keyed(http.StatusNotFound, goerror.FileNotFound, nil)
	}
	attachment := Attachment{
		ID: newUUID(), EntityType: dto.EntityType, EntityID: dto.EntityID,
		FileID: dto.FileID, Kind: strings.TrimSpace(dto.Kind), CreatedAt: time.Now().UTC(),
	}
	if err := s.dbWithContext(c).Create(&attachment).Error; err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return nil, goerror.Keyed(http.StatusConflict, goerror.ValidationFailed, nil)
		}
		return nil, err
	}
	return &AttachmentView{
		ID: attachment.ID, EntityType: attachment.EntityType, EntityID: attachment.EntityID,
		FileID: attachment.FileID, Kind: attachment.Kind,
		CreatedAt: attachment.CreatedAt.Format(time.RFC3339),
	}, nil
}

// ListAttachments returns attachments for an entity with their file metadata.
func (s *Service) ListAttachments(c *gin.Context, entityType, entityID string) ([]AttachmentView, error) {
	var user *OwnershipUser
	bypass := false
	if s.opts.EnforceReadOwnership {
		user = s.currentUser(c)
		if user == nil {
			return nil, goerror.Keyed(http.StatusUnauthorized, goerror.AuthUnauthorized, nil)
		}
		bypass = s.isOwnershipBypass(user)
	}
	db := s.dbWithContext(c)
	var rows []Attachment
	attQuery := db.Model(&Attachment{}).Select("attachments.*").
		Where("attachments.entity_type = ? AND attachments.entity_id = ?", entityType, entityID)
	if s.opts.EnforceReadOwnership && !bypass {
		attQuery = attQuery.Joins("JOIN files ON files.id = attachments.file_id AND files.user_id = ?", fmt.Sprint(user.ID))
	}
	if err := attQuery.Order("attachments.created_at ASC").Limit(maxFileListLimit).Find(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return []AttachmentView{}, nil
	}
	seen := make(map[string]struct{}, len(rows))
	fileIDs := make([]string, 0, len(rows))
	for _, row := range rows {
		if _, ok := seen[row.FileID]; !ok {
			seen[row.FileID] = struct{}{}
			fileIDs = append(fileIDs, row.FileID)
		}
	}
	var files []File
	fileQuery := db.Where("id IN ?", fileIDs)
	if s.opts.EnforceReadOwnership && !bypass {
		fileQuery = fileQuery.Where("user_id = ?", fmt.Sprint(user.ID))
	}
	if err := fileQuery.Find(&files).Error; err != nil {
		return nil, err
	}
	filesByID := make(map[string]*File, len(files))
	for i := range files {
		filesByID[files[i].ID] = &files[i]
	}
	result := make([]AttachmentView, 0, len(rows))
	for _, row := range rows {
		file := filesByID[row.FileID]
		if s.opts.EnforceReadOwnership && !bypass && file == nil {
			continue
		}
		result = append(result, AttachmentView{
			ID: row.ID, EntityType: row.EntityType, EntityID: row.EntityID,
			FileID: row.FileID, Kind: row.Kind, File: file,
			CreatedAt: row.CreatedAt.Format(time.RFC3339),
		})
	}
	return result, nil
}

// Detach removes an attachment after checking file ownership.
func (s *Service) Detach(c *gin.Context, attachmentID string) error {
	user := s.currentUser(c)
	if user == nil {
		return goerror.Keyed(http.StatusUnauthorized, goerror.AuthUnauthorized, nil)
	}
	var attachment Attachment
	if err := s.dbWithContext(c).Where("id = ?", attachmentID).First(&attachment).Error; err != nil {
		return goerror.Keyed(http.StatusNotFound, goerror.FileNotFound, nil)
	}
	var file File
	if err := s.dbWithContext(c).Where("id = ?", attachment.FileID).First(&file).Error; err != nil {
		return err
	}
	if !s.isOwnershipBypass(user) && fmt.Sprint(user.ID) != file.UserID {
		return goerror.Keyed(http.StatusNotFound, goerror.FileNotFound, nil)
	}
	return s.dbWithContext(c).Delete(&attachment).Error
}

// DetachAll removes every attachment for an entity (used when it is deleted).
func (s *Service) DetachAll(c *gin.Context, entityType, entityID string) error {
	return s.dbWithContext(c).Where("entity_type = ? AND entity_id = ?", entityType, entityID).
		Delete(&Attachment{}).Error
}
