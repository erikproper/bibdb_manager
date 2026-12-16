/*
 *
 * Module:    bibdb_manager
 * Component:
 * - service
 *   - agent_pdf
 *
 * The PDF of an entry as a file, for an AI session that needs its figures or tables
 * (bib_pdf): a session on this machine gets its path; through Lukani the file itself goes
 * with the answer, and Lukani saves it on the session's machine.
 *
 * Creator: Henderik A. Proper (e.proper@acm.org), Luxembourg, in collaboration with Claude.ai
 *
 * Version of: 16.12.2026
 *
 */

package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strings"

	"github.com/erikproper/lukani/go/lukani"
	"github.com/erikproper/lukani/go/lukani/files"
)

// TAgentPDFFile is an entry's PDF, as bib_pdf answers it.
type TAgentPDFFile struct {
	Key      string `json:"key"`
	Title    string `json:"title"`
	FileName string `json:"file_name"` // a telling one; on disk it is named by the key
	Size     int64  `json:"size"`
	Path     string `json:"path,omitempty"` // on this machine
}

var reNotInFileName = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// agentPDF finds an entry's PDF. When only its volume has one, the error says so.
func agentPDF(_ *TService, ro *sql.DB, a TAgentArgs) (any, error) {
	key := agentResolveKey(ro, a.Key)
	if key == "" {
		return nil, fmt.Errorf("no entry %q", a.Key)
	}
	path := agentFilesFolder() + key + ".pdf"
	info, err := os.Stat(path)
	if err != nil {
		var volume string
		ro.QueryRow(`SELECT value FROM bib_entries WHERE entry_key = ? AND field = 'crossref'`, key).Scan(&volume) //nolint:errcheck
		if volume != "" && FileExists(agentFilesFolder()+volume+".pdf") {
			return nil, fmt.Errorf("%s has no PDF; the volume it is in, %s, has one", key, volume)
		}
		return nil, fmt.Errorf("%s has no PDF", key)
	}
	ref := agentRef(ro, key)
	return &TAgentPDFFile{Key: key, Title: texToText(ref.Title), FileName: pdfFileName(key, ref.Alias), Size: info.Size(), Path: path}, nil
}

// pdfFileName names the PDF by the entry's alias, or else its key.
func pdfFileName(key, alias string) string {
	name := strings.Trim(reNotInFileName.ReplaceAllString(alias, "_"), "._")
	if name == "" {
		name = key
	}
	return name + ".pdf"
}

// pdfForLukani turns the answer of bib_pdf into the file and the text that go over Lukani:
// without the path, which means nothing on another machine.
func pdfForLukani(text string) (files.TFile, string, error) {
	var none files.TFile
	var pdf TAgentPDFFile
	if err := json.Unmarshal([]byte(text), &pdf); err != nil {
		return none, "", fmt.Errorf("bib_pdf: %w", err)
	}
	if pdf.Size > lukani.LargestPayload {
		return none, "", fmt.Errorf("the PDF of %s is %d MB, and Lukani takes at most %d MB: read its text with bib_pdf_text",
			pdf.Key, pdf.Size>>20, lukani.LargestPayload>>20)
	}
	content, err := os.ReadFile(pdf.Path)
	if err != nil {
		return none, "", fmt.Errorf("the PDF of %s cannot be read", pdf.Key)
	}
	file := files.NewFile(pdf.FileName, content)
	file.Title = pdf.Title
	pdf.Path = ""
	answer, err := json.Marshal(pdf)
	return file, string(answer), err
}
