/*
 *
 * Module:    BibTeX Library Manager
 * Package:   Main
 * Component: The choice between two PDFs
 *
 * One way to compare two PDFs of an entry, wherever two meet (Erik, 2026-12-24: "why the
 * duplicate functionality, and UI experience"): a merge whose entries both have one, a PDF
 * a plugin offers (offer_pdf: Zotero's), and a PDF an AI session proposes (a proposal's
 * row, laid out the same in the Dialogue tab). Each PDF is shown with a link to open it,
 * its size and pages, and what its first pages say about the entry (its title, its DOI:
 * the text, not the metadata).
 *
 * Creator: Henderik A. Proper (e.proper@acm.org), Luxembourg, in collaboration with Claude.ai
 *
 */

package main

import (
	"os"
	"path/filepath"
)

// TQuestionPDF is a PDF a question shows (topic "pdf_choice"): Path is the file (opened
// through qpdf/<n>, n its place in the question's PDFs); none when Path is "".
type TQuestionPDF struct {
	Role    string   `json:"role"`
	Path    string   `json:"path,omitempty"`
	Name    string   `json:"name,omitempty"`
	Size    int64    `json:"size,omitempty"`
	Pages   int      `json:"pages,omitempty"`
	Checks  []string `json:"checks,omitempty"`  // what its text says about the entry
	Problem string   `json:"problem,omitempty"` // it may not be the entry's
}

// The answers of a pdf_choice question.
const (
	pdfChoiceKeep = "k"
	pdfChoiceTake = "t"
)

// pdfSide describes the PDF at path for the entry key ("" path: none).
func (l *TBibTeXLibrary) pdfSide(role, path, name, key string) TQuestionPDF {
	side := TQuestionPDF{Role: role}
	info, err := os.Stat(path)
	if path == "" || err != nil {
		return side
	}
	side.Path, side.Name, side.Size, side.Pages = path, name, info.Size(), pdfPageCount(path)
	if side.Name == "" {
		side.Name = filepath.Base(path)
	}
	volume := ""
	if parent := l.MapEntryKey(l.EntryFieldValueity(key, "crossref")); parent != "" {
		volume = l.EntryFieldValueity(parent, TitleField)
	}
	side.Checks, side.Problem = pdfFitsEntry(firstPagesText(path), l.EntryFieldValueity(key, TitleField), l.EntryFieldValueity(key, "doi"), volume)
	if side.Pages == 0 && side.Problem == "" {
		side.Problem = "its pages cannot be counted: the file may be damaged"
	}
	return side
}

// askPDFChoice asks which PDF the entry keeps: its present one (current; "" when it has
// none) or the other (from: where that one comes from, e.g. "the merged entry", "Zotero").
// It tells whether the other is taken.
func (l *TBibTeXLibrary) askPDFChoice(key, current, other, otherName, from string) bool {
	present := l.pdfSide("Present PDF", current, "", key)
	offered := l.pdfSide("PDF from "+from, other, otherName, key)
	keepLabel := "Keep the present PDF"
	if current == "" {
		present.Role, keepLabel = "Present PDF (none)", "Leave the entry without a PDF"
	}
	about := TQuestion{Topic: "pdf_choice", Key: key, Entries: []TQuestionEntry{l.questionEntryWithParent("Entry", key)},
		PDFs:    []TQuestionPDF{present, offered},
		Options: []TQuestionOption{{Key: pdfChoiceKeep, Label: keepLabel}, {Key: pdfChoiceTake, Label: "Take the PDF from " + from}}}
	options := TStringSetNew()
	options.Add(pdfChoiceKeep, pdfChoiceTake)
	warning := "Two PDFs of " + key + ": which one does it keep?"
	if current == "" {
		warning = "A PDF of " + key + " that may not be its own: take it?"
	}
	return l.WarningQuestionAbout(about, QuestionPDFChoice, options, warning) == pdfChoiceTake
}

// doOfferPDF is -offer_pdf <key> <file> [<from>]: a PDF a plugin offers for an entry (the
// agent call offer_pdf; Zotero's, Erik, 2026-12-23). The entry has none: it is taken when
// its text fits the entry, else asked. The entry has one: the very same is nothing to do,
// another is asked about (askPDFChoice). A PDF taken replaces the present one (to the Trash).
func doOfferPDF(args []string) {
	if len(args) < 2 {
		messageln("Usage: -offer_pdf <key> <PDF file> [<where it comes from>]")
		endRun(1)
	}
	if !openLibraryToUpdate() {
		return
	}
	key := Library.MapEntryKey(args[0])
	if key == "" || !Library.EntryExists(key) {
		messagef("No such entry: %s\n", args[0])
		endRun(1)
	}
	file, from := args[1], "a plugin"
	if len(args) > 2 && args[2] != "" {
		from = args[2]
	}
	if problems, _ := pdfStoreRowProblems(key, file); len(problems) > 0 {
		messagef("Not offered: %s\n", problems[0])
		endRun(1)
	}
	current := entryPDFPath(key)
	if !FileExists(current) {
		if Library.pdfSide("", file, "", key).Problem == "" || Library.askPDFChoice(key, "", file, "", from) {
			storeEntryPDF(key, file)
			return
		}
		messagef("Not taken: the PDF from %s for %s.\n", from, key)
		return
	}
	if sameFileContent(file, current) {
		messagef("%s has this very PDF already.\n", key)
		return
	}
	if Library.askPDFChoice(key, current, file, "", from) {
		storeEntryPDF(key, file)
		return
	}
	messagef("Kept: the present PDF of %s (not the one from %s).\n", key, from)
}
