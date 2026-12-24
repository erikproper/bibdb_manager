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
var agentNotTools = map[string]bool{"check": true, "harvest": true, "offer_pdf": true}

const (
	agentCheckFreeWait = 10 * time.Minute // at most this long until the service is free
	agentCheckPoll     = time.Second
)

func agentCheck(s *TService, ro *sql.DB, a TAgentArgs) (any, error) {
	key := agentResolveKey(ro, a.Key)
	if key == "" {
		return nil, fmt.Errorf("no entry %q", a.Key)
	}
	id, code, stopped, err := agentRunAndWait(s, "Check entry "+key, []string{"-fix_entries", key}, a.client)
	if err != nil {
		return nil, fmt.Errorf("check: %w", err)
	}
	out := map[string]any{"job": id, "exit": code, "key": key}
	if stopped {
		out["stopped"] = true
	}
	if now := agentResolveKey(ro, key); now != "" && now != key {
		out["key"], out["merged_from"] = now, key // merged into another entry
	}
	return out, nil
}

// agentRunAndWait runs a command as an actions job, with its questions in the Dialogue tab,
// once the service is free (waiting at most agentCheckFreeWait), and waits until it ends:
// its job's id and exit code, and whether the person stopped it (an interrupted job can end
// with 0: what it did so far is saved).
func agentRunAndWait(s *TService, title string, args []string, client string) (string, int, bool, error) {
	if s == nil {
		return "", 0, false, fmt.Errorf("the service does not run")
	}
	ended := make(chan int, 1)
	started := time.Now()
	for {
		err := s.runActionsJobFor(title, [][]string{args}, false, func(code int, _ *TJob) { ended <- code })
		if err == nil {
			break
		}
		if time.Since(started) > agentCheckFreeWait {
			return "", 0, false, err
		}
		time.Sleep(agentCheckPoll)
	}
	s.mu.Lock()
	job := s.job
	s.mu.Unlock()
	id := ""
	if job != nil {
		job.setFrom(clientSource(client))
		id = job.id
	}
	code := <-ended
	stopped := false
	if job != nil {
		job.mu.Lock()
		stopped = job.stopping || job.state == jobStopped
		job.mu.Unlock()
	}
	return id, code, stopped, nil
}
