package goauth

import (
	"context"
	"testing"
	"time"
)

type stubTelegramVerifier struct {
	identity *TelegramIdentity
	err      error
}

func (v stubTelegramVerifier) VerifyInitData(_ context.Context, botID, _ string) (*TelegramIdentity, error) {
	if v.err != nil {
		return nil, v.err
	}
	identity := *v.identity
	identity.BotID = botID
	return &identity, nil
}

func TestTelegramInitDataVerificationUsesVerifier(t *testing.T) {
	service := &Service{opts: Options{
		JWTSecret: "01234567890123456789012345678901",
		Telegram: &TelegramOptions{
			Verifier: stubTelegramVerifier{identity: &TelegramIdentity{
				TelegramUserID: "123456",
				Username:       "alice",
				AuthDate:       time.Now().UTC(),
			}},
			InitDataTTLSeconds:  300,
			LinkTokenTTLSeconds: 300,
		},
	}}
	identity, err := service.VerifyTelegramInitData(context.Background(), "main", "signed-init-data")
	if err != nil {
		t.Fatal(err)
	}
	if identity.BotID != "main" || identity.TelegramUserID != "123456" {
		t.Fatalf("unexpected identity: %+v", identity)
	}
}

func TestTelegramLinkTokenRoundTrip(t *testing.T) {
	service := &Service{opts: Options{
		JWTSecret: "01234567890123456789012345678901",
		Telegram:  &TelegramOptions{LinkTokenTTLSeconds: 300},
	}}
	identity := &TelegramIdentity{
		BotID:          "main",
		TelegramUserID: "123456",
		Username:       "alice",
		AuthDate:       time.Now().UTC(),
	}
	token, err := service.createTelegramLinkToken(identity)
	if err != nil {
		t.Fatal(err)
	}
	got, err := service.verifyTelegramLinkToken(token)
	if err != nil {
		t.Fatal(err)
	}
	if got.BotID != identity.BotID || got.TelegramUserID != identity.TelegramUserID {
		t.Fatalf("unexpected link identity: %+v", got)
	}
	if _, err := service.verifyTelegramLinkToken(token + "x"); err == nil {
		t.Fatal("tampered link token should fail")
	}
}
