package expr

import (
	"encoding/json"
	"fmt"
	"math/big"
	"regexp"
	"strings"
	"unicode"
)

type tokenKind int

const (
	tokEOF tokenKind = iota
	tokNumber
	tokString
	tokIdent
	tokLParen
	tokRParen
	tokLBracket
	tokRBracket
	tokComma
	tokQuestion
	tokColon
	tokPlus
	tokMinus
	tokMul
	tokDiv
	tokMod
	tokBang
	tokLT
	tokLTE
	tokGT
	tokGTE
	tokEQ
	tokNEQ
	tokAnd
	tokOr
)

type token struct {
	kind tokenKind
	val  string
	pos  int
}

type node interface {
	isNode()
}

type literalNode struct {
	val any
}

func (*literalNode) isNode() {}

type arrayNode struct {
	elems []node
}

func (*arrayNode) isNode() {}

type unaryNode struct {
	op   tokenKind
	expr node
}

func (*unaryNode) isNode() {}

type binaryNode struct {
	op    tokenKind
	left  node
	right node
}

func (*binaryNode) isNode() {}

type ternaryNode struct {
	cond     node
	thenExpr node
	elseExpr node
}

func (*ternaryNode) isNode() {}

type callNode struct {
	name string
	args []node
}

func (*callNode) isNode() {}

// Parse lexes, parses, and statically validates src into a reusable *Program.
func Parse(src string) (*Program, error) {
	if strings.TrimSpace(src) == "" {
		return nil, newError(CodeExprSyntax, "", "expression cannot be empty")
	}
	tokens, err := tokenize(src)
	if err != nil {
		return nil, err
	}
	p := &parser{tokens: tokens}
	root, err := p.parseTernary()
	if err != nil {
		return nil, err
	}
	if tok := p.peek(); tok.kind != tokEOF {
		return nil, newError(CodeExprSyntax, "", fmt.Sprintf("unexpected trailing token %q at position %d", tok.val, tok.pos))
	}
	if err := validateStaticAST(root); err != nil {
		return nil, err
	}
	return &Program{source: src, root: root}, nil
}

func tokenize(src string) ([]token, error) {
	var tokens []token
	i := 0
	n := len(src)

	for i < n {
		ch := src[i]
		if ch == ' ' || ch == '\t' || ch == '\r' || ch == '\n' {
			i++
			continue
		}

		// Two-character operators first
		if i+1 < n {
			two := src[i : i+2]
			switch two {
			case "&&":
				tokens = append(tokens, token{kind: tokAnd, val: two, pos: i})
				i += 2
				continue
			case "||":
				tokens = append(tokens, token{kind: tokOr, val: two, pos: i})
				i += 2
				continue
			case "==":
				tokens = append(tokens, token{kind: tokEQ, val: two, pos: i})
				i += 2
				continue
			case "!=":
				tokens = append(tokens, token{kind: tokNEQ, val: two, pos: i})
				i += 2
				continue
			case "<=":
				tokens = append(tokens, token{kind: tokLTE, val: two, pos: i})
				i += 2
				continue
			case ">=":
				tokens = append(tokens, token{kind: tokGTE, val: two, pos: i})
				i += 2
				continue
			}
		}

		// Single-character operators and punctuation
		switch ch {
		case '(':
			tokens = append(tokens, token{kind: tokLParen, val: "(", pos: i})
			i++
			continue
		case ')':
			tokens = append(tokens, token{kind: tokRParen, val: ")", pos: i})
			i++
			continue
		case '[':
			tokens = append(tokens, token{kind: tokLBracket, val: "[", pos: i})
			i++
			continue
		case ']':
			tokens = append(tokens, token{kind: tokRBracket, val: "]", pos: i})
			i++
			continue
		case ',':
			tokens = append(tokens, token{kind: tokComma, val: ",", pos: i})
			i++
			continue
		case '?':
			tokens = append(tokens, token{kind: tokQuestion, val: "?", pos: i})
			i++
			continue
		case ':':
			tokens = append(tokens, token{kind: tokColon, val: ":", pos: i})
			i++
			continue
		case '+':
			tokens = append(tokens, token{kind: tokPlus, val: "+", pos: i})
			i++
			continue
		case '-':
			tokens = append(tokens, token{kind: tokMinus, val: "-", pos: i})
			i++
			continue
		case '*':
			tokens = append(tokens, token{kind: tokMul, val: "*", pos: i})
			i++
			continue
		case '/':
			tokens = append(tokens, token{kind: tokDiv, val: "/", pos: i})
			i++
			continue
		case '%':
			tokens = append(tokens, token{kind: tokMod, val: "%", pos: i})
			i++
			continue
		case '!':
			tokens = append(tokens, token{kind: tokBang, val: "!", pos: i})
			i++
			continue
		case '<':
			tokens = append(tokens, token{kind: tokLT, val: "<", pos: i})
			i++
			continue
		case '>':
			tokens = append(tokens, token{kind: tokGT, val: ">", pos: i})
			i++
			continue
		case '"', '\'':
			str, nextIdx, err := scanString(src, i)
			if err != nil {
				return nil, err
			}
			tokens = append(tokens, token{kind: tokString, val: str, pos: i})
			i = nextIdx
			continue
		}

		// Numbers
		if ch >= '0' && ch <= '9' {
			start := i
			for i < n && src[i] >= '0' && src[i] <= '9' {
				i++
			}
			if i < n && src[i] == '.' {
				if i+1 >= n || src[i+1] < '0' || src[i+1] > '9' {
					return nil, newError(CodeExprSyntax, "", fmt.Sprintf("malformed decimal literal at position %d", start))
				}
				i++
				for i < n && src[i] >= '0' && src[i] <= '9' {
					i++
				}
			}
			if i < n && (src[i] == 'e' || src[i] == 'E') {
				i++
				if i < n && (src[i] == '+' || src[i] == '-') {
					i++
				}
				if i >= n || src[i] < '0' || src[i] > '9' {
					return nil, newError(CodeExprSyntax, "", fmt.Sprintf("malformed exponent in number at position %d", start))
				}
				for i < n && src[i] >= '0' && src[i] <= '9' {
					i++
				}
			}
			numStr := src[start:i]
			if _, ok := new(big.Rat).SetString(numStr); !ok {
				return nil, newError(CodeExprSyntax, "", fmt.Sprintf("invalid numeric literal %q at position %d", numStr, start))
			}
			tokens = append(tokens, token{kind: tokNumber, val: numStr, pos: start})
			continue
		}

		// Identifiers & keywords
		if isIdentStart(rune(ch)) {
			start := i
			i++
			for i < n && isIdentPart(rune(src[i])) {
				i++
			}
			tokens = append(tokens, token{kind: tokIdent, val: src[start:i], pos: start})
			continue
		}

		return nil, newError(CodeExprSyntax, "", fmt.Sprintf("unexpected character %q at position %d", ch, i))
	}

	tokens = append(tokens, token{kind: tokEOF, pos: n})
	return tokens, nil
}

func scanString(src string, start int) (string, int, error) {
	quote := src[start]
	i := start + 1
	var b strings.Builder
	for i < len(src) {
		ch := src[i]
		if ch == quote {
			return b.String(), i + 1, nil
		}
		if ch == '\\' {
			i++
			if i >= len(src) {
				return "", 0, newError(CodeExprSyntax, "", fmt.Sprintf("unterminated escape sequence at position %d", start))
			}
			esc := src[i]
			switch esc {
			case 'n':
				b.WriteByte('\n')
			case 't':
				b.WriteByte('\t')
			case 'r':
				b.WriteByte('\r')
			case '\\':
				b.WriteByte('\\')
			case '"':
				b.WriteByte('"')
			case '\'':
				b.WriteByte('\'')
			default:
				return "", 0, newError(CodeExprSyntax, "", fmt.Sprintf("invalid escape sequence \\%c at position %d", esc, i-1))
			}
			i++
			continue
		}
		b.WriteByte(ch)
		i++
	}
	return "", 0, newError(CodeExprSyntax, "", fmt.Sprintf("unterminated string literal starting at position %d", start))
}

func isIdentStart(r rune) bool {
	return r == '_' || unicode.IsLetter(r)
}

func isIdentPart(r rune) bool {
	return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r)
}

type parser struct {
	tokens []token
	idx    int
}

func (p *parser) peek() token {
	if p.idx >= len(p.tokens) {
		return token{kind: tokEOF}
	}
	return p.tokens[p.idx]
}

func (p *parser) next() token {
	tok := p.peek()
	if p.idx < len(p.tokens) {
		p.idx++
	}
	return tok
}

func (p *parser) parseTernary() (node, error) {
	cond, err := p.parseOr()
	if err != nil {
		return nil, err
	}
	if p.peek().kind != tokQuestion {
		return cond, nil
	}
	p.next()
	thenExpr, err := p.parseTernary()
	if err != nil {
		return nil, err
	}
	if p.peek().kind != tokColon {
		return nil, newError(CodeExprSyntax, "", fmt.Sprintf("expected ':' in ternary expression at position %d", p.peek().pos))
	}
	p.next()
	elseExpr, err := p.parseTernary()
	if err != nil {
		return nil, err
	}
	return &ternaryNode{cond: cond, thenExpr: thenExpr, elseExpr: elseExpr}, nil
}

func (p *parser) parseOr() (node, error) {
	left, err := p.parseAnd()
	if err != nil {
		return nil, err
	}
	for p.peek().kind == tokOr {
		op := p.next().kind
		right, err := p.parseAnd()
		if err != nil {
			return nil, err
		}
		left = &binaryNode{op: op, left: left, right: right}
	}
	return left, nil
}

func (p *parser) parseAnd() (node, error) {
	left, err := p.parseEquality()
	if err != nil {
		return nil, err
	}
	for p.peek().kind == tokAnd {
		op := p.next().kind
		right, err := p.parseEquality()
		if err != nil {
			return nil, err
		}
		left = &binaryNode{op: op, left: left, right: right}
	}
	return left, nil
}

func (p *parser) parseEquality() (node, error) {
	left, err := p.parseComparison()
	if err != nil {
		return nil, err
	}
	for p.peek().kind == tokEQ || p.peek().kind == tokNEQ {
		op := p.next().kind
		right, err := p.parseComparison()
		if err != nil {
			return nil, err
		}
		left = &binaryNode{op: op, left: left, right: right}
	}
	return left, nil
}

func (p *parser) parseComparison() (node, error) {
	left, err := p.parseAdditive()
	if err != nil {
		return nil, err
	}
	for {
		k := p.peek().kind
		if k != tokLT && k != tokLTE && k != tokGT && k != tokGTE {
			break
		}
		op := p.next().kind
		right, err := p.parseAdditive()
		if err != nil {
			return nil, err
		}
		left = &binaryNode{op: op, left: left, right: right}
	}
	return left, nil
}

func (p *parser) parseAdditive() (node, error) {
	left, err := p.parseMultiplicative()
	if err != nil {
		return nil, err
	}
	for p.peek().kind == tokPlus || p.peek().kind == tokMinus {
		op := p.next().kind
		right, err := p.parseMultiplicative()
		if err != nil {
			return nil, err
		}
		left = &binaryNode{op: op, left: left, right: right}
	}
	return left, nil
}

func (p *parser) parseMultiplicative() (node, error) {
	left, err := p.parseUnary()
	if err != nil {
		return nil, err
	}
	for {
		k := p.peek().kind
		if k != tokMul && k != tokDiv && k != tokMod {
			break
		}
		op := p.next().kind
		right, err := p.parseUnary()
		if err != nil {
			return nil, err
		}
		left = &binaryNode{op: op, left: left, right: right}
	}
	return left, nil
}

func (p *parser) parseUnary() (node, error) {
	if p.peek().kind == tokBang || p.peek().kind == tokMinus {
		op := p.next().kind
		sub, err := p.parseUnary()
		if err != nil {
			return nil, err
		}
		return &unaryNode{op: op, expr: sub}, nil
	}
	return p.parsePrimary()
}

func (p *parser) parsePrimary() (node, error) {
	tok := p.next()
	switch tok.kind {
	case tokNumber:
		return &literalNode{val: json.Number(tok.val)}, nil
	case tokString:
		return &literalNode{val: tok.val}, nil
	case tokLParen:
		inner, err := p.parseTernary()
		if err != nil {
			return nil, err
		}
		if p.peek().kind != tokRParen {
			return nil, newError(CodeExprSyntax, "", fmt.Sprintf("expected ')' at position %d", p.peek().pos))
		}
		p.next()
		return inner, nil
	case tokLBracket:
		var elems []node
		if p.peek().kind != tokRBracket {
			for {
				el, err := p.parseTernary()
				if err != nil {
					return nil, err
				}
				elems = append(elems, el)
				if p.peek().kind == tokComma {
					p.next()
					continue
				}
				break
			}
		}
		if p.peek().kind != tokRBracket {
			return nil, newError(CodeExprSyntax, "", fmt.Sprintf("expected ']' at position %d", p.peek().pos))
		}
		p.next()
		return &arrayNode{elems: elems}, nil
	case tokIdent:
		switch tok.val {
		case "true":
			return &literalNode{val: true}, nil
		case "false":
			return &literalNode{val: false}, nil
		case "null":
			return &literalNode{val: nil}, nil
		}
		if p.peek().kind != tokLParen {
			return nil, newError(CodeExprSyntax, "", fmt.Sprintf("unexpected bare identifier %q at position %d; use input(\"/...\") or param(\"/...\")", tok.val, tok.pos))
		}
		p.next() // consume '('
		var args []node
		if p.peek().kind != tokRParen {
			for {
				arg, err := p.parseTernary()
				if err != nil {
					return nil, err
				}
				args = append(args, arg)
				if p.peek().kind == tokComma {
					p.next()
					continue
				}
				break
			}
		}
		if p.peek().kind != tokRParen {
			return nil, newError(CodeExprSyntax, "", fmt.Sprintf("expected ')' after arguments to %s at position %d", tok.val, p.peek().pos))
		}
		p.next()
		return &callNode{name: tok.val, args: args}, nil
	case tokEOF:
		return nil, newError(CodeExprSyntax, "", fmt.Sprintf("unexpected end of expression at position %d", tok.pos))
	default:
		return nil, newError(CodeExprSyntax, "", fmt.Sprintf("unexpected token %q at position %d", tok.val, tok.pos))
	}
}

func validateStaticAST(n node) error {
	switch cur := n.(type) {
	case *arrayNode:
		for _, el := range cur.elems {
			if err := validateStaticAST(el); err != nil {
				return err
			}
		}
	case *unaryNode:
		return validateStaticAST(cur.expr)
	case *binaryNode:
		if err := validateStaticAST(cur.left); err != nil {
			return err
		}
		return validateStaticAST(cur.right)
	case *ternaryNode:
		if err := validateStaticAST(cur.cond); err != nil {
			return err
		}
		if err := validateStaticAST(cur.thenExpr); err != nil {
			return err
		}
		return validateStaticAST(cur.elseExpr)
	case *callNode:
		if cur.name == "matches" && len(cur.args) == 2 {
			if lit, ok := cur.args[1].(*literalNode); ok {
				if pat, isStr := lit.val.(string); isStr {
					if _, err := regexp.Compile(pat); err != nil {
						return wrapError(CodeExprSyntax, "", fmt.Sprintf("invalid regex %q in matches()", pat), err)
					}
				}
			}
		}
		for _, arg := range cur.args {
			if err := validateStaticAST(arg); err != nil {
				return err
			}
		}
	}
	return nil
}

func collectParamPointers(n node, required, optional map[string]bool) {
	switch cur := n.(type) {
	case *arrayNode:
		for _, el := range cur.elems {
			collectParamPointers(el, required, optional)
		}
	case *unaryNode:
		collectParamPointers(cur.expr, required, optional)
	case *binaryNode:
		collectParamPointers(cur.left, required, optional)
		collectParamPointers(cur.right, required, optional)
	case *ternaryNode:
		collectParamPointers(cur.cond, required, optional)
		collectParamPointers(cur.thenExpr, required, optional)
		collectParamPointers(cur.elseExpr, required, optional)
	case *callNode:
		if (cur.name == "param" || cur.name == "has_param") && len(cur.args) >= 1 {
			if lit, ok := cur.args[0].(*literalNode); ok {
				if ptr, isStr := lit.val.(string); isStr {
					if cur.name == "has_param" {
						optional[ptr] = true
					} else {
						required[ptr] = true
					}
				}
			}
		}
		for _, arg := range cur.args {
			collectParamPointers(arg, required, optional)
		}
	}
}
