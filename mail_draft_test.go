// Tests of "Prepare e-mail" (mail_draft.go): the BibTeX, the PDFs and the two ways.

package main

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/erikproper/lukani/go/lukani"
	"github.com/erikproper/lukani/go/lukani/drafting"
	"github.com/erikproper/lukani/go/lukani/files"
	"github.com/erikproper/lukani/go/maildraft"
)

// TestMailPDFs checks that up to three PDFs stay loose, and more go in a zip.
func TestMailPDFs(t *testing.T) {
	var names, paths []string
	for i := range 4 {
		path := filepath.Join(t.TempDir(), "x.pdf")
		os.WriteFile(path, fmt.Append(nil, "pdf ", i), 0600)
		names, paths = append(names, fmt.Sprint("A/", i)), append(paths, path)
	}
	if files, err := mailPDFs(names[:3], paths[:3]); err != nil || len(files) != 3 || files[2].Name != "A-2.pdf" {
		t.Errorf("three: %v %v", files, err)
	}
	files, err := mailPDFs(names, paths)
	if err != nil || len(files) != 1 || files[0].Name != mailZipFile {
		t.Fatalf("four: %v %v", files, err)
	}
	content, _ := files[0].Content()
	z, err := zip.NewReader(bytes.NewReader(content), int64(len(content)))
	if err != nil || len(z.File) != 4 || z.File[3].Name != "A-3.pdf" {
		t.Errorf("zip: %v %v", z, err)
	}
}

// TestMailBibTeX checks the names and the order: preferred aliases, also in crossref; a
// parent once and last; nothing of the library's own.
func TestMailBibTeX(t *testing.T) {
	saved, savedOld := entryCache, Library.OldKeys
	defer func() { entryCache, Library.OldKeys = saved, savedOld }()
	Library.OldKeys = newOldKeysTable()
	entry := func(key string, fields map[string]string) *TBibTeXEntry {
		return &TBibTeXEntry{Key: key, Fields: fields}
	}
	entryCache = map[string]*TBibTeXEntry{
		"EP-1": entry("EP-1", map[string]string{"entrytype": "proceedings", "title": "The Book", "year": "2024", "preferredalias": "Book-2024"}),
		"EP-2": entry("EP-2", map[string]string{"entrytype": "inproceedings", "title": "One", "crossref": "EP-1", "preferredalias": "One-2024", "researchgate": "123"}),
		"EP-3": entry("EP-3", map[string]string{"entrytype": "inproceedings", "title": "Two", "crossref": "EP-1"}),
	}
	keys := []string{"EP-1", "EP-2", "EP-3"}
	bib := mailBibTeX(keys)
	at := func(s string) int { return strings.Index(bib, s) }
	if !(at("{One-2024,") >= 0 && at("{One-2024,") < at("{EP-3,") && at("{EP-3,") < at("{Book-2024,")) ||
		strings.Count(bib, "{Book-2024,") != 1 || strings.Contains(bib, "EP-1") || strings.Contains(bib, "researchgate") || strings.Contains(bib, "preferredalias") {
		t.Error(bib)
	}
	if !strings.Contains(bib, "{Book-2024}") {
		t.Error("crossref not by alias:\n" + bib)
	}
}

// TestDraftEither: directly only when there surely is no draft, and the agent did not refuse.
func TestDraftEither(t *testing.T) {
	for _, c := range []struct {
		lukani, direct error
		directly       bool
		said, problem  string
	}{
		{nil, nil, false, "through Lukani", ""},
		{fmt.Errorf("mail %w", drafting.ErrNotReady), nil, true, "went directly", ""},
		{errors.New("no broker"), nil, true, "no broker", ""},
		{errors.New("no broker"), errors.New("no login"), true, "", "no login"},
		{fmt.Errorf("mail %w: too large", drafting.ErrDeclined), nil, false, "", "too large"},
		{fmt.Errorf("mail %w", drafting.ErrNoAnswer), nil, false, "", "already"},
	} {
		directly := false
		said, err := draftEither(drafting.TEmail{}, func(drafting.TEmail) error { return c.lukani }, func(drafting.TEmail) (string, error) {
			directly = true
			return "Done.", c.direct
		})
		if directly != c.directly || (err != nil) != (c.problem != "") || !strings.Contains(said, c.said) || err != nil && !strings.Contains(err.Error(), c.problem) {
			t.Errorf("%v: directly %v, %q, %v", c.lukani, directly, said, err)
		}
	}
}

// TestMailDirectProblem: what is wrong in the settings is told before anything is made.
func TestMailDirectProblem(t *testing.T) {
	accessForTest(t)
	saved := mailDrafts
	defer func() { mailDrafts = saved }()
	mailDrafts = nil
	if _, err := draftMail(TMailRequest{Keys: []string{"EP-1"}, BibFile: true, Signed: new(bool)}); err == nil || !strings.Contains(err.Error(), "mail_drafts") {
		t.Errorf("no setting: %v", err)
	}
	folder := t.TempDir()
	file := filepath.Join(folder, "Servers.fil")
	os.WriteFile(file, []byte("server here:\n hostname \"127.0.0.1\";\n username \"me@example.org\";\n password \"x\";\nend;\n"), 0o600) //nolint:errcheck
	mailDrafts = &maildraft.TSettings{ServersFile: file, Server: "here", Signature: "work"}
	if mailDirectProblem() == nil {
		t.Error("a signature that is not there")
	}
	os.WriteFile(filepath.Join(folder, "work.sig"), []byte("Regards\n"), 0o600) //nolint:errcheck
	if err := mailDirectProblem(); err != nil {
		t.Error(err)
	}
	if found := mailIdentities(false); len(found) != 1 || found[0].From != "me@example.org" || found[0].Label != "" {
		t.Errorf("without identities: %+v", found)
	}
	identities := filepath.Join(folder, "identities.config")
	os.WriteFile(identities, []byte("identity ACM:\n from \"a@example.org\";\n signature \"work.sig\";\n server \"here\";\n drafts \"Drafts\";\nend;\n"), 0o600) //nolint:errcheck
	mailDrafts = &maildraft.TSettings{ServersFile: file, IdentitiesFile: identities, Identity: "ACM"}
	if err := mailDirectProblem(); err != nil {
		t.Error(err)
	}
	if found := mailIdentities(false); len(found) != 1 || found[0] != (maildraft.TIdentity{Label: "ACM", From: "a@example.org", Usual: true}) {
		t.Errorf("identities: %+v", found)
	}
	if got := mailSignature("ACM"); got != "Regards" {
		t.Errorf("signature: %q", got)
	}
	if _, err := draftMail(TMailRequest{Keys: []string{"EP-1"}, BibFile: true}); err == nil || !strings.Contains(err.Error(), "reload") {
		t.Errorf("a page that says nothing of the signature: %v", err)
	}
}

// TestDraftThroughLukani asks a stand-in for the agent for e-mails, in an environment of the
// test's own; skipped without a local broker.
func TestDraftThroughLukani(t *testing.T) {
	saved := mailEnvironment
	defer func() { mailEnvironment = saved }()
	mailEnvironment = "test-" + lukani.NewID()[:8]
	bus, err := lukani.Connect(mailAgent, mailEnvironment)
	if err != nil {
		t.Skip("no local broker:", err)
	}
	defer bus.Close()
	m := drafting.TEmail{To: []string{"Zoë <zoe@example.org>"}, Subject: "Papers", Text: "Hello\n", Unsigned: true,
		Files: []files.TFile{files.NewFile("a.pdf", []byte("%PDF-1.4 x"))}}
	if err := draftThroughLukani(m); !errors.Is(err, drafting.ErrNotReady) {
		t.Errorf("no agent: %v", err)
	}
	var got maildraft.TDraft
	var refuse error
	direct := drafting.NewDirect(maildraft.TSettings{}).PuttingWith(func(d maildraft.TDraft) (string, error) { got = d; return "Drafts", refuse })
	bus.Describe(lukani.AnySize, "*/*")
	promise, err := drafting.Serve(bus, direct, func(drafting.TEmail, string, error) {})
	if err != nil {
		t.Fatal(err)
	}
	if err := bus.StandReady(promise); err != nil {
		t.Fatal(err)
	}
	defer bus.StopStandingReady() //nolint:errcheck
	if err := draftThroughLukani(m); err != nil {
		t.Fatal(err)
	}
	if err := drafting.PostIdentities(bus, []maildraft.TIdentity{{Label: "ACM", From: "a@example.org", Usual: true}, {Label: "TU", From: "t@example.org"}}); err != nil {
		t.Fatal(err)
	}
	defer drafting.RemoveIdentities(bus) //nolint:errcheck
	if found := mailIdentities(true); len(found) != 2 || found[0] != (maildraft.TIdentity{Label: "ACM", From: "a@example.org", Usual: true}) {
		t.Errorf("identities of the agent: %+v", found)
	}
	if got.Subject != "Papers" || got.Text != "Hello\n" || len(got.To) != 1 || got.To[0].Name != "Zoë" || len(got.Files) != 1 || string(got.Files[0].Data) != "%PDF-1.4 x" {
		t.Errorf("%+v", got)
	}
	m.DraftName, m.Producer = "a1", lukaniAgent // both ways give a draft the same name
	if err := draftThroughLukani(m); err != nil || got.Name == "" {
		t.Errorf("no name: %v %q", err, got.Name)
	}
	named := got.Name
	if err := direct.Draft(m); err != nil || got.Name != named {
		t.Errorf("directly %v %q, through Lukani %q", err, got.Name, named)
	}
	refuse = errors.New("too large")
	if err := draftThroughLukani(m); !errors.Is(err, drafting.ErrDeclined) {
		t.Errorf("refused: %v", err)
	}
}
