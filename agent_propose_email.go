/*
 *
 * Module:    bibdb_manager
 * Component:
 * - service
 *   - agent_propose_email
 *
 * An AI session proposes an e-mail about entries (agent call "propose_email", MCP tool
 * bib_propose_email; Erik, 2026-12-17). It waits as a proposal (agent_proposals.go); in the
 * Dialogue tab the person changes it as needed, and saves it as a draft in the own mailbox
 * (mail_draft.go), or rejects it. Nothing is sent, and nothing reaches the mailbox without
 * the person: -yes does not count here.
 *
 * The proposal has no rows. What the person saved is kept in it, for the agent to read.
 *
 * Creator: Henderik A. Proper (e.proper@acm.org), Luxembourg, in collaboration with Claude.ai
 *
 * Version of: 17.12.2026
 *
 */

package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/mail"
	"os"
	"slices"
	"strings"
	"time"
)

const (
	emailTextMax     = 100_000 // characters
	emailEntriesMax  = 100
	emailInterrupted = "The service stopped while the draft was being made: it may be in your mailbox already. Saving again replaces it there."
)

// TProposalEmail is an e-mail that an agent proposes, or that the person made of it.
type TProposalEmail struct {
	To        string   `json:"to"`
	Subject   string   `json:"subject"`
	Text      string   `json:"text"`
	Keys      []string `json:"keys"`
	BibInText bool     `json:"bib_in_text"`
	BibFile   bool     `json:"bib_file"`
	PDFs      bool     `json:"pdfs"`
	Identity  string   `json:"identity,omitempty"` // the label of who it is from; empty: the usual one
	Signed    bool     `json:"signed"`
}

// agentProposeEmail proposes an e-mail about the entries a.Keys.
func agentProposeEmail(s *TService, ro *sql.DB, a TAgentArgs) (any, error) {
	email := &TProposalEmail{To: strings.TrimSpace(a.Recipients), Subject: strings.TrimSpace(a.Subject), Text: strings.TrimSpace(a.Text),
		BibInText: a.BibInText, BibFile: a.BibFile, PDFs: a.AttachPDFs, Identity: strings.TrimSpace(a.Identity), Signed: true}
	reason := strings.TrimSpace(a.Reason)
	switch {
	case reason == "":
		return nil, fmt.Errorf("propose_email: give a reason: what the e-mail is for")
	case email.Subject == "" || email.Text == "":
		return nil, fmt.Errorf("propose_email: give a subject and a text")
	case len([]rune(email.Text)) > emailTextMax:
		return nil, fmt.Errorf("propose_email: the text can have at most %d characters", emailTextMax)
	case len(a.Keys) == 0:
		return nil, fmt.Errorf("propose_email: give the entries that the e-mail is about")
	case len(a.Keys) > emailEntriesMax:
		return nil, fmt.Errorf("propose_email: at most %d entries", emailEntriesMax)
	}
	if email.To != "" {
		if _, err := mail.ParseAddressList(email.To); err != nil {
			return nil, fmt.Errorf("propose_email: recipients is not a list of e-mail addresses, with commas between them (%v)", err)
		}
	}
	for _, asked := range a.Keys {
		key := agentResolveKey(ro, asked)
		if key == "" {
			return nil, fmt.Errorf("propose_email: no entry %q in the library", asked)
		}
		if !slices.Contains(email.Keys, key) {
			email.Keys = append(email.Keys, key)
		}
	}
	if email.Identity != "" {
		var labels []string
		for _, identity := range mailIdentities(agentAccess().MailThroughLukani) {
			labels = append(labels, identity.Label)
		}
		if len(labels) > 0 && !slices.Contains(labels, email.Identity) {
			return nil, fmt.Errorf("propose_email: no identity %q; there are: %s", email.Identity, strings.Join(labels, ", "))
		}
	}
	answer := map[string]any{
		"proposal": storeProposal(&TProposal{Client: a.client, Reason: reason, Evidence: strings.TrimSpace(a.Evidence),
			State: proposalOpen, Email: email, Rows: []TProposalRow{}}),
		"message": "Proposed: the person looks at the e-mail in the web UI's Dialogue tab, changes it as needed, and saves it as a draft in the own mailbox, or rejects it. Nothing is in the mailbox until then, and nothing is sent. Ask bib_proposal (or bib_wait) for the outcome."}
	if s != nil && s.web != nil {
		answer["review"] = s.web.URL() + "#dialogue"
	}
	return answer, nil
}

// followMergedEmail has the e-mail name the entries that its own were merged into; it tells
// whether that changed anything (proposalsMu held).
func followMergedEmail(ro *sql.DB, p *TProposal) bool {
	var keys []string
	for _, key := range p.Email.Keys {
		if to := agentResolveKey(ro, key); to != "" {
			key = to
		}
		if !slices.Contains(keys, key) {
			keys = append(keys, key)
		}
	}
	if slices.Equal(keys, p.Email.Keys) {
		return false
	}
	email := *p.Email // a copy of the proposal can be in use
	email.Keys = keys
	p.Email = &email
	return true
}

// draftProposedEmail saves the e-mail of proposal id as a draft, as the person made it (POST
// /api/proposal/<id>/draft).
func (w *TWebUI) draftProposedEmail(rw http.ResponseWriter, r *http.Request, id string) {
	var email TProposalEmail
	if err := json.NewDecoder(http.MaxBytesReader(rw, r.Body, 4<<20)).Decode(&email); err != nil {
		http.Error(rw, "not a valid request", http.StatusBadRequest)
		return
	}
	said, status, err := draftOfProposal(id, email, draftMail)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s  e-mail of proposal %s: no draft made: %s\n", time.Now().Format(time.DateTime), id, err)
		http.Error(rw, err.Error(), status)
		return
	}
	writeJSON(rw, map[string]any{"ok": true, "message": said})
}

// draftOfProposal is draftProposedEmail, with draft to make the draft.
func draftOfProposal(id string, email TProposalEmail, draft func(TMailRequest) (string, error)) (said string, status int, err error) {
	proposalsMu.Lock()
	loadProposals()
	p := findProposal(id)
	if p == nil || p.Email == nil || p.State != proposalOpen {
		proposalsMu.Unlock()
		return "", http.StatusNotFound, fmt.Errorf("no open proposal of an e-mail %s", id)
	}
	p.State, p.Message = proposalApplying, ""
	saveProposals()
	name := fmt.Sprintf("proposal-%s-%d", p.ID, p.Created.Unix())
	proposalsMu.Unlock()

	said, err = draft(TMailRequest{To: email.To, Subject: email.Subject, Text: email.Text, Keys: email.Keys, BibInText: email.BibInText,
		BibFile: email.BibFile, PDFs: email.PDFs, Identity: email.Identity, Signed: &email.Signed, Draft: name, textOnly: true})

	proposalsMu.Lock()
	defer proposalsMu.Unlock()
	if err != nil { // it can be tried again
		p.State, p.Message = proposalOpen, "No draft made: "+err.Error()
		saveProposals()
		return "", http.StatusConflict, err
	}
	p.State, p.Decided, p.Message, p.Email = proposalApplied, time.Now(), said, &email
	saveProposals()
	return said, http.StatusOK, nil
}
