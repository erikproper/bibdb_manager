/*
 *
 * Module:    BibTeX Library Manager
 * Package:   Main
 * Component: Agent interface: a PDF a plugin offers
 *
 * The agent call "offer_pdf" (v30.454): a plugin's PDF for an entry (Zotero's, in a harvest;
 * Erik, 2026-12-23), handled as a merge handles two PDFs: taken when the entry has none and
 * its text fits the entry, else the person chooses in the Dialogue tab (pdf_choice.go). The
 * call waits until it is decided, and tells whether the entry has the PDF now, so that the
 * plugin can remember one not taken.
 *
 * Not on Lukani and not an MCP tool (agentNotTools): it puts questions to the person. A PDF
 * an AI session finds is proposed (propose_pdf), laid out the same.
 *
 * Creator: Henderik A. Proper (e.proper@acm.org), Luxembourg, in collaboration with Claude.ai
 *
 */

package main

import (
	"database/sql"
	"fmt"
	"strings"
)

func agentOfferPDF(s *TService, ro *sql.DB, a TAgentArgs) (any, error) {
	key := agentResolveKey(ro, a.Key)
	if key == "" {
		return nil, fmt.Errorf("offer_pdf: no entry %q", a.Key)
	}
	if problems, _ := pdfStoreRowProblems(key, a.File); pdfSourceIsURL(a.File) {
		return nil, fmt.Errorf("offer_pdf: give a file, not a URL")
	} else if len(problems) > 0 {
		return nil, fmt.Errorf("offer_pdf: %s", strings.Join(problems, "; "))
	}
	if current := entryPDFPath(key); FileExists(current) && sameFileContent(a.File, current) {
		return map[string]any{"key": key, "taken": true, "same": true}, nil // nothing to do: no job (v30.455)
	}
	from := strings.TrimSpace(a.Reason) // where it comes from, as the question says it
	id, code, stopped, err := agentRunAndWait(s, "PDF offered for "+key, []string{"-offer_pdf", key, a.File, from}, a.client)
	if err != nil {
		return nil, fmt.Errorf("offer_pdf: %w", err)
	}
	if now := agentResolveKey(ro, key); now != "" {
		key = now
	}
	out := map[string]any{"job": id, "exit": code, "key": key, "taken": sameFileContent(a.File, entryPDFPath(key))}
	if stopped {
		out["stopped"] = true
	}
	return out, nil
}
