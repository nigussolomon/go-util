package goauth

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"math/big"

	"golang.org/x/crypto/bcrypt"
)

func generateCode(length int) (string, error) {
	if length < 4 {
		length = 6
	}
	code := ""
	for index := 0; index < length; index++ {
		value, err := rand.Int(rand.Reader, big.NewInt(10))
		if err != nil {
			return "", err
		}
		code += fmt.Sprint(value.Int64())
	}
	return code, nil
}

func randomToken(length int) (string, error) {
	if length < 16 {
		length = 64
	}
	// bcrypt accepts at most 72 bytes; treat length as a character count.
	if length > 72 {
		length = 72
	}
	byteLength := (length*3 + 3) / 4
	bytes := make([]byte, byteLength)
	if _, err := rand.Read(bytes); err != nil {
		return "", err
	}
	token := base64.RawURLEncoding.EncodeToString(bytes)
	if len(token) > length {
		token = token[:length]
	}
	return token, nil
}

func hashSecret(value string) (string, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(value), bcrypt.MinCost)
	if err != nil {
		return "", err
	}
	return string(hash), nil
}

func secretMatches(hash, value string) bool {
	return hash != "" && bcrypt.CompareHashAndPassword([]byte(hash), []byte(value)) == nil
}

func deliveryContext(opts map[string]any, identifier string, user any, build func(DeliveryContext) map[string]any) map[string]any {
	for key, value := range opts {
		if value == nil {
			delete(opts, key)
		}
	}
	if build != nil {
		for key, value := range build(DeliveryContext{Identifier: identifier, User: user}) {
			opts[key] = value
		}
	}
	return opts
}
