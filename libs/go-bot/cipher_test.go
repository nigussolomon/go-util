package gobot

import (
	"context"
	"errors"
	"testing"
)

func TestAESGCMCipherRoundTrip(t *testing.T) {
	cipher, err := NewAESGCMCipher([]byte("0123456789abcdef0123456789abcdef"))
	if err != nil {
		t.Fatal(err)
	}
	ct, err := cipher.Encrypt(context.Background(), "bot-1", []byte("telegram-token"))
	if err != nil {
		t.Fatal(err)
	}
	if string(ct) == "telegram-token" {
		t.Fatal("plaintext leaked into ciphertext")
	}
	pt, err := cipher.Decrypt(context.Background(), "bot-1", ct)
	if err != nil {
		t.Fatal(err)
	}
	if string(pt) != "telegram-token" {
		t.Fatalf("got %q", pt)
	}
}

func TestAESGCMCipherFailsClosed(t *testing.T) {
	cipher, err := NewAESGCMCipher([]byte("0123456789abcdef0123456789abcdef"))
	if err != nil {
		t.Fatal(err)
	}
	ct, err := cipher.Encrypt(context.Background(), "bot-1", []byte("token"))
	if err != nil {
		t.Fatal(err)
	}

	if _, err := cipher.Decrypt(context.Background(), "bot-2", ct); err == nil {
		t.Fatal("ciphertext bound to another bot was accepted")
	}
	tampered := append([]byte(nil), ct...)
	tampered[len(tampered)-1] ^= 0xff
	if _, err := cipher.Decrypt(context.Background(), "bot-1", tampered); err == nil {
		t.Fatal("tampered ciphertext was accepted")
	}
	if _, err := cipher.Decrypt(context.Background(), "bot-1", []byte("short")); err == nil {
		t.Fatal("short ciphertext was accepted")
	}
}

func TestAESGCMCipherRejectsBadKeysAndContext(t *testing.T) {
	if _, err := NewAESGCMCipher([]byte("short")); err == nil {
		t.Fatal("invalid key length accepted")
	}
	cipher, err := NewAESGCMCipher(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := cipher.Encrypt(ctx, "bot-1", []byte("x")); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	if _, err := cipher.Decrypt(ctx, "bot-1", []byte("x")); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
}
