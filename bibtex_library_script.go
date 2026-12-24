/*
 *
 * Module:    bibdb_manager
 * Component:
 * - bibtex_library
 *   - bibtex_library_script
 *
 * This module implements the parser and evaluator for .script files, which
 * specify group assignment rules for BibTeX library entries.
 *
 * Creator: Henderik A. Proper (erikproper@gmail.com)
 *
 * Version of: 29.05.2026
 *
 */

package main

import (
	"fmt"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// ─── Token ─────────────────────────────────────────────────────────────────────

type stok int

const (
	stokEOF    stok = iota
	stokIdent       // bare identifier: keyword or entry type
	stokString      // "quoted string"
	stokNumber      // integer literal
	stokSemi        // ;
	stokColon       // :
	stokGT          // >
	stokGTE         // >=
	stokLT          // <
	stokLTE         // <=
	stokEQ          // = (numeric field comparison)
)

type scriptToken struct {
	kind       stok
	val        string
	line       int
	start, end int // rune offsets in the source (script_group_delete.go)
}

type scriptLexer struct {
	src     []rune
	pos     int
	line    int
	peeked  *scriptToken
	lastEnd int // the end of the last token taken (next)
}

func newScriptLexer(src string) *scriptLexer {
	return &scriptLexer{src: []rune(src), line: 1}
}

func (lx *scriptLexer) skipSpaceAndComments() {
	for lx.pos < len(lx.src) {
		ch := lx.src[lx.pos]
		if ch == '\n' {
			lx.line++
			lx.pos++
		} else if unicode.IsSpace(ch) {
			lx.pos++
		} else if ch == '#' {
			for lx.pos < len(lx.src) && lx.src[lx.pos] != '\n' {
				lx.pos++
			}
		} else {
			break
		}
	}
}

func (lx *scriptLexer) next() scriptToken {
	if lx.peeked != nil {
		t := *lx.peeked
		lx.peeked = nil
		lx.lastEnd = t.end
		return t
	}
	t := lx.scan()
	lx.lastEnd = t.end
	return t
}

func (lx *scriptLexer) peek() scriptToken {
	if lx.peeked == nil {
		t := lx.scan()
		lx.peeked = &t
	}
	return *lx.peeked
}

// scan is the next token, with its offsets.
func (lx *scriptLexer) scan() scriptToken {
	lx.skipSpaceAndComments()
	start := lx.pos
	t := lx.scanToken()
	t.start, t.end = start, lx.pos
	return t
}

func (lx *scriptLexer) scanToken() scriptToken {
	lx.skipSpaceAndComments()
	if lx.pos >= len(lx.src) {
		return scriptToken{kind: stokEOF, line: lx.line}
	}
	line := lx.line
	ch := lx.src[lx.pos]

	switch ch {
	case ';':
		lx.pos++
		return scriptToken{kind: stokSemi, line: line}
	case ':':
		lx.pos++
		return scriptToken{kind: stokColon, line: line}
	case '>':
		lx.pos++
		if lx.pos < len(lx.src) && lx.src[lx.pos] == '=' {
			lx.pos++
			return scriptToken{kind: stokGTE, val: ">=", line: line}
		}
		return scriptToken{kind: stokGT, val: ">", line: line}
	case '<':
		lx.pos++
		if lx.pos < len(lx.src) && lx.src[lx.pos] == '=' {
			lx.pos++
			return scriptToken{kind: stokLTE, val: "<=", line: line}
		}
		return scriptToken{kind: stokLT, val: "<", line: line}
	case '=':
		lx.pos++
		return scriptToken{kind: stokEQ, val: "=", line: line}
	case '"':
		lx.pos++
		var buf strings.Builder
		for lx.pos < len(lx.src) {
			c := lx.src[lx.pos]
			if c == '"' {
				lx.pos++
				break
			}
			if c == '\\' && lx.pos+1 < len(lx.src) && lx.src[lx.pos+1] == '"' {
				buf.WriteRune('"')
				lx.pos += 2
				continue
			}
			if c == '\n' {
				lx.line++
			}
			buf.WriteRune(c)
			lx.pos++
		}
		return scriptToken{kind: stokString, val: buf.String(), line: line}
	default:
		if unicode.IsDigit(ch) {
			start := lx.pos
			for lx.pos < len(lx.src) && unicode.IsDigit(lx.src[lx.pos]) {
				lx.pos++
			}
			return scriptToken{kind: stokNumber, val: string(lx.src[start:lx.pos]), line: line}
		}
		if unicode.IsLetter(ch) || ch == '_' {
			start := lx.pos
			for lx.pos < len(lx.src) {
				c := lx.src[lx.pos]
				if unicode.IsLetter(c) || unicode.IsDigit(c) || c == '-' || c == '_' {
					lx.pos++
				} else {
					break
				}
			}
			return scriptToken{kind: stokIdent, val: string(lx.src[start:lx.pos]), line: line}
		}
		lx.pos++ // skip unknown character
		t := lx.scan()
		return t
	}
}

// ─── AST ───────────────────────────────────────────────────────────────────────

type scriptStmt interface{ isStmt() }

type sBlock struct{ stmts []scriptStmt }
type sAddToGroup struct{ group string }
type sRemoveFromGroup struct{ group string }
type sIssueWarning struct{ msg string }

// Field actions (step 24): sanity rules as data. They change the entry's own fields
// (not values inherited from a crossref parent).
type sRemoveField struct{ field string }
type sMoveField struct{ from, to string }
type sSetField struct{ field, value string }

// Values of a field of several values (v30.444; keywords, a plugin's "multi" field): one
// value added or taken out, the others kept.
type sAddValue struct{ field, value string }
type sRemoveValue struct{ field, value string }
type sIf struct {
	cond   scriptCond
	then   scriptStmt
	elifs  []sElif
	else_  scriptStmt
	elseAt int // the offset of "else"
}
type sElif struct {
	cond scriptCond
	body scriptStmt
	at   int // the offset of "elif"
}

func (*sBlock) isStmt()           {}
func (*sAddToGroup) isStmt()      {}
func (*sRemoveFromGroup) isStmt() {}
func (*sIssueWarning) isStmt()    {}
func (*sIf) isStmt()              {}
func (*sRemoveField) isStmt()     {}
func (*sMoveField) isStmt()       {}
func (*sSetField) isStmt()        {}
func (*sAddValue) isStmt()        {}
func (*sRemoveValue) isStmt()     {}

type scriptCond interface{ isCond() }

type sCondAnd struct{ left, right scriptCond }
type sCondEntryType struct{ entryType string }
type sCondGroupSetAny struct {
	set     string
	negated bool
}
type sCondGroupSetMultiple struct{ set string }
type sCondInGroup struct {
	group   string
	negated bool
}
type sCondFieldIncludes struct{ field, value string }
type sCondFieldEquals struct{ field, value string }
type sCondFieldHas struct {
	field, value string
	negated      bool
}
type sCondFieldEmpty struct {
	field   string
	negated bool
}
type sCondFieldNumCmp struct {
	field, op string
	value     int
}
type sCondFieldMatches struct {
	field string
	re    *regexp.Regexp
}

func (*sCondAnd) isCond()              {}
func (*sCondEntryType) isCond()        {}
func (*sCondGroupSetAny) isCond()      {}
func (*sCondGroupSetMultiple) isCond() {}
func (*sCondInGroup) isCond()          {}
func (*sCondFieldIncludes) isCond()    {}
func (*sCondFieldEquals) isCond()      {}
func (*sCondFieldHas) isCond()         {}
func (*sCondFieldEmpty) isCond()       {}
func (*sCondFieldNumCmp) isCond()      {}
func (*sCondFieldMatches) isCond()     {}

type scriptProgram struct {
	groupsOnly   bool            // only the rules' group actions (applyGroupRules)
	keptGroups   map[string]bool // groups not to change
	groupSets    map[string][]string
	groupRefs    []tScriptSpan       // the group names in group set definitions, with their offsets
	spans        map[any]tScriptSpan // statements and conditions: their offsets in the source
	rules        []*sIf
	changes      int // group assignments added or removed during this run
	fieldChanges int // fields removed, moved or set during this run
}

// ─── Parser ─────────────────────────────────────────────────────────────────────

type scriptParser struct {
	lx     *scriptLexer
	errors []string
	spans  map[any]tScriptSpan
}

// tScriptSpan is a part of the source: [start, end) in runes; val, a group name.
type tScriptSpan struct {
	start, end int
	val        string
}

// span notes where node lies: from start to the end of the last token taken.
func (p *scriptParser) span(node any, start int) {
	if p.spans == nil {
		p.spans = map[any]tScriptSpan{}
	}
	if node != nil {
		p.spans[node] = tScriptSpan{start: start, end: p.lx.lastEnd}
	}
}

func (p *scriptParser) errorf(line int, format string, args ...any) {
	p.errors = append(p.errors, fmt.Sprintf("line %d: "+format, append([]any{line}, args...)...))
}

func (p *scriptParser) is(word string) bool {
	t := p.lx.peek()
	return t.kind == stokIdent && strings.EqualFold(t.val, word)
}

// eat consumes the next token if it matches word; reports an error and leaves
// the token unconsumed otherwise (so the caller can attempt recovery).
func (p *scriptParser) eat(word string) bool {
	if p.is(word) {
		p.lx.next()
		return true
	}
	t := p.lx.peek()
	p.errorf(t.line, "expected %q, got %q", word, t.val)
	return false
}

func (p *scriptParser) eatString() (string, bool) {
	t := p.lx.peek()
	if t.kind != stokString {
		p.errorf(t.line, "expected quoted string, got %q", t.val)
		return "", false
	}
	p.lx.next()
	return t.val, true
}

// groupRef reads a group, after "in", "of", "to" or "from": `the group "<name>"`, or a
// plugin field's value as a collection, `<prefix>:"<value>"` (v30.457; Erik, 2026-12-24:
// zotero:"Foundations of Domain Modelling/Own papers"), then field is the plugin's field.
func (p *scriptParser) groupRef() (name, field string) {
	if t := p.lx.peek(); t.kind == stokIdent && !strings.EqualFold(t.val, "the") {
		p.lx.next()
		f, ok := pluginPrefixField(t.val)
		if !ok {
			p.errorf(t.line, "%q is no plugin field's prefix (as zotero:\"…\")", t.val)
		}
		if c := p.lx.peek(); c.kind != stokColon {
			p.errorf(c.line, "expected \":\" after %q, got %q", t.val, c.val)
		} else {
			p.lx.next()
		}
		name, _ = p.eatString()
		return name, f
	}
	p.eat("the")
	p.eat("group")
	name, _ = p.eatString()
	return name, ""
}

// inGroup is the condition of being in a group, or having a plugin field's value (groupRef).
func inGroup(name, field string, negated bool) scriptCond {
	if field != "" {
		return &sCondFieldHas{field: field, value: name, negated: negated}
	}
	return &sCondInGroup{group: name, negated: negated}
}

func (p *scriptParser) optSemi() {
	if p.lx.peek().kind == stokSemi {
		p.lx.next()
	}
}

func (p *scriptParser) parseProgram() *scriptProgram {
	prog := &scriptProgram{groupSets: map[string][]string{}}
	for p.lx.peek().kind != stokEOF {
		if p.is("define") {
			p.parseDefine(prog)
		} else if p.is("if") {
			start := p.lx.peek().start
			if rule := p.parseIf(); rule != nil {
				p.span(rule, start)
				prog.rules = append(prog.rules, rule)
			}
		} else {
			p.lx.next()
		}
		p.optSemi()
	}
	prog.spans = p.spans
	return prog
}

func (p *scriptParser) parseDefine(prog *scriptProgram) {
	p.eat("define")
	p.eat("the")
	p.eat("group")
	p.eat("set")
	name, ok := p.eatString()
	if !ok {
		return
	}
	p.eat("as")
	if p.lx.peek().kind == stokColon {
		p.lx.next()
	}
	var groups []string
	for p.lx.peek().kind == stokString {
		t := p.lx.next()
		groups = append(groups, t.val)
		prog.groupRefs = append(prog.groupRefs, tScriptSpan{t.start, t.end, t.val})
	}
	prog.groupSets[name] = groups
}

func (p *scriptParser) parseIf() *sIf {
	p.eat("if")
	cond := p.parseCond()
	p.eat("then")
	then := p.parseStmt()
	if then == nil {
		return nil
	}
	node := &sIf{cond: cond, then: then}
	for p.is("elif") {
		at := p.lx.next().start
		ec := p.parseCond()
		p.eat("then")
		eb := p.parseStmt()
		node.elifs = append(node.elifs, sElif{ec, eb, at})
	}
	if p.is("else") {
		node.elseAt = p.lx.next().start
		node.else_ = p.parseStmt()
	}
	return node
}

func (p *scriptParser) parseStmt() scriptStmt {
	start := p.lx.peek().start
	s := p.parseStmtAt()
	if s != nil {
		p.span(s, start)
	}
	return s
}

func (p *scriptParser) parseStmtAt() scriptStmt {
	t := p.lx.peek()
	switch {
	case p.is("begin"):
		return p.parseBlock()
	case p.is("if"):
		return p.parseIf()
	case p.is("add"):
		return p.parseAdd()
	case p.is("remove"):
		return p.parseRemove()
	case p.is("issue"):
		return p.parseIssue()
	case p.is("move"):
		return p.parseMoveField()
	case p.is("set"):
		return p.parseSetField()
	default:
		p.errorf(t.line, "expected statement, got %q", t.val)
		p.lx.next() // consume to prevent infinite loop in block parsing
		return nil
	}
}

func (p *scriptParser) parseBlock() scriptStmt {
	p.eat("begin")
	var stmts []scriptStmt
	for !p.is("end") && p.lx.peek().kind != stokEOF {
		s := p.parseStmt()
		if s != nil {
			stmts = append(stmts, s)
		}
		p.optSemi()
	}
	p.eat("end")
	return &sBlock{stmts}
}

func (p *scriptParser) parseAdd() scriptStmt {
	p.eat("add")
	if p.lx.peek().kind == stokString {
		// add "<value>" to the <field> field
		value, _ := p.eatString()
		p.eat("to")
		p.eat("the")
		field, ok := p.eatFieldName()
		if !ok {
			return nil
		}
		return &sAddValue{field, value}
	}
	p.eat("it")
	p.eat("to")
	group, field := p.groupRef()
	if field != "" {
		return &sAddValue{field, group}
	}
	return &sAddToGroup{group}
}

func (p *scriptParser) parseRemove() scriptStmt {
	p.eat("remove")
	if p.lx.peek().kind == stokString {
		// remove "<value>" from the <field> field
		value, _ := p.eatString()
		p.eat("from")
		p.eat("the")
		field, ok := p.eatFieldName()
		if !ok {
			return nil
		}
		return &sRemoveValue{field, value}
	}
	if p.is("the") {
		// remove the <field> field
		p.lx.next()
		field, ok := p.eatFieldName()
		if !ok {
			return nil
		}
		return &sRemoveField{field}
	}
	p.eat("it")
	p.eat("from")
	group, field := p.groupRef()
	if field != "" {
		return &sRemoveValue{field, group}
	}
	return &sRemoveFromGroup{group}
}

// eatFieldName reads "<name> field" and returns the name in lower case.
func (p *scriptParser) eatFieldName() (string, bool) {
	t := p.lx.peek()
	if t.kind != stokIdent {
		p.errorf(t.line, "expected a field name, got %q", t.val)
		return "", false
	}
	p.lx.next()
	return strings.ToLower(t.val), p.eat("field")
}

// parseMoveField reads: move the <field> field to the <field> field
func (p *scriptParser) parseMoveField() scriptStmt {
	p.eat("move")
	p.eat("the")
	from, ok := p.eatFieldName()
	if !ok {
		return nil
	}
	p.eat("to")
	p.eat("the")
	to, ok := p.eatFieldName()
	if !ok {
		return nil
	}
	return &sMoveField{from, to}
}

// parseSetField reads: set the <field> field to "<value>"
func (p *scriptParser) parseSetField() scriptStmt {
	p.eat("set")
	p.eat("the")
	field, ok := p.eatFieldName()
	if !ok {
		return nil
	}
	p.eat("to")
	value, ok := p.eatString()
	if !ok {
		return nil
	}
	return &sSetField{field, value}
}

func (p *scriptParser) parseIssue() scriptStmt {
	p.eat("issue")
	p.eat("warning")
	msg, _ := p.eatString()
	return &sIssueWarning{msg}
}

func (p *scriptParser) parseCond() scriptCond {
	start := p.lx.peek().start
	left := p.parseSimpleCond()
	for p.is("and") {
		p.lx.next()
		right := p.parseSimpleCond()
		left = &sCondAnd{left, right}
		p.span(left, start)
	}
	return left
}

func (p *scriptParser) parseSimpleCond() scriptCond {
	start := p.lx.peek().start
	c := p.parseSimpleCondAt()
	if c != nil {
		p.span(c, start)
	}
	return c
}

func (p *scriptParser) parseSimpleCondAt() scriptCond {
	// Allow "is ..." as shorthand for "the entry is ..." in continuation clauses.
	if p.is("is") {
		return p.parseEntryCond()
	}
	if !p.eat("the") {
		return nil
	}
	t := p.lx.peek()
	if t.kind != stokIdent {
		p.errorf(t.line, "expected identifier after \"the\", got %q", t.val)
		return nil
	}
	if strings.EqualFold(t.val, "entry") {
		p.lx.next()
		return p.parseEntryCond()
	}
	field := strings.ToLower(p.lx.next().val)
	p.eat("field")
	return p.parseFieldCond(field)
}

func (p *scriptParser) parseEntryCond() scriptCond {
	if !p.eat("is") {
		return nil
	}
	if p.is("not") {
		p.lx.next()
		if p.is("a") {
			p.lx.next()
			p.eat("member")
			p.eat("of")
			if !p.is("a") {
				// the entry is not a member of the group "<name>" (or of <prefix>:"<value>")
				name, field := p.groupRef()
				return inGroup(name, field, true)
			}
			// the entry is not a member of a group in the group set "<name>"
			p.eat("a")
			p.eat("group")
			p.eat("in")
			p.eat("the")
			p.eat("group")
			p.eat("set")
			name, _ := p.eatString()
			return &sCondGroupSetAny{set: name, negated: true}
		}
		if p.is("in") {
			p.lx.next()
			name, field := p.groupRef()
			return inGroup(name, field, true)
		}
		t := p.lx.peek()
		p.errorf(t.line, "unexpected token after \"not\" in entry condition: %q", t.val)
		return nil
	}
	if p.is("a") {
		p.lx.next()
		p.eat("member")
		p.eat("of")
		if !p.is("a") {
			// the entry is a member of the group "<name>" (or of <prefix>:"<value>")
			name, field := p.groupRef()
			return inGroup(name, field, false)
		}
		// the entry is a member of a group in the group set "<name>"
		p.eat("a")
		p.eat("group")
		p.eat("in")
		p.eat("the")
		p.eat("group")
		p.eat("set")
		name, _ := p.eatString()
		return &sCondGroupSetAny{set: name, negated: false}
	}
	if p.is("member") {
		p.lx.next()
		p.eat("of")
		p.eat("more")
		p.eat("than")
		p.eat("one")
		p.eat("group")
		p.eat("in")
		p.eat("the")
		p.eat("group")
		p.eat("set")
		name, _ := p.eatString()
		return &sCondGroupSetMultiple{set: name}
	}
	if p.is("in") {
		p.lx.next()
		name, field := p.groupRef()
		return inGroup(name, field, false)
	}
	if p.is("of") {
		p.lx.next()
		p.eat("type")
		t := p.lx.next()
		return &sCondEntryType{entryType: strings.ToLower(t.val)}
	}
	t := p.lx.peek()
	p.errorf(t.line, "unexpected token in entry condition: %q", t.val)
	return nil
}

func (p *scriptParser) parseFieldCond(field string) scriptCond {
	if p.is("has") {
		// the <field> field has "<value>": one of its values (a field of several values)
		p.lx.next()
		val, _ := p.eatString()
		return &sCondFieldHas{field: field, value: val}
	}
	if p.is("does") {
		// the <field> field does not have "<value>"
		p.lx.next()
		p.eat("not")
		p.eat("have")
		val, _ := p.eatString()
		return &sCondFieldHas{field: field, value: val, negated: true}
	}
	if p.is("includes") {
		p.lx.next()
		val, _ := p.eatString()
		return &sCondFieldIncludes{field: field, value: val}
	}
	if p.is("equals") {
		p.lx.next()
		val, _ := p.eatString()
		return &sCondFieldEquals{field: field, value: val}
	}
	if p.is("matches") {
		// the <field> field matches "<Go regular expression>"; (?i) for any case
		line := p.lx.peek().line
		p.lx.next()
		val, _ := p.eatString()
		re, err := regexp.Compile(val)
		if err != nil {
			p.errorf(line, "bad pattern %q: %s", val, err)
			return nil
		}
		return &sCondFieldMatches{field: field, re: re}
	}
	if p.is("is") {
		p.lx.next()
		negated := false
		if p.is("not") {
			p.lx.next()
			negated = true
		}
		p.eat("empty")
		return &sCondFieldEmpty{field: field, negated: negated}
	}
	t := p.lx.peek()
	switch t.kind {
	case stokGT, stokGTE, stokLT, stokLTE, stokEQ:
		op := p.lx.next().val
		numTok := p.lx.peek()
		if numTok.kind != stokNumber {
			p.errorf(numTok.line, "expected number after %q, got %q", op, numTok.val)
			return nil
		}
		p.lx.next()
		n, _ := strconv.Atoi(numTok.val)
		return &sCondFieldNumCmp{field: field, op: op, value: n}
	default:
		p.errorf(t.line, "expected field condition operator, got %q", t.val)
		return nil
	}
}

// ─── Evaluator ─────────────────────────────────────────────────────────────────

// scriptFieldValue returns the effective value of field for key. For fields in
// BibTeXMustInheritFields (e.g. year, booktitle, editor), when the field is absent
// on the entry itself the value is fetched from the crossref parent — matching the
// library's own normalisation that removes these fields from child entries.
//
// The abstract is kept apart (abstracts.go): "the abstract field" is the entry's abstract
// (Erik, 2026-12-01: a group "missing_abstract" kept by rules).
func scriptFieldValue(l *TBibTeXLibrary, key, field string) string {
	if field == AbstractField {
		return entryAbstract(nil, key)
	}
	val := l.EntryFieldValueity(key, field)
	if val != "" || !BibTeXMustInheritFields.Contains(field) {
		return val
	}
	if crossref := l.EntryFieldValueity(key, "crossref"); crossref != "" {
		return l.EntryFieldValueity(crossref, field)
	}
	return ""
}

// scriptNameInField returns true when searchName (or any of its aliases) is
// present as one of the " and "-separated names in fieldVal.
func scriptNameInField(l *TBibTeXLibrary, fieldVal, searchName string) bool {
	canonical := searchName
	if mapped, ok := l.NameAliasToName[searchName]; ok {
		canonical = mapped
	}
	for _, name := range strings.Split(fieldVal, " and ") {
		name = strings.TrimSpace(name)
		if name == canonical {
			return true
		}
		if mapped, ok := l.NameAliasToName[name]; ok && mapped == canonical {
			return true
		}
	}
	return false
}

func scriptEvalCond(l *TBibTeXLibrary, key string, prog *scriptProgram, cond scriptCond) bool {
	if cond == nil {
		return false
	}
	switch c := cond.(type) {
	case *sCondAnd:
		return scriptEvalCond(l, key, prog, c.left) && scriptEvalCond(l, key, prog, c.right)
	case *sCondEntryType:
		return strings.ToLower(l.EntryFieldValueity(key, EntryTypeField)) == c.entryType
	case *sCondGroupSetAny:
		for _, g := range prog.groupSets[c.set] {
			if l.GroupEntries[g].Set().Contains(key) {
				return !c.negated
			}
		}
		return c.negated
	case *sCondGroupSetMultiple:
		count := 0
		for _, g := range prog.groupSets[c.set] {
			if l.GroupEntries[g].Set().Contains(key) {
				count++
				if count > 1 {
					return true
				}
			}
		}
		return false
	case *sCondInGroup:
		return l.GroupEntries[c.group].Set().Contains(key) != c.negated
	case *sCondFieldIncludes:
		val := scriptFieldValue(l, key, c.field)
		if c.field == "author" || c.field == "editor" {
			return scriptNameInField(l, val, c.value)
		}
		return strings.Contains(val, c.value)
	case *sCondFieldEquals:
		return scriptFieldValue(l, key, c.field) == c.value
	case *sCondFieldHas:
		return slices.Contains(splitFieldValues(c.field, scriptFieldValue(l, key, c.field)), c.value) != c.negated
	case *sCondFieldEmpty:
		return (scriptFieldValue(l, key, c.field) == "") != c.negated
	case *sCondFieldMatches:
		val := scriptFieldValue(l, key, c.field)
		return val != "" && c.re.MatchString(val)
	case *sCondFieldNumCmp:
		n, err := strconv.Atoi(scriptFieldValue(l, key, c.field))
		if err != nil {
			return false
		}
		switch c.op {
		case ">":
			return n > c.value
		case ">=":
			return n >= c.value
		case "<":
			return n < c.value
		case "<=":
			return n <= c.value
		case "=":
			return n == c.value
		}
	}
	return false
}

func scriptEvalStmt(l *TBibTeXLibrary, key string, prog *scriptProgram, stmt scriptStmt) {
	if stmt == nil {
		return
	}
	if prog.groupsOnly {
		switch s := stmt.(type) {
		case *sIssueWarning, *sMoveField:
			return
		case *sRemoveField: // a plugin's field is its state, as groups were: it follows at once
			if _, ok := pluginField(s.field); !ok {
				return
			}
		case *sSetField:
			if _, ok := pluginField(s.field); !ok {
				return
			}
		case *sAddValue:
			if _, ok := pluginField(s.field); !ok {
				return
			}
		case *sRemoveValue:
			if _, ok := pluginField(s.field); !ok {
				return
			}
		}
	}
	switch s := stmt.(type) {
	case *sBlock:
		for _, sub := range s.stmts {
			scriptEvalStmt(l, key, prog, sub)
		}
	case *sAddToGroup:
		if !prog.keptGroups[s.group] && !l.GroupEntries[s.group].Set().Contains(key) {
			if err := addBibGroupEntry(s.group, key); err == nil {
				l.GroupEntries.AddValueToStringSetMap(s.group, key)
				bibEntriesModified = true
				prog.changes++
				SpinnerInterrupt()
				l.Progress("Added %s to group %q", key, s.group)
			}
		}
	case *sRemoveFromGroup:
		if !prog.keptGroups[s.group] && l.GroupEntries[s.group].Set().Contains(key) {
			if err := removeBibGroupEntry(s.group, key); err == nil {
				l.GroupEntries.DeleteValueFromStringSetMap(s.group, key)
				bibEntriesModified = true
				prog.changes++
				SpinnerInterrupt()
				l.Progress("Removed %s from group %q", key, s.group)
			}
		}
	case *sIssueWarning:
		l.Warning("%s: %s", key, s.msg)
	case *sRemoveField:
		entry := loadEntryFromDb(key)
		if old := entry.Fields[s.field]; old != "" {
			scriptDeleteField(l, entry, s.field)
			prog.fieldChanges++
			SpinnerInterrupt()
			l.Progress("%s: removed %s {%s}", key, s.field, old)
		}
	case *sMoveField:
		entry := loadEntryFromDb(key)
		val := entry.Fields[s.from]
		if val == "" {
			return
		}
		switch target := entry.Fields[s.to]; {
		case target == "":
			scriptSetField(l, entry, s.to, val)
			scriptDeleteField(l, entry, s.from)
		case sameIgnoringBraces(target, val):
			scriptDeleteField(l, entry, s.from) // the target has it already ("{NATO} …")
		default:
			l.Warning("%s: cannot move %s {%s} to %s: it holds {%s}", key, s.from, val, s.to, target)
			return
		}
		prog.fieldChanges++
		SpinnerInterrupt()
		l.Progress("%s: moved %s {%s} to %s", key, s.from, val, s.to)
	case *sSetField:
		entry := loadEntryFromDb(key)
		if entry.Fields[s.field] != s.value {
			old := entry.Fields[s.field]
			scriptSetField(l, entry, s.field, s.value)
			prog.fieldChanges++
			SpinnerInterrupt()
			l.Progress("%s: set %s {%s} (was {%s})", key, s.field, s.value, old)
		}
	case *sAddValue, *sRemoveValue:
		scriptChangeValue(l, key, prog, stmt)
	case *sIf:
		if scriptEvalCond(l, key, prog, s.cond) {
			scriptEvalStmt(l, key, prog, s.then)
			return
		}
		for _, elif := range s.elifs {
			if scriptEvalCond(l, key, prog, elif.cond) {
				scriptEvalStmt(l, key, prog, elif.body)
				return
			}
		}
		if s.else_ != nil {
			scriptEvalStmt(l, key, prog, s.else_)
		}
	}
}

// scriptChangeValue adds a value to a field of several values, or takes it out.
func scriptChangeValue(l *TBibTeXLibrary, key string, prog *scriptProgram, stmt scriptStmt) {
	field, value, add := "", "", false
	switch s := stmt.(type) {
	case *sAddValue:
		field, value, add = s.field, s.value, true
	case *sRemoveValue:
		field, value = s.field, s.value
	}
	if !multiValueFields[field] {
		l.Warning("%s: %s is not a field of several values: cannot add or remove %q", key, field, value)
		return
	}
	entry := loadEntryFromDb(key)
	values := splitFieldValues(field, entry.Fields[field])
	switch has := slices.Contains(values, value); {
	case add && !has:
		values = append(values, value)
	case !add && has:
		values = slices.DeleteFunc(values, func(v string) bool { return v == value })
	default:
		return
	}
	if len(values) == 0 {
		scriptDeleteField(l, entry, field)
	} else {
		scriptSetField(l, entry, field, joinFieldValues(values))
	}
	prog.fieldChanges++
	SpinnerInterrupt()
	if add {
		l.Progress("%s: added %q to %s", key, value, field)
	} else {
		l.Progress("%s: removed %q from %s", key, value, field)
	}
}

// sameIgnoringBraces reports whether a and b are the same value apart from braces
// and case.
func sameIgnoringBraces(a, b string) bool {
	strip := strings.NewReplacer("{", "", "}", "")
	return strings.EqualFold(strip.Replace(a), strip.Replace(b))
}

// scriptSetField and scriptDeleteField change a field of an entry; variables, so the
// tests can run the evaluator without a database.
var scriptSetField = func(l *TBibTeXLibrary, entry *TBibTeXEntry, field, value string) {
	l.setEntryField(entry, field, value)
	bibEntriesModified = true
}

var scriptDeleteField = func(l *TBibTeXLibrary, entry *TBibTeXEntry, field string) {
	l.deleteEntryField(entry, field)
	bibEntriesModified = true
}

// applyGroupRules evaluates the group rules of the entry_actions script for one entry, after
// its fields changed, so that its groups follow at once (e.g. hu-add once it has reposiTUm
// status add), and so do the plugins' fields, their state (repositum_status done once it has
// its handle; v30.443). Rules that change other fields or warn wait for the check, as do the
// errors of a script that does not parse. The kept groups are those the person set in the same edit.
func (l *TBibTeXLibrary) applyGroupRules(key string, kept ...string) {
	src, err := os.ReadFile(libraryBase() + ScriptFilePath)
	if err != nil {
		return
	}
	parser := &scriptParser{lx: newScriptLexer(string(src))}
	prog := parser.parseProgram()
	if len(parser.errors) > 0 {
		return
	}
	prog.groupsOnly, prog.keptGroups = true, map[string]bool{}
	for _, group := range kept {
		prog.keptGroups[group] = true
	}
	for _, rule := range prog.rules {
		scriptEvalStmt(l, key, prog, rule)
	}
}

// ApplyScript parses the script at path and evaluates all rules against every
// entry in l.
func (l *TBibTeXLibrary) ApplyScript(path string) {
	src, err := os.ReadFile(path)
	if err != nil {
		l.Warning("Cannot read script file %s: %s", path, err)
		return
	}
	parser := &scriptParser{lx: newScriptLexer(string(src))}
	prog := parser.parseProgram()
	if len(parser.errors) > 0 {
		for _, e := range parser.errors {
			l.Warning("Script error in %s: %s", path, e)
		}
		return
	}
	total := countBibEntries()
	ticker := l.NewProgressTicker(fmt.Sprintf("Applying script %s", path), total)
	forEachBibEntryKey(func(key string) bool {
		if ticker.Step() {
			return false
		}
		for _, rule := range prog.rules {
			scriptEvalStmt(l, key, prog, rule)
		}
		return true
	})
	ticker.Done()
	if prog.changes > 0 || prog.fieldChanges > 0 {
		l.Progress("Script %s: %d group change(s), %d field change(s)", path, prog.changes, prog.fieldChanges)
	} else {
		l.Progress("Script %s: no changes", path)
	}
}
