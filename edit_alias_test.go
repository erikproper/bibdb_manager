package main

import (
	"database/sql"
	"slices"
	"strings"
	"testing"
)

// An entry without a preferred alias can be given one in its edit form, when it is well
// formed and not another entry's (Erik, 2026-12-17).
func TestPreferredAliasInEditForm(t *testing.T) {
	if !slices.Contains(editAddableFields("book"), PreferredAliasField) {
		t.Error("the preferred alias cannot be added")
	}
	ro, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer ro.Close()
	ro.SetMaxOpenConns(1)
	if _, err := ro.Exec(`CREATE TABLE bib_entries (entry_key, field, value);
		CREATE TABLE key_aliases (alias, key);
		CREATE TABLE old_keys (alias, key);
		INSERT INTO bib_entries VALUES ('EP-2', 'preferredalias', 'ada2010engine');
		INSERT INTO key_aliases VALUES ('ada2010notes', 'EP-2'), ('ada2010own', 'EP-1'), ('ada2010merged', 'EP-0');
		INSERT INTO old_keys VALUES ('EP-0', 'EP-1')`); err != nil {
		t.Fatal(err)
	}
	for alias, problem := range map[string]string{"ada2010new": "", "ada2010own": "", "ada2010merged": "",
		"ada2010engine": "EP-2", "ada2010notes": "EP-2", "Ada 2010": "not a preferred alias"} {
		if got := preferredAliasProblem(ro, "EP-1", alias); (got == "") != (problem == "") || !strings.Contains(got, problem) {
			t.Errorf("%s: %q, want %q", alias, got, problem)
		}
	}
}
