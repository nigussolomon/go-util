package gopipe

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// sink lands mapped rows into the throwaway data plane with idempotent upserts and
// optional field-level AES-GCM encryption at rest. All writes use bound parameters
// (GORM), so remote data can never be interpolated into SQL; only validated,
// config-supplied identifiers reach DDL.
type sink struct {
	db      *gorm.DB // root data plane (shared identity map / quarantine)
	ns      *namespace
	pipeID  string
	def     PipeDefinition
	secrets Secrets
	encKey  []byte
	encCols map[string]bool
}

func newSink(db *gorm.DB, def PipeDefinition, secrets Secrets, pipeID string, ns *namespace) *sink {
	cols := map[string]bool{}
	for _, c := range def.Policy.Encryption.Fields {
		cols[c] = true
	}
	if ns == nil {
		ns = rootNamespace(db)
	}
	return &sink{db: db, ns: ns, pipeID: pipeID, def: def, secrets: secrets, encCols: cols}
}

// EnsureTable creates the landing table (idempotent) and the quarantine table.
func (s *sink) EnsureTable(ctx context.Context) error {
	if err := s.ns.db.WithContext(ctx).Exec(landingTableDDLIn(s.def, s.ns)).Error; err != nil {
		return keyed(500, PipeSinkConflict, map[string]any{"reason": "operation failed"})
	}
	if err := newQuarantine(s.db).ensure(ctx); err != nil {
		return keyed(500, PipeSinkConflict, map[string]any{"reason": "operation failed"})
	}
	if err := s.db.WithContext(ctx).AutoMigrate(&identityMapRow{}); err != nil {
		return keyed(500, PipeSinkConflict, map[string]any{"reason": "operation failed"})
	}
	return nil
}

// Upsert writes one mapped row, keyed by the identity column. Re-running is
// idempotent: a row with the same identity is updated, not duplicated.
func (s *sink) Upsert(ctx context.Context, row map[string]any, idVal any) error {
	out := make(map[string]any, len(row))
	for k, v := range row {
		if !isValidIdentifier(k) {
			return keyed(400, PipeConfigInvalid, map[string]any{"reason": "invalid column", "column": k})
		}
		if s.encCols[k] {
			key, err := s.encryptionKey(ctx)
			if err != nil {
				return err
			}
			b, err := encryptValue(key, v)
			if err != nil {
				return keyed(500, PipeSinkConflict, map[string]any{"reason": "operation failed"})
			}
			out[k] = b
			continue
		}
		out[k] = v
	}
	cols := make([]string, 0, len(row))
	for c := range row {
		cols = append(cols, c)
	}
	_, idCols := identityColumns(s.def)
	conflictCols := make([]clause.Column, 0, len(idCols))
	for _, name := range idCols {
		conflictCols = append(conflictCols, clause.Column{Name: name})
	}
	err := s.ns.db.WithContext(ctx).
		Table(s.ns.gormTable(s.def.Mapping.Target.Table)).
		Clauses(clause.OnConflict{
			Columns:   conflictCols,
			DoUpdates: clause.AssignmentColumns(cols),
		}).
		Create(out).Error
	if err != nil {
		return keyed(500, PipeSinkConflict, map[string]any{"reason": "operation failed"})
	}
	// Record the external→local link (pass-through in v1). Idempotent by composite PK.
	extID := toString(idVal)
	link := identityMapRow{
		PipeID:     s.pipeID,
		Table:      s.def.Mapping.Target.Table,
		ExternalID: extID,
		LocalID:    extID,
		CreatedAt:  time.Now().UTC(),
	}
	if err := s.db.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&link).Error; err != nil {
		return keyed(500, PipeSinkConflict, map[string]any{"reason": "operation failed"})
	}
	return nil
}

// encryptionKey resolves (once) the AES-256 key from the policy key ref.
func (s *sink) encryptionKey(ctx context.Context) ([]byte, error) {
	if s.encKey != nil {
		return s.encKey, nil
	}
	if s.def.Policy.Encryption.KeyRef == "" {
		return nil, keyed(400, PipeConfigInvalid, map[string]any{"reason": "encryption requested but policy.encryption.keyRef missing"})
	}
	secret, err := s.secrets.Get(ctx, s.def.Policy.Encryption.KeyRef)
	if err != nil {
		return nil, keyed(400, PipeAuthFailed, map[string]any{"reason": "operation failed"})
	}
	sum := sha256.Sum256(secret)
	s.encKey = sum[:]
	return s.encKey, nil
}

// encryptValue AES-GCM encrypts plaintext and returns base64 (nonce prepended).
func encryptValue(key []byte, plaintext any) (string, error) {
	data, err := json.Marshal(plaintext)
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	sealed := gcm.Seal(nonce, nonce, data, nil)
	return base64.StdEncoding.EncodeToString(sealed), nil
}
