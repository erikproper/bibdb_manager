/*
 *
 * Module:    bibdb_manager
 * Component:
 * - service
 *   - agent_propose_alias
 *
 * A session proposes that a key alias names another entry (claude-code-ise, Erik
 * 2026-12-20): royce1970managing named the 1987 reprint, and is to name Royce's 1970
 * original, added as a new entry. The person reviews it in the Dialogue tab; it is applied
 * with -move_alias (move_alias.go). Papers that cite the alias keep their entry: their
 * .keys file holds its global key.
 *
 * Creator: Henderik A. Proper (e.proper@acm.org), Luxembourg, in collaboration with Claude.ai
 *
 * Version of: 21.12.2026
 *
 */

package main

import (
	"database/sql"
	"fmt"
	"strings"
)

const proposalAliasField = "alias"

// TProposalAlias makes a proposal one about an alias: Alias is to name To (from From).
type TProposalAlias struct {
	Alias     string `json:"alias"`
	From      string `json:"from,omitempty"` // the entry it names now ("": none)
	To        string `json:"to"`
	Preferred bool   `json:"preferred,omitempty"` // also To's preferred alias
}

// aliasOwner is the entry that alias names as a key alias, or "".
func aliasOwner(ro *sql.DB, alias string) string {
	var k string
	if ro.QueryRow(`SELECT key FROM key_aliases WHERE alias = ?`, alias).Scan(&k) != nil {
		return ""
	}
	return agentResolveKey(ro, k)
}

// agentProposeAlias proposes that a.Alias names entry a.Key, and with a.Preferred is its
// preferred alias.
func agentProposeAlias(s *TService, ro *sql.DB, a TAgentArgs) (any, error) {
	alias := strings.TrimSpace(a.Alias)
	if strings.TrimSpace(a.Reason) == "" || alias == "" {
		return nil, fmt.Errorf("propose_alias: give the alias, the entry (key) and a reason")
	}
	to := agentResolveKey(ro, a.Key)
	if to == "" {
		return nil, fmt.Errorf("propose_alias: no entry %q", a.Key)
	}
	var old string
	if ro.QueryRow(`SELECT key FROM old_keys WHERE alias = ?`, alias).Scan(&old) == nil {
		return nil, fmt.Errorf("propose_alias: %s is an old key of %s, of an entry merged into it: it is not moved", alias, agentResolveKey(ro, old))
	}
	if a.Preferred && !validPreferredKeyAlias.MatchString(alias) {
		return nil, fmt.Errorf("propose_alias: %s is no preferred alias: lower case, a name, a year, then a word, as gordijn2002e3value", alias)
	}
	field := func(key, f string) (v string) {
		ro.QueryRow(`SELECT value FROM bib_entries WHERE entry_key = ? AND field = ?`, key, f).Scan(&v) //nolint:errcheck
		return v
	}
	from := aliasOwner(ro, alias)
	if from != "" && from != to && field(from, PreferredAliasField) == alias {
		return nil, fmt.Errorf("propose_alias: %s is the preferred alias of %s: propose another one for it first (bib_propose, field %s)", alias, from, PreferredAliasField)
	}
	if from == to && (!a.Preferred || field(to, PreferredAliasField) == alias) {
		return map[string]any{"proposal": nil, "message": "Nothing to propose: " + alias + " names " + to + " already."}, nil
	}
	oldText, newText := "", alias+" names "+to
	if from != "" {
		oldText = alias + " names " + from + ": " + field(from, "title") + " (" + field(from, "year") + ")"
	}
	if a.Preferred {
		newText += ", as its preferred alias"
	}
	p := &TProposal{Client: a.client, Reason: strings.TrimSpace(a.Reason), Evidence: strings.TrimSpace(a.Evidence),
		State: proposalOpen, Alias: &TProposalAlias{Alias: alias, From: from, To: to, Preferred: a.Preferred},
		Rows: []TProposalRow{{Asked: a.Key, Key: to, Title: field(to, "title") + " (" + field(to, "year") + ")",
			Field: proposalAliasField, Old: oldText, New: newText}}}
	return proposalAnswer(s, a, storeProposal(p), "the person reviews it in the web UI's Dialogue tab; papers that cite the alias keep their entry"), nil
}

// aliasSave makes the save that applies an alias proposal (its one row).
func aliasSave(p *TProposal, chosen []TProposalRow, chosenAt []int) *TWebSave {
	al := p.Alias
	cmd := []string{"-move_alias", al.Alias, al.To}
	if al.Preferred {
		cmd = append(cmd, "preferred")
	}
	return proposalCommandsSave(p, [][]string{cmd}, false, chosen, chosenAt, func(ro *sql.DB, row TProposalRow) (bool, string) {
		owner := aliasOwner(ro, al.Alias)
		return owner == al.To, al.Alias + " names " + owner
	})
}
