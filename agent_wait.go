/*
 *
 * Module:    bibdb_manager
 * Component:
 * - service
 *   - agent_wait
 *
 * Waiting for the person (Erik, 2026-12-01: after answering in the Dialogue tab he had to
 * tell ChatGPT "continue": a click in the web UI cannot start an agent's turn). The agent
 * call "wait" (MCP tool bib_wait) returns once nothing waits for the person any more: no
 * job has an open question, and the proposal named (if any) is no longer open or being
 * applied; or when its time is up (then the agent may call it again). The agent calls it
 * right after something asks, and carries on in the same turn.
 *
 * Creator: Henderik A. Proper (e.proper@acm.org), Luxembourg, in collaboration with Claude.ai
 *
 * Version of: 01.12.2026
 *
 */

package main

import (
	"database/sql"
	"time"
)

const (
	agentWaitDefault = 300 * time.Second
	agentWaitMax     = 600 * time.Second
	agentWaitPoll    = time.Second
	agentWaitSettle  = 3 * time.Second // a job may ask its next question just after an answer
)

// agentOpenQuestions are the running jobs' open questions.
func agentOpenQuestions() []map[string]any {
	var out []map[string]any
	for _, j := range agentJobList(true) {
		if j["question"] != nil {
			out = append(out, j)
		}
	}
	return out
}

// agentProposalState is proposal id's state ("" when there is none).
func agentProposalState(id string) (string, *TProposal) {
	proposalsMu.Lock()
	defer proposalsMu.Unlock()
	loadProposals()
	p := findProposal(id)
	if p == nil {
		return "", nil
	}
	copied := *p
	return p.State, &copied
}

func agentWait(_ *TService, _ *sql.DB, a TAgentArgs) (any, error) {
	limit := agentWaitDefault
	if a.Seconds > 0 {
		limit = min(time.Duration(a.Seconds)*time.Second, agentWaitMax)
	}
	pending := func() bool {
		if len(agentOpenQuestions()) > 0 {
			return true
		}
		if a.ID != "" {
			if st, _ := agentProposalState(a.ID); st == proposalOpen || st == proposalApplying {
				return true
			}
		}
		return false
	}
	started := time.Now()
	waited := false
	var clearSince time.Time
	for time.Since(started) < limit {
		if pending() {
			waited, clearSince = true, time.Time{}
		} else {
			if !waited { // nothing to wait for from the start
				break
			}
			if clearSince.IsZero() {
				clearSince = time.Now()
			}
			if time.Since(clearSince) >= agentWaitSettle {
				break
			}
		}
		time.Sleep(agentWaitPoll)
	}
	out := map[string]any{"waited_seconds": int(time.Since(started).Seconds())}
	questions := agentOpenQuestions()
	if len(questions) > 0 {
		out["questions"] = questions
	}
	if a.ID != "" {
		if _, p := agentProposalState(a.ID); p != nil {
			out["proposal"] = *p
		}
	}
	switch {
	case !waited:
		out["status"] = "nothing waits for the person"
	case pending():
		out["status"] = "still waiting: time is up; call bib_wait again (or carry on with other work)"
	default:
		out["status"] = "answered: carry on"
	}
	return out, nil
}
