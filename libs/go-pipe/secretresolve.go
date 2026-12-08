package gopipe

import (
	"context"
	"encoding/json"
	"net/http"
	"reflect"
	"strings"
)

// Dedicated credential fields are resolved by their own consumers downstream.
// Resolving them here would replace a ref with plaintext, then hand that
// plaintext back to Secrets.Get a second time.
var downstreamSecretFields = map[string]bool{
	"Ref": true, "ClientSecretRef": true, "CertRef": true, "KeyRef": true,
	"CARef": true, "DSNRef": true, "PassRef": true, "HashKeyRef": true,
}

// resolveSecretRefs returns a copy of def with every "secret:NAME" string field
// resolved from the pipe's secret store. The stored definition is never mutated,
// so plaintext never lands in pipe_definitions, errors, or audit.
func resolveSecretRefs(ctx context.Context, def PipeDefinition, secrets Secrets) (PipeDefinition, error) {
	data, err := json.Marshal(def)
	if err != nil {
		return def, err
	}
	var resolved PipeDefinition
	if err := json.Unmarshal(data, &resolved); err != nil {
		return def, err
	}
	if err := resolveValue(ctx, reflect.ValueOf(&resolved).Elem(), secrets); err != nil {
		return def, err
	}
	return resolved, nil
}

func resolveValue(ctx context.Context, v reflect.Value, secrets Secrets) error {
	switch v.Kind() {
	case reflect.Ptr:
		if v.IsNil() {
			return nil
		}
		return resolveValue(ctx, v.Elem(), secrets)
	case reflect.Struct:
		t := v.Type()
		for i := 0; i < v.NumField(); i++ {
			if downstreamSecretFields[t.Field(i).Name] {
				continue
			}
			if err := resolveValue(ctx, v.Field(i), secrets); err != nil {
				return err
			}
		}
		return nil
	case reflect.String:
		ref := v.String()
		if !strings.HasPrefix(ref, "secret:") {
			return nil
		}
		value, err := secrets.Get(ctx, ref)
		if err != nil {
			// The ref name is safe to report; the value is never available here.
			return keyed(http.StatusBadGateway, PipeAuthFailed, map[string]any{
				"reason": "secret resolution failed", "ref": ref,
			})
		}
		v.SetString(string(value))
		return nil
	case reflect.Slice, reflect.Array:
		for i := 0; i < v.Len(); i++ {
			if err := resolveValue(ctx, v.Index(i), secrets); err != nil {
				return err
			}
		}
	}
	return nil
}
