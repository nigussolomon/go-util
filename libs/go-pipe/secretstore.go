package gopipe

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"time"

	migrate "github.com/nigussolomon/go-util/libs/go-migrate"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// pipeSecret is a per-pipe credential stored in the durable control plane. The
// value is AES-GCM ciphertext under the master key; only secret refs appear in
// definitions, never the material itself.
type pipeSecret struct {
	PipeID    string `gorm:"primaryKey;column:pipe_id"`
	Key       string `gorm:"primaryKey;column:key"`
	Value     []byte `gorm:"type:text;column:value"`
	CreatedAt time.Time
	UpdatedAt time.Time
}

func (pipeSecret) TableName() string { return "pipe_secrets" }

// secretStore persists encrypted secrets scoped by pipe.
type secretStore struct {
	db   *gorm.DB
	key  [32]byte
	aead cipher.AEAD
}

func newSecretStore(db *gorm.DB, kek []byte) (*secretStore, error) {
	key := sha256.Sum256(kek)
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if err := migrate.Baseline(db, &pipeSecret{}); err != nil {
		return nil, err
	}
	return &secretStore{db: db, key: key, aead: gcm}, nil
}

func (s *secretStore) Set(pipeID, key string, plaintext []byte) error {
	aad := []byte(pipeID + "\x00" + key)
	encoded, err := sealSecret(s.aead, plaintext, aad)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	row := pipeSecret{PipeID: pipeID, Key: key, Value: []byte(encoded), CreatedAt: now, UpdatedAt: now}
	return s.db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "pipe_id"}, {Name: "key"}},
		DoUpdates: clause.AssignmentColumns([]string{"value", "updated_at"}),
	}).Create(&row).Error
}

func (s *secretStore) Get(pipeID, key string) ([]byte, error) {
	var row pipeSecret
	if err := s.db.Where("pipe_id = ? AND key = ?", pipeID, key).First(&row).Error; err != nil {
		return nil, err
	}
	aad := []byte(pipeID + "\x00" + key)
	return openSecret(s.aead, string(row.Value), aad)
}

func (s *secretStore) Delete(pipeID, key string) error {
	return s.db.Where("pipe_id = ? AND key = ?", pipeID, key).Delete(&pipeSecret{}).Error
}

func (s *secretStore) List(pipeID string) ([]string, error) {
	var keys []string
	err := s.db.Model(&pipeSecret{}).Where("pipe_id = ?", pipeID).
		Order("key asc").Pluck("key", &keys).Error
	return keys, err
}

func sealSecret(gcm cipher.AEAD, plaintext, aad []byte) (string, error) {
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(gcm.Seal(nonce, nonce, plaintext, aad)), nil
}

func openSecret(gcm cipher.AEAD, encoded string, aad []byte) ([]byte, error) {
	sealed, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return nil, err
	}
	if len(sealed) < gcm.NonceSize() {
		return nil, errSecretCiphertextShort
	}
	return gcm.Open(nil, sealed[:gcm.NonceSize()], sealed[gcm.NonceSize():], aad)
}

// encryptSecret / decryptSecret mirror the landing sink's AES-GCM scheme: base64
// of nonce || ciphertext, with no JSON wrapping (a secret is raw bytes).
func encryptSecret(key, plaintext []byte) (string, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	return sealSecret(gcm, plaintext, nil)
}

func decryptSecret(key []byte, encoded string) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return openSecret(gcm, encoded, nil)
}
