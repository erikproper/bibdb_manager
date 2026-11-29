package main

import (
	"database/sql"
	"path/filepath"
	"testing"
)

// A write made while a transaction is open (a merge, v30.202) is part of it: before,
// SetMetadata and the group writes used db.Exec, which took another connection that
// the transaction's write lock refused, so the write was lost (v30.215).
func TestWritesDuringTransactionAreKept(t *testing.T) {
	var err error
	db, err = sql.Open(sqliteDatabaseDriver, sqliteDSN(filepath.Join(t.TempDir(), "tx.sqlite3")))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { db.Close(); db = nil }()
	configureDatabasePragmas()
	for _, s := range []string{
		`CREATE TABLE entry_metadata (entry_key TEXT, property TEXT, value TEXT, PRIMARY KEY (entry_key, property))`,
		`CREATE TABLE bib_groups (group_name TEXT, entry_key TEXT, PRIMARY KEY (group_name, entry_key))`,
	} {
		if _, err := db.Exec(s); err != nil {
			t.Fatal(err)
		}
	}
	saved := Library.Metadata
	Library.Metadata = TEntryMetadata{}
	defer func() { Library.Metadata = saved }()

	beginBibTransaction()
	Library.SetMetadata("EP-1", MetaPropPdfTitleWaived, "A Title")
	if err := addBibGroupEntry("Group", "EP-1"); err != nil {
		t.Errorf("addBibGroupEntry in a transaction: %s", err)
	}
	commitBibTransaction()

	var n int
	db.QueryRow(`SELECT COUNT(*) FROM entry_metadata WHERE entry_key = 'EP-1'`).Scan(&n) //nolint:errcheck
	if n != 1 {
		t.Errorf("metadata written in a transaction: %d rows, want 1", n)
	}
	db.QueryRow(`SELECT COUNT(*) FROM bib_groups WHERE entry_key = 'EP-1'`).Scan(&n) //nolint:errcheck
	if n != 1 {
		t.Errorf("group entry written in a transaction: %d rows, want 1", n)
	}

	// Rolled back with the transaction, as a merge that stops at a question.
	beginBibTransaction()
	Library.SetMetadata("EP-2", MetaPropPdfTitleWaived, "Another")
	rollbackBibTransaction()
	db.QueryRow(`SELECT COUNT(*) FROM entry_metadata WHERE entry_key = 'EP-2'`).Scan(&n) //nolint:errcheck
	if n != 0 {
		t.Errorf("metadata of a rolled-back transaction: %d rows, want 0", n)
	}
}
