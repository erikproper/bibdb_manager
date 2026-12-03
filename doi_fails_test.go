package main

import (
	"database/sql"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
)

// A DOI counts as not registered after doiFailsToGiveUp "not found" answers at least
// doiFailGap apart (v30.279); no answer is no fail; "registered" starts again; tables from
// before count an old "not found" as one.
func TestDOIFails(t *testing.T) {
	var err error
	db, err = sql.Open(sqliteDatabaseDriver, sqliteDSN(filepath.Join(t.TempDir(), "d.sqlite3")))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { db.Close(); db = nil }()
	configureDatabasePragmas()
	db.Exec(`CREATE TABLE doi_checks (doi TEXT PRIMARY KEY, status INT NOT NULL, checked INT NOT NULL, kept INT NOT NULL DEFAULT 0)`) //nolint:errcheck
	db.Exec(`INSERT INTO doi_checks VALUES ('10.1/old', 404, 1000, 0), ('10.1/ok', 200, 1000, 0)`)                                    //nolint:errcheck
	ensureDOIChecksTableExists()
	fails := func(doi string) int {
		var n int
		db.QueryRow(`SELECT fails FROM doi_checks WHERE doi = ?`, doi).Scan(&n) //nolint:errcheck
		return n
	}
	if fails("10.1/old") != 1 || fails("10.1/ok") != 0 {
		t.Fatalf("migrated: old %d, ok %d", fails("10.1/old"), fails("10.1/ok"))
	}
	back := func(doi string) {
		db.Exec(`UPDATE doi_checks SET failed = failed - ? WHERE doi = ?`, int64(doiFailGap.Seconds()), doi)
	} //nolint:errcheck

	d := "10.1/x"
	if n := recordDOIAnswer(d, http.StatusNotFound); n != 1 {
		t.Errorf("first: %d", n)
	}
	if n := recordDOIAnswer(d, http.StatusNotFound); n != 1 {
		t.Errorf("again within the gap counted: %d", n)
	}
	back(d)
	if n := recordDOIAnswer(d, 0); n != 1 {
		t.Errorf("no answer changed it: %d", n)
	}
	if n := recordDOIAnswer(d, http.StatusNotFound); n != 2 {
		t.Errorf("second: %d", n)
	}
	back(d)
	if n := recordDOIAnswer(d, http.StatusNotFound); n != doiFailsToGiveUp {
		t.Errorf("third: %d", n)
	}
	if n := recordDOIAnswer(d, http.StatusOK); n != 0 || fails(d) != 0 {
		t.Errorf("registered did not start again: %d", n)
	}
	if n := recordDOIAnswer("10.1/ok", 0); n != 0 {
		t.Errorf("no answer over registered: %d", n)
	}
	var st int
	db.QueryRow(`SELECT status FROM doi_checks WHERE doi = '10.1/ok'`).Scan(&st) //nolint:errcheck
	if st != 200 {
		t.Errorf("no answer overwrote registered: %d", st)
	}
}

// In a bulk run doi.org is not asked (v30.293): a DOI never checked is taken and noted as
// unchecked; one not found before (fewer than 3 times) is refused; both are listed for
// the DOI tasks' Unchecked.
func TestDOIChecksDeferred(t *testing.T) {
	var err error
	db, err = sql.Open(sqliteDatabaseDriver, sqliteDSN(filepath.Join(t.TempDir(), "d.sqlite3")))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { db.Close(); db = nil }()
	configureDatabasePragmas()
	db.Exec(`CREATE TABLE bib_entries (entry_key TEXT, field TEXT, value TEXT)`)             //nolint:errcheck
	db.Exec(`CREATE TABLE bib_entry_keys (entry_key TEXT PRIMARY KEY)`)                      //nolint:errcheck
	db.Exec(`CREATE TABLE superseded_field_values (entry_key TEXT, field TEXT, value TEXT)`) //nolint:errcheck
	db.Exec(`INSERT INTO bib_entry_keys VALUES ('EP-1'), ('EP-2'), ('EP-3'), ('EP-4')`)      //nolint:errcheck
	ensureDOIChecksTableExists()
	was := doiCheckOnWrite
	doiCheckOnWrite = true
	defer func() { doiCheckOnWrite = was }()
	end := deferDOIChecks()
	defer end()
	if ok, why := doiVerdict("EP-1", "10.1/new"); !ok {
		t.Errorf("a new DOI refused: %s", why)
	}
	var st int
	if db.QueryRow(`SELECT status FROM doi_checks WHERE doi = '10.1/new'`).Scan(&st) != nil || st != 0 {
		t.Errorf("not noted as unchecked (%d)", st)
	}
	recordDOIAnswer("10.1/dud", http.StatusNotFound)
	db.Exec(`UPDATE doi_checks SET failed = failed - ? - 10 WHERE doi = '10.1/dud'`, int64(doiFailGap.Seconds())) //nolint:errcheck
	if ok, _ := doiVerdict("EP-1", "10.1/dud"); ok {
		t.Error("a DOI not found before was taken")
	}
	db.Exec(`INSERT INTO bib_entries VALUES ('EP-2', 'doi', '10.1/dud')`) //nolint:errcheck
	recordDOIAnswer("10.1/gone", http.StatusNotFound)
	db.Exec(`UPDATE doi_checks SET failed = failed - ? - 10 WHERE doi = '10.1/gone'`, int64(doiFailGap.Seconds())) //nolint:errcheck
	got := uncheckedDOIs(map[string][]string{"10.1/new": {"EP-1"}, "10.1/dud": {"EP-2"}})
	if len(got) != 2 {
		t.Errorf("unchecked: %v, want the new one and the dud an entry holds (not the gone one)", got)
	}
	// Lineage (v30.302): a DOI checked stays while an entry holds it or still gives it.
	db.Exec(`INSERT INTO bib_entries VALUES ('EP-1', 'doi', '10.1/new')`) //nolint:errcheck
	// A dead DOI an entry holds: taken out, its link kept while the URL gives it.
	db.Exec(`INSERT INTO doi_checks (doi, status, checked, fails, failed) VALUES ('10.1/dead', 404, 1, 3, 1)`)           //nolint:errcheck
	db.Exec(`INSERT INTO bib_entries VALUES ('EP-3', 'doi', '10.1/dead'), ('EP-3', 'url', 'https://doi.org/10.1/DEAD')`) //nolint:errcheck
	// A dead DOI no entry gives any more: forgotten.
	db.Exec(`INSERT INTO doi_checks (doi, status, checked, fails, failed) VALUES ('10.1/gone2', 404, 1, 3, 1)`) //nolint:errcheck
	linkDOICheck("10.1/gone2", "EP-4")
	// A test-prefix DOI: taken out, forgotten.
	db.Exec(`INSERT INTO bib_entries VALUES ('EP-4', 'doi', '10.5555/1.2')`)              //nolint:errcheck
	db.Exec(`INSERT INTO doi_checks (doi, status, checked) VALUES ('10.5555/1.2', 0, 1)`) //nolint:errcheck
	EnforceDOIChecks()
	var left []string
	rows, _ := db.Query(`SELECT doi FROM doi_checks ORDER BY doi`)
	for rows.Next() {
		var d string
		rows.Scan(&d) //nolint:errcheck
		left = append(left, d)
	}
	rows.Close()
	if strings.Join(left, " ") != "10.1/dead 10.1/dud 10.1/new" {
		t.Errorf("left: %v", left)
	}
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM bib_entries WHERE field = 'doi' AND entry_key IN ('EP-3', 'EP-4')`).Scan(&n) //nolint:errcheck
	if n != 0 {
		t.Errorf("dead DOIs left in entries: %d", n)
	}
	if ok, _ := doiVerdict("EP-3", "10.1/dead"); ok {
		t.Error("a dead DOI was taken again")
	}
	if ok, _ := doiVerdict("EP-1", "10.5555/9.9"); ok {
		t.Error("a test-prefix DOI was taken")
	}
	// The URL goes: nothing gives the dead DOI any more, so it is forgotten.
	db.Exec(`DELETE FROM bib_entries WHERE entry_key = 'EP-3'`) //nolint:errcheck
	EnforceDOIChecks()
	if db.QueryRow(`SELECT COUNT(*) FROM doi_checks WHERE doi = '10.1/dead'`).Scan(&n); n != 0 {
		t.Error("a dead DOI nothing gives was kept")
	}
}
