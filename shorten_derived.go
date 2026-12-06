/*
 *
 * Module:    bibdb_manager
 * Component:
 * - bibtex_library
 *   - shorten_derived
 *
 * Short forms derived from DBLP (Erik, 2026-12-02). With "shorten" on (follow mode), a
 * bib file gets the short form of a journal, series or publisher: the curated ones of the
 * Shortened values table (and a project's shorten_file) first. Where none applies, the
 * short form DBLP uses for it, when we map that to our explicit form: the field mapping
 * "Comput. Secur." → "Computers \& security" read backwards. Only DBLP's own forms count
 * (many mapped forms are just variants: "Knowledge-Based Systems, Elsevier"): a mapping is
 * taken when the DBLP record of a library entry with the explicit value (or its crossref
 * parent's, for series and publisher) has the short one. The short form is written as DBLP
 * spells it (our stored variant may carry case braces: "Adv. {Eng}. {Informatics}"), and
 * only when it is a real shortening (at most 80% of the length; not "Mit Press" for "MIT
 * Press"). Where DBLP used several, the one most entries have wins.
 *
 * Kept in shorten_derived (read-only in the Tables tab), rebuilt by -derive_short_forms
 * (Tasks, DBLP: Short forms). Applied to whole values only: "Information Systems" is not
 * shortened inside "Information Systems Frontiers".
 *
 * Creator: Henderik A. Proper (e.proper@acm.org), Luxembourg, in collaboration with Claude.ai
 *
 * Version of: 02.12.2026
 *
 */

package main

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// EnforceShortenInverses keeps the field mappings a superset of the Shortened values read
// backwards (Erik, 2026-12-03): for each curated short form, the mapping short → long, so
// a source that writes "LNBIP" is stored as "Lecture Notes in Business Information
// Processing". Run when the library is opened, and after an edit of Shortened values. A
// short form that maps to something else already is left as it is and named in one line
// (publisher "{ACM}" → "ACM").
func (l *TBibTeXLibrary) EnforceShortenInverses() {
	added, adjusted := 0, 0
	var conflicts []string
	for field, pairs := range loadShortenMappingsFromDb() {
		if field == "author" || field == "editor" {
			continue
		}
		for _, p := range pairs {
			long, short := p[0], p[1]
			if short == "" || short == long {
				continue
			}
			if cur, has := l.GenericFieldSourceToTarget[field][short]; has {
				if cur != long && l.MapFieldValue(field, cur) != l.MapFieldValue(field, long) {
					// The same value but for braces or case (Erik, 2026-12-06: "International
					// Journal of e-Collaboration" against the library's "… {e-Collaboration}"):
					// the row takes the library's form, else it never applies (shortening
					// replaces the exact text), and this was said at every opening.
					if shortFormKey(cur) == shortFormKey(long) && adjustShortenOriginal(field, long, cur) {
						adjusted++
						continue
					}
					conflicts = append(conflicts, fmt.Sprintf("%s %q → %q", field, short, cur))
				}
				continue
			}
			l.AddGenericFieldAlias(field, short, long, true)
			if l.GenericFieldSourceToTarget[field][short] != "" {
				added++
			}
		}
	}
	if added > 0 {
		l.Progress("  Shortened values: %d short form(s) now map to their long form (Field mappings).", added)
	}
	if adjusted > 0 {
		setTableDate("shorten_mappings", time.Now().UnixMicro())
		l.Progress("  Shortened values: %d row(s) now have the long form as the library writes it (braces, case).", adjusted)
	}
	if len(conflicts) > 0 {
		sort.Strings(conflicts)
		l.Progress("  Shortened values whose short form maps to something else (left as they are): %s.", strings.Join(conflicts, "; "))
	}
}

// adjustShortenOriginal gives the Shortened values row of field with original from the
// original to: the row of to, when there is one already, is kept, and the row of from goes.
func adjustShortenOriginal(field, from, to string) bool {
	var n int
	bibQueryRow(`SELECT COUNT(*) FROM shorten_mappings WHERE field = ? AND original = ?`, field, to).Scan(&n) //nolint:errcheck
	if n > 0 {
		return bibExec(`DELETE FROM shorten_mappings WHERE field = ? AND original = ?`, field, from) == nil
	}
	return bibExec(`UPDATE shorten_mappings SET original = ? WHERE field = ? AND original = ?`, to, field, from) == nil
}

// tShortForm is a derived short form, with the number of library entries whose DBLP
// record has it.
type tShortForm struct {
	short   string
	entries int
}

// shortenDerivedFields are the fields that get short forms from DBLP.
var shortenDerivedFields = []string{"journal", "series", "publisher"}

const shortenDerivedSamples = 20 // library entries per explicit value whose DBLP records are read

func ensureShortenDerivedTableExists() {
	tryCreateTableIfNeeded(`
		CREATE TABLE IF NOT EXISTS shorten_derived (
		  field     TEXT NOT NULL,
		  original  TEXT NOT NULL,
		  shortened TEXT NOT NULL,
		  entries   INT  NOT NULL DEFAULT 0, -- library entries whose DBLP record has it
		  PRIMARY KEY (field, original)
		);`)
}

// TShortenDerived maps field → whole value → its short form.
type TShortenDerived map[string]map[string]string

// loadShortenDerived reads shorten_derived.
func loadShortenDerived() TShortenDerived {
	out := TShortenDerived{}
	rows, err := bibQuery(`SELECT field, original, shortened FROM shorten_derived`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var f, o, s string
		if rows.Scan(&f, &o, &s) == nil {
			if out[f] == nil {
				out[f] = map[string]string{}
			}
			out[f][o] = s
		}
	}
	return out
}

// applyShortenAll is the short form of value: the curated mappings first; when none
// applies, the derived short form of the whole value.
func applyShortenAll(curated TShortenMappings, derived TShortenDerived, field, value string) string {
	if short := applyShorten(curated, field, value); short != value {
		return short
	}
	if short, ok := derived[field][value]; ok {
		return short
	}
	return value
}

// shortFormKey is a value as compared with DBLP's: case, braces, accents and spacing do
// not count.
func shortFormKey(s string) string {
	return strings.Join(strings.Fields(strings.ToLower(TeXStringIndexer(s))), " ")
}

// shortEnough tells whether short is a shortening of explicit, not a variant of it ("Mit
// Press", "Universitaetsverlag"): at most 80% of its length, as compared.
func shortEnough(short, explicit string) bool {
	return len(shortFormKey(short))*5 <= len(shortFormKey(explicit))*4
}

// deriveShortForms finds the short forms (see the head of this file).
func deriveShortForms() map[string]map[string]tShortForm {
	out := map[string]map[string]tShortForm{} // field → explicit → its short form
	for _, field := range shortenDerivedFields {
		shorts := map[string][]string{} // explicit → the mapped forms
		rows, err := bibQuery(`SELECT source_value, target_value FROM field_mappings
			WHERE source_field = ? AND target_field = ? AND source_value != target_value`, field, field)
		if err != nil {
			continue
		}
		for rows.Next() {
			var s, t string
			if rows.Scan(&s, &t) == nil && len(s) < len(t) {
				shorts[t] = append(shorts[t], s)
			}
		}
		rows.Close()
		if len(shorts) == 0 {
			continue
		}
		samples := map[string][]string{} // explicit → DBLP keys of entries with it
		rows, err = bibQuery(`SELECT b.value, d.value FROM bib_entries b
			JOIN bib_entries d ON d.entry_key = b.entry_key AND d.field = 'dblp'
			WHERE b.field = ?`, field)
		if err != nil {
			continue
		}
		for rows.Next() {
			var v, k string
			if rows.Scan(&v, &k) == nil && shorts[v] != nil && len(samples[v]) < shortenDerivedSamples {
				samples[v] = append(samples[v], k)
			}
		}
		rows.Close()
		for explicit, forms := range shorts {
			byKey := map[string]string{}
			for _, f := range forms {
				byKey[shortFormKey(f)] = f
			}
			votes := map[string]int{}
			for _, k := range samples[explicit] {
				je := readDblpJSONEntry(k)
				if je == nil {
					continue
				}
				v := je.Fields[field]
				if v == "" && je.Fields["crossref"] != "" {
					if pe := readDblpJSONEntry(je.Fields["crossref"]); pe != nil {
						v = pe.Fields[field]
					}
				}
				if v == "" {
					continue
				}
				tex := dblpRawToLaTeX(v) // DBLP's own spelling (our stored forms may carry case braces)
				if _, ok := byKey[shortFormKey(tex)]; ok && shortEnough(tex, explicit) {
					votes[tex]++
				}
			}
			best, n := "", 0
			for f, c := range votes {
				if c > n || c == n && f < best {
					best, n = f, c
				}
			}
			if best != "" {
				if out[field] == nil {
					out[field] = map[string]tShortForm{}
				}
				out[field][explicit] = tShortForm{best, n}
			}
		}
	}
	return out
}

// doDeriveShortForms is -derive_short_forms: shorten_derived rebuilt.
func doDeriveShortForms() {
	if !openLibraryToUpdate() {
		return
	}
	if !FileExists(dblpDBPath()) {
		messageln("derive_short_forms: needs the local DBLP store (Tasks, DBLP: Update cache).")
		return
	}
	found := deriveShortForms()
	beginBibTransaction()
	if bibExec(`DELETE FROM shorten_derived`) != nil {
		rollbackBibTransaction()
		Library.Error("derive_short_forms: could not clear shorten_derived")
		return
	}
	var lines []string
	for field, m := range found {
		for explicit, v := range m {
			bibExec(`INSERT INTO shorten_derived (field, original, shortened, entries) VALUES (?, ?, ?, ?)`, //nolint:errcheck
				field, explicit, v.short, v.entries)
			lines = append(lines, field+": "+explicit+" → "+v.short)
		}
	}
	commitBibTransaction()
	setTableDate("shorten_derived", time.Now().UnixMicro())
	sort.Strings(lines)
	for _, l := range lines {
		messageln("  " + l)
	}
	resultf("Short forms from DBLP: %d (journal, series, publisher); a curated one in Shortened values goes first.\n", len(lines))
}
