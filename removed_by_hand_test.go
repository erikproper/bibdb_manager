package main

import (
	"database/sql"
	"testing"
)

// TestFieldRemovedByHand: a field removed by hand stays removed at the source's next
// update, also when the source's value changed or its supply of the old value was not
// recorded; a field that was never there, or that the source itself left empty, is
// filled (Erik, 2026-12-16: the editor DBLP gives a multi-author book came back).
func TestFieldRemovedByHand(t *testing.T) {
	savedDB, savedCache, savedLineage, savedSignatures := db, entryCache, Library.LineageMap, Library.SourceSignatures
	t.Cleanup(func() {
		db, entryCache, Library.LineageMap, Library.SourceSignatures = savedDB, savedCache, savedLineage, savedSignatures
	})
	var err error
	if db, err = sql.Open(sqliteDatabaseDriver, ":memory:"); err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	for _, s := range []string{
		`CREATE TABLE entry_lineage (entry_key TEXT, field TEXT, value TEXT, source TEXT, edited INTEGER, PRIMARY KEY (entry_key, field))`,
		`CREATE TABLE source_field_signatures (entry_key TEXT, field TEXT, source TEXT, signature TEXT, PRIMARY KEY (entry_key, field, source))`,
	} {
		if _, err := db.Exec(s); err != nil {
			t.Fatal(err)
		}
	}
	entryCache = map[string]*TBibTeXEntry{
		"book":  {Key: "book", Fields: map[string]string{EntryTypeField: "book", DBLPField: "books/sp/La2017"}},
		"other": {Key: "other", Fields: map[string]string{EntryTypeField: "book", DBLPField: "books/sp/X"}},
		"plain": {Key: "plain", Fields: map[string]string{EntryTypeField: "book"}},
	}
	Library.LineageMap = map[string]map[string]TLineageRecord{}
	Library.SourceSignatures = map[string]map[string]map[string]string{}

	Library.recordEditByHand("book", "editor", "dblp")
	Library.recordEditByHand("book", "series", "") // source unknown: DBLP may give it
	Library.recordEditByHand("plain", "series", "")
	Library.setLineage("other", "series", "", "dblp", false) // DBLP had none

	for _, c := range []struct{ key, field, want string }{
		{"book", "editor", ""},
		{"book", "series", ""},
		{"book", "isbn", "new"},
		{"other", "series", "new"},
		{"plain", "series", "new"},
	} {
		if got := Library.MaybeResolveFieldValue(c.key, "DBLP:x", c.field, "new", ""); got != c.want {
			t.Errorf("%s of %s: got %q, want %q", c.field, c.key, got, c.want)
		}
	}
}

func TestTypesWithField(t *testing.T) {
	for field, want := range map[string][2]string{"journal": {"article", "inproceedings"}, "booktitle": {"inproceedings", "article"}} {
		types := typesWithField(field)
		if !containsString(types, want[0]) || containsString(types, want[1]) {
			t.Errorf("%s: %v", field, types)
		}
	}
	all := len(BibTeXAllowedEntries.Set().ElementsSorted())
	for _, field := range []string{"researchgate", "abstract", PreferredAliasField} { // repositum: a plugin field since v30.443
		if n := len(typesWithField(field)); n != all {
			t.Errorf("%s fits %d of %d types", field, n, all)
		}
	}
}
