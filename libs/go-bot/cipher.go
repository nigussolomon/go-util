package gobot

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"fmt"
)

// AESGCMCipher encrypts bot tokens with AES-GCM, binding each ciphertext to its
// bot ID as associated data. A swapped row therefore fails to decrypt.
type AESGCMCipher struct {
	aead cipher.AEAD
}

// NewAESGCMCipher creates a cipher from a 16, 24, or 32 byte key. The key must
// be supplied by the application from its secret store; go-bot never embeds one.
func NewAESGCMCipher(key []byte) (*AESGCMCipher, error) {
	if len(key) != 16 && len(key) != 24 && len(key) != 32 {
		return nil, fmt.Errorf("gobot: AES-GCM key must be 16, 24, or 32 bytes")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &AESGCMCipher{aead: gcm}, nil
}

// Encrypt returns nonce || ciphertext || tag with botID as AAD.
func (c *AESGCMCipher) Encrypt(ctx context.Context, botID string, plaintext []byte) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	nonce := make([]byte, c.aead.NonceSize())
	if err := fillRandom(nonce); err != nil {
		return nil, err
	}
	return c.aead.Seal(nonce, nonce, plaintext, []byte(botID)), nil
}

// Decrypt reverses Encrypt and fails closed on tampering or a mismatched botID.
func (c *AESGCMCipher) Decrypt(ctx context.Context, botID string, ciphertext []byte) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	nonceSize := c.aead.NonceSize()
	if len(ciphertext) < nonceSize {
		return nil, fmt.Errorf("gobot: token ciphertext too short")
	}
	nonce, body := ciphertext[:nonceSize], ciphertext[nonceSize:]
	plaintext, err := c.aead.Open(nil, nonce, body, []byte(botID))
	if err != nil {
		return nil, fmt.Errorf("gobot: token decryption failed")
	}
	return plaintext, nil
}
