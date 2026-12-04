/*
 *
 * Module:    bibdb_manager
 * Component:
 * - service
 *   - agent_app_problems
 *
 * Problems with the app itself, reported by an agent that uses it (Erik, 2026-12-04: a
 * Claude session working on a paper meets something that does not work well; a
 * development session fixes it structurally). Not about the library's data (that is
 * bib_report_suspect), but about the app: a call that refuses what it should take, an
 * answer that misleads, a missing call, a slow one.
 *
 * - "report_app_problem" (MCP tool bib_report_app_problem): what was tried (the tool and
 *   what was sent), what came back, what was expected, and why it matters. The same open
 *   problem reported again gets the new report added.
 * - "app_problems" (bib_app_problems): the reports, by state; a development session reads
 *   the open ones when it starts (the project's CLAUDE.md), through -agent.
 * - "app_problem" (bib_app_problem): settle one: fixed (with the version, in note),
 *   declined (why, in note), or open again.
 *
 * The person sees them in the web UI's Dialogue tab (Problems with the app, reported by
 * agents) and decides there too; a development session implements a fix only with the
 * person's go-ahead.
 *
 * Kept in <local DB folder>/<library>.app_problems.json.
 *
 * Creator: Henderik A. Proper (e.proper@acm.org), Luxembourg, in collaboration with Claude.ai
 *
 * Version of: 04.12.2026
 *
 */

package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

const (
	appProblemsExtension = ".app_problems.json"
	appProblemOpen       = "open"
	appProblemFixed      = "fixed"
	appProblemDeclined   = "declined"
)

// TAppProblem is a problem with the app, reported by an agent.
type TAppProblem struct {
	ID       string    `json:"id"`
	Summary  string    `json:"summary"`
	Tool     string    `json:"tool,omitempty"`     // the MCP tool or agent call
	Sent     string    `json:"sent,omitempty"`     // what was sent
	Answer   string    `json:"answer,omitempty"`   // what came back
	Expected string    `json:"expected,omitempty"` // what was expected
	Context  string    `json:"context,omitempty"`  // why it matters, the task at hand
	Keys     []string  `json:"keys,omitempty"`     // entries involved
	Client   string    `json:"client"`
	Version  string    `json:"version"` // the app's version when reported
	Reported time.Time `json:"reported"`
	State    string    `json:"state"`
	Decided  time.Time `json:"decided,omitzero"`
	Note     string    `json:"note,omitempty"` // fixed in which version, or why declined
	More     []string  `json:"more,omitempty"` // the same problem reported again
}

var (
	appProblemsMu     sync.Mutex
	appProblems       []*TAppProblem
	appProblemsLoaded bool
	appProblemCount   int
)

func appProblemsPath() string { return localDBFolder + bibTeXBaseName + appProblemsExtension }

// loadAppProblems reads them, once (appProblemsMu held).
func loadAppProblems() {
	if appProblemsLoaded {
		return
	}
	appProblemsLoaded = true
	if data, err := os.ReadFile(appProblemsPath()); err == nil {
		json.Unmarshal(data, &appProblems) //nolint:errcheck
	}
	for _, p := range appProblems {
		var n int
		if fmt.Sscanf(p.ID, "a%d", &n); n > appProblemCount {
			appProblemCount = n
		}
	}
}

// saveAppProblems writes them (appProblemsMu held).
func saveAppProblems() {
	data, _ := json.MarshalIndent(appProblems, "", "  ")
	tmp := appProblemsPath() + ".tmp"
	if os.WriteFile(tmp, data, 0o600) == nil {
		os.Rename(tmp, appProblemsPath()) //nolint:errcheck
	}
}

func agentReportAppProblem(_ *TService, ro *sql.DB, a TAgentArgs) (any, error) {
	summary := strings.TrimSpace(a.Summary)
	if summary == "" || (strings.TrimSpace(a.Answer) == "" && strings.TrimSpace(a.Expected) == "") {
		return nil, fmt.Errorf("report_app_problem: give a summary, and what came back (answer) or what you expected (expected); also the tool and what you sent")
	}
	var keys []string
	for _, k := range a.Keys {
		if g := agentResolveKey(ro, k); g != "" {
			keys = append(keys, g)
		} else {
			keys = append(keys, k)
		}
	}
	tool := strings.TrimSpace(a.Tool)
	appProblemsMu.Lock()
	defer appProblemsMu.Unlock()
	loadAppProblems()
	for _, p := range appProblems {
		if p.State == appProblemOpen && strings.EqualFold(p.Summary, summary) && p.Tool == tool {
			p.More = append(p.More, fmt.Sprintf("%s, %s: sent %s; answer %s; expected %s",
				time.Now().Format(time.DateTime), a.client, a.Sent, a.Answer, a.Expected))
			saveAppProblems()
			return map[string]any{"id": p.ID, "state": p.State, "message": "Reported already; your report is added to it."}, nil
		}
	}
	appProblemCount++
	p := &TAppProblem{ID: fmt.Sprintf("a%d", appProblemCount), Summary: summary, Tool: tool,
		Sent: strings.TrimSpace(a.Sent), Answer: strings.TrimSpace(a.Answer), Expected: strings.TrimSpace(a.Expected),
		Context: strings.TrimSpace(a.Evidence), Keys: keys, Client: a.client, Version: AppVersion,
		Reported: time.Now(), State: appProblemOpen}
	appProblems = append(appProblems, p)
	saveAppProblems()
	return map[string]any{"id": p.ID, "state": p.State,
		"message": "Reported: the person sees it in the web UI's Dialogue tab, and a development session picks it up. Carry on with your task as well as you can meanwhile; bib_app_problems tells you when it is fixed."}, nil
}

func agentAppProblems(_ *TService, _ *sql.DB, a TAgentArgs) (any, error) {
	appProblemsMu.Lock()
	defer appProblemsMu.Unlock()
	loadAppProblems()
	out := []TAppProblem{}
	for i := len(appProblems) - 1; i >= 0 && len(out) < 200; i-- {
		if a.State == "" || appProblems[i].State == a.State {
			out = append(out, *appProblems[i])
		}
	}
	return map[string]any{"problems": out, "version": AppVersion}, nil
}

func agentAppProblem(_ *TService, _ *sql.DB, a TAgentArgs) (any, error) {
	state := strings.ToLower(strings.TrimSpace(a.State))
	if state != appProblemFixed && state != appProblemDeclined && state != appProblemOpen {
		return nil, fmt.Errorf("app_problem: give id and state: fixed (note: the version), declined (note: why) or open")
	}
	appProblemsMu.Lock()
	defer appProblemsMu.Unlock()
	loadAppProblems()
	for _, p := range appProblems {
		if p.ID == a.ID {
			p.State, p.Decided = state, time.Now()
			if n := strings.TrimSpace(a.Note); n != "" {
				p.Note = n
			}
			saveAppProblems()
			return map[string]any{"problem": *p}, nil
		}
	}
	return nil, fmt.Errorf("app_problem: no problem %q", a.ID)
}

// handleAppProblems lists the open problems and the recently settled ones (GET
// /api/appproblems), and settles one (POST /api/appproblems?id=…&state=…&note=…).
func (w *TWebUI) handleAppProblems(rw http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		res, err := agentAppProblem(nil, nil, TAgentArgs{ID: r.FormValue("id"), State: r.FormValue("state"), Note: r.FormValue("note")})
		if err != nil {
			http.Error(rw, err.Error(), http.StatusBadRequest)
			return
		}
		writeJSON(rw, res)
		return
	}
	appProblemsMu.Lock()
	loadAppProblems()
	open, settled := []TAppProblem{}, []TAppProblem{}
	for i := len(appProblems) - 1; i >= 0; i-- {
		switch p := appProblems[i]; {
		case p.State == appProblemOpen:
			open = append(open, *p)
		case len(settled) < 10:
			settled = append(settled, *p)
		}
	}
	appProblemsMu.Unlock()
	writeJSON(rw, map[string]any{"open": open, "settled": settled})
}
