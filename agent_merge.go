/*
 *
 * Module:    bibdb_manager
 * Component:
 * - service
 *   - agent_merge
 *
 * Merges proposed by an agent (Erik, 2026-12-01: a duplicate an agent reported could not be
 * fixed by one, so "Ask Claude to fix it" did nothing). The agent call "propose_merge" (MCP
 * tool bib_propose_merge) proposes that one entry is merged into another (the one to keep):
 * a proposal like any other (Dialogue tab, or at once with -yes), with one row. Applying
 * runs -merge_entries <other> <keep> as the Dialogue tab's job, which asks where the two
 * differ; the proposal is applied once the other entry is a key of the kept one.
 *
 * Creator: Henderik A. Proper (e.proper@acm.org), Luxembourg, in collaboration with Claude.ai
 *
 * Version of: 01.12.2026
 *
 */

package main

import (
	"database/sql"
	"fmt"
	"os"
	"strings"
	"time"
)

// proposalMergeField is the field of a merge proposal's row: its key merged into New.
const proposalMergeField = "merged into"

// TProposalMerge is what makes a proposal a merge.
type TProposalMerge struct {
	Keep  string `json:"keep"`
	Other string `json:"other"`
}

func agentProposeMerge(s *TService, ro *sql.DB, a TAgentArgs) (any, error) {
	if strings.TrimSpace(a.Reason) == "" {
		return nil, fmt.Errorf("propose_merge: give a reason (why they are one publication)")
	}
	if len(a.Keys) != 2 {
		return nil, fmt.Errorf("propose_merge: give keys: [the entry to keep, the entry to merge into it]")
	}
	keep, other := agentResolveKey(ro, a.Keys[0]), agentResolveKey(ro, a.Keys[1])
	switch {
	case keep == "":
		return nil, fmt.Errorf("propose_merge: no entry %q", a.Keys[0])
	case other == "":
		return nil, fmt.Errorf("propose_merge: no entry %q", a.Keys[1])
	case keep == other:
		return map[string]any{"proposal": nil, "message": "Nothing to merge: " + a.Keys[0] + " and " + a.Keys[1] + " are one entry already (" + keep + ")."}, nil
	}
	var title string
	ro.QueryRow(`SELECT value FROM bib_entries WHERE entry_key = ? AND field = 'title'`, other).Scan(&title) //nolint:errcheck
	p := &TProposal{Client: a.client, Reason: strings.TrimSpace(a.Reason), Evidence: strings.TrimSpace(a.Evidence),
		State: proposalOpen, Merge: &TProposalMerge{Keep: keep, Other: other},
		Rows: []TProposalRow{{Asked: a.Keys[1], Key: other, Field: proposalMergeField, Old: other, New: keep, Title: title}}}
	out := storeProposal(p)
	answer := map[string]any{"proposal": out,
		"message": "Proposed: the person reviews the merge in the web UI's Dialogue tab; merging asks there where the entries differ. Ask bib_proposal (or bib_wait) for its outcome."}
	if s != nil && s.web != nil {
		answer["review"] = s.web.URL() + "#dialogue"
		if a.yes {
			answer["message"] = proposalApplyAtOnce(s, out) + " The merge may ask the person in the Dialogue tab: call bib_wait with this proposal's id."
		}
	}
	return answer, nil
}

// agentMergedInto is the entry key now stands for ("" when there is none).
func agentMergedInto(key string) string {
	ro, err := openReadOnly()
	if err != nil {
		return ""
	}
	defer ro.Close()
	return agentResolveKey(ro, key)
}

// mergeSave makes the save that applies a merge proposal: the Dialogue tab's job, which
// may ask.
func mergeSave(p *TProposal) *TWebSave {
	cwd, _ := os.Getwd()
	keep, other := p.Merge.Keep, p.Merge.Other
	v := &TWebSave{cmds: [][]string{{"-merge_entries", other, keep}}, dir: cwd, out: &collectSink{}, asks: true,
		from: clientSource(p.Client) + ", proposal " + p.ID}
	v.outcome = func(codes []int) (bool, string) {
		into := agentMergedInto(other)
		ok := into != "" && into == agentMergedInto(keep)
		proposalsMu.Lock()
		defer proposalsMu.Unlock()
		p.Decided = time.Now()
		row := &p.Rows[0]
		row.Decision, row.Value = "accepted", keep
		if ok {
			p.State, row.Stored, row.Outcome = proposalApplied, into, "applied"
			p.Message = fmt.Sprintf("Merged: %s is now a key of %s.", other, into)
		} else {
			p.State, row.Outcome = proposalFailed, "not applied"
			p.Message = "Not merged (declined, or stopped): see the task's report in the Activity tab."
		}
		saveProposals()
		return ok, p.Message
	}
	return v
}
