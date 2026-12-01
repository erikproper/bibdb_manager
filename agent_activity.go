/*
 *
 * Module:    bibdb_manager
 * Component:
 * - service
 *   - agent_activity
 *
 * What the agents do, in the web UI (Erik, 2026-12-01: "I don't see any reports in the web
 * UI of what they do"): each agent call (agent_api.go) is recorded with the agent that made
 * it (the MCP client's name: Claude, Codex, …), the call, what it was about (a key, a
 * query, a folder), its outcome and how long it took. The last agentCallsRetained are
 * listed in the Activity tab ("Agents"); every call is also appended to
 * <local DB folder>/<library>.agents.log. Reads are not tasks: they would push the
 * library's own tasks out of the Activity tab's list.
 *
 * Creator: Henderik A. Proper (e.proper@acm.org), Luxembourg, in collaboration with Claude.ai
 *
 * Version of: 01.12.2026
 *
 */

package main

import (
	"fmt"
	"net/http"
	"os"
	"sync"
	"time"
)

const (
	agentCallsRetained  = 200
	agentLogExtension   = ".agents.log"
	agentWhatMaxLength  = 120
	agentClientUnnamed  = "agent"
	agentCallsTimestamp = "2006-01-02 15:04:05"
)

// TAgentCall is one call as the Activity tab lists it.
type TAgentCall struct {
	Time    time.Time `json:"time"`
	Client  string    `json:"client"`
	Call    string    `json:"call"`
	What    string    `json:"what,omitempty"`
	Outcome string    `json:"outcome"`
	Failed  bool      `json:"failed,omitempty"`
	Ms      int64     `json:"ms"`
}

var (
	agentCallsMu sync.Mutex
	agentCallLog []TAgentCall // the last agentCallsRetained, oldest first
)

func agentLogPath() string { return localDBFolder + bibTeXBaseName + agentLogExtension }

// recordAgentCall keeps c and appends it to the agents log.
func recordAgentCall(c TAgentCall) {
	agentCallsMu.Lock()
	agentCallLog = append(agentCallLog, c)
	if len(agentCallLog) > agentCallsRetained {
		agentCallLog = agentCallLog[len(agentCallLog)-agentCallsRetained:]
	}
	agentCallsMu.Unlock()
	if f, err := os.OpenFile(agentLogPath(), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); err == nil {
		fmt.Fprintf(f, "%s\t%s\t%s\t%s\t%s\t%dms\n", c.Time.Format(agentCallsTimestamp), c.Client, c.Call, c.What, c.Outcome, c.Ms) //nolint:errcheck
		f.Close()
	}
}

// agentWhat is what a call was about, from its arguments.
func agentWhat(a TAgentArgs) string {
	var what string
	switch {
	case len(a.Changes) > 0:
		what = fmt.Sprintf("%d change(s): %s", len(a.Changes), a.Reason)
	case a.ID != "":
		what = a.ID
	case a.Query != "":
		what = fmt.Sprintf("%q", a.Query)
		if a.Abstracts {
			what += " (also abstracts)"
		}
		if a.Group != "" {
			what += " in " + a.Group
		}
	case a.Key != "" && a.Folder != "":
		what = a.Key + " in " + a.Folder
	case a.Key != "":
		what = a.Key
		if a.From > 0 {
			what += fmt.Sprintf(", pages %d–%d", a.From, max(a.To, a.From))
		}
	case a.Folder != "":
		what = a.Folder
	case a.Name != "":
		what = a.Name
	}
	if len(what) > agentWhatMaxLength {
		what = what[:agentWhatMaxLength] + "…"
	}
	return what
}

// agentOutcome says in a few words what a call answered.
func agentOutcome(result any) string {
	switch r := result.(type) {
	case *TAgentEntry:
		return r.Key
	case TProposal:
		return r.ID + ": " + r.State
	case map[string]any:
		switch {
		case r["proposal"] != nil:
			if p, ok := r["proposal"].(TProposal); ok {
				return fmt.Sprintf("proposal %s (%d rows)", p.ID, len(p.Rows))
			}
		case r["proposals"] != nil:
			return "proposals listed"
		case r["citations"] != nil:
			return fmt.Sprintf("%v citations, %v with problems", r["count"], r["with_problems"])
		case r["entries"] != nil && r["total"] != nil:
			return fmt.Sprintf("%v found", r["total"])
		case r["authors"] != nil:
			if list, ok := r["authors"].([]map[string]any); ok {
				return fmt.Sprintf("%d authors", len(list))
			}
		case r["pages"] != nil:
			if pages, ok := r["pages"].([]string); ok {
				return fmt.Sprintf("%d pages of text", len(pages))
			}
		case r["key"] != nil:
			return fmt.Sprint(r["key"])
		case r["version"] != nil:
			return "where: " + fmt.Sprint(r["version"])
		}
	case []map[string]any:
		return fmt.Sprintf("%d jobs", len(r))
	}
	return "answered"
}

// handleAgentCalls lists the recorded calls, the latest first (GET /api/agentcalls).
func (w *TWebUI) handleAgentCalls(rw http.ResponseWriter, _ *http.Request) {
	agentCallsMu.Lock()
	out := make([]TAgentCall, 0, len(agentCallLog))
	for i := len(agentCallLog) - 1; i >= 0; i-- {
		out = append(out, agentCallLog[i])
	}
	agentCallsMu.Unlock()
	writeJSON(rw, out)
}
