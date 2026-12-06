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

// repairUnicodeContributorNames maps the \unicode{N} in stored contributor names (see above).
// A contributor whose repaired name is another contributor's is left as it is (a merge, for
// the person to decide), and reported.
func repairUnicodeContributorNames() {
	if db == nil || len(normaliseUnicodeMap) == 0 {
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
	for _, r := range read(`SELECT id, name FROM contributors WHERE name LIKE '%\unicode{%'`) {
		name := mapUnicodeCommands(r.b)
		if name == r.b {
			continue
		}
		var other string
		db.QueryRow(`SELECT id FROM contributors WHERE name = ? AND id <> ?`, name, r.a).Scan(&other) //nolint:errcheck
		if other != "" {
			dbInteraction.Warning("Contributor %s (%s) is %s once its characters are mapped, the name of %s: merge them by hand", r.a, r.b, name, other)
			continue
		}
		dbExecSave("repair unicode names: contributors", `UPDATE contributors SET name = ? WHERE id = ?`, name, r.a)
		fixed++
	}
	// Their name forms.
	for _, r := range read(`SELECT id, name FROM contributor_names WHERE name LIKE '%\unicode{%'`) {
		if name := mapUnicodeCommands(r.b); name != r.b {
			dbExecSave("repair unicode names: contributor_names",
				`INSERT OR IGNORE INTO contributor_names (id, name) VALUES (?, ?)`, r.a, name)
			dbExecSave("repair unicode names: contributor_names", `DELETE FROM contributor_names WHERE id = ? AND name = ?`, r.a, r.b)
			fixed++
		}
	}
	// The names as used in entries.
	rows := read(`SELECT entry_key || char(31) || role || char(31) || position, name_used FROM entry_contributor_names WHERE name_used LIKE '%\unicode{%'`)
	for _, r := range rows {
		if name := mapUnicodeCommands(r.b); name != r.b {
			p := strings.Split(r.a, "\x1f")
			dbExecSave("repair unicode names: entry_contributor_names",
				`UPDATE entry_contributor_names SET name_used = ? WHERE entry_key = ? AND role = ? AND position = ?`, name, p[0], p[1], p[2])
			fixed++
		}
	}
	// Name mappings (alias → name).
	for _, r := range read(`SELECT alias, name FROM name_mappings WHERE alias LIKE '%\unicode{%' OR name LIKE '%\unicode{%'`) {
		alias, name := mapUnicodeCommands(r.a), mapUnicodeCommands(r.b)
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
		dbInteraction.Progress("Contributor names: %d with \\unicode{N} now in the LaTeX form of the Unicode map", fixed)
	}
}
