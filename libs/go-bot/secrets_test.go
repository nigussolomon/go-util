package gobot

import "testing"

func TestSlugGenerationAndValidation(t *testing.T) {
	seen := make(map[string]struct{}, 1000)
	for i := 0; i < 1000; i++ {
		slug, err := newSlug()
		if err != nil {
			t.Fatal(err)
		}
		if !ValidSlug(slug) {
			t.Fatalf("generated invalid slug %q", slug)
		}
		if _, ok := seen[slug]; ok {
			t.Fatalf("duplicate slug %q", slug)
		}
		seen[slug] = struct{}{}
	}
	for _, bad := range []string{"", "short", "has space", "../traversal", "a"} {
		if ValidSlug(bad) {
			t.Fatalf("accepted malformed slug %q", bad)
		}
	}
}

func TestSecretHashingAndComparison(t *testing.T) {
	secret, err := newSecret()
	if err != nil {
		t.Fatal(err)
	}
	if len(secret) < 32 {
		t.Fatalf("secret too short: %d", len(secret))
	}
	first := hashSecret(secret)
	second := HashSecret(secret)
	if !secureEqual(first, second) {
		t.Fatal("same secret did not compare equal")
	}
	if secureEqual(first, hashSecret("other-secret")) {
		t.Fatal("different secrets compared equal")
	}
	if !SecureEqual(first, second) {
		t.Fatal("exported comparison disagrees")
	}
}

func TestRandomIDIsUnique(t *testing.T) {
	seen := map[string]struct{}{}
	for i := 0; i < 500; i++ {
		id, err := randomID()
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := seen[id]; ok {
			t.Fatalf("duplicate id %q", id)
		}
		seen[id] = struct{}{}
	}
}
