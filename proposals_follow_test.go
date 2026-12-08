package main

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
)

// TestFollowMergedRow: a row of an entry merged away moves to the entry it went into,
// with that entry's value as the old one; a row of a deleted entry gets a note, once.
func TestFollowMergedRow(t *testing.T) {
	ro, err := sql.Open(sqliteDatabaseDriver, sqliteDSN(filepath.Join(t.TempDir(), "p.sqlite3")))
	if err != nil {
		t.Fatal(err)
	}
	defer ro.Close()
	for _, q := range []string{
		`CREATE TABLE bib_entry_keys (entry_key TEXT PRIMARY KEY)`,
		`CREATE TABLE bib_entries (entry_key TEXT, field TEXT, value TEXT)`,
		`CREATE TABLE key_aliases (alias TEXT PRIMARY KEY, key TEXT)`,
		`CREATE TABLE old_keys (alias TEXT PRIMARY KEY, key TEXT)`,
		`CREATE TABLE bib_groups (group_name TEXT, entry_key TEXT)`,
		`INSERT INTO bib_entry_keys VALUES ('EP-1')`,
		`INSERT INTO bib_entries VALUES ('EP-1', 'entrytype', 'book'), ('EP-1', 'isbn', '097584863X')`,
		`INSERT INTO old_keys VALUES ('EP-2', 'EP-1')`,
	} {
		if _, err := ro.Exec(q); err != nil {
			t.Fatal(q, err)
		}
	}
	same := TProposalRow{Key: "EP-1", Field: "isbn", Old: "097584863X", New: "087584863X"}
	if followMergedRow(ro, &same) {
		t.Error("an entry still there moved")
	}
	moved := TProposalRow{Key: "EP-2", Field: "isbn", Old: "0-975-84863-X", New: "087584863X"}
	if !followMergedRow(ro, &moved) || moved.Key != "EP-1" || moved.Old != "097584863X" || len(moved.Problems) != 1 || !strings.Contains(moved.Problems[0], "merged into EP-1") {
		t.Errorf("merged away: %+v", moved)
	}
	if followMergedRow(ro, &moved) {
		t.Error("moved twice")
	}
	gone := TProposalRow{Key: "EP-3", Field: "isbn", New: "1"}
	if !followMergedRow(ro, &gone) || followMergedRow(ro, &gone) || len(gone.Problems) != 1 {
		t.Errorf("deleted: %+v", gone)
	}
}
