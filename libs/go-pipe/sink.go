package gopipe

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"sort"
	"sync"
	"time"

	migrate "github.com/nigussolomon/go-util/libs/go-migrate"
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
	aead    cipher.AEAD
	encCols map[string]bool
}

type upsertItem struct {
	row   map[string]any
	idVal any
	extID string
}

type upsertFailure struct {
	row   map[string]any
	extID string
	err   error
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

// ensureTableMu serializes DDL baseline checks across concurrent split-stream
// goroutines sharing the same SQLite/Postgres DataDB.
var ensureTableMu sync.Mutex

// EnsureTable creates the landing table (idempotent) and the quarantine table.
func (s *sink) EnsureTable(ctx context.Context) error {
	ensureTableMu.Lock()
	defer ensureTableMu.Unlock()
	if err := s.ns.db.WithContext(ctx).Exec(landingTableDDLIn(s.def, s.ns)).Error; err != nil {
		return keyed(500, PipeSinkConflict, map[string]any{"reason": "operation failed"})
	}
	if err := newQuarantine(s.db).ensure(ctx); err != nil {
		return keyed(500, PipeSinkConflict, map[string]any{"reason": "operation failed"})
	}
	if err := migrate.Baseline(s.db.WithContext(ctx), &identityMapRow{}); err != nil {
		return keyed(500, PipeSinkConflict, map[string]any{"reason": "operation failed"})
	}
	return nil
}

func (s *sink) prepareRow(ctx context.Context, row map[string]any) (map[string]any, []string, error) {
	out := make(map[string]any, len(row))
	cols := make([]string, 0, len(row))
	for k, v := range row {
		if !isValidIdentifier(k) {
			return nil, nil, keyed(400, PipeConfigInvalid, map[string]any{"reason": "invalid column", "column": k})
		}
		if s.encCols[k] {
			gcm, err := s.encryptionAEAD(ctx)
			if err != nil {
				return nil, nil, err
			}
			b, err := sealValue(gcm, v)
			if err != nil {
				return nil, nil, keyed(500, PipeSinkConflict, map[string]any{"reason": "operation failed"})
			}
			out[k] = b
		} else {
			out[k] = v
		}
		cols = append(cols, k)
	}
	sort.Strings(cols)
	return out, cols, nil
}

func (s *sink) conflictClause(cols []string) clause.OnConflict {
	_, idCols := identityColumns(s.def)
	conflictCols := make([]clause.Column, 0, len(idCols))
	for _, name := range idCols {
		conflictCols = append(conflictCols, clause.Column{Name: name})
	}
	return clause.OnConflict{
		Columns:   conflictCols,
		DoUpdates: clause.AssignmentColumns(cols),
	}
}

// Upsert writes one mapped row, keyed by the identity column. Re-running is
// idempotent: a row with the same identity is updated, not duplicated.
func (s *sink) Upsert(ctx context.Context, row map[string]any, idVal any) error {
	out, cols, err := s.prepareRow(ctx, row)
	if err != nil {
		return err
	}
	err = s.ns.db.WithContext(ctx).
		Table(s.ns.gormTable(s.def.Mapping.Target.Table)).
		Clauses(s.conflictClause(cols)).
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

// UpsertBatch writes a batch of mapped rows inside a transaction per batch for
// throughput while preserving per-row failure isolation: if a batch transaction
// fails, it falls back to individual Upsert calls so valid siblings still land.
func (s *sink) UpsertBatch(ctx context.Context, items []upsertItem) ([]string, []upsertFailure) {
	if len(items) == 0 {
		return nil, nil
	}
	if len(items) == 1 {
		if err := s.Upsert(ctx, items[0].row, items[0].idVal); err != nil {
			return nil, []upsertFailure{{row: items[0].row, extID: items[0].extID, err: err}}
		}
		return []string{items[0].extID}, nil
	}

	prepared := make([]map[string]any, 0, len(items))
	validItems := make([]upsertItem, 0, len(items))
	var failures []upsertFailure
	var cols []string
	for _, it := range items {
		out, rowCols, err := s.prepareRow(ctx, it.row)
		if err != nil {
			failures = append(failures, upsertFailure{row: it.row, extID: it.extID, err: err})
			continue
		}
		if cols == nil {
			cols = rowCols
		}
		prepared = append(prepared, out)
		validItems = append(validItems, it)
	}
	if len(prepared) == 0 {
		return nil, failures
	}

	chunkSize := 100
	if len(cols) > 0 && chunkSize*len(cols) > 900 {
		chunkSize = 900 / len(cols)
		if chunkSize < 1 {
			chunkSize = 1
		}
	}
	now := time.Now().UTC()
	links := make([]identityMapRow, len(validItems))
	for i, it := range validItems {
		links[i] = identityMapRow{
			PipeID:     s.pipeID,
			Table:      s.def.Mapping.Target.Table,
			ExternalID: it.extID,
			LocalID:    it.extID,
			CreatedAt:  now,
		}
	}

	table := s.ns.gormTable(s.def.Mapping.Target.Table)
	onConflict := s.conflictClause(cols)
	writeLanding := func(tx *gorm.DB) error {
		for start := 0; start < len(prepared); start += chunkSize {
			end := start + chunkSize
			if end > len(prepared) {
				end = len(prepared)
			}
			if err := tx.Table(table).Clauses(onConflict).Create(prepared[start:end]).Error; err != nil {
				return err
			}
		}
		return nil
	}
	writeLinks := func(tx *gorm.DB) error {
		const linkChunk = 150
		for start := 0; start < len(links); start += linkChunk {
			end := start + linkChunk
			if end > len(links) {
				end = len(links)
			}
			if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(links[start:end]).Error; err != nil {
				return err
			}
		}
		return nil
	}

	var batchErr error
	landingCommitted := false
	if s.ns.db == s.db {
		batchErr = s.ns.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			if err := writeLanding(tx); err != nil {
				return err
			}
			return writeLinks(tx)
		})
	} else {
		batchErr = s.ns.db.WithContext(ctx).Transaction(writeLanding)
		if batchErr == nil {
			landingCommitted = true
			batchErr = s.db.WithContext(ctx).Transaction(writeLinks)
		}
	}

	if batchErr == nil {
		written := make([]string, len(validItems))
		for i, it := range validItems {
			written[i] = it.extID
		}
		return written, failures
	}

	// Do not fall back to per-row writes or quarantine already-landed rows when
	// the caller context is canceled.
	if ctx.Err() != nil {
		return nil, failures
	}

	// When landing already committed on a separate namespace DB and only link
	// persistence failed, retry link writes per row without re-upserting landed rows.
	if landingCommitted {
		var written []string
		for i, it := range validItems {
			if ctx.Err() != nil {
				break
			}
			if err := s.db.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&links[i]).Error; err != nil {
				failures = append(failures, upsertFailure{
					row: it.row, extID: it.extID,
					err: keyed(500, PipeSinkConflict, map[string]any{"reason": "operation failed"}),
				})
				continue
			}
			written = append(written, it.extID)
		}
		return written, failures
	}

	// Fallback to per-row upserts so a single bad row does not drop valid siblings.
	var written []string
	for _, it := range validItems {
		if ctx.Err() != nil {
			break
		}
		if err := s.Upsert(ctx, it.row, it.idVal); err != nil {
			failures = append(failures, upsertFailure{row: it.row, extID: it.extID, err: err})
			continue
		}
		written = append(written, it.extID)
	}
	return written, failures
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

// encryptionAEAD builds and caches the AES-GCM cipher once per key.
func (s *sink) encryptionAEAD(ctx context.Context) (cipher.AEAD, error) {
	if s.aead != nil {
		return s.aead, nil
	}
	key, err := s.encryptionKey(ctx)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, keyed(500, PipeSinkConflict, map[string]any{"reason": "operation failed"})
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, keyed(500, PipeSinkConflict, map[string]any{"reason": "operation failed"})
	}
	s.aead = gcm
	return s.aead, nil
}

func sealValue(gcm cipher.AEAD, plaintext any) (string, error) {
	data, err := json.Marshal(plaintext)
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

// encryptValue AES-GCM encrypts plaintext and returns base64 (nonce prepended).
func encryptValue(key []byte, plaintext any) (string, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	return sealValue(gcm, plaintext)
}
