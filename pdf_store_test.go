package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPDFStoreRowProblems(t *testing.T) {
	dir := t.TempDir()
	pdf := filepath.Join(dir, "a.pdf")
	html := filepath.Join(dir, "b.pdf")
	os.WriteFile(pdf, []byte("%PDF-1.7\n..."), 0o644)         //nolint:errcheck
	os.WriteFile(html, []byte("<html>paywall</html>"), 0o644) //nolint:errcheck
	cases := []struct {
		src  string
		want bool // problems expected
	}{
		{"https://example.org/paper.pdf", false},
		{pdf, false},
		{html, true},
		{"paper.pdf", true},
		{filepath.Join(dir, "missing.pdf"), true},
		{"", true},
	}
	for _, c := range cases {
		problems, _ := pdfStoreRowProblems("EP-none", c.src)
		if (len(problems) > 0) != c.want {
			t.Errorf("pdfStoreRowProblems(%q) = %v, want problems: %v", c.src, problems, c.want)
		}
	}
}
