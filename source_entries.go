/*
 *
 * Module:    BIBTEX
 * Package:   Main
 * Component: Entries for a source
 *
 * The other way of the one pipeline for every source (ARCHITECTURE §14.12a; Erik,
 * 2026-12-25: Zotero's lead and sync): a plugin asks for the entries with a value of one of
 * its fields (Zotero: the members of a collection), and gets them as its source takes them:
 * plain text, converted from LaTeX here, not in the plugin; titles also as Zotero's rich
 * text (case protection as <span class="nocase">, \emph as <i>); the fields an entry has
 * from its crossref parent included.
 *
 * Creator: Henderik A. Proper (e.proper@acm.org), Luxembourg, in collaboration with Claude.ai
 *
 */

package main

import (
	"database/sql"
	"fmt"
	"strings"
	"unicode"
)

// TSourceExportEntry is an entry as a source takes it (source_entries): its fields as plain
// text, and the titles also as rich text.
type TSourceExportEntry struct {
	Key    string            `json:"key"`
	Type   string            `json:"type"`
	Fields map[string]string `json:"fields"`
	Rich   map[string]string `json:"rich,omitempty"` // title, booktitle, journal: Zotero's rich text
}

// richSourceFields are the fields also given as rich text.
var richSourceFields = map[string]bool{TitleField: true, "booktitle": true, "journal": true}

// inheritedSourceFields are the fields an entry has from its crossref parent, when it lacks
// them (as BibTeX's crossref gives them).
var inheritedSourceFields = []string{"booktitle", "editor", "publisher", "address", "year", "month",
	"series", "volume", "isbn", "issn", "organization", "doi"}

// keptSourceFields are given as they are: not LaTeX, or the library's own.
func keptSourceField(field string) bool {
	return literalSourceFields[field] || valueTableFields[field] || field == DBLPField ||
		field == PreferredAliasField || field == "urloriginal" || field == ShortURLField ||
		strings.HasPrefix(field, "bdsk-")
}

// sourceExportEntry is the entry as a source takes it.
func sourceExportEntry(s *TService, ro *sql.DB, key string) (TSourceExportEntry, bool) {
	e, ok := agentReadEntry(s, ro, key, false)
	if !ok {
		return TSourceExportEntry{}, false
	}
	fields := map[string]string{}
	for f, v := range e.Fields {
		fields[f] = v
	}
	if parentKey := fields["crossref"]; parentKey != "" {
		if p, ok := agentReadEntry(s, ro, agentResolveKey(ro, parentKey), false); ok {
			for _, f := range inheritedSourceFields {
				if fields[f] == "" && p.Fields[f] != "" {
					fields[f] = p.Fields[f]
				}
			}
			if fields["booktitle"] == "" && p.Fields[TitleField] != "" {
				fields["booktitle"] = p.Fields[TitleField]
			}
		}
	}
	out := TSourceExportEntry{Key: key, Type: e.Type, Fields: map[string]string{}}
	for f, v := range fields {
		if keptSourceField(f) {
			out.Fields[f] = v
			continue
		}
		if f == "author" || f == "editor" {
			out.Fields[f] = textNames(v)
			continue
		}
		out.Fields[f] = strings.TrimSpace(texToText(v))
		if richSourceFields[f] {
			if out.Rich == nil {
				out.Rich = map[string]string{}
			}
			out.Rich[f] = strings.TrimSpace(texToZoteroRich(v))
		}
	}
	return out, true
}

// agentSourceEntries is the call source_entries: the entries with this value of a plugin's
// field (or another of several values), as a source takes them. Only a plugin of the settings.
func agentSourceEntries(s *TService, ro *sql.DB, a TAgentArgs) (any, error) {
	if clientPlugin(a.client) == "" {
		return nil, fmt.Errorf("source_entries: only a plugin of the settings may")
	}
	if !valueTableFields[a.Field] || strings.TrimSpace(a.Value) == "" {
		return nil, fmt.Errorf("source_entries: give a field of several values or a plugin's, and its value")
	}
	entries := []TSourceExportEntry{}
	for _, key := range entriesWithValue(ro, a.Field, a.Value) {
		if e, ok := sourceExportEntry(s, ro, key); ok {
			entries = append(entries, e)
		}
	}
	return map[string]any{"entries": entries}, nil
}

// textNames is a name list as plain text, name by name: an organisation (a name in braces)
// keeps its braces, so the source can tell it from a person's name ("{IEEE} and Sch{\"o}n,
// A." is "{IEEE} and Schön, A.").
func textNames(v string) string {
	var names []string
	depth, start := 0, 0
	split := func(end int) {
		n := strings.TrimSpace(v[start:end])
		if n == "" {
			return
		}
		if n[0] == '{' && closingBrace(n, 0) == len(n)-1 {
			names = append(names, "{"+strings.TrimSpace(texToText(n[1:len(n)-1]))+"}")
		} else {
			names = append(names, strings.TrimSpace(texToText(n)))
		}
	}
	for i := 0; i < len(v); i++ {
		switch {
		case v[i] == '\\':
			i++
		case v[i] == '{':
			depth++
		case v[i] == '}':
			depth--
		case depth == 0 && strings.HasPrefix(v[i:], " and "):
			split(i)
			start = i + len(" and ")
			i += len(" and ") - 1
		}
	}
	split(len(v))
	return strings.Join(names, " and ")
}

// texToZoteroRich is a LaTeX value as Zotero's rich text: a brace group with a capital
// protects its case (<span class="nocase">), \emph and \textit are <i>, \textbf is <b>;
// the rest plain text (texToText).
func texToZoteroRich(s string) string {
	var out, plain strings.Builder
	flush := func() {
		out.WriteString(texToText(plain.String()))
		plain.Reset()
	}
	for i := 0; i < len(s); {
		tagged := false
		for cmd, tag := range map[string]string{`\emph{`: "i", `\textit{`: "i", `\textbf{`: "b"} {
			if strings.HasPrefix(s[i:], cmd) {
				if j := closingBrace(s, i+len(cmd)-1); j > 0 {
					flush()
					out.WriteString("<" + tag + ">" + texToZoteroRich(s[i+len(cmd):j]) + "</" + tag + ">")
					i, tagged = j+1, true
				}
				break
			}
		}
		if tagged {
			continue
		}
		switch {
		case s[i] == '\\': // another command, with its argument: plain text
			j := i + 1
			for j < len(s) && (s[j] >= 'a' && s[j] <= 'z' || s[j] >= 'A' && s[j] <= 'Z') {
				j++
			}
			if j == i+1 && j < len(s) {
				j++ // \" \& …
			}
			if j < len(s) && s[j] == '{' {
				if k := closingBrace(s, j); k > 0 {
					j = k + 1
				}
			}
			plain.WriteString(s[i:j])
			i = j
		case s[i] == '{':
			j := closingBrace(s, i)
			if j < 0 {
				plain.WriteString(s[i:])
				i = len(s)
				continue
			}
			inner := s[i+1 : j]
			if strings.HasPrefix(inner, `\`) && !strings.ContainsAny(inner, " ") { // an accent: {\"o}
				plain.WriteString(s[i : j+1])
			} else {
				flush()
				rich := texToZoteroRich(inner)
				if strings.IndexFunc(texToText(inner), unicode.IsUpper) >= 0 {
					rich = `<span class="nocase">` + rich + `</span>`
				}
				out.WriteString(rich)
			}
			i = j + 1
		default:
			plain.WriteByte(s[i])
			i++
		}
	}
	flush()
	return out.String()
}

// closingBrace is the index of the brace that closes the one at open; -1 when none does.
func closingBrace(s string, open int) int {
	depth := 0
	for i := open; i < len(s); i++ {
		switch s[i] {
		case '\\':
			i++
		case '{':
			depth++
		case '}':
			if depth--; depth == 0 {
				return i
			}
		}
	}
	return -1
}
