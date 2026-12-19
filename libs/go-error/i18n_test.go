package goerror

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestTranslateInterpolatesParams(t *testing.T) {
	i18n := NewI18n(Options{})

	got := i18n.Translate(AuthPasswordWeak, map[string]any{"minLength": 8}, "en")
	want := "Your password must be at least 8 characters"
	if got != want {
		t.Fatalf("Translate() = %q, want %q", got, want)
	}
}

func TestTranslateFallsBackToDefaultLang(t *testing.T) {
	i18n := NewI18n(Options{DefaultLang: "en"})

	got := i18n.Translate(AuthUserNotFound, nil, "am")
	want := "The requested user was not found"
	if got != want {
		t.Fatalf("Translate() = %q, want %q", got, want)
	}
}

func TestTranslateCanDisableFallback(t *testing.T) {
	i18n := NewI18n(Options{FallbackToDefault: BoolPtr(false)})

	got := i18n.Translate(AuthUserNotFound, nil, "am")
	want := string(AuthUserNotFound)
	if got != want {
		t.Fatalf("Translate() = %q, want raw key %q", got, want)
	}
}

func TestTranslateMissingKeyReturnsKey(t *testing.T) {
	i18n := NewI18n(Options{})

	got := i18n.Translate(ErrorKey("SOME_NEW_KEY"), nil, "en")
	if got != "SOME_NEW_KEY" {
		t.Fatalf("Translate() = %q", got)
	}
}

func TestMessagesDeepMerge(t *testing.T) {
	i18n := NewI18n(Options{
		Messages: map[string]map[string]string{
			"am": {string(AuthUserNotFound): "መጠቀሚያው አልተገኘም"},
		},
	})

	if got := i18n.Translate(AuthUserNotFound, nil, "am"); got != "መጠቀሚያው አልተገኘም" {
		t.Fatalf("custom translation missing: %q", got)
	}
	// English default must survive the merge.
	if got := i18n.Translate(InternalError, nil, "en"); got != "An internal error occurred" {
		t.Fatalf("default lost after merge: %q", got)
	}
}

func TestTranslateNormalizesCaseAndRegionFallback(t *testing.T) {
	i18n := NewI18n(Options{
		DefaultLang:       "fr",
		SupportedLangs:    []string{"FR", "en-US"},
		FallbackToDefault: BoolPtr(false),
		Messages: map[string]map[string]string{
			"fr": {string(NotFound): "Introuvable"},
		},
	})

	if got := i18n.Translate(NotFound, nil, "FR"); got != "Introuvable" {
		t.Fatalf("Translate(FR) = %q, want %q", got, "Introuvable")
	}
	if got := i18n.Translate(NotFound, nil, "en-us"); got != "The requested resource was not found" {
		t.Fatalf("Translate(en-us) = %q, want English base fallback", got)
	}
}

func TestResolveLang(t *testing.T) {
	tests := []struct {
		name     string
		opts     Options
		headers  map[string]string
		expected string
	}{
		{
			name:     "accept-language with quality ordering",
			opts:     Options{SupportedLangs: []string{"en", "am"}},
			headers:  map[string]string{"Accept-Language": "am;q=0.5,en-US;q=0.9,en;q=0.8"},
			expected: "en",
		},
		{
			name:     "base language matches supported",
			opts:     Options{SupportedLangs: []string{"en", "am"}},
			headers:  map[string]string{"Accept-Language": "am-ET"},
			expected: "am",
		},
		{
			name:     "unsupported language falls back to default",
			opts:     Options{DefaultLang: "en", SupportedLangs: []string{"en", "am"}},
			headers:  map[string]string{"Accept-Language": "fr-FR"},
			expected: "en",
		},
		{
			name:     "x-lang overrides when allowed",
			opts:     Options{SupportedLangs: []string{"en", "am"}, AllowHeaderOverride: true},
			headers:  map[string]string{"Accept-Language": "en-US", "x-lang": "am-ET"},
			expected: "am",
		},
		{
			name:     "x-lang ignored when not allowed",
			opts:     Options{SupportedLangs: []string{"en", "am"}},
			headers:  map[string]string{"x-lang": "am"},
			expected: "en",
		},
		{
			name:     "no header returns default",
			opts:     Options{DefaultLang: "en"},
			expected: "en",
		},
		{
			name: "empty SupportedLangs falls through unknown first tag to known second tag",
			opts: Options{
				Messages: map[string]map[string]string{
					"am": {string(NotFound): "አልተገኘም"},
				},
			},
			headers:  map[string]string{"Accept-Language": "fr-FR, am;q=0.9"},
			expected: "am",
		},
		{
			name:     "invalid quality weights (NaN/Inf) do not break parsing",
			opts:     Options{SupportedLangs: []string{"en", "am"}},
			headers:  map[string]string{"Accept-Language": "fr;q=NaN, am;q=0.8, en;q=Inf"},
			expected: "en",
		},
		{
			name:     "mixed-case SupportedLangs normalized for exact match",
			opts:     Options{SupportedLangs: []string{"FR", "en-US"}},
			headers:  map[string]string{"Accept-Language": "en-US"},
			expected: "en-us",
		},
		{
			name:     "mixed-case SupportedLangs normalized for region fallback",
			opts:     Options{SupportedLangs: []string{"FR", "en-US"}},
			headers:  map[string]string{"Accept-Language": "fr-CA"},
			expected: "fr",
		},
		{
			name:     "mixed-case SupportedLangs with x-lang override",
			opts:     Options{SupportedLangs: []string{"FR", "en-US"}, AllowHeaderOverride: true},
			headers:  map[string]string{"x-lang": "FR"},
			expected: "fr",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gin.SetMode(gin.TestMode)
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodGet, "/", nil)
			for key, value := range tt.headers {
				c.Request.Header.Set(key, value)
			}

			if got := NewI18n(tt.opts).ResolveLang(c); got != tt.expected {
				t.Fatalf("ResolveLang() = %q, want %q", got, tt.expected)
			}
		})
	}
}
