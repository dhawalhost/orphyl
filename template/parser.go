package template

import (
	"errors"
	"fmt"
	"strings"

	"github.com/dhawalhost/orphyl/engine"
	"github.com/dhawalhost/orphyl/expr"
)

type tNode interface {
	isTemplateNode()
}

type textNode struct {
	text string
}

func (textNode) isTemplateNode() {}

type exprNode struct {
	prog   *expr.Program
	raw    bool
	source string
}

func (exprNode) isTemplateNode() {}

type slotNode struct {
	name string
	raw  bool
}

func (slotNode) isTemplateNode() {}

type ifBranch struct {
	cond       *expr.Program
	condSource string
	body       []tNode
}

type ifNode struct {
	branches []ifBranch
	elseBody []tNode
}

func (ifNode) isTemplateNode() {}

type eachNode struct {
	listProg   *expr.Program
	listSource string
	body       []tNode
	elseBody   []tNode
}

func (eachNode) isTemplateNode() {}

type tmplTokKind int

const (
	tokText tmplTokKind = iota
	tokTag
)

type tmplToken struct {
	kind     tmplTokKind
	text     string
	raw      bool
	trimLeft bool
}

func parseTemplateString(artifact, errPath, src string, lim Limits) ([]tNode, error) {
	tokens, err := tokenizeTemplate(artifact, errPath, src)
	if err != nil {
		return nil, err
	}
	nodes, stopTok, _, err := parseTemplateBlock(artifact, errPath, tokens, 0, nil, 0, lim)
	if err != nil {
		return nil, err
	}
	if stopTok != "" {
		return nil, newError(CodeTemplateSyntax, artifact, errPath, fmt.Sprintf("unexpected closing tag %q", stopTok))
	}
	return nodes, nil
}

func tokenizeTemplate(artifact, errPath, src string) ([]tmplToken, error) {
	var tokens []tmplToken
	pos := 0
	pendingTrimRight := false

	appendText := func(txt string) {
		if pendingTrimRight {
			txt = trimLeadingSpaces(txt)
			pendingTrimRight = false
		}
		if txt == "" {
			return
		}
		if len(tokens) > 0 && tokens[len(tokens)-1].kind == tokText {
			tokens[len(tokens)-1].text += txt
			return
		}
		tokens = append(tokens, tmplToken{kind: tokText, text: txt})
	}

	for pos < len(src) {
		idx := strings.Index(src[pos:], "{{")
		if idx < 0 {
			appendText(src[pos:])
			break
		}
		literal := src[pos : pos+idx]
		if pendingTrimRight {
			literal = trimLeadingSpaces(literal)
			pendingTrimRight = false
		}

		openPos := pos + idx
		isRaw := strings.HasPrefix(src[openPos:], "{{{")
		openLen := 2
		closeDelim := "}}"
		if isRaw {
			openLen = 3
			closeDelim = "}}}"
		}

		innerStart := openPos + openLen
		trimLeft := false
		if innerStart < len(src) && src[innerStart] == '-' {
			trimLeft = true
			innerStart++
		}
		if trimLeft {
			literal = trimTrailingSpaces(literal)
			if literal == "" {
				for len(tokens) > 0 && tokens[len(tokens)-1].kind == tokText {
					trimmed := trimTrailingSpaces(tokens[len(tokens)-1].text)
					if trimmed == "" {
						tokens = tokens[:len(tokens)-1]
						continue
					}
					tokens[len(tokens)-1].text = trimmed
					break
				}
			}
		}
		if literal != "" {
			appendText(literal)
		}

		if strings.HasPrefix(src[innerStart:], "!--") {
			if isRaw {
				return nil, newError(CodeTemplateSyntax, artifact, errPath, "comment tags cannot use raw triple braces")
			}
			commentStart := innerStart + 3
			relClose := strings.Index(src[commentStart:], "--}}")
			if relClose < 0 {
				return nil, newError(CodeTemplateSyntax, artifact, errPath, `unclosed template comment "--}}"`)
			}
			closeIdx := commentStart + relClose
			pendingTrimRight = closeIdx > commentStart && src[closeIdx-1] == '-'
			pos = closeIdx + len("--}}")
			continue
		}

		closeIdx, trimRight, ok := findClosingDelimiter(src, innerStart, closeDelim)
		if !ok {
			return nil, newError(CodeTemplateSyntax, artifact, errPath, fmt.Sprintf("unclosed template delimiter %q", closeDelim))
		}
		tagEnd := closeIdx
		if trimRight {
			tagEnd--
		}
		inner := strings.TrimSpace(src[innerStart:tagEnd])
		if inner == "" {
			return nil, newError(CodeTemplateSyntax, artifact, errPath, "empty template tag")
		}

		pendingTrimRight = trimRight
		tokens = append(tokens, tmplToken{
			kind:     tokTag,
			text:     inner,
			raw:      isRaw,
			trimLeft: trimLeft,
		})
		pos = closeIdx + len(closeDelim)
	}

	return tokens, nil
}

func findClosingDelimiter(src string, start int, delim string) (int, bool, bool) {
	inQuote := byte(0)
	escaped := false
	for i := start; i < len(src); i++ {
		c := src[i]
		if inQuote != 0 {
			if escaped {
				escaped = false
				continue
			}
			if c == '\\' {
				escaped = true
				continue
			}
			if c == inQuote {
				inQuote = 0
			}
			continue
		}
		if c == '"' || c == '\'' {
			inQuote = c
			continue
		}
		if strings.HasPrefix(src[i:], delim) {
			trimRight := i > start && src[i-1] == '-'
			return i, trimRight, true
		}
	}
	return 0, false, false
}

func parseTemplateBlock(artifact, errPath string, tokens []tmplToken, pos int, stopTags map[string]bool, depth int, lim Limits) ([]tNode, string, int, error) {
	if depth > lim.MaxBlockDepth {
		return nil, "", pos, newError(CodeTemplateLimitExceeded, artifact, errPath, fmt.Sprintf("template block nesting exceeds maximum depth %d", lim.MaxBlockDepth))
	}

	var nodes []tNode
	for pos < len(tokens) {
		tok := tokens[pos]
		if tok.kind == tokText {
			nodes = append(nodes, textNode{text: tok.text})
			pos++
			continue
		}

		tag := tok.text
		tagKind := classifyControlTag(tag)
		if tagKind != "" {
			if tok.raw {
				return nil, "", pos, newError(CodeTemplateSyntax, artifact, errPath, fmt.Sprintf("control tag %q cannot use raw triple braces", tag))
			}
			if stopTags[tagKind] {
				return nodes, tag, pos + 1, nil
			}
			switch tagKind {
			case "#if":
				condSrc, ok := extractDirectiveArg(tag, "#if")
				if !ok {
					return nil, "", pos, newError(CodeTemplateSyntax, artifact, errPath, "{{#if ...}} requires a condition expression")
				}
				condProg, err := parseExprForTemplate(artifact, errPath, condSrc, lim.ExprLimits)
				if err != nil {
					return nil, "", pos, err
				}
				node, nextPos, err := parseIfChain(artifact, errPath, tokens, pos+1, condSrc, condProg, depth+1, lim)
				if err != nil {
					return nil, "", pos, err
				}
				nodes = append(nodes, node)
				pos = nextPos
				continue

			case "#each":
				listSrc, ok := extractDirectiveArg(tag, "#each")
				if !ok {
					return nil, "", pos, newError(CodeTemplateSyntax, artifact, errPath, "{{#each ...}} requires an array expression")
				}
				listProg, err := parseExprForTemplate(artifact, errPath, listSrc, lim.ExprLimits)
				if err != nil {
					return nil, "", pos, err
				}
				node, nextPos, err := parseEachBlock(artifact, errPath, tokens, pos+1, listSrc, listProg, depth+1, lim)
				if err != nil {
					return nil, "", pos, err
				}
				nodes = append(nodes, node)
				pos = nextPos
				continue

			default:
				return nil, "", pos, newError(CodeTemplateSyntax, artifact, errPath, fmt.Sprintf("unexpected control tag %q", tag))
			}
		}

		if strings.HasPrefix(tag, "@") {
			slotName, ok := extractDirectiveArg(tag, "@slot")
			if !ok || strings.ContainsAny(slotName, " \t\r\n") {
				return nil, "", pos, newError(CodeTemplateSyntax, artifact, errPath, fmt.Sprintf("invalid slot directive %q; expected {{@slot <name>}}", tag))
			}
			nodes = append(nodes, slotNode{name: slotName, raw: tok.raw})
			pos++
			continue
		}

		prog, err := parseExprForTemplate(artifact, errPath, tag, lim.ExprLimits)
		if err != nil {
			return nil, "", pos, err
		}
		nodes = append(nodes, exprNode{prog: prog, raw: tok.raw, source: tag})
		pos++
	}

	if len(stopTags) > 0 {
		return nil, "", pos, newError(CodeTemplateSyntax, artifact, errPath, "unclosed template control block")
	}
	return nodes, "", pos, nil
}

func parseIfChain(artifact, errPath string, tokens []tmplToken, pos int, condSrc string, condProg *expr.Program, depth int, lim Limits) (ifNode, int, error) {
	branches := []ifBranch{{cond: condProg, condSource: condSrc}}
	var elseBody []tNode

	curBody, stopTag, nextPos, err := parseTemplateBlock(artifact, errPath, tokens, pos, map[string]bool{
		"#elseif": true,
		"#else":   true,
		"/if":     true,
	}, depth, lim)
	if err != nil {
		return ifNode{}, pos, err
	}
	branches[0].body = curBody
	pos = nextPos

	for {
		kind := classifyControlTag(stopTag)
		switch kind {
		case "/if":
			return ifNode{branches: branches, elseBody: elseBody}, pos, nil

		case "#elseif":
			nextCondSrc, ok := extractElseIfArg(stopTag)
			if !ok {
				return ifNode{}, pos, newError(CodeTemplateSyntax, artifact, errPath, "{{#elseif ...}} requires a condition expression")
			}
			nextProg, err := parseExprForTemplate(artifact, errPath, nextCondSrc, lim.ExprLimits)
			if err != nil {
				return ifNode{}, pos, err
			}
			bBody, nextStop, nextP, err := parseTemplateBlock(artifact, errPath, tokens, pos, map[string]bool{
				"#elseif": true,
				"#else":   true,
				"/if":     true,
			}, depth, lim)
			if err != nil {
				return ifNode{}, pos, err
			}
			branches = append(branches, ifBranch{cond: nextProg, condSource: nextCondSrc, body: bBody})
			stopTag = nextStop
			pos = nextP

		case "#else":
			if stopTag != "#else" {
				return ifNode{}, pos, newError(CodeTemplateSyntax, artifact, errPath, fmt.Sprintf("invalid else tag %q", stopTag))
			}
			eBody, nextStop, nextP, err := parseTemplateBlock(artifact, errPath, tokens, pos, map[string]bool{
				"/if": true,
			}, depth, lim)
			if err != nil {
				return ifNode{}, pos, err
			}
			elseBody = eBody
			stopTag = nextStop
			pos = nextP

		default:
			return ifNode{}, pos, newError(CodeTemplateSyntax, artifact, errPath, "unclosed {{#if}} block")
		}
	}
}

func parseEachBlock(artifact, errPath string, tokens []tmplToken, pos int, listSrc string, listProg *expr.Program, depth int, lim Limits) (eachNode, int, error) {
	body, stopTag, nextPos, err := parseTemplateBlock(artifact, errPath, tokens, pos, map[string]bool{
		"#else": true,
		"/each": true,
	}, depth, lim)
	if err != nil {
		return eachNode{}, pos, err
	}
	pos = nextPos

	var elseBody []tNode
	if classifyControlTag(stopTag) == "#else" {
		if stopTag != "#else" {
			return eachNode{}, pos, newError(CodeTemplateSyntax, artifact, errPath, fmt.Sprintf("invalid else tag %q", stopTag))
		}
		elseBody, stopTag, pos, err = parseTemplateBlock(artifact, errPath, tokens, pos, map[string]bool{
			"/each": true,
		}, depth, lim)
		if err != nil {
			return eachNode{}, pos, err
		}
	}
	if classifyControlTag(stopTag) != "/each" {
		return eachNode{}, pos, newError(CodeTemplateSyntax, artifact, errPath, "unclosed {{#each}} block")
	}
	return eachNode{
		listProg:   listProg,
		listSource: listSrc,
		body:       body,
		elseBody:   elseBody,
	}, pos, nil
}

func classifyControlTag(tag string) string {
	switch {
	case tag == "#if" || hasKeywordArg(tag, "#if"):
		return "#if"
	case tag == "#elseif" || hasKeywordArg(tag, "#elseif") || tag == "#else if" || hasKeywordArg(tag, "#else if"):
		return "#elseif"
	case tag == "#else" || hasKeywordArg(tag, "#else"):
		return "#else"
	case tag == "/if":
		return "/if"
	case tag == "#each" || hasKeywordArg(tag, "#each"):
		return "#each"
	case tag == "/each":
		return "/each"
	case strings.HasPrefix(tag, "#") || strings.HasPrefix(tag, "/"):
		return tag
	default:
		return ""
	}
}

func hasKeywordArg(tag, kw string) bool {
	if !strings.HasPrefix(tag, kw) || len(tag) <= len(kw) {
		return false
	}
	next := tag[len(kw)]
	return next == ' ' || next == '\t' || next == '\r' || next == '\n'
}

func extractDirectiveArg(tag, prefix string) (string, bool) {
	if !hasKeywordArg(tag, prefix) {
		return "", false
	}
	arg := strings.TrimSpace(tag[len(prefix):])
	return arg, arg != ""
}

func extractElseIfArg(tag string) (string, bool) {
	if arg, ok := extractDirectiveArg(tag, "#else if"); ok {
		return arg, true
	}
	return extractDirectiveArg(tag, "#elseif")
}

func parseExprForTemplate(artifact, errPath, src string, exprLimits expr.Limits) (*expr.Program, error) {
	prog, err := expr.ParseWithLimits(src, exprLimits)
	if err != nil {
		var engErr *engine.Error
		if errors.As(err, &engErr) {
			return nil, newError(engErr.Code, artifact, errPath, engErr.Message)
		}
		return nil, wrapError(CodeTemplateSyntax, artifact, errPath, "invalid template expression", err)
	}
	return prog, nil
}

func collectTemplateRefs(
	nodes []tNode,
	artifact, errPath string,
	hasParams bool,
	guarded map[string]bool,
	slots map[string]string,
	reqParams *[]string,
) error {
	for _, n := range nodes {
		switch cur := n.(type) {
		case slotNode:
			if _, ok := slots[cur.name]; !ok {
				return newError(CodeTemplateSlotNotFound, artifact, errPath, fmt.Sprintf("template references undefined slot %q", cur.name))
			}

		case exprNode:
			if err := validateExprParams(artifact, errPath, cur.prog, hasParams, guarded, reqParams); err != nil {
				return err
			}

		case ifNode:
			branchGuarded := guarded
			for _, br := range cur.branches {
				if err := validateExprParams(artifact, errPath, br.cond, hasParams, guarded, reqParams); err != nil {
					return err
				}
				opt := br.cond.OptionalParamPointers()
				if len(opt) > 0 {
					merged := cloneBoolSet(guarded)
					for _, ptr := range opt {
						merged[ptr] = true
					}
					branchGuarded = merged
				} else {
					branchGuarded = guarded
				}
				if err := collectTemplateRefs(br.body, artifact, errPath, hasParams, branchGuarded, slots, reqParams); err != nil {
					return err
				}
			}
			if err := collectTemplateRefs(cur.elseBody, artifact, errPath, hasParams, guarded, slots, reqParams); err != nil {
				return err
			}

		case eachNode:
			if err := validateExprParams(artifact, errPath, cur.listProg, hasParams, guarded, reqParams); err != nil {
				return err
			}
			opt := cur.listProg.OptionalParamPointers()
			bodyGuarded := guarded
			if len(opt) > 0 {
				bodyGuarded = cloneBoolSet(guarded)
				for _, ptr := range opt {
					bodyGuarded[ptr] = true
				}
			}
			if err := collectTemplateRefs(cur.body, artifact, errPath, hasParams, bodyGuarded, slots, reqParams); err != nil {
				return err
			}
			if err := collectTemplateRefs(cur.elseBody, artifact, errPath, hasParams, guarded, slots, reqParams); err != nil {
				return err
			}
		}
	}
	return nil
}

func validateExprParams(artifact, errPath string, prog *expr.Program, hasParams bool, guarded map[string]bool, reqParams *[]string) error {
	for _, ptr := range prog.ParamPointers() {
		if !hasParams {
			return newError(CodeTemplateInvalid, artifact, errPath, fmt.Sprintf("param pointer %q requires spec.parameters reference", ptr))
		}
		if err := validateNonRootPointer(artifact, errPath, ptr); err != nil {
			return err
		}
	}
	for _, ptr := range prog.RequiredParamPointers() {
		if !guarded[ptr] {
			*reqParams = append(*reqParams, ptr)
		}
	}
	return nil
}

func cloneBoolSet(src map[string]bool) map[string]bool {
	out := make(map[string]bool, len(src))
	for k, v := range src {
		out[k] = v
	}
	return out
}

func trimTrailingSpaces(s string) string {
	return strings.TrimRight(s, " \t\r\n")
}

func trimLeadingSpaces(s string) string {
	return strings.TrimLeft(s, " \t\r\n")
}
