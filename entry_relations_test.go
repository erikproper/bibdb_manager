package main

import (
	"database/sql"
	"path/filepath"
	"testing"
)

func TestWebEntryRelations(t *testing.T) {
	ro, err := sql.Open(sqliteDatabaseDriver, sqliteDSN(filepath.Join(t.TempDir(), "r.sqlite3")))
	if err != nil {
		t.Fatal(err)
	}
	defer ro.Close()
	for _, s := range []string{
		`CREATE TABLE bib_entries (entry_key TEXT, field TEXT, value TEXT)`,
		`CREATE TABLE relation_kinds (kind TEXT PRIMARY KEY, family TEXT, first TEXT, second TEXT)`,
		`CREATE TABLE entry_relations (key1 TEXT, key2 TEXT, kind TEXT, source TEXT)`,
		`INSERT INTO relation_kinds VALUES ('journal_version', 'version', 'journal version', 'conference version')`,
		`INSERT INTO entry_relations VALUES ('J', 'C', 'journal_version', 'dialogue')`,
		`INSERT INTO bib_entries VALUES ('J', 'title', '{{Software Architecture}}'), ('J', 'journal', 'JSS'), ('J', 'year', '2008'),
			('C', 'title', 'Software Architecture'), ('C', 'crossref', 'P'), ('P', 'booktitle', '{WICSA} 2005'), ('P', 'year', '2006')`,
	} {
		if _, err := ro.Exec(s); err != nil {
			t.Fatal(err)
		}
	}
	if got := webEntryRelations(ro, "J"); len(got) != 1 || got[0] != (TWebRelation{Key: "C", Noun: "conference version", Title: "Software Architecture", Venue: "WICSA 2005", Year: "2006"}) {
		t.Errorf("from J: %+v", got)
	}
	if got := webEntryRelations(ro, "C"); len(got) != 1 || got[0] != (TWebRelation{Key: "J", Noun: "journal version", Title: "Software Architecture", Venue: "JSS", Year: "2008"}) {
		t.Errorf("from C: %+v", got)
	}
}
