/*
 *
 * Module:    bibdb_manager
 * Component:
 * - service
 *   - proposal_outcome_lukani
 *
 * A session that proposed something through Lukani hears the outcome by a Lukani message,
 * once the person decided (Erik, 2026-12-20), instead of asking bib_proposal or bib_wait: e.g.
 * that a new entry is in, with its key to cite. Lukani's package messages sends it, over the
 * connection of the library's tools; it wakes the session.
 *
 * Creator: Henderik A. Proper (e.proper@acm.org), Luxembourg, in collaboration with Claude.ai
 *
 * Version of: 20.12.2026
 *
 */

package main

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/erikproper/lukani/go/lukani/messages"
)

// proposalAfterCall gives the proposal of a call, in its result, its headline, and marks it,
// for a call through Lukani (caller), as one whose outcome goes to the caller.
func proposalAfterCall(result any, headline, caller string) {
	answer, ok := result.(map[string]any)
	if !ok {
		return
	}
	out, ok := answer["proposal"].(TProposal)
	headline = strings.TrimSpace(headline)
	if !ok || out.ID == "" || (caller == "" && headline == "") {
		return
	}
	proposalsMu.Lock()
	if p := findProposal(out.ID); p != nil {
		p.Headline, p.ReplyTo = headline, caller
		saveProposals()
		out.Headline, out.ReplyTo = headline, caller
		answer["proposal"] = out
	}
	proposalsMu.Unlock()
	if caller == "" {
		return
	}
	answer["message"] = fmt.Sprint(answer["message"]) + " You get a Lukani message with the outcome, once the person decided."
}

// proposalOutcomes sends the outcome of each decided proposal whose caller waits for it
// (proposalsMu held; it sends in the background).
func proposalOutcomes() {
	for _, p := range proposals {
		if p.ReplyTo == "" || p.Replied || p.State == proposalOpen || p.State == proposalApplying {
			continue
		}
		p.Replied = true
		receiver, conversation, text := p.ReplyTo, "bib manager proposal "+p.ID, proposalOutcomeText(p)
		go func() {
			if err := libraryOnLukani.send(receiver, conversation, text); err != nil {
				fmt.Fprintf(os.Stderr, "%s  the outcome of a proposal not sent to %s: %v\n", time.Now().Format(time.DateTime), receiver, err)
			}
		}()
	}
}

// proposalOutcomeText is what the session hears of p.
func proposalOutcomeText(p *TProposal) string {
	name := p.Headline
	if name == "" {
		name = cutText(p.Reason)
	}
	text := fmt.Sprintf("From the bib manager: your proposal %s (%s) is %s.", p.ID, name, p.State)
	if p.Message != "" {
		text += " " + p.Message
	}
	if p.New != nil && p.New.Key != "" && p.State == proposalApplied {
		text += " The new entry is " + p.New.Key
		if alias := entryPreferredAlias(p.New.Key); alias != "" {
			text += ", to cite as " + alias
		}
		text += "."
	}
	var rejected, notApplied []string
	for _, row := range p.Rows {
		what := strings.TrimSpace(row.Key + " " + row.Field)
		switch {
		case row.Decision == "rejected" && p.State != proposalRejected:
			rejected = append(rejected, what)
		case row.Outcome == "not applied":
			notApplied = append(notApplied, what)
		}
	}
	if len(rejected) > 0 {
		text += " Rejected: " + strings.Join(rejected, ", ") + "."
	}
	if len(notApplied) > 0 {
		text += " Not applied: " + strings.Join(notApplied, ", ") + "."
	}
	return text + " Details: bib_proposal with id " + p.ID + "."
}

// entryPreferredAlias is key's preferred alias, or "".
func entryPreferredAlias(key string) (alias string) {
	if ro, err := openReadOnly(); err == nil {
		ro.QueryRow(`SELECT value FROM bib_entries WHERE entry_key = ? AND field = ?`, key, PreferredAliasField).Scan(&alias) //nolint:errcheck
		ro.Close()
	}
	return alias
}

// send sends a session a message, over the connection of the library's tools.
func (o *TLibraryOnLukani) send(receiver, conversation, text string) error {
	if o == nil {
		return fmt.Errorf("the library is not on Lukani here")
	}
	o.mu.Lock()
	bus := o.bus
	o.mu.Unlock()
	if bus == nil {
		return fmt.Errorf("not connected to Lukani")
	}
	return messages.Send(bus, receiver, conversation, text)
}
