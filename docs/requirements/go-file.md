# go-file — Requirements

## Purpose

S3-compatible file management for Gin. Registering one `Options` struct gives you
presigned-URL uploads/downloads (no client SDK required), a metadata entity, list /
mine / get / delete endpoints, MIME validation, and safe filename/key handling.
Works with AWS S3, MinIO, and any S3-compatible endpoint.

Direct port of `@nest-util/nest-file`.

## Dependencies

- `github.com/gin-gonic/gin`
- `gorm.io/gorm`
- `github.com/aws/aws-sdk-go-v2` (service/s3 + feature/s3/manager + signer)
- `github.com/nigussolomon/go-util/libs/go-error` (**required**)
- `github.com/nigussolomon/go-util/libs/go-auth` (optional — for ownership/current-user and RBAC)

## Configuration surface

```go
type Options struct {
    DB *gorm.DB // required: file metadata table
    S3 S3Options
    Upload *UploadOptions
    Controller *ControllerOptions
    CurrentUserResolver func(*gin.Context) *OwnershipUser // default: go-auth by reflection
    Authorizer Authorizer // optional go-auth permission bridge
}

type S3Options struct {
    Endpoint        string // custom endpoint (MinIO, DigitalOcean, …); empty = AWS
    Region          string // required
    Bucket          string // required
    AccessKeyID     string // required
    SecretAccessKey string // required
    ForcePathStyle  bool   // true for MinIO
    PublicURL       string // public URL prefix for stored files
}

type UploadOptions struct {
    MaxFileSize          int64     // max size in bytes (0 = unlimited)
    AllowedMimeTypes     []string  // supports "image/*" wildcards
    PathPrefix           string    // default "uploads"
    PresignedURLExpiresIn time.Duration // default 1h
    PendingTTL            time.Duration // abandoned session TTL, default 24h
    MaxPendingPerUser     int           // 0 = unlimited
    MaxUserBytes          int64         // confirmed bytes per user, 0 = unlimited
}

type ControllerOptions struct {
    Enable      bool                       // default true
    Path        string                     // default "files"
    Permissions FilePermissions            // optional RBAC per endpoint
}

type FilePermissions struct {
    Upload, Download, List, Remove string
}
```

## Public API

```go
package gofile

func New(opts Options) *Service

type Service struct { /* ... */ }

func (s *Service) RequestUpload(c *gin.Context, dto RequestUploadDTO, userID any) (PresignedUploadResult, error)
func (s *Service) ConfirmUpload(c *gin.Context, dto ConfirmUploadDTO) (*File, error)
func (s *Service) GetDownloadURL(c *gin.Context, fileID any) (string, error)
func (s *Service) GetFile(c *gin.Context, fileID any) (*File, error)
func (s *Service) DeleteFile(c *gin.Context, fileID any) (bool, error)
func (s *Service) FindAll(c *gin.Context, q ListQuery) (ListResult, error)
func (s *Service) FindMine(c *gin.Context, userID any, q ListQuery) (ListResult, error)

// RegisterRoutes wires endpoints onto a gin.RouterGroup.
func RegisterRoutes(rg *gin.RouterGroup, s *Service)

// S3 low-level service (also exposed for direct use):
type S3Service struct { /* ... */ }
func (s *S3Service) GeneratePresignedUploadURL(key, contentType string) (PresignedUploadResult, error)
func (s *S3Service) GeneratePresignedDownloadURL(key string) (string, error)
func (s *S3Service) UploadBuffer(key string, buf []byte, contentType string) (KeyURL, error)
func (s *S3Service) DeleteObject(key string) error
func (s *S3Service) ObjectExists(key string) (bool, error)
func (s *S3Service) Bucket() string

// Helpers:
func GenerateStoredName(original string) string   // sanitize + timestamp
func GenerateS3Key(prefix, storedName string) string
func IsImageMime(mime string) bool
func GetMimeTypeExtension(mime string) string     // "image/jpeg" -> "jpg", fallback "bin"

type PresignedUploadResult struct { UploadURL, Key string; FileID string; Headers map[string]string }

// ObjectStore is the storage contract S3Service implements; tests can substitute a fake.
type ObjectStore interface { /* presign, upload, delete, exists, bucket, publicURL */ }
type RequestUploadDTO struct { FileName, MimeType, Folder string }
type ConfirmUploadDTO struct { FileID any; Key string }
type UpdateFileDTO struct { Description string; Tags string } // comma-separated
```

## Endpoints

| Method | Path | Description |
|---|---|---|
| POST | `/files/upload-url` | Request a presigned upload URL `{fileName, mimeType, folder?}` |
| POST | `/files/confirm` | Confirm upload `{fileId, key}` and process |
| GET | `/files/:id/download` | Presigned download URL |
| GET | `/files` | List files (paginated) |
| GET | `/files/mine` | Current user's files (paginated) |
| GET | `/files/:id` | File metadata |
| DELETE | `/files/:id` | Delete from S3 + metadata |

## Behavior & semantics

- **Upload flow:** (1) `POST /upload-url` returns `{ uploadUrl, key, fileId }`;
  (2) client `PUT`s bytes directly to `uploadUrl`; (3) `POST /confirm` finalizes.
- `RequestUploadDTO.Folder` overrides `Upload.PathPrefix` for the key (e.g.
  `avatars/1712345678901-photo.jpg`).
- **Validation:** `MaxFileSize` and `AllowedMimeTypes` are checked at
  request/confirm time; `image/*` wildcards are matched.
- **Safe naming:** `GenerateStoredName` sanitizes the original name and appends a
  timestamp, preventing path traversal and collisions.
- **Ownership:** `FindMine` returns files where `user_id` matches; `DeleteFile` and
  `UpdateFile` enforce ownership (owner or a user holding `OwnershipBypassPermissions`
  / `SuperAdminPermission`) and require an authenticated caller. `GetFile` /
  `GetDownloadURL` are intentionally shared reads (scoped via route permissions), while
  `FindMine` remains the user-scoped list.
- **Metadata:** `File` row stores original/stored name, mime, size, bucket, key,
  url, user id, metadata (jsonb), timestamps. `UpdateFileDTO` updates
  `description`/`tags`.

## Data model

`files` table (library-owned, auto-migrated):

| Column | Type |
|---|---|
| `id` | uuid PK |
| `original_name` | string |
| `stored_name` | string |
| `mime_type` | string |
| `size` | bigint |
| `bucket` | string |
| `key` | string (unique) |
| `url` | string (nullable) |
| `user_id` | string |
| `metadata` | jsonb (nullable) |
| `description` | string (nullable) |
| `tags` | string (nullable) |
| `created_at` / `updated_at` | timestamptz |

## Error keys

`FILE_NOT_FOUND` (404), `FILE_INVALID_MIME` (400), `FILE_TOO_LARGE` (400/413),
`FILE_UPLOAD_NOT_CONFIRMED` (400), `FILE_OWNERSHIP_FORBIDDEN` (403),
`DB_DUPLICATE_ENTRY` (422), plus `go-error` defaults.

## Testing

- Service tests (request/confirm/get/delete/findAll/findMine) with a mocked
  `S3Service` and SQLite `files` table.
- Helper tests for `GenerateStoredName` (traversal, collisions), `IsImageMime`,
  `GetMimeTypeExtension`.
- Shipped helpers: `MockS3Service`, `MockRepository`, generated `FileServiceTests`.

## Acceptance criteria

- A Gin app pointed at MinIO can upload, list, download, and delete files via
  presigned URLs with no SDK on the client.
- Filenames/keys are sanitized (no traversal), MIME/size are enforced, ownership
  is scoped via `/mine` and delete.

## Out of scope

- Image transformation/resizing (an `image-pipeline` hook point may be added later).
- Multipart server-side uploads (buffer upload exists but the primary path is presigned).
- CDN/cache policy management.
