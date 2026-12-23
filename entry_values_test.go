package main

import (
	"database/sql"
	"path/filepath"
	"slices"
	"testing"
)

// A multi-valued field is a row per value: moved there from bib_entries, written and read as
// one string in alphabetical order, kept in the entry cache, and gone with its entry.
func TestEntryValues(t *testing.T) {
	var err error
	db, err = sql.Open(sqliteDatabaseDriver, sqliteDSN(filepath.Join(t.TempDir(), "v.sqlite3")))
	if err != nil {
		t.Fatal(err)
	}
	savedCache := entryCache
	defer func() { db.Close(); db = nil; entryCache = savedCache }()
	entryCache = nil
	configureDatabasePragmas()
	ensureBibEntryKeysTableExists()
	ensureBibTablesExist()
	ensureEntryKeywordsTableExists()
	db.Exec(`INSERT INTO bib_entry_keys VALUES ('EP-1')`)                                                                //nolint:errcheck
	db.Exec(`INSERT INTO bib_entries VALUES ('EP-1', 'entrytype', 'article'), ('EP-1', 'keywords', 'Zeta; alpha, DSS')`) //nolint:errcheck

	ensureEntryValuesTableExists() // moves the keywords
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM bib_entries WHERE field = 'keywords'`).Scan(&n) //nolint:errcheck
	if n != 0 {
		t.Error("keywords left in bib_entries")
	}
	if got := entryFieldValues(bibQuery, "EP-1", KeywordsField); !slices.Equal(got, []string{"alpha", "DSS", "zeta"}) {
		t.Errorf("moved: %q", got)
	}
	if got := Library.EntryFieldValueity("EP-1", KeywordsField); got != "alpha, DSS, zeta" {
		t.Errorf("read: %q", got)
	}

	upsertBibEntryField("EP-1", KeywordsField, "beta, alpha")
	if got := loadEntryFromDbDirect("EP-1").Fields[KeywordsField]; got != "alpha, beta" {
		t.Errorf("written: %q", got)
	}
	if list, _ := entryFieldList(bibQuery, "EP-1"); !slices.Contains(list, TFieldValue{KeywordsField, "alpha, beta"}) {
		t.Errorf("field list: %v", list)
	}

	cache := map[string]*TBibTeXEntry{}
	addEntryValuesToCache(cache)
	if cache["EP-1"] == nil || cache["EP-1"].Fields[KeywordsField] != "alpha, beta" {
		t.Errorf("cache: %+v", cache["EP-1"])
	}

	// -export and -import: the rows as they are, back after the table was emptied.
	folder, base := bibTeXFolder, bibTeXBaseName
	defer func() { bibTeXFolder, bibTeXBaseName = folder, base }()
	bibTeXFolder, bibTeXBaseName = t.TempDir()+"/", "T"
	exportEntryValues()
	db.Exec(`DELETE FROM entry_values`) //nolint:errcheck
	importEntryValuesReplace()
	if got := entryFieldValues(bibQuery, "EP-1", KeywordsField); !slices.Equal(got, []string{"alpha", "beta"}) {
		t.Errorf("exported and imported: %q", got)
	}

	deleteBibEntryField("EP-1", KeywordsField)
	if got := entryFieldValues(bibQuery, "EP-1", KeywordsField); len(got) != 0 {
		t.Errorf("after the delete: %q", got)
	}
	upsertBibEntryField("EP-1", KeywordsField, "x")
	deleteBibEntry("EP-1")
	db.QueryRow(`SELECT COUNT(*) FROM entry_values`).Scan(&n) //nolint:errcheck
	if n != 0 {
		t.Errorf("%d values kept of a deleted entry", n)
	}
}

// A plugin's fields are kept in entry_values: a single value as one row (commas and all), a
// "multi" one a row per value; from_field and from_groups move the old field and groups in
// once (ARCHITECTURE §14.11).
func TestPluginValues(t *testing.T) {
	var err error
	db, err = sql.Open(sqliteDatabaseDriver, sqliteDSN(filepath.Join(t.TempDir(), "p.sqlite3")))
	if err != nil {
		t.Fatal(err)
	}
	savedCache, savedPlugins := entryCache, plugins
	defer func() {
		db.Close()
		db = nil
		entryCache, plugins = savedCache, savedPlugins
		for _, f := range []string{"rp_handle", "rp_status", "rp_place", "rp_kinds"} {
			delete(valueTableFields, f)
			delete(multiValueFields, f)
		}
	}()
	entryCache = nil
	plugins = []TPlugin{{Name: "RP", Fields: []TPluginField{
		{Name: "rp_handle", FromField: "rp"},
		{Name: "rp_status", Values: []string{"add", "submitted", "done"}, FromGroups: map[string]string{"rp-add": "add", "rp-done": "done"}},
		{Name: "rp_place"},
		{Name: "rp_kinds", Multi: true},
	}}}
	registerPluginFields()
	configureDatabasePragmas()
	ensureBibEntryKeysTableExists()
	ensureBibTablesExist()
	ensureEntryKeywordsTableExists()
	db.Exec(`INSERT INTO bib_entry_keys VALUES ('EP-1'), ('EP-2')`)                                                                                //nolint:errcheck
	db.Exec(`INSERT INTO bib_entries VALUES ('EP-1', 'entrytype', 'article'), ('EP-2', 'entrytype', 'article'), ('EP-2', 'rp', '20.500.12708/1')`) //nolint:errcheck
	db.Exec(`INSERT INTO bib_groups VALUES ('rp-add', 'EP-1'), ('rp-done', 'EP-2'), ('to read', 'EP-1')`)                                          //nolint:errcheck

	ensureEntryValuesTableExists() // moves rp and the groups
	if got := Library.EntryFieldValueity("EP-2", "rp_handle"); got != "20.500.12708/1" {
		t.Errorf("handle: %q", got)
	}
	if a, d := Library.EntryFieldValueity("EP-1", "rp_status"), Library.EntryFieldValueity("EP-2", "rp_status"); a != "add" || d != "done" {
		t.Errorf("status: %q %q", a, d)
	}
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM bib_groups WHERE group_name LIKE 'rp-%'`).Scan(&n) //nolint:errcheck
	if n != 0 {
		t.Error("the moved groups are left")
	}
	db.QueryRow(`SELECT COUNT(*) FROM bib_groups`).Scan(&n) //nolint:errcheck
	if n != 1 {
		t.Error("another group is gone")
	}
	db.QueryRow(`SELECT COUNT(*) FROM bib_entries WHERE field = 'rp'`).Scan(&n) //nolint:errcheck
	if n != 0 {
		t.Error("the old field is left in bib_entries")
	}

	upsertBibEntryField("EP-1", "rp_place", "Verona, Italy")
	if got := entryFieldValues(bibQuery, "EP-1", "rp_place"); !slices.Equal(got, []string{"Verona, Italy"}) {
		t.Errorf("single value split: %q", got)
	}
	upsertBibEntryField("EP-1", "rp_kinds", "journal, presentation")
	if got := entryFieldValues(bibQuery, "EP-1", "rp_kinds"); !slices.Equal(got, []string{"journal", "presentation"}) {
		t.Errorf("multi: %q", got)
	}
	upsertBibEntryField("EP-1", "rp_status", "submitted")
	if got := entryFieldValues(bibQuery, "EP-1", "rp_status"); !slices.Equal(got, []string{"submitted"}) {
		t.Errorf("status set: %q", got)
	}
}
