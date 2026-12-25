/*
 *
 * Module:    bibdb_manager
 * Component:
 * - bibtex_library
 *   - bibtex_library_lineage
 *
 * Tracks the source and edit status of library field values. Used to implement
 * the priority-based field update interaction model: when a challenger value
 * arrives from a known source (e.g. DBLP), the lineage record tells us whether
 * the current value came from a higher-, equal-, or lower-priority source, and
 * whether the user has deliberately diverged from what that source provides.
 *
 * Lineage is a property of the (entry_key, field, value) combination, not just
 * (entry_key, field) — see PROJECT.md §18.2.2. A TLineageRecord carries the value
 * it was recorded against; getLineage self-invalidates it (treats it as unknown)
 * the moment the field's actual current value no longer matches, rather than
 * risking a stale record from a *previous* value silently misdescribing a new
 * one written through some other path (a direct SetEntryFieldValue, say).
 *
 * Lineage records are stored in the entry_lineage SQLite table.
 *
 * Creator: Henderik A. Proper (e.proper@acm.org), Luxembourg, in collaboration with Claude.ai
 *
 * Version of: 30.07.2026
 *
 */

package main

import (
	"fmt"
	"strings"
)

// TLineageRecord tracks where a field value came from and whether the user
// has deliberately diverged from what that source would provide. Value is the
// field value this record describes — see getLineage for how a mismatch against
// the field's actual current value self-invalidates the record.
type TLineageRecord struct {
	Value  string // the field value this record was recorded against
	Source string // "dblp", "orcid", "" (unknown / manually set)
	Edited bool   // true when current value diverges from source's latest provision
}

// TSourceFieldData captures a pre-computed snapshot of one source's field delivery.
// Changed[field] is true when the source is delivering a different value than its
// last recorded signature, meaning the source has evolved since the prior run.
// Values holds the normalised field values as delivered; Changed is keyed by field name.
type TSourceFieldData struct {
	Values  map[string]string
	Changed map[string]bool
}

// lineagePriority maps source names to numeric priority values.
// Higher value = higher authority. No two entries share the same value.
// The zero value "" (unknown/manual) has the lowest priority.
var lineagePriority = map[string]int{
	"":     0,   // unknown or manually set without a confirmed source
	"dblp": 100, // DBLP XML import
	// "orcid": 150, (future)
}

// dblpAutoAcceptFields lists DBLP fields that are accepted automatically
// without a user prompt when DBLP re-syncs a value it previously provided
// (equal-priority re-sync with a different IndexTitle).
// These are "factual" fields where DBLP is authoritative and human review
// adds little value.
var dblpAutoAcceptFields TStringSet

// dblpKnownFields lists DBLP fields where an absent (empty) value is
// trustworthy: if DBLP has no value for this field, the field should be
// empty, and DBLP is allowed to clear our existing value.
var dblpKnownFields TStringSet

func init() {
	dblpAutoAcceptFields = TStringSetNew()
	dblpAutoAcceptFields.Add(
		EntryTypeField,
		"year", "pages", "doi", "number",
		"publisher", "series", "isbn", "issn", "month",
	)
	dblpKnownFields = TStringSetNew()
	dblpKnownFields.Add("series", "number")
}

// challengeKeySources are the sources of entries that challenge as a whole: a harvest's
// temporary entries, by key ("harvest Foo.bib", "plugin Zotero"; v30.470: they showed
// "no known source").
var challengeKeySources = map[string]string{}

// authoritativeSource tells whether a challenge's source decides alone where it is
// known to be right (accepting its value for some fields, filling or clearing a field
// without asking): DBLP. A harvest's source is named for lineage only (v30.470).
func authoritativeSource(source string) bool {
	return source == "dblp"
}

// sourceFromChallengeKey derives the source identifier from a challenge key.
// Keys prefixed "DBLP:" originate from the DBLP file store; a harvest's entries
// are registered (challengeKeySources); all others are treated as unknown
// (library-internal merges, manual edits, etc.).
func sourceFromChallengeKey(challengeKey string) string {
	if strings.HasPrefix(challengeKey, "DBLP:") {
		return "dblp"
	}
	return challengeKeySources[challengeKey]
}

// lineageSourceDisplay returns a short human-readable summary of a lineage source
// for use in challenge prompts, e.g. "dblp, priority 100" or "no known source".
func lineageSourceDisplay(source string) string {
	if source == "" {
		return "no known source"
	}
	return fmt.Sprintf("%s, priority %d", source, lineagePriorityOf(source))
}

// lineagePriorityOf returns the numeric priority for a source name.
// Unrecognised sources default to 0 (same as unknown).
func lineagePriorityOf(source string) int {
	if p, ok := lineagePriority[source]; ok {
		return p
	}
	return 0
}

// getLineage returns the lineage record for (key, field) — provenance for whatever
// value currently occupies that field — or the zero value {Source: "", Edited: false}
// when no record exists, *or* when the stored record's value no longer matches the
// field's actual current value. That mismatch means the record describes a value
// the field no longer holds (e.g. it was overwritten by something that bypassed
// setLineage) — self-invalidating here means it's treated as genuinely unknown
// rather than trusted as if it still described the current value.
func (l *TBibTeXLibrary) getLineage(key, field string) TLineageRecord {
	var rec TLineageRecord
	found := false
	if fm, ok := l.LineageMap[key]; ok {
		rec, found = fm[field]
	}
	current := l.EntryFieldValueity(key, field)
	if found && rec.Value == current && rec.Source != "" {
		return rec
	}
	// No record, or one without a source (a decision in a merge of library entries): the
	// source that last delivered this very value, when one did (Erik, 2026-12-25: DBLP's
	// booktitle showed "no known source, edited").
	if fromSource := l.lineageFromSignatures(key, field, current); fromSource.Source != "" {
		return fromSource
	}
	if found && rec.Value == current {
		// Decided against what a source delivered (DBLP's "Gemany" kept as "Germany"): that
		// source's value, edited.
		if source := l.deliveringSource(key, field); source != "" {
			return TLineageRecord{Value: current, Source: source, Edited: true}
		}
		return rec
	}
	return TLineageRecord{}
}

// deliveringSource is the source of highest priority that delivered a value of the field
// of the entry; "" when none did.
func (l *TBibTeXLibrary) deliveringSource(key, field string) string {
	best := ""
	for source := range l.SourceSignatures[key][field] {
		if source == "" {
			continue
		}
		if best == "" || lineagePriorityOf(source) > lineagePriorityOf(best) || (lineagePriorityOf(source) == lineagePriorityOf(best) && source < best) {
			best = source
		}
	}
	return best
}

// lineageFromSignatures is the lineage of a value that has no record of its own (set before
// lineage was kept, or by a path that kept none): the source that last delivered this very
// value, the one of highest priority when several did (Erik, 2026-12-25: a booktitle that is
// DBLP's showed "no known source"). None when no source delivered it.
func (l *TBibTeXLibrary) lineageFromSignatures(key, field, current string) TLineageRecord {
	if current == "" {
		return TLineageRecord{}
	}
	norm := l.MapFieldValue(field, l.NormaliseFieldValue(field, current))
	best := ""
	for source, sig := range l.SourceSignatures[key][field] {
		if source == "" || (sig != current && sig != norm) {
			continue
		}
		if best == "" || lineagePriorityOf(source) > lineagePriorityOf(best) || (lineagePriorityOf(source) == lineagePriorityOf(best) && source < best) {
			best = source
		}
	}
	if best == "" {
		return TLineageRecord{}
	}
	return TLineageRecord{Value: current, Source: best}
}

// fieldRemovedByHand reports whether field of entry key is empty because someone
// removed its value by hand (doEditEntry): nothing fills it again but another edit.
func (l *TBibTeXLibrary) fieldRemovedByHand(key, field string) bool {
	rec, ok := l.LineageMap[key][field]
	return ok && rec.Edited && rec.Value == "" && l.EntryFieldValueity(key, field) == ""
}

// recordEditByHand records that field of entry key, which source supplied before the
// edit ("" when unknown), was changed or removed by hand: the source's next update
// keeps the edit. A removal on an entry of DBLP is recorded also when the source of
// the old value is unknown, as DBLP may give the field.
func (l *TBibTeXLibrary) recordEditByHand(key, field, source string) {
	value := l.EntryFieldValueity(key, field)
	if source == "" && value == "" && l.EntryFieldValueity(key, DBLPField) != "" {
		source = "dblp"
	}
	if source != "" {
		l.setLineage(key, field, value, source, true)
	}
}

// setLineage records that value is field's current content and attributes it to
// source (edited = the user deliberately chose it over a competing offer from
// source). Every resolution outcome should call this for the value it adopts —
// including an unattributed one (source="", e.g. a library-to-library merge) —
// since "we know this has no authoritative source" is itself meaningful and must
// not be silently indistinguishable from "nothing was ever recorded".
func (l *TBibTeXLibrary) setLineage(key, field, value, source string, edited bool) {
	var raw TLineageRecord
	if fm, ok := l.LineageMap[key]; ok {
		raw = fm[field]
	}
	if raw.Value == value && raw.Source == source && raw.Edited == edited {
		return
	}
	if _, ok := l.LineageMap[key]; !ok {
		l.LineageMap[key] = map[string]TLineageRecord{}
	}
	l.LineageMap[key][field] = TLineageRecord{Value: value, Source: source, Edited: edited}
	// Kept in memory here: the service need not load the library afresh for it (Erik,
	// 2026-12-23: each keyword added or removed took a load of about 45 s).
	writesKeptInMemory([]string{"entry_lineage"}, nil)
	editedInt := 0
	if edited {
		editedInt = 1
	}
	dbExecSave("setLineage",
		`INSERT INTO entry_lineage (entry_key, field, value, source, edited) VALUES (?, ?, ?, ?, ?)
		 ON CONFLICT(entry_key, field) DO UPDATE SET value = excluded.value, source = excluded.source, edited = excluded.edited`,
		key, field, value, source, editedInt)
}

// getSourceFieldSignature returns the signature stored for (key, field, source),
// or "" when no signature has been recorded yet.
func (l *TBibTeXLibrary) getSourceFieldSignature(key, field, source string) string {
	if fm, ok := l.SourceSignatures[key]; ok {
		if sm, ok := fm[field]; ok {
			return sm[source]
		}
	}
	return ""
}

// setSourceContributorSignature records what source most recently delivered for one
// contributor position. role is "author" or "editor"; position is 1-based.
func (l *TBibTeXLibrary) setSourceContributorSignature(key, role string, position int, source, sig string) {
	dbExecSave("setSourceContributorSignature",
		`INSERT INTO source_contributor_signatures (entry_key, role, position, source, signature) VALUES (?, ?, ?, ?, ?)
		 ON CONFLICT(entry_key, role, position, source) DO UPDATE SET signature = excluded.signature`,
		key, role, position, source, sig)
}

// setSourceFieldSignature records what source most recently delivered for (key, field).
// sig is the fully-normalized LaTeX form of the delivered value.
func (l *TBibTeXLibrary) setSourceFieldSignature(key, field, source, sig string) {
	if _, ok := l.SourceSignatures[key]; !ok {
		l.SourceSignatures[key] = map[string]map[string]string{}
	}
	if _, ok := l.SourceSignatures[key][field]; !ok {
		l.SourceSignatures[key][field] = map[string]string{}
	}
	if l.SourceSignatures[key][field][source] == sig {
		return
	}
	l.SourceSignatures[key][field][source] = sig
	dbExecSave("setSourceFieldSignature",
		`INSERT INTO source_field_signatures (entry_key, field, source, signature) VALUES (?, ?, ?, ?)
		 ON CONFLICT(entry_key, field, source) DO UPDATE SET signature = excluded.signature`,
		key, field, source, sig)
}
