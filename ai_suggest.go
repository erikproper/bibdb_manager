/*
 *
 * Module:    bibdb_manager
 * Component:
 * - service
 *   - ai_suggest
 *
 * Asking an AI for a suggestion (step 19.4, Erik, 2026-12-01: "two buttons for abstracts:
 * one to edit it, and one to ask an AI to suggest one"). The web UI's "Ask an AI" asks
 * the AI (Claude Code; "codex": ChatGPT's) in the background, through Lukani's AI Client,
 * or, where there is none, directly (ai_lukani.go), with only the library's agent tools
 * (bib_entry, bib_pdf_text, bib_propose, …) and web search. Its task:
 * read the entry, its PDF and its other abstracts, find the publication's own abstract (the
 * PDF's text, the DOI landing page, the publisher, arXiv), and propose it with bib_propose,
 * saying where it came from. The suggestion arrives in the Dialogue tab as any proposal:
 * nothing changes until the person applies it.
 *
 * Not a task of the library: an AI may take minutes, and must not block it. Its calls show
 * in the Activity tab's Agents list; the request itself too (asked, and how it ended).
 *
 * Creator: Henderik A. Proper (e.proper@acm.org), Luxembourg, in collaboration with Claude.ai
 *
 * Version of: 01.12.2026
 *
 */

package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/erikproper/lukani/go/lukani/work"
)

var (
	aiAgentSetting  string   // settings: ai_agent (one; the older form)
	aiAgentsSetting []string // settings: ai_agents
)

// TAIAgent is an AI the web UI offers.
type TAIAgent struct {
	ID     string     `json:"id"`   // claude, codex, or another that stands ready on Lukani
	Name   string     `json:"name"` // as the web UI says it
	Limits []TAILimit `json:"limits,omitempty"`
	Kept   string     `json:"kept,omitempty"` // the limit of which what is left is kept for the person: it would decline now
}

// TAILimit is what is left of one of an AI's limits, as Lukani reports it.
type TAILimit struct {
	Name   string    `json:"name"` // session, weekly
	Left   int       `json:"left"` // in percent
	Resets time.Time `json:"resets,omitzero"`
}

// aiName is what the web UI calls an AI: its product's name, else its id with a capital.
func aiName(id string) string {
	switch id {
	case "codex":
		return "ChatGPT"
	case "":
		return ""
	}
	return strings.ToUpper(id[:1]) + id[1:]
}

// aiAgents are the AIs offered: those that stand ready on Lukani; when none does, those
// installed here. The settings' ai_agents, if any, choose among them, and their order.
func aiAgents() []TAIAgent {
	there := aisOnLukani()
	if len(there) == 0 {
		there = aisStartedHere()
	}
	ids := aiAgentsSetting
	if len(ids) == 0 && aiAgentSetting != "" {
		ids = []string{aiAgentSetting}
	}
	if len(ids) == 0 {
		return there
	}
	var out []TAIAgent
	for _, id := range ids {
		if id == "chatgpt" {
			id = "codex"
		}
		for _, a := range there {
			if a.ID == id {
				out = append(out, a)
			}
		}
	}
	return out
}

// aiAgentByID is the offered AI with that id ("": the first).
func aiAgentByID(id string) (TAIAgent, bool) {
	for _, a := range aiAgents() {
		if id == "" || a.ID == id {
			return a, true
		}
	}
	return TAIAgent{}, false
}

const (
	aiTimeout    = time.Hour // an AI may wait its turn behind other work; how long the work itself may take is in the AI Client's specification
	aiOutputKept = 4000
)

// aiAbstractPrompt is the task: the abstract of key.
func aiAbstractPrompt(key string) string {
	return fmt.Sprintf(`You help maintain a BibTeX library through its tools (bib_entry, bib_pdf_text, bib_abstract_sources, bib_search, bib_propose, bib_proposal). You change nothing yourself: you propose, and the owner decides.

Task: give the library entry %s a good abstract.

1. Read the entry with bib_entry: title, authors, venue, year, DOI, URL, its abstract (if any) and the other abstracts kept for it (from imports; they are candidates, not wrong by definition).
2. If it has a PDF, read its first pages with bib_pdf_text and take the abstract from the text. Do not rely on the PDF's metadata.
3. If it has a DOI, call bib_abstract_sources: what Crossref, OpenAlex and the DOI landing page's meta tags say (publisher pages that are hard to read automatically often still carry the abstract there). Otherwise, or to check, look on the web: the publisher's page, arXiv, DBLP, Semantic Scholar. Make sure it is the same publication (title, authors, year).
4. Prefer the publication's own abstract, verbatim (fix only line-break hyphenation). Only when the publication has none, write a short, faithful summary from its text, and say so in the reason. If the entry's abstract is already the publication's own, propose nothing and say so.
5. Write the abstract as LaTeX, not HTML: escape %%, & and _ as \%%, \& and \_; math in $...$; no markup tags.
6. Propose it with bib_propose: one change {key: "%s", field: "abstract", value: the abstract}, a reason (what it is and where it comes from) and the evidence (the URLs or PDF pages). Change nothing else.

End with one line: the proposal's id, or why you proposed nothing.`, key, key)
}

// aiKeywordsPrompt is the task: keywords for key, as printed in its PDF ("pdf"), or
// suggested from its abstract and content ("suggest"; Erik, 2026-12-23).
func aiKeywordsPrompt(key, how string) string {
	task := `Task: find the keywords that the authors of the library entry %[1]s gave it themselves.

1. Read the entry with bib_entry: title, authors, venue, year, DOI, its keywords (if any).
2. Read the first pages of its PDF with bib_pdf_text, and find the keywords printed there: after "Keywords", "Key words", "Index Terms" or the like, usually under the abstract. Take them verbatim, in their order. Do not rely on the PDF's metadata, and do not make keywords up: if the publication prints none (or the entry has no PDF), propose nothing and say so.`
	if how == "suggest" {
		task = `Task: suggest keywords for the library entry %[1]s, as its authors might have given them.

1. Read the entry with bib_entry: title, authors, venue, year, DOI, its abstract and its keywords (if any).
2. Read the first pages of its PDF with bib_pdf_text, if it has one. If the publication prints its own keywords, take those (verbatim) and say so.
3. Otherwise suggest 3 to 6 keywords from the abstract and the content: specific to this publication (its topic, method, domain), in English, in the style of author keywords (short noun phrases, not sentences, not the title's words only). Say in the reason that they are suggested by you, not the authors'.`
	}
	return fmt.Sprintf(`You help maintain a BibTeX library through its tools (bib_entry, bib_pdf_text, bib_search, bib_propose, bib_proposal). You change nothing yourself: you propose, and the owner decides.

`+task+`

Then propose them with bib_propose: one change {key: "%[1]s", field: "keywords", value: …}. The value: the entry's current keywords, followed by the new ones that are not yet among them, separated by commas (when the entry has none: the new ones only). Write LaTeX, not HTML or Unicode markup: escape %%, & and _ as \%%, \& and \_. Give a reason (which keywords are new, and where they come from) and the evidence (the PDF's page, or what you based them on). If nothing is new, propose nothing. Change nothing else.

End with one line: the proposal's id, or why you proposed nothing.`, key)
}

// startAIKeywords asks the AI for key's keywords (how: "pdf" or "suggest"), in the
// background.
func startAIKeywords(agentID, key, how string) (*TAIRequest, error) {
	what := map[string]string{"pdf": "Keywords printed in the PDF of ", "suggest": "Keywords suggested for "}[how]
	if what == "" {
		return nil, fmt.Errorf("no such way to ask for keywords: %q", how)
	}
	return startAI(agentID, key, "keywords-"+how, what+key, aiKeywordsPrompt(key, how), KeywordsField)
}

// tAIAsk asks an AI and returns its last words; also with an error, when it has them.
type tAIAsk func(ctx context.Context) (string, error)

// TAIRequest is a request to the AI, as the web UI follows it.
type TAIRequest struct {
	ID       string    `json:"id"`
	Key      string    `json:"key"`
	Kind     string    `json:"kind"`
	What     string    `json:"what"`
	Field    string    `json:"field,omitempty"` // the field its proposal is to change ("": any)
	Agent    string    `json:"agent"`
	Started  time.Time `json:"started"`
	Ended    time.Time `json:"ended,omitzero"`
	State    string    `json:"state"` // running, done, failed
	Proposal string    `json:"proposal,omitempty"`
	Keys     []string  `json:"keys,omitempty"` // the entries its proposal is about, when not Key (a volume's papers)
	Said     string    `json:"said,omitempty"` // the AI's last words

	ask       tAIAsk // asks the AI
	postponed bool   // declined: too little is left of the AI's limits

	job *TJob // its entry in the Activity tab
}

var (
	aiMu       sync.Mutex
	aiRequests []*TAIRequest
	aiCount    int
)

// startAIAbstract asks the AI for key's abstract, in the background.
func startAIAbstract(agentID, key string) (*TAIRequest, error) {
	return startAI(agentID, key, "abstract", "Abstract of "+key, aiAbstractPrompt(key), AbstractField)
}

// startAI gives the AI a task about key, in the background; kind and what name it in the
// lists; a proposal with a row for key (for field, when given) is taken as its outcome.
func startAI(agentID, key, kind, what, prompt, field string) (*TAIRequest, error) {
	return startAIFor(agentID, key, kind, what, prompt, field, nil)
}

// startAIFor is startAI, its outcome a proposal with a row for one of keys (nil: key).
func startAIFor(agentID, key, kind, what, prompt, field string, keys []string) (*TAIRequest, error) {
	aiCustomer.look() // who stands ready now, not at the last look
	ai, ok := aiAgentByID(agentID)
	if !ok {
		return nil, fmt.Errorf("the AI %q cannot be asked now: %s", agentID, whyNoAI())
	}
	agent := ai.Name
	via := "through Lukani"
	if len(aisOnLukani()) == 0 {
		via = "started here"
	}
	aiMu.Lock()
	for _, r := range aiRequests {
		if r.State == "running" && r.Key == key && r.Kind == kind && r.Agent == agent {
			aiMu.Unlock()
			return nil, fmt.Errorf("%s is already asked about this (since %s)", r.Agent, r.Started.Format("15:04"))
		}
	}
	aiCount++
	req := &TAIRequest{ID: fmt.Sprintf("a%d", aiCount), Key: key, Kind: kind, What: what, Field: field, Keys: keys, Agent: agent, Started: time.Now(), State: "running",
		ask: askAI(ai.ID, what, prompt)}
	aiRequests = append(aiRequests, req)
	if len(aiRequests) > 50 {
		aiRequests = aiRequests[len(aiRequests)-50:]
	}
	aiMu.Unlock()
	req.job = newRecordJob(what, "AI: "+agent+", asked from the web UI", req.Started)
	req.job.log.write(fmt.Sprintf("Asked %s (%s). Its own calls show as activities of agent: %s.\n", agent, via, agent))
	go runAIRequest(req)
	return req, nil
}

// runAIRequest asks the AI, waits, and notes the outcome.
func runAIRequest(req *TAIRequest) {
	ctx, cancel := context.WithTimeout(context.Background(), aiTimeout)
	defer cancel()
	out, err := req.ask(ctx)
	said := strings.TrimSpace(out)
	if said == "" && err != nil {
		said = err.Error() // why there is no result, e.g. declined: too little left of a limit
	}
	var postponed *work.TPostponed
	if len(said) > aiOutputKept {
		said = "…" + said[len(said)-aiOutputKept:]
	}
	proposal := ""
	proposalsMu.Lock()
	loadProposals()
	for _, p := range proposals {
		if p.Created.After(req.Started) {
			for _, row := range p.Rows {
				if (row.Key == req.Key || slices.Contains(req.Keys, row.Key)) && (req.Field == "" || row.Field == req.Field) {
					proposal = p.ID
				}
			}
			if p.Merge != nil && (p.Merge.Keep == req.Key || p.Merge.Other == req.Key) {
				proposal = p.ID
			}
		}
	}
	proposalsMu.Unlock()
	aiMu.Lock()
	req.Ended, req.Said, req.Proposal = time.Now(), said, proposal
	req.postponed = errors.As(err, &postponed)
	switch {
	case ctx.Err() == context.DeadlineExceeded:
		req.State = "failed"
		req.Said = fmt.Sprintf("no answer within %s. %s", aiTimeout, said)
	case err != nil && proposal == "":
		req.State = "failed"
	default:
		req.State = "done"
	}
	outcome := "no proposal"
	if proposal != "" {
		outcome = "proposal " + proposal + ": in the Dialogue tab"
	}
	if req.State == "failed" {
		outcome = "failed: " + lastLine(req.Said)
	} else if proposal == "" {
		outcome = "no proposal: " + lastLine(req.Said)
	}
	failed := req.State == "failed"
	aiMu.Unlock()
	req.job.log.write("\n" + strings.TrimSpace(said) + "\n\n" + outcome + "\n")
	if id, ok := strings.CutPrefix(req.Kind, "suspect "); ok { // its conclusion, on the report
		note := req.Agent + ": " + lastParagraph(said)
		if proposal != "" {
			note = req.Agent + " proposed " + proposal + " (Dialogue tab). " + lastParagraph(said)
		}
		suspectSetNote(id, note)
		// Checked and nothing to do: closed with the AI's note (Erik, 2026-12-11: s3 stayed
		// open after two AIs found it fixed already). An error it cannot fix stays open.
		if !failed && proposal == "" {
			switch v := strings.ToLower(aiVerdict(said)); {
			case strings.HasPrefix(v, "already fixed"):
				suspectClose(id, suspectFixed)
			case strings.HasPrefix(v, "not an error"):
				suspectClose(id, suspectNoProblem)
			}
		}
	}
	code := 0
	if failed {
		code = 1
	}
	req.job.quiet = proposal != "" // the proposal itself is announced
	req.job.finish(code)
}

// lastParagraph is s's last paragraph (an AI's conclusion), at most aiNoteMax long.
func lastParagraph(s string) string {
	parts := strings.Split(strings.TrimSpace(s), "\n\n")
	p := strings.TrimSpace(parts[len(parts)-1])
	if len(p) > aiNoteMax {
		p = p[:aiNoteMax] + "…"
	}
	return p
}

const aiNoteMax = 1200

func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}

// handleAI starts a request (POST /api/ai/abstract/<key>, /api/ai/keywords/<key>), or lists them (GET /api/ai) or
// the AIs that can be asked now (GET /api/ai/agents).
func (w *TWebUI) handleAI(rw http.ResponseWriter, r *http.Request) {
	rest := strings.TrimPrefix(r.URL.Path, "/"+w.token+"/api/ai")
	if r.Method == http.MethodPost {
		if key, ok := strings.CutPrefix(rest, "/keywords/"); ok && key != "" { // POST /api/ai/keywords/<key>?how=pdf|suggest
			req, err := startAIKeywords(r.URL.Query().Get("agent"), key, r.URL.Query().Get("how"))
			if err != nil {
				http.Error(rw, err.Error(), http.StatusConflict)
				return
			}
			writeJSON(rw, map[string]any{"ok": true, "id": req.ID,
				"message": fmt.Sprintf("Asked %s for keywords of %s. What it finds comes to the Dialogue tab as a proposal (usually within a few minutes); its progress is in the Activity tab.", req.Agent, key)})
			return
		}
		key, ok := strings.CutPrefix(rest, "/abstract/")
		if !ok || key == "" {
			http.NotFound(rw, r)
			return
		}
		req, err := startAIAbstract(r.URL.Query().Get("agent"), key)
		if err != nil {
			http.Error(rw, err.Error(), http.StatusConflict)
			return
		}
		writeJSON(rw, map[string]any{"ok": true, "id": req.ID,
			"message": fmt.Sprintf("Asked %s for an abstract of %s. Its suggestion comes to the Dialogue tab as a proposal (usually within a few minutes); its progress is in the Activity tab.", req.Agent, key)})
		return
	}
	if rest == "/agents" { // who can be asked now, for the choice (GET /api/ai/agents)
		aiCustomer.look()
		agents := aiAgents()
		if agents == nil {
			agents = []TAIAgent{}
		}
		writeJSON(rw, map[string]any{"agents": agents})
		return
	}
	aiMu.Lock()
	out := []TAIRequest{}
	for i := len(aiRequests) - 1; i >= 0; i-- {
		out = append(out, *aiRequests[i])
	}
	aiMu.Unlock()
	writeJSON(rw, map[string]any{"agents": aiAgents(), "requests": out})
}
