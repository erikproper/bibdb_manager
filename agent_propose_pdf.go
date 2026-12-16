/*
 *
 * Module:    bibdb_manager
 * Component:
 * - service
 *   - agent_propose_pdf
 *
 * An AI session contributes the PDF of an entry (agent call "propose_pdf", MCP tool
 * bib_propose_pdf; Erik, 2026-12-16): the converse of bib_pdf. The service copies the file
 * to a waiting folder, next to the proposals (<base>.proposed_pdfs/ in the local DB folder),
 * and makes a proposal with one row of the pseudo field "pdf" (pdf_store.go), whose value is
 * that copy. The person opens it in the Dialogue tab, next to the PDF that the entry has, and
 * accepts or rejects it. The copy goes once the proposal is closed.
 *
 * Whether it is the entry's PDF is checked when it is proposed: the title and the DOI in the
 * text of its first pages (not its metadata). When neither is there, the row says so, and
 * is not ticked, nor applied at once with -yes.
 *
 * Creator: Henderik A. Proper (e.proper@acm.org), Luxembourg, in collaboration with Claude.ai
 *
 * Version of: 16.12.2026
 *
 */

package main

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// TProposalPDF is what the person sees of a proposed PDF, and of the one it replaces.
type TProposalPDF struct {
	Name     string   `json:"name"` // as the agent's file was called
	Size     int64    `json:"size"`
	Pages    int      `json:"pages,omitempty"`
	SHA256   string   `json:"sha256"`
	Checks   []string `json:"checks,omitempty"` // what its text says about the entry
	OldSize  int64    `json:"old_size,omitempty"`
	OldPages int      `json:"old_pages,omitempty"`
}

func proposedPDFFolder() string { return localDBFolder + bibTeXBaseName + ".proposed_pdfs/" }

// agentProposePDF proposes the PDF in a.File for the entry a.Key.
func agentProposePDF(s *TService, ro *sql.DB, a TAgentArgs) (any, error) {
	reason := strings.TrimSpace(a.Reason)
	if reason == "" {
		return nil, fmt.Errorf("propose_pdf: give a reason: where the PDF comes from")
	}
	key := agentResolveKey(ro, a.Key)
	if key == "" {
		return nil, fmt.Errorf("propose_pdf: no entry %q in the library. A publication it lacks is proposed with bib_add_entry first", a.Key)
	}
	if problems, _ := pdfStoreRowProblems(key, a.File); pdfSourceIsURL(a.File) {
		return nil, fmt.Errorf("propose_pdf: give a file, not a URL")
	} else if len(problems) > 0 {
		return nil, fmt.Errorf("propose_pdf: %s", strings.Join(problems, "; "))
	}
	pdf := &TProposalPDF{Name: filepath.Base(a.File)}
	if a.FileName != "" {
		pdf.Name = a.FileName
	}
	waiting, err := keepProposedPDF(a.File, pdf)
	if err != nil {
		return nil, fmt.Errorf("propose_pdf: %w", err)
	}
	stored := false
	defer func() {
		if !stored {
			os.Remove(waiting) //nolint:errcheck
		}
	}()
	current := entryPDFPath(key)
	if info, err := os.Stat(current); err == nil {
		if sameFileContent(waiting, current) {
			return map[string]any{"proposal": nil, "message": "Nothing to propose: " + key + " has this very PDF already."}, nil
		}
		pdf.OldSize, pdf.OldPages = info.Size(), pdfPageCount(current)
	}
	if id := openProposalOfPDF(key, pdf.SHA256); id != "" {
		return map[string]any{"proposal": nil, "message": "This PDF is proposed for " + key + " already, and waits for review: " + id + "."}, nil
	}

	row := TProposalRow{Asked: a.Key, Key: key, Field: PDFFileField, Old: pdfStateLabel(key), New: waiting}
	field := func(key, name string) (value string) {
		ro.QueryRow(`SELECT value FROM bib_entries WHERE entry_key = ? AND field = ?`, key, name).Scan(&value) //nolint:errcheck
		return value
	}
	row.Title = field(key, "title")
	volume := ""
	if parent := agentResolveKey(ro, field(key, "crossref")); parent != "" {
		volume = field(parent, "title")
	}
	if pdf.Pages = pdfPageCount(waiting); pdf.Pages == 0 {
		row.Problems = append(row.Problems, "its pages cannot be counted: the file may be damaged")
	}
	checks, problem := pdfFitsEntry(firstPagesText(waiting), row.Title, field(key, "doi"), volume)
	pdf.Checks = checks
	if problem != "" {
		row.Problems = append(row.Problems, problem)
	}

	out := storeProposal(&TProposal{Client: a.client, Reason: reason, Evidence: strings.TrimSpace(a.Evidence),
		State: proposalOpen, PDF: pdf, Rows: []TProposalRow{row}})
	stored = true
	answer := map[string]any{"proposal": out,
		"message": "Proposed: the person looks at the PDF in the web UI's Dialogue tab, and accepts or rejects it; nothing changes until then. Ask bib_proposal (or bib_wait) for the outcome."}
	if s != nil && s.web != nil {
		answer["review"] = s.web.URL() + "#dialogue"
		if a.yes {
			answer["message"] = proposalApplyAtOnce(s, out)
		}
	}
	return answer, nil
}

// keepProposedPDF copies the file at source to the waiting folder, and fills in the size
// and the hash of pdf.
func keepProposedPDF(source string, pdf *TProposalPDF) (string, error) {
	proposalsMu.Lock()
	loadProposals() // now, as it removes the files in the folder that no proposal names
	proposalsMu.Unlock()
	if err := os.MkdirAll(proposedPDFFolder(), 0o700); err != nil {
		return "", err
	}
	in, err := os.Open(source)
	if err != nil {
		return "", err
	}
	defer in.Close()
	out, err := os.CreateTemp(proposedPDFFolder(), "proposed-*.pdf")
	if err != nil {
		return "", err
	}
	hash := sha256.New()
	pdf.Size, err = io.Copy(io.MultiWriter(out, hash), io.LimitReader(in, maxPDFUpload+1))
	if closing := out.Close(); err == nil {
		err = closing
	}
	if err == nil && pdf.Size > maxPDFUpload {
		err = fmt.Errorf("the PDF is larger than %d MB", maxPDFUpload>>20)
	}
	if err != nil {
		os.Remove(out.Name()) //nolint:errcheck
		return "", err
	}
	pdf.SHA256 = hex.EncodeToString(hash.Sum(nil))
	return out.Name(), nil
}

// openProposalOfPDF is the open proposal of this PDF for key, or "".
func openProposalOfPDF(key, hash string) string {
	proposalsMu.Lock()
	defer proposalsMu.Unlock()
	loadProposals()
	for _, p := range proposals {
		if p.PDF != nil && p.PDF.SHA256 == hash && p.Rows[0].Key == key && (p.State == proposalOpen || p.State == proposalApplying) {
			return p.ID
		}
	}
	return ""
}

// pdfFitsEntry says what the text of a PDF's first pages tells about its being the PDF of
// an entry; problem is set when nothing says that it is. volume is the title of the
// entry's crossref parent, if any.
func pdfFitsEntry(text, title, doi, volume string) (checks []string, problem string) {
	if strings.TrimSpace(text) == "" {
		return nil, "its first pages have no readable text: look whether it is the entry's PDF"
	}
	hasTitle, hasDOI := titleInText(title, text), doiInText(doi, text)
	if hasTitle {
		checks = append(checks, "the title is on its first pages")
	} else {
		checks = append(checks, "the title is not on its first pages")
	}
	switch {
	case strings.TrimSpace(doi) == "":
		checks = append(checks, "the entry has no DOI to look for")
	case hasDOI:
		checks = append(checks, "the DOI is on its first pages")
	default:
		checks = append(checks, "the DOI is not on its first pages")
	}
	switch {
	case hasTitle || hasDOI:
	case volume != "" && titleInText(volume, text):
		problem = "it shows the title of the volume, not of the entry: it may be the PDF of the whole volume"
	default:
		problem = "nothing on its first pages says that it is the entry's PDF"
	}
	return checks, problem
}

// doiInText tells whether a DOI is printed in text; not as the start of a longer one (a
// volume's DOI starts those of its chapters).
func doiInText(doi, text string) bool {
	doi = strings.ToLower(strings.ReplaceAll(strings.TrimSpace(doi), `\`, ""))
	if doi == "" {
		return false
	}
	text = strings.ToLower(text)
	alphanumeric := func(i int) bool {
		return i < len(text) && (text[i] >= 'a' && text[i] <= 'z' || text[i] >= '0' && text[i] <= '9')
	}
	for from := 0; ; {
		at := strings.Index(text[from:], doi)
		if at < 0 {
			return false
		}
		end := from + at + len(doi)
		longer := alphanumeric(end) || end < len(text) && strings.ContainsRune("._-/()", rune(text[end])) && alphanumeric(end+1)
		if !longer {
			return true
		}
		from = end
	}
}

// sameFileContent tells whether two files hold the same.
func sameFileContent(one, other string) bool {
	hash := func(path string) string {
		f, err := os.Open(path)
		if err != nil {
			return ""
		}
		defer f.Close()
		h := sha256.New()
		if _, err := io.Copy(h, f); err != nil {
			return ""
		}
		return hex.EncodeToString(h.Sum(nil))
	}
	a, errA := os.Stat(one)
	b, errB := os.Stat(other)
	if errA != nil || errB != nil || a.Size() != b.Size() {
		return false
	}
	h := hash(one)
	return h != "" && h == hash(other)
}

// dropProposedPDFs removes the waiting files of the closed proposals (proposalsMu held).
func dropProposedPDFs() {
	for _, p := range proposals {
		if p.PDF != nil && p.State != proposalOpen && p.State != proposalApplying {
			if path := proposedPDFPath(p); path != "" {
				os.Remove(path) //nolint:errcheck
			}
		}
	}
}

// dropStrayPDFs removes the waiting files that no proposal names: the service stopped
// between copying a PDF and proposing it (proposalsMu held).
func dropStrayPDFs() {
	named := map[string]bool{}
	for _, p := range proposals {
		if p.PDF != nil {
			named[filepath.Base(p.Rows[0].New)] = true
		}
	}
	files, _ := filepath.Glob(proposedPDFFolder() + "proposed-*.pdf")
	for _, f := range files {
		if !named[filepath.Base(f)] {
			os.Remove(f) //nolint:errcheck
		}
	}
}

// proposedPDFPath is the waiting file of p, or "": only one in the waiting folder.
func proposedPDFPath(p *TProposal) string {
	if p == nil || p.PDF == nil || len(p.Rows) != 1 || filepath.Dir(p.Rows[0].New) != filepath.Clean(proposedPDFFolder()) {
		return ""
	}
	return p.Rows[0].New
}

// handleProposedPDF opens the PDF of a proposal, as handlePDF does that of an entry.
func (w *TWebUI) handleProposedPDF(rw http.ResponseWriter, r *http.Request) {
	proposalsMu.Lock()
	loadProposals()
	path := proposedPDFPath(findProposal(r.PathValue("id")))
	proposalsMu.Unlock()
	if path == "" || !FileExists(path) {
		http.NotFound(rw, r)
		return
	}
	showPDF(rw, r, path)
}
