package gofile

import (
	"crypto/rand"
	"fmt"
	"path"
	"regexp"
	"strings"
	"time"

	"gorm.io/gorm"
)

// File is the metadata row for an S3 object.
type File struct {
	ID                   string         `gorm:"primaryKey;size:36" json:"id"`
	OriginalName         string         `json:"originalName"`
	StoredName           string         `json:"storedName"`
	MimeType             string         `json:"mimeType"`
	Size                 int64          `json:"size"`
	Bucket               string         `json:"bucket"`
	Key                  string         `gorm:"uniqueIndex" json:"key"`
	URL                  string         `json:"url,omitempty"`
	UserID               string         `gorm:"index;index:idx_files_user_created,priority:1;uniqueIndex:idx_files_upload_idempotency,priority:1" json:"userId"`
	Status               string         `gorm:"index;index:idx_files_status_updated,priority:1;default:pending" json:"status"`
	UploadIdempotencyKey *string        `gorm:"size:128;uniqueIndex:idx_files_upload_idempotency,priority:2" json:"-"`
	UploadRequestHash    string         `gorm:"size:64" json:"-"`
	Metadata             map[string]any `gorm:"type:jsonb;serializer:json" json:"metadata,omitempty"`
	Description          string         `json:"description,omitempty"`
	Checksum             string         `json:"checksum,omitempty"`
	ChecksumVerified     bool           `json:"checksumVerified"`
	Tags                 string         `json:"tags,omitempty"`
	CreatedAt            time.Time      `gorm:"index;index:idx_files_user_created,priority:2" json:"createdAt"`
	UpdatedAt            time.Time      `gorm:"index:idx_files_status_updated,priority:2" json:"updatedAt"`
}

func (File) TableName() string { return "files" }

// Attachment links a confirmed file to a business entity. It is generic so the
// same mechanism works for any domain model without changing the file store.
type Attachment struct {
	ID         string    `gorm:"primaryKey;size:36" json:"id"`
	EntityType string    `gorm:"index;uniqueIndex:idx_attachment" json:"entityType"`
	EntityID   string    `gorm:"uniqueIndex:idx_attachment" json:"entityId"`
	FileID     string    `gorm:"index;uniqueIndex:idx_attachment" json:"fileId"`
	Kind       string    `json:"kind,omitempty"`
	CreatedAt  time.Time `json:"createdAt"`
}

func (Attachment) TableName() string { return "attachments" }

func Migrate(db *gorm.DB) error { return db.AutoMigrate(&File{}, &Attachment{}) }

var unsafeNameRE = regexp.MustCompile(`[^a-zA-Z0-9._-]+`)

// GenerateStoredName sanitizes a filename and prefixes it with a timestamp and
// random UUID segment so concurrent uploads cannot collide.
func GenerateStoredName(original string) string {
	base := path.Base(strings.ReplaceAll(original, `\`, "/"))
	base = unsafeNameRE.ReplaceAllString(base, "_")
	base = strings.Trim(base, "._")
	if base == "" {
		base = "file"
	}
	id := newUUID()
	if len(id) > 8 {
		id = id[:8]
	}
	return fmt.Sprintf("%d-%s-%s", time.Now().UnixNano(), id, base)
}

// GenerateS3Key joins a prefix and a stored name into an S3 key. Prefix segments
// are sanitized so a caller-supplied folder (e.g. "../../other") cannot escape the
// intended directory: empty, "." and ".." segments are dropped, and unsafe chars
// are replaced.
func GenerateS3Key(prefix, storedName string) string {
	prefix = strings.ReplaceAll(prefix, `\`, "/")
	segments := strings.Split(prefix, "/")
	cleaned := make([]string, 0, len(segments))
	for _, segment := range segments {
		if segment == "" || segment == "." || segment == ".." {
			continue
		}
		sanitized := strings.Trim(unsafeNameRE.ReplaceAllString(segment, "_"), "._")
		if sanitized == "" {
			continue
		}
		cleaned = append(cleaned, sanitized)
	}
	prefix = strings.Join(cleaned, "/")
	if prefix == "" {
		prefix = "uploads"
	}
	return prefix + "/" + storedName
}

func IsImageMime(mime string) bool { return strings.HasPrefix(strings.ToLower(mime), "image/") }

var mimeExtensions = map[string]string{
	"image/jpeg": "jpg", "image/png": "png", "image/gif": "gif",
	"image/webp": "webp", "application/pdf": "pdf", "text/plain": "txt",
	"application/json": "json",
}

func GetMimeTypeExtension(mime string) string {
	if extension, ok := mimeExtensions[strings.ToLower(mime)]; ok {
		return extension
	}
	if IsImageMime(mime) {
		return strings.TrimPrefix(strings.ToLower(mime), "image/")
	}
	return "bin"
}

func newUUID() string {
	bytes := make([]byte, 16)
	if _, err := rand.Read(bytes); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	bytes[6] = (bytes[6] & 0x0f) | 0x40
	bytes[8] = (bytes[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", bytes[0:4], bytes[4:6], bytes[6:8], bytes[8:10], bytes[10:16])
}
