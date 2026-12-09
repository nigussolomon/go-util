package gopipe

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math"
	"math/big"
	"strconv"
	"strings"
)

// parseTransform splits a transform spec like "default(0)" or "enum-map(a:b,c:d)"
// into a name and arguments. An empty spec is the identity transform.
func parseTransform(spec string) (name string, args []string, err error) {
	spec = strings.TrimSpace(spec)
	if spec == "" {
		return "", nil, nil
	}
	idx := strings.Index(spec, "(")
	if idx < 0 {
		if !knownTransform(spec) {
			return "", nil, fmt.Errorf("unknown transform %q", spec)
		}
		return spec, nil, nil
	}
	name = strings.TrimSpace(spec[:idx])
	if !knownTransform(name) {
		return "", nil, fmt.Errorf("unknown transform %q", name)
	}
	rest := spec[idx+1:]
	if !strings.HasSuffix(rest, ")") {
		return "", nil, fmt.Errorf("malformed transform %q: missing )", spec)
	}
	inner := rest[:len(rest)-1]
	if strings.TrimSpace(inner) == "" {
		return name, nil, nil
	}
	for _, a := range strings.Split(inner, ",") {
		args = append(args, strings.TrimSpace(a))
	}
	return name, args, nil
}

func knownTransform(name string) bool {
	switch name {
	case "trim", "upper", "lower", "default", "coalesce", "enum-map", "coerce", "multiply", "hash", "concat", "format":
		return true
	}
	return false
}

// applyTransform applies a transform spec to a value. record is the full coerced
// row (used by coalesce over literals only in v1).
func applyTransform(value any, spec string, _ map[string]any) (any, error) {
	name, args, err := parseTransform(spec)
	if err != nil {
		return nil, err
	}
	if name == "" {
		return value, nil
	}

	switch name {
	case "trim":
		if s, ok := value.(string); ok {
			return strings.TrimSpace(s), nil
		}
		return value, nil
	case "upper":
		return strings.ToUpper(toStr(value)), nil
	case "lower":
		return strings.ToLower(toStr(value)), nil
	case "default":
		if len(args) == 0 {
			return nil, fmt.Errorf("default requires an argument")
		}
		if isEmpty(value) {
			return args[0], nil
		}
		return value, nil
	case "coalesce":
		for _, a := range args {
			if a != "" {
				return a, nil
			}
		}
		return value, nil
	case "enum-map":
		mapping, err := parseEnumMap(args)
		if err != nil {
			return nil, err
		}
		if mapped, ok := mapping[toStr(value)]; ok {
			return mapped, nil
		}
		return value, nil
	case "coerce":
		return value, nil
	case "multiply":
		if len(args) == 0 {
			return nil, fmt.Errorf("multiply requires a factor")
		}
		factor := args[0]
		switch n := value.(type) {
		case int64:
			return multiplyExact(strconv.FormatInt(n, 10), factor)
		case float64:
			return multiplyExact(strconv.FormatFloat(n, 'f', -1, 64), factor)
		case string:
			return multiplyExact(n, factor)
		default:
			return value, nil
		}
	case "hash":
		h := sha256.Sum256([]byte(toStr(value)))
		return hex.EncodeToString(h[:]), nil
	default:
		return nil, fmt.Errorf("unsupported transform %q", name)
	}
}

// multiplyExact multiplies two decimal literals exactly, without float64. The
// result is a canonical decimal string with trailing fractional zeros trimmed (so
// multiplying money by 100 yields "1250", not "1250.00"). This preserves the
// 18-digit precision the decimal type promises.
func multiplyExact(a, b string) (string, error) {
	ai, aScale, aNeg, err := parseDecimal(a)
	if err != nil {
		return "", err
	}
	bi, bScale, bNeg, err := parseDecimal(b)
	if err != nil {
		return "", err
	}
	prod := new(big.Int).Mul(ai, bi)
	s := scaleIntToString(prod, aScale+bScale)
	if aNeg != bNeg && prod.Sign() != 0 {
		s = "-" + s
	}
	return trimFraction(s), nil
}

// parseDecimal parses a plain decimal literal (no exponent) into a big.Int of its
// digits, the number of fractional digits, and whether it is negative.
func parseDecimal(s string) (*big.Int, int, bool, error) {
	s = strings.TrimSpace(s)
	m := decimalRE.FindStringSubmatch(s)
	if m == nil {
		return nil, 0, false, fmt.Errorf("invalid decimal %q", s)
	}
	sign, intPart, frac := m[1], m[2], m[3]
	neg := sign == "-"
	digits := strings.TrimLeft(intPart+frac, "0")
	if digits == "" {
		digits = "0"
	}
	bi := new(big.Int)
	if _, ok := bi.SetString(digits, 10); !ok {
		return nil, 0, false, fmt.Errorf("invalid decimal %q", s)
	}
	return bi, len(frac), neg, nil
}

// scaleIntToString renders n with exactly scale fractional digits.
func scaleIntToString(n *big.Int, scale int) string {
	s := n.String()
	if scale <= 0 {
		return s
	}
	if len(s) <= scale {
		s = strings.Repeat("0", scale-len(s)+1) + s
	}
	point := len(s) - scale
	return s[:point] + "." + s[point:]
}

// trimFraction removes trailing zeros and a trailing decimal point from a decimal
// string, so integral results render without a ".00".
func trimFraction(s string) string {
	if !strings.Contains(s, ".") {
		return s
	}
	s = strings.TrimRight(s, "0")
	s = strings.TrimRight(s, ".")
	return s
}

func parseEnumMap(args []string) (map[string]string, error) {
	out := map[string]string{}
	for _, pair := range args {
		kv := strings.SplitN(pair, ":", 2)
		if len(kv) != 2 {
			return nil, fmt.Errorf("enum-map pair %q must be old:new", pair)
		}
		out[strings.TrimSpace(kv[0])] = strings.TrimSpace(kv[1])
	}
	return out, nil
}

func toStr(v any) string {
	return toString(v)
}

func isEmpty(v any) bool {
	if v == nil {
		return true
	}
	switch t := v.(type) {
	case string:
		return strings.TrimSpace(t) == ""
	case float64:
		return t == 0 || math.IsNaN(t)
	case int64:
		return t == 0
	case bool:
		return !t
	default:
		return false
	}
}

// multiValueTransform reports whether a transform consumes all values of an N:1
// field map instead of just the first one.
func multiValueTransform(name string) bool {
	switch name {
	case "concat", "format", "coalesce":
		return true
	}
	return false
}

// applyFieldMapTransform applies a mapping transform over all values of an N:1
// field reference. Single-value transforms use the first value.
func applyFieldMapTransform(values []any, spec string, record map[string]any) (any, error) {
	if spec == "" {
		if len(values) == 1 {
			return values[0], nil
		}
		return nil, fmt.Errorf("multiple remote fields require a transform")
	}
	name, args, err := parseTransform(spec)
	if err != nil {
		return nil, err
	}
	switch name {
	case "concat":
		sep := " "
		if len(args) > 0 {
			sep = unquoteTransformArg(args[0])
		}
		parts := make([]string, 0, len(values))
		for _, v := range values {
			if v == nil {
				continue
			}
			if s, ok := toStringValue(v); ok {
				parts = append(parts, s)
			}
		}
		return strings.Join(parts, sep), nil
	case "format":
		if len(args) == 0 {
			return "", fmt.Errorf("format requires a template")
		}
		template := unquoteTransformArg(args[0])
		for i, v := range values {
			s, _ := toStringValue(v)
			template = strings.ReplaceAll(template, fmt.Sprintf("{%d}", i), s)
		}
		return template, nil
	case "coalesce":
		for _, v := range values {
			if !isEmptyTransformValue(v) {
				return v, nil
			}
		}
		return nil, nil
	default:
		if len(values) == 0 {
			return nil, nil
		}
		return applyTransform(values[0], spec, record)
	}
}

func unquoteTransformArg(s string) string {
	if len(s) >= 2 && ((s[0] == '"' && s[len(s)-1] == '"') || (s[0] == '\'' && s[len(s)-1] == '\'')) {
		return s[1 : len(s)-1]
	}
	return s
}

func toStringValue(v any) (string, bool) {
	switch t := v.(type) {
	case string:
		return t, true
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64), true
	case int:
		return strconv.Itoa(t), true
	case int64:
		return strconv.FormatInt(t, 10), true
	case bool:
		return strconv.FormatBool(t), true
	default:
		return "", false
	}
}

func isEmptyTransformValue(v any) bool {
	if v == nil {
		return true
	}
	if s, ok := toStringValue(v); ok {
		return strings.TrimSpace(s) == ""
	}
	return false
}
