package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDOIInText(t *testing.T) {
	for _, c := range []struct {
		doi, text string
		want      bool
	}{
		{"10.1007/978-3-030-1", "see https://doi.org/10.1007/978-3-030-1.", true},
		{"10.1007/978-3-030-1", "https://doi.org/10.1007/978-3-030-1_5", false},
		{"10.1007/978-3-030-1", "10.1007/978-3-030-1_5 and 10.1007/978-3-030-1", true},
		{"10.1000/ABC", "doi:10.1000/abc\n", true},
		{`10.1000/a\_b`, "10.1000/a_b", true},
		{"", "10.1000/a_b", false},
	} {
		if got := doiInText(c.doi, c.text); got != c.want {
			t.Errorf("%q in %q: %v", c.doi, c.text, got)
		}
	}
}

func TestPDFFitsEntry(t *testing.T) {
	const title, doi, volume = "Modelling the Enterprise of Tomorrow", "10.1/x", "Proceedings of the Great Conference"
	for text, fits := range map[string]bool{
		"Modelling the Enterprise\nof Tomorrow": true, "doi 10.1/x": true, "Something else": false, "": false,
		"Proceedings of the Great Conference": false,
	} {
		if _, problem := pdfFitsEntry(text, title, doi, volume); (problem == "") != fits {
			t.Errorf("%q: %q", text, problem)
		}
	}
}

// The check whether an entry has the proposed PDF already.
func TestSameFileContent(t *testing.T) {
	folder, base := bibTeXFolder, bibTeXBaseName
	defer func() { bibTeXFolder, bibTeXBaseName = folder, base }()
	bibTeXFolder, bibTeXBaseName = t.TempDir()+"/", "T"
	write := func(path, content string) string {
		os.MkdirAll(filepath.Dir(path), 0o755)     //nolint:errcheck
		os.WriteFile(path, []byte(content), 0o644) //nolint:errcheck
		return path
	}
	write(entryPDFPath("EP-1"), "%PDF-one")
	same, other := write(bibTeXFolder+"same", "%PDF-one"), write(bibTeXFolder+"other", "%PDF-two")
	if !sameFileContent(same, entryPDFPath("EP-1")) || sameFileContent(other, entryPDFPath("EP-1")) || sameFileContent(bibTeXFolder+"none", same) {
		t.Error("sameFileContent")
	}
}
