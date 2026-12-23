package main

// Storing a PDF an agent found (Erik, 2026-12-11: "enable MCP to add PDFs"). An agent
// proposes it as a row of the pseudo field "pdf" (bib_propose), its value a URL or the
// path of a local file; nothing is stored until the person accepts the row in the
// Dialogue tab. Applying runs -store_pdf <key> <source>: the file must be a PDF (not an
// HTML paywall page), is stored as <base>.files/<key>.pdf (a PDF the entry has is moved
// to the Trash), and its title is checked against the entry's at once, as for a PDF
// dropped in the web UI (CheckNewPDFTitle).

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// PDFFileField is the pseudo field of a proposal that stores a PDF for an entry.
const PDFFileField = "pdf"

// pdfStateLabel is the "old value" of a pdf row: whether the entry has a PDF.
func pdfStateLabel(key string) string {
	if FileExists(entryPDFPath(key)) {
		return "(has a PDF: replaced, the old one to the Trash)"
	}
	return ""
}

// pdfSourceIsURL tells whether a PDF source is a URL (else a local file).
func pdfSourceIsURL(src string) bool {
	return strings.HasPrefix(src, "https://") || strings.HasPrefix(src, "http://")
}

// pdfStoreRowProblems are the problems of a "pdf" row for key: a source that is
// neither a URL nor a readable PDF file. A PDF the entry has already is said, not a problem.
func pdfStoreRowProblems(key, src string) (problems, notes []string) {
	src = strings.TrimSpace(src)
	switch {
	case src == "":
		problems = append(problems, "no URL or file given for the PDF")
	case pdfSourceIsURL(src):
	case !filepath.IsAbs(src):
		problems = append(problems, "not a URL, nor an absolute file path: "+src)
	default:
		f, err := os.Open(src)
		if err != nil {
			problems = append(problems, "the file cannot be read: "+err.Error())
			break
		}
		head := make([]byte, 5)
		n, _ := io.ReadFull(f, head)
		f.Close()
		if string(head[:n]) != "%PDF-" {
			problems = append(problems, "the file is not a PDF: "+src)
		}
	}
	if FileExists(entryPDFPath(key)) {
		notes = append(notes, "the entry has a PDF already: it is replaced (the old one goes to the Trash)")
	}
	return problems, notes
}

// doStorePDF is -store_pdf <key> <URL or file>.
func doStorePDF(args []string) {
	if len(args) != 2 {
		messageln("Usage: -store_pdf <key> <URL or absolute file path>")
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
	storeEntryPDF(key, args[1])
}

// storeEntryPDF stores the PDF at src (a URL or a file) as the entry's: one it has goes to
// the Trash; its title is checked against the entry's. A failure ends the run.
func storeEntryPDF(key, src string) {
	src = strings.TrimSpace(src)
	path := entryPDFPath(key)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		messagef("Not stored: %s\n", err)
		endRun(1)
	}
	tmp := path + ".store"
	var err error
	if pdfSourceIsURL(src) {
		err = downloadPDF(src, tmp) // a PDF, not an HTML page
	} else if problems, _ := pdfStoreRowProblems(key, src); len(problems) > 0 {
		err = fmt.Errorf("%s", strings.Join(problems, "; "))
	} else {
		err = copyFile(src, tmp)
	}
	if err != nil {
		os.Remove(tmp) //nolint:errcheck
		messagef("Not stored: the PDF for %s from %s: %s\n", key, src, err)
		endRun(1)
	}
	replaced := FileExists(path)
	if replaced {
		moveFileToTrash(path)
	}
	if err := os.Rename(tmp, path); err != nil {
		messagef("Not stored: %s\n", err)
		endRun(1)
	}
	if Library.PDFFiles != nil {
		Library.PDFFiles[key] = true
	}
	info, _ := os.Stat(path)
	what := "Stored"
	if replaced {
		what = "Replaced (the old one is in the Trash)"
	}
	size := int64(0)
	if info != nil {
		size = info.Size() / 1024
	}
	fmt.Fprintf(os.Stderr, "%s  PDF %s for %s (%d KB, from %s)\n", time.Now().Format(time.DateTime), strings.ToLower(strings.Fields(what)[0]), key, size, src)
	messagef("%s: the PDF of %s (%d KB, from %s).\n", what, key, size, src)
	Library.CheckNewPDFTitle(key)
}
