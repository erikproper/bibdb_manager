/*
 *
 * Module:    bibdb_manager
 * Component:
 * - service
 *   - agent_suspects
 *
 * Homework from agents (step 19.5, PROJECT.md: "homework instead of chat"): an agent that
 * meets a suspected data error files it (agent call "report_suspect", MCP tool
 * bib_report_suspect) with the entries, the kind, the evidence and what it would do,
 * instead of mentioning it in a conversation where it is lost. The person works through
 * them in the web UI's Dialogue tab (Reported by agents): open the entries, mark one fixed,
 * or "not a problem", which is remembered, so that no agent files it again (e.g. two
 * entries with the same title that are two papers). "Ask the AI to fix it" gives the AI of
 * the settings (ai_suggest.go) the suspect as its task: it investigates and proposes.
 *
 * Kept in <local DB folder>/<library>.suspects.json.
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
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	suspectsExtension = ".suspects.json"
	suspectOpen       = "open"
	suspectFixed      = "fixed"
	suspectNoProblem  = "not a problem"
	suspectsDoneKept  = 500 // fixed ones kept; "not a problem" ones always (they are decisions)
)

// suspectKinds are the kinds an agent files (others are taken as they come).
var suspectKinds = []string{"duplicate", "wrong entry type", "wrong venue", "wrong publisher", "missing field",
	"preprint superseded", "eprint vs DOI mismatch", "swapped names", "wrong year", "wrong title", "other"}

// TSuspect is a suspected data error.
type TSuspect struct {
	ID         string    `json:"id"`
	Keys       []string  `json:"keys"` // global keys, sorted
	Kind       string    `json:"kind"`
	Evidence   string    `json:"evidence"`
	Suggestion string    `json:"suggestion,omitempty"`
	Client     string    `json:"client"`
	Reported   time.Time `json:"reported"`
	State      string    `json:"state"`
	Decided    time.Time `json:"decided,omitzero"`
	Note       string    `json:"note,omitempty"` // an AI's conclusion, or why it was closed by itself
}

var (
	suspectsMu     sync.Mutex
	suspects       []*TSuspect
	suspectsLoaded bool
	suspectCount   int
)

func suspectsPath() string { return localDBFolder + bibTeXBaseName + suspectsExtension }

// loadSuspects reads them, once (suspectsMu held).
func loadSuspects() {
	if suspectsLoaded {
		return
	}
	suspectsLoaded = true
	if data, err := os.ReadFile(suspectsPath()); err == nil {
		json.Unmarshal(data, &suspects) //nolint:errcheck
	}
	for _, s := range suspects {
		var n int
		if fmt.Sscanf(s.ID, "s%d", &n); n > suspectCount {
			suspectCount = n
		}
	}
}

// saveSuspects writes them, dropping the oldest fixed ones (suspectsMu held).
func saveSuspects() {
	fixed := 0
	for _, s := range suspects {
		if s.State == suspectFixed {
			fixed++
		}
	}
	if fixed > suspectsDoneKept {
		kept := suspects[:0]
		for _, s := range suspects {
			if s.State == suspectFixed && fixed > suspectsDoneKept {
				fixed--
				continue
			}
			kept = append(kept, s)
		}
		suspects = kept
	}
	data, _ := json.MarshalIndent(suspects, "", "  ")
	tmp := suspectsPath() + ".tmp"
	if os.WriteFile(tmp, data, 0o600) == nil {
		os.Rename(tmp, suspectsPath()) //nolint:errcheck
	}
}

// sameSuspect: the same entries, the same kind.
func sameSuspect(s *TSuspect, keys []string, kind string) bool {
	return s.Kind == kind && strings.Join(s.Keys, " ") == strings.Join(keys, " ")
}

// suspectDecidedNoProblem tells whether the person decided that keys (of kind; "" any)
// are not a problem.
func suspectDecidedNoProblem(keys []string, kind string) bool {
	sorted := append([]string{}, keys...)
	sort.Strings(sorted)
	suspectsMu.Lock()
	defer suspectsMu.Unlock()
	loadSuspects()
	for _, s := range suspects {
		if s.State == suspectNoProblem && strings.Join(s.Keys, " ") == strings.Join(sorted, " ") && (kind == "" || s.Kind == kind) {
			return true
		}
	}
	return false
}

func agentReportSuspect(_ *TService, ro *sql.DB, a TAgentArgs) (any, error) {
	if len(a.Keys) == 0 && a.Key != "" {
		a.Keys = []string{a.Key}
	}
	if len(a.Keys) == 0 || strings.TrimSpace(a.Kind) == "" || strings.TrimSpace(a.Evidence) == "" {
		return nil, fmt.Errorf("report_suspect: give the entries (keys), the kind and the evidence")
	}
	var keys []string
	for _, k := range a.Keys {
		g := agentResolveKey(ro, k)
		if g == "" {
			return nil, fmt.Errorf("report_suspect: no entry %q", k)
		}
		keys = append(keys, g)
	}
	sort.Strings(keys)
	kind := strings.ToLower(strings.TrimSpace(a.Kind))
	suspectsMu.Lock()
	defer suspectsMu.Unlock()
	loadSuspects()
	for _, s := range suspects {
		if sameSuspect(s, keys, kind) {
			switch s.State {
			case suspectNoProblem:
				return map[string]any{"id": s.ID, "state": s.State,
					"message": "The owner decided this is not a problem (" + s.Decided.Format("2006-01-02") + "): not filed again."}, nil
			case suspectOpen:
				if !strings.Contains(s.Evidence, a.Evidence) {
					s.Evidence += "\n\n" + a.client + ": " + strings.TrimSpace(a.Evidence)
					saveSuspects()
				}
				return map[string]any{"id": s.ID, "state": s.State, "message": "Filed already; your evidence is added."}, nil
			}
		}
	}
	suspectCount++
	s := &TSuspect{ID: fmt.Sprintf("s%d", suspectCount), Keys: keys, Kind: kind, Evidence: strings.TrimSpace(a.Evidence),
		Suggestion: strings.TrimSpace(a.Suggestion), Client: a.client, Reported: time.Now(), State: suspectOpen}
	suspects = append(suspects, s)
	saveSuspects()
	return map[string]any{"id": s.ID, "state": s.State,
		"message": "Filed: the owner finds it in the web UI's Dialogue tab (Reported by agents). If you know the fix, propose it with bib_propose."}, nil
}

func agentSuspects(_ *TService, _ *sql.DB, a TAgentArgs) (any, error) {
	suspectsMu.Lock()
	defer suspectsMu.Unlock()
	loadSuspects()
	settleSuspects()
	key := a.Key
	out := []TSuspect{}
	for i := len(suspects) - 1; i >= 0 && len(out) < 200; i-- {
		s := suspects[i]
		if a.State != "" && s.State != a.State {
			continue
		}
		if key != "" && !containsString(s.Keys, key) {
			continue
		}
		out = append(out, *s)
	}
	return map[string]any{"suspects": out, "kinds": suspectKinds}, nil
}

func containsString(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// --- the web UI ---

// handleSuspects lists the open suspects and the recently decided ones (GET
// /api/suspects), and decides on one (POST /api/suspect/<id>/fixed | noproblem | ai).
func (w *TWebUI) handleSuspects(rw http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		suspectsMu.Lock()
		loadSuspects()
		settleSuspects()
		open, decided := []TSuspect{}, []TSuspect{}
		for i := len(suspects) - 1; i >= 0; i-- {
			switch s := suspects[i]; {
			case s.State == suspectOpen:
				open = append(open, *s)
			case len(decided) < 20:
				decided = append(decided, *s)
			}
		}
		suspectsMu.Unlock()
		writeJSON(rw, map[string]any{"open": open, "decided": decided, "agents": aiAgents()})
		return
	}
	id, action, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"+w.token+"/api/suspect/"), "/")
	suspectsMu.Lock()
	loadSuspects()
	var s *TSuspect
	for _, x := range suspects {
		if x.ID == id {
			s = x
		}
	}
	if s == nil {
		suspectsMu.Unlock()
		http.NotFound(rw, r)
		return
	}
	switch action {
	case "fixed", "noproblem", "open":
		s.State = map[string]string{"fixed": suspectFixed, "noproblem": suspectNoProblem, "open": suspectOpen}[action]
		s.Decided = time.Now()
		saveSuspects()
		suspectsMu.Unlock()
		writeJSON(rw, map[string]any{"ok": true, "message": id + ": " + s.State + "."})
	case "merge": // a duplicate pair: propose its merge (Dialogue tab), the fuller entry kept
		if len(s.Keys) != 2 {
			suspectsMu.Unlock()
			http.Error(rw, "A merge needs two entries; this report has "+fmt.Sprint(len(s.Keys))+".", http.StatusConflict)
			return
		}
		c := *s
		suspectsMu.Unlock()
		ro, err := openReadOnly()
		if err != nil {
			http.Error(rw, err.Error(), http.StatusInternalServerError)
			return
		}
		keep, other := suspectMergeOrder(ro, c.Keys[0], c.Keys[1])
		out, err := agentProposeMerge(w.service, ro, TAgentArgs{Keys: []string{keep, other},
			Reason: "Suspect " + c.ID + " (" + c.Client + "): " + c.Kind + ". " + c.Suggestion, Evidence: c.Evidence, client: "web UI, suspect " + c.ID})
		ro.Close()
		if err != nil {
			http.Error(rw, err.Error(), http.StatusConflict)
			return
		}
		msg := "Merge proposed"
		if m, ok := out.(map[string]any); ok {
			if p, ok := m["proposal"].(TProposal); ok {
				msg += " (" + p.ID + ")"
			} else if mm, ok := m["message"].(string); ok && m["proposal"] == nil {
				msg = mm
			}
		}
		suspectsMu.Lock()
		s.Note = msg + ": " + keep + " kept, " + other + " merged into it."
		saveSuspects()
		suspectsMu.Unlock()
		writeJSON(rw, map[string]any{"ok": true, "message": s.Note + " See the proposals above; once merged, this report closes by itself."})
	case "ai":
		c := *s
		suspectsMu.Unlock()
		req, err := startAI(r.URL.Query().Get("agent"), c.Keys[0], "suspect "+c.ID, "Suspected error "+c.ID+" ("+c.Kind+"): "+strings.Join(c.Keys, ", "), aiSuspectPrompt(c), "")
		if err != nil {
			http.Error(rw, err.Error(), http.StatusConflict)
			return
		}
		writeJSON(rw, map[string]any{"ok": true, "message": fmt.Sprintf("Asked %s to look into %s. A fix comes to the Dialogue tab as a proposal; its progress is in the Activity tab.", req.Agent, c.ID)})
	default:
		suspectsMu.Unlock()
		http.NotFound(rw, r)
	}
}

// suspectMergeOrder is the pair of a duplicate report as [the entry to keep, the other]: the
// DBLP-linked one, else the one with more fields, else the older key.
func suspectMergeOrder(ro *sql.DB, a, b string) (string, string) {
	score := func(k string) (int, int) {
		var dblp, n int
		ro.QueryRow(`SELECT COUNT(*) FROM bib_entries WHERE entry_key = ? AND field = 'dblp' AND value <> ''`, k).Scan(&dblp) //nolint:errcheck
		ro.QueryRow(`SELECT COUNT(*) FROM bib_entries WHERE entry_key = ?`, k).Scan(&n)                                       //nolint:errcheck
		return dblp, n
	}
	da, na := score(a)
	db, nb := score(b)
	switch {
	case da != db:
		if db > da {
			return b, a
		}
	case na != nb:
		if nb > na {
			return b, a
		}
	case b < a:
		return b, a
	}
	return a, b
}

// aiSuspectPrompt is the task: look into a suspect and propose the fix.
func aiSuspectPrompt(s TSuspect) string {
	return fmt.Sprintf(`You help maintain a BibTeX library through its tools (bib_entry, bib_search, bib_pdf_text, bib_dblp, bib_propose, bib_propose_merge, bib_report_suspect). You change nothing yourself: you propose, and the owner decides. If a tool itself does not do what it should (refuses what it should take, misleads), report that with bib_report_app_problem.

A suspected data error was filed (%s):
- entries: %s
- kind: %s
- evidence: %s
- suggestion: %s

Task: find out whether it is an error, and what is right.
1. Read the entries with bib_entry (and their PDFs' first pages with bib_pdf_text where useful).
2. Check against authoritative sources: the DOI landing page, the publisher, DBLP, Crossref, arXiv. Make sure they describe the same publication.
3. If it is an error and you know the fix, propose it with bib_propose: the changed fields only, a reason, and the evidence (URLs, pages). Values as BibTeX/LaTeX (braces for capitals to keep, \& for &). Two entries that are one publication: propose the merge with bib_propose_merge (keys: the entry to keep, e.g. the DBLP-linked or more complete one, then the other); first propose with bib_propose any value of the other entry that the kept one lacks or has wrong.
4. If it is not an error, propose nothing, and say why.
5. End with one short paragraph, your conclusion: what you found and what you proposed (it is shown on the report).

End with one line, the verdict, exactly one of:
Verdict: already fixed (the library no longer has the error)
Verdict: not an error
Verdict: error, proposed <the proposal's id>
Verdict: error, cannot fix (why)`, s.ID, strings.Join(s.Keys, ", "), s.Kind, s.Evidence, s.Suggestion)
}

// settleSuspects closes the open reports whose entries are one entry by now (merged): fixed
// (suspectsMu held).
func settleSuspects() {
	ro, err := openReadOnly()
	if err != nil {
		return
	}
	defer ro.Close()
	changed := false
	for _, s := range suspects {
		if s.State != suspectOpen || len(s.Keys) < 2 {
			continue
		}
		one := agentResolveKey(ro, s.Keys[0])
		for _, k := range s.Keys[1:] {
			if agentResolveKey(ro, k) != one {
				one = ""
				break
			}
		}
		if one != "" {
			s.State, s.Decided, s.Note = suspectFixed, time.Now(), "Fixed by itself: its entries are one entry now ("+one+")."
			changed = true
		}
	}
	if changed {
		saveSuspects()
	}
}

// suspectSetNote puts an AI's conclusion on report id.
func suspectSetNote(id, note string) {
	suspectsMu.Lock()
	defer suspectsMu.Unlock()
	loadSuspects()
	for _, s := range suspects {
		if s.ID == id {
			s.Note = note
			saveSuspects()
			return
		}
	}
}

// openSuspectCount is the number of open reports, for the Dialogue tab's light and a
// heads-up when one comes in (Erik, 2026-12-11: they waited unseen below the proposals).
func openSuspectCount() int {
	suspectsMu.Lock()
	defer suspectsMu.Unlock()
	loadSuspects()
	n := 0
	for _, s := range suspects {
		if s.State == suspectOpen {
			n++
		}
	}
	return n
}

// aiVerdict is the text after the last "Verdict:" of an AI's answer ("" when none).
func aiVerdict(said string) string {
	i := strings.LastIndex(said, "Verdict:")
	if i < 0 {
		return ""
	}
	v, _, _ := strings.Cut(strings.TrimSpace(said[i+len("Verdict:"):]), "\n")
	return strings.Trim(strings.TrimSpace(v), "*_` ")
}

// suspectClose closes open report id in state (fixed, noproblem).
func suspectClose(id, state string) {
	suspectsMu.Lock()
	defer suspectsMu.Unlock()
	loadSuspects()
	for _, s := range suspects {
		if s.ID == id && s.State == suspectOpen {
			s.State, s.Decided = state, time.Now()
			saveSuspects()
			return
		}
	}
}
