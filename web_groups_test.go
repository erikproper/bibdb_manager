// Tests of the changes of group membership (web_groups.go).

package main

import (
	"database/sql"
	"path/filepath"
	"testing"
)

// TestMoveBetweenGroups moves entries from one group to another: one that is not in the
// first is only added, and one that does not exist changes nothing.
func TestMoveBetweenGroups(t *testing.T) {
	savedDB, savedCache, savedOld, savedGroups, savedAlias := db, entryCache, Library.OldKeys, Library.GroupEntries, Library.AliasToKey
	defer func() {
		db, entryCache, Library.OldKeys, Library.GroupEntries, Library.AliasToKey = savedDB, savedCache, savedOld, savedGroups, savedAlias
	}()
	var err error
	if db, err = sql.Open(sqliteDatabaseDriver, sqliteDSN(filepath.Join(t.TempDir(), "g.sqlite3"))); err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE bib_groups (group_name TEXT, entry_key TEXT, PRIMARY KEY (group_name, entry_key));
		CREATE TABLE bib_entries (entry_key TEXT, field TEXT, value TEXT);
		INSERT INTO bib_entries VALUES ('EP-1', 'entrytype', 'book'), ('EP-2', 'entrytype', 'book'), ('EP-3', 'entrytype', 'book');
		INSERT INTO bib_groups VALUES ('hu-add', 'EP-1'), ('hu-add', 'EP-2'), ('other', 'EP-1')`); err != nil {
		t.Fatal(err)
	}
	book := func(k string) *TBibTeXEntry {
		return &TBibTeXEntry{Key: k, Fields: map[string]string{EntryTypeField: "book"}}
	}
	entryCache = map[string]*TBibTeXEntry{"EP-1": book("EP-1"), "EP-2": book("EP-2"), "EP-3": book("EP-3")}
	Library.OldKeys = newOldKeysTable()
	Library.AliasToKey = newKeyAliasesTable()
	Library.GroupEntries = TStringSetMap{}
	for _, m := range [][2]string{{"hu-add", "EP-1"}, {"hu-add", "EP-2"}, {"other", "EP-1"}} {
		Library.GroupEntries.AddValueToStringSetMap(m[0], m[1])
	}

	move := TGroupMembers{Group: "hu-done", From: "hu-add", Add: []string{"EP-1", "EP-3", "EP-9"}}
	if added, removed := changeGroupMembers(move); added != 2 || removed != 1 {
		t.Errorf("added %d, removed %d", added, removed)
	}
	got := ""
	rows, _ := db.Query(`SELECT group_name || ':' || entry_key FROM bib_groups ORDER BY 1`)
	for rows.Next() {
		var s string
		rows.Scan(&s) //nolint:errcheck
		got += s + " "
	}
	rows.Close()
	if got != "hu-add:EP-2 hu-done:EP-1 hu-done:EP-3 other:EP-1 " {
		t.Error(got)
	}
	if s := Library.GroupEntries["hu-add"]; s.Contains("EP-1") || !s.Contains("EP-2") {
		t.Error("the loaded library is not in step")
	}
	for want, m := range map[string]TGroupMembers{
		"3 from hu-add to hu-done": move,
		"1 added to a":             {Group: "a", Add: []string{"x"}},
		"2 taken out of a":         {Group: "a", Remove: []string{"x", "y"}},
	} {
		if m.String() != want {
			t.Errorf("%q, want %q", m, want)
		}
	}
}
