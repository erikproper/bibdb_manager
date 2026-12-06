/*
 *
 * Module:    bibdb_manager
 * Component:
 * - bibtex_get
 *   - name_initials
 *
 * First names as initials in a paper's bib file (Erik, 2026-12-06): with initials on
 * (follow mode; bib.config or the file's own <name>.config), the authors and editors are
 * written with the First part of each name abbreviated, as BibTeX's {f.} does, and nothing
 * else touched: not the von part (van, ter, de), not the Last or Jr part.
 *
 * Names are read as BibTeX reads them (btxdoc, "names"): split at "and" outside braces;
 * a name is "First von Last", "von Last, First" or "von Last, Jr, First"; its words are
 * split at spaces and ties (~) outside braces. In the form without commas, First is the
 * words before the first lower-case word (the von part), never the last word. A word of
 * First becomes its first letter and a full stop; a hyphenated word each of its parts
 * ("Jean-Pierre" → "J.-P."); a special character ({\"O}rjan) stays whole ("{\"O}."). A word
 * that is a brace group ({Complex Names}), or that has a full stop already (H., Th.), or
 * that begins with no upper-case letter, is left as it is.
 *
 * Creator: Henderik A. Proper (e.proper@acm.org), Luxembourg, in collaboration with Claude.ai
 *
 * Version of: 06.12.2026
 *
 */

package main

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// splitNamesAtAnd splits a field of names at "and" between spaces or ties, outside braces
// (case-blind, as BibTeX does).
func splitNamesAtAnd(s string) []string {
	var out []string
	depth, start := 0, 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '{':
			depth++
		case '}':
			if depth > 0 {
				depth--
			}
		case ' ', '\t', '\n', '~':
			if depth == 0 && i+4 < len(s) && strings.EqualFold(s[i+1:i+4], "and") && strings.ContainsRune(" \t\n~", rune(s[i+4])) {
				out = append(out, s[start:i])
				i += 4
				start = i + 1
			}
		}
	}
	return append(out, s[start:])
}

// tNameWord is a word of a name, with the separator after it.
type tNameWord struct {
	text, sep string
}

// nameWords splits a name part into its words at spaces and ties outside braces.
func nameWords(s string) []tNameWord {
	var out []tNameWord
	depth := 0
	word := strings.Builder{}
	sep := strings.Builder{}
	flush := func() {
		if word.Len() > 0 || sep.Len() > 0 {
			out = append(out, tNameWord{word.String(), sep.String()})
		}
		word.Reset()
		sep.Reset()
	}
	for _, r := range s {
		switch {
		case r == '{':
			if sep.Len() > 0 {
				flush()
			}
			depth++
			word.WriteRune(r)
		case r == '}':
			if depth > 0 {
				depth--
			}
			word.WriteRune(r)
		case depth == 0 && (r == ' ' || r == '~' || r == '\t' || r == '\n'):
			sep.WriteRune(r)
		default:
			if sep.Len() > 0 {
				flush()
			}
			word.WriteRune(r)
		}
	}
	flush()
	return out
}

// splitAtCommas splits a name at its commas outside braces.
func splitAtCommas(s string) []string {
	var out []string
	depth, start := 0, 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '{':
			depth++
		case '}':
			if depth > 0 {
				depth--
			}
		case ',':
			if depth == 0 {
				out = append(out, s[start:i])
				start = i + 1
			}
		}
	}
	return append(out, s[start:])
}

// isVonWord tells whether a word begins with a lower-case letter (outside braces), as
// BibTeX's von part does; a brace group or special character counts as upper case.
func isVonWord(w string) bool {
	r, _ := utf8.DecodeRuneInString(w)
	return unicode.IsLower(r)
}

// initialOfPart is the initial of a word part (no hyphen), or the part as it is.
func initialOfPart(p string) string {
	if p == "" || strings.HasSuffix(p, ".") {
		return p
	}
	if strings.HasPrefix(p, `{\`) { // a special character: {\"O}rjan → {\"O}.
		depth := 0
		for i, r := range p {
			if r == '{' {
				depth++
			} else if r == '}' {
				if depth--; depth == 0 {
					return p[:i+1] + "."
				}
			}
		}
		return p
	}
	if strings.HasPrefix(p, "(") { // a nickname, "(Hank)": its initial, as BibTeX gives it
		p = strings.TrimLeft(p, "(")
	}
	r, _ := utf8.DecodeRuneInString(p)
	if !unicode.IsUpper(r) {
		return p // a brace group ({Complex Names}), a control sequence, lower case
	}
	return string(r) + "." // S{\'e}bastien → S.
}

// initialOfWord is the initial(s) of a word of First: per hyphenated part.
func initialOfWord(w string) string {
	if strings.HasPrefix(w, "{") && !strings.HasPrefix(w, `{\`) {
		return w
	}
	parts := strings.Split(w, "-")
	for i, p := range parts {
		parts[i] = initialOfPart(p)
	}
	return strings.Join(parts, "-")
}

// initialsOfWords abbreviates words[from:to].
func initialsOfWords(words []tNameWord, from, to int) string {
	var b strings.Builder
	for i, w := range words {
		if i >= from && i < to {
			b.WriteString(initialOfWord(w.text))
		} else {
			b.WriteString(w.text)
		}
		b.WriteString(w.sep)
	}
	return b.String()
}

// initialsOfName is one name with its First part abbreviated.
func initialsOfName(name string) string {
	lead := name[:len(name)-len(strings.TrimLeft(name, " \t\n"))]
	trail := name[len(strings.TrimRight(name, " \t\n")):]
	core := strings.TrimSpace(name)
	if core == "" || strings.EqualFold(core, "others") {
		return name
	}
	parts := splitAtCommas(core)
	if len(parts) > 1 { // von Last, First / von Last, Jr, First: First is the last part
		last := len(parts) - 1
		p := parts[last]
		pl := p[:len(p)-len(strings.TrimLeft(p, " \t\n"))]
		words := nameWords(strings.TrimLeft(p, " \t\n"))
		parts[last] = pl + initialsOfWords(words, 0, len(words))
		return lead + strings.Join(parts, ",") + trail
	}
	words := nameWords(core)
	if len(words) < 2 {
		return name
	}
	first := len(words) - 1 // First: the words before the first von word, never the last
	for i := 0; i < len(words)-1; i++ {
		if isVonWord(words[i].text) {
			first = i
			break
		}
	}
	return lead + initialsOfWords(words, 0, first) + trail
}

// nameInitials is an author or editor field with the First part of each name abbreviated.
func nameInitials(value string) string {
	names := splitNamesAtAnd(value)
	if len(names) == 1 {
		return initialsOfName(value)
	}
	var b strings.Builder
	at := 0 // the original "and" separators kept: rebuilt from the positions of the names
	for i, n := range names {
		idx := strings.Index(value[at:], n)
		if i > 0 {
			b.WriteString(value[at : at+idx])
		}
		b.WriteString(initialsOfName(n))
		at += idx + len(n)
	}
	b.WriteString(value[at:])
	return b.String()
}
