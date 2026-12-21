package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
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

// A legacy bib.config (from bib.cfg) with a .map file: the .map becomes the .keys file,
// and the mode is follow, so Select and sync take it (Erik, 2026-12-21: the ISE book).
func TestLegacyMapGivesFollowMode(t *testing.T) {
	t.Chdir(t.TempDir())
	os.WriteFile("bib.config", []byte(`{"file_name": "main", "biber_mode": true}`), 0o644) //nolint:errcheck
	os.WriteFile("main.map", []byte("x EP-2024-01-01-00-00-00\n"), 0o644)                  //nolint:errcheck
	cfg, ok := readBibGetConfig()
	if !ok || cfg.Mode != "follow" || cfg.FileNames != "main" {
		t.Fatalf("ok %v, mode %q, file_names %q", ok, cfg.Mode, cfg.FileNames)
	}
	if FileExists("main.map") || !FileExists("main.keys") {
		t.Errorf("main.map was not renamed to main.keys")
	}
	files, err := selectFiles("")
	if err != nil || len(files) != 1 || files[0].Name != "main" {
		t.Errorf("selectFiles: %v, %v", files, err)
	}

	// An agent's sync of a bib.config without a mode (not read by a sync yet): follow too.
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "bib.config"), []byte(`{"file_names": "main"}`), 0o644)    //nolint:errcheck
	os.WriteFile(filepath.Join(dir, "main.keys"), []byte("x;EP-2024-01-01-00-00-00\n"), 0o644) //nolint:errcheck
	if name, err := agentSyncFile(dir, ""); err != nil || name != "main" {
		t.Errorf("agentSyncFile: %q, %v", name, err)
	}

	// Without a .keys file, a new bib.config is still harvest, and Select says why not.
	t.Chdir(t.TempDir())
	os.WriteFile("bib.config", []byte(`{"file_names": "paper"}`), 0o644) //nolint:errcheck
	if cfg, _ := readBibGetConfig(); cfg.Mode != "harvest" {
		t.Errorf("without .keys: mode %q", cfg.Mode)
	}
	if _, err := selectFiles(""); err == nil || !strings.Contains(err.Error(), `paper (mode "harvest")`) {
		t.Errorf("selectFiles without .keys: %v", err)
	}
}
