/*
 *
 * Module:    bibdb_manager
 * Component:
 * - service
 *   - agent_access
 *
 * The two ways in which AI sessions reach the library, each with a switch on the Status
 * tab (Erik, 2026-12-16): directly, through this app's own MCP server (agent_mcp.go), and
 * through Lukani, where the service offers its tools (tools_lukani.go). Both are on at
 * first. The switches are kept per machine, in the local DB folder, and are read at each
 * call, so that they also work for sessions that are open.
 *
 * Not affected: -agent and -sync on the command line, and the work that the bib manager
 * orders itself ("Ask an LLM to …"): its MCP server runs with -ordered.
 *
 * Creator: Henderik A. Proper (e.proper@acm.org), Luxembourg, in collaboration with Claude.ai
 *
 * Version of: 16.12.2026
 *
 */

package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"sync"
	"time"
)

// How a call reaches the service (TAgentRequest.Via). One that does not say it comes from
// an MCP server of before v30.382: directly.
const (
	viaDirect   = "direct"   // the MCP server of an AI session (-mcp)
	viaOrdered  = "ordered"  // the same, for work that the bib manager ordered (-mcp -ordered)
	viaTerminal = "terminal" // -agent
	viaLukani   = "lukani"   // the tools offered on Lukani
)

// TAgentAccess are the switches: the two for AI sessions, and the one for e-mails.
type TAgentAccess struct {
	Direct bool `json:"direct"`
	Lukani bool `json:"lukani"`

	MailThroughLukani bool `json:"mail_through_lukani"` // "Prepare e-mail": the way its drafts go (mail_draft.go); off at first
}

var agentAccessMu sync.Mutex

func agentAccessPath() string { return localDBFolder + bibTeXBaseName + ".agent_access.json" }

// agentAccess reads the switches; both are on when they were never set.
func agentAccess() TAgentAccess {
	access := TAgentAccess{Direct: true, Lukani: true}
	if data, err := os.ReadFile(agentAccessPath()); err == nil {
		json.Unmarshal(data, &access) //nolint:errcheck
	}
	return access
}

// setAgentAccess sets one switch ("direct", "lukani" or "mail").
func setAgentAccess(way string, on bool) error {
	agentAccessMu.Lock()
	defer agentAccessMu.Unlock()
	access := agentAccess()
	switch way {
	case viaDirect:
		access.Direct = on
	case viaLukani:
		access.Lukani = on
	case "mail":
		access.MailThroughLukani = on
	default:
		return fmt.Errorf("no switch %q", way)
	}
	data, _ := json.Marshal(access)
	tmp := agentAccessPath() + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, agentAccessPath())
}

// agentCallAllowed tells why a call may not come in this way (nil: it may).
func agentCallAllowed(via, call string) error {
	tool := "bib_" + call
	switch via {
	case viaOrdered, viaTerminal:
		return nil
	case viaLukani:
		switch {
		case !lukaniTools[tool]:
			return fmt.Errorf("%s is not on Lukani", tool)
		case !agentAccess().Lukani:
			return fmt.Errorf("the library is not offered on Lukani now: your user switched that off, on the Status tab of the bib manager")
		}
		return nil
	}
	access := agentAccess()
	switch {
	case access.Direct:
		return nil
	case !access.Lukani:
		return fmt.Errorf("the library is closed to AI sessions now: your user switched off both Direct and Through Lukani, on the Status tab of the bib manager")
	case lukaniTools[tool]:
		return fmt.Errorf("The library is reached through Lukani now: use its tool %s. If this session has no name on Lukani yet, give it one first, with name_session", tool)
	}
	return fmt.Errorf("%s is not on Lukani yet, and the library is not reached directly now; if you need it, ask your user to switch on Direct on the Status tab of the bib manager", tool)
}

// handleAgentAccess sets a switch (POST /api/agentaccess/<direct|lukani|mail>/<on|off>).
func (w *TWebUI) handleAgentAccess(rw http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(rw, "not allowed", http.StatusMethodNotAllowed)
		return
	}
	way, state := r.PathValue("way"), r.PathValue("state")
	if state != "on" && state != "off" {
		http.NotFound(rw, r)
		return
	}
	if err := setAgentAccess(way, state == "on"); err != nil {
		http.Error(rw, err.Error(), http.StatusConflict)
		return
	}
	if way == "mail" {
		fmt.Fprintf(os.Stderr, "%s  e-mail: through Lukani switched %s in the web UI\n", time.Now().Format(time.DateTime), state)
	} else {
		fmt.Fprintf(os.Stderr, "%s  AI sessions: %s switched %s in the web UI\n", time.Now().Format(time.DateTime), way, state)
	}
	if way == viaLukani {
		libraryOnLukani.keep()
	}
	rw.WriteHeader(http.StatusNoContent)
}
