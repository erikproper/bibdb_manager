package main

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestSelectMergeFromFile: keys another session adds to (or removes from) the .keys file
// survive a save in the Select tab; what was ticked here since the last save wins.
func TestSelectMergeFromFile(t *testing.T) {
	dir := t.TempDir()
	oldFolder, oldBase, oldBib := localDBFolder, bibTeXBaseName, bibTeXFolder
	localDBFolder, bibTeXBaseName, bibTeXFolder = dir+"/", "lib", dir+"/"
	defer func() { localDBFolder, bibTeXBaseName, bibTeXFolder = oldFolder, oldBase, oldBib }()
	db, err := sql.Open(sqliteDatabaseDriver, "file:"+dbPath())
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`CREATE TABLE bib_entry_keys (entry_key TEXT PRIMARY KEY)`,
		`CREATE TABLE key_aliases (alias TEXT PRIMARY KEY, key TEXT)`,
		`CREATE TABLE old_keys (alias TEXT PRIMARY KEY, key TEXT)`,
		`CREATE TABLE bib_entries (entry_key TEXT, field TEXT, value TEXT)`,
		`INSERT INTO bib_entry_keys VALUES ('A'), ('B'), ('C'), ('D'), ('E')`,
		`INSERT INTO bib_entries VALUES ('A','preferredalias','a1'), ('B','preferredalias','b1'), ('C','preferredalias','c1'), ('D','preferredalias','d1'), ('E','preferredalias','e1')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(q, err)
		}
	}
	db.Close()

	paper := filepath.Join(dir, "paper")
	os.Mkdir(paper, 0o755)
	keys := filepath.Join(paper, "refs.keys")
	os.WriteFile(keys, []byte("a1;A;a1\nb1;B;b1\nc1;C;c1\n"), 0o644)
	s := &TSelectSession{ID: "t", File: TSelectFile{Dir: paper, Name: "refs", KeyMapping: true}}
	s.read()

	// Here: tick D, untick C.
	if _, err := s.toggle("D"); err != nil {
		t.Fatal(err)
	}
	s.toggle("C")
	// Meanwhile another session adds E and removes B, and also takes C out.
	time.Sleep(10 * time.Millisecond)
	os.WriteFile(keys, []byte("a1;A;a1\ne1;E;e1\n"), 0o644)

	if err := s.save(); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(keys)
	got := strings.TrimSpace(string(data))
	want := "a1;A;a1\nd1;D;d1\ne1;E;e1"
	if got != want {
		t.Fatalf("saved:\n%s\nwant:\n%s", got, want)
	}
	// A save leaves nothing to take in.
	s.mu.Lock()
	if s.mergeFromFile() {
		t.Error("taken in after its own save")
	}
	s.mu.Unlock()
}
