package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPDFFileName(t *testing.T) {
	for alias, want := range map[string]string{"bekel2024enterprise": "bekel2024enterprise.pdf", "": "EP-1.pdf",
		"../a b/c": "a_b_c.pdf", "DBLP:conf/x": "DBLP_conf_x.pdf", "..": "EP-1.pdf"} {
		if got := pdfFileName("EP-1", alias); got != want {
			t.Errorf("%q: %q, want %q", alias, got, want)
		}
	}
}

// TestPDFForLukani: the file goes with its name and title; the path on this machine does not.
func TestPDFForLukani(t *testing.T) {
	path := filepath.Join(t.TempDir(), "EP-1.pdf")
	if err := os.WriteFile(path, []byte("%PDF-1.4 x"), 0o600); err != nil {
		t.Fatal(err)
	}
	answer := func(size int64, path string) string {
		data, _ := json.Marshal(TAgentPDFFile{Key: "EP-1", Title: "A Title", FileName: "a.pdf", Size: size, Path: path})
		return string(data)
	}
	file, text, err := pdfForLukani(answer(10, path))
	if err != nil || file.Name != "a.pdf" || file.Title != "A Title" || file.MediaType != "application/pdf" || len(file.Content) != 10 {
		t.Errorf("%+v, %v", file, err)
	}
	if strings.Contains(text, "path") || !strings.Contains(text, "a.pdf") {
		t.Error(text)
	}
	if _, _, err := pdfForLukani(answer(60<<20, path)); err == nil || !strings.Contains(err.Error(), "bib_pdf_text") {
		t.Errorf("too large: %v", err)
	}
	if _, _, err := pdfForLukani(answer(10, path+"x")); err == nil || strings.Contains(err.Error(), path) {
		t.Errorf("unreadable: %v", err)
	}
}
