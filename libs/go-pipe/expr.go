package gopipe

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"
)

// A tiny, side-effect-free expression language for filter/derive stages. It
// supports literals, field references, arithmetic, comparisons, boolean logic,
// parentheses, and a fixed set of pure functions. No method calls, no I/O.

type exprToken struct {
	kind string // ident|num|str|op|lparen|rparen|comma|eof
	text string
}

type evalFunc func(map[string]any) (any, error)

type exprParser struct {
	toks  []exprToken
	pos   int
	known map[string]bool
}

func tokenizeExpr(s string) ([]exprToken, error) {
	var out []exprToken
	for i := 0; i < len(s); {
		r := rune(s[i])
		if unicode.IsSpace(r) {
			i++
			continue
		}
		if r == '"' || r == '\'' {
			quote := s[i]
			i++
			var b strings.Builder
			closed := false
			for i < len(s) {
				if s[i] == '\\' && i+1 < len(s) {
					b.WriteByte(s[i+1])
					i += 2
					continue
				}
				if s[i] == quote {
					i++
					closed = true
					break
				}
				b.WriteByte(s[i])
				i++
			}
			if !closed {
				return nil, fmt.Errorf("unterminated string")
			}
			out = append(out, exprToken{kind: "str", text: b.String()})
			continue
		}
		if unicode.IsLetter(r) || r == '_' {
			j := i + 1
			for j < len(s) && (unicode.IsLetter(rune(s[j])) || unicode.IsDigit(rune(s[j])) || s[j] == '_') {
				j++
			}
			out = append(out, exprToken{kind: "ident", text: s[i:j]})
			i = j
			continue
		}
		if unicode.IsDigit(r) || (r == '-' && i+1 < len(s) && unicode.IsDigit(rune(s[i+1]))) {
			j := i + 1
			for j < len(s) && (unicode.IsDigit(rune(s[j])) || s[j] == '.') {
				j++
			}
			out = append(out, exprToken{kind: "num", text: s[i:j]})
			i = j
			continue
		}
		if i+1 < len(s) {
			pair := s[i : i+2]
			if pair == "==" || pair == "!=" || pair == "<=" || pair == ">=" {
				out = append(out, exprToken{kind: "op", text: pair})
				i += 2
				continue
			}
		}
		switch r {
		case '+', '-', '*', '/', '<', '>':
			out = append(out, exprToken{kind: "op", text: string(r)})
			i++
		case '(':
			out = append(out, exprToken{kind: "lparen", text: "("})
			i++
		case ')':
			out = append(out, exprToken{kind: "rparen", text: ")"})
			i++
		case ',':
			out = append(out, exprToken{kind: "comma", text: ","})
			i++
		default:
			return nil, fmt.Errorf("unexpected character %q", r)
		}
	}
	out = append(out, exprToken{kind: "eof"})
	return out, nil
}

func (p *exprParser) peek() exprToken { return p.toks[p.pos] }
func (p *exprParser) next() exprToken {
	t := p.peek()
	if p.pos < len(p.toks)-1 {
		p.pos++
	}
	return t
}
func (p *exprParser) accept(text string) bool {
	if p.peek().text == text {
		p.next()
		return true
	}
	return false
}

func (p *exprParser) parse() (evalFunc, error) {
	fn, err := p.parseOr()
	if err != nil {
		return nil, err
	}
	if p.peek().kind != "eof" {
		return nil, fmt.Errorf("unexpected token %q", p.peek().text)
	}
	return fn, nil
}

func (p *exprParser) parseOr() (evalFunc, error) {
	left, err := p.parseAnd()
	if err != nil {
		return nil, err
	}
	for p.accept("or") {
		right, err := p.parseAnd()
		if err != nil {
			return nil, err
		}
		l := left
		left = func(r map[string]any) (any, error) {
			a, err := l(r)
			if err != nil {
				return nil, err
			}
			if truthyExpr(a) {
				return true, nil
			}
			b, err := right(r)
			if err != nil {
				return nil, err
			}
			return truthyExpr(b), nil
		}
	}
	return left, nil
}

func (p *exprParser) parseAnd() (evalFunc, error) {
	left, err := p.parseNot()
	if err != nil {
		return nil, err
	}
	for p.accept("and") {
		right, err := p.parseNot()
		if err != nil {
			return nil, err
		}
		l := left
		left = func(r map[string]any) (any, error) {
			a, err := l(r)
			if err != nil {
				return nil, err
			}
			if !truthyExpr(a) {
				return false, nil
			}
			b, err := right(r)
			if err != nil {
				return nil, err
			}
			return truthyExpr(b), nil
		}
	}
	return left, nil
}

func (p *exprParser) parseNot() (evalFunc, error) {
	if p.accept("not") {
		inner, err := p.parseNot()
		if err != nil {
			return nil, err
		}
		return func(r map[string]any) (any, error) {
			v, err := inner(r)
			if err != nil {
				return nil, err
			}
			return !truthyExpr(v), nil
		}, nil
	}
	return p.parseCompare()
}

func (p *exprParser) parseCompare() (evalFunc, error) {
	left, err := p.parseAdd()
	if err != nil {
		return nil, err
	}
	for p.peek().kind == "op" && isCompareOp(p.peek().text) {
		op := p.next().text
		right, err := p.parseAdd()
		if err != nil {
			return nil, err
		}
		l := left
		left = func(r map[string]any) (any, error) {
			a, err := l(r)
			if err != nil {
				return nil, err
			}
			b, err := right(r)
			if err != nil {
				return nil, err
			}
			return compareExpr(a, b, op), nil
		}
	}
	return left, nil
}

func (p *exprParser) parseAdd() (evalFunc, error) {
	left, err := p.parseMul()
	if err != nil {
		return nil, err
	}
	for p.peek().kind == "op" && (p.peek().text == "+" || p.peek().text == "-") {
		op := p.next().text
		right, err := p.parseMul()
		if err != nil {
			return nil, err
		}
		l := left
		left = func(r map[string]any) (any, error) {
			a, err := l(r)
			if err != nil {
				return nil, err
			}
			b, err := right(r)
			if err != nil {
				return nil, err
			}
			if op == "+" {
				sa, aIsString := a.(string)
				sb, bIsString := b.(string)
				if aIsString && bIsString {
					return sa + sb, nil
				}
			}
			return numberExpr(a) + numberExpr(b)*(map[bool]float64{true: -1, false: 1}[op == "-"]), nil
		}
	}
	return left, nil
}

func (p *exprParser) parseMul() (evalFunc, error) {
	left, err := p.parseUnary()
	if err != nil {
		return nil, err
	}
	for p.peek().kind == "op" && (p.peek().text == "*" || p.peek().text == "/") {
		op := p.next().text
		right, err := p.parseUnary()
		if err != nil {
			return nil, err
		}
		l := left
		left = func(r map[string]any) (any, error) {
			a, err := l(r)
			if err != nil {
				return nil, err
			}
			b, err := right(r)
			if err != nil {
				return nil, err
			}
			n := numberExpr(b)
			if op == "/" {
				if n == 0 {
					return nil, fmt.Errorf("division by zero")
				}
				return numberExpr(a) / n, nil
			}
			return numberExpr(a) * n, nil
		}
	}
	return left, nil
}

func (p *exprParser) parseUnary() (evalFunc, error) {
	if p.peek().kind == "op" && p.peek().text == "-" {
		p.next()
		inner, err := p.parseUnary()
		if err != nil {
			return nil, err
		}
		return func(r map[string]any) (any, error) {
			v, err := inner(r)
			if err != nil {
				return nil, err
			}
			return -numberExpr(v), nil
		}, nil
	}
	return p.parsePrimary()
}

func (p *exprParser) parsePrimary() (evalFunc, error) {
	t := p.next()
	switch t.kind {
	case "str":
		v := t.text
		return func(map[string]any) (any, error) { return v, nil }, nil
	case "num":
		n, err := strconv.ParseFloat(t.text, 64)
		if err != nil {
			return nil, err
		}
		return func(map[string]any) (any, error) { return n, nil }, nil
	case "lparen":
		inner, err := p.parseOr()
		if err != nil {
			return nil, err
		}
		if !p.accept(")") {
			return nil, fmt.Errorf("missing closing parenthesis")
		}
		return inner, nil
	case "ident":
		name := t.text
		if p.peek().kind == "lparen" {
			return p.parseFunction(name)
		}
		switch name {
		case "true":
			return func(map[string]any) (any, error) { return true, nil }, nil
		case "false":
			return func(map[string]any) (any, error) { return false, nil }, nil
		case "null":
			return func(map[string]any) (any, error) { return nil, nil }, nil
		}
		if p.known != nil && !p.known[name] {
			return nil, fmt.Errorf("unknown field %q", name)
		}
		return func(r map[string]any) (any, error) { return r[name], nil }, nil
	default:
		return nil, fmt.Errorf("unexpected token %q", t.text)
	}
}

func (p *exprParser) parseFunction(name string) (evalFunc, error) {
	if !knownExprFunc(name) {
		return nil, fmt.Errorf("unknown function %q", name)
	}
	p.next() // (
	var args []evalFunc
	if p.peek().kind != "rparen" {
		for {
			arg, err := p.parseOr()
			if err != nil {
				return nil, err
			}
			args = append(args, arg)
			if p.peek().kind != "comma" {
				break
			}
			p.next()
		}
	}
	if !p.accept(")") {
		return nil, fmt.Errorf("missing closing parenthesis")
	}
	return func(r map[string]any) (any, error) {
		vals := make([]any, 0, len(args))
		for _, arg := range args {
			v, err := arg(r)
			if err != nil {
				return nil, err
			}
			vals = append(vals, v)
		}
		return callExprFunc(name, vals)
	}, nil
}

func knownExprFunc(name string) bool {
	switch name {
	case "concat", "coalesce", "lower", "upper", "if":
		return true
	}
	return false
}

func callExprFunc(name string, args []any) (any, error) {
	switch name {
	case "concat":
		var b strings.Builder
		for _, v := range args {
			if s, ok := exprString(v); ok {
				b.WriteString(s)
			}
		}
		return b.String(), nil
	case "coalesce":
		for _, v := range args {
			if v != nil && v != "" {
				return v, nil
			}
		}
		return "", nil
	case "lower":
		if len(args) > 0 {
			if s, ok := exprString(args[0]); ok {
				return strings.ToLower(s), nil
			}
		}
		return "", nil
	case "upper":
		if len(args) > 0 {
			if s, ok := exprString(args[0]); ok {
				return strings.ToUpper(s), nil
			}
		}
		return "", nil
	case "if":
		if len(args) < 2 {
			return nil, fmt.Errorf("if needs at least 2 arguments")
		}
		if truthyExpr(args[0]) {
			return args[1], nil
		}
		if len(args) > 2 {
			return args[2], nil
		}
		return "", nil
	}
	return nil, fmt.Errorf("unknown function %q", name)
}

func isCompareOp(op string) bool {
	switch op {
	case "==", "!=", "<", "<=", ">", ">=":
		return true
	}
	return false
}

func truthyExpr(v any) bool {
	switch t := v.(type) {
	case nil:
		return false
	case bool:
		return t
	case float64:
		return t != 0
	case int:
		return t != 0
	case int64:
		return t != 0
	case string:
		return t != ""
	default:
		return true
	}
}

func exprString(v any) (string, bool) {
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

func numberExpr(v any) float64 {
	switch t := v.(type) {
	case float64:
		return t
	case int:
		return float64(t)
	case int64:
		return float64(t)
	case string:
		n, _ := strconv.ParseFloat(t, 64)
		return n
	case bool:
		if t {
			return 1
		}
		return 0
	default:
		return 0
	}
}

func isNumericExpr(v any) bool {
	switch v.(type) {
	case float64, int, int64:
		return true
	default:
		return false
	}
}

func compareExpr(a, b any, op string) bool {
	// Prefer numeric comparison whenever both operands are numeric — string
	// comparison would order "12" before "5".
	if !isNumericExpr(a) || !isNumericExpr(b) {
		if sa, oka := exprString(a); oka {
			if sb, okb := exprString(b); okb {
				switch op {
				case "==":
					return sa == sb
				case "!=":
					return sa != sb
				case "<":
					return sa < sb
				case "<=":
					return sa <= sb
				case ">":
					return sa > sb
				case ">=":
					return sa >= sb
				}
			}
		}
	}
	x, y := numberExpr(a), numberExpr(b)
	switch op {
	case "==":
		return x == y
	case "!=":
		return x != y
	case "<":
		return x < y
	case "<=":
		return x <= y
	case ">":
		return x > y
	case ">=":
		return x >= y
	}
	return false
}

// evalExpression parses and evaluates an expression against a record.
func evalExpression(expression string, record map[string]any, known map[string]bool) (any, error) {
	toks, err := tokenizeExpr(expression)
	if err != nil {
		return nil, err
	}
	p := &exprParser{toks: toks, known: known}
	fn, err := p.parse()
	if err != nil {
		return nil, err
	}
	return fn(record)
}

func validateExpression(expression string, known map[string]bool) error {
	toks, err := tokenizeExpr(expression)
	if err != nil {
		return err
	}
	p := &exprParser{toks: toks, known: known}
	_, err = p.parse()
	return err
}
