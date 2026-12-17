package main

import (
	"database/sql"
	"errors"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// TestProposeEmail: what is proposed, also with -yes, only waits; a failed draft can be tried
// again under the same name; what the person saved is kept.
func TestProposeEmail(t *testing.T) {
	accessForTest(t)
	savedProposals, savedLoaded, savedCount, savedNotify := proposals, proposalsLoaded, proposalCount, proposalNotify
	proposals, proposalsLoaded, proposalCount, proposalNotify = nil, true, 0, nil
	defer func() {
		proposals, proposalsLoaded, proposalCount, proposalNotify = savedProposals, savedLoaded, savedCount, savedNotify
	}()
	ro, err := sql.Open(sqliteDatabaseDriver, sqliteDSN(filepath.Join(t.TempDir(), "p.sqlite3")))
	if err != nil {
		t.Fatal(err)
	}
	defer ro.Close()
	for _, q := range []string{
		`CREATE TABLE bib_entry_keys (entry_key TEXT PRIMARY KEY)`,
		`CREATE TABLE bib_entries (entry_key TEXT, field TEXT, value TEXT)`,
		`CREATE TABLE key_aliases (alias TEXT PRIMARY KEY, key TEXT)`,
		`CREATE TABLE old_keys (alias TEXT PRIMARY KEY, key TEXT)`,
		`INSERT INTO bib_entry_keys VALUES ('EP-1'), ('EP-2')`,
		`INSERT INTO key_aliases VALUES ('one', 'EP-1')`,
	} {
		if _, err := ro.Exec(q); err != nil {
			t.Fatal(q, err)
		}
	}
	good := TAgentArgs{Keys: []string{"one", "EP-2", "EP-1"}, Subject: "Papers", Text: "Hello", Reason: "asked", yes: true}
	for problem, change := range map[string]func(*TAgentArgs){
		"reason":            func(a *TAgentArgs) { a.Reason = " " },
		"a text":            func(a *TAgentArgs) { a.Text = "" },
		"give the entries":  func(a *TAgentArgs) { a.Keys = nil },
		`no entry "EP-9"`:   func(a *TAgentArgs) { a.Keys = []string{"EP-9"} },
		"e-mail addresses,": func(a *TAgentArgs) { a.Recipients = "nobody" },
	} {
		a := good
		change(&a)
		if _, err := agentProposeEmail(nil, ro, a); err == nil || !strings.Contains(err.Error(), problem) {
			t.Errorf("%s: %v", problem, err)
		}
	}
	if len(proposals) != 0 {
		t.Fatalf("%d proposals of refused e-mails", len(proposals))
	}
	if _, err := agentProposeEmail(nil, ro, good); err != nil {
		t.Fatal(err)
	}
	p := proposals[0]
	if p.State != proposalOpen || !slices.Equal(p.Email.Keys, []string{"EP-1", "EP-2"}) || !p.Email.Signed {
		t.Errorf("%+v %+v", p, p.Email)
	}
	ro.Exec(`DELETE FROM bib_entry_keys WHERE entry_key = 'EP-2'`) //nolint:errcheck
	ro.Exec(`INSERT INTO old_keys VALUES ('EP-2', 'EP-1')`)        //nolint:errcheck
	if !followMergedEmail(ro, p) || followMergedEmail(ro, p) || !slices.Equal(p.Email.Keys, []string{"EP-1"}) {
		t.Errorf("after a merge: %v", p.Email.Keys)
	}

	var names []string
	var refuse error
	draft := func(m TMailRequest) (string, error) {
		names = append(names, m.Draft)
		if !m.textOnly || m.Signed == nil || *m.Signed {
			t.Errorf("%+v", m)
		}
		return "The draft is there.", refuse
	}
	mine := *p.Email
	mine.Subject, mine.Signed = "My papers", false
	refuse = errors.New("no login")
	if _, status, err := draftOfProposal(p.ID, mine, draft); err == nil || status != http.StatusConflict || p.State != proposalOpen || p.Email.Subject != "Papers" {
		t.Errorf("failed: %v %d %+v", err, status, p)
	}
	refuse = nil
	if _, _, err := draftOfProposal(p.ID, mine, draft); err != nil || p.State != proposalApplied || p.Email.Subject != "My papers" || p.Message != "The draft is there." {
		t.Errorf("made: %v %+v", err, p)
	}
	if _, status, err := draftOfProposal(p.ID, mine, draft); err == nil || status != http.StatusNotFound {
		t.Error("a second time")
	}
	if len(names) != 2 || names[0] == "" || names[0] != names[1] {
		t.Errorf("draft names: %q", names)
	}
}
