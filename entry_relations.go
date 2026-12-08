/*
 *
 * Module:    bibdb_manager
 * Component:
 * - library
 *   - entry_relations
 *
 * Relations between entries that are not doubles, but versions of one work (Erik,
 * 2026-12-07): a preprint and the published paper, an extended version, a conference
 * paper and its journal (special issue) version, the slides of a talk, a thesis and the
 * article from it. Kept as typed relations, one table, so that later also relations
 * from the sources' metadata (refers to / referred to by; Crossref's relation, DataCite's
 * relatedIdentifiers) fit in (PROJECT.md, "Versions of one work").
 *
 * The kinds are data (relation_kinds): each says what the first entry of a relation is
 * (its first noun) and what the second is (its second noun), and its family. A relation
 * also makes its two entries non-doubles, so no merge is offered for them again.
 *
 * Recorded where a potential double is answered (MaybeMergeEntries: "versions of one
 * work"), or with -relate; shown on an entry's page, with a button to each other version.
 *
 * Creator: Henderik A. Proper (e.proper@acm.org), Luxembourg, in collaboration with Claude.ai
 *
 * Version of: 07.12.2026
 *
 */

package main

import (
	"database/sql"
	"fmt"
	"strings"
)

// TRelationKind is a kind of relation: entry 1 is a First of entry 2, which is its Second.
type TRelationKind struct {
	Kind, Family, First, Second string
}

// defaultRelationKinds seed relation_kinds; the table may hold more.
var defaultRelationKinds = []TRelationKind{
	{"preprint", "version", "preprint", "published version"},
	{"report", "version", "technical report", "published version"},
	{"extended", "version", "extended version", "shorter version"},
	{"journal_version", "version", "journal version", "conference version"},
	{"presentation", "version", "presentation", "paper"},
	{"thesis", "version", "thesis", "article from the thesis"},
	{"version", "version", "other version", "other version"},
}

// RelationSourceDialogue and RelationSourceCommand say where a relation was recorded.
const (
	RelationSourceDialogue = "dialogue"
	RelationSourceCommand  = "command line"
)

func ensureEntryRelationsTablesExist() {
	tryCreateTableIfNeeded(`
		CREATE TABLE IF NOT EXISTS relation_kinds (
		  kind   TEXT PRIMARY KEY,
		  family TEXT NOT NULL,
		  first  TEXT NOT NULL,
		  second TEXT NOT NULL
		);`)
	tryCreateTableIfNeeded(`
		CREATE TABLE IF NOT EXISTS entry_relations (
		  key1   TEXT NOT NULL,
		  key2   TEXT NOT NULL,
		  kind   TEXT NOT NULL,
		  source TEXT NOT NULL DEFAULT '',
		  PRIMARY KEY (key1, key2, kind)
		);`)
	for _, k := range defaultRelationKinds {
		dbExecSave("relation_kinds seed", `INSERT OR IGNORE INTO relation_kinds (kind, family, first, second) VALUES (?, ?, ?, ?)`,
			k.Kind, k.Family, k.First, k.Second)
	}
}

// relationKinds are the kinds in relation_kinds, the defaults first, in their order.
func relationKinds(q interface {
	Query(string, ...any) (*sql.Rows, error)
}) []TRelationKind {
	var out []TRelationKind
	seen := map[string]bool{}
	byKind := map[string]TRelationKind{}
	if rows, err := q.Query(`SELECT kind, family, first, second FROM relation_kinds ORDER BY kind`); err == nil {
		for rows.Next() {
			var k TRelationKind
			if rows.Scan(&k.Kind, &k.Family, &k.First, &k.Second) == nil {
				byKind[k.Kind] = k
			}
		}
		rows.Close()
	}
	for _, d := range defaultRelationKinds {
		if k, ok := byKind[d.Kind]; ok {
			out = append(out, k)
			seen[k.Kind] = true
		}
	}
	for kind, k := range byKind {
		if !seen[kind] {
			out = append(out, k)
		}
	}
	if len(out) == 0 {
		out = defaultRelationKinds
	}
	return out
}

// addEntryRelation records that key1 is a kind of key2 (and that they are no doubles).
func (l *TBibTeXLibrary) addEntryRelation(key1, key2, kind, source string) error {
	key1, key2 = l.MapEntryKey(key1), l.MapEntryKey(key2)
	if key1 == key2 {
		return fmt.Errorf("%s and %s are one entry", key1, key2)
	}
	if err := bibExec(`DELETE FROM entry_relations WHERE (key1 = ? AND key2 = ?) OR (key1 = ? AND key2 = ?)`, key1, key2, key2, key1); err != nil {
		return err
	}
	if err := bibExec(`INSERT INTO entry_relations (key1, key2, kind, source) VALUES (?, ?, ?, ?)`, key1, key2, kind, source); err != nil {
		return err
	}
	l.AddNonDoubleEntries(key1, key2)
	return nil
}

// loadEntryRelationsFromDb keeps the relations on the entries' current keys: a key
// merged into another follows it; a relation of an entry with itself or a deleted
// entry goes.
func loadEntryRelationsFromDb(l *TBibTeXLibrary) {
	rows, err := db.Query(`SELECT key1, key2, kind, source FROM entry_relations`)
	if err != nil {
		return
	}
	type rel struct{ k1, k2, kind, source string }
	var stale []rel
	for rows.Next() {
		var r rel
		if rows.Scan(&r.k1, &r.k2, &r.kind, &r.source) == nil && (l.MapEntryKey(r.k1) != r.k1 || l.MapEntryKey(r.k2) != r.k2 || !l.EntryExists(r.k1) || !l.EntryExists(r.k2)) {
			stale = append(stale, r)
		}
	}
	rows.Close()
	for _, r := range stale {
		dbExecSave("entry_relations: clear stale", `DELETE FROM entry_relations WHERE key1 = ? AND key2 = ? AND kind = ?`, r.k1, r.k2, r.kind)
		k1, k2 := l.MapEntryKey(r.k1), l.MapEntryKey(r.k2)
		if k1 != k2 && l.EntryExists(k1) && l.EntryExists(k2) {
			dbExecSave("entry_relations: follow merged key", `INSERT OR IGNORE INTO entry_relations (key1, key2, kind, source) VALUES (?, ?, ?, ?)`, k1, k2, r.kind, r.source)
		}
	}
}

// askEntryRelation asks which versions of one work first and second are, and records
// it; false when no relation was recorded.
func (l *TBibTeXLibrary) askEntryRelation(about TQuestion, first, second string) bool {
	kinds := relationKinds(db)
	type choice struct {
		k1, k2 string
		kind   string
	}
	suggested := l.suggestEntryRelation(first, second)
	var keys []string
	var options []TQuestionOption
	choices := map[string]choice{}
	add := func(k1, k2 string, k TRelationKind, label, firstNoun, secondNoun string) {
		key := fmt.Sprint(len(keys) + 1)
		keys = append(keys, key)
		options = append(options, TQuestionOption{Key: key, Label: label, First: firstNoun, Second: secondNoun,
			Suggested: suggested.kind == k.Kind && suggested.k1 == k1})
		choices[key] = choice{k1, k2, k.Kind}
	}
	for _, k := range kinds {
		if k.First == k.Second {
			add(first, second, k, "each an "+k.First+" of the other", k.First, k.Second)
			continue
		}
		add(first, second, k, "first entry: the "+k.First+"; second: the "+k.Second, k.First, k.Second)
		add(second, first, k, "first entry: the "+k.Second+"; second: the "+k.First, k.Second, k.First)
	}
	about.Topic = "relation"
	about.Options = options
	about.Text = ""
	answer := l.WarningQuestionOrderedAbout(about, "Which versions of one work are they?", keys, "")
	c, ok := choices[answer]
	if !ok {
		return false
	}
	if err := l.addEntryRelation(c.k1, c.k2, c.kind, RelationSourceDialogue); err != nil {
		l.Warning("Could not record the relation of %s and %s: %s", first, second, err)
		return false
	}
	l.Progress("Recorded: %s and %s are versions of one work (%s)", first, second, c.kind)
	return true
}

// TRelationSuggestion is the relation two entries' types suggest: k1 is a kind of k2.
type TRelationSuggestion struct {
	k1, k2, kind string
}

// suggestEntryRelation is what the entries' types and fields suggest they are (Erik,
// 2026-12-08): a thesis, a technical report, an arXiv copy (preprint), slides
// (presentation), an article beside a conference paper (journal version); the zero value
// when nothing does.
func (l *TBibTeXLibrary) suggestEntryRelation(a, b string) TRelationSuggestion {
	field := func(key, f string) string { return strings.ToLower(l.EntryFieldValueity(key, f)) }
	is := map[string]func(string) bool{
		"thesis": func(k string) bool { t := field(k, EntryTypeField); return t == "phdthesis" || t == "mastersthesis" },
		"report": func(k string) bool { return field(k, EntryTypeField) == "techreport" },
		"preprint": func(k string) bool {
			venue := field(k, "journal") + " " + field(k, "eprinttype") + " " + field(k, "howpublished") + " " + field(k, "archiveprefix")
			return strings.Contains(venue, "arxiv") || strings.Contains(venue, "corr") || field(k, EntryTypeField) == "unpublished"
		},
		"presentation": func(k string) bool {
			text := field(k, "howpublished") + " " + field(k, "note") + " " + field(k, "type")
			return field(k, EntryTypeField) == "misc" && (strings.Contains(text, "slides") || strings.Contains(text, "presentation") || strings.Contains(text, "keynote"))
		},
		"journal_version": func(k string) bool {
			return field(k, EntryTypeField) == "article" && !strings.Contains(field(k, "journal"), "corr")
		},
	}
	// journal_version needs a conference paper beside the article.
	other := map[string]func(string) bool{
		"journal_version": func(k string) bool { return field(k, EntryTypeField) == "inproceedings" },
	}
	for _, kind := range []string{"thesis", "report", "preprint", "presentation", "journal_version"} {
		ok := func(x, y string) bool {
			if !is[kind](x) || is[kind](y) {
				return false
			}
			return other[kind] == nil || other[kind](y)
		}
		if ok(a, b) {
			return TRelationSuggestion{a, b, kind}
		}
		if ok(b, a) {
			return TRelationSuggestion{b, a, kind}
		}
	}
	return TRelationSuggestion{}
}

// TWebRelation is another version of an entry, as its page shows it.
type TWebRelation struct {
	Key, Noun, Title, Venue, Year string
}

// webEntryRelations are key's relations, seen from key: what each other entry is.
func webEntryRelations(ro *sql.DB, key string) []TWebRelation {
	kinds := map[string]TRelationKind{}
	for _, k := range relationKinds(ro) {
		kinds[k.Kind] = k
	}
	rows, err := ro.Query(`SELECT key1, key2, kind FROM entry_relations WHERE key1 = ? OR key2 = ? ORDER BY kind, key1, key2`, key, key)
	if err != nil {
		return nil
	}
	var out []TWebRelation
	for rows.Next() {
		var k1, k2, kind string
		if rows.Scan(&k1, &k2, &kind) != nil {
			continue
		}
		k := kinds[kind]
		r := TWebRelation{Key: k2, Noun: k.Second}
		if k2 == key {
			r = TWebRelation{Key: k1, Noun: k.First}
		}
		if r.Noun == "" {
			r.Noun = kind
		}
		out = append(out, r)
	}
	rows.Close()
	for i := range out {
		out[i].Title, out[i].Venue, out[i].Year = relationEntrySummary(ro, out[i].Key)
	}
	return out
}

// relationEntrySummary is an entry's title, venue (journal, booktitle, or its parent's
// title) and year, as plain text.
func relationEntrySummary(ro *sql.DB, key string) (title, venue, year string) {
	read := func(k string) map[string]string {
		m := map[string]string{}
		if rows, err := ro.Query(`SELECT field, value FROM bib_entries WHERE entry_key = ? AND field IN ('title', 'journal', 'booktitle', 'year', 'crossref', 'howpublished', 'eprinttype')`, k); err == nil {
			for rows.Next() {
				var f, v string
				if rows.Scan(&f, &v) == nil {
					m[f] = v
				}
			}
			rows.Close()
		}
		return m
	}
	fields := read(key)
	plain := func(s string) string {
		return strings.Join(strings.Fields(strings.NewReplacer("{", "", "}", "").Replace(s)), " ")
	}
	venue = fields["journal"]
	if venue == "" {
		venue = fields["booktitle"]
	}
	year = fields["year"]
	if parent := fields["crossref"]; parent != "" {
		p := read(parent)
		if venue == "" {
			venue = p["booktitle"]
			if venue == "" {
				venue = p["title"]
			}
		}
		if year == "" {
			year = p["year"]
		}
	}
	if venue == "" {
		venue = fields["eprinttype"]
	}
	if venue == "" {
		venue = fields["howpublished"]
	}
	return plain(fields["title"]), plain(venue), year
}

// doRelate is -relate <key1> <key2> <kind>: key1 is a kind of key2; kind "none" drops
// the relation of the two (they stay non-doubles).
func doRelate(args []string) {
	if !openLibraryToReport() {
		return
	}
	key1, key2, kind := Library.MapEntryKey(args[0]), Library.MapEntryKey(args[1]), args[2]
	for _, k := range []string{key1, key2} {
		if !Library.EntryExists(k) {
			messagef("relate: no entry %s\n", k)
			endRun(1)
		}
	}
	if kind == "none" {
		if err := bibExec(`DELETE FROM entry_relations WHERE (key1 = ? AND key2 = ?) OR (key1 = ? AND key2 = ?)`, key1, key2, key2, key1); err != nil {
			messagef("relate: %v\n", err)
			endRun(1)
		}
		resultf("%s and %s: no relation (they stay non-doubles)\n", key1, key2)
		return
	}
	var names []string
	known := false
	for _, k := range relationKinds(db) {
		names = append(names, k.Kind)
		known = known || k.Kind == kind
	}
	if !known {
		messagef("relate: kind %q unknown; the kinds: %s, or none\n", kind, strings.Join(names, ", "))
		endRun(1)
	}
	if err := Library.addEntryRelation(key1, key2, kind, RelationSourceCommand); err != nil {
		messagef("relate: %v\n", err)
		endRun(1)
	}
	resultf("%s and %s: versions of one work (%s)\n", key1, key2, kind)
}
