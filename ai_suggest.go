/*
 *
 * Module:    bibdb_manager
 * Component:
 * - service
 *   - ai_suggest
 *
 * Asking an AI for a suggestion (step 19.4, Erik, 2026-12-01: "two buttons for abstracts:
 * one to edit it, and one to ask an AI to suggest one"). The web UI's "Ask an AI" starts
 * the AI of the settings (ai_agent: Claude Code headless by default, with the person's own
 * login; "codex" for ChatGPT's; ai_command for another) in the background, with only the
 * library's agent tools (bib_entry, bib_pdf_text, bib_propose, …) and web search. Its task:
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
)

var (
	aiAgentSetting   string   // settings: ai_agent (one; the older form)
	aiAgentsSetting  []string // settings: ai_agents
	aiCommandSetting []string // settings: ai_command
)

// TAIAgent is an AI the web UI offers.
type TAIAgent struct {
	ID   string `json:"id"`   // claude, codex, custom
	Name string `json:"name"` // as the buttons say it
}

// aiAgents are the AIs offered, in the settings' order; absent from the settings: every
// one installed (Claude Code, ChatGPT's codex), and ai_command's.
func aiAgents() []TAIAgent {
	ids := aiAgentsSetting
	if len(ids) == 0 && aiAgentSetting != "" {
		ids = []string{aiAgentSetting}
	}
	if len(ids) == 0 {
		if claudeBinary() != "" {
			ids = append(ids, "claude")
		}
		if FileExists(codexBinary) {
			ids = append(ids, "codex")
		}
	}
	var out []TAIAgent
	for _, id := range ids {
		switch id {
		case "claude":
			if claudeBinary() != "" {
				out = append(out, TAIAgent{"claude", "Claude"})
			}
		case "codex", "chatgpt":
			if FileExists(codexBinary) {
				out = append(out, TAIAgent{"codex", "ChatGPT"})
			}
		}
	}
	if len(aiCommandSetting) > 0 {
		out = append(out, TAIAgent{"custom", filepath.Base(aiCommandSetting[0])})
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
	aiTimeout         = 10 * time.Minute
	aiRunsAtOnce      = 2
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

// aiAgentName is the first AI offered, as the web UI says it ("": none).
func aiAgentName() string {
	if a, ok := aiAgentByID(""); ok {
		return a.Name
	}
	return ""
}

// aiMCPConfig writes the MCP configuration that gives the AI this library's tools (this
// programme, -mcp, on this library), and returns its path.
func aiMCPConfig() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	config := map[string]any{"mcpServers": map[string]any{"bibdb": map[string]any{
		"command": exe, "args": []string{"-base", libraryBase(), "-mcp"}}}}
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
	case "custom":
		cmd := make([]string, len(aiCommandSetting))
		for i, a := range aiCommandSetting {
			cmd[i] = strings.NewReplacer("{prompt}", prompt, "{mcp_config}", mcp).Replace(expandHome(a))
		}
		return cmd, nil
	case "codex":
		return []string{codexBinary, "exec", "--skip-git-repo-check", "--ephemeral", "--sandbox", "read-only",
			"-c", `approval_policy="never"`, "-c", `web_search="live"`,
			"-c", `mcp_servers.bibdb.default_tools_approval_mode="approve"`, // proposing changes nothing: no approval needed
			"-c", fmt.Sprintf("mcp_servers.bibdb.command=%q", exe),
			"-c", fmt.Sprintf("mcp_servers.bibdb.args=[\"-base\", %q, \"-mcp\"]", libraryBase()),
			prompt}, nil
	case "claude":
		return []string{claudeBinary(), "-p", prompt, "--strict-mcp-config", "--mcp-config", mcp,
			"--allowedTools", strings.Join(aiTools, ","), "--output-format", "text"}, nil
	}
	return nil, fmt.Errorf("unknown AI %q (claude, codex; or ai_command)", id)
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
	ai, ok := aiAgentByID(agentID)
	if !ok {
		return nil, fmt.Errorf("no such AI is set up (%q): install Claude Code or ChatGPT, or set ai_agents / ai_command in the settings", agentID)
	}
	agent := ai.Name
	cmdLine, err := aiCommandFor(ai.ID, prompt)
	if err != nil {
		return nil, err
	}
	aiMu.Lock()
	running := 0
	for _, r := range aiRequests {
		if r.State == "running" {
			running++
			if r.Key == key && r.Kind == kind && r.Agent == agent {
				aiMu.Unlock()
				return nil, fmt.Errorf("%s is already asked about this (since %s)", r.Agent, r.Started.Format("15:04"))
			}
		}
	}
	if running >= aiRunsAtOnce {
		aiMu.Unlock()
		return nil, fmt.Errorf("%d requests to the AI run already; try again when one is done", running)
	}
	aiCount++
	req := &TAIRequest{ID: fmt.Sprintf("a%d", aiCount), Key: key, Kind: kind, What: what, Field: field, Keys: keys, Agent: agent, Started: time.Now(), State: "running"}
	aiRequests = append(aiRequests, req)
	if len(aiRequests) > 50 {
		aiRequests = aiRequests[len(aiRequests)-50:]
	}
	aiMu.Unlock()
	req.job = newRecordJob(what, "AI: "+agent+", asked from the web UI", req.Started)
	req.job.log.write(fmt.Sprintf("Asked %s (%s). Its own calls show as activities of agent: %s.\n", agent, filepath.Base(cmdLine[0]), agent))
	go runAIRequest(req, cmdLine)
	return req, nil
}

func runAIRequest(req *TAIRequest, cmdLine []string) {
	ctx, cancel := context.WithTimeout(context.Background(), aiTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, cmdLine[0], cmdLine[1:]...)
	cmd.Dir = localDBFolder
	cmd.Stdin = nil
	out, err := cmd.CombinedOutput()
	said := strings.TrimSpace(string(out))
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

// handleAI starts a request (POST /api/ai/abstract/<key>) or lists them (GET /api/ai).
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
	aiMu.Lock()
	out := []TAIRequest{}
	for i := len(aiRequests) - 1; i >= 0; i-- {
		out = append(out, *aiRequests[i])
	}
	aiMu.Unlock()
	writeJSON(rw, map[string]any{"agents": aiAgents(), "requests": out})
}
