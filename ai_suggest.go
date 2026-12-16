/*
 *
 * Module:    bibdb_manager
 * Component:
 * - service
 *   - ai_suggest
 *
 * Asking an AI for a suggestion (step 19.4, Erik, 2026-12-01: "two buttons for abstracts:
 * one to edit it, and one to ask an AI to suggest one"). The web UI's "Ask an AI" asks
 * the AI (Claude Code; "codex": ChatGPT's) in the background, through Lukani's AI Client
 * (ai_lukani.go), or, where there is none, by starting it here, with only the library's
 * agent tools (bib_entry, bib_pdf_text, bib_propose, …) and web search. Its task:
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
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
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
		if claudeBinary() != "" {
			there = append(there, TAIAgent{ID: "claude", Name: aiName("claude")})
		}
		if FileExists(codexBinary) {
			there = append(there, TAIAgent{ID: "codex", Name: aiName("codex")})
		}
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
	aiTimeout         = 10 * time.Minute // for an AI started here (Lukani: aiLukaniTimeout)
	aiRunsAtOnce      = 2                // AIs started here (Lukani queues by itself)
	aiOutputKept      = 4000
	aiMCPConfigSuffix = ".agent_mcp.json"
)

// aiTools are the tools the AI may use: the library's (read, propose) and the web.
// aiTools are the tools an AI run may use: all of the library's (they read, or propose:
// nothing changes until the owner applies it; Erik, 2026-12-01: a new tool left out of a
// fixed list was refused), and web search.
var aiTools = func() []string {
	out := []string{"WebSearch", "WebFetch"}
	for _, t := range mcpTools {
		out = append(out, "mcp__bibdb__"+t.Name)
	}
	return out
}()

// claudeBinary is Claude Code's command line: on the PATH, else the VS Code extension's
// (the newest installed).
func claudeBinary() string {
	if p, err := exec.LookPath("claude"); err == nil {
		return p
	}
	home, _ := os.UserHomeDir()
	found, _ := filepath.Glob(filepath.Join(home, ".vscode/extensions/anthropic.claude-code-*/resources/native-binary/claude"))
	sort.Slice(found, func(i, j int) bool { return versionLess(found[i], found[j]) })
	if len(found) > 0 {
		return found[len(found)-1]
	}
	return ""
}

// versionLess orders the extension folders by their version (2.1.99 before 2.1.330).
func versionLess(a, b string) bool {
	num := func(s string) []int {
		var out []int
		for _, part := range strings.FieldsFunc(s, func(r rune) bool { return r < '0' || r > '9' }) {
			var n int
			fmt.Sscan(part, &n) //nolint:errcheck
			out = append(out, n)
		}
		return out
	}
	x, y := num(a), num(b)
	for i := 0; i < len(x) && i < len(y); i++ {
		if x[i] != y[i] {
			return x[i] < y[i]
		}
	}
	return len(x) < len(y)
}

const codexBinary = "/Applications/ChatGPT.app/Contents/Resources/codex-cli/CodexCLI.app/Contents/MacOS/codex"

// aiMCPConfig writes the MCP configuration that gives the AI this library's tools (this
// programme, -mcp, on this library), and returns its path.
func aiMCPConfig() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	config := map[string]any{"mcpServers": map[string]any{"bibdb": map[string]any{
		"command": exe, "args": []string{"-base", libraryBase(), "-mcp", "-ordered"}}}}
	data, _ := json.MarshalIndent(config, "", "  ")
	path := localDBFolder + bibTeXBaseName + aiMCPConfigSuffix
	return path, os.WriteFile(path, data, 0o600)
}

// aiCommandFor is the command line that gives the AI (id) its task.
func aiCommandFor(id, prompt string) ([]string, error) {
	mcp, err := aiMCPConfig()
	if err != nil {
		return nil, err
	}
	exe, _ := os.Executable()
	switch id {
	case "codex":
		return []string{codexBinary, "exec", "--skip-git-repo-check", "--ephemeral", "--sandbox", "read-only",
			"-c", `approval_policy="never"`, "-c", `web_search="live"`,
			"-c", `mcp_servers.bibdb.default_tools_approval_mode="approve"`, // proposing changes nothing: no approval needed
			"-c", fmt.Sprintf("mcp_servers.bibdb.command=%q", exe),
			"-c", fmt.Sprintf("mcp_servers.bibdb.args=[\"-base\", %q, \"-mcp\", \"-ordered\"]", libraryBase()),
			prompt}, nil
	case "claude":
		return []string{claudeBinary(), "-p", prompt, "--strict-mcp-config", "--mcp-config", mcp,
			"--allowedTools", strings.Join(aiTools, ","), "--output-format", "text"}, nil
	}
	return nil, fmt.Errorf("unknown AI %q (claude, codex)", id)
}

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

	here      bool          // the AI was started here, not through Lukani
	ask       tAIAsk        // asks the AI
	timeout   time.Duration // how long to wait for it
	postponed bool          // declined: too little is left of the AI's limits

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
		return nil, fmt.Errorf("the AI %q cannot be asked now: it does not stand ready on Lukani, and is not installed here or left out by ai_agents in the settings", agentID)
	}
	agent := ai.Name
	through := len(aisOnLukani()) > 0
	via, timeout, ask := "through Lukani", aiLukaniTimeout, tAIAsk(nil)
	if through {
		ask = askThroughLukani(ai.ID, what, prompt)
	} else {
		cmdLine, err := aiCommandFor(ai.ID, prompt)
		if err != nil {
			return nil, err
		}
		via, timeout, ask = filepath.Base(cmdLine[0])+", started here", aiTimeout, askHere(cmdLine)
	}
	aiMu.Lock()
	running := 0
	for _, r := range aiRequests {
		if r.State == "running" {
			if r.here {
				running++
			}
			if r.Key == key && r.Kind == kind && r.Agent == agent {
				aiMu.Unlock()
				return nil, fmt.Errorf("%s is already asked about this (since %s)", r.Agent, r.Started.Format("15:04"))
			}
		}
	}
	if !through && running >= aiRunsAtOnce {
		aiMu.Unlock()
		return nil, fmt.Errorf("%d requests to the AI run already; try again when one is done", running)
	}
	aiCount++
	req := &TAIRequest{ID: fmt.Sprintf("a%d", aiCount), Key: key, Kind: kind, What: what, Field: field, Keys: keys, Agent: agent, Started: time.Now(), State: "running",
		here: !through, ask: ask, timeout: timeout}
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

// askHere starts the AI's command line.
func askHere(cmdLine []string) tAIAsk {
	return func(ctx context.Context) (string, error) {
		cmd := exec.CommandContext(ctx, cmdLine[0], cmdLine[1:]...)
		cmd.Dir = localDBFolder
		cmd.Stdin = nil
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
}

// runAIRequest asks the AI, waits, and notes the outcome.
func runAIRequest(req *TAIRequest) {
	ctx, cancel := context.WithTimeout(context.Background(), req.timeout)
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
		req.Said = fmt.Sprintf("no answer within %s. %s", req.timeout, said)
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

// handleAI starts a request (POST /api/ai/abstract/<key>), or lists them (GET /api/ai) or
// the AIs that can be asked now (GET /api/ai/agents).
func (w *TWebUI) handleAI(rw http.ResponseWriter, r *http.Request) {
	rest := strings.TrimPrefix(r.URL.Path, "/"+w.token+"/api/ai")
	if r.Method == http.MethodPost {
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
