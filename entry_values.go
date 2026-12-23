package main

// Multi-valued fields (Erik, 2026-12-23): a field such as keywords holds several values, kept
// one row per value in entry_values, not as one string in bib_entries that is split at every
// use. So looking up the entries with a value is a lookup, as for groups (bib_groups) and
// contributors (contributor_roles). In memory, and in a bib file, the field is one string:
// its values in alphabetical order, joined with ", ".
//
// The first is keywords. The plugins' fields are kept here too (v30.443, ARCHITECTURE
// §14.11): out of bib_entries, a single-valued one as one row (not split at commas), a
// multi-valued one ("multi") a row per value. The groups follow later.

import (
	"database/sql"
	"slices"
	"strings"
)

// multiValueFields are the fields of several values, a row per value in entry_values.
var multiValueFields = map[string]bool{KeywordsField: true}

// valueTableFields are all fields kept in entry_values: the multi-valued ones and the plugins'
// (registerPluginFields).
var valueTableFields = map[string]bool{KeywordsField: true}

// splitFieldValues are the values of a field of entry_values: distinct, in order; a
// single-valued field's value as it is.
func splitFieldValues(field, value string) []string {
	var values []string
	switch {
	case !multiValueFields[field]:
		if v := strings.TrimSpace(value); v != "" {
			values = []string{v}
		}
		return values
	case field == KeywordsField:
		values = splitKeywords(value)
	default:
		for _, v := range strings.Split(value, ",") {
			if v = strings.TrimSpace(v); v != "" && !slices.Contains(values, v) {
				values = append(values, v)
			}
		}
	}
	sortFieldValues(values)
	return values
}

// sortFieldValues puts values in alphabetical order, as compared without case and markup.
func sortFieldValues(values []string) {
	slices.SortStableFunc(values, func(a, b string) int { return strings.Compare(keywordLetters(a), keywordLetters(b)) })
}

// joinFieldValues is a multi-valued field's string: its values in alphabetical order.
func joinFieldValues(values []string) string {
	values = slices.Clone(values)
	sortFieldValues(values)
	return strings.Join(values, ", ")
}

// ensureEntryValuesTableExists creates entry_values, and moves the multi-valued fields still
// in bib_entries into it.
func ensureEntryValuesTableExists() {
	tryCreateTableIfNeeded(`
		CREATE TABLE IF NOT EXISTS entry_values (
		  entry_key TEXT NOT NULL REFERENCES bib_entry_keys(entry_key) ON DELETE CASCADE,
		  field     TEXT NOT NULL,
		  value     TEXT NOT NULL,
		  PRIMARY KEY (entry_key, field, value)
		);
		CREATE INDEX IF NOT EXISTS entry_values_value ON entry_values(field, value);`)
	for field := range valueTableFields {
		migrateFieldToEntryValues(field, field)
	}
	migratePluginFields() // plugins.go: from_field and from_groups
}

// migrateFieldToEntryValues moves a field's values from bib_entries into entry_values, as the
// field into (the same, or a plugin field's new name).
func migrateFieldToEntryValues(from, field string) {
	rows, err := db.Query(`SELECT entry_key, value FROM bib_entries WHERE field = ?`, from)
	if err != nil {
		return
	}
	type kv struct{ key, value string }
	var found []kv
	for rows.Next() {
		var r kv
		if rows.Scan(&r.key, &r.value) == nil {
			found = append(found, r)
		}
	}
	rows.Close()
	if len(found) == 0 {
		return
	}
	tx, err := db.Begin()
	if err != nil {
		dbInteraction.Warning("entry_values: cannot move the field %s: %s", field, err)
		return
	}
	for _, r := range found {
		tx.Exec(`INSERT OR IGNORE INTO bib_entry_keys (entry_key) VALUES (?)`, r.key) //nolint:errcheck // the anchor, as for any field
		for _, v := range splitFieldValues(field, r.value) {
			tx.Exec(`INSERT OR IGNORE INTO entry_values (entry_key, field, value) VALUES (?, ?, ?)`, r.key, field, v) //nolint:errcheck
		}
	}
	tx.Exec(`DELETE FROM bib_entries WHERE field = ?`, from) //nolint:errcheck
	if err := tx.Commit(); err != nil {
		dbInteraction.Warning("entry_values: cannot move the field %s: %s", field, err)
		return
	}
	dbInteraction.Progress("Moved the field %s of %d entries to entry_values, as %s", from, len(found), field)
}

// setEntryValues stores a multi-valued field of an entry: its rows replaced by those of value
// ("" removes them all). Only the rows that change are written.
func setEntryValues(key, field, value string) {
	want := splitFieldValues(field, value)
	have := entryFieldValues(bibQuery, key, field)
	if slices.Equal(want, have) {
		return
	}
	if len(want) > 0 {
		if err := bibExec(`INSERT OR IGNORE INTO bib_entry_keys (entry_key) VALUES (?)`, key); err != nil {
			dbInteraction.Warning("entry_values: anchor for %s: %s", key, err)
			markDbWriteFailed("setEntryValues: bib_entry_keys anchor insert failed (key=" + key + "): " + err.Error())
			return
		}
	}
	for _, v := range have {
		if !slices.Contains(want, v) {
			if err := bibExec(`DELETE FROM entry_values WHERE entry_key = ? AND field = ? AND value = ?`, key, field, v); err != nil {
				dbInteraction.Warning("entry_values delete failed for %s.%s: %s", key, field, err)
			}
		}
	}
	for _, v := range want {
		if !slices.Contains(have, v) {
			if err := bibExec(`INSERT OR IGNORE INTO entry_values (entry_key, field, value) VALUES (?, ?, ?)`, key, field, v); err != nil {
				dbInteraction.Warning("entry_values write failed for %s.%s: %s", key, field, err)
			}
		}
	}
	if activeTx == nil {
		markBibEntryModified()
	}
}

// tQuery is a query on a connection: bibQuery, or a read-only connection's Query.
type tQuery func(query string, args ...any) (*sql.Rows, error)

// entryFieldValues are an entry's values of a multi-valued field, in alphabetical order.
func entryFieldValues(query tQuery, key, field string) []string {
	rows, err := query(`SELECT value FROM entry_values WHERE entry_key = ? AND field = ?`, key, field)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var values []string
	for rows.Next() {
		var v string
		if rows.Scan(&v) == nil {
			values = append(values, v)
		}
	}
	sortFieldValues(values)
	return values
}

// addEntryValueFields adds an entry's multi-valued fields, as strings, to fields.
func addEntryValueFields(query tQuery, key string, fields map[string]string) {
	rows, err := query(`SELECT field, value FROM entry_values WHERE entry_key = ?`, key)
	if err != nil {
		return
	}
	defer rows.Close()
	values := map[string][]string{}
	for rows.Next() {
		var f, v string
		if rows.Scan(&f, &v) == nil {
			values[f] = append(values[f], v)
		}
	}
	for f, vs := range values {
		fields[f] = joinFieldValues(vs)
	}
}

// addEntryValuesToCache adds the multi-valued fields of all entries to the cache (the load).
func addEntryValuesToCache(cache map[string]*TBibTeXEntry) {
	rows, err := db.Query(`SELECT entry_key, field, value FROM entry_values`)
	if err != nil {
		return
	}
	defer rows.Close()
	values := map[string]map[string][]string{}
	for rows.Next() {
		var k, f, v string
		if rows.Scan(&k, &f, &v) != nil {
			continue
		}
		if values[k] == nil {
			values[k] = map[string][]string{}
		}
		values[k][f] = append(values[k][f], v)
	}
	for k, fs := range values {
		e, ok := cache[k]
		if !ok {
			e = &TBibTeXEntry{Key: k, Fields: map[string]string{}}
			cache[k] = e
		}
		for f, vs := range fs {
			e.Fields[f] = joinFieldValues(vs)
		}
	}
}

// TFieldValue is one field of an entry, with its value.
type TFieldValue struct{ Field, Value string }

// entryFieldList is an entry's fields as stored, in the order of their names: those in
// bib_entries and the multi-valued ones (one string each). author and editor are as
// bib_entries has them (none, under contributor_roles).
func entryFieldList(query tQuery, key string) ([]TFieldValue, error) {
	rows, err := query(`SELECT field, value FROM bib_entries WHERE entry_key = ?`, key)
	if err != nil {
		return nil, err
	}
	fields := map[string]string{}
	for rows.Next() {
		var f, v string
		if rows.Scan(&f, &v) == nil {
			fields[f] = v
		}
	}
	rows.Close()
	addEntryValueFields(query, key, fields)
	list := make([]TFieldValue, 0, len(fields))
	for f, v := range fields {
		list = append(list, TFieldValue{f, v})
	}
	slices.SortFunc(list, func(a, b TFieldValue) int { return strings.Compare(a.Field, b.Field) })
	return list, nil
}

// exportEntryValues writes entry_values to its CSV file (-export): key;field;value.
func exportEntryValues() {
	ensureTablesDir()
	path := tablesFilePath(EntryValuesFilePath)
	rows, err := db.Query(`SELECT entry_key, field, value FROM entry_values ORDER BY entry_key, field, lower(value)`)
	if err != nil {
		dbInteraction.Warning("Could not query entry_values: %s", err)
		return
	}
	defer rows.Close()
	writeCSVExport(path, rows, 3)
}

// importEntryValuesReplace replaces entry_values by its CSV file (-import).
func importEntryValuesReplace() {
	path := tablesFilePath(EntryValuesFilePath)
	validate := func(f []string) bool { return len(f) >= 3 && f[0] != "" && f[1] != "" && f[2] != "" }
	clearFn := func() { bibExec(`DELETE FROM entry_values`) } //nolint:errcheck
	n, ok := importTwoPhase(path, validate, clearFn, func(tx *sql.Tx, f []string) {
		tx.Exec(`INSERT OR IGNORE INTO bib_entry_keys (entry_key) VALUES (?)`, f[0])                         //nolint:errcheck
		tx.Exec(`INSERT OR IGNORE INTO entry_values (entry_key, field, value) VALUES (?, ?, ?)`, f[0], f[1], f[2]) //nolint:errcheck
	})
	if ok {
		importReport("Imported", path, n)
	}
}
