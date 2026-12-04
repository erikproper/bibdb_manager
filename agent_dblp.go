/*
 *
 * Module:    bibdb_manager
 * Component:
 * - service
 *   - agent_dblp
 *
 * DBLP for an agent (Erik, 2026-12-01: ChatGPT, covering a paper's bib file, is to find
 * the DBLP record of an entry rather than type its fields). The agent call "dblp" (MCP
 * tool bib_dblp) looks up the local DBLP store (dblp.sqlite3): by DBLP key (or part of
 * one), by title (the title index the checks use: case, accents and punctuation do not
 * count), by a library entry (its title), by an author's DBLP name or ORCID (narrowed by
 * words of the title). Each record comes as BibTeX, with its crossref parent and the
 * library entry that already holds its DBLP key.
 *
 * What an agent then does with a record:
 * - link it to a library entry: bib_propose with field "dblp". Applying runs -link_dblp,
 *   the association the checks make for a chosen DBLP candidate (the entry is merged with
 *   the DBLP record), not a plain edit of the field;
 * - add it as a new entry: bib_add_entry with dblp (agent_add_entry.go). Applying runs
 *   -add_entry, which adds the entry from DBLP (with its crossref parent) as -add_dblp_entry
 *   does.
 *
 * Creator: Henderik A. Proper (e.proper@acm.org), Luxembourg, in collaboration with Claude.ai
 *
 * Version of: 01.12.2026
 *
 */

package main

import (
	"database/sql"
	"fmt"
	"sort"
	"strings"
)

const (
	agentDblpLimitDefault = 20
	agentDblpLimitMax     = 200
	agentDblpKeySearchMax = 10
	agentDblpScanMax      = 5000 // records of a name or ORCID looked at
)

// TAgentDblpRecord is one DBLP record, for an agent.
type TAgentDblpRecord struct {
	DBLP       string            `json:"dblp"`
	Type       string            `json:"type"`
	Fields     map[string]string `json:"fields"`
	BibTeX     string            `json:"bibtex"`
	Parent     string            `json:"parent,omitempty"`       // its crossref, a DBLP key
	ParentName string            `json:"parent_title,omitempty"` // the parent's title
	InLibrary  string            `json:"library_key,omitempty"`  // the entry that holds this DBLP key
}

// agentDblpLibraryKeys are the library entries that hold these DBLP keys (DBLP key →
// entry), from the dblp fields: one scan of bib_entries (no index on values; ≈ 0.2 s).
func agentDblpLibraryKeys(ro *sql.DB, dblpKeys []string) map[string]string {
	out := map[string]string{}
	if len(dblpKeys) == 0 {
		return out
	}
	args := make([]any, len(dblpKeys))
	marks := make([]string, len(dblpKeys))
	for i, k := range dblpKeys {
		args[i], marks[i] = k, "?"
	}
	rows, err := ro.Query(`SELECT value, entry_key FROM bib_entries WHERE field = 'dblp' AND value IN (`+strings.Join(marks, ",")+`)`, args...)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var d, k string
		if rows.Scan(&d, &k) == nil {
			out[d] = k
		}
	}
	return out
}

// agentDblpLibraryKey is the library entry that holds dblpKey ("": none).
func agentDblpLibraryKey(ro *sql.DB, dblpKey string) string {
	return agentDblpLibraryKeys(ro, []string{dblpKey})[dblpKey]
}

// agentDblpBibTeX renders a DBLP entry as BibTeX.
func agentDblpBibTeX(dblpKey string, e *TBibTeXEntry) string {
	names := make([]string, 0, len(e.Fields))
	for f := range e.Fields {
		if f != EntryTypeField {
			names = append(names, f)
		}
	}
	sort.Strings(names)
	var b strings.Builder
	fmt.Fprintf(&b, "@%s{%s,\n", e.Fields[EntryTypeField], KeyForDBLP(dblpKey))
	for _, f := range names {
		fmt.Fprintf(&b, "  %s = {%s},\n", f, e.Fields[f])
	}
	b.WriteString("}\n")
	return b.String()
}

// agentDblpRecord is dblpKey's record (nil: not in the store), with the entry that holds it.
func agentDblpRecord(ro *sql.DB, dblpKey string) *TAgentDblpRecord {
	r := agentDblpRecordOnly(dblpKey)
	if r != nil {
		r.InLibrary = agentDblpLibraryKey(ro, dblpKey)
	}
	return r
}

// agentDblpRecordOnly is dblpKey's record, without the library's entry.
func agentDblpRecordOnly(dblpKey string) *TAgentDblpRecord {
	e := dblpEntryFromStore(dblpKey)
	if e == nil {
		return nil
	}
	delete(e.Fields, "stream") // DBLP's own
	r := &TAgentDblpRecord{DBLP: dblpKey, Type: e.Fields[EntryTypeField], Fields: map[string]string{},
		BibTeX: agentDblpBibTeX(dblpKey, e), Parent: e.Fields["crossref"]}
	for f, v := range e.Fields {
		if f != EntryTypeField {
			r.Fields[f] = v
		}
	}
	if r.Parent != "" {
		if pe := dblpEntryFromStore(r.Parent); pe != nil {
			r.ParentName = pe.Fields["title"]
		}
	}
	return r
}

// agentDblpWords are the words of a title or query, as the title index sees them.
func agentDblpWords(s string) []string {
	return strings.Fields(strings.ToLower(TeXStringIndexer(s)))
}

func agentDblp(_ *TService, ro *sql.DB, a TAgentArgs) (any, error) {
	limit := a.Limit
	if limit <= 0 {
		limit = agentDblpLimitDefault
	}
	limit = min(limit, agentDblpLimitMax)
	var keys []string
	note := ""
	title := strings.TrimSpace(a.Title)
	entryDblp := ""
	answer0 := "" // a note on a search by words
	if a.Key != "" {
		key := agentResolveKey(ro, a.Key)
		if key == "" {
			return nil, fmt.Errorf("dblp: no entry %q", a.Key)
		}
		ro.QueryRow(`SELECT value FROM bib_entries WHERE entry_key = ? AND field = 'dblp'`, key).Scan(&entryDblp) //nolint:errcheck
		if title == "" {
			ro.QueryRow(`SELECT value FROM bib_entries WHERE entry_key = ? AND field = 'title'`, key).Scan(&title) //nolint:errcheck
		}
	}
	switch dblp := normalizeDblpKey(strings.TrimSpace(a.DBLP)); {
	case dblp != "":
		if readDblpJSONEntry(dblp) != nil {
			keys = []string{dblp}
		} else if strings.Count(dblp, "/") >= 2 {
			keys = searchDblpKeysContaining(dblp, agentDblpKeySearchMax)
			note = "No DBLP key " + dblp + ", nor one that contains it."
		} else {
			note = "No DBLP key " + dblp + "."
		}
	case strings.TrimSpace(a.Name) != "":
		keys = readDblpPersonEntries(strings.TrimSpace(a.Name))
		if len(keys) == 0 {
			note = "No DBLP person with this name: give the name exactly as DBLP has it (e.g. from a record's author field), or an ORCID."
		}
	case strings.TrimSpace(a.ORCID) != "":
		keys = readDblpORCIDEntries(strings.TrimPrefix(strings.TrimSpace(a.ORCID), "https://orcid.org/"))
	case title != "":
		keys = readDblpTitleLinks(libraryTitleHash(title))
		if len(keys) == 0 {
			note = "No DBLP record with this title (the title must match apart from case, accents and punctuation): try query, with words of the title and authors."
		}
	case strings.TrimSpace(a.Query) != "": // words alone: the store's word index (web_dblp.go)
		var more bool
		keys, more, note = dblpFind(a.Query, max(a.Offset, 0), limit)
		if more {
			answer0 = fmt.Sprintf("More than %d records match: add words (of the title, venue, year or authors) to narrow it down.", limit)
		}
		a.Query = "" // found by these words already (authors too)
	default:
		return nil, fmt.Errorf("dblp: give query (words of the title, venue, year or authors), a dblp key, a title, a library key, an author's name or an ORCID")
	}
	words := agentDblpWords(a.Query)
	if (a.Name != "" || a.ORCID != "") && len(words) == 0 && title != "" {
		words = agentDblpWords(title)
	}
	records := []*TAgentDblpRecord{}
	total, scanned := 0, 0
	answer := map[string]any{
		"how": "To link a record to a library entry: bib_propose, field dblp, value its DBLP key (the entry is then merged with the record). " +
			"To add one the library lacks: bib_add_entry with dblp. A record with library_key is in the library already: that entry is it."}
	for _, k := range keys {
		if strings.HasPrefix(k, "homepages/") {
			continue
		}
		if scanned++; scanned > agentDblpScanMax {
			answer["note"] = fmt.Sprintf("Only the first %d of %d records were looked at: narrow it down (a title, words of the title in query).", agentDblpScanMax, len(keys))
			break
		}
		if len(words) > 0 {
			je := readDblpJSONEntry(k)
			if je == nil {
				continue
			}
			have := " " + strings.Join(agentDblpWords(je.Fields["title"]+" "+je.Fields["booktitle"]+" "+je.Fields["year"]), " ") + " "
			all := true
			for _, w := range words {
				if !strings.Contains(have, w) {
					all = false
					break
				}
			}
			if !all {
				continue
			}
		}
		if len(records) < limit {
			r := agentDblpRecordOnly(k)
			if r == nil {
				continue
			}
			records = append(records, r)
		}
		total++
	}
	shown := make([]string, len(records))
	for i, r := range records {
		shown[i] = r.DBLP
	}
	held := agentDblpLibraryKeys(ro, shown)
	for _, r := range records {
		r.InLibrary = held[r.DBLP]
	}
	answer["records"], answer["total"] = records, total
	if note != "" && total == 0 {
		answer["note"] = note
	} else if answer0 != "" {
		answer["note"] = answer0
	}
	if a.Key != "" {
		answer["entry_dblp"] = entryDblp
	}
	return answer, nil
}

// agentDblpRowProblems are the problems of a proposed dblp value for entry key.
func agentDblpRowProblems(ro *sql.DB, key, value string) []string {
	if value == "" {
		return nil
	}
	if readDblpJSONEntry(value) == nil {
		return []string{"no DBLP record " + value + " in the local DBLP store (look it up with bib_dblp)"}
	}
	if other := agentDblpLibraryKey(ro, value); other != "" && other != key {
		return []string{fmt.Sprintf("%s is already the DBLP key of %s: if that is the same publication, report the duplicate (bib_report_suspect)", value, other)}
	}
	return nil
}

// doLinkDblp is -link_dblp <key> <dblp key>: the entry gets the DBLP key, merged with the
// DBLP record (as for a DBLP candidate chosen in the checks).
func doLinkDblp(args []string) {
	if !openLibraryToUpdate() {
		return
	}
	key, dblpKey := Library.MapEntryKey(resolveUserKey(args[0])), normalizeDblpKey(args[1])
	if !Library.EntryExists(key) {
		messagef("link_dblp: no entry %s\n", args[0])
		endRun(1)
	}
	if dblpEntryFromStore(dblpKey) == nil {
		messagef("link_dblp: no DBLP record %s\n", dblpKey)
		endRun(1)
	}
	Library.ReadKeyNonDoublesFile()
	Library.AssociateDblpKey(key, dblpKey)
	Library.CheckAndEnforcePreferredAlias(Library.buildEntry(Library.MapEntryKey(key)))
	bibEntriesModified = true
	resultf("Linked %s to DBLP:%s\n", Library.MapEntryKey(key), dblpKey)
}
