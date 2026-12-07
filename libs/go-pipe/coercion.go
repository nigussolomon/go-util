package gopipe

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// coerceValue converts a raw, untrusted value into the Go value for field type f.
// Decimal is represented as a canonical string (never float) to preserve exactness
// — this is the core banking/gov requirement (money must not lose precision).
func coerceValue(value any, f Field) (any, error) {
	if value == nil {
		return nil, nil
	}

	switch f.Type {
	case "string", "text":
		return toString(value), nil

	case "integer":
		n, err := toInt64(value)
		if err != nil {
			return nil, fmt.Errorf("field %q: %w", f.Name, err)
		}
		return n, nil

	case "decimal":
		s, err := toDecimalString(value, f)
		if err != nil {
			return nil, fmt.Errorf("field %q: %w", f.Name, err)
		}
		return s, nil

	case "float":
		fv, err := toFloat64(value)
		if err != nil {
			return nil, fmt.Errorf("field %q: %w", f.Name, err)
		}
		return fv, nil

	case "boolean":
		b, err := toBool(value)
		if err != nil {
			return nil, fmt.Errorf("field %q: %w", f.Name, err)
		}
		return b, nil

	case "date", "datetime", "time":
		t, err := toTime(value, f)
		if err != nil {
			return nil, fmt.Errorf("field %q: %w", f.Name, err)
		}
		return t, nil

	case "uuid":
		s := toString(value)
		if s == "" {
			return "", nil
		}
		return s, nil

	case "enum":
		s := toString(value)
		if s == "" {
			return "", nil
		}
		if !contains(f.Values, s) {
			return nil, fmt.Errorf("field %q: value %q not in enum %v", f.Name, s, f.Values)
		}
		return s, nil

	case "json":
		// Pass structured values through; primitives become their canonical form.
		switch value.(type) {
		case map[string]any, []any:
			return value, nil
		default:
			return toString(value), nil
		}

	case "binary":
		s := toString(value)
		// accept raw string (assumed base64) as-is
		return s, nil

	default:
		return nil, fmt.Errorf("field %q: unknown type %q", f.Name, f.Type)
	}
}

func toString(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case fmt.Stringer:
		return t.String()
	case float64:
		// JSON numbers decode as float64; render integers without a decimal part.
		if t == math.Trunc(t) && !math.IsInf(t, 0) {
			return strconv.FormatInt(int64(t), 10)
		}
		return strconv.FormatFloat(t, 'f', -1, 64)
	case float32:
		return strconv.FormatFloat(float64(t), 'f', -1, 32)
	case bool:
		return strconv.FormatBool(t)
	case nil:
		return ""
	default:
		return fmt.Sprintf("%v", t)
	}
}

func toInt64(v any) (int64, error) {
	switch t := v.(type) {
	case int:
		return int64(t), nil
	case int64:
		return t, nil
	case float64:
		if t != math.Trunc(t) {
			return 0, fmt.Errorf("%v is not an integer", v)
		}
		return int64(t), nil
	case float32:
		f := float64(t)
		if f != math.Trunc(f) {
			return 0, fmt.Errorf("%v is not an integer", v)
		}
		return int64(f), nil
	case string:
		return strconv.ParseInt(strings.TrimSpace(t), 10, 64)
	case bool:
		if t {
			return 1, nil
		}
		return 0, nil
	default:
		return 0, fmt.Errorf("cannot convert %T to integer", v)
	}
}

func toFloat64(v any) (float64, error) {
	switch t := v.(type) {
	case float64:
		return t, nil
	case float32:
		return float64(t), nil
	case int:
		return float64(t), nil
	case int64:
		return float64(t), nil
	case string:
		return strconv.ParseFloat(strings.TrimSpace(t), 64)
	default:
		return 0, fmt.Errorf("cannot convert %T to float", v)
	}
}

func toBool(v any) (bool, error) {
	switch t := v.(type) {
	case bool:
		return t, nil
	case float64:
		return t == 1, nil
	case int:
		return t == 1, nil
	case string:
		switch strings.ToLower(strings.TrimSpace(t)) {
		case "true", "1", "yes", "y":
			return true, nil
		case "false", "0", "no", "n", "":
			return false, nil
		}
	}
	return false, fmt.Errorf("cannot convert %T to boolean", v)
}

func toTime(v any, f Field) (time.Time, error) {
	layout := f.Format
	if layout == "" {
		if f.Type == "date" {
			layout = "2006-01-02"
		} else {
			layout = time.RFC3339
		}
	}
	switch t := v.(type) {
	case time.Time:
		return t.UTC(), nil
	case string:
		s := strings.TrimSpace(t)
		if s == "" {
			return time.Time{}, nil
		}
		parsed, err := time.Parse(layout, s)
		if err != nil {
			// fall back to RFC3339 with nanoseconds
			if p2, err2 := time.Parse(time.RFC3339Nano, s); err2 == nil {
				return p2.UTC(), nil
			}
			return time.Time{}, err
		}
		return parsed.UTC(), nil
	case float64:
		// Excel/epoch-ish numeric timestamps are out of scope; reject to stay strict.
		return time.Time{}, fmt.Errorf("%v is not a parseable time", v)
	default:
		return time.Time{}, fmt.Errorf("cannot convert %T to time", v)
	}
}

// decimalRE matches an exact decimal literal: optional sign, integer part, optional
// fraction. Exponent notation is deliberately rejected — financial inputs should be
// plain decimals, and accepting exponents would reintroduce float ambiguity.
var decimalRE = regexp.MustCompile(`^([+-]?)(\d+)(?:\.(\d+))?$`)

// toDecimalString renders a value as a fixed-scale decimal string. String inputs (the
// normal CSV/DB case) are normalized with exact string arithmetic — never float64 —
// so 18-digit precision monetary values are preserved byte-for-byte apart from the
// requested scale. Only values that arrive as JSON numbers (already float64 from
// encoding/json) go through the lossy float path, which cannot recover lost digits.
func toDecimalString(v any, f Field) (string, error) {
	scale := f.Scale
	if scale < 0 {
		scale = 0
	}
	switch t := v.(type) {
	case string:
		return normalizeDecimal(t, scale)
	case float64:
		return decimalFromFloat(t, scale, 64)
	case float32:
		return decimalFromFloat(float64(t), scale, 32)
	case int, int64:
		return padDecimalScale(toString(t), scale), nil
	default:
		return normalizeDecimal(toString(t), scale)
	}
}

// decimalFromFloat formats an already-imprecise float at a fixed scale. Precision
// loss at this point is inherent to the source type, not introduced here.
func decimalFromFloat(v float64, scale, bits int) (string, error) {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return "", fmt.Errorf("invalid decimal %v", v)
	}
	factor := math.Pow(10, float64(scale))
	rounded := math.Round(v*factor) / factor
	return strconv.FormatFloat(rounded, 'f', scale, bits), nil
}

// normalizeDecimal validates s as an exact decimal and renders it with exactly scale
// fractional digits, rounding half away from zero when digits must be dropped.
func normalizeDecimal(s string, scale int) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", nil
	}
	m := decimalRE.FindStringSubmatch(s)
	if m == nil {
		return "", fmt.Errorf("invalid decimal %q", s)
	}
	sign, intPart, frac := m[1], m[2], m[3]

	// Remove leading zeros from the integer part but keep a single zero.
	intPart = strings.TrimLeft(intPart, "0")
	if intPart == "" {
		intPart = "0"
	}

	// Fit the fraction to the requested scale, propagating a rounding carry.
	carry := false
	if len(frac) > scale {
		kept, dropped := frac[:scale], frac[scale:]
		if dropped[0] >= '5' {
			kept, carry = incrementDigits(kept)
		}
		frac = kept
	} else {
		frac += strings.Repeat("0", scale-len(frac))
	}
	if carry {
		var carryOut bool
		intPart, carryOut = incrementDigits(intPart)
		if carryOut {
			intPart = "1" + intPart
		}
	}

	// Avoid a signed zero such as "-0.00".
	if sign == "-" && strings.Trim(intPart, "0") == "" && strings.Trim(frac, "0") == "" {
		sign = ""
	}
	if scale == 0 {
		return sign + intPart, nil
	}
	return sign + intPart + "." + frac, nil
}

// padDecimalScale appends zeros to an exact integer string to reach scale. It is
// only passed integer strings, so no fractional normalization is needed here.
func padDecimalScale(s string, scale int) string {
	if scale <= 0 || s == "" {
		return s
	}
	return s + "." + strings.Repeat("0", scale)
}

// incrementDigits adds one to a string of digits, keeping its length. The bool
// reports a carry out of the most significant digit ("999" -> "000", true); callers
// that need the value to grow (the integer part) prepend "1" themselves.
func incrementDigits(s string) (string, bool) {
	b := []byte(s)
	for i := len(b) - 1; i >= 0; i-- {
		if b[i] < '9' {
			b[i]++
			return string(b), false
		}
		b[i] = '0'
	}
	return string(b), true
}

func contains(haystack []string, needle string) bool {
	for _, h := range haystack {
		if h == needle {
			return true
		}
	}
	return false
}
