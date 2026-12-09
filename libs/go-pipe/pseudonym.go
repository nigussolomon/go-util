package gopipe

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
	"net/http"
)

// resolvePseudonymKeys resolves each domain's key once per run. Refs are never
// persisted: only the in-memory key map is passed to stream workers.
func resolvePseudonymKeys(ctx context.Context, def PipeDefinition, secrets Secrets) (map[string][]byte, error) {
	keys := map[string][]byte{}
	for _, domain := range def.Policy.Pseudonym {
		secret, err := secrets.Get(ctx, domain.KeyRef)
		if err != nil {
			return nil, keyed(http.StatusBadGateway, PipeAuthFailed, map[string]any{"reason": "pseudonym key unavailable"})
		}
		sum := sha256.Sum256(secret)
		keys[domain.Name] = sum[:]
	}
	return keys, nil
}

// applyPseudonymDomains replaces declared fields on a raw record with a
// deterministic pseudonym. Because the same key is used for every field in a
// domain — across all tables — the same input always yields the same output,
// so foreign-key joins keep working after anonymization.
func applyPseudonymDomains(def PipeDefinition, stream StreamDef, raw RawRecord, keys map[string][]byte) {
	types := map[string]string{}
	for _, f := range stream.Schema.Fields {
		types[f.Name] = f.Type
	}
	for _, domain := range def.Policy.Pseudonym {
		key := keys[domain.Name]
		if len(key) == 0 {
			continue
		}
		for _, ref := range domain.Fields {
			name, ok := splitStreamField(ref, stream.Name)
			if !ok {
				continue
			}
			value, ok := raw[name]
			if !ok || value == nil {
				continue
			}
			if types[name] == "integer" {
				raw[name] = pseudonymInteger(value, key)
			} else {
				mac := hmac.New(sha256.New, key)
				mac.Write([]byte(toString(value)))
				raw[name] = hmacHex(key, toString(value))
			}
		}
	}
}

// splitStreamField matches "stream.field" against the current stream name.
func splitStreamField(ref, streamName string) (string, bool) {
	prefix := streamName + "."
	if len(ref) <= len(prefix) || ref[:len(prefix)] != prefix {
		return "", false
	}
	return ref[len(prefix):], true
}

// pseudonymInteger maps a value to a deterministic positive int64, preserving
// the integer type so coercion and joins stay stable.
func pseudonymInteger(value any, key []byte) int64 {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(toString(value)))
	sum := mac.Sum(nil)
	return int64(binary.BigEndian.Uint64(sum[:8]) & 0x7fffffffffffffff)
}
