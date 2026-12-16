// Tests of "Prepare e-mail" (mail_draft.go): the BibTeX, the message and the IMAP draft.

package main

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/emersion/go-imap"
	"github.com/emersion/go-imap/backend/memory"
	"github.com/emersion/go-imap/client"
	"github.com/emersion/go-imap/server"
)

// TestMailMessage checks that a message reads back as it was made.
func TestMailMessage(t *testing.T) {
	pdf := bytes.Repeat([]byte{0, 1, 2, 250, 13, 10}, 100)
	subject := "Référence " + strings.Repeat("über die Maßen ", 12) + "\r\nBcc: other@example.org"
	from := &mail.Address{Address: "me@example.org"}
	raw, err := mailMessage(from, []*mail.Address{{Name: "Zoë", Address: "zoe@example.org"}}, subject, "Hallo Zoë,\n@book{x,\n}\n",
		[]TMailFile{{"Müller-2024.pdf", "application/pdf", pdf}})
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(string(raw), "\r\n") {
		if len(line) > 200 || strings.Contains(line, "\n") {
			t.Errorf("line too long or with a bare newline: %q", line)
		}
	}
	m, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := new(mime.WordDecoder).DecodeHeader(m.Header.Get("Subject")); got != strings.Join(strings.Fields(subject), " ") {
		t.Errorf("subject %q", got)
	}
	if m.Header.Get("Bcc") != "" {
		t.Error("a newline in the subject made a header")
	}
	if to, err := m.Header.AddressList("To"); err != nil || to[0].Name != "Zoë" {
		t.Errorf("to: %v %v", to, err)
	}
	_, params, _ := mime.ParseMediaType(m.Header.Get("Content-Type"))
	parts := multipart.NewReader(m.Body, params["boundary"])
	text, err := parts.NextRawPart()
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := io.ReadAll(quotedprintable.NewReader(text)); string(b) != "Hallo Zoë,\r\n@book{x,\r\n}\r\n" {
		t.Errorf("text %q", b)
	}
	file, err := parts.NextPart()
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := io.ReadAll(base64.NewDecoder(base64.StdEncoding, file)); !bytes.Equal(b, pdf) || file.FileName() != "Müller-2024.pdf" {
		t.Errorf("attachment %s: %d bytes", file.FileName(), len(b))
	}
}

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
	z, err := zip.NewReader(bytes.NewReader(files[0].Data), int64(len(files[0].Data)))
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

// TestPutMailDraft puts a draft on an IMAP server in memory, by the settings.
func TestPutMailDraft(t *testing.T) {
	be := memory.New()
	s := server.New(be)
	s.AllowInsecureAuth = true
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go s.Serve(listener) //nolint:errcheck
	defer s.Close()
	user, _ := be.Login(nil, "username", "password")
	user.CreateMailbox("Concepts") //nolint:errcheck

	port := listener.Addr().(*net.TCPAddr).Port
	file := filepath.Join(t.TempDir(), "Servers.fil")
	define := func(password string) {
		os.WriteFile(file, fmt.Appendf(nil, "server here:\n hostname \"127.0.0.1\";\n username \"username\";\n password %q;\n port %d;\nend;\n", password, port), 0600)
	}
	define("password")
	saved := mailDrafts
	defer func() { mailDrafts = saved }()
	mailDrafts = &TMailDrafts{ServersFile: file, Server: "here", Folder: "Concepts"}
	if _, _, err := mailServer(); err == nil || !strings.Contains(err.Error(), "from") {
		t.Errorf("no sender's address: %v", err)
	}
	mailDrafts.From = "Me <me@example.org>"
	srv, from, err := mailServer()
	if err != nil {
		t.Fatal(err)
	}
	message, _ := mailMessage(from, nil, "Papers", "Hello\n", nil)
	if folder, err := putMailDraft(srv, "Concepts", message); err != nil || folder != "Concepts" {
		t.Fatal(folder, err)
	}
	if _, err := putMailDraft(srv, "Nowhere", message); err == nil {
		t.Error("a folder that is not there took the draft")
	}

	c, err := client.Dial(listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Logout()                //nolint:errcheck
	c.Login("username", "password") //nolint:errcheck
	if box, err := c.Select("Concepts", true); err != nil || box.Messages != 1 {
		t.Fatal(box, err)
	}
	set := new(imap.SeqSet)
	set.AddNum(1)
	got := make(chan *imap.Message, 1)
	if err := c.Fetch(set, []imap.FetchItem{imap.FetchFlags, imap.FetchEnvelope}, got); err != nil {
		t.Fatal(err)
	}
	m := <-got
	if m.Envelope.Subject != "Papers" || !strings.Contains(strings.Join(m.Flags, " "), imap.DraftFlag) {
		t.Errorf("%q %v", m.Envelope.Subject, m.Flags)
	}

	define("secret-wrong")
	srv, _, _ = mailServer()
	if _, err := putMailDraft(srv, "Concepts", message); err == nil || strings.Contains(err.Error(), "secret-wrong") {
		t.Errorf("wrong password: %v", err)
	}
	mailDrafts.Server = "elsewhere"
	if _, _, err := mailServer(); err == nil {
		t.Error("a server that is not defined")
	}
	mailDrafts = nil
	if _, err := draftMail(TMailRequest{Keys: []string{"EP-1"}, BibFile: true}); err == nil || !strings.Contains(err.Error(), "mail_drafts") {
		t.Errorf("no setting: %v", err)
	}
}
