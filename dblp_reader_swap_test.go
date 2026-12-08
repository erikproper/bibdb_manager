package main

import (
	"database/sql"
	"os"
	"testing"
	"time"
)

// writeDblpMetaStore writes a store at path holding only a meta table naming xml.
func writeDblpMetaStore(t *testing.T, path, xml string) {
	t.Helper()
	db, err := sql.Open(sqliteDatabaseDriver, "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, q := range []string{`CREATE TABLE meta (name TEXT PRIMARY KEY, value TEXT)`,
		`INSERT INTO meta VALUES ('xml_file', '` + xml + `')`} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
}

// TestDblpReaderSeesSwappedStore: a store swapped in by another process (a job run
// as the service's child) is read once the recheck interval has passed.
func TestDblpReaderSeesSwappedStore(t *testing.T) {
	saved := localDBFolder
	localDBFolder = t.TempDir() + "/"
	t.Cleanup(func() { closeDblpReader(); localDBFolder = saved })
	closeDblpReader()
	if err := os.MkdirAll(dblpFolder(), 0o755); err != nil {
		t.Fatal(err)
	}
	writeDblpMetaStore(t, dblpDBPath(), "dblp-old.xml.gz")
	if got := readDblpCurrentXML(); got != "dblp-old.xml.gz" {
		t.Fatalf("before the swap: %q", got)
	}
	writeDblpMetaStore(t, dblpDBNewPath(), "dblp-new.xml.gz")
	if err := os.Rename(dblpDBNewPath(), dblpDBPath()); err != nil {
		t.Fatal(err)
	}
	dblpReader.Lock()
	dblpReader.checked = time.Time{} // as if the interval had passed
	dblpReader.Unlock()
	if got := readDblpCurrentXML(); got != "dblp-new.xml.gz" {
		t.Fatalf("after the swap: %q", got)
	}
}

// TestOrcidStoreSeesSwappedStore: after another process renamed a new store over
// the open one, ORCID records are written to the new file, not refused (1032).
func TestOrcidStoreSeesSwappedStore(t *testing.T) {
	saved := localDBFolder
	localDBFolder = t.TempDir() + "/"
	t.Cleanup(func() { closeOrcidStore(); localDBFolder = saved })
	closeOrcidStore()
	if err := os.MkdirAll(dblpFolder(), 0o755); err != nil {
		t.Fatal(err)
	}
	writeDblpMetaStore(t, dblpDBPath(), "dblp-old.xml.gz")
	if err := writeOrcidRecord(orcidStoreDB(), "0000-0000-0000-0001", &orcidCacheEntry{CreditName: "A"}); err != nil {
		t.Fatal(err)
	}
	writeDblpMetaStore(t, dblpDBNewPath(), "dblp-new.xml.gz")
	if err := os.Rename(dblpDBNewPath(), dblpDBPath()); err != nil { // as a child process does: the service is not told
		t.Fatal(err)
	}
	orcidStore.checked = time.Now().Add(-time.Hour)
	if err := writeOrcidRecord(orcidStoreDB(), "0000-0000-0000-0002", &orcidCacheEntry{CreditName: "B"}); err != nil {
		t.Fatalf("after the swap: %v", err)
	}
	if e := readOrcidRecord("0000-0000-0000-0002"); e == nil || e.CreditName != "B" {
		t.Errorf("not in the new store: %+v", e)
	}
}
