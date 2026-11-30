package main

import (
	"database/sql"
	"path/filepath"
	"testing"
)

// Abstracts in their own table (v30.229): the first is kept; the same one again (other
// spacing, braces, punctuation) changes nothing; another from an import is a candidate;
// one by hand replaces it; a merge carries it over.
func TestEntryAbstracts(t *testing.T) {
	var err error
	db, err = sql.Open(sqliteDatabaseDriver, sqliteDSN(filepath.Join(t.TempDir(), "a.sqlite3")))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { db.Close(); db = nil }()
	configureDatabasePragmas()
	ensureEntryAbstractsTablesExist()
	count := func(q string, args ...any) int {
		var n int
		db.QueryRow(q, args...).Scan(&n) //nolint:errcheck
		return n
	}

	setEntryAbstract("EP-1", "We study\n  {enterprise}   architecture.")
	if got := entryAbstract(nil, "EP-1"); got != "We study {enterprise} architecture." {
		t.Errorf("kept as %q", got)
	}
	setEntryAbstract("EP-1", "We study enterprise architecture")
	if n := count(`SELECT COUNT(*) FROM entry_abstract_candidates`); n != 0 {
		t.Errorf("the same abstract became a candidate (%d)", n)
	}
	setEntryAbstract("EP-1", "Something else entirely.")
	if got := entryAbstract(nil, "EP-1"); got != "We study {enterprise} architecture." {
		t.Errorf("an import replaced it: %q", got)
	}
	if n := count(`SELECT COUNT(*) FROM entry_abstract_candidates WHERE entry_key = 'EP-1'`); n != 1 {
		t.Errorf("candidates: %d, want 1", n)
	}

	abstractByPerson = true
	setEntryAbstract("EP-1", "Something else entirely.")
	abstractByPerson = false
	if got := entryAbstract(nil, "EP-1"); got != "Something else entirely." {
		t.Errorf("by hand: %q", got)
	}
	if n := count(`SELECT COUNT(*) FROM entry_abstract_candidates WHERE entry_key = 'EP-1'`); n != 1 {
		t.Errorf("after by hand: %d candidates, want 1 (the old one; the chosen one taken)", n)
	}

	mergeAbstract("EP-1", "EP-2")
	deleteEntryAbstracts("EP-1")
	if got := entryAbstract(nil, "EP-2"); got != "Something else entirely." {
		t.Errorf("merged: %q", got)
	}
	if n := count(`SELECT COUNT(*) FROM entry_abstract_candidates WHERE entry_key = 'EP-2'`); n != 1 {
		t.Errorf("merged candidates: %d", n)
	}
	if n := count(`SELECT COUNT(*) FROM entry_abstracts WHERE entry_key = 'EP-1'`); n != 0 {
		t.Error("the merged-away entry kept its abstract")
	}
}

func TestAbstractToLaTeX(t *testing.T) {
	htmlCmdOpen["i"], htmlCmdClose["i"] = `{\emph{`, `}}` // as html_commands_map.csv (loaded at start, not in tests)
	for in, want := range map[string]string{
		`<p>Process mining &amp; visual analytics.</p> <p>Second.</p>`:          `Process mining \& visual analytics. Second.`,
		`<jats:p>We study <jats:italic>x</jats:italic> at 50% load.</jats:p>`:   `We study {\emph{x}} at 50\% load.`,
		`Already \& LaTeX, 75.76\% and {\textquoteleft}mining{\textquoteright}`: `Already \& LaTeX, 75.76\% and {\textquoteleft}mining{\textquoteright}`,
		`a &lt; b && c`: `a $<$ b \&\& c`,
	} {
		if got := normaliseAbstract(in); got != want {
			t.Errorf("normaliseAbstract(%q) = %q, want %q", in, got, want)
		}
	}
}
