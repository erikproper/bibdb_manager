/*
 *
 * Module:    bibdb_manager
 * Component:
 * - service
 *   - agent_proposals
 *
 * Proposals (step 19.3, Erik, 2026-12-01): an agent never writes the library; it proposes a
 * change set (entry, field, new value; a reason and the evidence), and the person decides.
 *
 * - The agent proposes (agent call "propose", MCP tool bib_propose). The manager checks
 *   each row against the library: the entry exists (keys and aliases resolved), the field
 *   fits the entry's type, a type is a known one, the value is not the stored one; it
 *   records the current value with it. The answer: the proposal's id, its rows with what
 *   the manager found, and where the person reviews it.
 * - The person reviews it in the web UI's Dialogue tab (Proposals from agents): per row
 *   accept, reject or adjust the value; Apply, or Reject all.
 * - Apply is one task (the edit form's save path, -edit_entry per entry), its trigger
 *   "agent: <client>" in the Activity tab. The manager normalises and maps the values as
 *   for any edit; each value's source is recorded as "agent: <client> (proposal pN)". Just
 *   before it runs it checks that no entry changed since the proposal.
 * - Undo sets the old values back, when the entries still hold what the proposal stored.
 * - The agent reads the outcome (agent call "proposal", bib_proposal).
 * - An entry merged into another while its proposal waits: the rows follow it to the entry
 *   it went into, with that entry's value as the old one and a note why (unticked), so the
 *   person decides there; an entry deleted meanwhile: a note that it is gone (Erik,
 *   2026-12-08). Done when the Dialogue tab lists the proposals and before one is applied.
 *
 * Proposals are kept in <local DB folder>/<library>.proposals.json (not in the library:
 * they are not the library's data, and are written outside its write sessions).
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
	"net/http"
	"os"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	proposalsExtension = ".proposals.json"
	proposalsRetained  = 200 // closed proposals kept (open ones always)
	proposalRowsMax    = 500

	proposalOpen     = "open"
	proposalApplying = "applying"
	proposalApplied  = "applied"
	proposalRejected = "rejected"
	proposalFailed   = "failed"
	proposalUndone   = "undone"
)

// TProposalChange is a row as an agent proposes it.
type TProposalChange struct {
	Key   string `json:"key"`
	Field string `json:"field"`
	Value string `json:"value"` // "" removes the field
}

// TProposalRow is a row as the manager keeps it.
type TProposalRow struct {
	Asked    string   `json:"asked_key"` // the key as the agent gave it
	Key      string   `json:"key"`       // the global key ("" when there is no such entry)
	Title    string   `json:"title,omitempty"`
	Field    string   `json:"field"`
	Old      string   `json:"old"`
	New      string   `json:"new"`
	Problems []string `json:"problems,omitempty"` // why it cannot be applied as it is
	Decision string   `json:"decision,omitempty"` // accepted, rejected
	Value    string   `json:"value,omitempty"`    // the value accepted (the person may adjust it)
	Stored   string   `json:"stored,omitempty"`   // what the library stored (normalised)
	Outcome  string   `json:"outcome,omitempty"`
}

// proposalKeptFields are the fields a proposal emptying them is flagged for.
var proposalKeptFields = map[string]bool{"author": true, "editor": true, "title": true, "entrytype": true, "year": true}

// openProposalCount is the number of proposals waiting for the person.
func openProposalCount() int {
	proposalsMu.Lock()
	defer proposalsMu.Unlock()
	loadProposals()
	n := 0
	for _, p := range proposals {
		if p.State == proposalOpen {
			n++
		}
	}
	return n
}

// TProposal is a change set from an agent.
type TProposal struct {
	ID          string                `json:"id"`
	Client      string                `json:"client"`
	By          string                `json:"by,omitempty"` // as shown: "plugin Zotero", or the agent (clientLabel; not kept)
	Created     time.Time             `json:"created"`
	Headline    string                `json:"headline,omitempty"` // a few words naming it, from the agent
	Reason      string                `json:"reason"`
	Evidence    string                `json:"evidence,omitempty"`
	State       string                `json:"state"`
	Decided     time.Time             `json:"decided,omitzero"`
	Message     string                `json:"message,omitempty"`
	New         *TProposalNew         `json:"new_entry,omitempty"`   // a new entry (agent_add_entry.go)
	Merge       *TProposalMerge       `json:"merge,omitempty"`       // a merge (agent_merge.go)
	Table       *TProposalTable       `json:"table,omitempty"`       // rows of a table (agent_table_rows.go)
	PDF         *TProposalPDF         `json:"pdf,omitempty"`         // a PDF that an agent contributes (agent_propose_pdf.go)
	Email       *TProposalEmail       `json:"email,omitempty"`       // an e-mail, without rows (agent_propose_email.go)
	Contributor *TProposalContributor `json:"contributor,omitempty"` // contributors that are one person, a name (agent_propose_people.go)
	Relation    *TProposalRelation    `json:"relation,omitempty"`    // two entries that are versions of one work (agent_propose_people.go)
	Alias       *TProposalAlias       `json:"alias,omitempty"`       // an alias to move to another entry (agent_propose_alias.go)
	Rows        []TProposalRow        `json:"rows"`

	ReplyTo string `json:"reply_to,omitempty"` // a session on Lukani, that hears the outcome (proposal_outcome_lukani.go)
	Replied bool   `json:"replied,omitempty"`
}

var (
	proposalsMu     sync.Mutex
	proposals       []*TProposal // oldest first
	proposalsLoaded bool
	proposalCount   int
)

func proposalsPath() string { return localDBFolder + bibTeXBaseName + proposalsExtension }

// loadProposals reads the kept proposals, once (proposalsMu held).
func loadProposals() {
	if proposalsLoaded {
		return
	}
	proposalsLoaded = true
	data, err := os.ReadFile(proposalsPath())
	if err != nil {
		return
	}
	if json.Unmarshal(data, &proposals) != nil {
		fmt.Fprintf(os.Stderr, "%s: not readable; proposals start afresh\n", proposalsPath())
		proposals = nil
		return
	}
	found := false
	defer func() {
		dropStrayPDFs()
		if found {
			saveProposals()
		}
	}()
	for _, p := range proposals {
		var n int
		if fmt.Sscanf(p.ID, "p%d", &n); n > proposalCount {
			proposalCount = n
		}
		if p.State == proposalApplying || p.State == proposalOpen && p.Message == proposalInterrupted { // the service stopped while it applied
			if proposalFoundApplied(p) {
				p.State, p.Decided, p.Message = proposalApplied, time.Now(), "Applied (the library has it; the service stopped while it was applied)."
				found = true
			} else {
				p.State, p.Message = proposalOpen, proposalInterrupted
				if p.Email != nil {
					p.Message = emailInterrupted
				}
			}
		}
	}
}

const proposalInterrupted = "The service stopped while this was applied; check the entries before applying again."

// proposalFoundApplied tells whether the library holds what p proposes (all its rows
// without problems; a new entry: an entry with its DBLP key or its source key), and if
// so records that in its rows: a proposal the service stopped applying may have been
// applied before it stopped (Erik, 2026-12-01: 17 such were left open).
func proposalFoundApplied(p *TProposal) bool {
	ro, err := openReadOnly()
	if err != nil {
		return false
	}
	defer ro.Close()
	if p.Table != nil {
		return tableProposalFoundApplied(p)
	}
	if p.Contributor != nil || p.Relation != nil || p.Alias != nil {
		return peopleProposalFoundApplied(ro, p)
	}
	if p.Email != nil {
		return false
	}
	if p.Merge != nil {
		into := agentResolveKey(ro, p.Merge.Other)
		if into == "" || into != agentResolveKey(ro, p.Merge.Keep) {
			return false
		}
		p.Rows[0].Decision, p.Rows[0].Value, p.Rows[0].Stored, p.Rows[0].Outcome = "accepted", p.Merge.Keep, into, "applied"
		return true
	}
	if p.New != nil {
		key := ""
		if p.New.DBLP != "" {
			key = agentDblpLibraryKey(ro, p.New.DBLP)
		}
		if key == "" && p.New.Alias != "" {
			key = agentResolveKey(ro, p.New.Alias)
		}
		if key == "" {
			return false
		}
		p.New.Key = key
		for i := range p.Rows {
			p.Rows[i].Key, p.Rows[i].Decision, p.Rows[i].Outcome = key, "accepted", "applied"
		}
		return true
	}
	var rows []TProposalRow
	for _, row := range p.Rows {
		if row.Key != "" && len(row.Problems) == 0 {
			rows = append(rows, row)
		}
	}
	if len(rows) == 0 {
		return false
	}
	stored := readDone(rows)
	for i, row := range rows {
		if stored[i] != row.New {
			return false
		}
	}
	for i := range p.Rows {
		row := &p.Rows[i]
		if row.Key != "" && len(row.Problems) == 0 {
			row.Value, row.Stored, row.Decision, row.Outcome = row.New, row.New, "accepted", "applied"
		} else {
			row.Decision = "rejected"
		}
	}
	return true
}

// saveProposals writes them, dropping the oldest closed ones (proposalsMu held).
func saveProposals() {
	dropProposedPDFs()
	proposalOutcomes()
	closed := 0
	for _, p := range proposals {
		if p.State != proposalOpen {
			closed++
		}
	}
	if closed > proposalsRetained {
		kept := proposals[:0]
		for _, p := range proposals {
			if p.State != proposalOpen && closed > proposalsRetained {
				closed--
				continue
			}
			kept = append(kept, p)
		}
		proposals = kept
	}
	data, _ := json.MarshalIndent(proposals, "", "  ")
	tmp := proposalsPath() + ".tmp"
	if os.WriteFile(tmp, data, 0o600) == nil {
		os.Rename(tmp, proposalsPath()) //nolint:errcheck
	}
}

func findProposal(id string) *TProposal {
	for _, p := range proposals {
		if p.ID == id {
			return p
		}
	}
	return nil
}

// copyProposal is p as it is now, for an answer outside the lock.
func copyProposal(p *TProposal) TProposal {
	c := *p
	c.Rows = append([]TProposalRow{}, p.Rows...)
	c.By = clientLabel(p.Client)
	return c
}

// --- proposing (agent calls) ---

var reFieldName = regexp.MustCompile(`^[a-z][a-z0-9_-]*$`)

// proposalNotFields are what a proposal cannot change: the key, and what the manager
// keeps itself.
var proposalNotFields = map[string]bool{"key": true, "entry_key": true, LocalURLField: true}

func agentPropose(s *TService, ro *sql.DB, a TAgentArgs) (any, error) {
	if strings.TrimSpace(a.Reason) == "" {
		return nil, fmt.Errorf("propose: give a reason (why these changes)")
	}
	if len(a.Changes) == 0 {
		return nil, fmt.Errorf("propose: no changes")
	}
	if len(a.Changes) > proposalRowsMax {
		return nil, fmt.Errorf("propose: at most %d changes in one proposal", proposalRowsMax)
	}
	p := &TProposal{Client: a.client, Created: time.Now(), Reason: strings.TrimSpace(a.Reason),
		Evidence: strings.TrimSpace(a.Evidence), State: proposalOpen}
	states := map[string]*TEditState{}
	newType := map[string]string{}
	for _, c := range a.Changes { // a type change first: it decides which fields fit
		if strings.ToLower(strings.TrimSpace(c.Field)) == "entrytype" {
			if k := agentResolveKey(ro, c.Key); k != "" {
				newType[k] = strings.ToLower(strings.TrimSpace(c.Value))
			}
		}
	}
	// An entry the library lacks cannot be changed (Erik, 2026-12-04: a new entry sent as
	// changes to an unknown key gave a proposal no row of which could be ticked): refused,
	// pointing at bib_add_entry, so the agent sends it the right way.
	var unknown []string
	for _, c := range a.Changes {
		if agentResolveKey(ro, c.Key) == "" && !slices.Contains(unknown, c.Key) {
			unknown = append(unknown, c.Key)
		}
	}
	if len(unknown) > 0 {
		return nil, fmt.Errorf("propose: no entry %s in the library: bib_propose changes existing entries. "+
			"A publication the library lacks is proposed with bib_add_entry (with dblp when bib_dblp finds it); "+
			"a key of a paper's bib file is resolved with bib_resolve first", strings.Join(unknown, ", "))
	}
	seen := map[string]bool{}
	for _, c := range a.Changes {
		row := TProposalRow{Asked: c.Key, Field: strings.ToLower(strings.TrimSpace(c.Field)), New: strings.TrimSpace(c.Value)}
		row.Key = agentResolveKey(ro, c.Key)
		switch {
		case row.Key == "":
			row.Problems = append(row.Problems, "no such entry: "+c.Key)
		case !reFieldName.MatchString(row.Field) || proposalNotFields[row.Field]:
			row.Problems = append(row.Problems, "not a field that can be proposed: "+c.Field)
		}
		if row.Key != "" {
			st := states[row.Key]
			if st == nil {
				if read, ok := readEditState(ro, row.Key); ok {
					st = &read
					states[row.Key] = st
				}
			}
			if st != nil {
				row.Old = st.Fields[row.Field]
				if row.Field == "entrytype" {
					row.Old = st.Type
				}
				row.Title = st.Fields["title"]
				typ := st.Type
				if t := newType[row.Key]; t != "" {
					typ = t
				}
				switch {
				case row.Field == "entrytype":
					if _, known := BibTeXAllowedEntryFields[row.New]; !known {
						row.Problems = append(row.Problems, "not a known entry type: "+row.New)
					}
				case row.Field == PDFFileField: // a PDF to store: applying fetches it (pdf_store.go)
					row.Old = pdfStateLabel(row.Key)
					problems, _ := pdfStoreRowProblems(row.Key, row.New)
					row.Problems = append(row.Problems, problems...)
				case row.Field == PDFPagesField: // a paper's place in its volume's PDF: applying cuts its PDF (pdf_split.go)
					row.Problems = append(row.Problems, pdfSplitRowProblems(ro, row.Key, row.New)...)
				case row.Field == ToAppearField, row.Field == PubStateField: // pubstate.go
					row.Field, row.New = PubStateField, NormalisePubState(nil, row.New)
				case row.Field == DBLPField:
					row.New = normalizeDblpKey(row.New)
					row.Problems = append(row.Problems, agentDblpRowProblems(ro, row.Key, row.New)...)
				case row.New != "" && row.Field != AbstractField && !BibTeXAllowedEntryFields[typ].Set().Contains(row.Field):
					row.Problems = append(row.Problems, fmt.Sprintf("@%s has no field %s", typ, row.Field))
				}
			}
		}
		if row.Key != "" && row.New == row.Old {
			continue // nothing to change
		}
		if row.New == "" && row.Old != "" && proposalKeptFields[row.Field] {
			// Not applied at once (-yes), unticked in the Dialogue tab (2026-12-04: an empty
			// author value, from a script's mistake, emptied an entry's authors).
			row.Problems = append(row.Problems, "this empties the "+row.Field+" field")
		}
		if id := row.Key + "\x00" + row.Field; seen[id] && row.Key != "" {
			row.Problems = append(row.Problems, "proposed twice in this proposal (the first is kept)")
		} else {
			seen[id] = true
		}
		p.Rows = append(p.Rows, row)
	}
	if len(p.Rows) == 0 {
		return map[string]any{"proposal": nil, "message": "Nothing to propose: every value is already the stored one."}, nil
	}
	out := storeProposal(p)
	answer := map[string]any{"proposal": out,
		"message": "Proposed: the person reviews it in the web UI's Dialogue tab (accept, reject or adjust per row); nothing changes until then. Ask bib_proposal for its outcome."}
	if s != nil && s.web != nil {
		answer["review"] = s.web.URL() + "#dialogue"
		if a.yes {
			answer["message"] = proposalApplyAtOnce(s, out)
		}
	}
	return answer, nil
}

// proposalApplyAtOnce applies a proposal without review (the agent runs with -yes): its
// rows without problems, as proposed. It runs through the save queue in the background;
// the proposal stays undoable in the Dialogue tab.
func proposalApplyAtOnce(s *TService, p TProposal) string {
	accept := make([]bool, len(p.Rows))
	values := make([]string, len(p.Rows))
	n := 0
	for i, row := range p.Rows {
		values[i] = row.New
		if (row.Key != "" || p.New != nil) && len(row.Problems) == 0 {
			accept[i] = true
			n++
		}
	}
	if n == 0 {
		return "Proposed (-yes, but no row can be applied as it is): the person reviews it in the web UI's Dialogue tab."
	}
	v, err := proposalSave(p.ID, accept, values)
	if err != nil && err.status == http.StatusOK { // nothing to change: closed as applied
		return "Applied at once (-yes): " + err.msg
	}
	if err != nil {
		return "Proposed (-yes, but not applied: " + err.msg + "): the person reviews it in the web UI's Dialogue tab."
	}
	go s.saveOrQueue(v) //nolint:errcheck
	msg := fmt.Sprintf("Applied at once (-yes): %d row(s), through the save queue; ask bib_proposal for the outcome. The person can undo it in the web UI's Dialogue tab.", n)
	if p.New != nil {
		msg = fmt.Sprintf("Added at once (-yes): a new entry with %d field(s), through the save queue.", n)
	}
	if n < len(p.Rows) {
		msg += fmt.Sprintf(" %d row(s) with problems are left for the person to review.", len(p.Rows)-n)
	}
	return msg
}

// storeProposal gives p its id and keeps it; it answers a copy.
func storeProposal(p *TProposal) TProposal {
	proposalsMu.Lock()
	defer proposalsMu.Unlock()
	loadProposals()
	proposalCount++
	p.ID = fmt.Sprintf("p%d", proposalCount)
	p.Created = time.Now()
	proposals = append(proposals, p)
	saveProposals()
	if proposalNotify != nil {
		proposalNotify(p.ID)
	}
	return copyProposal(p)
}

// agentProposal is one proposal (id), or the recent ones.
func agentProposal(_ *TService, _ *sql.DB, a TAgentArgs) (any, error) {
	proposalsMu.Lock()
	defer proposalsMu.Unlock()
	loadProposals()
	if a.ID != "" {
		p := findProposal(a.ID)
		if p == nil {
			return nil, fmt.Errorf("no proposal %s", a.ID)
		}
		return copyProposal(p), nil
	}
	var list []map[string]any
	for i := len(proposals) - 1; i >= 0 && len(list) < 20; i-- {
		p := proposals[i]
		list = append(list, map[string]any{"id": p.ID, "client": p.Client, "created": p.Created, "state": p.State,
			"reason": p.Reason, "rows": len(p.Rows)})
	}
	return map[string]any{"proposals": list}, nil
}

// --- the web UI ---

// followMergedRows moves the open proposals' rows of an entry merged away to the entry it
// went into (proposalsMu held); it tells whether any row changed. Not for a new entry, a
// merge or table rows, which check their keys themselves. moved: the proposals with a row
// that changed.
func followMergedRows() (moved map[string]bool) {
	moved = map[string]bool{}
	ro, err := openReadOnly()
	if err != nil {
		return moved
	}
	defer ro.Close()
	for _, p := range proposals {
		if p.State != proposalOpen || p.New != nil || p.Merge != nil || p.Table != nil || p.Contributor != nil || p.Relation != nil || p.Alias != nil {
			continue
		}
		if p.Email != nil && followMergedEmail(ro, p) {
			moved[p.ID] = true
		}
		for i := range p.Rows {
			if followMergedRow(ro, &p.Rows[i]) {
				moved[p.ID] = true
			}
		}
	}
	return moved
}

// followMergedRow is followMergedRows for one row.
func followMergedRow(ro *sql.DB, row *TProposalRow) bool {
	if row.Key == "" {
		return false
	}
	var one int
	if err := ro.QueryRow(`SELECT 1 FROM bib_entry_keys WHERE entry_key = ?`, row.Key).Scan(&one); err != sql.ErrNoRows {
		return false // still there, or not readable now (then not taken for gone)
	}
	to := agentResolveKey(ro, row.Key)
	st, ok := readEditState(ro, to)
	if to != "" && !ok {
		return false // not readable now
	}
	if to == "" {
		gone := "The entry " + row.Key + " is no longer in the library (deleted after the proposal)."
		if slices.Contains(row.Problems, gone) {
			return false
		}
		row.Problems = append(row.Problems, gone)
		return true
	}
	now := st.Fields[row.Field]
	if row.Field == "entrytype" {
		now = st.Type
	}
	if row.Field == PDFFileField {
		now = pdfStateLabel(to)
	}
	note := "Proposed for " + row.Key + ", which was merged into " + to + " meanwhile: now for " + to + ", its value there shown as the old one."
	if now == row.New {
		note += " It has this value already."
	}
	row.Key, row.Old = to, now
	row.Problems = append(row.Problems, note)
	return true
}

// handleProposals lists the open proposals and the recent closed ones (GET /api/proposals).
func (w *TWebUI) handleProposals(rw http.ResponseWriter, _ *http.Request) {
	proposalsMu.Lock()
	loadProposals()
	if len(followMergedRows()) > 0 {
		saveProposals()
	}
	open, recent := []TProposal{}, []TProposal{}
	for i := len(proposals) - 1; i >= 0; i-- {
		switch p := proposals[i]; {
		case p.State == proposalOpen || p.State == proposalApplying:
			open = append(open, copyProposal(p))
		case len(recent) < 20:
			recent = append(recent, copyProposal(p))
		}
	}
	proposalsMu.Unlock()
	writeJSON(rw, map[string]any{"open": open, "recent": recent})
}

// handleProposal decides on a proposal: POST /api/proposal/<id>/apply (the rows: accept
// and value each), /draft (an e-mail, as the person made it), /reject, /undo.
func (w *TWebUI) handleProposal(rw http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(rw, "not allowed", http.StatusMethodNotAllowed)
		return
	}
	id, action, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"+w.token+"/api/proposal/"), "/")
	switch action {
	case "apply":
		var req struct {
			Rows []struct {
				Accept bool   `json:"accept"`
				Value  string `json:"value"`
			} `json:"rows"`
		}
		if json.NewDecoder(http.MaxBytesReader(rw, r.Body, 4<<20)).Decode(&req) != nil {
			http.Error(rw, "not a valid request", http.StatusBadRequest)
			return
		}
		accept := make([]bool, len(req.Rows))
		values := make([]string, len(req.Rows))
		for i, row := range req.Rows {
			accept[i], values[i] = row.Accept, row.Value
		}
		w.applyProposal(rw, id, accept, values)
	case "reject":
		proposalsMu.Lock()
		loadProposals()
		p := findProposal(id)
		if p == nil || p.State != proposalOpen {
			proposalsMu.Unlock()
			http.Error(rw, "no open proposal "+id, http.StatusNotFound)
			return
		}
		p.State, p.Decided, p.Message = proposalRejected, time.Now(), "Rejected."
		for i := range p.Rows {
			p.Rows[i].Decision = "rejected"
		}
		saveProposals()
		proposalsMu.Unlock()
		writeJSON(rw, map[string]any{"ok": true, "message": "Proposal " + id + " rejected."})
	case "draft":
		w.draftProposedEmail(rw, r, id)
	case "undo":
		w.undoProposal(rw, id)
	default:
		http.NotFound(rw, r)
	}
}

// proposalStale says which rows' entries no longer hold the value the proposal (or, for
// an undo, the apply) found: "" when none.
func proposalStale(rows []TProposalRow, expect func(TProposalRow) string) string {
	ro, err := openReadOnly()
	if err != nil {
		return err.Error()
	}
	defer ro.Close()
	var changed []string
	for _, row := range rows {
		st, ok := readEditState(ro, row.Key)
		now := st.Fields[row.Field]
		if row.Field == "entrytype" {
			now = st.Type
		}
		if row.Field == PDFFileField { // whether the entry has a PDF, as when proposed
			now = pdfStateLabel(row.Key)
		}
		if !ok || now != expect(row) {
			changed = append(changed, row.Key+" "+row.Field)
		}
	}
	return strings.Join(changed, ", ")
}

// proposalEdits groups rows into one -edit_entry per entry, with source as each value's
// source; value gives a row's value.
func proposalEdits(rows []TProposalRow, source string, value func(TProposalRow) string) [][]string {
	edits := map[string]*TEntryEdit{}
	var keys []string
	var links [][]string
	for _, row := range rows {
		if row.Field == PDFPagesField { // the paper's PDF is cut from its volume's
			if value(row) != "" {
				links = append(links, []string{"-cut_pdf", row.Key, value(row)})
			}
			continue
		}
		if row.Field == PDFFileField { // the PDF is fetched and stored
			if value(row) != "" {
				links = append(links, []string{"-store_pdf", row.Key, value(row)})
			}
			continue
		}
		if row.Field == DBLPField && value(row) != "" { // a DBLP key is linked, not just set
			links = append(links, []string{"-link_dblp", row.Key, value(row)})
			continue
		}
		e := edits[row.Key]
		if e == nil {
			e = &TEntryEdit{Set: map[string]string{}, Source: source}
			edits[row.Key] = e
			keys = append(keys, row.Key)
		}
		e.Set[row.Field] = value(row)
	}
	sort.Strings(keys)
	var cmds [][]string
	for _, k := range keys {
		data, _ := json.Marshal(edits[k])
		cmds = append(cmds, []string{"-edit_entry", k, string(data)})
	}
	return append(cmds, links...)
}

// readStored is what the library holds now for each row (after an apply or undo).
func readStored(rows []TProposalRow) []string {
	out := make([]string, len(rows))
	ro, err := openReadOnly()
	if err != nil {
		return out
	}
	defer ro.Close()
	for i, row := range rows {
		if row.Field == PDFPagesField || row.Field == PDFFileField { // not a field: applied when the entry has its PDF
			if FileExists(entryPDFPath(row.Key)) {
				out[i] = row.Value
				if out[i] == "" {
					out[i] = row.New
				}
			}
			continue
		}
		if st, ok := readEditState(ro, row.Key); ok {
			out[i] = st.Fields[row.Field]
			if row.Field == "entrytype" {
				out[i] = st.Type
			}
		}
	}
	return out
}

// readDone is readStored before an apply: for a PDF to store, whether the entry has that
// very PDF. One with another PDF is not done, as that is replaced. Of a URL the content is
// not known: done when the entry got a PDF since the proposal.
func readDone(rows []TProposalRow) []string {
	out := readStored(rows)
	for i, row := range rows {
		if row.Field != PDFFileField || out[i] == "" {
			continue
		}
		if pdfSourceIsURL(out[i]) && row.Old != "" || !pdfSourceIsURL(out[i]) && !sameFileContent(out[i], entryPDFPath(row.Key)) {
			out[i] = ""
		}
	}
	return out
}

func (w *TWebUI) applyProposal(rw http.ResponseWriter, id string, accept []bool, values []string) {
	v, err := proposalSave(id, accept, values)
	if err != nil && err.status == http.StatusOK { // nothing to change: closed as applied
		writeJSON(rw, map[string]any{"ok": true, "message": err.msg})
		return
	}
	if err != nil {
		http.Error(rw, err.msg, err.status)
		return
	}
	w.answerSave(rw, v)
}

// tProposalError is why a proposal cannot be applied, with its HTTP status; status OK:
// nothing to apply, the proposal is closed as applied (the library had the values).
type tProposalError struct {
	status int
	msg    string
}

// proposalSave makes the save that applies a proposal's accepted rows (with their
// values), for the web save queue.
func proposalSave(id string, accept []bool, values []string) (*TWebSave, *tProposalError) {
	proposalsMu.Lock()
	loadProposals()
	p := findProposal(id)
	if p == nil || p.State != proposalOpen {
		proposalsMu.Unlock()
		return nil, &tProposalError{http.StatusNotFound, "no open proposal " + id}
	}
	moved := followMergedRows()
	if len(moved) > 0 {
		saveProposals()
	}
	if moved[p.ID] { // the person saw the rows before the entry moved
		proposalsMu.Unlock()
		return nil, &tProposalError{http.StatusConflict, "An entry of this proposal was merged into another meanwhile: its rows now name that entry. Look at them again (reload the Dialogue tab)."}
	}
	if len(accept) != len(p.Rows) {
		proposalsMu.Unlock()
		return nil, &tProposalError{http.StatusConflict, "the proposal's rows changed; reload the Dialogue tab"}
	}
	var chosen []TProposalRow
	var chosenAt []int
	plain := p.Table == nil && p.Merge == nil && p.New == nil && p.Contributor == nil && p.Relation == nil && p.Alias == nil
	for i := range p.Rows {
		row := p.Rows[i]
		if !accept[i] || (row.Key == "" && p.New == nil && p.Table == nil) {
			continue
		}
		row.Value = strings.TrimSpace(values[i])
		if row.Value == row.Old && !plain {
			continue
		}
		chosen, chosenAt = append(chosen, row), append(chosenAt, i)
	}
	if plain && len(chosen) > 0 { // a row whose entry holds its value already is done, not stale
		stored := readDone(chosen)
		var todo []TProposalRow
		var todoAt, doneAt []int
		for n, row := range chosen {
			if stored[n] == row.Value {
				doneAt = append(doneAt, chosenAt[n])
				p.Rows[chosenAt[n]].Value, p.Rows[chosenAt[n]].Stored = row.Value, stored[n]
				continue
			}
			if row.Value != row.Old {
				todo, todoAt = append(todo, row), append(todoAt, chosenAt[n])
			}
		}
		if len(todo) == 0 && len(doneAt) > 0 {
			p.Decided = time.Now()
			for i := range p.Rows {
				p.Rows[i].Decision = "rejected"
			}
			for _, i := range doneAt {
				p.Rows[i].Decision, p.Rows[i].Outcome = "accepted", "the library has this value already"
			}
			p.State = proposalApplied
			p.Message = "Nothing to change: the library has the accepted value(s) already."
			saveProposals()
			proposalsMu.Unlock()
			return nil, &tProposalError{http.StatusOK, p.Message}
		}
		chosen, chosenAt = todo, todoAt
		for _, i := range doneAt { // applied with the rest; outcome() marks them
			chosen, chosenAt = append(chosen, p.Rows[i]), append(chosenAt, i)
			chosen[len(chosen)-1].Old = p.Rows[i].Value // its check: it still holds that value
		}
	}
	if len(chosen) == 0 {
		proposalsMu.Unlock()
		return nil, &tProposalError{http.StatusBadRequest, "No row accepted (or every accepted value is the stored one): use Reject to close the proposal."}
	}
	if p.Table != nil { // table rows
		for _, row := range chosen {
			if len(row.Problems) > 0 && row.Value == row.New {
				proposalsMu.Unlock()
				return nil, &tProposalError{http.StatusBadRequest, "Not applied: " + row.Field + ": " + strings.Join(row.Problems, "; ") + ". Untick it, or adjust its value."}
			}
		}
		p.State = proposalApplying
		saveProposals()
		proposalsMu.Unlock()
		return tableSave(p, chosen, chosenAt), nil
	}
	if p.Contributor != nil || p.Relation != nil || p.Alias != nil { // contributors, a relation (agent_propose_people.go)
		p.State = proposalApplying
		saveProposals()
		proposalsMu.Unlock()
		if p.Relation != nil {
			return relationSave(p, chosen, chosenAt), nil
		}
		if p.Alias != nil {
			return aliasSave(p, chosen, chosenAt), nil
		}
		return contributorSave(p, chosen, chosenAt), nil
	}
	if p.Merge != nil { // a merge: the Dialogue tab's job, which may ask
		p.State = proposalApplying
		saveProposals()
		proposalsMu.Unlock()
		return mergeSave(p), nil
	}
	if p.New != nil { // a new entry
		if !slicesContainsField(chosen, "title") {
			proposalsMu.Unlock()
			return nil, &tProposalError{http.StatusBadRequest, "A new entry needs its title: tick the title row."}
		}
		p.State = proposalApplying
		saveProposals()
		proposalsMu.Unlock()
		cwd, _ := os.Getwd()
		return newEntrySave(p, chosen, chosenAt, cwd), nil
	}
	if stale := proposalStale(chosen, func(r TProposalRow) string { return r.Old }); stale != "" {
		proposalsMu.Unlock()
		return nil, &tProposalError{http.StatusConflict, "Not applied: changed since the proposal: " + stale + ". Ask the agent for a fresh proposal."}
	}
	p.State = proposalApplying
	saveProposals()
	client := p.Client
	proposalsMu.Unlock()

	source := fmt.Sprintf("%s (proposal %s)", clientSource(client), id)
	cmds := proposalEdits(chosen, source, func(r TProposalRow) string { return r.Value })
	cwd, _ := os.Getwd()
	asks := false
	for _, c := range cmds {
		asks = asks || c[0] == "-link_dblp"
	}
	v := &TWebSave{cmds: cmds, dir: cwd, out: &collectSink{}, from: clientSource(client) + ", proposal " + id, asks: asks,
		check: func() string {
			if stale := proposalStale(chosen, func(r TProposalRow) string { return r.Old }); stale != "" {
				return "Not applied: changed while the proposal waited: " + stale
			}
			return ""
		},
		outcome: func(codes []int) (bool, string) {
			ok := len(codes) > 0 && codes[len(codes)-1] == 0 // one code for all the commands (runWebSteps: one step; a failing one stops it)
			stored := readStored(chosen)
			proposalsMu.Lock()
			defer proposalsMu.Unlock()
			p.Decided = time.Now()
			for i := range p.Rows {
				p.Rows[i].Decision = "rejected"
			}
			for n, i := range chosenAt {
				row := &p.Rows[i]
				row.Decision, row.Value, row.Stored = "accepted", chosen[n].Value, stored[n]
				switch {
				case !ok:
					row.Outcome = "not applied"
				case row.Stored == row.Value:
					row.Outcome = "applied"
				default:
					row.Outcome = "applied; the library stored it as: " + row.Stored
				}
			}
			if ok {
				p.State = proposalApplied
				p.Message = fmt.Sprintf("Applied: %d change%s.", len(chosen), map[bool]string{true: "", false: "s"}[len(chosen) == 1])
			} else {
				p.State = proposalFailed
				p.Message = "Not applied: see the task's report in the Activity tab."
				if len(codes) == 0 {
					p.Message = "Not applied: the entries changed before it could run."
				}
				if p.PDF != nil { // its file waits still: it can be tried again
					p.State = proposalOpen
				}
			}
			saveProposals()
			return ok, p.Message
		}}
	return v, nil
}

func (w *TWebUI) undoProposal(rw http.ResponseWriter, id string) {
	proposalsMu.Lock()
	loadProposals()
	p := findProposal(id)
	if p == nil || p.State != proposalApplied {
		proposalsMu.Unlock()
		http.Error(rw, "no applied proposal "+id, http.StatusNotFound)
		return
	}
	if p.Contributor != nil || p.Relation != nil || p.Alias != nil {
		proposalsMu.Unlock()
		http.Error(rw, "Not undone here: change the contributor on its page, the relation with -relate, an alias with -move_alias.", http.StatusConflict)
		return
	}
	if p.Email != nil {
		proposalsMu.Unlock()
		http.Error(rw, "A draft is not undone here: delete it in your mail program.", http.StatusConflict)
		return
	}
	if p.Merge != nil {
		proposalsMu.Unlock()
		http.Error(rw, "A merge is not undone here.", http.StatusConflict)
		return
	}
	if p.Table != nil {
		proposalsMu.Unlock()
		http.Error(rw, "Table rows are not undone here: change them in the Tables tab ("+p.Table.Title+").", http.StatusConflict)
		return
	}
	if p.New != nil {
		proposalsMu.Unlock()
		http.Error(rw, "A new entry is not undone here: delete "+p.New.Key+" from its pop-up (Delete).", http.StatusConflict)
		return
	}
	var rows []TProposalRow
	for _, row := range p.Rows {
		if row.Decision == "accepted" {
			if row.Field == PDFPagesField || row.Field == PDFFileField {
				proposalsMu.Unlock()
				http.Error(rw, "A stored or cut PDF is not undone here: remove it from the entry's pop-up (Remove, on its PDF line).", http.StatusConflict)
				return
			}
			rows = append(rows, row)
		}
	}
	proposalsMu.Unlock()
	if stale := proposalStale(rows, func(r TProposalRow) string { return r.Stored }); stale != "" {
		http.Error(rw, "Cannot undo: changed since the proposal was applied: "+stale, http.StatusConflict)
		return
	}
	cmds := proposalEdits(rows, "undo of proposal "+id, func(r TProposalRow) string { return r.Old })
	cwd, _ := os.Getwd()
	v := &TWebSave{cmds: cmds, dir: cwd, out: &collectSink{}, from: "web UI: undo of proposal " + id,
		check: func() string {
			if stale := proposalStale(rows, func(r TProposalRow) string { return r.Stored }); stale != "" {
				return "Not undone: changed since the proposal was applied: " + stale
			}
			return ""
		},
		outcome: func(codes []int) (bool, string) {
			ok := len(codes) > 0 && codes[len(codes)-1] == 0 // one code for all the commands (runWebSteps: one step; a failing one stops it)
			proposalsMu.Lock()
			defer proposalsMu.Unlock()
			if ok {
				p.State, p.Message = proposalUndone, "Undone: the old values are back."
				for i := range p.Rows {
					if p.Rows[i].Decision == "accepted" {
						p.Rows[i].Outcome = "undone"
					}
				}
			} else {
				p.Message = "Not undone: see the task's report in the Activity tab."
			}
			saveProposals()
			return ok, p.Message
		}}
	w.answerSave(rw, v)
}

// slicesContainsField tells whether one of rows is field.
func slicesContainsField(rows []TProposalRow, field string) bool {
	for _, r := range rows {
		if r.Field == field {
			return true
		}
	}
	return false
}
