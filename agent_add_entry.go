/*
 *
 * Module:    bibdb_manager
 * Component:
 * - service
 *   - agent_add_entry
 *
 * New entries from an agent (Erik, 2026-12-01: ChatGPT is to cover a paper's bib file
 * with a .keys file, without a harvest's questions). The agent call "add_entry" (MCP tool
 * bib_add_entry) proposes a publication the library lacks: its type, its fields, and its
 * key in the source file (kept as a key alias). The manager refuses it when the library
 * seems to have it already (the same DOI, or the same title), naming the entries, unless
 * the agent says which of them it checked are other publications. Otherwise it is a
 * proposal like any other (agent_proposals.go): reviewed in the Dialogue tab, or applied
 * at once with -yes; applying runs -add_entry, which makes the entry (a new key), and the
 * proposal then names the key (bib_proposal). No checks run on it (they may ask): the
 * values are normalised as for any edit.
 *
 * Creator: Henderik A. Proper (e.proper@acm.org), Luxembourg, in collaboration with Claude.ai
 *
 * Version of: 01.12.2026
 *
 */

package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
)

// TProposalNew is what makes a proposal a new entry.
type TProposalNew struct {
	Type  string `json:"type"`
	Alias string `json:"alias,omitempty"` // its key in the source file
	Key   string `json:"key,omitempty"`   // the key it got, once added
	DBLP  string `json:"dblp,omitempty"`  // added from this DBLP record
}

// TEntryNew is -add_entry's argument.
type TEntryNew struct {
	Type   string            `json:"type"`
	Alias  string            `json:"alias,omitempty"`
	Fields map[string]string `json:"fields"`
	Source string            `json:"source,omitempty"`
	DBLP   string            `json:"dblp,omitempty"` // add the DBLP record; Fields only fill in
}

const addedEntryPrefix = "Added entry: "

var reAddedEntry = regexp.MustCompile(addedEntryPrefix + `(\S+)`)

// agentSameTitle is a title reduced to its letters and digits, for spotting the same one.
func agentSameTitle(title string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(TeXStringIndexer(title)) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// agentLikelyPresent are the entries that seem to be the publication already: the same
// DOI, or the same title.
func agentLikelyPresent(ro *sql.DB, doi, title string) []string {
	found := map[string]bool{}
	if doi != "" {
		rows, err := ro.Query(`SELECT entry_key FROM bib_entries WHERE field = 'doi' AND lower(value) = lower(?)`, doi)
		if err == nil {
			for rows.Next() {
				var k string
				if rows.Scan(&k) == nil {
					found[k] = true
				}
			}
			rows.Close()
		}
	}
	if want := agentSameTitle(title); len(want) >= 12 {
		rows, err := ro.Query(`SELECT entry_key, value FROM bib_entries WHERE field = 'title'`)
		if err == nil {
			for rows.Next() {
				var k, t string
				if rows.Scan(&k, &t) == nil && agentSameTitle(t) == want {
					found[k] = true
				}
			}
			rows.Close()
		}
	}
	keys := make([]string, 0, len(found))
	for k := range found {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func agentAddEntry(s *TService, ro *sql.DB, a TAgentArgs) (any, error) {
	dblp := normalizeDblpKey(strings.TrimSpace(a.DBLP))
	var record *TAgentDblpRecord
	if dblp != "" {
		if record = agentDblpRecord(ro, dblp); record == nil {
			return nil, fmt.Errorf("add_entry: no DBLP record %s in the local DBLP store (look it up with bib_dblp)", dblp)
		}
		if record.InLibrary != "" {
			return map[string]any{"proposal": nil, "key": record.InLibrary,
				"message": "Not proposed: DBLP:" + dblp + " is in the library as " + record.InLibrary + ": use that entry."}, nil
		}
		a.Type = record.Type
		merged := map[string]string{}
		allowed := BibTeXAllowedEntryFields[record.Type].Set()
		for f, v := range record.Fields {
			if allowed.Contains(f) { // DBLP's own (e.g. stream) are not shown
				merged[f] = v
			}
		}
		for f, v := range a.Fields { // the agent's own fields only fill in (e.g. an abstract)
			f = strings.ToLower(strings.TrimSpace(f))
			if merged[f] == "" {
				merged[f] = v
			}
		}
		delete(merged, "crossref") // added with the entry, as a library entry
		a.Fields = merged
	}
	typ := strings.ToLower(strings.TrimSpace(a.Type))
	if _, known := BibTeXAllowedEntryFields[typ]; !known {
		return nil, fmt.Errorf("add_entry: not a known entry type: %q", a.Type)
	}
	if strings.TrimSpace(a.Reason) == "" {
		return nil, fmt.Errorf("add_entry: give a reason (where the entry comes from, and why it is not in the library)")
	}
	fields := map[string]string{}
	for f, v := range a.Fields {
		f, v = strings.ToLower(strings.TrimSpace(f)), strings.TrimSpace(v)
		if v != "" && f != "entrytype" {
			fields[f] = v
		}
	}
	if fields["title"] == "" {
		return nil, fmt.Errorf("add_entry: a title is needed")
	}
	if fields["doi"] != "" {
		fields["doi"] = NormaliseDOIValue(nil, fields["doi"])
	}
	alias := strings.TrimSpace(a.Key)
	if alias != "" {
		if k := agentResolveKey(ro, alias); k != "" {
			return nil, fmt.Errorf("add_entry: %s is already a key of %s: that is the entry (check it with bib_entry). When it is another work, add this one with no key, then propose moving the alias with bib_propose_alias", alias, k)
		}
	}
	var present []string
	for _, k := range agentLikelyPresent(ro, fields["doi"], fields["title"]) {
		if !containsString(a.Keys, k) {
			present = append(present, k)
		}
	}
	if len(present) > 0 {
		return map[string]any{"proposal": nil, "likely_present": present,
			"message": "Not proposed: the library seems to have it (the same DOI or title): " + strings.Join(present, ", ") +
				". Check them with bib_entry. If one is this publication, use it. If none is (e.g. a different paper with the same title), call again with their keys in keys."}, nil
	}
	p := &TProposal{Client: a.client, Reason: strings.TrimSpace(a.Reason), Evidence: strings.TrimSpace(a.Evidence),
		State: proposalOpen, New: &TProposalNew{Type: typ, Alias: alias, DBLP: dblp}}
	names := make([]string, 0, len(fields))
	for f := range fields {
		names = append(names, f)
	}
	sort.Strings(names)
	allowed := BibTeXAllowedEntryFields[typ].Set()
	for _, f := range names {
		row := TProposalRow{Asked: alias, Field: f, New: fields[f], Title: fields["title"]}
		switch {
		case !reFieldName.MatchString(f) || proposalNotFields[f]:
			row.Problems = append(row.Problems, "not a field that can be proposed: "+f)
		case f != AbstractField && !allowed.Contains(f):
			row.Problems = append(row.Problems, fmt.Sprintf("@%s has no field %s", typ, f))
		}
		p.Rows = append(p.Rows, row)
	}
	out := storeProposal(p)
	answer := map[string]any{"proposal": out,
		"message": "Proposed as a new entry: the person reviews it in the web UI's Dialogue tab. Once applied, bib_proposal names its key (new_entry.key)."}
	if s != nil && s.web != nil {
		answer["review"] = s.web.URL() + "#dialogue"
		if a.yes {
			answer["message"] = proposalApplyAtOnce(s, out) + " Its key: ask bib_proposal (new_entry.key); it may take a moment while the service is busy."
		}
	}
	return answer, nil
}

// newEntrySave makes the save that adds a new-entry proposal's accepted rows as an entry.
func newEntrySave(p *TProposal, chosen []TProposalRow, chosenAt []int, dir string) *TWebSave {
	e := TEntryNew{Type: p.New.Type, Alias: p.New.Alias, DBLP: p.New.DBLP, Fields: map[string]string{},
		Source: fmt.Sprintf("%s (proposal %s)", clientSource(p.Client), p.ID)}
	for _, row := range chosen {
		e.Fields[row.Field] = row.Value
	}
	data, _ := json.Marshal(e)
	v := &TWebSave{cmds: [][]string{{"-add_entry", string(data)}}, dir: dir, out: &collectSink{},
		from: clientSource(p.Client) + ", proposal " + p.ID}
	v.outcome = func(codes []int) (bool, string) {
		ok := len(codes) == 1 && codes[0] == 0
		key := ""
		if m := reAddedEntry.FindStringSubmatch(v.out.text()); m != nil {
			key = m[1]
		}
		ok = ok && key != ""
		var stored []string
		if ok {
			rows := make([]TProposalRow, len(chosen))
			for i, row := range chosen {
				row.Key = key
				rows[i] = row
			}
			stored = readStored(rows)
		}
		proposalsMu.Lock()
		defer proposalsMu.Unlock()
		p.Decided = time.Now()
		for i := range p.Rows {
			p.Rows[i].Decision = "rejected"
		}
		for n, i := range chosenAt {
			row := &p.Rows[i]
			row.Decision, row.Value = "accepted", chosen[n].Value
			switch {
			case !ok:
				row.Outcome = "not applied"
			case stored[n] == row.Value:
				row.Key, row.Stored, row.Outcome = key, stored[n], "applied"
			default:
				row.Key, row.Stored, row.Outcome = key, stored[n], "applied; the library stored it as: "+stored[n]
			}
		}
		if ok {
			p.State, p.New.Key = proposalApplied, key
			p.Message = "Added as " + key + "."
		} else {
			p.State, p.Message = proposalFailed, "Not added: see the task's report in the Activity tab."
		}
		saveProposals()
		return ok, p.Message
	}
	return v
}

// checkAddedEntry runs the usual checks on an entry just added, as a harvest does on what it
// adds (v30.463; Erik, 2026-12-24: a plugin's new entry gets the double-entry and DBLP
// checks too); it is the entry's key after them (merged into another, as a double).
func checkAddedEntry(key string) string {
	if Library.QuitWasRequested() {
		return key
	}
	if !userIO.IsInteractive() { // a proposal applied: no one to answer the checks' questions here (v30.465)
		messagef("  %s: the checks wait for a run with someone to answer (Check, or the Tasks tab's DBLP candidates and duplicates)\n", key)
		return key
	}
	Library.ReadKeyNonDoublesFile()
	Library.Progress("  Checking %s", key)
	doAllChecks(key)
	key = Library.MapEntryKey(key)
	if dblpKey := Library.EntryFieldValueity(key, DBLPField); dblpKey != "" { // as a harvest's fixEntry
		Library.MaybeMergeDBLPEntry(dblpKey, key, true)
	} else if !findLibraryEqualWithDblp(key) {
		maybeFindDBLPCandidates(key)
	}
	return Library.MapEntryKey(key)
}

// doAddEntry is -add_entry <json {type, alias, fields, source}>: a new entry (a new key),
// its source key kept as a key alias; says "Added entry: <key>".
func doAddEntry(args []string) {
	var e TEntryNew
	if err := json.Unmarshal([]byte(args[0]), &e); err != nil {
		messagef("add_entry: not a valid entry: %s\n", err)
		endRun(1)
	}
	if _, known := BibTeXAllowedEntryFields[e.Type]; e.DBLP == "" && (!known || e.Fields["title"] == "") {
		messagef("add_entry: a known type and a title are needed\n")
		endRun(1)
	}
	if !openLibraryToUpdate() {
		return
	}
	if e.DBLP != "" {
		doAddEntryFromDblp(e)
		return
	}
	abstract := e.Fields[AbstractField]
	fields := map[string]string{EntryTypeField: e.Type}
	for f, v := range e.Fields {
		if f != AbstractField {
			fields[f] = v
		}
	}
	key := Library.MapEntryKey(addHarvestEntry(&Library, TBibTeXEntry{Key: e.Alias, Fields: fields}))
	if abstract != "" {
		abstractSourceByHand = e.Source
		setFieldByHand(key, AbstractField, abstract)
		abstractSourceByHand = ""
	}
	if e.Source != "" {
		for f := range e.Fields {
			if f == AbstractField || f == "author" || f == "editor" {
				continue
			}
			if v := Library.EntryFieldValueity(key, f); v != "" {
				Library.setLineage(key, f, v, e.Source, false)
			}
		}
	}
	if e.Alias != "" {
		maybeCollectKeyAlias(&Library, e.Alias, key)
	}
	Library.CheckAndEnforcePreferredAlias(Library.buildEntry(key))
	Library.applyGroupRules(key)
	bibEntriesModified = true
	key = checkAddedEntry(key)
	resultf("%s%s\n", addedEntryPrefix, key)
}

// doAddEntryFromDblp adds e's DBLP record as -add_dblp_entry does (with its crossref
// parent); e's other fields fill in what the record lacks, normalised as any value from
// outside.
func doAddEntryFromDblp(e TEntryNew) {
	Library.ReadKeyNonDoublesFile()
	key := Library.LookupDBLPKey(e.DBLP)
	if key == "" {
		if key = Library.MaybeAddDBLPEntry(e.DBLP); key == "" {
			messagef("add_entry: could not add DBLP:%s\n", e.DBLP)
			endRun(1)
		}
		Library.MarkDblpKeyMissing(key, e.DBLP)
	}
	key = Library.MapEntryKey(key)
	for f, v := range e.Fields {
		if f == "crossref" || f == DBLPField || Library.EntryFieldValueity(key, f) != "" {
			continue
		}
		if f == AbstractField {
			if entryAbstract(nil, key) == "" {
				abstractSourceByHand = e.Source
				setFieldByHand(key, AbstractField, v)
				abstractSourceByHand = ""
			}
			continue
		}
		// Normalised and mapped as any value from outside (the caller's, not DBLP's: DBLP's
		// record is normalised when read); stored raw before 30.469 (Erik, 2026-12-24: "a
		// SERIOUS bug").
		Library.ProcessRawEntryFieldValue(key, f, v)
		if e.Source != "" {
			if stored := Library.EntryFieldValueity(key, f); stored != "" {
				Library.setLineage(key, f, stored, e.Source, false)
			}
		}
	}
	if e.Alias != "" {
		maybeCollectKeyAlias(&Library, e.Alias, key)
	}
	Library.CheckAndEnforcePreferredAlias(Library.buildEntry(key))
	Library.applyGroupRules(key)
	bibEntriesModified = true
	key = checkAddedEntry(key)
	resultf("%s%s\n", addedEntryPrefix, key)
}
