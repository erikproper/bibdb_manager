/*
 *
 * Module:    bibdb_manager
 * Component:
 * - library
 *   - contributor_unicode_names
 *
 * Contributor names with \unicode{N} for a character the Unicode map has a LaTeX form for
 * (Erik, 2026-12-06): names from DBLP and Crossref went through the character stream, which
 * wrote every non-ASCII character as \unicode{N}, not via the map ("Mieczys\unicode{322}aw"
 * for "Mieczys{\l}aw"). New names now take the map (character_stream.go); this repairs the
 * names stored before, at each start, when there are any. Characters the map has no form
 * for (Hebrew, Chinese, ...) stay \unicode{N}; the web UI shows them as the character.
 *
 * Creator: Henderik A. Proper (e.proper@acm.org), Luxembourg, in collaboration with Claude.ai
 *
 * Version of: 06.12.2026
 *
 */

package main

import (
	"regexp"
	"strings"
	"unicode"
)

var reUnicodeCommand = regexp.MustCompile(`\\unicode\{(x?[0-9A-Fa-f]+)\}`)

// mapUnicodeCommands replaces each \unicode{N} in s whose character the Unicode map has a
// LaTeX form for by that form.
func mapUnicodeCommands(s string) string {
	if !strings.Contains(s, `\unicode{`) {
		return s
	}
	return reUnicodeCommand.ReplaceAllStringFunc(s, func(m string) string {
		if r, ok := parseUnicodeArg(reUnicodeCommand.FindStringSubmatch(m)[1]); ok {
			if mapped, known := normaliseUnicodeMap[r]; known {
				return mapped
			}
		}
		return m
	})
}

// unicodeCommandsToText shows each \unicode{N} in s as its character (the web UI).
func unicodeCommandsToText(s string) string {
	if !strings.Contains(s, `\unicode{`) {
		return s
	}
	return reUnicodeCommand.ReplaceAllStringFunc(s, func(m string) string {
		if r, ok := parseUnicodeArg(reUnicodeCommand.FindStringSubmatch(m)[1]); ok && r > 0 {
			return string(r)
		}
		return m
	})
}

var reTeXWordCommand = regexp.MustCompile(`\\[a-zA-Z]+`)

// nameScripts tells whether name has Latin letters, and letters of another script
// (Chinese, Arabic, Cyrillic, ...).
func nameScripts(name string) (latin, other bool) {
	text := reTeXWordCommand.ReplaceAllString(unicodeCommandsToText(name), "")
	for _, r := range text {
		switch {
		case !unicode.IsLetter(r) || unicode.Is(unicode.Common, r):
		case unicode.Is(unicode.Latin, r):
			latin = true
		default:
			other = true
		}
	}
	return latin, other
}

// challengerInOtherScript tells whether challenger is wholly in another script while
// current is in Latin letters: no challenge to it (Erik, 2026-12-16: ORCID's
// "\unicode{27754}, \unicode{27915}\unicode{26519}" for Wang, Yanglin). A name with both
// ("Wang (\unicode{27754})") is not clearly one, and still asked about.
func challengerInOtherScript(current, challenger string) bool {
	latin, other := nameScripts(current)
	challengerLatin, challengerOther := nameScripts(challenger)
	return latin && !other && challengerOther && !challengerLatin
}

// Accent commands in one form, the Unicode map's (Erik, 2026-12-07: {\k a} and {\k{a}} made
// two contributors of one Jerzy {\'S}wi{\k{a}}tek): a letter command takes its letter in braces
// ({\c c} → {\c{c}}), a symbol accent takes it without ({\'{e}} → {\'e}).
var (
	reDoubledAccent       = regexp.MustCompile(`\\\\([a-zA-Z'"` + "`" + `^~=.])`) // \\c, \\' in a name: damaged, one backslash meant
	reAccentLetterCommand = regexp.MustCompile(`\\([ckvuHdrb])(?:\s+([a-zA-Z])|\{([a-zA-Z])\})`)
	reAccentSymbolBraced  = regexp.MustCompile(`\\(['"` + "`" + `^~=.])\{([a-zA-Z])\}`)
)

// canonicalAccents writes s's accent commands in the one form.
func canonicalAccents(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	// A doubled backslash in a name is damage (a LaTeX line break; 2026-12-07: re-reading
	// Gan{\\c c}arski broke the author list it was in): one backslash was meant.
	s = reDoubledAccent.ReplaceAllString(s, `\${1}`)
	s = reAccentLetterCommand.ReplaceAllString(s, `\${1}{${2}${3}}`)
	return reAccentSymbolBraced.ReplaceAllString(s, `\${1}${2}`)
}

// nameSound tells whether a name can be read back as one name: balanced braces, no
// doubled backslash.
func nameSound(s string) bool {
	depth := 0
	for _, r := range s {
		switch r {
		case '{':
			depth++
		case '}':
			depth--
			if depth < 0 {
				return false
			}
		}
	}
	return depth == 0 && !strings.Contains(s, `\\`)
}

// canonicalName is a stored name in its one form: \unicode{N} mapped, accents canonical.
func canonicalName(s string) string { return canonicalAccents(mapUnicodeCommands(s)) }

// repairUnicodeContributorNames maps the \unicode{N} in stored contributor names, and writes
// their accents in the one form (see above).
// A contributor whose repaired name is another contributor's is left as it is (a merge, for
// the person to decide), and reported.
func repairUnicodeContributorNames() {
	if db == nil {
		return
	}
	type tRow struct{ a, b string }
	read := func(query string) []tRow {
		var out []tRow
		rows, err := db.Query(query)
		if err != nil {
			return nil
		}
		defer rows.Close()
		for rows.Next() {
			var r tRow
			if rows.Scan(&r.a, &r.b) == nil {
				out = append(out, r)
			}
		}
		return out
	}
	fixed := 0
	// The contributors' own names.
	for _, r := range read(`SELECT id, name FROM contributors WHERE name LIKE '%\%'`) {
		name := canonicalName(r.b)
		if name == r.b {
			continue
		}
		if !nameSound(name) {
			dbInteraction.Warning("Contributor %s (%s) is left as it is: its name in one form, %s, would not read back as one name", r.a, r.b, name)
			continue
		}
		var other string
		db.QueryRow(`SELECT id FROM contributors WHERE name = ? AND id <> ?`, name, r.a).Scan(&other) //nolint:errcheck
		if other != "" {
			dbInteraction.Warning("Contributor %s (%s) is %s once its characters are mapped and its accents written in one form, the name of %s: merge them by hand", r.a, r.b, name, other)
			continue
		}
		dbExecSave("repair unicode names: contributors", `UPDATE contributors SET name = ? WHERE id = ?`, name, r.a)
		fixed++
	}
	// Their name forms.
	for _, r := range read(`SELECT id, name FROM contributor_names WHERE name LIKE '%\%'`) {
		if name := canonicalName(r.b); name != r.b && nameSound(name) {
			dbExecSave("repair unicode names: contributor_names",
				`INSERT OR IGNORE INTO contributor_names (id, name) VALUES (?, ?)`, r.a, name)
			dbExecSave("repair unicode names: contributor_names", `DELETE FROM contributor_names WHERE id = ? AND name = ?`, r.a, r.b)
			fixed++
		}
	}
	// The names as used in entries.
	rows := read(`SELECT entry_key || char(31) || role || char(31) || position, name_used FROM entry_contributor_names WHERE name_used LIKE '%\%'`)
	for _, r := range rows {
		if name := canonicalName(r.b); name != r.b && nameSound(name) {
			p := strings.Split(r.a, "\x1f")
			dbExecSave("repair unicode names: entry_contributor_names",
				`UPDATE entry_contributor_names SET name_used = ? WHERE entry_key = ? AND role = ? AND position = ?`, name, p[0], p[1], p[2])
			fixed++
		}
	}
	// Name mappings (alias → name).
	for _, r := range read(`SELECT alias, name FROM name_mappings WHERE alias LIKE '%\%' OR name LIKE '%\%'`) {
		alias, name := canonicalName(r.a), canonicalName(r.b)
		if alias == r.a && name == r.b {
			continue
		}
		dbExecSave("repair unicode names: name_mappings", `DELETE FROM name_mappings WHERE alias = ?`, r.a)
		if alias != name {
			dbExecSave("repair unicode names: name_mappings", `INSERT OR IGNORE INTO name_mappings (alias, name) VALUES (?, ?)`, alias, name)
		}
		fixed++
	}
	if fixed > 0 {
		dbInteraction.Progress("Contributor names: %d now in the LaTeX form of the Unicode map (\\unicode{N} mapped, accents in one form)", fixed)
	}
}
