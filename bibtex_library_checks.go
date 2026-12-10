/*
 *
 * Module:    bibdb_manager
 * Component:
 * - bibtex_library
 *   - bibtex_library_checks
 *
 * This module is concerned with checks of fields and entries.
 *
 * Creator: Henderik A. Proper (erikproper@gmail.com)
 *
 * Version of: 13.11.2026
 *
 */

///// Are these really all "checks"??? The actual checks might even be done while reading the entries.

package main

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"
)

/*
 *
 * BibTeX field value conformity checks
 *
 */

func (l *TBibTeXLibrary) IsRedundantURL(url, key string) bool {
	foundURL := strings.ToLower(url)

	return foundURL == strings.ToLower("https://doi.org/"+l.EntryFieldValueity(key, "doi"))
}

func IsValidKey(key string) bool {
	var validKey = regexp.MustCompile(`^` + keyPrefix + `-[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]-[0-9][0-9]-[0-9][0-9]-[0-9][0-9]$`)

	return validKey.MatchString(key)
}

// Checks if a given ISSN fits the desired format
func IsValidISSN(ISSN string) bool {
	var validISSN = regexp.MustCompile(`^[0-9][0-9][0-9][0-9]-[0-9][0-9][0-9][0-9,X]$`)

	return validISSN.MatchString(ISSN)
}

var validISBNFormat = regexp.MustCompile(`^([0-9][-]?[0-9][-]?[0-9][-]?|)[0-9][-]?[0-9][-]?[0-9][-]?[0-9][-]?[0-9][-]?[0-9][-]?[0-9][-]?[0-9][-]?[0-9][-]?[0-9X]$`)

// IsValidISBNFormat: the ISBN has the form of an ISBN-10 or ISBN-13 (hyphens allowed).
func IsValidISBNFormat(ISBN string) bool {
	return validISBNFormat.MatchString(ISBN)
}

// IsValidISBN: the ISBN has the form and its check digit is right (Erik, 2026-12-08:
// Biber rejected 9014961587, which only had the form).
func IsValidISBN(ISBN string) bool {
	return IsValidISBNFormat(ISBN) && ISBNCheckDigitOK(ISBN)
}

// ISBNCheckDigitOK: an ISBN-10's weighted sum (10..1, X = 10) is a multiple of 11; an
// ISBN-13's (1, 3, 1, …) of 10.
func ISBNCheckDigitOK(ISBN string) bool {
	digits := strings.ReplaceAll(ISBN, "-", "")
	sum := 0
	switch len(digits) {
	case 10:
		for i, c := range digits {
			d := int(c - '0')
			if c == 'X' && i == 9 {
				d = 10
			} else if c < '0' || c > '9' {
				return false
			}
			sum += (10 - i) * d
		}
		return sum%11 == 0
	case 13:
		for i, c := range digits {
			if c < '0' || c > '9' {
				return false
			}
			sum += int(c-'0') * (1 + 2*(i%2))
		}
		return sum%10 == 0
	}
	return false
}

// Checks if a given year is indeed a year
func IsValidYear(year string) bool {
	var validYear = regexp.MustCompile(`^[0-9][0-9][0-9][0-9]$`)

	return validYear.MatchString(year)
}

// Checks if a given date is indeed a date
func IsValidDate(date string) bool {
	var validDate = regexp.MustCompile(`^[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]$`)

	return validDate.MatchString(date)
}

var (
	validChapterArabic = regexp.MustCompile(`^[0-9]+$`)
	// Standard Roman numerals I–MMMCMXCIX (case-insensitive); empty string excluded by
	// the outer chapter == "" guard in IsValidChapter.
	validChapterRoman = regexp.MustCompile(`(?i)^M{0,4}(CM|CD|D?C{0,3})(XC|XL|L?X{0,3})(IX|IV|V?I{0,3})$`)
)

// IsValidChapter reports whether chapter is an Arabic or Roman numeral.
func IsValidChapter(chapter string) bool {
	if chapter == "" {
		return false
	}
	return validChapterArabic.MatchString(chapter) || validChapterRoman.MatchString(chapter)
}

/*
 *
 * Check if a field is allowed for a given entry.
 *
 */
func (l *TBibTeXLibrary) EntryAllowsForField(entry, field string) bool {
	return BibTeXAllowedEntryFields[l.EntryType(entry)].Set().Contains(field)
}

/*
 *
 * Basic correctness checks of mappings
 *
 */

func (l *TBibTeXLibrary) checkValueMapping(valueMap TStringMap, inverseMap TStringSetMap, keyety string) {
	for source, target := range valueMap {
		if source == target {
			continue
		}
		if _, targetAlreadyUsedAsSource := valueMap[target]; targetAlreadyUsedAsSource {
			l.Warning(WarningTargetAlreadyUsedAsSource+keyety, target)
		}

		if _, sourceAlreadyUsedAsTarget := inverseMap[source]; sourceAlreadyUsedAsTarget {
			l.Warning(WarningSourceAlreadyUsedAsTarget+keyety, source)
		}
	}
}

func (l *TBibTeXLibrary) CheckFieldMappings() {
	total := len(l.GenericFieldSourceToTarget)
	for _, fieldValueMapping := range l.EntryFieldSourceToTarget {
		total += len(fieldValueMapping)
	}

	ticker := l.NewProgressTicker(ProgressCheckingFieldMappings, total)

	for field, valueMapping := range l.GenericFieldSourceToTarget {
		if ticker.Step() {
			break
		}
		l.checkValueMapping(valueMapping, l.GenericFieldTargetToSource[field], ".")
	}

outer:
	for key, fieldValueMapping := range l.EntryFieldSourceToTarget {
		for field, valueMapping := range fieldValueMapping {
			if ticker.Step() {
				break outer
			}
			l.checkValueMapping(valueMapping, l.EntryFieldTargetToSource[key][field], WarningMappingForKey+key+".")
		}
	}

	ticker.Done()
	l.warnMappingProblems()
}

// CheckEntryFieldMappingWinners verifies that every winner recorded in the
// entry-field alias mappings still matches the entry's actual current field
// value.  A mismatch means the bib file was edited after the mapping was
// created without updating the mapping, so the old winner is now stale.
//
// Mismatches are fixed automatically: the actual value becomes the new winner,
// the old winner becomes a challenger (via UpdateEntryFieldAlias, which also
// cascade-updates every other challenger that pointed to the old winner).
// Fixes are collected before any map mutation to avoid iteration side-effects.
// Entries with an empty actual value (field deleted) are skipped.
func (l *TBibTeXLibrary) CheckEntryFieldMappingWinners() {
	l.Progress(ProgressCheckingEntryFieldMappingWinners)

	type mismatch struct {
		entry, field, winner, actual string
	}
	type redundant struct {
		entry, field, challenger string
	}
	type deletedEntry struct {
		entry, field, challenger, winner string
	}
	var fixes []mismatch
	var redundants []redundant
	var deleteds []deletedEntry

	for entry, fieldMap := range l.EntryFieldSourceToTarget {
		if !l.EntryExists(entry) {
			for field, challengerMap := range fieldMap {
				for challenger, winner := range challengerMap {
					deleteds = append(deleteds, deletedEntry{entry, field, challenger, winner})
				}
			}
			continue
		}

		for field, challengerMap := range fieldMap {
			actual := l.MapFieldValue(field, l.EntryFieldValueity(entry, field))
			if actual == "" {
				continue
			}
			seen := map[string]bool{}
			for challenger, winner := range challengerMap {
				sameNames := (field == "author" || field == "editor") && authorEditorNamesEquivalentAnyOrder(l, winner, actual)
				if seen[winner] || winner == actual || sameNames {
					seen[winner] = true
				} else {
					seen[winner] = true
					fixes = append(fixes, mismatch{entry, field, winner, actual})
				}
				// A challenger that now normalises to the actual value is
				// redundant: the name form makes it equivalent to the
				// winner, so the superseded_field_values entry can be deleted.
				if l.NormaliseFieldValue(field, challenger) == actual {
					redundants = append(redundants, redundant{entry, field, challenger})
				}
			}
		}
	}

	for _, m := range fixes {
		l.UpdateEntryFieldAlias(m.entry, m.field, m.winner, m.actual)
	}

	if len(redundants) > 0 {
		tx, err := db.Begin()
		if err == nil {
			for _, r := range redundants {
				tx.Exec(`DELETE FROM superseded_field_values WHERE entry_key = ? AND field = ? AND value = ?`,
					r.entry, r.field, r.challenger)
				delete(l.EntryFieldSourceToTarget[r.entry][r.field], r.challenger)
			}
			tx.Commit()
		}
	}

	if len(fixes) > 0 || len(deleteds) > 0 {
		logPath := libraryBase() + tablesFolderSuffix + "/entry_field_mapping_winners.log"
		os.MkdirAll(libraryBase()+tablesFolderSuffix, 0o755) //nolint:errcheck
		if f, err := os.Create(logPath); err == nil {
			defer f.Close()
			for _, m := range fixes {
				fmt.Fprintf(f, WarningEntryFieldMappingWinnerMismatch+"\n", m.entry, m.field, m.winner, m.actual)
			}
			for _, d := range deleteds {
				fmt.Fprintf(f, WarningEntryFieldMappingDeletedEntry+"\n", d.entry, d.field, d.challenger, d.winner)
			}
		}
	}

	if len(fixes) > 0 || len(deleteds) > 0 {
		l.Progress("  Entry-field mapping winner check: %d fixed, %d for deleted entries (see entry_field_mapping_winners.log)", len(fixes), len(deleteds))
	} else {
		l.Progress(ProgressEntryFieldMappingWinnersResult)
	}
}

/*
 *
 * General library/entry level checks & updates
 *
 */

// Check all oldies
func (l *TBibTeXLibrary) CheckOldKeysConsistency() {
	l.Progress(ProgressCheckingConsistencyOfOldKeys)

	// old_keys is reserved for former EP-format canonical keys (see AddOldKey);
	// a non-EP-format oldie is a citation shorthand or demoted preferred alias that
	// belongs in key_aliases instead — migrate it there. Predates the AddOldKey
	// guard that now prevents new violations; this repairs any left over from
	// before that guard existed.
	var misplaced []struct{ oldie, key string }
	var ghosts []struct{ oldie, key string }
	l.OldKeys.ForEachPersistent(func(oldie, key string) {
		if !IsValidKey(oldie) {
			misplaced = append(misplaced, struct{ oldie, key string }{oldie, key})
			return
		}
		if !l.EntryExists(key) {
			l.Warning(WarningTargetOfOldKeyNotExists, key, oldie)
		}
		if bibEntryExists(oldie) {
			ghosts = append(ghosts, struct{ oldie, key string }{oldie, key})
		}
	})
	for _, m := range misplaced {
		l.AddKeyAlias(m.oldie, m.key)
		l.OldKeys.Delete(m.oldie)
	}
	if len(misplaced) > 0 {
		l.Progress("  Migrated %d non-EP old key(s) to key_aliases", len(misplaced))
	}
	for _, g := range ghosts {
		// Ghost: the oldie key still has rows in bib_entries even though it is
		// recorded as an alias for g.key. Merge its fields into the canonical first
		// (in case the ghost holds data that was never reconciled), then the merge
		// will delete the ghost row as part of normal cleanup.
		l.Progress("Auto-repairing ghost entry %s (alias for %s)", g.oldie, g.key)
		l.MergeEntries(g.oldie, g.key)
	}
}

// CheckKeyAliasesConsistency moves misplaced canonical-key aliases to old_keys,
// and warns about hints whose target no longer exists in the library.
// When both the hint and its target match the canonical key pattern (EP-...), the
// row belongs in old_keys (old alias → canonical), not key_aliases (shorthand → canonical).
// This can happen after restoring key aliases from a backup that mixed the two tables.
func (l *TBibTeXLibrary) CheckKeyAliasesConsistency() {
	var toMigrate []struct{ hint, key string }
	l.AliasToKey.ForEach(func(hint, key string) {
		if IsValidKey(hint) {
			toMigrate = append(toMigrate, struct{ hint, key string }{hint, key})
		}
	})
	if len(toMigrate) > 0 {
		for _, m := range toMigrate {
			l.AddOldKey(m.hint, m.key)
			l.AliasToKey.Delete(m.hint)
		}
		l.Progress("  Migrated %d canonical-key alias(s) from key_aliases to old_keys", len(toMigrate))
	}

	// Remove hints whose target no longer exists (e.g. after a merge deleted the source
	// entry before retargeting was in place). Warn once so the user knows what was cleaned.
	var deadHints []string
	l.AliasToKey.ForEach(func(hint, key string) {
		if !l.EntryExists(key) {
			deadHints = append(deadHints, hint)
		}
	})
	for _, hint := range deadHints {
		l.AliasToKey.Delete(hint)
	}
	if len(deadHints) > 0 {
		l.Progress("  Removed %d dead key alias(s) (target entry no longer exists)", len(deadHints))
	}
}

// CheckOldKeyAliasOverlap warns when the same alias string is registered in both
// OldKeys and AliasToKey with different targets. AddOldKey/AddKeyAlias each only
// guard against ambiguity within their own table, so a old_keys write (e.g.
// demoting a superseded preferredalias) and an unrelated key_aliases write for the
// same string can each succeed independently — leaving the two tables in silent,
// contradictory disagreement about what the string resolves to. Not auto-resolved:
// there is no way to tell which target is actually correct.
func (l *TBibTeXLibrary) CheckOldKeyAliasOverlap() {
	var conflicts []struct{ alias, oldieTarget, hintTarget string }
	l.OldKeys.ForEachPersistent(func(oldie, oldieTarget string) {
		if hintTarget := l.AliasToKey.GetValue(oldie); hintTarget != "" {
			if l.MapEntryKey(hintTarget) != l.MapEntryKey(oldieTarget) {
				conflicts = append(conflicts, struct{ alias, oldieTarget, hintTarget string }{oldie, oldieTarget, hintTarget})
			}
		}
	})
	for _, c := range conflicts {
		l.Warning("Key %q is both a old key (-> %s) and a key alias (-> %s) with different targets — needs manual resolution", c.alias, c.oldieTarget, c.hintTarget)
	}
}

// CheckDblpDuplicates finds pairs of live entries that share the same DBLP key and
// merges them. These arise when dblp_canonical writes fail (SQLITE_BUSY) and a later
// run creates a second entry for a key already present in the library.
// Same DBLP key = same paper, so duplicates are merged without prompting.
func (l *TBibTeXLibrary) CheckDblpDuplicates() {
	rows, err := db.Query(`
		SELECT a.entry_key, b.entry_key
		FROM bib_entries a
		JOIN bib_entries b ON a.value = b.value AND a.entry_key < b.entry_key
		WHERE a.field = ? AND b.field = ?
		  AND EXISTS (SELECT 1 FROM bib_entries WHERE entry_key = a.entry_key AND field = ?)
		  AND EXISTS (SELECT 1 FROM bib_entries WHERE entry_key = b.entry_key AND field = ?)`,
		DBLPField, DBLPField, EntryTypeField, EntryTypeField)
	if err != nil {
		dbInteraction.Warning("CheckDblpDuplicates: %s", err)
		return
	}
	defer rows.Close()

	type pair struct{ a, b string }
	var pairs []pair
	for rows.Next() {
		var a, b string
		if err := rows.Scan(&a, &b); err != nil {
			continue
		}
		pairs = append(pairs, pair{a, b})
	}

	for _, p := range pairs {
		a := l.MapEntryKey(p.a)
		b := l.MapEntryKey(p.b)
		if a != b && l.EntryExists(a) && l.EntryExists(b) {
			l.Progress("Merging duplicate DBLP entries: %s ← %s", a, b)
			beginBibTransaction()
			l.MergeEntries(b, a)
			commitBibTransaction()
		}
	}
}

// CheckMissingPreferredAliases gives every entry without a preferred alias one, when the
// library loads: an entry added by a path that skips the per-entry checks (a batch of
// volumes added with their papers, 2026-12-08) kept none, and a synced file named it by
// its global key. An entry without a type or title is only reported: there is nothing
// to derive an alias from.
func (l *TBibTeXLibrary) CheckMissingPreferredAliases() {
	rows, err := db.Query(`
		SELECT k.entry_key FROM bib_entry_keys k
		WHERE NOT EXISTS (SELECT 1 FROM bib_entries e WHERE e.entry_key = k.entry_key AND e.field = ? AND e.value <> '')`,
		PreferredAliasField)
	if err != nil {
		dbInteraction.Warning("CheckMissingPreferredAliases: %s", err)
		return
	}
	var keys []string
	for rows.Next() {
		var k string
		if rows.Scan(&k) == nil {
			keys = append(keys, k)
		}
	}
	rows.Close()
	for _, k := range keys {
		entry := l.buildEntry(k)
		if !entry.Exists() {
			// Leftovers of an entry merged away (its key now an old key of another): a
			// field written to it afterwards (a crossref, EP-2024-05-25-11-56-09) made a
			// ghost that no page can open or delete. Removed; anything else is reported.
			if into := l.MapEntryKey(k); into != "" && into != k {
				beginBibTransaction()
				deleteBibEntry(k)
				commitBibTransaction()
				l.Progress("  Removed the leftovers of %s, merged into %s", k, into)
				continue
			}
		}
		if !entry.Exists() || entry.FieldValue(TitleField) == "" {
			l.ReportEntryWarning(k, "Entry without a type or title, so without a preferred alias: repair or delete it.")
			continue
		}
		beginBibTransaction()
		l.CheckAndEnforcePreferredAlias(entry)
		commitBibTransaction()
	}
}

// CheckDblpWaivedConsistency removes stale keys from DblpWaived: any key that
// is now an alias, no longer exists, or has since acquired a DBLP key (waiver
// no longer needed).
func (l *TBibTeXLibrary) CheckDblpWaivedConsistency() {
	var stale []string
	l.DblpWaived.ForEach(func(key string, _ bool) {
		if l.MapEntryKey(key) != key || !l.EntryExists(key) {
			stale = append(stale, key)
		} else if l.EntryFieldValueity(key, DBLPField) != "" {
			stale = append(stale, key)
		}
	})
	for _, key := range stale {
		l.DblpWaived.Delete(key)
	}
}

func (l *TBibTeXLibrary) CheckURLRedundance(entry *TBibTeXEntry) {
	url := entry.FieldValue("url")

	if l.IsRedundantURL(url, entry.Key) {
		l.Progress(ProgressRemovedRedundantURL, entry.Key, url)
		l.setEntryField(entry, "url", "")
	}
}

func (l *TBibTeXLibrary) tryGetDOIFromURL(key, field string, foundDOI *string) bool {
	if *foundDOI == "" {
		if URL := l.EntryFieldValueity(key, field); URL != "" {
			var DOIURL = regexp.MustCompile(`^(doi:|http(s|)://(doi.org|dx.doi.org|hdl.handle.net|doi.acm.org|doi.ieeecomputersociety.org|dl.acm.org/doi|onlinelibrary.wiley.com/doi|publications.amsus.org/doi/abs|press.endocrine.org/doi/abs|doi.apa.org/index.cfm?doi=|www.crcnetbase.com/doi/abs|publications.amsus.org/doi/abs|econtent.hogrefe.com/doi/abs|www.mitpressjournals.org/doi/abs|www.atsjournals.org/doi/abs)/)`)

			DOICandidate := DOIURL.ReplaceAllString(URL, "")

			if DOICandidate != URL {
				*foundDOI = DOICandidate

				return true
			}
		}
	}

	return false
}

// Helpers for preferred-alias derivation (deriveAliasBase, derivePreferredAlias, titleKeywords).
var (
	// At least 4 digits (not exactly 4): an organisation/group "surname" can itself
	// contain digits (e.g. "group15"), so the digit run preceding the trailing keyword
	// may be longer than a bare 4-digit year once the year is appended — see the
	// deriveAliasBase digit-preserving fallback for numbered group/org names.
	validPreferredKeyAlias = regexp.MustCompile(`^[a-z]+[0-9]{4,}[a-z]([a-z0-9-]*[a-z0-9])?$`)
	reYearInAlias          = regexp.MustCompile(`[0-9][0-9][0-9][0-9]`)
	stripNonAlphaNum       = regexp.MustCompile(`[^a-z0-9]`)
	allDigits              = regexp.MustCompile(`^[0-9]+$`)

	titleKeywordStopWords = map[string]bool{
		"a": true, "an": true, "the": true, "of": true, "in": true, "on": true,
		"at": true, "to": true, "for": true, "by": true, "and": true, "or": true,
		"with": true, "from": true, "is": true, "are": true, "was": true, "were": true,
		"proceedings": true, "workshop": true, "conference": true, "symposium": true,
		"international": true, "annual": true,
	}
)

// titleKeywords returns all meaningful words from a title, in order, suitable
// for use as the keyword component of a preferred alias.
func titleKeywords(title string) []string {
	words := strings.FieldsFunc(title, func(r rune) bool {
		return r == ' ' || r == ':' || r == ',' || r == '.' || r == '/' || r == '~' || r == '('
	})
	var result []string
	seen := map[string]bool{}
	for _, w := range words {
		if strings.Contains(w, `\unicode{`) {
			continue
		}
		clean := stripNonAlphaNum.ReplaceAllString(TeXStringIndexer(w), "")
		if clean == "" || titleKeywordStopWords[clean] || seen[clean] {
			continue
		}
		if clean[0] >= '0' && clean[0] <= '9' {
			continue
		}
		seen[clean] = true
		result = append(result, clean)
	}
	return result
}

// splitOnUnbracedSpaces splits s on spaces that are outside brace groups,
// so "{Smith Kline}" is kept as a single token.
func splitOnUnbracedSpaces(s string) []string {
	var tokens []string
	var cur strings.Builder
	depth := 0
	for _, r := range s {
		switch r {
		case '{':
			depth++
			cur.WriteRune(r)
		case '}':
			depth--
			cur.WriteRune(r)
		case ' ':
			if depth == 0 {
				if cur.Len() > 0 {
					tokens = append(tokens, cur.String())
					cur.Reset()
				}
			} else {
				cur.WriteRune(r)
			}
		default:
			cur.WriteRune(r)
		}
	}
	if cur.Len() > 0 {
		tokens = append(tokens, cur.String())
	}
	return tokens
}

// deriveAliasBase derives the <surname><year> prefix for a preferred alias.
// For "Last, First" names the surname is everything before the comma.
// For "First … Last" names the surname is the last brace-aware token, so
// "Osvaldo Cair{\'o} Battistutti" → "battistutti" and
// "John {Smith Kline}" → "smithkline".
// Name fallback chain: author → editor → crossref parent author/editor →
// publisher → crossref parent publisher → DBLP venue code (second-to-last segment).
// A publisher gives its first word ("Springer Nature Switzerland" → "springer").
// Year falls back to the crossref parent's year if the entry has none.
// Warns and returns "" if surname or year cannot be determined after all fallbacks.
func (l *TBibTeXLibrary) deriveAliasBase(entry *TBibTeXEntry) string {
	nameField := entry.FieldValue("author")
	if nameField == "" {
		nameField = entry.FieldValue("editor")
	}

	// Load crossref parent once; used as fallback for both name and year.
	var parent *TBibTeXEntry
	if crossrefKey := entry.FieldValue("crossref"); crossrefKey != "" {
		if p := l.buildEntry(l.MapEntryKey(crossrefKey)); p.Exists() {
			parent = p
		}
	}

	if nameField == "" && parent != nil {
		nameField = parent.FieldValue("author")
		if nameField == "" {
			nameField = parent.FieldValue("editor")
		}
	}
	fromPublisher := false
	if nameField == "" {
		nameField = entry.FieldValue("publisher")
		fromPublisher = nameField != ""
	}
	if nameField == "" && parent != nil {
		nameField = parent.FieldValue("publisher")
		fromPublisher = nameField != ""
	}
	// Last resort: venue code from the DBLP key (second-to-last segment,
	// e.g. "bled" from "conf/bled/2006").
	if nameField == "" {
		if dblpKey := entry.FieldValue(DBLPField); dblpKey != "" {
			parts := strings.Split(dblpKey, "/")
			if len(parts) >= 2 {
				nameField = parts[len(parts)-2]
			}
		}
	}
	// Final last resort: use the first title keyword as the name component.
	// derivePreferredAlias will then produce <keyword><year><keyword> (e.g. hello2002hello).
	if nameField == "" {
		if kws := titleKeywords(entry.FieldValue(TitleField)); len(kws) > 0 {
			nameField = kws[0]
		}
	}
	if nameField == "" {
		l.ReportEntryWarning(entry.Key, WarningCannotDeriveAliasNoName)
		return ""
	}

	first := strings.TrimSpace(strings.Split(nameField, " and ")[0])

	var surnameRaw string
	if idx := strings.Index(first, ", "); fromPublisher {
		// A publisher is an organisation, not a person: its first word names it
		// ("Springer Nature Switzerland" → "springer", "Cambridge University Press" →
		// "cambridge"); the last word gave "switzerland" and "press" (2026-11-22).
		tokens := splitOnUnbracedSpaces(first)
		if len(tokens) > 1 && strings.EqualFold(tokens[0], "The") {
			tokens = tokens[1:]
		}
		if len(tokens) == 0 {
			l.Warning(WarningCannotDeriveAliasNoName)
			return ""
		}
		surnameRaw = tokens[0]
	} else if idx >= 0 {
		surnameRaw = first[:idx]
	} else {
		tokens := splitOnUnbracedSpaces(first)
		if len(tokens) == 0 {
			l.Warning(WarningCannotDeriveAliasNoName)
			return ""
		}
		surnameRaw = tokens[len(tokens)-1]
		if allDigits.MatchString(surnameRaw) {
			// A trailing all-digit token (e.g. "Group 20" tokenised as "Group"/"20")
			// is not a real surname — it's an organisation/group name that should
			// have been brace-protected as "{Group 20}" so it wouldn't get split at
			// all. Fall back to the whole name so it still yields a usable alias
			// base ("group20") instead of failing on a bare "20".
			surnameRaw = first
		}
	}

	if strings.Contains(surnameRaw, `\unicode{`) {
		l.ReportEntryWarning(entry.Key, WarningCannotDeriveAliasEmptySurname, surnameRaw)
		return ""
	}
	surname := stripNonAlphaNum.ReplaceAllString(TeXStringIndexer(surnameRaw), "")
	if surname == "" {
		l.ReportEntryWarning(entry.Key, WarningCannotDeriveAliasEmptySurname, surnameRaw)
		return ""
	}

	year := entry.FieldValue("year")
	if !IsValidYear(year) && parent != nil {
		year = parent.FieldValue("year")
	}
	if !IsValidYear(year) {
		l.ReportEntryWarning(entry.Key, WarningCannotDeriveAliasNoYear)
		return ""
	}

	return surname + year
}

// derivePreferredAlias returns the first non-colliding <surname><year><keyword>
// alias candidate. It first tries each single title keyword, then concatenations
// of 2 adjacent keywords, then 3, etc. — so "knowledge" and "graphs" are tried
// individually before "knowledgegraphs" is tried as a compound.
// If all keyword combinations are exhausted (or the title has no usable keywords),
// the last segment of the DBLP key is tried as a final fallback.
// Returns "" if base data is missing (silent) or all approaches are exhausted (warns).
func (l *TBibTeXLibrary) derivePreferredAlias(entry *TBibTeXEntry) string {
	base := l.deriveAliasBase(entry)
	if base == "" {
		return ""
	}

	tryCandidate := func(keyword string) (string, bool) {
		candidate := base + keyword
		if !validPreferredKeyAlias.MatchString(candidate) {
			return "", false
		}
		if target := l.AliasToKey.GetValue(candidate); target != "" && l.MapEntryKey(target) != entry.Key {
			return "", false
		}
		return candidate, true
	}

	// For bookish entries with a DBLP key, try the venue code (second-to-last
	// DBLP segment, e.g. "bled" from "conf/bled/2006") as the first keyword
	// candidate before falling back to title keywords.
	if BibTeXBookish.Contains(entry.FieldValue(EntryTypeField)) {
		if dblpKey := entry.FieldValue(DBLPField); dblpKey != "" {
			parts := strings.Split(dblpKey, "/")
			if len(parts) >= 2 && (parts[0] == "conf" || parts[0] == "journals") {
				keyword := stripNonAlphaNum.ReplaceAllString(TeXStringIndexer(parts[len(parts)-2]), "")
				if candidate, ok := tryCandidate(keyword); ok {
					return candidate
				}
			}
		}
	}

	keywords := titleKeywords(entry.FieldValue(TitleField))
	for length := 1; length <= len(keywords); length++ {
		for start := 0; start+length <= len(keywords); start++ {
			if candidate, ok := tryCandidate(strings.Join(keywords[start:start+length], "")); ok {
				return candidate
			}
		}
	}

	// Last resort: last two segments of the DBLP key joined
	// (e.g. "icac/X05a" → "icacx05a" from "conf/icac/X05a").
	if dblpKey := entry.FieldValue(DBLPField); dblpKey != "" {
		parts := strings.Split(dblpKey, "/")
		suffix := parts[len(parts)-1]
		if len(parts) >= 2 {
			suffix = parts[len(parts)-2] + suffix
		}
		keyword := stripNonAlphaNum.ReplaceAllString(TeXStringIndexer(suffix), "")
		if candidate, ok := tryCandidate(keyword); ok {
			return candidate
		}
	}

	if len(keywords) == 0 {
		l.ReportEntryWarning(entry.Key, WarningNoTitleKeywordsForPreferredAlias, base)
	} else {
		l.ReportEntryWarning(entry.Key, WarningCannotDeriveUniquePreferredAlias, base)
	}
	return ""
}

// setPreferredAlias sets alias as the preferred alias for entry, registering it
// in AliasToKey. Preferred aliases are shorthand names and belong in key_aliases,
// not old_keys (which is for old EP canonical keys only).
func (l *TBibTeXLibrary) setPreferredAlias(entry *TBibTeXEntry, alias string) {
	l.setEntryField(entry, PreferredAliasField, alias)
	l.AddKeyAlias(alias, entry.Key)
}

// CheckAndEnforcePreferredAlias validates and, when possible, corrects the preferred alias.
// Format rule: ^[a-z]+[0-9][0-9][0-9][0-9][a-z]([a-z0-9-]*[a-z0-9])?$  e.g. gordijn2002e3value or balau2026human-ai-balance
func (l *TBibTeXLibrary) CheckAndEnforcePreferredAlias(entry *TBibTeXEntry) {
	alias := entry.FieldValue(PreferredAliasField)

	if alias != "" {
		// Cross-check: alias must be registered as a hint.
		if !l.AliasToKey.Contains(alias) {
			l.AddKeyAlias(alias, entry.Key)
		}

		if validPreferredKeyAlias.MatchString(alias) {
			return
		}

		// Non-compliant alias: warn, try to derive a valid replacement.
		l.ReportEntryWarning(entry.Key, WarningInvalidPreferredKeyAlias, alias)
		if derived := l.derivePreferredAlias(entry); derived != "" {
			// Keep old non-compliant alias as a hint; set the derived one.
			l.setPreferredAlias(entry, derived)
			l.Progress(ProgressGeneratedPreferredAlias, derived, entry.Key)
		}
		return
	}

	if derived := l.derivePreferredAlias(entry); derived != "" {
		l.setPreferredAlias(entry, derived)
		l.Progress(ProgressGeneratedPreferredAlias, derived, entry.Key)
	}
}

func (l *TBibTeXLibrary) CheckTitlePresence(entry *TBibTeXEntry) {
	if entry.FieldValue(TitleField) == "" {
		l.ReportEntryWarning(entry.Key, WarningEmptyTitle)
	}
}

func (l *TBibTeXLibrary) CheckDOIPresence(entry *TBibTeXEntry) {
	foundDOI := entry.FieldValue("doi")

	if foundDOI == "" {
		if l.tryGetDOIFromURL(entry.Key, "url", &foundDOI) {
			if ok, _ := doiVerdict(entry.Key, foundDOI); !ok {
				return // a URL whose DOI is not registered (e.g. ACM's 10.5555/…): nothing to say (Erik, 2026-12-01)
			}
			l.Progress("Entry %s: extracted DOI from URL: %s", entry.Key, foundDOI)
			l.setEntryField(entry, "doi", foundDOI)
		}
	}
}

// noteURLPattern matches a \url{...} command embedded in a note field,
// optionally followed by whitespace-only brackets "[ ]" or "[]" (empty placeholder
// left by authors who confused \url{} with \href{}{} syntax). Brackets that
// contain actual text (e.g. "[Accessed: 2023-01-15]") are NOT consumed so that
// CheckNoteAccessed can still extract the date from what remains.
// Capturing group 1 is the raw URL content (may have leading/trailing whitespace).
var noteURLPattern = regexp.MustCompile(`\\url\{([^}]*)\}(?:\s*\[\s*\])?`)

// findNoteURL finds the first \url{...} in s and returns its position plus the trimmed URL.
// Returns (matchStart, matchEnd, url) where matchStart==-1 means no match, url=="" means
// the braces were empty (no action needed).
func findNoteURL(s string) (start, end int, url string) {
	m := noteURLPattern.FindStringSubmatchIndex(s)
	if m == nil {
		return -1, -1, ""
	}
	return m[0], m[1], strings.TrimSpace(s[m[2]:m[3]])
}

// applyNoteURLFix extracts the first \url{...} from the note field of a raw fields map,
// removes it from the note in-place (reusing stripAccessedSpan for separator cleanup),
// and returns the trimmed URL. Returns "" when no \url{} is present or the braces are empty.
func applyNoteURLFix(fields map[string]string) string {
	note := fields["note"]
	if note == "" {
		return ""
	}
	start, end, url := findNoteURL(note)
	if start == -1 || url == "" {
		return ""
	}
	fields["note"] = stripAccessedSpan(note, start, end)
	return url
}

// CheckNoteURL detects \url{...} embedded in the note field and handles it:
//   - No url field set → promote the embedded URL to the url field and clean the note.
//   - url field matches embedded URL → remove from note (redundant, silent).
//   - extracted URL is a DOI URL matching the doi field → remove from note (redundant, silent).
//   - url field differs and not DOI-redundant → remove from note, report warning.
//
// Called before CheckNoteAccessed (so the url field is set when urldate promotion is
// evaluated), before CheckURLRedundance (so the promoted URL feeds into the redundancy
// check), and before CheckYearFromURLDate (so the url field is established before the
// year is derived).
func (l *TBibTeXLibrary) CheckNoteURL(entry *TBibTeXEntry) {
	existingURL := entry.FieldValue("url")
	extractedURL := applyNoteURLFix(entry.Fields)
	if extractedURL == "" {
		return
	}
	l.setEntryField(entry, "note", entry.Fields["note"])

	switch {
	case existingURL == "":
		l.setEntryField(entry, "url", extractedURL)
	case strings.EqualFold(existingURL, extractedURL):
		// Redundant: url field already has this URL; note cleaned above is enough.
	case l.IsRedundantURL(extractedURL, entry.Key):
		// The note URL is just the doi field as a URL (https://doi.org/<doi>);
		// the doi field already captures this information — remove from note silently.
	default:
		l.ReportEntryWarning(entry.Key,
			`note contains \url{%s} but url field already has %s; removed from note`,
			extractedURL, existingURL)
	}
}

// CheckHowPublishedURL detects \url{...} embedded in the howpublished field and
// handles it the same way CheckNoteURL handles the note field:
//   - No url field set → promote the embedded URL to the url field and clean howpublished.
//   - url field matches embedded URL → remove from howpublished (redundant, silent).
//   - extracted URL is a DOI URL matching the doi field → remove silently.
//   - url field differs and not DOI-redundant → remove from howpublished, report warning.
//
// Called before CheckNoteAccessed and CheckURLPlausibility so that the extracted
// URL is established before urldate derivation occurs.
func (l *TBibTeXLibrary) CheckHowPublishedURL(entry *TBibTeXEntry) {
	how := entry.Fields["howpublished"]
	if how == "" {
		return
	}
	existingURL := entry.FieldValue("url")
	start, end, extractedURL := findNoteURL(how)
	if start == -1 || extractedURL == "" {
		return
	}
	cleaned := stripAccessedSpan(how, start, end)

	// If an access date remains in howpublished after the URL is stripped, promote it
	// to urldate (when not already set) and remove it from howpublished.
	if aStart, aEnd, isoDate := findAccessedDate(cleaned); aStart != -1 {
		cleaned = stripAccessedSpan(cleaned, aStart, aEnd)
		if entry.Fields["urldate"] == "" {
			entry.Fields["urldate"] = isoDate
			l.setEntryField(entry, "urldate", isoDate)
		}
	}

	entry.Fields["howpublished"] = cleaned
	l.setEntryField(entry, "howpublished", cleaned)

	switch {
	case existingURL == "":
		l.setEntryField(entry, "url", extractedURL)
	case strings.EqualFold(existingURL, extractedURL):
		// Redundant: url field already has this URL; howpublished cleaned above is enough.
	case l.IsRedundantURL(extractedURL, entry.Key):
		// The howpublished URL is just the doi field as a URL; remove silently.
	default:
		l.ReportEntryWarning(entry.Key,
			`howpublished contains \url{%s} but url field already has %s; removed from howpublished`,
			extractedURL, existingURL)
	}
}

// Accessed-date patterns, tried in order.
// accessedPatternYMD: YYYY-MM-DD / YYYY.MM.DD / YYYY/MM/DD (also single-digit month/day)
// accessedPatternYMonD: YYYY-Mon-DD (e.g. "2021-Nov-21")
// accessedPatternWords: DD MonthName YYYY (e.g. "14 June 2013", "5-Jul-2025", "1st May 2020")
// accessedPatternWordsAmerican: MonthName DD, YYYY (e.g. "February 24, 2025", "February 1st, 2023")
// accessedPatternDMY: DD.MM.YYYY / DD-MM-YYYY / DD/MM/YYYY
// Month names may be abbreviated ("Jul", "Sept."). The prefix: "Accessed", "Visited",
// optionally "URL", "last" before and "on" after it (Erik, 2026-11-30: "Last visited
// 5-Jul-2025" from harvested files), or the German "abgerufen am". An optional
// surrounding [...] is consumed so the bracket residue is removed.
var (
	accessedPrefix = `(?i)\[?\s*(?:(?:url\s+)?(?:last\s+)?(?:accessed|visited)(?:\s+on)?\s*:?|abgerufen\s+am)\s*`
	accessedMonth  = `(jan(?:uary)?|feb(?:ruary)?|mar(?:ch)?|apr(?:il)?|may|june?|july?|aug(?:ust)?|sep(?:t(?:ember)?)?|oct(?:ober)?|nov(?:ember)?|dec(?:ember)?)`

	accessedPatternYMD = regexp.MustCompile(
		accessedPrefix + `(\d{4})[./-](\d{1,2})[./-](\d{1,2})\b\s*\]?`,
	)
	accessedPatternYMonD = regexp.MustCompile(
		accessedPrefix + `(\d{4})-` + accessedMonth + `\.?-(\d{1,2})\b\s*\]?`,
	)
	accessedPatternDMY = regexp.MustCompile(
		accessedPrefix + `(\d{1,2})[./-](\d{1,2})[./-](\d{4})\s*\]?`,
	)
	accessedPatternWords = regexp.MustCompile(
		accessedPrefix + `(\d{1,2})(?:st|nd|rd|th)?[\s-]+` + accessedMonth + `\.?[\s-]+(\d{4})\s*\]?`,
	)
	accessedPatternWordsAmerican = regexp.MustCompile(
		accessedPrefix + accessedMonth + `\.?\s+(\d{1,2})(?:st|nd|rd|th)?,?\s+(\d{4})\s*\]?`,
	)

	monthNameToNumber = map[string]string{
		"jan": "01", "feb": "02", "mar": "03", "apr": "04",
		"may": "05", "jun": "06", "jul": "07", "aug": "08",
		"sep": "09", "oct": "10", "nov": "11", "dec": "12",
	}
)

// accessedMonthNumber is the number ("07") of a month name or its abbreviation.
func accessedMonthNumber(name string) (string, bool) {
	name = strings.ToLower(name)
	if len(name) < 3 {
		return "", false
	}
	mon, ok := monthNameToNumber[name[:3]]
	return mon, ok
}

// pad2 is a day or month number with two digits.
func pad2(n string) string {
	if len(n) == 1 {
		return "0" + n
	}
	return n
}

// findAccessedDate tries all recognised Accessed-date patterns against s.
// Returns (matchStart, matchEnd, isoDate) where matchStart==-1 means no match.
func findAccessedDate(s string) (start, end int, isoDate string) {
	// YYYY-MM-DD (or YYYY.MM.DD etc.)
	if m := accessedPatternYMD.FindStringSubmatchIndex(s); m != nil {
		y, mo, d := s[m[2]:m[3]], s[m[4]:m[5]], s[m[6]:m[7]]
		return m[0], m[1], y + "-" + pad2(mo) + "-" + pad2(d)
	}
	// YYYY-Mon-DD
	if m := accessedPatternYMonD.FindStringSubmatchIndex(s); m != nil {
		if mon, ok := accessedMonthNumber(s[m[4]:m[5]]); ok {
			return m[0], m[1], s[m[2]:m[3]] + "-" + mon + "-" + pad2(s[m[6]:m[7]])
		}
	}
	// DD MonthName YYYY  — try before DMY so "14 June 2013" doesn't partially match DMY
	if m := accessedPatternWords.FindStringSubmatchIndex(s); m != nil {
		if mon, ok := accessedMonthNumber(s[m[4]:m[5]]); ok {
			return m[0], m[1], s[m[6]:m[7]] + "-" + mon + "-" + pad2(s[m[2]:m[3]])
		}
	}
	// MonthName DD, YYYY  (American order — e.g. "February 24, 2025")
	if m := accessedPatternWordsAmerican.FindStringSubmatchIndex(s); m != nil {
		if mon, ok := accessedMonthNumber(s[m[2]:m[3]]); ok {
			return m[0], m[1], s[m[6]:m[7]] + "-" + mon + "-" + pad2(s[m[4]:m[5]])
		}
	}
	// DD.MM.YYYY
	if m := accessedPatternDMY.FindStringSubmatchIndex(s); m != nil {
		d, mo, y := s[m[2]:m[3]], s[m[4]:m[5]], s[m[6]:m[7]]
		return m[0], m[1], y + "-" + pad2(mo) + "-" + pad2(d)
	}
	return -1, -1, ""
}

// stripAccessedSpan removes the matched span [start:end] from s, along with any
// adjacent separators, and returns the cleaned string. If the result is only empty
// braces (e.g. "{}" or "{{}}"), returns "".
func stripAccessedSpan(s string, start, end int) string {
	cleaned := s[:start]
	if end < len(s) {
		rest := strings.TrimLeft(s[end:], " ,;.")
		if cleaned != "" && rest != "" {
			cleaned = strings.TrimRight(cleaned, " ,;.") + " " + rest
		} else {
			cleaned += rest
		}
	}
	cleaned = strings.TrimSpace(cleaned)
	// Collapse empty-brace residue: "{}", "{{}}", "{ }", "{{  }}", etc.
	// If stripping all braces and whitespace leaves nothing, the field is empty.
	if strings.Trim(cleaned, "{} \t") == "" {
		return ""
	}
	return cleaned
}

// applyNoteAccessedFix extracts an "Accessed: date" span from a raw fields map.
// Cleans the note in-place and sets urldate when appropriate (URL present, no stable
// identifier, urldate not already set). Returns the extracted ISO date, or "".
// Used for pre-normalising harvest candidates before display, and by CheckNoteAccessed.
func applyNoteAccessedFix(fields map[string]string) string {
	note := fields["note"]
	if note == "" {
		return ""
	}
	start, end, isoDate := findAccessedDate(note)
	if start == -1 {
		return ""
	}
	fields["note"] = stripAccessedSpan(note, start, end)

	if fields["url"] != "" &&
		fields[DBLPField] == "" &&
		fields["doi"] == "" &&
		fields["isbn"] == "" &&
		fields["issn"] == "" &&
		fields["urldate"] == "" {
		fields["urldate"] = isoDate
	}
	return isoDate
}

// CheckNoteAccessed detects "Accessed: YYYY-MM-DD" (and variants) in the note field,
// promotes the date to urldate when appropriate, and removes the accessed span from
// the note. Called before CheckURLDateNeed so the derived urldate feeds into that
// check, and before CheckYearFromURLDate so the promoted urldate is available for
// year derivation.
func (l *TBibTeXLibrary) CheckNoteAccessed(entry *TBibTeXEntry) {
	existing := entry.FieldValue("urldate")
	isoDate := applyNoteAccessedFix(entry.Fields)
	if isoDate == "" {
		return
	}

	// Always write the cleaned note back to the DB, regardless of urldate outcome.
	l.setEntryField(entry, "note", entry.Fields["note"])

	if existing != "" && existing != isoDate {
		// Auto-accept the later date: YYYY-MM-DD strings order lexicographically.
		if isoDate > existing {
			l.setEntryField(entry, "urldate", isoDate)
		}
		// existing >= isoDate: keep existing (already in DB; in-memory map correct).
		return
	}

	// No conflict: sync urldate to DB if applyNoteAccessedFix set it.
	if entry.Fields["urldate"] != existing {
		l.setEntryField(entry, "urldate", entry.Fields["urldate"])
	}
}

func (l *TBibTeXLibrary) CheckURLDateNeed(entry *TBibTeXEntry) {
	if entry.FieldValue("urldate") != "" {
		if entry.FieldValue("url") == "" ||
			entry.FieldValue(DBLPField) != "" ||
			entry.FieldValue("doi") != "" ||
			entry.FieldValue("isbn") != "" ||
			entry.FieldValue("issn") != "" {

			// In these cases, we do not need an urldate
			l.setEntryField(entry, "urldate", "")
		}
	}
}

func (l *TBibTeXLibrary) CheckBookishTitles(entry *TBibTeXEntry) {
	if !BibTeXBookish.Contains(entry.EntryType()) {
		return
	}

	title := entry.FieldValue(TitleField)
	booktitle := entry.FieldValue("booktitle")

	if title == booktitle {
		return
	}

	if booktitle == "" {
		l.setEntryField(entry, "booktitle", title)
		return
	}

	if title == "" {
		l.setEntryField(entry, TitleField, booktitle)
		return
	}

	// Both non-empty and different: title is authoritative for bookish entries,
	// booktitle always follows it. Previously this resolved via MaybeResolveFieldValue,
	// which — keyed on field "booktitle" — could pull in a stale alias decision
	// recorded against booktitle from an earlier, unrelated resolution (e.g. a prior
	// DBLP challenge on booktitle alone), silently reverting a freshly-corrected title
	// back to old text with no question asked.
	l.setEntryField(entry, "booktitle", title)
	// if strings.Contains(l.EntryFields[key]["booktitle"], "proc.") || strings.Contains(l.EntryFields[key]["booktitle"], "Proc.") ||
	//
	//		strings.Contains(l.EntryFields[key]["booktitle"], "proceedings") || strings.Contains(l.EntryFields[key]["booktitle"], "Proceedings") ||
	//		strings.Contains(l.EntryFields[key]["booktitle"], "workshop") || strings.Contains(l.EntryFields[key]["booktitle"], "Workshop") ||
	//		strings.Contains(l.EntryFields[key]["booktitle"], "conference") || strings.Contains(l.EntryFields[key]["booktitle"], "Conference") {
	//		if l.EntryFields[key][TitleField] == l.EntryFields[key]["booktitle"] {
	//			if entryType != "proceedings" {
	//				fmt.Println("Expected a proceedings", key)
	//				l.SetEntryType(key, "proceedings")
	//			}
	//		} else {
	//			if entryType != "inproceedings" {
	//				fmt.Println("Expected an inproceedings", key)
	//				l.SetEntryType(key, "inproceedings")
	//			}
	//		}
	//	}
}

// Harmonize with tryGetDOIFromURL ???
// Config based ... needs a bit of work I guess ....
// trimPrefixFold is s without prefix, matched regardless of case; s itself when it does
// not start with it.
func trimPrefixFold(s, prefix string) string {
	if len(s) >= len(prefix) && strings.EqualFold(s[:len(prefix)], prefix) {
		return s[len(prefix):]
	}
	return s
}

// CheckDOIDot warns about a DOI ending in a dot, as a sloppy import leaves it
// ("10.2307/248698."; step 25).
func (l *TBibTeXLibrary) CheckDOIDot(entry *TBibTeXEntry) {
	if doi := entry.FieldValue("doi"); strings.HasSuffix(doi, ".") {
		l.ReportEntryWarning(entry.Key, "DOI ends in a dot: %q.", doi)
	}
}

func (l *TBibTeXLibrary) CheckEPrint(entry *TBibTeXEntry) {
	EPrintTypeValueity := strings.ToLower(entry.FieldValue("eprinttype"))
	EPrintValueity := entry.FieldValue("eprint")

	DOIValueity := entry.FieldValue("doi")
	URLValueity := entry.FieldValue("url")

	DOIValueLower := strings.ToLower(DOIValueity)
	URLValueLower := strings.ToLower(URLValueity)

	OnArXive := EPrintTypeValueity == "arxiv" ||
		/*   */ strings.HasPrefix(DOIValueLower, "10.48550/") ||
		/*   */ strings.HasPrefix(URLValueLower, "https://arxiv.org/abs/") ||
		/*   */ strings.HasPrefix(URLValueLower, "https://doi.org/10.48550/")

	OnJstor := EPrintTypeValueity == "jstor" ||
		/*   */ strings.HasPrefix(DOIValueLower, "10.2307/") ||
		/*   */ strings.HasPrefix(URLValueLower, "https://doi.org/10.2307/") ||
		/*   */ strings.HasPrefix(URLValueLower, "http://www.jstor.org/stable/") ||
		/*   */ strings.HasPrefix(URLValueLower, "https://www.jstor.org/stable/")

	switch {
	case OnArXive:
		// The eprint as given, but for an "arXiv:" before it (step 25: no longer
		// lowercased); else from an arXiv DOI or URL.
		EPrintValue := trimPrefixFold(EPrintValueity, "arxiv:")
		if EPrintValue == "" {
			EPrintValue = trimPrefixFold(DOIValueity, "10.48550/arxiv.")
			if EPrintValue == DOIValueity {
				EPrintValue = ""
			}
		}
		if EPrintValue == "" {
			EPrintValue = trimPrefixFold(URLValueity, "https://arxiv.org/abs/")
			if EPrintValue == URLValueity {
				EPrintValue = ""
			}
		}

		if EPrintValue == "" {
			l.ReportEntryWarning(entry.Key, "Not able to find eprint data.")
		} else if DOIValueity == "" {
			DOIValueity = "10.48550/arXiv." + EPrintValue
		}

		l.setEntryField(entry, "eprinttype", "arXiv")
		l.setEntryField(entry, "eprint", EPrintValue)
		l.setEntryField(entry, "doi", DOIValueity)

	case OnJstor:
		// The eprint as given; else from a JSTOR DOI or URL (step 25: before, any DOI
		// became the eprint, and the URL branches read the empty value).
		EPrintValue := EPrintValueity
		for _, from := range []struct{ value, prefix string }{
			{DOIValueity, "10.2307/"},
			{URLValueity, "https://doi.org/10.2307/"},
			{URLValueity, "http://www.jstor.org/stable/"},
			{URLValueity, "https://www.jstor.org/stable/"},
		} {
			if EPrintValue == "" {
				if id := trimPrefixFold(from.value, from.prefix); id != from.value {
					EPrintValue = id
				}
			}
		}

		if EPrintValue == "" {
			l.ReportEntryWarning(entry.Key, "Not able to find eprint data.")
		}

		l.setEntryField(entry, "eprinttype", "jstor")
		l.setEntryField(entry, "eprint", EPrintValue)

	default:
		if (EPrintTypeValueity != "" && EPrintValueity == "") || (EPrintTypeValueity == "" && EPrintValueity != "") {
			l.setEntryField(entry, "eprinttype", "")
			l.setEntryField(entry, "eprint", "")
		}
	}
}

func (l *TBibTeXLibrary) CheckISBNFromDOI(entry *TBibTeXEntry) {
	DOIValueity := entry.FieldValue("doi")
	if !strings.HasPrefix(DOIValueity, "10.1007/978-") {
		return
	}

	ISBNCandidate := strings.ReplaceAll(DOIValueity, "10.1007/", "")
	if !IsValidISBN(ISBNCandidate) {
		return
	}

	crossrefRAW := entry.FieldValue("crossref")
	if crossrefRAW == "" {
		l.UpdateEntryFieldAlias(entry.Key, "isbn", entry.FieldValue("isbn"), ISBNCandidate)
		l.setEntryField(entry, "isbn", ISBNCandidate)
		return
	}

	// The doi is a book-level Springer doi; isbn belongs on the parent, not this child.
	crossrefKey := l.MapEntryKey(crossrefRAW)
	if crossrefKey == "" {
		crossrefKey = crossrefRAW
	}
	crossrefEntry := l.buildEntry(crossrefKey)
	if !crossrefEntry.Exists() {
		return
	}
	parentISBN := crossrefEntry.FieldValue("isbn")
	switch {
	case parentISBN == "":
		l.UpdateEntryFieldAlias(crossrefKey, "isbn", "", ISBNCandidate)
		l.setEntryField(crossrefEntry, "isbn", ISBNCandidate)
		l.deleteEntryField(entry, "doi")
	case parentISBN == ISBNCandidate:
		// doi already accounted for on parent; child doi will be cleaned by CheckCrossrefDOI
	default:
		l.ReportEntryWarning(entry.Key, WarningISBNMismatchFromCrossrefDOI, crossrefKey, ISBNCandidate, parentISBN)
		l.EntryInvolvedInWarning(crossrefKey)
	}
}

func (l *TBibTeXLibrary) CheckCrossrefInheritableField(crossrefEntry, entry *TBibTeXEntry, field string) {
	if BibTeXMustInheritFields.Contains(field) {
		if challenge, hasChallenge := entry.Fields[field]; hasChallenge {
			parentValue := crossrefEntry.FieldValue(field)
			var target string
			if parentValue == "" {
				// Parent has no value: silently move child's value up — no question needed.
				target = challenge
			} else {
				target = l.MaybeResolveFieldValue(crossrefEntry.Key, entry.Key, field, challenge, parentValue)
			}

			if target != "" {
				l.setEntryField(crossrefEntry, field, target)
			}

			if field == "booktitle" {
				currentTitle := crossrefEntry.FieldValue(TitleField)
				var newTitle string
				if currentTitle == "" {
					newTitle = target
				} else {
					newTitle = l.MaybeResolveFieldValue(crossrefEntry.Key, entry.Key, field, target, currentTitle)
				}

				if currentTitle != newTitle {
					l.TitleIndex.DeleteValueFromStringSetMap(TeXStringIndexer(currentTitle), crossrefEntry.Key)

					l.setEntryField(crossrefEntry, TitleField, newTitle)
					l.TitleIndex.AddValueToStringSetMap(TeXStringIndexer(newTitle), crossrefEntry.Key)
				}
			}

			for otherChallenger := range l.EntryFieldSourceToTarget[entry.Key][field] {
				l.AddEntryFieldAlias(crossrefEntry.Key, field, otherChallenger, target, false)
			}

			// Always clear the child's copy of a MustInheritField — the child is not
			// permitted to hold it regardless of how the parent/child resolution went.
			// The pre-DB-migration code never hit the empty-parent case (both sides were
			// always populated from the bib file), so `target` was always non-empty and
			// the guard was never needed. In DB-primary mode entries can be added
			// individually, so the parent may lack the field → target can be "" →
			// the guard would wrongly preserve the child's copy.
			l.deleteEntryField(entry, field)
			delete(l.EntryFieldSourceToTarget[entry.Key], field)
		}
	} else if BibTeXMayInheritFields.Contains(field) {
		if crossrefValue, hasCrossrefValue := crossrefEntry.Fields[field]; hasCrossrefValue {
			// No need to override the child value, when it is the same as the parent's value
			if crossrefValue == entry.Fields[field] {
				l.setEntryField(entry, field, "")
			}
		}
	}
}

// CheckCrossrefDOI drops the child's DOI when it is the parent's ISBN-based Springer DOI.
// The may-inherit logic handles the case where the parent explicitly stores the same DOI;
// this covers the case where the parent has an isbn but no doi field.
func (l *TBibTeXLibrary) CheckCrossrefDOI(crossrefEntry, entry *TBibTeXEntry) {
	childDOI := entry.FieldValue("doi")
	if childDOI == "" {
		return
	}
	parentISBN := crossrefEntry.FieldValue("isbn")
	if parentISBN != "" && childDOI == "10.1007/"+parentISBN {
		l.deleteEntryField(entry, "doi")
	}
}

func (l *TBibTeXLibrary) CheckCrossref(entry *TBibTeXEntry) {
	entryType := entry.EntryType()
	crossrefetyRAW := entry.FieldValue("crossref")

	crossrefety := l.MapEntryKey(crossrefetyRAW)
	if crossrefety == "" {
		crossrefety = crossrefetyRAW
	}
	// A crossref by alias (a harvested bib file names the parent by its preferred
	// alias, "society2008aswec"): the alias is a key alias, not a old_key, so
	// MapEntryKey left it as it was and the check reported the target missing
	// (2026-11-22). Resolve it through the hints, and store the library key.
	if crossrefety != "" && !l.EntryExists(crossrefety) {
		if hinted := l.MapEntryKey(l.AliasToKey.GetValue(crossrefety)); hinted != "" && l.EntryExists(hinted) {
			crossrefety = hinted
		}
	}
	if crossrefety != crossrefetyRAW && crossrefety != "" && l.EntryExists(crossrefety) {
		l.setEntryField(entry, "crossref", crossrefety)
	}

	if crossrefety == entry.Key {
		l.ReportEntryWarning(entry.Key, "Found self-referencing crossref; cleaned up.")
		l.setEntryField(entry, "crossref", "")
		crossrefety = ""
	}

	if allowedCrossrefType, hasAllowedCrossrefType := BibTeXCrossrefType[entryType]; hasAllowedCrossrefType {
		if crossrefety != "" {
			if CrossrefType := l.EntryType(crossrefety); CrossrefType != "" {
				if allowedCrossrefType == CrossrefType {
					crossrefEntry := l.buildEntry(crossrefety)
					for field := range BibTeXInheritableFields.Elements() {
						if l.QuitWasRequested() {
							break
						}
						l.CheckCrossrefInheritableField(crossrefEntry, entry, field)
					}

					l.CheckCrossrefDOI(crossrefEntry, entry)
					l.CheckBookishTitles(crossrefEntry)
				} else {
					l.ReportEntryWarning(entry.Key, "Crossref to %s (%s) does not comply to typing rules.", crossrefety, CrossrefType)
					l.EntryInvolvedInWarning(crossrefety)
				}
			} else {
				l.ReportEntryWarning(entry.Key, "Crossref target %s does not exist.", crossrefety)
			}
		}
	} else if crossrefety != "" {
		l.ReportEntryWarning(entry.Key, "Entry type %s does not support crossref (pointing to %s).", entryType, crossrefety)
		l.EntryInvolvedInWarning(crossrefety)
	}
}

// // How does this relate???
//
//	func (l *TBibTeXLibrary) CheckFileReferences(key, otherKey string) {
//		upsertBibEntryField(key, LocalURLField, l.ResolveFileReferences(key, otherKey))
//	}
func (l *TBibTeXLibrary) CheckFileReference(entry *TBibTeXEntry) {
	l.setEntryField(entry, LocalURLField, l.ResolveFileReferences(entry.Key, entry.Key))
}

func (l *TBibTeXLibrary) CheckISSN(entry *TBibTeXEntry) {
	issn := entry.FieldValue("issn")

	if issn == "" || IsValidISSN(issn) {
		return
	}

	l.ReportEntryWarning(entry.Key, WarningBadISSN, issn)
}

func (l *TBibTeXLibrary) CheckISBN(entry *TBibTeXEntry) {
	isbn := entry.FieldValue("isbn")

	if isbn == "" || IsValidISBN(isbn) {
		return
	}

	if IsValidISSN(isbn) {
		l.Progress("Moving ISSN-shaped isbn %q to issn field for %s", isbn, entry.Key)
		l.setEntryField(entry, "issn", isbn)
		l.deleteEntryField(entry, "isbn")
		return
	}

	l.ReportEntryWarning(entry.Key, WarningBadISBN, isbn)
}

// CheckISSNRedundance drops the issn when the entry has a valid isbn: the isbn
// identifies the volume itself, so the series ISSN is only clutter. Runs after
// CheckISBN, which may first move an ISSN-shaped isbn into the issn field.
func (l *TBibTeXLibrary) CheckISSNRedundance(entry *TBibTeXEntry) {
	issn := entry.FieldValue("issn")

	if issn == "" || !IsValidISBN(entry.FieldValue("isbn")) {
		return
	}

	l.Progress(ProgressRemovedRedundantISSN, entry.Key, issn)
	l.deleteEntryField(entry, "issn")
}

func (l *TBibTeXLibrary) CheckChapter(entry *TBibTeXEntry) {
	chapter := entry.FieldValue("chapter")
	if chapter == "" || IsValidChapter(chapter) {
		return
	}
	l.ReportEntryWarning(entry.Key, "Non-numeric chapter %q (must be Arabic or Roman numeral)", chapter)
}

// CheckYearFromURLDate derives the year from the urldate when the year field is
// absent or invalid, but only for standalone entries (no crossref). For crossref
// children, urldate is an access date — publication year must come from the parent.
// Must run after CheckNoteAccessed so that a urldate promoted from the note field
// is available here.
func (l *TBibTeXLibrary) CheckYearFromURLDate(entry *TBibTeXEntry) {
	if entry.FieldValue("crossref") != "" {
		return
	}

	year := entry.FieldValue("year")
	if year != "" && IsValidYear(year) {
		return
	}

	urldate := entry.FieldValue("urldate")
	if len(urldate) >= 4 && IsValidYear(urldate[:4]) {
		l.setEntryField(entry, "year", urldate[:4])
	}
}

func (l *TBibTeXLibrary) CheckYear(entry *TBibTeXEntry) {
	year := entry.FieldValue("year")

	if year == "" || IsValidYear(year) {
		return
	}

	l.ReportEntryWarning(entry.Key, WarningBadYear, year)
}

var (
	urlDateDMY      = regexp.MustCompile(`^(\d{2})[./-](\d{2})[./-](\d{4})$`)
	urlDateYMDSlash = regexp.MustCompile(`^(\d{4})/(\d{2})/(\d{2})$`)
	urlDatePrefix   = regexp.MustCompile(`(?i)^(accessed|last accessed|last visited|zugegriffen|abgerufen|aufgerufen)[:\s]+`)
)

// normaliseURLDate attempts to convert common non-ISO urldate formats to YYYY-MM-DD.
// It strips access-verb prefixes (English and German) then tries DD.MM.YYYY,
// DD/MM/YYYY, and YYYY/MM/DD. Returns the normalised date and true on success.
func normaliseURLDate(date string) (string, bool) {
	trimmed := urlDatePrefix.ReplaceAllString(strings.TrimSpace(date), "")
	trimmed = strings.TrimSpace(trimmed)
	if m := urlDateDMY.FindStringSubmatch(trimmed); m != nil {
		return m[3] + "-" + m[2] + "-" + m[1], true
	}
	if m := urlDateYMDSlash.FindStringSubmatch(trimmed); m != nil {
		return m[1] + "-" + m[2] + "-" + m[3], true
	}
	return "", false
}

func (l *TBibTeXLibrary) CheckURLDate(entry *TBibTeXEntry) {
	date := entry.FieldValue("urldate")

	if date == "" || IsValidDate(date) {
		return
	}

	if normalised, ok := normaliseURLDate(date); ok && IsValidDate(normalised) {
		l.setEntryField(entry, "urldate", normalised)
		return
	}

	l.ReportEntryWarning(entry.Key, WarningBadDate, date)
}

func (l *TBibTeXLibrary) CheckWithdrawn(entry *TBibTeXEntry) {
	date := entry.FieldValue("withdrawn")
	if date == "" {
		return
	}

	if !IsValidDate(date) {
		l.ReportEntryWarning(entry.Key, "Invalid date %q in withdrawn field.", date)
		return
	}

	if entry.FieldValue("author") != "{Withdrawn publication}" {
		if l.WarningYesNoQuestion("Set author to {Withdrawn publication}", "Entry %s has withdrawn date but author is not {Withdrawn publication}", entry.Key) {
			l.setEntryField(entry, "author", "{Withdrawn publication}")
			if entry.FieldValue("note") == "Withdrawn." {
				l.setEntryField(entry, "note", "")
			}
		}
	}
}

// toAppearCheckAfter is how long an entry may be "to appear" before the checks ask
// whether it is out by now.
const toAppearCheckAfter = 6 // months

// CheckToAppear makes a toappear value its date, and warns about one older than six
// months: time to check whether the publication is out (then drop toappear and complete
// the entry).
func (l *TBibTeXLibrary) CheckToAppear(entry *TBibTeXEntry) {
	value := entry.FieldValue(ToAppearField)
	if value == "" {
		return
	}
	date := NormaliseToAppear(l, value)
	if date != value {
		l.setEntryField(entry, ToAppearField, date)
	}
	if date == "" {
		return
	}
	if since, err := time.Parse(time.DateOnly, date); err == nil && time.Now().After(since.AddDate(0, toAppearCheckAfter, 0)) {
		l.ReportEntryWarning(entry.Key, WarningToAppearOld, date, toAppearCheckAfter)
	}
}

func (l *TBibTeXLibrary) CheckNeedToSplitBookishEntry(keyRAW string) string {
	key := l.MapEntryKey(keyRAW) // Dealias, while we are likely to do this immediately after a merge (for now)
	// After merging all doubles, we can do this as part of the consistency check and CheckCrossref in particular, and then don't need to dealias.

	entryTypeForSplit := l.EntryType(key)
	if BibTeXCrossreffer.Contains(entryTypeForSplit) && entryTypeForSplit != "misc" {
		crossrefKey := l.EntryFieldValueity(l.MapEntryKey(key), "crossref")
		if crossrefKey == "" {
			entryType := entryTypeForSplit

			bookTitle := l.EntryFieldValueity(l.MapEntryKey(key), "booktitle")
			if bookTitle == "" {
				l.Warning("Empty booktitle for a bookish entry %s of type %s", key, entryType)
			} else {
				crossrefType := BibTeXCrossrefType[entryType]
				crossrefKey = l.NewKey()
				l.KeyIsTemporary.Add(crossrefKey)

				upsertBibEntryField(crossrefKey, TitleField, bookTitle)
				upsertBibEntryField(crossrefKey, "booktitle", bookTitle)
				l.TitleIndex.AddValueToStringSetMap(TeXStringIndexer(bookTitle), crossrefKey)
				l.SetEntryType(crossrefKey, crossrefType)

				l.SetEntryFieldValue(key, "crossref", crossrefKey)

				// Check for an existing library entry with the same title so the
				// split-off parent does not silently duplicate a known publication.
				l.CheckNeedToMergeForEqualTitles(crossrefKey)
				resolvedCrossrefKey := l.MapEntryKey(crossrefKey)
				if into, merged := l.tempKeyMergedInto[crossrefKey]; merged {
					resolvedCrossrefKey = l.MapEntryKey(into)
				}
				if resolvedCrossrefKey != crossrefKey {
					// crossrefKey lost the title-duplicate merge. It is KeyIsTemporary, so
					// MergeEntries deletes it outright without a old_key, and MapEntryKey
					// cannot resolve it; MergeEntries notes the survivor in
					// tempKeyMergedInto instead (before 30.36 it did not, and the child kept
					// a crossref to a key that no longer existed: "Crossref target ... does
					// not exist", 2026-11-22). Repoint at the survivor.
					l.SetEntryFieldValue(key, "crossref", resolvedCrossrefKey)
				}
				crossrefKey = resolvedCrossrefKey

				return crossrefKey
			}
		}
	}

	return ""
}

func (l *TBibTeXLibrary) CheckNeedToMergeForEqualTitles(key string) bool {
	// Why not do l.MapEntryKey(key) always as part of l.EntryFieldValueity ???
	title := l.EntryFieldValueity(l.MapEntryKey(key), TitleField)
	if title == "" {
		return false
	}
	if l.IgnoredTitleIndexes.Contains(TeXStringIndexer(title)) {
		return false
	}
	// Should be via a function!
	Keys := l.TitleIndex[TeXStringIndexer(title)]
	if Keys.Size() <= 1 {
		return false
	}
	sortedKeys := Keys.ElementsSorted()
	// Count canonical keys before merging so we can detect whether any merge was accepted.
	countBefore := 0
	for _, k := range sortedKeys {
		if k == l.MapEntryKey(k) {
			countBefore++
		}
	}
	for _, a := range sortedKeys {
		if l.QuitWasRequested() {
			break
		}
		if a == l.MapEntryKey(a) {
			for _, b := range sortedKeys {
				if l.QuitWasRequested() {
					break
				}
				if b == l.MapEntryKey(b) {
					l.MaybeMergeEntries(l.MapEntryKey(a), l.MapEntryKey(b))
				}
			}
		}
	}
	countAfter := 0
	for _, k := range sortedKeys {
		if k == l.MapEntryKey(k) {
			countAfter++
		}
	}
	return countAfter < countBefore
}

func (l *TBibTeXLibrary) CheckKeyValidity(entry *TBibTeXEntry) {
	if !IsValidKey(entry.Key) {
		l.ReportEntryWarning(entry.Key, WarningInvalidKey)
	}
	if entryType := entry.EntryType(); entryType != "" {
		if _, known := BibTeXAllowedEntryFields[entryType]; !known {
			if mapped, hasMapped := BibTeXEntryMap[entryType]; hasMapped {
				l.Progress(ProgressFixedEntryType, entry.Key, entryType, mapped)
				l.SetEntryType(entry.Key, mapped)
				entry.Fields[EntryTypeField] = mapped
			} else {
				// No known mapping either — ask for a valid replacement rather than just
				// warning. Leaving an unrecognised type in place would otherwise reach
				// CheckIfFieldsAreAllowed with an empty allowed-field set for that type,
				// which used to (incorrectly) flag entrytype itself as an illegal field.
				for {
					if l.QuitWasRequested() {
						l.Warning(WarningUnknownEntryType, entry.Key, entryType)
						break
					}
					input, err := l.AskForInput(fmt.Sprintf(
						"Entry %s has unknown type %q — enter a valid BibTeX entry type (empty to skip)", entry.Key, entryType))
					input = strings.TrimSpace(input)
					if err != nil || input == "" {
						l.Warning(WarningUnknownEntryType, entry.Key, entryType)
						break
					}
					if _, validType := BibTeXAllowedEntryFields[input]; validType {
						l.Progress(ProgressFixedEntryType, entry.Key, entryType, input)
						l.SetEntryType(entry.Key, input)
						entry.Fields[EntryTypeField] = input
						break
					}
					messagef("  %q is not a recognised entry type either. Try again.\n", input)
				}
			}
		}
	}
}

func (l *TBibTeXLibrary) CheckDBLP(keyRAW string) {
	key := l.MapEntryKey(keyRAW) // Needed??

	l.maybeFixDBLPEntry(key)

	entryType := l.EntryType(key)
	entryDBLP := l.EntryFieldValueity(key, DBLPField)

	if BibTeXCrossreffer.Contains(entryType) {
		crossrefKey := l.EntryFieldValueity(key, "crossref")
		crossrefDBLP := l.EntryFieldValueity(crossrefKey, DBLPField)

		parentDBLP := l.MaybeGetDBLPCrossref(entryDBLP)
		parentKey := l.LookupDBLPKey(parentDBLP)

		if parentKey != "" && crossrefKey != parentKey {
			// Only redirect to parentKey when the current crossref has a DBLP key
			// (safe to update within the DBLP hierarchy) or no longer exists.
			// When crossrefKey is a live non-DBLP proceedings, skip the redirect —
			// the crossrefDBLP block below will assign the DBLP parent key to it
			// directly, keeping it as the canonical parent without orphaning it.
			if crossrefKey == "" || !l.EntryExists(crossrefKey) ||
				l.EntryFieldValueity(crossrefKey, DBLPField) != "" {
				l.SetEntryFieldValue(key, "crossref", parentKey)
				crossrefKey = parentKey
				crossrefDBLP = parentDBLP
			}
		}

		if crossrefDBLP == "" && parentDBLP != "" {
			l.SetEntryFieldValue(crossrefKey, DBLPField, parentDBLP)
			crossrefDBLP = parentDBLP
		}

		if crossrefKey == "" && entryType != "misc" && !l.HasMetadata(key, MetaPropDblpKeyMissing) {
			l.Warning("Crossref entry type without a crossref %s", key)
		}

		// homepages/ and data/ are standalone DBLP record types with no real crossref
		// hierarchy — a homepage has no parent, and a data/ entry (e.g. a dataset
		// deposited on Zenodo) is DBLP-tagged as "misc" but stands on its own in
		// DBLP's own data, with no crossref field at all (verified against the file
		// store). Warning about a "missing parent DBLP key" for either is a false
		// positive, not something to fix.
		if entryDBLP != "" && crossrefDBLP == "" &&
			!strings.HasPrefix(entryDBLP, "homepages/") && !strings.HasPrefix(entryDBLP, "data/") {
			l.Warning("Parent entry %s does not have a dblp key, while the child %s does have dblp key %s", crossrefKey, key, entryDBLP)
		}

	}

	// Add parent to child check for bookish (suppressed by no_dblp_children flag).
	if BibTeXBookish.Contains(entryType) && !l.EntryHasFlag(key, EntryFlagNoDBLPChildren) && entryDBLP != "" {
		children := readDblpCrossrefChildren(entryDBLP)
		if len(children) > 0 {
			// No per-parent ticker here on purpose: this runs once per bookish parent
			// in a bulk pass, so a fresh ticker (whose first frame always renders
			// immediately, so progress isn't delayed) firing for every single parent
			// visually collides with the outer "Fixing DBLP entries" ticker on the
			// same terminal line — seen live as that ticker "flashing." It also
			// clobbers the shared activeTicker slot (NewProgressTicker sets it
			// unconditionally, DoneQuiet nils it), breaking the outer ticker's
			// SpinnerInterrupt/SpinnerCommit bookkeeping for the rest of this key.
			// The outer ticker already shows overall progress; just honour a
			// pending quit here rather than rendering a second, competing one.
			for _, childDBLP := range children {
				if l.QuitWasRequested() {
					break
				}
				if c2TrackingActive {
					c2ChildrenChecked++
				}
				childKey := l.LookupDBLPKey(childDBLP)
				if childKey != "" {
					// Same guard as MaybeAddDBLPEntry: don't redirect away from a live
					// non-DBLP proceedings — that would orphan it as a lone proceedings.
					oldCrossref := l.EntryFieldValueity(childKey, "crossref")
					if oldCrossref == "" || !l.EntryExists(oldCrossref) ||
						l.EntryFieldValueity(oldCrossref, DBLPField) != "" {
						l.SetEntryFieldValue(childKey, "crossref", key)
					}
				} else {
					l.MaybeAddDBLPChildEntry(childDBLP, key)
				}
			}
		}

		// Check that every library child of this DBLP-keyed parent also has a DBLP key.
		if entryDBLP != "" {
			forEachLibraryChildOf(key, func(childKey string) {
				// forEachLibraryChildOf has no way to stop iterating from outside its
				// callback; once "q" is answered, make every remaining child a no-op
				// rather than asking further unrelated questions for this parent.
				if l.QuitWasRequested() {
					return
				}
				// Re-resolve: the child may have been merged during the child-import loop above.
				childKey = l.MapEntryKey(childKey)
				if !l.EntryExists(childKey) {
					return
				}
				if l.EntryFieldValueity(childKey, DBLPField) == "" && !l.DblpWaived.Contains(childKey) {
					// Before asking the user to key this child, check whether it's
					// actually a title-duplicate of another entry — common when several
					// old library entries exist for the same paper, none previously
					// merged. Merging is strictly better than separately keying what is
					// the same publication; if the merge lands on a survivor that
					// already has a DBLP key (or is waived), there's nothing left to ask.
					if l.CheckNeedToMergeForEqualTitles(childKey) {
						childKey = l.MapEntryKey(childKey)
						if !l.EntryExists(childKey) || l.EntryFieldValueity(childKey, DBLPField) != "" || l.DblpWaived.Contains(childKey) {
							return
						}
					}
					// A "q" during the merge check above must stop here, not fall
					// through to asking a second, unrelated question.
					if l.QuitWasRequested() {
						return
					}
					msg := fmt.Sprintf(WarningNoDblpKeyForChild, key, entryDBLP)
					l.ReportEntryWarning(childKey, "%s", msg)
					l.EntryInvolvedInWarning(key)
					// First offer unassigned DBLP children of the parent as candidates.
					var candidates []string
					for _, c := range readDblpCrossrefChildren(entryDBLP) {
						if l.LookupDBLPKey(c) == "" {
							candidates = append(candidates, c)
						}
					}
					if len(candidates) > 9 {
						candidates = candidates[:9]
					}
					resolved := false
					if len(candidates) > 0 {
						if chosen := l.AskCandidateDblpKey(childKey, candidates); chosen != "" {
							l.AssociateDblpKey(childKey, chosen)
							resolved = true
						}
					}
					// No candidate selected: offer manual key entry, waive, skip, or show
					// the parent's DBLP table of contents (loop back to re-ask after "s"/"S"
					// since displaying it doesn't itself resolve anything).
					if !resolved {
						childOptions := TStringSetNew()
						childOptions.Add("k", "y", "n", "s", "S")
						for {
							answer := l.WarningQuestionAbout(TQuestion{Key: childKey, Warning: msg, Entries: []TQuestionEntry{l.questionEntryWithParent("Entry", childKey)},
								Options: []TQuestionOption{{Key: "k", Value: "DBLP key"}, {Key: "S", Value: "DBLP key to look up"}}},
								QuestionNoDblpKeyForChildAction, childOptions, "")
							if answer == "s" {
								l.displayDblpChildrenToC(entryDBLP, key)
								continue
							}
							if answer == "S" {
								// "Look around": the child's real DBLP entry can be a child of a
								// *different* year's proceedings for the same conference — the
								// fixed table of contents above only covers this one year.
								l.askAndDisplayDblpEntry(childKey)
								continue
							}
							switch answer {
							case "k":
								if typed, err := Reporting.AskForInput("DBLP key"); err == nil && typed != "" {
									if dblpKey := l.resolveTypedDblpKey(childKey, typed); dblpKey != "" {
										l.AssociateDblpKey(childKey, dblpKey)
										sessionManualDblpAssignments++
										deleteEntryWarning(childKey, msg)
										deleteEntryWarning(key, "")
									}
								}
							case "y":
								l.DblpWaived.Set(childKey, true)
								// Waived: remove from entry_warnings so it doesn't appear in repair.bib.
								deleteEntryWarning(childKey, msg)
								deleteEntryWarning(key, "")
							}
							break
						}
					}
				}
			})
		}
	}
}

// displayDblpChildrenToC renders every DBLP child of entryDBLP (whether or not it
// is already a library entry) as a text bibliography reference and sends the
// result to displayContent, so the user can visually pick out a child's DBLP key
// from DBLP's own local file-store data instead of relying on dblp.org, which is
// prone to 503s under load. parentKey is the library entry the children crossref;
// its already-known fields (e.g. booktitle) fill in for children whose own DBLP
// record omits them.
func (l *TBibTeXLibrary) displayDblpChildrenToC(entryDBLP, parentKey string) {
	children := readDblpCrossrefChildren(entryDBLP)
	if len(children) == 0 {
		l.Progress("No DBLP children on file for %s", entryDBLP)
		return
	}
	parent := l.buildEntry(parentKey)

	var sb strings.Builder
	fmt.Fprintf(&sb, "DBLP table of contents for %s\n%s\n\n", entryDBLP, strings.Repeat("=", len("DBLP table of contents for ")+len(entryDBLP)))
	for _, childDBLP := range children {
		entry := dblpEntryFromStore(childDBLP)
		if entry == nil {
			fmt.Fprintf(&sb, "dblp: %s\n(not found in local DBLP store)\n\n", childDBLP)
			continue
		}
		fmt.Fprintf(&sb, "dblp: %s\n%s\n\n", childDBLP, l.renderEntryAsText(entry, parent))
	}
	displayContent(sb.String())
}

// displayDblpEntry renders dblpKey as a text bibliography reference — the same
// citation-style rendering displayDblpChildrenToC uses for children, not the raw
// BibTeX field dump — and sends it to displayContent, so the user can check a
// disputed field (or a manually looked-up key) against what DBLP itself actually
// says instead of trusting either side of a conflict blind. When dblpKey is
// itself a bookish/parent entry (has children on file), those are listed right
// after it in the same style, giving the same overview displayDblpChildrenToC
// already gives when resolving a known parent's children — useful when the
// looked-up key (e.g. via "S") turns out to be a proceedings itself.
func (l *TBibTeXLibrary) displayDblpEntry(dblpKey string) {
	entry := dblpEntryFromStore(dblpKey)
	if entry == nil {
		l.Progress("DBLP key %s not found in local DBLP store", dblpKey)
		return
	}

	var sb strings.Builder
	fmt.Fprintf(&sb, "dblp: %s\n%s\n\n", dblpKey, l.renderEntryAsText(entry, nil))

	children := readDblpCrossrefChildren(dblpKey)
	if len(children) > 0 {
		header := fmt.Sprintf("Children of %s (%d)", dblpKey, len(children))
		fmt.Fprintf(&sb, "%s\n%s\n\n", header, strings.Repeat("=", len(header)))
		for _, childDBLP := range children {
			childEntry := dblpEntryFromStore(childDBLP)
			if childEntry == nil {
				fmt.Fprintf(&sb, "dblp: %s\n(not found in local DBLP store)\n\n", childDBLP)
				continue
			}
			fmt.Fprintf(&sb, "dblp: %s\n%s\n\n", childDBLP, l.renderEntryAsText(childEntry, entry))
		}
	}
	displayContent(sb.String())
}

// askAndDisplayDblpEntry is the "S" companion to "s": rather than showing a
// fixed candidate/child list, it asks the user to type any DBLP key and
// displays that instead. For "look around" cases the fixed list can't cover —
// e.g. a conference (BPM, ER, ...) where the entry actually needed is a child
// of a *different* year's proceedings than the one currently being resolved.
// displayKey is passed through to resolveTypedDblpKey for context if the typed
// key needs typo recovery (see resolveTypedDblpKey).
func (l *TBibTeXLibrary) askAndDisplayDblpEntry(displayKey string) {
	typed, err := l.AskForInput("DBLP key to look up")
	if err != nil || typed == "" {
		return
	}
	if dblpKey := l.resolveTypedDblpKey(displayKey, typed); dblpKey != "" {
		l.displayDblpEntry(dblpKey)
	}
}

// NormaliseEntryFields stores each field normalised and, since 30.64, with its
// same-field mapping applied (Erik, 2026-11-24: a mapping is a correction, so the
// database holds the corrected value, "Washington DC, USA", not only the output;
// before, the stored value stayed "Washington {DC}, USA" and only the bib file was
// mapped). The first check after 30.64 maps the values already there.
func (l *TBibTeXLibrary) NormaliseEntryFields(entry *TBibTeXEntry) {
	for field, current := range entry.Fields {
		if field == EntryTypeField || field == LocalURLField || field == PreferredAliasField || current == "" {
			continue
		}
		normalised := l.NormaliseFieldValue(field, current)
		if field != "crossref" {
			normalised = l.MapFieldValue(field, normalised)
		}
		if normalised != current {
			l.setEntryField(entry, field, normalised)
		}
	}
}

func (l *TBibTeXLibrary) CheckEntry(entry *TBibTeXEntry) {
	if entry.Exists() {
		originalType := entry.EntryType()
		l.CheckKeyValidity(entry)

		// CheckCrossref can lead to a merger of entries for now ...
		if entry.Exists() && l.EntryExists(entry.Key) {
			l.CheckIfFieldsAreAllowed(entry, func(key, field, value string) {
				if l.ignoreIllegalFields || autoIgnoreIllegalFields.Contains(field) {
					l.deleteEntryField(entry, field)
					return
				}
				if l.InteractionIsOff() {
					// Not auto-ignorable and nobody to ask right now — leave it for a
					// later interactive run rather than silently admitting it (the old
					// behavior) or os.Exit(0)-ing mid-batch.
					return
				}
				if l.WarningYesNoQuestion(QuestionIgnore, WarningIllegalField, field, value, key, entry.EntryType()) {
					l.deleteEntryField(entry, field)
				} else if !l.QuitWasRequested() {
					l.Warning("Stopping programme. Please fix this manually.")
					// Saves the work done so far, as "q" would (before 30.9 it
					// exited without saving, leaving an unfinished session behind).
					quitNow()
				}
			})
			if l.QuitWasRequested() {
				if currentType := entry.EntryType(); currentType != originalType {
					l.SetEntryType(entry.Key, originalType)
					entry.Fields[EntryTypeField] = originalType
				}
				return
			}
			l.NormaliseEntryFields(entry)
			l.MaybeApplyFieldMappings(entry, true)
			l.CheckDOIPresence(entry)
			l.CheckDOIDot(entry)
			l.CheckEPrint(entry)
			l.CheckNoteURL(entry)
			l.CheckHowPublishedURL(entry)
			l.CheckNoteAccessed(entry)
			l.CheckURLPlausibility(entry)
			l.CheckYearFromURLDate(entry)
			l.CheckTitleFromURL(entry)
			l.CheckCrossref(entry)
			l.CheckAndEnforcePreferredAlias(entry)
			l.CheckBookishTitles(entry)
			l.CheckISBNFromDOI(entry)
			l.CheckTitlePresence(entry)
			l.CheckURLRedundance(entry)
			l.CheckURLDateNeed(entry)
			l.CheckISSN(entry)
			l.CheckISBN(entry)
			l.CheckISSNRedundance(entry)
			l.CheckChapter(entry)
			l.CheckYear(entry)
			l.CheckURLDate(entry)
			l.CheckWithdrawn(entry)
			l.CheckToAppear(entry)
			l.CheckGarbledContributors(entry)
		}
	}
}

// CheckGarbledContributorFlags clears contributors.garbled for any contributor whose
// current canonical name is no longer garbled. upsertContributorToDB now clears the
// flag whenever it assigns a clean name, but that only fires when the function is
// called again for that contributor — a contributor flagged garbled earlier (e.g. via
// upsertGarbledContributorToDB) and never revisited since stays flagged forever, so
// CheckGarbledContributors keeps reporting an already-fixed name as still needing
// fixing. Run at startup to catch any such contributors left over from before that fix.
func (l *TBibTeXLibrary) CheckGarbledContributorFlags() {
	if !contributorRolesActive {
		return
	}
	rows, err := bibQuery(`SELECT id, name FROM contributors WHERE garbled = 1`)
	if err != nil {
		return
	}
	type fixup struct{ id, name string }
	var fixes []fixup
	for rows.Next() {
		var id, name string
		if rows.Scan(&id, &name) != nil {
			continue
		}
		if !isGarbledContributorName(name) {
			fixes = append(fixes, fixup{id, name})
		}
	}
	rows.Close()
	for _, f := range fixes {
		if err := bibExec(`UPDATE contributors SET garbled = 0 WHERE id = ?`, f.id); err != nil {
			continue
		}
		if c := l.ContributorByID[f.id]; c != nil {
			c.Garbled = false
		}
	}
	if len(fixes) > 0 {
		l.Progress("  Cleared stale garbled flag on %d contributor(s) with a clean canonical name", len(fixes))
	}
}

// CheckGarbledContributors warns when an entry has author or editor contributors
// that were stored as garbled (the raw name could not be parsed as a valid BibTeX
// person name and was brace-wrapped during migration or harvest). The warning
// appears as homework so the user can fix the underlying data.
func (l *TBibTeXLibrary) CheckGarbledContributors(entry *TBibTeXEntry) {
	if !contributorRolesActive {
		return
	}
	rows, err := bibQuery(
		`SELECT cr.role, c.name
		 FROM contributor_roles cr
		 JOIN contributors c ON c.id = cr.contributor_id
		 WHERE cr.entry_key = ? AND c.garbled = 1
		 ORDER BY cr.role, cr.position`,
		entry.Key)
	if err != nil {
		return
	}
	defer rows.Close()
	for rows.Next() {
		var role, name string
		if rows.Scan(&role, &name) != nil {
			continue
		}
		l.ReportEntryWarning(entry.Key, "Garbled %s name (needs fixing): %s", role, name)
	}
}

func (l *TBibTeXLibrary) CheckEntries() {
	defer deferDOIChecks()() // doi.org later, 8 at a time (doi_check.go)
	total := countBibEntries()
	ticker := l.NewProgressTicker(ProgressCheckingConsistencyOfEntries, total)

	forEachBibEntryKey(func(key string) bool {
		if ticker.Step() {
			return false
		}
		l.ResetQuestionFlag()
		l.CheckEntry(l.buildEntry(key))
		return !Reporting.QuitWasRequested()
	})

	ticker.Done()
}

// RenormaliseNameFields reloads name forms from the DB (picking up any mappings
// added or changed since the library was opened) then sweeps all author and editor
// values in bib_entries through the updated normaliser. Called after
// -add_name_form to apply new mappings immediately
// without requiring a separate bib.manager run (§11.3 cascade).
func (l *TBibTeXLibrary) RenormaliseNameFields() {
	loadContributorsFromDb(l)
	l.CheckNameFormConsistency()

	total := countBibEntries()
	ticker := l.NewProgressTicker("  Re-normalising author/editor fields", total)
	forEachBibEntryKey(func(key string) bool {
		if ticker.Step() {
			return false
		}
		entry := l.buildEntry(key)
		for _, field := range []string{"author", "editor"} {
			current := entry.FieldValue(field)
			if current == "" {
				continue
			}
			if normalised := l.NormaliseFieldValue(field, current); normalised != current {
				l.setEntryField(entry, field, normalised)
			}
		}
		return true
	})
	ticker.Done()
}

// CheckDuplicateDBLPKeys detects library entries that share the same DBLP key and
// offers to merge each duplicate set. Both entries are recorded in entry_warnings so
// they appear in warnings; select results.
// Ghost entries — bib_entries rows that have a dblp field but no entry_type row and
// are not recorded as aliases in old_keys — are cleaned up automatically here,
// but only when a live entry for the same DBLP key survives to hold its data.
func (l *TBibTeXLibrary) CheckDuplicateDBLPKeys() {
	forEachDuplicateDBLPKey(func(dblpKey string, keys []string) {
		var ghosts []string
		keySet := TStringSetNew()
		for _, k := range keys {
			resolved := l.MapEntryKey(k)
			if resolved == "" {
				resolved = k
			}
			if resolved == k && !l.EntryExists(k) {
				// Ghost candidate: has a dblp row in bib_entries but no entry_type,
				// and is not in old_keys as an alias. Deletion is deferred until
				// we know whether a live entry for this DBLP key survives.
				ghosts = append(ghosts, k)
				continue
			}
			if l.EntryExists(resolved) {
				keySet.Add(resolved)
			}
		}
		if len(ghosts) > 0 {
			if keySet.Size() > 0 {
				// A live entry still holds this DBLP key — the ghost rows are
				// purely redundant. Remove them so they no longer trigger false
				// duplicate warnings.
				for _, k := range ghosts {
					l.Progress("  Removing ghost dblp entry: %s (%s)", k, dblpKey)
					deleteBibEntry(k)
				}
			} else {
				// No candidate for this DBLP key has content — every one of them
				// is an incomplete stub (dblp field set, entry_type never written).
				// Deleting all of them would silently erase the only record of this
				// publication (its entry_lineage / source_field_signatures rows
				// would be the sole remaining evidence it ever existed). Surface
				// it instead so it can be repaired, e.g. via -add_dblp_entry.
				l.Warning("DBLP key %s has %d incomplete stub entry(ies) (%s) and no live entry — not deleting; repair: Lookup (web UI: Tasks, DBLP) %s",
					dblpKey, len(ghosts), strings.Join(ghosts, ", "), dblpKey)
			}
		}
		if keySet.Size() < 2 {
			return // already merged, aliased, or only one live entry remained
		}
		for key := range keySet.Elements() {
			l.ReportEntryWarning(key, "Duplicate DBLP key %s (also on: %s).", dblpKey,
				strings.Join(func() []string {
					var others []string
					for k := range keySet.Elements() {
						if k != key {
							others = append(others, k)
						}
					}
					return others
				}(), ", "))
		}
		l.MaybeMergeEntrySet(keySet)
	})
}

// CheckLoneProceedings finds @proceedings entries that have no children (no entry
// has a crossref pointing to them) and are not waived. For each, it offers the user:
//
//	w — waive: record FlagLoneProceedingsWaived in entry_flags, skip in future runs
//	d — delete: remove the entry plus all hints and oldies pointing to it
//	s/enter — skip for now
func (l *TBibTeXLibrary) CheckLoneProceedings() {
	// Build the set of canonical crossref targets used by any library entry.
	crossrefTargets := TStringSetNew()
	forEachBibEntryKey(func(key string) bool {
		if cr := l.EntryFieldValueity(key, "crossref"); cr != "" {
			crossrefTargets.Add(l.MapEntryKey(cr))
		}
		return true
	})

	// addDblpChildrenForKey imports all DBLP children of libraryKey whose proceedings
	// has the given dblpKey. Only reports progress when something actually changes.
	// Returns true when at least one child was found in the DBLP store.
	addDblpChildrenForKey := func(libraryKey, dblpKey string) bool {
		children := readDblpCrossrefChildren(dblpKey)
		if len(children) == 0 {
			return false
		}
		added := 0
		crossrefSet := 0
		// Track old crossref targets we have already merged into libraryKey this
		// call so we do not attempt to merge the same entry twice.
		mergedInto := map[string]bool{}
		for _, childDBLP := range children {
			if childKey := l.LookupDBLPKey(childDBLP); childKey != "" {
				oldCrossref := l.EntryFieldValueity(childKey, "crossref")
				if oldCrossref != "" && oldCrossref != libraryKey && !mergedInto[oldCrossref] {
					// If the old crossref target is a non-DBLP proceedings entry, the
					// tool is about to orphan it by redirecting this child. Merge it
					// into libraryKey now while we have clear evidence they're the same
					// conference.
					if l.EntryFieldValueity(oldCrossref, EntryTypeField) == "proceedings" &&
						l.EntryFieldValueity(oldCrossref, DBLPField) == "" {
						l.MergeEntries(oldCrossref, libraryKey)
						l.Progress("  Merged displaced proceedings %s into %s", oldCrossref, libraryKey)
						mergedInto[oldCrossref] = true
					}
				}
				if l.EntryFieldValueity(childKey, "crossref") != libraryKey {
					l.SetEntryFieldValue(childKey, "crossref", libraryKey)
					crossrefSet++
				}
			} else {
				if newKey := l.MaybeAddDBLPChildEntry(childDBLP, libraryKey); newKey != "" {
					doAllChecks(newKey)
					added++
				}
			}
		}
		if added > 0 || crossrefSet > 0 {
			l.Progress("Children of %s: %d added, %d crossref(s) updated", dblpKey, added, crossrefSet)
		}
		return true
	}

	validAnswers := TStringSetNew()
	validAnswers.Add("w", "d", "k", "s")
	forEachBibEntryKey(func(key string) bool {
		if l.EntryFieldValueity(key, EntryTypeField) != "proceedings" {
			return true
		}
		if crossrefTargets.Contains(key) {
			return true
		}
		if l.EntryHasFlag(key, FlagLoneProceedingsWaived) {
			return true
		}

		// A proceedings with a PDF file is not lone — it has real content.
		if FileExists(l.FilesRoot + l.FilesFolder + key + ".pdf") {
			return true
		}

		// If the entry is anchored to a DBLP key, it is not spurious.
		// Try to add any known children, then skip the prompt regardless —
		// we must never offer to delete a DBLP-backed proceedings entry.
		if dblpKey := l.EntryFieldValueity(key, DBLPField); dblpKey != "" {
			addDblpChildrenForKey(key, dblpKey)
			return true
		}

		// No DBLP key yet — try the title-hash search before offering the prompt.
		if l.EntryFieldValueity(key, DBLPField) == "" {
			if maybeFindDBLPCandidates(key) {
				if dblpKey := l.EntryFieldValueity(key, DBLPField); dblpKey != "" {
					addDblpChildrenForKey(key, dblpKey)
				}
				return true
			}
		}

		about := TQuestion{Key: key, Warning: fmt.Sprintf(WarningLoneProceedings, key),
			Entries: []TQuestionEntry{l.questionEntryWithParent("", key)}, Options: []TQuestionOption{{Key: "k", Value: "DBLP key"}}}
		switch l.WarningQuestionAbout(about, QuestionLoneProceedings, validAnswers, "") {
		case "k":
			if typed, err := Reporting.AskForInput("DBLP key"); err == nil && typed != "" {
				if dblpKey := l.resolveTypedDblpKey(key, typed); dblpKey != "" {
					Library.AssociateDblpKey(key, dblpKey)
					sessionManualDblpAssignments++
					if newDblpKey := l.EntryFieldValueity(key, DBLPField); newDblpKey != "" {
						addDblpChildrenForKey(key, newDblpKey)
					}
				}
			}
		case "w":
			l.SetEntryFlag(key, FlagLoneProceedingsWaived)
		case "d":
			l.DeleteEntry(key)
		}

		return !Reporting.QuitWasRequested()
	})
}
