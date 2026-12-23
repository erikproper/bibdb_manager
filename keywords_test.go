package main

import (
	"database/sql"
	"path/filepath"
	"testing"
)

func TestNormaliseKeywords(t *testing.T) {
	for in, want := range map[string]string{
		"Domain modeling;  digital\n twins, {LLM}":   "digital twins, domain modeling, LLM",
		"Digital Twins, DSS, SAP LeanIX, Human-Computer Interaction, K\\\"onig": "digital twins, DSS, human-computer interaction, K\\\"onig, SAP LeanIX",
		"a, A, a.;, b · c":                           "a, b, c",
		" , ; ":                                      "",
		`Enterprise Architecture, enterprise-architecture`: "enterprise architecture",
	} {
		if got := normaliseKeywords(in); got != want {
			t.Errorf("normaliseKeywords(%q) = %q, want %q", in, got, want)
		}
	}
	if keywordSetKey("b, A") != keywordSetKey("a; B") {
		t.Error("the same set, other order and case: other set keys")
	}
	if got := addKeywords("a, b", "B, c"); got != "a, b, c" {
		t.Errorf("addKeywords: %q", got)
	}
}

// An import's keywords fill an empty field; the same ones, or fewer, change nothing; others
// are a candidate, and the entry keeps its own; a merge carries the candidates over.
func TestResolveKeywords(t *testing.T) {
	var err error
	db, err = sql.Open(sqliteDatabaseDriver, sqliteDSN(filepath.Join(t.TempDir(), "k.sqlite3")))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { db.Close(); db = nil }()
	configureDatabasePragmas()
	ensureEntryKeywordsTableExists()
	count := func(key string) int {
		var n int
		db.QueryRow(`SELECT COUNT(*) FROM entry_keyword_candidates WHERE entry_key = ?`, key).Scan(&n) //nolint:errcheck
		return n
	}

	if got := resolveKeywords("EP-1", "dblp", "B; a", ""); got != "a, b" {
		t.Errorf("empty field: %q", got)
	}
	if got := resolveKeywords("EP-1", "dblp", "A", "b, a"); got != "a, b" || count("EP-1") != 0 {
		t.Errorf("fewer: %q, %d candidates", got, count("EP-1"))
	}
	if got := resolveKeywords("EP-1", "import: x", "a, c", "b, a"); got != "a, b" || count("EP-1") != 1 {
		t.Errorf("others: %q, %d candidates", got, count("EP-1"))
	}
	resolveKeywords("EP-1", "import: y", "c; A", "b, a") // the same set again
	if count("EP-1") != 1 {
		t.Errorf("the same set twice: %d candidates", count("EP-1"))
	}
	mergeKeywordCandidates("EP-1", "EP-2")
	if count("EP-1") != 0 || count("EP-2") != 1 {
		t.Errorf("merged: %d, %d", count("EP-1"), count("EP-2"))
	}
	deleteKeywordCandidates("EP-2")
	if count("EP-2") != 0 {
		t.Error("deleted entry kept its candidates")
	}
}
