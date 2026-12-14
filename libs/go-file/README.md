# go-file

S3-compatible presigned file upload & metadata management for Gin + GORM.

## Security & Robustness Highlights
- Presigned PUT upload + fail-closed `ConfirmUpload` (requires authenticated owner/bypass, single `HeadObject` via `ObjectInfo`, fail-closed `MaxFileSize` enforcement, `status` tracking so unconfirmed uploads never leak into listings).
- Fail-closed `DeleteFile` deletes from S3 before removing the DB row and propagates S3 errors.
- Supports AWS default credential chain (EC2/ECS IAM roles, EKS IRSA) when static keys are omitted, plus custom `S3Options.HTTPClient` and `Options.Store` injection.
- True `PATCH` semantics (`*string` fields in `UpdateFileDTO`), optional `EnforceReadOwnership`, `PathPrefix`-nested folder sanitization, and `Content-Disposition: attachment` on presigned downloads.
- `RequestUpload` accepts a scoped `Idempotency-Key` and persists the metadata
  fingerprint on the pending file session; retries return the same file session,
  while changed metadata conflicts. `ConfirmUpload` uses a compare-and-set
  completion claim and safely returns the confirmed row on replay.
