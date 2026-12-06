/*
 *
 * Module:    bibdb_manager
 * Component:
 * - bibtex_library
 *   - script_group_delete
 *
 * A group deleted, and the rules cleaned of it (Erik, 2026-12-06: there was no way to
 * delete a group; its use in the rules must go too). A group exists by its members
 * (bib_groups), so -delete_group <group> takes every entry out of it, and rewrites the
 * rules (entry_actions) so that they no longer mention it; else the next run of the
 * entry actions would fill it again.
 *
 * The rules are rewritten in place, not printed afresh: only the parts that change are
 * replaced, so their layout and comments stay. With the group gone:
 * - "add it to the group G" and "remove it from the group G" go;
 * - "the entry is a member of the group G" is false: a branch with it goes (an if whose
 *   branches all go, goes; its else stays, as the statement itself);
 * - "the entry is not a member of the group G" is true: it goes from its condition (a
 *   condition of only that: its branch always runs, and the branches after it go);
 * - G goes from the group sets that list it.
 * A branch whose statements all went keeps "begin end". The new rules are parsed again
 * and must parse and not mention G, or nothing is changed. The old rules are kept as
 * entry_actions.bak-<date>-<time>.
 *
 * Creator: Henderik A. Proper (e.proper@acm.org), Luxembourg, in collaboration with Claude.ai
 *
 * Version of: 06.12.2026
 *
 */

package main

import (
	"fmt"
	"os"
	"sort"
	"strings"
	"time"
)

// tGroupDelete rewrites a script without one group.
type tGroupDelete struct {
	src     []rune
	prog    *scriptProgram
	group   string
	changes []string // what changed, by line
}

type tScriptEdit struct {
	start, end int
	text       string
}

func (d *tGroupDelete) text(sp tScriptSpan) string { return string(d.src[sp.start:sp.end]) }

func (d *tGroupDelete) line(at int) int {
	return strings.Count(string(d.src[:at]), "\n") + 1
}

func (d *tGroupDelete) note(at int, format string, args ...any) {
	d.changes = append(d.changes, fmt.Sprintf("line %d: ", d.line(at))+fmt.Sprintf(format, args...))
}

// splice is the text of sp with the edits (inside it) made.
func (d *tGroupDelete) splice(sp tScriptSpan, edits []tScriptEdit) string {
	sort.Slice(edits, func(i, j int) bool { return edits[i].start < edits[j].start })
	var b strings.Builder
	at := sp.start
	for _, e := range edits {
		b.WriteString(string(d.src[at:e.start]))
		b.WriteString(e.text)
		at = e.end
	}
	b.WriteString(string(d.src[at:sp.end]))
	return b.String()
}

// removal widens sp to what goes with a statement taken out: a ";" after it, and its
// line when nothing else is on it.
func (d *tGroupDelete) removal(sp tScriptSpan) tScriptSpan {
	isBlank := func(r rune) bool { return r == ' ' || r == '\t' }
	end := sp.end
	for end < len(d.src) && isBlank(d.src[end]) {
		end++
	}
	if end < len(d.src) && d.src[end] == ';' {
		end++
	} else {
		end = sp.end
	}
	start := sp.start
	for start > 0 && isBlank(d.src[start-1]) {
		start--
	}
	e := end
	for e < len(d.src) && isBlank(d.src[e]) {
		e++
	}
	if (start == 0 || d.src[start-1] == '\n') && (e == len(d.src) || d.src[e] == '\n') {
		if e < len(d.src) {
			e++
		}
		return tScriptSpan{start: start, end: e}
	}
	for end < len(d.src) && isBlank(d.src[end]) { // mid-line: the blanks after it go too
		end++
	}
	return tScriptSpan{start: sp.start, end: end}
}

// tCondValue is a condition without the group: known (true or false), or the text left.
type tCondValue struct {
	known, value bool
	text         string
}

func (d *tGroupDelete) conjuncts(c scriptCond) []scriptCond {
	if a, ok := c.(*sCondAnd); ok {
		return append(d.conjuncts(a.left), a.right)
	}
	return []scriptCond{c}
}

func (d *tGroupDelete) cond(c scriptCond) tCondValue {
	switch c := c.(type) {
	case *sCondInGroup:
		if c.group == d.group {
			return tCondValue{known: true, value: c.negated}
		}
	case *sCondAnd:
		parts := d.conjuncts(c)
		var kept []int
		for i, p := range parts {
			v := d.cond(p)
			if v.known && !v.value {
				return tCondValue{known: true, value: false}
			}
			if !v.known {
				kept = append(kept, i)
			}
		}
		if len(kept) == 0 {
			return tCondValue{known: true, value: true}
		}
		if len(kept) == len(parts) {
			return tCondValue{text: d.text(d.prog.spans[c])}
		}
		var b strings.Builder
		for n, i := range kept {
			if n > 0 { // the separator before it as written (" and\n   ")
				b.WriteString(string(d.src[d.prog.spans[parts[i-1]].end:d.prog.spans[parts[i]].start]))
			}
			b.WriteString(d.text(d.prog.spans[parts[i]]))
		}
		return tCondValue{text: b.String()}
	}
	return tCondValue{text: d.text(d.prog.spans[c])}
}

// stmt is s without the group: its text, or removed; changed tells whether it differs.
func (d *tGroupDelete) stmt(s scriptStmt) (text string, removed, changed bool) {
	sp := d.prog.spans[s]
	switch s := s.(type) {
	case *sAddToGroup:
		if s.group == d.group {
			d.note(sp.start, "%q: dropped", d.text(sp))
			return "", true, true
		}
	case *sRemoveFromGroup:
		if s.group == d.group {
			d.note(sp.start, "%q: dropped", d.text(sp))
			return "", true, true
		}
	case *sBlock:
		var edits []tScriptEdit
		left := 0
		for _, c := range s.stmts {
			t, rm, ch := d.stmt(c)
			switch {
			case rm:
				r := d.removal(d.prog.spans[c])
				edits = append(edits, tScriptEdit{r.start, r.end, ""})
			case ch:
				cs := d.prog.spans[c]
				edits = append(edits, tScriptEdit{cs.start, cs.end, t})
				left++
			default:
				left++
			}
		}
		if len(edits) == 0 {
			break
		}
		if left == 0 {
			return "", true, true
		}
		return d.splice(sp, edits), false, true
	case *sIf:
		return d.ifStmt(s, sp)
	}
	return d.text(sp), false, false
}

type tBranch struct {
	kwStart, kwLen int
	cond           scriptCond
	body           scriptStmt
}

func (d *tGroupDelete) ifStmt(s *sIf, sp tScriptSpan) (string, bool, bool) {
	branches := []tBranch{{sp.start, 2, s.cond, s.then}}
	for _, e := range s.elifs {
		branches = append(branches, tBranch{e.at, 4, e.cond, e.body})
	}
	type tKept struct {
		i          int // its place among the branches
		b          tBranch
		cond, body string
		empty      bool // its statements all went
	}
	var kept []tKept
	changed := false
	elseText, hasElse, elseFrom := "", false, -1 // elseFrom: the branch that became the else (-1: the else itself)
	stopped := false
	for i, b := range branches {
		v := d.cond(b.cond)
		cs := d.prog.spans[b.cond]
		if v.known && !v.value {
			d.note(b.kwStart, "a branch whose condition needs the group: dropped")
			changed = true
			continue
		}
		body, rm, ch := d.stmt(b.body)
		if rm {
			body = "begin end"
		}
		changed = changed || ch || rm
		if v.known { // always true: this branch is all that runs from here
			d.note(b.kwStart, "a condition that only asked the entry not to be in the group: it always holds")
			changed = true
			if !rm {
				elseText, hasElse, elseFrom = body, true, i
			}
			stopped = true
			break
		}
		if v.text != d.text(cs) {
			d.note(cs.start, "the condition without the group")
			changed = true
		}
		kept = append(kept, tKept{i, b, v.text, body, rm})
	}
	if !stopped && s.else_ != nil {
		t, rm, ch := d.stmt(s.else_)
		changed = changed || ch || rm
		if !rm {
			elseText, hasElse = t, true
		}
	}
	if !changed {
		return d.text(sp), false, false
	}
	if !hasElse { // empty branches at the end, with no else after them: nothing to keep apart
		for len(kept) > 0 && kept[len(kept)-1].empty {
			kept = kept[:len(kept)-1]
		}
	}
	if len(kept) == 0 {
		if !hasElse {
			return "", true, true
		}
		return elseText, false, true
	}
	// before is the text between branch i and the one before it, as written (a line
	// break and indentation before "elif").
	before := func(at, i int) string { return string(d.src[d.prog.spans[branches[i-1].body].end:at]) }
	var b strings.Builder
	for n, k := range kept {
		cs, bs := d.prog.spans[k.b.cond], d.prog.spans[k.b.body]
		if n > 0 {
			b.WriteString(before(k.b.kwStart, k.i))
			b.WriteString("elif")
		} else {
			b.WriteString("if")
		}
		b.WriteString(string(d.src[k.b.kwStart+k.b.kwLen : cs.start]))
		b.WriteString(k.cond)
		b.WriteString(string(d.src[cs.end:bs.start]))
		b.WriteString(k.body)
	}
	if hasElse {
		if elseFrom < 0 {
			es := d.prog.spans[s.else_]
			b.WriteString(before(s.elseAt, len(branches)))
			b.WriteString(string(d.src[s.elseAt:es.start]))
		} else {
			b.WriteString(before(branches[elseFrom].kwStart, elseFrom))
			b.WriteString("else ")
		}
		b.WriteString(elseText)
	}
	return b.String(), false, true
}

// scriptWithoutGroup is the script src without group (see the head of this file), and
// what changed. An error: the script does not parse, or the result is not right.
func scriptWithoutGroup(src, group string) (string, []string, error) {
	parser := &scriptParser{lx: newScriptLexer(src)}
	prog := parser.parseProgram()
	if len(parser.errors) > 0 {
		return "", nil, fmt.Errorf("the rules do not parse: %s", strings.Join(parser.errors, "; "))
	}
	d := &tGroupDelete{src: []rune(src), prog: prog, group: group}
	var edits []tScriptEdit
	for _, r := range prog.groupRefs {
		if r.val != group {
			continue
		}
		start, end := r.start, r.end
		for start > 0 && (d.src[start-1] == ' ' || d.src[start-1] == '\t') {
			start--
		}
		if start == 0 || d.src[start-1] == '\n' { // first on its line: keep the indentation, take the blanks after it
			start = r.start
			for end < len(d.src) && (d.src[end] == ' ' || d.src[end] == '\t') {
				end++
			}
		}
		edits = append(edits, tScriptEdit{start, end, ""})
		d.note(r.start, "%q taken out of a group set", group)
	}
	for _, rule := range prog.rules {
		t, rm, ch := d.stmt(rule)
		switch {
		case rm:
			r := d.removal(prog.spans[rule])
			edits = append(edits, tScriptEdit{r.start, r.end, ""})
		case ch:
			sp := prog.spans[rule]
			edits = append(edits, tScriptEdit{sp.start, sp.end, t})
		}
	}
	if len(edits) == 0 {
		return src, nil, nil
	}
	out := d.splice(tScriptSpan{start: 0, end: len(d.src)}, edits)
	if strings.HasSuffix(src, "\n") { // a last rule dropped: no blank lines left at the end
		out = strings.TrimRight(out, " \t\n") + "\n"
	}
	check := &scriptParser{lx: newScriptLexer(out)}
	again := check.parseProgram()
	if len(check.errors) > 0 {
		return "", nil, fmt.Errorf("the rules without %q would not parse (nothing changed): %s", group, strings.Join(check.errors, "; "))
	}
	if scriptMentionsGroup(again, group) {
		return "", nil, fmt.Errorf("the rules without %q would still mention it (nothing changed)", group)
	}
	return out, d.changes, nil
}

// scriptMentionsGroup tells whether a parsed script mentions group.
func scriptMentionsGroup(prog *scriptProgram, group string) bool {
	for _, gs := range prog.groupSets {
		for _, g := range gs {
			if g == group {
				return true
			}
		}
	}
	var inCond func(c scriptCond) bool
	inCond = func(c scriptCond) bool {
		switch c := c.(type) {
		case *sCondInGroup:
			return c.group == group
		case *sCondAnd:
			return inCond(c.left) || inCond(c.right)
		}
		return false
	}
	var inStmt func(s scriptStmt) bool
	inStmt = func(s scriptStmt) bool {
		switch s := s.(type) {
		case *sAddToGroup:
			return s.group == group
		case *sRemoveFromGroup:
			return s.group == group
		case *sBlock:
			for _, c := range s.stmts {
				if inStmt(c) {
					return true
				}
			}
		case *sIf:
			if inCond(s.cond) || inStmt(s.then) || (s.else_ != nil && inStmt(s.else_)) {
				return true
			}
			for _, e := range s.elifs {
				if inCond(e.cond) || inStmt(e.body) {
					return true
				}
			}
		}
		return false
	}
	for _, r := range prog.rules {
		if inStmt(r) {
			return true
		}
	}
	return false
}

// doDeleteGroup is -delete_group <group>: every entry out of the group, and the rules
// without it (see the head of this file).
func doDeleteGroup(args []string) {
	group := strings.TrimSpace(args[0])
	if group == "" {
		messageln("delete_group: give the group.")
		return
	}
	if !openLibraryToUpdate() {
		return
	}
	scriptPath := libraryBase() + ScriptFilePath
	var newRules string
	var changes []string
	data, err := os.ReadFile(scriptPath)
	haveRules := err == nil
	if haveRules {
		if newRules, changes, err = scriptWithoutGroup(string(data), group); err != nil {
			messagef("delete_group: %s\n", err)
			return
		}
	}
	var members []string
	if rows, err := bibQuery(`SELECT entry_key FROM bib_groups WHERE group_name = ?`, group); err == nil {
		for rows.Next() {
			var k string
			if rows.Scan(&k) == nil {
				members = append(members, k)
			}
		}
		rows.Close()
	}
	if len(members) == 0 && len(changes) == 0 {
		messagef("delete_group: there is no group %q, and the rules do not mention it.\n", group)
		return
	}
	if len(members) > 0 {
		if err := bibExec(`DELETE FROM bib_groups WHERE group_name = ?`, group); err != nil {
			Library.Error("delete_group: %s", err)
			return
		}
		for _, k := range members {
			Library.GroupEntries.DeleteValueFromStringSetMap(group, k)
		}
		delete(Library.GroupEntries, group)
		bibEntriesModified = true
		writesKeptInMemory([]string{"bib_groups"}, members)
	}
	if len(changes) > 0 {
		backup := scriptPath + ".bak-" + time.Now().Format("20060102-150405")
		if err := os.WriteFile(backup, data, 0o644); err != nil {
			messagef("delete_group: cannot keep the rules as %s: %s (the rules are unchanged)\n", backup, err)
		} else if err := os.WriteFile(scriptPath, []byte(newRules), 0o644); err != nil {
			messagef("delete_group: cannot write the rules: %s\n", err)
		} else {
			messagef("The rules no longer mention %q (the old ones: %s):\n", group, backup)
			for _, c := range changes {
				messageln("  " + c)
			}
		}
	}
	resultf("Group %q deleted: %d entr%s taken out of it; %d change%s in the rules.\n", group,
		len(members), map[bool]string{true: "y", false: "ies"}[len(members) == 1], len(changes), map[bool]string{true: "", false: "s"}[len(changes) == 1])
}
