/*
 *
 * Module:    bibdb_manager
 * Component:
 * - service
 *   - agent_api
 *
 * The agent interface (step 19.1, Erik, 2026-12-01): structured reads of the library for
 * an AI agent (Claude, ChatGPT), through the running service, never through the database
 * file. A request is one "agent" frame on the service's socket (only the user can reach
 * it) with a JSON call; the answer is one JSON object. The MCP server (agent_mcp.go,
 * -mcp) offers these calls as tools.
 *
 * Ground rules (PROJECT.md, step 19): an agent does not write; it proposes (19.3); global
 * keys (EP-…) as identifiers, aliases as labels; the shape is versioned (agentAPIVersion),
 * so a renamed table never breaks an agent. Reads go through read-only connections, as
 * the web UI's do.
 *
 * Calls: where, jobs, entry, search, resolve, paper, author, pdf_text; propose and
 * proposal (agent_proposals.go: changes as proposals the person decides on);
 * report_suspect and suspects (agent_suspects.go: homework for the person).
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
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"
)

// agentAPIVersion is the version of the answers' shape: raised when a field changes
// meaning or goes; adding a field does not raise it.
const agentAPIVersion = 1

// TAgentRequest is one call: its name and arguments.
type TAgentRequest struct {
	Call   string          `json:"call"`
	Args   json.RawMessage `json:"args,omitempty"`
	Client string          `json:"client,omitempty"` // the agent: the MCP client's name (agent_activity.go)
	Yes    bool            `json:"yes,omitempty"`    // -yes: proposals are applied at once, without review
	Via    string          `json:"via,omitempty"`    // how it comes in (agent_access.go)
}

// TAgentArgs are the arguments the calls take (each uses some).
type TAgentArgs struct {
	Key       string `json:"key,omitempty"`
	Folder    string `json:"folder,omitempty"`
	Query     string `json:"query,omitempty"`
	Abstracts bool   `json:"abstracts,omitempty"` // search: also in the abstracts
	Group     string `json:"group,omitempty"`
	// search: the entries with this value in the field (a plugin field, keywords: entry_values),
	// instead of a query; a plugin finds its to-do lists so (ARCHITECTURE §14.11).
	Field    string `json:"field,omitempty"`
	Value    string `json:"value,omitempty"`
	Offset   int    `json:"offset,omitempty"`
	Limit    int    `json:"limit,omitempty"`
	Name     string `json:"name,omitempty"`
	From     int    `json:"from,omitempty"`      // pdf_text: first page (1-based)
	To       int    `json:"to,omitempty"`        // pdf_text: last page
	OCR      bool   `json:"ocr,omitempty"`       // pdf_text: OCR the pages without readable text
	File     string `json:"file,omitempty"`      // propose_pdf: the PDF, on this machine
	FileName string `json:"file_name,omitempty"` // propose_pdf: what the PDF was called, when File is a copy (from Lukani)

	ID        string            `json:"id,omitempty"` // proposal: which one
	Reason    string            `json:"reason,omitempty"`
	Headline  string            `json:"headline,omitempty"`  // a proposing call: a few words naming the proposal
	Alias     string            `json:"alias,omitempty"`     // propose_alias: the alias to move
	Preferred bool              `json:"preferred,omitempty"` // propose_alias: also the preferred alias
	Evidence  string            `json:"evidence,omitempty"`
	Changes   []TProposalChange `json:"changes,omitempty"`

	Keys       []string `json:"keys,omitempty"` // report_suspect: the entries
	Kind       string   `json:"kind,omitempty"`
	Suggestion string   `json:"suggestion,omitempty"`
	State      string   `json:"state,omitempty"` // suspects: only those in this state
	DOI        string   `json:"doi,omitempty"`   // abstract_sources

	Type   string            `json:"type,omitempty"`   // add_entry: the entry type
	Fields map[string]string `json:"fields,omitempty"` // add_entry: its fields

	DBLP    string `json:"dblp,omitempty"`    // dblp, add_entry: a DBLP key
	Title   string `json:"title,omitempty"`   // dblp: a title
	ORCID   string `json:"orcid,omitempty"`   // dblp: an author's ORCID
	Seconds int    `json:"seconds,omitempty"` // wait: at most this long

	Summary  string `json:"summary,omitempty"`  // report_app_problem
	Tool     string `json:"tool,omitempty"`     // report_app_problem: the tool used
	Sent     string `json:"sent,omitempty"`     // report_app_problem: what was sent
	Answer   string `json:"answer,omitempty"`   // report_app_problem: what came back
	Expected string `json:"expected,omitempty"` // report_app_problem: what was expected
	Note     string `json:"note,omitempty"`     // app_problem: fixed in, or why declined

	Remove []string `json:"remove,omitempty"` // select_keys: keys to take out of the .keys file

	Sync bool `json:"sync,omitempty"` // select_keys: then sync the bib file

	Table string              `json:"table,omitempty"` // table, propose_table_rows
	Rows  []map[string]string `json:"rows,omitempty"`  // propose_table_rows: column → value

	Keywords   string `json:"keywords,omitempty"`   // propose_keywords: "a, b, c"
	Recipients string `json:"recipients,omitempty"` // propose_email, as the next ones: addresses, with commas
	Subject    string `json:"subject,omitempty"`
	Text       string `json:"text,omitempty"`
	Identity   string `json:"identity,omitempty"` // the label of who it is from
	BibInText  bool   `json:"bibtex_in_text,omitempty"`
	BibFile    bool   `json:"bibtex_attached,omitempty"`
	AttachPDFs bool   `json:"pdfs_attached,omitempty"`

	Contributors []string `json:"contributors,omitempty"` // propose_contributor: ids or name forms, the one to keep first

	// On Lukani, a tool's field is a text, a number, a truth or a list of one of these: the
	// changes of propose and the fields of add_entry come as lists side by side there.
	ChangeKeys   []string `json:"change_keys,omitempty"`
	ChangeFields []string `json:"change_fields,omitempty"`
	ChangeValues []string `json:"change_values,omitempty"`
	FieldNames   []string `json:"field_names,omitempty"`
	FieldValues  []string `json:"field_values,omitempty"`

	client string // the agent making the call (set by the service, not by the agent)
	yes    bool   // the agent runs with -yes: its proposals are applied at once
}

// agentCalls are the calls by name.
var agentCalls = map[string]func(s *TService, ro *sql.DB, a TAgentArgs) (any, error){
	"where":               agentWhere,
	"jobs":                agentJobs,
	"entry":               agentEntry,
	"search":              agentSearch,
	"resolve":             agentResolve,
	"paper":               agentPaper,
	"author":              agentAuthor,
	"pdf_text":            agentPDFText,
	"pdf":                 agentPDF,
	"propose":             agentPropose,
	"propose_pdf":         agentProposePDF,
	"propose_email":       agentProposeEmail,
	"propose_contributor": agentProposeContributor,
	"propose_relation":    agentProposeRelation,
	"propose_alias":       agentProposeAlias,
	"propose_keywords":    agentProposeKeywords,
	"proposal":            agentProposal,
	"report_suspect":      agentReportSuspect,
	"suspects":            agentSuspects,
	"other_abstracts":     agentOtherAbstracts,
	"abstract_sources":    agentAbstractSources,
	"add_entry":           agentAddEntry,
	"check":               agentCheck,
	"harvest":             agentHarvest,
	"sync_bib":            agentSyncBib,
	"harvest_entries":     agentHarvestEntries,
	"source_entries":      agentSourceEntries,
	"offer_pdf":           agentOfferPDF,
	"dblp":                agentDblp,
	"wait":                agentWait,
	"propose_merge":       agentProposeMerge,
	"table":               agentTableRows,
	"propose_table_rows":  agentProposeTableRows,
	"report_app_problem":  agentReportAppProblem,
	"app_problems":        agentAppProblems,
	"app_problem":         agentAppProblem,
	"select_keys":         agentSelectKeys,
	"field_overrides":     agentFieldOverrides,
	"sync":                agentSyncTool,
}

// answerAgent runs one call (the D of an "agent" frame) and returns its JSON answer:
// {"api": 1, "result": …} or {"api": 1, "error": "…"}.
func (s *TService) answerAgent(request string) string {
	answer := map[string]any{"api": agentAPIVersion}
	result, err := s.runAgentCall(request)
	if err != nil {
		answer["error"] = err.Error()
	} else {
		answer["result"] = result
	}
	data, _ := json.Marshal(answer)
	return string(data)
}

func (s *TService) runAgentCall(request string) (any, error) {
	var req TAgentRequest
	if err := json.Unmarshal([]byte(request), &req); err != nil {
		return nil, fmt.Errorf("not a call: %s", err)
	}
	var args TAgentArgs
	if len(req.Args) > 0 {
		if err := json.Unmarshal(req.Args, &args); err != nil {
			return nil, fmt.Errorf("%s: arguments: %s", req.Call, err)
		}
	}
	args.client, args.yes = req.Client, req.Yes && req.Via != viaLukani
	if err := args.joinSideBySide(); err != nil {
		return nil, fmt.Errorf("%s: %w", req.Call, err)
	}
	if args.client == "" {
		args.client = agentClientUnnamed
	}
	started := time.Now()
	var result any
	err := agentCallAllowed(req.Via, req.Call)
	if err == nil && req.Via == viaLukani && req.Call == "select_keys" {
		err = agentPaperFolder(req.Call, args.Folder)
	}
	if err == nil {
		result, err = s.runAgentCallWith(req.Call, args)
	}
	if err == nil {
		caller := ""
		if req.Via == viaLukani {
			caller = req.Client
		}
		proposalAfterCall(result, args.Headline, caller)
	}
	rec := TAgentCall{Time: started, Client: req.Client, Call: req.Call, What: agentWhat(args), Ms: time.Since(started).Milliseconds()}
	if rec.Client == "" {
		rec.Client = agentClientUnnamed
	}
	if err != nil {
		rec.Outcome, rec.Failed = err.Error(), true
	} else {
		rec.Outcome = agentOutcome(result)
	}
	recordAgentCall(rec)
	return result, err
}

func (s *TService) runAgentCallWith(name string, args TAgentArgs) (any, error) {
	call, ok := agentCalls[name]
	if !ok {
		return nil, fmt.Errorf("no call %q", name)
	}
	ro, err := openReadOnly()
	if err != nil {
		return nil, fmt.Errorf("cannot read the library: %s", err)
	}
	defer ro.Close()
	return call(s, ro, args)
}

// --- where, jobs ---

func agentWhere(s *TService, ro *sql.DB, _ TAgentArgs) (any, error) {
	var entries int
	ro.QueryRow(`SELECT COUNT(*) FROM bib_entry_keys`).Scan(&entries) //nolint:errcheck
	out := map[string]any{
		"version":      AppVersion,
		"library":      bibTeXBaseName,
		"bib_file":     bibTeXFolder + bibTeXBaseName + ".bib",
		"files_folder": agentFilesFolder(),
		"database":     dbPath(),
		"entries":      entries,
	}
	if s != nil && s.web != nil {
		out["web_ui"] = s.web.URL()
	}
	out["jobs"] = agentJobList(true)
	return out, nil
}

func agentJobs(_ *TService, _ *sql.DB, _ TAgentArgs) (any, error) { return agentJobList(false), nil }

// agentJobList lists the jobs, the latest first, with an open question (text and options)
// when one waits: what the person is to answer in the web UI's Dialogue tab.
func agentJobList(runningOnly bool) []map[string]any {
	jobsMu.Lock()
	list := append([]*TJob{}, jobs...)
	jobsMu.Unlock()
	out := queuedSaveSnapshots() // edits waiting for the running task (state "waiting")
	for i := len(list) - 1; i >= 0; i-- {
		snap := list[i].snapshot(false)
		if _, ended := snap["ended"]; runningOnly && ended {
			continue
		}
		out = append(out, snap)
	}
	return out
}

// --- keys ---

// agentResolveKey is the global key that k (a global key, an alias, an old key) names;
// "" when none.
func agentResolveKey(ro *sql.DB, k string) string {
	k = strings.TrimSpace(k)
	for range 5 { // an old key may name another old key
		var one int
		if ro.QueryRow(`SELECT 1 FROM bib_entry_keys WHERE entry_key = ?`, k).Scan(&one) == nil {
			return k
		}
		var next string
		if ro.QueryRow(`SELECT key FROM key_aliases WHERE alias = ?`, k).Scan(&next) != nil &&
			ro.QueryRow(`SELECT key FROM old_keys WHERE alias = ?`, k).Scan(&next) != nil {
			return ""
		}
		k = next
	}
	return ""
}

func agentFilesFolder() string { return bibTeXFolder + bibTeXBaseName + ".files/" }

// --- entry ---

// TAgentEntry is an entry as an agent reads it.
type TAgentEntry struct {
	Key       string            `json:"key"`
	Asked     string            `json:"asked,omitempty"` // how the key asked for leads here, when it is another (agentAskedNote)
	Alias     string            `json:"alias,omitempty"` // the preferred alias (a label)
	Type      string            `json:"type"`
	Fields    map[string]string `json:"fields"` // as stored; authors and editors as "A and B"
	Sources   map[string]string `json:"sources,omitempty"`
	Edited    []string          `json:"edited,omitempty"` // fields last set by hand
	Abstract  *TAgentAbstract   `json:"abstract,omitempty"`
	Groups    []string          `json:"groups"`
	PDF       *TAgentPDF        `json:"pdf,omitempty"`
	Parent    *TAgentEntry      `json:"parent,omitempty"`   // the crossref parent
	Children  []TAgentRef       `json:"children,omitempty"` // entries that crossref this one
	ChildrenN int               `json:"children_count,omitempty"`
	Link      string            `json:"link,omitempty"` // opens the entry in the web UI
}

type TAgentAbstract struct {
	Text   string                `json:"text"`
	Source string                `json:"source,omitempty"`
	Others []TAgentOtherAbstract `json:"others,omitempty"` // kept from imports, not decided on: candidates
}

// TAgentOtherAbstract is another abstract kept for an entry.
type TAgentOtherAbstract struct {
	Text   string `json:"text"`
	Source string `json:"source,omitempty"`
}

type TAgentPDF struct {
	Path string `json:"path"`
	Size int64  `json:"size"`
}

// TAgentRef names an entry in a list.
type TAgentRef struct {
	Key   string `json:"key"`
	Alias string `json:"alias,omitempty"`
	Type  string `json:"type,omitempty"`
	Year  string `json:"year,omitempty"`
	Title string `json:"title,omitempty"`
	DOI   string `json:"doi,omitempty"` // v30.461: a plugin matches by it without reading the entry
}

const agentChildrenShown = 100

func agentEntry(s *TService, ro *sql.DB, a TAgentArgs) (any, error) {
	key := agentResolveKey(ro, a.Key)
	if key == "" {
		return nil, fmt.Errorf("no entry %q", a.Key)
	}
	e, ok := agentReadEntry(s, ro, key, true)
	if !ok {
		return nil, fmt.Errorf("no entry %q", a.Key)
	}
	e.Asked = agentAskedNote(ro, strings.TrimSpace(a.Key), e)
	return e, nil
}

// agentAskedNote tells how the key asked for leads to e, when it is neither e's key nor its
// preferred alias: an old key (of an entry merged into it), or another alias, with the
// entries merged into it. So that a session sees that duplicates were resolved
// (claude-code-ise, 2026-12-20), instead of finding the same entry under two keys.
func agentAskedNote(ro *sql.DB, asked string, e *TAgentEntry) string {
	if asked == "" || asked == e.Key || asked == e.Alias {
		return ""
	}
	var merged []string
	if rows, err := ro.Query(`SELECT alias FROM old_keys WHERE key = ? ORDER BY alias`, e.Key); err == nil {
		for rows.Next() {
			var k string
			if rows.Scan(&k) == nil {
				merged = append(merged, k)
			}
		}
		rows.Close()
	}
	var note string
	if slices.Contains(merged, asked) {
		note = fmt.Sprintf("%s is an old key: that entry was merged into %s", asked, e.Key)
	} else {
		note = fmt.Sprintf("%s is an alias of %s", asked, e.Key)
		if len(merged) > 0 {
			note += fmt.Sprintf(", into which %s merged (%s); the alias may be the key of one of them", map[bool]string{true: "an entry was", false: "entries were"}[len(merged) == 1], strings.Join(merged, ", "))
		}
	}
	if e.Alias != "" {
		note += "; cite it as " + e.Alias
	}
	return note + "."
}

// agentReadEntry reads key, with its parent and children when full.
func agentReadEntry(s *TService, ro *sql.DB, key string, full bool) (*TAgentEntry, bool) {
	st, ok := readEditState(ro, key)
	if !ok || st.Type == "" {
		return nil, false
	}
	e := &TAgentEntry{Key: key, Type: st.Type, Fields: st.Fields, Groups: st.Groups}
	delete(e.Fields, AbstractField) // given apart, with its source
	e.Alias = e.Fields[PreferredAliasField]
	abs := &TAgentAbstract{}
	ro.QueryRow(`SELECT abstract, source FROM entry_abstracts WHERE entry_key = ?`, key).Scan(&abs.Text, &abs.Source) //nolint:errcheck
	if rows, err := ro.Query(`SELECT abstract, source FROM entry_abstract_candidates WHERE entry_key = ? ORDER BY added DESC`, key); err == nil {
		for rows.Next() {
			var o TAgentOtherAbstract
			if rows.Scan(&o.Text, &o.Source) == nil {
				abs.Others = append(abs.Others, o)
			}
		}
		rows.Close()
	}
	if abs.Text != "" || len(abs.Others) > 0 {
		e.Abstract = abs
	}
	if rows, err := ro.Query(`SELECT field, source, edited FROM entry_lineage WHERE entry_key = ?`, key); err == nil {
		for rows.Next() {
			var f, src string
			var edited int
			if rows.Scan(&f, &src, &edited) != nil {
				continue
			}
			if src != "" {
				if e.Sources == nil {
					e.Sources = map[string]string{}
				}
				e.Sources[f] = src
			}
			if edited != 0 {
				e.Edited = append(e.Edited, f)
			}
		}
		rows.Close()
		sort.Strings(e.Edited)
	}
	if info, err := os.Stat(agentFilesFolder() + key + ".pdf"); err == nil {
		e.PDF = &TAgentPDF{Path: agentFilesFolder() + key + ".pdf", Size: info.Size()}
	}
	if s != nil && s.web != nil {
		e.Link = s.web.URL() + "#entry:" + key
	}
	if !full {
		return e, true
	}
	if parent := e.Fields["crossref"]; parent != "" {
		if p, ok := agentReadEntry(s, ro, parent, false); ok {
			e.Parent = p
		}
	}
	if rows, err := ro.Query(`SELECT entry_key FROM bib_entries WHERE field = 'crossref' AND value = ? ORDER BY entry_key`, key); err == nil {
		var kids []string
		for rows.Next() {
			var k string
			if rows.Scan(&k) == nil {
				kids = append(kids, k)
			}
		}
		rows.Close()
		e.ChildrenN = len(kids)
		for i, k := range kids {
			if i == agentChildrenShown {
				break
			}
			e.Children = append(e.Children, agentRef(ro, k))
		}
	}
	return e, true
}

// agentRef is key with its alias, type, year (the parent's when it has none) and title.
func agentRef(ro *sql.DB, key string) TAgentRef {
	r := TAgentRef{Key: key}
	var parent string
	if rows, err := ro.Query(`SELECT field, value FROM bib_entries WHERE entry_key = ? AND field IN ('entrytype', 'year', 'title', 'doi', 'crossref', ?)`, key, PreferredAliasField); err == nil {
		for rows.Next() {
			var f, v string
			if rows.Scan(&f, &v) != nil {
				continue
			}
			switch f {
			case "entrytype":
				r.Type = v
			case "year":
				r.Year = v
			case "title":
				r.Title = v
			case "doi":
				r.DOI = v
			case "crossref":
				parent = v
			case PreferredAliasField:
				r.Alias = v
			}
		}
		rows.Close()
	}
	if r.Year == "" && parent != "" {
		ro.QueryRow(`SELECT value FROM bib_entries WHERE entry_key = ? AND field = 'year'`, parent).Scan(&r.Year) //nolint:errcheck
	}
	return r
}

// --- search ---

const (
	agentSearchLimit    = 50
	agentSearchLimitMax = 1000
)

func agentSearch(_ *TService, ro *sql.DB, a TAgentArgs) (any, error) {
	limit := a.Limit
	if limit <= 0 {
		limit = agentSearchLimit
	}
	limit = min(limit, agentSearchLimitMax)
	if a.Field != "" {
		if !valueTableFields[a.Field] {
			return nil, fmt.Errorf("search: %s is not a field of several values or a plugin's", a.Field)
		}
		keys := entriesWithValue(ro, a.Field, a.Value) // web_plugins.go
		offset := min(max(a.Offset, 0), len(keys))
		hits := make([]TAgentRef, 0, limit)
		for _, k := range keys[offset:min(offset+limit, len(keys))] {
			hits = append(hits, agentRef(ro, k))
		}
		return map[string]any{"total": len(keys), "offset": offset, "entries": hits}, nil
	}
	var groups []string
	if a.Group != "" {
		groups = []string{a.Group}
	}
	page, err := webIndexPage(a.Query, a.Abstracts, groups, nil, "", false, "", false, nil, max(a.Offset, 0), limit, false)
	if err != nil {
		return nil, err
	}
	hits := make([]TAgentRef, 0, len(page.Rows))
	for _, row := range page.Rows {
		hits = append(hits, agentRef(ro, row.Key))
	}
	return map[string]any{"total": page.Total, "offset": page.Offset, "entries": hits}, nil
}

// --- resolve, paper ---

// agentKeysFiles are the .keys files in folder (a paper's: references.keys, …).
func agentKeysFiles(folder string) []string {
	files, _ := filepath.Glob(filepath.Join(folder, "*"+KeysFileExtension))
	sort.Strings(files)
	return files
}

// agentReadKeys reads a .keys file without changing it: local key → global key, in the
// file's order. (readKeysFile may rewrite or bootstrap the file: not for a read.)
func agentReadKeys(path string) (locals []string, global map[string]string) {
	global = map[string]string{}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, global
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "%") || strings.HasPrefix(line, "#") {
			continue
		}
		local, canonical := "", line
		if strings.Contains(line, csvDelimiter) {
			local, canonical, _, _ = splitKeysLine(line)
		}
		if canonical == "" {
			continue
		}
		if local == "" {
			local = canonical
		}
		if _, seen := global[local]; !seen {
			locals = append(locals, local)
		}
		global[local] = canonical
	}
	return locals, global
}

func agentResolve(s *TService, ro *sql.DB, a TAgentArgs) (any, error) {
	if a.Key == "" {
		return nil, fmt.Errorf("resolve: no key")
	}
	via := ""
	key := ""
	if a.Folder != "" {
		for _, f := range agentKeysFiles(a.Folder) {
			if _, global := agentReadKeys(f); global[a.Key] != "" {
				key, via = agentResolveKey(ro, global[a.Key]), filepath.Base(f)
				break
			}
		}
	}
	if key == "" {
		key, via = agentResolveKey(ro, a.Key), "library"
	}
	if key == "" {
		return nil, fmt.Errorf("no entry for %q", a.Key)
	}
	e, _ := agentReadEntry(s, ro, key, true)
	return map[string]any{"local_key": a.Key, "key": key, "via": via, "entry": e}, nil
}

// TAgentCitation is a cited key of a paper, with what is missing for its reference.
type TAgentCitation struct {
	Local    string   `json:"local_key"`
	Key      string   `json:"key,omitempty"` // "" when the library has no such entry
	Alias    string   `json:"alias,omitempty"`
	Type     string   `json:"type,omitempty"`
	Year     string   `json:"year,omitempty"`
	Title    string   `json:"title,omitempty"`
	Parent   string   `json:"parent,omitempty"`
	HasPDF   bool     `json:"has_pdf,omitempty"`
	Problems []string `json:"problems,omitempty"`
}

// agentPaperNeeds are the fields a reference cannot do without, per type (on the entry
// or its crossref parent); a first audit, refined in 19.5.
var agentPaperNeeds = map[string][]string{
	"article":       {"title", "journal", "year"},
	"inproceedings": {"title", "booktitle", "year", "publisher"},
	"incollection":  {"title", "booktitle", "year", "publisher"},
	"inbook":        {"title", "year", "publisher"},
	"book":          {"title", "year", "publisher"},
	"proceedings":   {"title", "year", "publisher"},
	"techreport":    {"title", "institution", "year"},
	"phdthesis":     {"title", "school", "year"},
	"mastersthesis": {"title", "school", "year"},
}

func agentPaper(s *TService, ro *sql.DB, a TAgentArgs) (any, error) {
	if a.Folder == "" {
		return nil, fmt.Errorf("paper: no folder")
	}
	files := agentKeysFiles(a.Folder)
	if len(files) == 0 {
		return nil, fmt.Errorf("paper: no .keys file in %s", a.Folder)
	}
	var cites []TAgentCitation
	var entries []*TAgentEntry // per citation (nil: none)
	for _, f := range files {
		locals, global := agentReadKeys(f)
		for _, local := range locals {
			c := TAgentCitation{Local: local}
			c.Key = agentResolveKey(ro, global[local])
			if c.Key == "" {
				c.Problems = append(c.Problems, "not in the library: "+global[local])
				cites, entries = append(cites, c), append(entries, nil)
				continue
			}
			e, ok := agentReadEntry(s, ro, c.Key, true)
			if !ok {
				c.Problems = append(c.Problems, "cannot read the entry")
				cites, entries = append(cites, c), append(entries, nil)
				continue
			}
			c.Alias, c.Type, c.Title, c.HasPDF = e.Alias, e.Type, e.Fields["title"], e.PDF != nil
			value := func(f string) string {
				if v := e.Fields[f]; v != "" {
					return v
				}
				if e.Parent != nil {
					return e.Parent.Fields[f]
				}
				return ""
			}
			c.Year = value("year")
			if e.Parent != nil {
				c.Parent = e.Parent.Key
			} else if p := e.Fields["crossref"]; p != "" {
				c.Problems = append(c.Problems, "crossref parent missing: "+p)
			}
			if value("author") == "" && value("editor") == "" {
				c.Problems = append(c.Problems, "no author or editor")
			}
			for _, f := range agentPaperNeeds[e.Type] {
				if value(f) == "" {
					c.Problems = append(c.Problems, "no "+f)
				}
			}
			if (e.Type == "inproceedings" || e.Type == "proceedings") && value("address") == "" {
				c.Problems = append(c.Problems, "no address")
			}
			cites, entries = append(cites, c), append(entries, e)
		}
	}
	agentPaperAcross(cites, entries)
	with := 0
	for _, c := range cites {
		if len(c.Problems) > 0 {
			with++
		}
	}
	return map[string]any{"folder": a.Folder, "keys_files": files, "citations": cites,
		"count": len(cites), "with_problems": with}, nil
}

// --- author ---

const agentAuthorsShown = 20

func agentAuthor(_ *TService, ro *sql.DB, a TAgentArgs) (any, error) {
	name := strings.TrimSpace(a.Name)
	if name == "" {
		return nil, fmt.Errorf("author: no name or id")
	}
	var ids []string
	var one int
	if ro.QueryRow(`SELECT 1 FROM contributors WHERE id = ?`, name).Scan(&one) == nil {
		ids = []string{name}
	} else if rows, err := ro.Query(`SELECT DISTINCT id FROM contributor_names WHERE name LIKE ? LIMIT ?`, "%"+name+"%", agentAuthorsShown); err == nil {
		for rows.Next() {
			var id string
			if rows.Scan(&id) == nil {
				ids = append(ids, id)
			}
		}
		rows.Close()
	}
	out := []map[string]any{}
	for _, id := range ids {
		var stored string
		var orcid, dblp sql.NullString
		if ro.QueryRow(`SELECT name, orcid, dblp_key FROM contributors WHERE id = ?`, id).Scan(&stored, &orcid, &dblp) != nil {
			continue
		}
		var forms []string
		if rows, err := ro.Query(`SELECT name FROM contributor_names WHERE id = ? AND name != ? ORDER BY name`, id, stored); err == nil {
			for rows.Next() {
				var f string
				if rows.Scan(&f) == nil {
					forms = append(forms, f)
				}
			}
			rows.Close()
		}
		var n int
		ro.QueryRow(`SELECT COUNT(DISTINCT entry_key) FROM contributor_roles WHERE contributor_id = ?`, id).Scan(&n) //nolint:errcheck
		out = append(out, map[string]any{"id": id, "name": stored, "orcid": orcid.String, "dblp": dblp.String,
			"name_forms": forms, "entries": n})
	}
	return map[string]any{"authors": out}, nil
}

// --- pdf_text ---

const agentPDFPagesMax = 30

// agentPDFText is the text of an entry's PDF, pages from to to (pdftotext): for checking
// what a citation says, or finding an abstract.
func agentPDFText(_ *TService, ro *sql.DB, a TAgentArgs) (any, error) {
	key := agentResolveKey(ro, a.Key)
	if key == "" {
		return nil, fmt.Errorf("no entry %q", a.Key)
	}
	path := agentFilesFolder() + key + ".pdf"
	if !FileExists(path) {
		return nil, fmt.Errorf("%s has no PDF", key)
	}
	from, to := max(a.From, 1), a.To
	if to < from {
		to = from + 1
	}
	to = min(to, from+agentPDFPagesMax-1)
	return pdfTextPages(key, path, from, to, a.OCR)
}

// agentPaperAcross adds the problems seen across a paper's citations (step 19.5): a
// preprint (is there a published version?), one source cited in mixed forms (an OMG
// document as @misc and as @techreport), and two citations of one title (unless the
// person decided they are two publications) or of one entry.
func agentPaperAcross(cites []TAgentCitation, entries []*TAgentEntry) {
	value := func(e *TAgentEntry, f string) string {
		if v := e.Fields[f]; v != "" || e.Parent == nil {
			return v
		}
		return e.Parent.Fields[f]
	}
	byKey := map[string]int{}
	byTitle := map[string]int{}
	forms := map[string]map[string]bool{} // an organisation → the types its documents are cited as
	orgOf := make([]string, len(cites))
	for i, e := range entries {
		if e == nil {
			continue
		}
		c := &cites[i]
		venue := strings.ToLower(value(e, "journal") + " " + value(e, "howpublished") + " " + e.Fields["eprinttype"])
		if (strings.Contains(venue, "arxiv") || strings.Contains(venue, "corr")) && !strings.HasPrefix(strings.ToLower(e.Fields["doi"]), "10.") {
			c.Problems = append(c.Problems, "preprint (arXiv): is there a published version?")
		}
		if j, seen := byKey[c.Key]; seen {
			c.Problems = append(c.Problems, "the same entry as "+cites[j].Local)
		} else {
			byKey[c.Key] = i
			if t := titleLetters(e.Fields["title"]); t != "" {
				if j, seen := byTitle[t]; seen {
					if !suspectDecidedNoProblem([]string{c.Key, cites[j].Key}, "duplicate") {
						c.Problems = append(c.Problems, "the same title as "+cites[j].Local+" ("+cites[j].Key+"): one publication?")
					}
				} else {
					byTitle[t] = i
				}
			}
		}
		switch e.Type {
		case "misc", "techreport", "manual", "online", "standard", "unpublished":
			org := value(e, "institution")
			if org == "" {
				org = value(e, "organization")
			}
			if org == "" {
				org = value(e, "publisher")
			}
			if org = strings.TrimSpace(org); org != "" {
				orgOf[i] = org
				if forms[org] == nil {
					forms[org] = map[string]bool{}
				}
				forms[org][e.Type] = true
			}
		}
	}
	for i, org := range orgOf {
		if org == "" || len(forms[org]) < 2 {
			continue
		}
		var types []string
		for t := range forms[org] {
			types = append(types, "@"+t)
		}
		sort.Strings(types)
		cites[i].Problems = append(cites[i].Problems, fmt.Sprintf("%s's documents are cited in mixed forms (%s)", org, strings.Join(types, ", ")))
	}
}

// agentOtherAbstracts lists the entries with other abstracts not decided on (kept from
// imports, or replaced): the work for "choose the right abstract".
func agentOtherAbstracts(_ *TService, ro *sql.DB, a TAgentArgs) (any, error) {
	limit := a.Limit
	if limit <= 0 {
		limit = agentSearchLimit
	}
	limit = min(limit, agentSearchLimitMax)
	var total int
	ro.QueryRow(`SELECT COUNT(DISTINCT entry_key) FROM entry_abstract_candidates`).Scan(&total) //nolint:errcheck
	rows, err := ro.Query(`SELECT entry_key, COUNT(*) FROM entry_abstract_candidates GROUP BY entry_key ORDER BY entry_key LIMIT ? OFFSET ?`, limit, max(a.Offset, 0))
	if err != nil {
		return nil, err
	}
	type item struct {
		TAgentRef
		Others int  `json:"others"`
		Has    bool `json:"has_abstract"`
	}
	var keys []string
	var counts []int
	for rows.Next() {
		var k string
		var n int
		if rows.Scan(&k, &n) == nil {
			keys, counts = append(keys, k), append(counts, n)
		}
	}
	rows.Close()
	out := []item{}
	for i, k := range keys {
		out = append(out, item{TAgentRef: agentRef(ro, k), Others: counts[i], Has: entryAbstract(ro, k) != ""})
	}
	return map[string]any{"total": total, "offset": max(a.Offset, 0), "entries": out}, nil
}
