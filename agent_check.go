/*
 *
 * Module:    BibTeX Library Manager
 * Package:   Main
 * Component: Agent interface: the checks of an entry
 *
 * The agent call "check" (v30.447): the checks of an entry, as the Check button of its
 * pop-up runs them (-fix_entries), with their questions in the Dialogue tab; the
 * double-entry check among them (a merge, Erik decides). For a plugin whose person has just
 * linked an item to the entry in its dialogue (zotero_sync), as bib.sync's harvest checks an
 * entry it merged into (Erik, 2026-12-23: "as usual, also implicitly trigger the
 * de-double"). The call waits until the service is free, and then until the checks end, so
 * that the plugin's next question does not come while they ask.
 *
 * Not on Lukani and not an MCP tool: it puts questions to the person, which a session of an
 * LLM does not start (LLMs propose, humans decide; Erik, 2026-12-23).
 *
 * Creator: Henderik A. Proper (e.proper@acm.org), Luxembourg, in collaboration with Claude.ai
 *
 */

package main

import (
	"database/sql"
	"fmt"
	"time"
)

// agentNotTools are the calls that are no MCP tool (nor on Lukani): only a plugin or a
// terminal makes them (-agent).
var agentNotTools = map[string]bool{"check": true}

const (
	agentCheckFreeWait = 10 * time.Minute // at most this long until the service is free
	agentCheckPoll     = time.Second
)

func agentCheck(s *TService, ro *sql.DB, a TAgentArgs) (any, error) {
	key := agentResolveKey(ro, a.Key)
	if key == "" {
		return nil, fmt.Errorf("no entry %q", a.Key)
	}
	if s == nil {
		return nil, fmt.Errorf("check: the service does not run")
	}
	ended := make(chan int, 1)
	title := "Check entry " + key
	started := time.Now()
	for {
		err := s.runActionsJobFor(title, [][]string{{"-fix_entries", key}}, false, func(code int, _ *TJob) { ended <- code })
		if err == nil {
			break
		}
		if time.Since(started) > agentCheckFreeWait {
			return nil, fmt.Errorf("check: %w", err)
		}
		time.Sleep(agentCheckPoll)
	}
	s.mu.Lock()
	job := s.job
	s.mu.Unlock()
	id := ""
	if job != nil {
		job.setFrom("agent: " + a.client)
		id = job.id
	}
	code := <-ended
	out := map[string]any{"job": id, "exit": code, "key": key}
	if now := agentResolveKey(ro, key); now != "" && now != key {
		out["key"], out["merged_from"] = now, key // merged into another entry
	}
	return out, nil
}
