package main

import (
	"database/sql"
	"strings"
	"testing"
)

// TestDblpWords: the word index of the DBLP store, as built and searched (web_dblp.go).
func TestDblpWords(t *testing.T) {
	db, err := sql.Open(sqliteDatabaseDriver, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	for _, s := range dblpDBSchema {
		if strings.Contains(s, "search_words") || strings.Contains(s, "TABLE entries") {
			if _, err := db.Exec(s); err != nil {
				t.Fatal(err)
			}
		}
	}
	recs := []struct {
		key string
		je  TDblpJSONEntry
	}{
		{"conf/er/Proper22", TDblpJSONEntry{Fields: map[string]string{"title": "Enterprise Architecture Modelling", "booktitle": "ER", "year": "2022"},
			Authors: []TDblpJSONPerson{{Name: "Henderik A. Proper"}}}},
		{"journals/x/Muller21", TDblpJSONEntry{Fields: map[string]string{"title": "On Architectures", "journal": "Inf. Syst.", "year": "2021"},
			Authors: []TDblpJSONPerson{{Name: "Jürgen Müller"}}}},
	}
	for i, r := range recs {
		db.Exec(`INSERT INTO entries VALUES (?, ?, '', NULL, x'')`, i+1, r.key)                      //nolint:errcheck
		db.Exec(`INSERT INTO search_words (rowid, text) VALUES (?, ?)`, i+1, dblpSearchWords(&r.je)) //nolint:errcheck
	}
	find := func(q string) []string {
		rows, err := db.Query(dblpReadQueries["words"], dblpWordsMatch(q), 10, 0)
		if err != nil {
			t.Fatalf("%s: %s", q, err)
		}
		defer rows.Close()
		var keys []string
		for rows.Next() {
			var k string
			rows.Scan(&k) //nolint:errcheck
			keys = append(keys, k)
		}
		return keys
	}
	for q, want := range map[string]string{
		"archit":             "conf/er/Proper22,journals/x/Muller21",
		"proper archit 2022": "conf/er/Proper22",
		"muller":             "journals/x/Muller21", // accents do not count
		"Müller, On":         "journals/x/Muller21",
		"proper 2021":        "",
	} {
		got := strings.Join(find(q), ",")
		if q == "archit" { // both; order by rank
			if !strings.Contains(got, "Proper22") || !strings.Contains(got, "Muller21") {
				t.Errorf("%q: %q, want %q", q, got, want)
			}
			continue
		}
		if got != want {
			t.Errorf("%q: %q, want %q", q, got, want)
		}
	}
	if m := dblpWordsMatch(`a "b" (cd)`); m != `"a" "b" "cd"` {
		t.Errorf("match: %s", m)
	}
}
