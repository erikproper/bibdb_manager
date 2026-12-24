/*
 *
 * Module:    bibdb_manager
 * Component:
 * - service
 *   - agent_propose_people
 *
 * Two more kinds of proposal from AI sessions (Erik, 2026-12-20: fixes found while working
 * on slides, proposed through Lukani):
 * - "propose_contributor" (bib_propose_contributor): contributors that are one person
 *   ("Boehm, B. W." and "Boehm, Barry W."), merged into the first, and/or a better name for
 *   it. A row per contributor to merge, and one for the name. Applying runs
 *   -merge_contributors and -rename_contributor, as the Merge tab and the author's page do.
 * - "propose_relation" (bib_propose_relation): two entries that are versions of one work
 *   (a reprint of an original, a preprint of a paper; entry_relations.go). One row: the kind,
 *   which the person can change. Applying runs -relate.
 *
 * Like every proposal, nothing changes until the person applies it in the Dialogue tab.
 *
 * Creator: Henderik A. Proper (e.proper@acm.org), Luxembourg, in collaboration with Claude.ai
 *
 * Version of: 20.12.2026
 *
 */

package main

import (
	"database/sql"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"
)

const (
	proposalContributorMerge = "merged into"
	proposalContributorName  = "name"
	proposalRelationField    = "relation"
)

// TProposalContributor makes a proposal one about contributors: Keep, and what it is to become.
type TProposalContributor struct {
	Keep string `json:"keep"` // the contributor id kept
}

// TProposalRelation makes a proposal one about a relation: Key1 is a Kind of Key2.
type TProposalRelation struct {
	Key1 string `json:"key1"`
	Key2 string `json:"key2"`
}

// --- contributors ---

// agentResolveContributor is the contributor that given stands for (an id, a merged id, or a
// name form that only one has), with its name; an error says why there is none.
func agentResolveContributor(ro *sql.DB, given string) (id, name string, err error) {
	given = strings.TrimSpace(given)
	for range 10 { // a merged id: to the one it went into
		var into string
		if ro.QueryRow(`SELECT canonical_id FROM contributor_id_oldies WHERE absorbed_id = ?`, given).Scan(&into) != nil || into == "" {
			break
		}
		given = into
	}
	if ro.QueryRow(`SELECT id, name FROM contributors WHERE id = ?`, given).Scan(&id, &name) == nil {
		return id, name, nil
	}
	rows, err := ro.Query(`SELECT id FROM contributors WHERE name = ?1 UNION SELECT id FROM contributor_names WHERE name = ?1`, given)
	if err != nil {
		return "", "", err
	}
	var ids []string
	for rows.Next() {
		var one string
		if rows.Scan(&one) == nil {
			ids = append(ids, one)
		}
	}
	rows.Close()
	switch len(ids) {
	case 0:
		return "", "", fmt.Errorf("no contributor %q: give an id or a name form as bib_author gives it", given)
	case 1:
		ro.QueryRow(`SELECT name FROM contributors WHERE id = ?`, ids[0]).Scan(&name) //nolint:errcheck
		return ids[0], name, nil
	}
	return "", "", fmt.Errorf("%q is a name of more than one contributor (%s): give their ids", given, strings.Join(ids, ", "))
}

// agentProposeContributor proposes that a.Contributors are one person, kept as the first,
// and/or a better name (a.Name) for it.
func agentProposeContributor(s *TService, ro *sql.DB, a TAgentArgs) (any, error) {
	if strings.TrimSpace(a.Reason) == "" {
		return nil, fmt.Errorf("propose_contributor: give a reason")
	}
	name := strings.TrimSpace(a.Name)
	if len(a.Contributors) == 0 || len(a.Contributors) == 1 && name == "" {
		return nil, fmt.Errorf("propose_contributor: give the contributors that are one person (the one to keep first), and/or the name for the first")
	}
	var ids, names []string
	for _, given := range a.Contributors {
		id, current, err := agentResolveContributor(ro, given)
		if err != nil {
			return nil, fmt.Errorf("propose_contributor: %w", err)
		}
		if !slices.Contains(ids, id) {
			ids, names = append(ids, id), append(names, current)
		}
	}
	p := &TProposal{Client: a.client, Reason: strings.TrimSpace(a.Reason), Evidence: strings.TrimSpace(a.Evidence),
		State: proposalOpen, Contributor: &TProposalContributor{Keep: ids[0]}}
	for i := 1; i < len(ids); i++ {
		p.Rows = append(p.Rows, TProposalRow{Asked: a.Contributors[min(i, len(a.Contributors)-1)], Key: ids[i], Title: names[i],
			Field: proposalContributorMerge, Old: names[i], New: names[0] + " (" + ids[0] + ")"})
	}
	if name != "" && name != names[0] {
		p.Rows = append(p.Rows, TProposalRow{Asked: a.Contributors[0], Key: ids[0], Title: names[0], Field: proposalContributorName, Old: names[0], New: name})
	}
	if len(p.Rows) == 0 {
		return map[string]any{"proposal": nil, "message": "Nothing to propose: these are one contributor already, with this name (" + ids[0] + ")."}, nil
	}
	return proposalAnswer(s, a, storeProposal(p), "the person reviews it in the web UI's Dialogue tab; a merge may ask there where the two differ"), nil
}

// contributorSave makes the save that applies the accepted rows of a contributor proposal.
func contributorSave(p *TProposal, chosen []TProposalRow, chosenAt []int) *TWebSave {
	keep := p.Contributor.Keep
	var merge []string
	name := ""
	for _, row := range chosen {
		if row.Field == proposalContributorMerge {
			merge = append(merge, row.Key)
		} else {
			name = strings.TrimSpace(row.Value)
		}
	}
	var cmds [][]string
	if len(merge) > 0 {
		cmds = append(cmds, append(append([]string{"-merge_contributors"}, merge...), keep))
	}
	if name != "" {
		cmds = append(cmds, []string{"-rename_contributor", keep, name})
	}
	return proposalCommandsSave(p, cmds, len(merge) > 0, chosen, chosenAt, func(ro *sql.DB, row TProposalRow) (bool, string) {
		if row.Field == proposalContributorMerge {
			id, _, err := agentResolveContributor(ro, row.Key)
			return err == nil && id == keep, id
		}
		var now string
		ro.QueryRow(`SELECT name FROM contributors WHERE id = ?`, keep).Scan(&now) //nolint:errcheck
		return now != row.Old, now
	})
}

// --- relations ---

// agentProposeRelation proposes that a.Keys[0] is a a.Kind of a.Keys[1].
func agentProposeRelation(s *TService, ro *sql.DB, a TAgentArgs) (any, error) {
	if strings.TrimSpace(a.Reason) == "" {
		return nil, fmt.Errorf("propose_relation: give a reason")
	}
	if len(a.Keys) != 2 {
		return nil, fmt.Errorf("propose_relation: give keys: [the entry that is the kind's first, the other]")
	}
	kind := strings.TrimSpace(a.Kind)
	var kinds []string
	for _, k := range relationKinds(ro) {
		kinds = append(kinds, fmt.Sprintf("%s (the first is a %s of the second, its %s)", k.Kind, k.First, k.Second))
		if k.Kind == kind {
			kinds = nil
			break
		}
	}
	if kinds != nil {
		return nil, fmt.Errorf("propose_relation: kind %q unknown; the kinds: %s", kind, strings.Join(kinds, "; "))
	}
	key1, key2 := agentResolveKey(ro, a.Keys[0]), agentResolveKey(ro, a.Keys[1])
	switch {
	case key1 == "":
		return nil, fmt.Errorf("propose_relation: no entry %q", a.Keys[0])
	case key2 == "":
		return nil, fmt.Errorf("propose_relation: no entry %q", a.Keys[1])
	case key1 == key2:
		return nil, fmt.Errorf("propose_relation: %s and %s are one entry", a.Keys[0], a.Keys[1])
	}
	now := relationBetween(ro, key1, key2)
	if now == kind {
		return map[string]any{"proposal": nil, "message": "Nothing to propose: the library has this relation already."}, nil
	}
	title := func(key string) (t string) {
		ro.QueryRow(`SELECT value FROM bib_entries WHERE entry_key = ? AND field = 'title'`, key).Scan(&t) //nolint:errcheck
		return t
	}
	p := &TProposal{Client: a.client, Reason: strings.TrimSpace(a.Reason), Evidence: strings.TrimSpace(a.Evidence),
		State: proposalOpen, Relation: &TProposalRelation{Key1: key1, Key2: key2},
		Rows: []TProposalRow{{Asked: a.Keys[0], Key: key1, Field: proposalRelationField, Old: now, New: kind,
			Title: title(key1) + " — of " + key2 + ": " + title(key2)}}}
	return proposalAnswer(s, a, storeProposal(p), "the person reviews it in the web UI's Dialogue tab"), nil
}

// relationBetween is the kind of the relation in which key1 is the first and key2 the
// second, or "" (one the other way round: "<kind> (the other way round)").
func relationBetween(ro *sql.DB, key1, key2 string) string {
	var kind string
	if ro.QueryRow(`SELECT kind FROM entry_relations WHERE key1 = ? AND key2 = ?`, key1, key2).Scan(&kind) == nil {
		return kind
	}
	if ro.QueryRow(`SELECT kind FROM entry_relations WHERE key1 = ? AND key2 = ?`, key2, key1).Scan(&kind) == nil {
		return kind + " (the other way round)"
	}
	return ""
}

// relationSave makes the save that applies a relation proposal (its one row).
func relationSave(p *TProposal, chosen []TProposalRow, chosenAt []int) *TWebSave {
	r := p.Relation
	return proposalCommandsSave(p, [][]string{{"-relate", r.Key1, r.Key2, strings.TrimSpace(chosen[0].Value)}}, false, chosen, chosenAt,
		func(ro *sql.DB, row TProposalRow) (bool, string) {
			now := relationBetween(ro, r.Key1, r.Key2)
			return now == strings.TrimSpace(row.Value) || row.Value == "none" && now == "", now
		})
}

// --- shared ---

// proposalAnswer is the answer to a proposing call; with -yes it is applied at once.
func proposalAnswer(s *TService, a TAgentArgs, out TProposal, review string) map[string]any {
	answer := map[string]any{"proposal": out, "message": "Proposed: " + review + "; nothing changes until then. Ask bib_proposal (or bib_wait) for the outcome."}
	if s != nil && s.web != nil {
		answer["review"] = s.web.URL() + "#dialogue"
		if a.yes {
			answer["message"] = proposalApplyAtOnce(s, out)
		}
	}
	return answer
}

// proposalCommandsSave makes the save that runs cmds for the chosen rows of p; done tells for
// a row whether the library has it now, and what it holds.
func proposalCommandsSave(p *TProposal, cmds [][]string, asks bool, chosen []TProposalRow, chosenAt []int, done func(*sql.DB, TProposalRow) (bool, string)) *TWebSave {
	cwd, _ := os.Getwd()
	v := &TWebSave{cmds: cmds, dir: cwd, out: &collectSink{}, asks: asks, from: clientSource(p.Client) + ", proposal " + p.ID}
	v.outcome = func(codes []int) (bool, string) {
		ok, stored := make([]bool, len(chosen)), make([]string, len(chosen))
		if ro, err := openReadOnly(); err == nil {
			for n, row := range chosen {
				ok[n], stored[n] = done(ro, row)
			}
			ro.Close()
		}
		proposalsMu.Lock()
		defer proposalsMu.Unlock()
		p.Decided = time.Now()
		for i := range p.Rows {
			p.Rows[i].Decision = "rejected"
		}
		applied := 0
		for n, i := range chosenAt {
			row := &p.Rows[i]
			row.Decision, row.Value, row.Stored = "accepted", chosen[n].Value, stored[n]
			if row.Outcome = "not applied"; ok[n] {
				row.Outcome = "applied"
				applied++
			}
		}
		switch {
		case applied == len(chosen):
			p.State, p.Message = proposalApplied, fmt.Sprintf("Applied: %d change%s.", applied, map[bool]string{true: "", false: "s"}[applied == 1])
		case applied > 0:
			p.State, p.Message = proposalApplied, fmt.Sprintf("Applied in part: %d of %d; see the task's report in the Activity tab.", applied, len(chosen))
		default:
			p.State, p.Message = proposalFailed, "Not applied (declined, or stopped): see the task's report in the Activity tab."
		}
		saveProposals()
		return applied > 0, p.Message
	}
	return v
}

// peopleProposalFoundApplied tells whether the library holds what a contributor or relation
// proposal proposes, for one the service stopped applying.
func peopleProposalFoundApplied(ro *sql.DB, p *TProposal) bool {
	for _, row := range p.Rows {
		switch {
		case p.Alias != nil:
			if aliasOwner(ro, p.Alias.Alias) != p.Alias.To {
				return false
			}
		case p.Relation != nil:
			if relationBetween(ro, p.Relation.Key1, p.Relation.Key2) != row.New {
				return false
			}
		case row.Field == proposalContributorMerge:
			if id, _, err := agentResolveContributor(ro, row.Key); err != nil || id != p.Contributor.Keep {
				return false
			}
		default:
			var now string
			if ro.QueryRow(`SELECT name FROM contributors WHERE id = ?`, p.Contributor.Keep).Scan(&now); now == row.Old {
				return false
			}
		}
	}
	for i := range p.Rows {
		p.Rows[i].Decision, p.Rows[i].Value, p.Rows[i].Outcome = "accepted", p.Rows[i].New, "applied"
	}
	return true
}

// joinSideBySide makes the lists side by side of a call through Lukani (change_keys,
// change_fields, change_values; field_names, field_values) the changes and fields that the
// calls take.
func (a *TAgentArgs) joinSideBySide() error {
	if n := len(a.ChangeKeys); n > 0 || len(a.ChangeFields) > 0 || len(a.ChangeValues) > 0 {
		if len(a.ChangeFields) != n || len(a.ChangeValues) != n {
			return fmt.Errorf("change_keys, change_fields and change_values must be as long, one item per change: %d, %d, %d", n, len(a.ChangeFields), len(a.ChangeValues))
		}
		for i := range n {
			a.Changes = append(a.Changes, TProposalChange{Key: a.ChangeKeys[i], Field: a.ChangeFields[i], Value: a.ChangeValues[i]})
		}
	}
	if n := len(a.FieldNames); n > 0 || len(a.FieldValues) > 0 {
		if len(a.FieldValues) != n {
			return fmt.Errorf("field_names and field_values must be as long, one item per field: %d, %d", n, len(a.FieldValues))
		}
		if a.Fields == nil {
			a.Fields = map[string]string{}
		}
		for i := range n {
			a.Fields[a.FieldNames[i]] = a.FieldValues[i]
		}
	}
	return nil
}
