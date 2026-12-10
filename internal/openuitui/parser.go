package openuitui

import (
	"strconv"
	"strings"
	"unicode"
)

// Parse parses a potentially incomplete (streaming) OpenUI Lang program.
// It never fails or panics on partial chunks; incomplete trailing statements
// are either gracefully closed or marked Partial so already-complete statements render.
func Parse(input string) *Program {
	prog := &Program{
		Bindings: make(map[string]Node),
		Vars:     make(map[string]Node),
	}

	cleaned := stripMarkdownFences(input)
	stmts, partial := splitStatements(cleaned)
	prog.Partial = partial

	for _, st := range stmts {
		idx := strings.IndexByte(st, '=')
		if idx <= 0 {
			continue
		}
		lhs := strings.TrimSpace(st[:idx])
		rhs := strings.TrimSpace(st[idx+1:])
		if lhs == "" || rhs == "" {
			prog.Partial = true
			continue
		}
		if !isValidIdent(lhs) {
			continue
		}
		p := &exprParser{src: rhs}
		node, ok := p.parseExpr()
		if !ok {
			prog.Partial = true
			continue
		}
		if strings.HasPrefix(lhs, "$") {
			prog.Vars[lhs] = node
		} else {
			if _, exists := prog.Bindings[lhs]; !exists {
				prog.Order = append(prog.Order, lhs)
			}
			prog.Bindings[lhs] = node
		}
	}

	// Collect unresolved references for streaming diagnostics.
	seen := make(map[string]bool)
	var walk func(n Node)
	walk = func(n Node) {
		switch n.Kind {
		case KindRef:
			if _, ok := prog.Bindings[n.Name]; !ok && !seen[n.Name] {
				seen[n.Name] = true
				prog.Unresolved = append(prog.Unresolved, n.Name)
			}
		case KindArray:
			for _, it := range n.Items {
				walk(it)
			}
		case KindObject:
			for _, v := range n.Fields {
				walk(v)
			}
		case KindCall:
			for _, a := range n.Args {
				walk(a)
			}
		case KindMember:
			if n.Target != nil {
				walk(*n.Target)
			}
		case KindIndex:
			if n.Target != nil {
				walk(*n.Target)
			}
			if n.Index != nil {
				walk(*n.Index)
			}
		case KindBinOp:
			if n.Left != nil {
				walk(*n.Left)
			}
			if n.Right != nil {
				walk(*n.Right)
			}
		}
	}
	for _, k := range prog.Order {
		walk(prog.Bindings[k])
	}

	return prog
}

func stripMarkdownFences(s string) string {
	lines := strings.Split(s, "\n")
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") {
			continue
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}

func isValidIdent(s string) bool {
	if s == "" {
		return false
	}
	start := 0
	if s[0] == '$' {
		if len(s) == 1 {
			return false
		}
		start = 1
	}
	for i := start; i < len(s); i++ {
		c := rune(s[i])
		if i == start {
			if !unicode.IsLetter(c) && c != '_' {
				return false
			}
		} else if !unicode.IsLetter(c) && !unicode.IsDigit(c) && c != '_' {
			return false
		}
	}
	return true
}

// splitStatements splits input into `lhs = rhs` statements, respecting strings and nesting.
func splitStatements(input string) ([]string, bool) {
	lines := strings.Split(input, "\n")
	var stmts []string
	var cur strings.Builder
	depthParen, depthBracket, depthBrace := 0, 0, 0
	inString := false
	escaped := false

	updateDepth := func(line string) {
		for i := 0; i < len(line); i++ {
			c := line[i]
			if inString {
				if escaped {
					escaped = false
					continue
				}
				if c == '\\' {
					escaped = true
					continue
				}
				if c == '"' {
					inString = false
				}
				continue
			}
			switch c {
			case '"':
				inString = true
			case '(':
				depthParen++
			case ')':
				if depthParen > 0 {
					depthParen--
				}
			case '[':
				depthBracket++
			case ']':
				if depthBracket > 0 {
					depthBracket--
				}
			case '{':
				depthBrace++
			case '}':
				if depthBrace > 0 {
					depthBrace--
				}
			}
		}
	}

	looksLikeAssignment := func(line string) bool {
		t := strings.TrimSpace(line)
		if t == "" || strings.HasPrefix(t, "//") || strings.HasPrefix(t, "#") {
			return false
		}
		eq := strings.IndexByte(t, '=')
		if eq <= 0 {
			return false
		}
		// Exclude ==, !=, <=, >=
		if eq+1 < len(t) && t[eq+1] == '=' {
			return false
		}
		prev := t[eq-1]
		if prev == '!' || prev == '<' || prev == '>' {
			return false
		}
		lhs := strings.TrimSpace(t[:eq])
		return isValidIdent(lhs)
	}

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" && depthParen == 0 && depthBracket == 0 && depthBrace == 0 && !inString {
			continue
		}
		if cur.Len() > 0 && depthParen == 0 && depthBracket == 0 && depthBrace == 0 && !inString && looksLikeAssignment(line) {
			stmts = append(stmts, cur.String())
			cur.Reset()
		}
		if cur.Len() > 0 {
			cur.WriteByte('\n')
		}
		cur.WriteString(line)
		updateDepth(line)
	}

	partial := inString || depthParen > 0 || depthBracket > 0 || depthBrace > 0
	if cur.Len() > 0 {
		s := cur.String()
		if !partial {
			stmts = append(stmts, s)
		} else {
			// If it's a root = Stack([... incomplete line, auto-close brackets/parens so shell renders.
			if strings.HasPrefix(strings.TrimSpace(s), "root") && !inString {
				var closed strings.Builder
				closed.WriteString(s)
				for i := 0; i < depthBracket; i++ {
					closed.WriteByte(']')
				}
				for i := 0; i < depthParen; i++ {
					closed.WriteByte(')')
				}
				for i := 0; i < depthBrace; i++ {
					closed.WriteByte('}')
				}
				stmts = append(stmts, closed.String())
			}
		}
	}
	return stmts, partial
}

type exprParser struct {
	src string
	pos int
}

func (p *exprParser) skipWS() {
	for p.pos < len(p.src) && unicode.IsSpace(rune(p.src[p.pos])) {
		p.pos++
	}
}

func (p *exprParser) parseExpr() (Node, bool) {
	return p.parseTernary()
}

func (p *exprParser) parseTernary() (Node, bool) {
	left, ok := p.parseBinary(0)
	if !ok {
		return Node{}, false
	}
	p.skipWS()
	if p.pos < len(p.src) && p.src[p.pos] == '?' {
		p.pos++
		tVal, ok1 := p.parseExpr()
		p.skipWS()
		if !ok1 || p.pos >= len(p.src) || p.src[p.pos] != ':' {
			return left, true
		}
		p.pos++
		fVal, ok2 := p.parseExpr()
		if !ok2 {
			return tVal, true
		}
		// Simple static eval for boolean literals
		if left.Kind == KindBool {
			if left.Bool {
				return tVal, true
			}
			return fVal, true
		}
		return tVal, true
	}
	return left, true
}

func (p *exprParser) parseBinary(minPrec int) (Node, bool) {
	left, ok := p.parseUnary()
	if !ok {
		return Node{}, false
	}
	for {
		p.skipWS()
		op, prec := p.peekBinOp()
		if op == "" || prec < minPrec {
			break
		}
		p.pos += len(op)
		right, ok := p.parseBinary(prec + 1)
		if !ok {
			return left, true
		}
		left = evalBinary(op, left, right)
	}
	return left, true
}

func (p *exprParser) peekBinOp() (string, int) {
	if p.pos >= len(p.src) {
		return "", 0
	}
	rem := p.src[p.pos:]
	for _, two := range []struct {
		op   string
		prec int
	}{
		{"||", 1}, {"&&", 2}, {"==", 3}, {"!=", 3}, {"<=", 4}, {">=", 4},
	} {
		if strings.HasPrefix(rem, two.op) {
			return two.op, two.prec
		}
	}
	switch rem[0] {
	case '<', '>':
		return string(rem[0]), 4
	case '+', '-':
		return string(rem[0]), 5
	case '*', '/', '%':
		return string(rem[0]), 6
	}
	return "", 0
}

func evalBinary(op string, a, b Node) Node {
	isLit := func(n Node) bool {
		return n.Kind == KindString || n.Kind == KindNumber || n.Kind == KindBool || n.Kind == KindNull
	}
	if !isLit(a) || !isLit(b) {
		l, r := a, b
		return Node{Kind: KindBinOp, Op: op, Left: &l, Right: &r}
	}
	if op == "+" && (a.Kind == KindString || b.Kind == KindString) {
		return Node{Kind: KindString, Str: nodeToString(a) + nodeToString(b)}
	}
	if a.Kind == KindNumber && b.Kind == KindNumber {
		switch op {
		case "+":
			return Node{Kind: KindNumber, Num: a.Num + b.Num}
		case "-":
			return Node{Kind: KindNumber, Num: a.Num - b.Num}
		case "*":
			return Node{Kind: KindNumber, Num: a.Num * b.Num}
		case "/":
			if b.Num != 0 {
				return Node{Kind: KindNumber, Num: a.Num / b.Num}
			}
		case "==":
			return Node{Kind: KindBool, Bool: a.Num == b.Num}
		case "!=":
			return Node{Kind: KindBool, Bool: a.Num != b.Num}
		case "<":
			return Node{Kind: KindBool, Bool: a.Num < b.Num}
		case ">":
			return Node{Kind: KindBool, Bool: a.Num > b.Num}
		case "<=":
			return Node{Kind: KindBool, Bool: a.Num <= b.Num}
		case ">=":
			return Node{Kind: KindBool, Bool: a.Num >= b.Num}
		}
	}
	if op == "==" {
		return Node{Kind: KindBool, Bool: nodeToString(a) == nodeToString(b)}
	}
	if op == "!=" {
		return Node{Kind: KindBool, Bool: nodeToString(a) != nodeToString(b)}
	}
	return a
}

func nodeToString(n Node) string {
	switch n.Kind {
	case KindString:
		return n.Str
	case KindNumber:
		if n.Num == float64(int64(n.Num)) {
			return strconv.FormatInt(int64(n.Num), 10)
		}
		return strconv.FormatFloat(n.Num, 'f', -1, 64)
	case KindBool:
		if n.Bool {
			return "true"
		}
		return "false"
	case KindNull:
		return ""
	case KindVarRef, KindRef:
		return n.Name
	}
	return ""
}

func (p *exprParser) parseUnary() (Node, bool) {
	p.skipWS()
	if p.pos < len(p.src) && p.src[p.pos] == '!' {
		p.pos++
		v, ok := p.parseUnary()
		if !ok {
			return Node{}, false
		}
		return Node{Kind: KindBool, Bool: !v.Bool}, true
	}
	if p.pos < len(p.src) && p.src[p.pos] == '-' {
		p.pos++
		v, ok := p.parseUnary()
		if !ok {
			return Node{}, false
		}
		if v.Kind == KindNumber {
			v.Num = -v.Num
		}
		return v, true
	}
	return p.parsePostfix()
}

func (p *exprParser) parsePostfix() (Node, bool) {
	node, ok := p.parsePrimary()
	if !ok {
		return Node{}, false
	}
	for {
		p.skipWS()
		if p.pos >= len(p.src) {
			break
		}
		if p.src[p.pos] == '.' {
			p.pos++
			ident := p.readIdent()
			if ident == "" {
				break
			}
			base := node
			node = Node{Kind: KindMember, Target: &base, Name: ident}
			continue
		}
		if p.src[p.pos] == '[' {
			p.pos++
			idxExpr, okIdx := p.parseExpr()
			p.skipWS()
			if p.pos < len(p.src) && p.src[p.pos] == ']' {
				p.pos++
			}
			if okIdx {
				base := node
				idx := idxExpr
				node = Node{Kind: KindIndex, Target: &base, Index: &idx}
			}
			continue
		}
		break
	}
	return node, true
}

func (p *exprParser) parsePrimary() (Node, bool) {
	p.skipWS()
	if p.pos >= len(p.src) {
		return Node{}, false
	}
	c := p.src[p.pos]
	switch c {
	case '(':
		p.pos++
		n, ok := p.parseExpr()
		p.skipWS()
		if p.pos < len(p.src) && p.src[p.pos] == ')' {
			p.pos++
		}
		return n, ok
	case '"':
		s, ok := p.parseString()
		if !ok {
			return Node{}, false
		}
		return Node{Kind: KindString, Str: s}, true
	case '[':
		return p.parseArray()
	case '{':
		return p.parseObject()
	}
	if unicode.IsDigit(rune(c)) {
		return p.parseNumber()
	}
	if c == '@' || c == '$' || unicode.IsLetter(rune(c)) || c == '_' {
		prefix := ""
		if c == '@' || c == '$' {
			prefix = string(c)
			p.pos++
		}
		ident := prefix + p.readIdent()
		if ident == "" || ident == "@" || ident == "$" {
			return Node{}, false
		}
		if ident == "true" {
			return Node{Kind: KindBool, Bool: true}, true
		}
		if ident == "false" {
			return Node{Kind: KindBool, Bool: false}, true
		}
		if ident == "null" {
			return Node{Kind: KindNull}, true
		}
		p.skipWS()
		if p.pos < len(p.src) && p.src[p.pos] == '(' {
			p.pos++
			args := p.parseArgList(')')
			return Node{Kind: KindCall, Name: ident, Args: args}, true
		}
		if strings.HasPrefix(ident, "$") {
			return Node{Kind: KindVarRef, Name: ident}, true
		}
		return Node{Kind: KindRef, Name: ident}, true
	}
	return Node{}, false
}

func (p *exprParser) readIdent() string {
	start := p.pos
	for p.pos < len(p.src) {
		r := rune(p.src[p.pos])
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' {
			p.pos++
		} else {
			break
		}
	}
	return p.src[start:p.pos]
}

func (p *exprParser) parseString() (string, bool) {
	p.pos++ // skip opening "
	var b strings.Builder
	for p.pos < len(p.src) {
		c := p.src[p.pos]
		if c == '"' {
			p.pos++
			return b.String(), true
		}
		if c == '\\' && p.pos+1 < len(p.src) {
			p.pos++
			esc := p.src[p.pos]
			p.pos++
			switch esc {
			case 'n':
				b.WriteByte('\n')
			case 't':
				b.WriteByte('\t')
			case 'r':
				b.WriteByte('\r')
			case '"':
				b.WriteByte('"')
			case '\\':
				b.WriteByte('\\')
			default:
				b.WriteByte(esc)
			}
			continue
		}
		b.WriteByte(c)
		p.pos++
	}
	return b.String(), false
}

func (p *exprParser) parseNumber() (Node, bool) {
	start := p.pos
	hasDot := false
	for p.pos < len(p.src) {
		c := p.src[p.pos]
		if unicode.IsDigit(rune(c)) {
			p.pos++
		} else if c == '.' && !hasDot {
			hasDot = true
			p.pos++
		} else {
			break
		}
	}
	num, err := strconv.ParseFloat(p.src[start:p.pos], 64)
	if err != nil {
		return Node{}, false
	}
	return Node{Kind: KindNumber, Num: num}, true
}

func (p *exprParser) parseArray() (Node, bool) {
	p.pos++ // skip [
	items := p.parseArgList(']')
	return Node{Kind: KindArray, Items: items}, true
}

func (p *exprParser) parseArgList(closer byte) []Node {
	var items []Node
	for {
		p.skipWS()
		if p.pos >= len(p.src) {
			break
		}
		if p.src[p.pos] == closer {
			p.pos++
			break
		}
		item, ok := p.parseExpr()
		if !ok {
			break
		}
		items = append(items, item)
		p.skipWS()
		if p.pos < len(p.src) && p.src[p.pos] == ',' {
			p.pos++
			continue
		}
		if p.pos < len(p.src) && p.src[p.pos] == closer {
			p.pos++
			break
		}
		break
	}
	return items
}

func (p *exprParser) parseObject() (Node, bool) {
	p.pos++ // skip {
	fields := make(map[string]Node)
	for {
		p.skipWS()
		if p.pos >= len(p.src) {
			break
		}
		if p.src[p.pos] == '}' {
			p.pos++
			break
		}
		var key string
		if p.src[p.pos] == '"' {
			k, ok := p.parseString()
			if !ok {
				break
			}
			key = k
		} else {
			key = p.readIdent()
		}
		if key == "" {
			break
		}
		p.skipWS()
		if p.pos < len(p.src) && p.src[p.pos] == ':' {
			p.pos++
		}
		val, ok := p.parseExpr()
		if !ok {
			break
		}
		fields[key] = val
		p.skipWS()
		if p.pos < len(p.src) && p.src[p.pos] == ',' {
			p.pos++
			continue
		}
		if p.pos < len(p.src) && p.src[p.pos] == '}' {
			p.pos++
			break
		}
		break
	}
	return Node{Kind: KindObject, Fields: fields}, true
}
