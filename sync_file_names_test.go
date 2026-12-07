package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestRenameBibInText(t *testing.T) {
	for in, want := range map[string]string{
		`\addbibresource{bib.bib}`:           `\addbibresource{reference.bib}`,
		`\addbibresource[label=x]{bib}`:      `\addbibresource[label=x]{reference}`,
		`\addbibresource{bibx.bib}`:          `\addbibresource{bibx.bib}`,
		`\bibliography{other, bib,more}`:     `\bibliography{other, reference,more}`,
		`\bibliography{bib.bib}`:             `\bibliography{reference.bib}`,
		`\bibliographystyle{bib}`:            `\bibliographystyle{bib}`,
		"\\nobibliography{bib}\n\\cite{bib}": "\\nobibliography{reference}\n\\cite{bib}",
	} {
		if got := renameBibInText(in, "reference"); got != want {
			t.Errorf("renameBibInText(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestRenameReservedBibNames(t *testing.T) {
	dir := t.TempDir()
	for _, f := range []string{"bib.bib", "bib.keys", "bib.bib.md5", "bib.config", "add.bib"} {
		os.WriteFile(filepath.Join(dir, f), []byte("x"), 0o644) //nolint:errcheck
	}
	os.WriteFile(filepath.Join(dir, "p.tex"), []byte(`\addbibresource{bib.bib}\addbibresource{add.bib}`), 0o644) //nolint:errcheck
	raw := map[string]json.RawMessage{"file_names": json.RawMessage(`"bib"`)}
	changed, err := renameReservedBibNames(dir, raw)
	if err != nil || !changed || string(raw["file_names"]) != `"reference"` {
		t.Fatalf("changed %v, err %v, file_names %s", changed, err, raw["file_names"])
	}
	for _, f := range []string{"reference.bib", "reference.keys", "reference.bib.md5", "bib.config", "add.bib"} {
		if !FileExists(filepath.Join(dir, f)) {
			t.Errorf("%s missing", f)
		}
	}
	if tex, _ := os.ReadFile(filepath.Join(dir, "p.tex")); string(tex) != `\addbibresource{reference.bib}\addbibresource{add.bib}` {
		t.Errorf("p.tex: %s", tex)
	}
}

func TestBiberDotless(t *testing.T) {
	for in, want := range map[string]string{
		`A{\"\i}ch`:  `A{\"{i}}ch`,
		`Lu{\'\i}s`:  `Lu{\'{i}}s`,
		`Sa\"{\i}d`:  `Sa\"{i}d`,
		`\u\i x`:     `\u{i} x`,
		`\v{\j}`:     `\v{j}`,
		`\it and \i`: `\it and \i`,
		`{\"\i}`:     `{\"{i}}`,
		`no accents`: `no accents`,
		`\"\i\'\i`:   `\"{i}\'{i}`,
	} {
		if got := applyBiberMode("author", in); got != want {
			t.Errorf("applyBiberMode(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestBiberMonth(t *testing.T) {
	for in, want := range map[string]string{"Aug": "8", "aug": "8", "August": "8", "OCT": "10", "Sept.": "9", "March - April": "March - April"} {
		if got := applyBiberMode("month", in); got != want {
			t.Errorf("month %q = %q, want %q", in, got, want)
		}
	}
}
