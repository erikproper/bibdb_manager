package main

import (
	"database/sql"
	"net/http"
	"path/filepath"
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
