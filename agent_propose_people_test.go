package main

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
)

// TestProposePeople: contributors are found by id, merged id or a name form only one has;
// a relation needs a known kind; both make proposals with the rows the person decides on.
func TestProposePeople(t *testing.T) {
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
		`CREATE TABLE contributors (id TEXT PRIMARY KEY, name TEXT, orcid TEXT)`,
		`CREATE TABLE contributor_names (id TEXT, name TEXT)`,
		`CREATE TABLE contributor_id_oldies (absorbed_id TEXT PRIMARY KEY, canonical_id TEXT)`,
		`INSERT INTO contributors VALUES ('C1', 'Boehm, Barry W.', ''), ('C2', 'Boehm, B.', ''), ('C3', 'Boehm, Barry W', '')`,
		`INSERT INTO contributor_names VALUES ('C1', 'Boehm, B. W.'), ('C3', 'Boehm, B. W.')`,
		`INSERT INTO contributor_id_oldies VALUES ('C9', 'C2')`,
		`CREATE TABLE bib_entry_keys (entry_key TEXT PRIMARY KEY)`,
		`CREATE TABLE bib_entries (entry_key TEXT, field TEXT, value TEXT)`,
		`CREATE TABLE key_aliases (alias TEXT PRIMARY KEY, key TEXT)`,
		`CREATE TABLE old_keys (alias TEXT PRIMARY KEY, key TEXT)`,
		`CREATE TABLE relation_kinds (kind TEXT PRIMARY KEY, family TEXT, first TEXT, second TEXT)`,
		`INSERT INTO relation_kinds VALUES ('version', 'version', 'other version', 'other version')`,
		`CREATE TABLE entry_relations (key1 TEXT, key2 TEXT, kind TEXT, source TEXT)`,
		`INSERT INTO bib_entry_keys VALUES ('EP-1'), ('EP-2')`,
	} {
		if _, err := ro.Exec(q); err != nil {
			t.Fatal(q, err)
		}
	}
	for given, want := range map[string]string{"C1": "C1", "C9": "C2", "Boehm, B.": "C2", "Boehm, B. W.": "more than one", "Nobody": "no contributor"} {
		id, _, err := agentResolveContributor(ro, given)
		got := id
		if err != nil {
			got = err.Error()
		}
		if !strings.Contains(got, want) {
			t.Errorf("%q: %q %v", given, id, err)
		}
	}
	if _, err := agentProposeContributor(nil, ro, TAgentArgs{Contributors: []string{"C1"}, Reason: "r"}); err == nil {
		t.Error("one contributor and no name")
	}
	if _, err := agentProposeContributor(nil, ro, TAgentArgs{Contributors: []string{"C1", "C9", "C3"}, Name: "Boehm, Barry William", Reason: "r"}); err != nil {
		t.Fatal(err)
	}
	p := proposals[0]
	if p.Contributor.Keep != "C1" || len(p.Rows) != 3 || p.Rows[0].Key != "C2" || p.Rows[1].Key != "C3" || p.Rows[2].Field != proposalContributorName || p.Rows[2].New != "Boehm, Barry William" {
		t.Errorf("%+v", p.Rows)
	}
	for i := range p.Rows {
		p.Rows[i].Value = p.Rows[i].New // as proposalSave does, from the page
	}
	v := contributorSave(p, p.Rows, []int{0, 1, 2})
	if len(v.cmds) != 2 || strings.Join(v.cmds[0], " ") != "-merge_contributors C2 C3 C1" || strings.Join(v.cmds[1], " ") != "-rename_contributor C1 Boehm, Barry William" || !v.asks {
		t.Errorf("%q", v.cmds)
	}

	if _, err := agentProposeRelation(nil, ro, TAgentArgs{Keys: []string{"EP-1", "EP-2"}, Kind: "reprint", Reason: "r"}); err == nil || !strings.Contains(err.Error(), "version (") {
		t.Errorf("unknown kind: %v", err)
	}
	if _, err := agentProposeRelation(nil, ro, TAgentArgs{Keys: []string{"EP-1", "EP-2"}, Kind: "version", Reason: "r"}); err != nil {
		t.Fatal(err)
	}
	r := proposals[1]
	if r.Relation.Key1 != "EP-1" || r.Rows[0].New != "version" || r.Rows[0].Old != "" {
		t.Errorf("%+v", r.Rows)
	}
	r.Rows[0].Value = r.Rows[0].New
	if v := relationSave(r, r.Rows, []int{0}); strings.Join(v.cmds[0], " ") != "-relate EP-1 EP-2 version" {
		t.Errorf("%q", v.cmds)
	}
	ro.Exec(`INSERT INTO entry_relations VALUES ('EP-2', 'EP-1', 'version', '')`) //nolint:errcheck
	if got := relationBetween(ro, "EP-1", "EP-2"); got != "version (the other way round)" {
		t.Error(got)
	}

	// An alias: moved from EP-2 (the reprint) to EP-1; a preferred alias or an old key is not.
	for _, q := range []string{
		`INSERT INTO key_aliases VALUES ('royce1970managing', 'EP-2'), ('royce1987managing', 'EP-2')`,
		`INSERT INTO bib_entries VALUES ('EP-2', 'preferredalias', 'royce1987managing'), ('EP-2', 'title', 'Managing'), ('EP-2', 'year', '1987')`,
		`INSERT INTO old_keys VALUES ('EP-8', 'EP-1')`,
	} {
		if _, err := ro.Exec(q); err != nil {
			t.Fatal(q, err)
		}
	}
	for args, want := range map[[2]string]string{{"royce1987managing", "EP-1"}: "preferred alias of EP-2", {"EP-8", "EP-2"}: "old key", {"royce1970managing", "EP-9"}: "no entry"} {
		if _, err := agentProposeAlias(nil, ro, TAgentArgs{Alias: args[0], Key: args[1], Reason: "r"}); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v: %v", args, err)
		}
	}
	if _, err := agentProposeAlias(nil, ro, TAgentArgs{Alias: "royce1970managing", Key: "EP-1", Preferred: true, Reason: "r"}); err != nil {
		t.Fatal(err)
	}
	al := proposals[len(proposals)-1]
	if al.Alias.From != "EP-2" || al.Alias.To != "EP-1" || !strings.Contains(al.Rows[0].Old, "names EP-2") || !strings.Contains(al.Rows[0].New, "preferred") {
		t.Errorf("%+v %+v", al.Alias, al.Rows)
	}
	if v := aliasSave(al, al.Rows, []int{0}); strings.Join(v.cmds[0], " ") != "-move_alias royce1970managing EP-1 preferred" {
		t.Errorf("%q", v.cmds)
	}

	// bib_entry under another key says how it leads there.
	e := &TAgentEntry{Key: "EP-1", Alias: "royce1970managing"}
	for asked, want := range map[string]string{"EP-8": "EP-8 is an old key: that entry was merged into EP-1; cite it as royce1970managing.",
		"royce1970": "royce1970 is an alias of EP-1, into which an entry was merged (EP-8)", "EP-1": "", "royce1970managing": ""} {
		if got := agentAskedNote(ro, asked, e); !strings.HasPrefix(got, want) || (want == "") != (got == "") {
			t.Errorf("%s: %q", asked, got)
		}
	}
}

// TestProposalOutcomeText: what a session hears, also of a new entry and rejected rows.
func TestProposalOutcomeText(t *testing.T) {
	p := &TProposal{ID: "p7", Reason: "Larman and Basili 2003", State: proposalApplied, Message: "Applied: 1 change.",
		Rows: []TProposalRow{{Key: "EP-1", Field: "title", Decision: "accepted", Outcome: "applied"}, {Key: "EP-1", Field: "year", Decision: "rejected"}}}
	got := proposalOutcomeText(p)
	for _, want := range []string{"p7 (Larman and Basili 2003) is applied", "Applied: 1 change.", "Rejected: EP-1 year.", "bib_proposal with id p7"} {
		if !strings.Contains(got, want) {
			t.Errorf("%q lacks %q", got, want)
		}
	}
	p.State, p.Message = proposalRejected, "Rejected."
	if got := proposalOutcomeText(p); strings.Contains(got, "Rejected: EP-1") {
		t.Error(got)
	}
	p.Headline = "Larman 2003"
	if got := proposalOutcomeText(p); !strings.Contains(got, "p7 (Larman 2003) is rejected") {
		t.Error(got)
	}
}
