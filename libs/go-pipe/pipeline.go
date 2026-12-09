package gopipe

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

// runPipeline applies stages in order to coerced, schema-named records.
func runPipeline(ctx context.Context, secrets Secrets, pipeline Pipeline, rows []RawRecord) ([]RawRecord, error) {
	current := rows
	for _, stage := range pipeline.Stages {
		var err error
		current, err = runStage(ctx, secrets, stage, current)
		if err != nil {
			return nil, err
		}
	}
	return current, nil
}

func runStage(ctx context.Context, secrets Secrets, stage Stage, rows []RawRecord) ([]RawRecord, error) {
	switch stage.Type {
	case "anonymize":
		return stageAnonymize(ctx, secrets, stage, rows)
	case "filter":
		return stageFilter(stage, rows)
	case "dedupe":
		return stageDedupe(stage, rows)
	case "sort":
		return stageSort(stage, rows)
	case "derive":
		return stageDerive(stage, rows)
	case "select":
		return stageSelect(stage, rows)
	case "group":
		return stageGroup(stage, rows)
	default:
		return nil, fmt.Errorf("unknown pipeline stage %q", stage.Type)
	}
}

func stageAnonymize(ctx context.Context, secrets Secrets, stage Stage, rows []RawRecord) ([]RawRecord, error) {
	salts := map[string][]byte{}
	for i := range stage.Fields {
		f := stage.Fields[i]
		if f.Strategy == "hash" && f.KeyRef != "" {
			salt, err := secrets.Get(ctx, f.KeyRef)
			if err != nil {
				return nil, keyed(502, PipeAuthFailed, map[string]any{"reason": "anonymize salt unavailable"})
			}
			salts[f.Name] = salt
		}
	}
	tokens := map[string]int{}
	out := make([]RawRecord, 0, len(rows))
	for _, row := range rows {
		next := RawRecord{}
		for k, v := range row {
			next[k] = v
		}
		for _, f := range stage.Fields {
			value, ok := next[f.Name]
			if !ok || value == nil {
				continue
			}
			switch f.Strategy {
			case "hash":
				sum := hmac.New(sha256.New, salts[f.Name])
				sum.Write([]byte(toString(value)))
				next[f.Name] = hex.EncodeToString(sum.Sum(nil))
			case "mask":
				next[f.Name] = maskValue(value, f)
			case "generalize":
				next[f.Name] = generalizeValue(value, f.Bucket)
			case "tokenize":
				key := toString(value)
				n, found := tokens[key]
				if !found {
					n = len(tokens) + 1
					tokens[key] = n
				}
				next[f.Name] = "t" + strconv.Itoa(n)
			case "suppress":
				if f.Drop {
					delete(next, f.Name)
				} else {
					next[f.Name] = nil
				}
			}
		}
		out = append(out, next)
	}
	return out, nil
}

func maskValue(value any, f AnonymizeField) string {
	s := toString(value)
	keep := f.MaskChars
	if keep <= 0 {
		keep = 2
	}
	if f.Preserve == "domain" && strings.Contains(s, "@") {
		parts := strings.SplitN(s, "@", 2)
		name := parts[0]
		if len(name) <= keep {
			return strings.Repeat("*", len(name)) + "@" + parts[1]
		}
		return name[:keep] + strings.Repeat("*", len(name)-keep) + "@" + parts[1]
	}
	if len(s) <= keep*2 {
		return strings.Repeat("*", len(s))
	}
	return s[:keep] + strings.Repeat("*", len(s)-keep*2) + s[len(s)-keep:]
}

func generalizeValue(value any, bucket string) any {
	s := toString(value)
	switch bucket {
	case "year":
		if t, err := time.Parse(time.RFC3339, s); err == nil {
			return strconv.Itoa(t.Year())
		}
		if len(s) >= 4 {
			return s[:4]
		}
	case "month":
		if t, err := time.Parse(time.RFC3339, s); err == nil {
			return t.Format("2006-01")
		}
		if len(s) >= 7 {
			return s[:7]
		}
	case "decade":
		if len(s) >= 4 {
			return s[:3] + "0s"
		}
	case "range":
		n := numberExpr(value)
		size := 100.0
		lo := int(n/size) * int(size)
		return fmt.Sprintf("%d-%d", lo, lo+int(size)-1)
	case "prefix":
		if len(s) >= 3 {
			return s[:3]
		}
	}
	return s
}

func stageFilter(stage Stage, rows []RawRecord) ([]RawRecord, error) {
	known := map[string]bool{}
	for _, row := range rows {
		for k := range row {
			known[k] = true
		}
	}
	out := make([]RawRecord, 0, len(rows))
	for _, row := range rows {
		v, err := evalExpression(stage.Where, row, known)
		if err != nil {
			return nil, fmt.Errorf("filter: %w", err)
		}
		if truthyExpr(v) {
			out = append(out, row)
		}
	}
	return out, nil
}

func stageDedupe(stage Stage, rows []RawRecord) ([]RawRecord, error) {
	seen := map[string]bool{}
	out := make([]RawRecord, 0, len(rows))
	ordered := rows
	if stage.Keep == "last" {
		ordered = make([]RawRecord, 0, len(rows))
		for i := len(rows) - 1; i >= 0; i-- {
			ordered = append(ordered, rows[i])
		}
	}
	for _, row := range ordered {
		key := rowKey(row, stage.Key)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, row)
	}
	if stage.Keep == "last" {
		for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
			out[i], out[j] = out[j], out[i]
		}
	}
	return out, nil
}

func stageSort(stage Stage, rows []RawRecord) ([]RawRecord, error) {
	out := make([]RawRecord, len(rows))
	copy(out, rows)
	desc := strings.EqualFold(stage.Order, "desc")
	sort.SliceStable(out, func(i, j int) bool {
		for _, field := range stage.By {
			c := compareAny(out[i][field], out[j][field])
			if c == 0 {
				continue
			}
			if desc {
				return c > 0
			}
			return c < 0
		}
		return false
	})
	return out, nil
}

func stageDerive(stage Stage, rows []RawRecord) ([]RawRecord, error) {
	known := map[string]bool{}
	for _, row := range rows {
		for k := range row {
			known[k] = true
		}
	}
	out := make([]RawRecord, 0, len(rows))
	for _, row := range rows {
		next := RawRecord{}
		for k, v := range row {
			next[k] = v
		}
		v, err := evalExpression(stage.Expression, row, known)
		if err != nil {
			return nil, fmt.Errorf("derive: %w", err)
		}
		next[stage.Name] = v
		out = append(out, next)
	}
	return out, nil
}

func stageSelect(stage Stage, rows []RawRecord) ([]RawRecord, error) {
	out := make([]RawRecord, 0, len(rows))
	for _, row := range rows {
		next := RawRecord{}
		for _, field := range stage.Select {
			if v, ok := row[field]; ok {
				next[field] = v
			}
		}
		out = append(out, next)
	}
	return out, nil
}

func stageGroup(stage Stage, rows []RawRecord) ([]RawRecord, error) {
	groups := map[string][]RawRecord{}
	order := []string{}
	for _, row := range rows {
		key := rowKey(row, stage.By)
		if _, ok := groups[key]; !ok {
			order = append(order, key)
		}
		groups[key] = append(groups[key], row)
	}
	out := make([]RawRecord, 0, len(order))
	for _, key := range order {
		members := groups[key]
		row := RawRecord{}
		for _, field := range stage.By {
			if len(members) > 0 {
				row[field] = members[0][field]
			}
		}
		for _, agg := range stage.Aggregates {
			row[agg.Name] = aggregate(members, agg)
		}
		out = append(out, row)
	}
	return out, nil
}

func aggregate(rows []RawRecord, agg Aggregate) any {
	switch agg.Op {
	case "count":
		return int64(len(rows))
	case "count_distinct":
		seen := map[string]bool{}
		for _, row := range rows {
			seen[toString(row[agg.Field])] = true
		}
		return int64(len(seen))
	case "collect":
		values := make([]any, 0, len(rows))
		for _, row := range rows {
			values = append(values, row[agg.Field])
		}
		return values
	case "first":
		if len(rows) > 0 {
			return rows[0][agg.Field]
		}
	case "last":
		if len(rows) > 0 {
			return rows[len(rows)-1][agg.Field]
		}
	case "sum", "avg", "min", "max":
		if len(rows) == 0 {
			return nil
		}
		total, lo, hi := 0.0, numberExpr(rows[0][agg.Field]), numberExpr(rows[0][agg.Field])
		for _, row := range rows {
			n := numberExpr(row[agg.Field])
			total += n
			if n < lo {
				lo = n
			}
			if n > hi {
				hi = n
			}
		}
		switch agg.Op {
		case "sum":
			return total
		case "avg":
			return total / float64(len(rows))
		case "min":
			return lo
		case "max":
			return hi
		}
	}
	return nil
}

func rowKey(row RawRecord, fields FieldRef) string {
	parts := make([]string, 0, len(fields))
	for _, field := range fields {
		parts = append(parts, toString(row[field]))
	}
	return strings.Join(parts, "\x00")
}

func compareAny(a, b any) int {
	if a == nil && b == nil {
		return 0
	}
	if a == nil {
		return 1 // nulls last
	}
	if b == nil {
		return -1
	}
	if na, ok := numericAny(a); ok {
		if nb, ok := numericAny(b); ok {
			if na < nb {
				return -1
			}
			if na > nb {
				return 1
			}
			return 0
		}
	}
	sa, sb := toString(a), toString(b)
	return strings.Compare(sa, sb)
}

func numericAny(v any) (float64, bool) {
	switch t := v.(type) {
	case float64:
		return t, true
	case int:
		return float64(t), true
	case int64:
		return float64(t), true
	default:
		return 0, false
	}
}
