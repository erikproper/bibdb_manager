/*
 *
 * Module:    bibdb_manager
 * Component:
 * - service
 *   - mail_draft
 *
 * "Prepare e-mail" in the search tabs (Erik, 2026-12-16): an e-mail with the chosen
 * entries, as a BibTeX extract (in the text and/or attached) and/or their PDFs (more than
 * maxLoosePDFs: in one zip), put as a draft in a folder of an IMAP server. That works with
 * every mail program, on every OS; the user finishes and sends it there. Nothing is sent
 * from here.
 *
 * Entries and PDF files go by their preferred alias (an entry without one: its key).
 *
 * The settings (mail_drafts) say which server, which folder, and which file has the
 * servers' logins. That file is in the grammar of the shared package serverconfig
 * (Servers.fil, as mailfilters and organise_files use): never parse it here.
 *
 * Creator: Henderik A. Proper (e.proper@acm.org), Luxembourg, in collaboration with Claude.ai
 *
 * Version of: 16.12.2026
 *
 */

package main

import (
	"archive/zip"
	"bytes"
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net"
	"net/http"
	"net/mail"
	"net/textproto"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/emersion/go-imap"
	"github.com/emersion/go-imap/client"
	"github.com/erikproper/serverconfig"
)

const (
	maxLoosePDFs     = 3        // more PDFs than this go in one zip
	largeMail        = 20 << 20 // many mail servers refuse a larger mail: the form warns
	mailDialTimeout  = 20 * time.Second
	mailStoreTimeout = 5 * time.Minute // a command, so also the upload of a large draft
	mailLibraryWait  = 15 * time.Second
	mailLibraryPoll  = 200 * time.Millisecond
	mailBibFile      = "references.bib"
	mailZipFile      = "papers.zip"
	defaultDrafts    = "Drafts"
)

// TMailDrafts is the setting mail_drafts: where "Prepare e-mail" puts its drafts.
type TMailDrafts struct {
	ServersFile string `json:"servers_file"`     // the file with the servers' logins (serverconfig), e.g. ~/Filters/Servers.fil
	Server      string `json:"server"`           // which of its servers, e.g. fastmail
	Folder      string `json:"folder,omitempty"` // absent: the folder the server marks as the one for drafts
	From        string `json:"from,omitempty"`   // the sender; absent: the server's user name, when it is an address
}

// mailDrafts is the setting mail_drafts; set by loadBibTeXFolders. nil: no e-mails.
var mailDrafts *TMailDrafts

// TMailRequest is an e-mail to make, as the form sends it.
type TMailRequest struct {
	To        string   `json:"to"`
	Subject   string   `json:"subject"`
	Text      string   `json:"text"`
	Keys      []string `json:"keys"`
	BibInText bool     `json:"bib_in_text"`
	BibFile   bool     `json:"bib_file"`
	PDFs      bool     `json:"pdfs"`
}

// TMailFile is an attachment.
type TMailFile struct {
	Name string
	Type string
	Data []byte
}

// TMailEntry is an entry as the form shows it.
type TMailEntry struct {
	Key   string `json:"key"`
	Name  string `json:"name"` // its preferred alias, or its key
	Title string `json:"title"`
	PDF   int64  `json:"pdf"` // the size of its PDF; 0: it has none
	Found bool   `json:"found"`
}

// mailServer is the server for the drafts, with its login, and the sender's address.
func mailServer() (*serverconfig.TServer, *mail.Address, error) {
	d := mailDrafts
	if d == nil || d.ServersFile == "" || d.Server == "" {
		return nil, nil, fmt.Errorf(`no mail server set: give "mail_drafts" in %s%s, e.g. {"servers_file": "~/Filters/Servers.fil", "server": "fastmail", "folder": "Drafts"}`,
			bibTeXBaseName, SettingsFileExtension)
	}
	servers, err := serverconfig.ParseFile(expandHome(d.ServersFile))
	if err != nil {
		return nil, nil, err
	}
	srv := servers[d.Server]
	if srv == nil {
		return nil, nil, fmt.Errorf("%s defines no server %s", d.ServersFile, d.Server)
	}
	from := d.From
	if from == "" {
		from = srv.Username
	}
	address, err := mail.ParseAddress(from)
	if err != nil {
		return nil, nil, fmt.Errorf(`the user name on %s is no e-mail address: give "from" in the setting mail_drafts`, d.Server)
	}
	return srv, address, nil
}

// --- the BibTeX extract ---

// mailName is the name an entry goes by in an e-mail: its preferred alias, or its key.
func mailName(key string) string {
	if alias := Library.PreferredKey(key); alias != "" {
		return alias
	}
	return key
}

// mailEntryBibTeX renders entry under its mail name, its crossref (if any) under the
// parent's. Fields for the library's own use are left out, as in renderAsBibTeX.
func mailEntryBibTeX(entry, parent *TBibTeXEntry, crossref string) string {
	var b strings.Builder
	b.WriteString("@" + entry.EntryType() + "{" + mailName(entry.Key) + ",\n")
	if parent != nil {
		b.WriteString(FormatBibTeXFieldAssignment("", "crossref", mailName(crossref)))
	}
	for _, field := range BibTeXAllowedEntryFields[entry.EntryType()].Set().ElementsSorted() {
		if field == "crossref" || field == PreferredAliasField || renderNonExportFields.Contains(field) {
			continue
		}
		if v := Library.mergedField(entry, parent, field); v != "" {
			b.WriteString(FormatBibTeXFieldAssignment("", field, v))
		}
	}
	b.WriteString("}\n")
	return b.String()
}

// mailBibTeX is the BibTeX of these entries with their crossref parents, each once; the
// parents last, as BibTeX needs them. The library must be loaded.
func mailBibTeX(keys []string) string {
	type item struct {
		entry, parent *TBibTeXEntry
		crossref      string
	}
	var items []item
	isParent, seen := map[string]bool{}, map[string]bool{}
	for i := 0; i < len(keys); i++ { // grows by the parents
		key := keys[i]
		entry := loadEntryFromDb(key)
		if seen[key] || !entry.Exists() {
			continue
		}
		seen[key] = true
		parent, crossref := Library.resolveParent(entry)
		items = append(items, item{entry, parent, crossref})
		if parent != nil {
			isParent[crossref] = true
			keys = append(keys[:len(keys):len(keys)], crossref)
		}
	}
	var out []string
	for _, parents := range []bool{false, true} {
		for _, it := range items {
			if isParent[it.entry.Key] == parents {
				out = append(out, mailEntryBibTeX(it.entry, it.parent, it.crossref))
			}
		}
	}
	return strings.Join(out, "\n")
}

// withLibraryForMail runs f while the library is loaded and no job is busy with it; for a
// short job it waits.
func withLibraryForMail(f func()) error {
	for waited := time.Duration(0); !libraryLock.TryRLock(); waited += mailLibraryPoll {
		if waited >= mailLibraryWait {
			return fmt.Errorf("a job is busy with the library: try again when it is done")
		}
		time.Sleep(mailLibraryPoll)
	}
	defer libraryLock.RUnlock()
	webRenderMu.Lock()
	defer webRenderMu.Unlock()
	if serviceLibraryLevel == libraryNotLoaded || entryCache == nil {
		return fmt.Errorf("the library is not loaded yet: try again in a moment")
	}
	f()
	return nil
}

// --- the message ---

// mailFileName makes a name fit for a file on every OS.
func mailFileName(name string) string {
	return strings.Map(func(r rune) rune {
		if r < ' ' || strings.ContainsRune(`/\:*?"<>|`, r) {
			return '-'
		}
		return r
	}, name)
}

// mailPDFs are the PDFs (name without extension → path) as attachments: loose, or more
// than maxLoosePDFs in one zip.
func mailPDFs(names, paths []string) ([]TMailFile, error) {
	var files []TMailFile
	for i, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		files = append(files, TMailFile{mailFileName(names[i]) + ".pdf", "application/pdf", data})
	}
	if len(files) <= maxLoosePDFs {
		return files, nil
	}
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for _, f := range files {
		w, err := z.CreateHeader(&zip.FileHeader{Name: f.Name, Method: zip.Deflate, Modified: time.Now()})
		if err == nil {
			_, err = w.Write(f.Data)
		}
		if err != nil {
			return nil, err
		}
	}
	if err := z.Close(); err != nil {
		return nil, err
	}
	return []TMailFile{{mailZipFile, "application/zip", buf.Bytes()}}, nil
}

// mailMessage makes the message: the text, and the attachments.
func mailMessage(from *mail.Address, to []*mail.Address, subject, text string, files []TMailFile) ([]byte, error) {
	var buf bytes.Buffer
	header := func(name, value string) { fmt.Fprintf(&buf, "%s: %s\r\n", name, value) }
	header("From", from.String())
	if len(to) > 0 {
		var list []string
		for _, a := range to {
			list = append(list, a.String())
		}
		header("To", strings.Join(list, ",\r\n "))
	}
	// One line, its encoded words (at most 75 characters each) on lines of their own.
	subject = mime.QEncoding.Encode("utf-8", strings.Join(strings.Fields(subject), " "))
	header("Subject", strings.ReplaceAll(subject, "?= =?", "?=\r\n =?"))
	header("Date", time.Now().Format(time.RFC1123Z))
	_, domain, _ := strings.Cut(from.Address, "@")
	header("Message-ID", "<"+strings.ToLower(rand.Text())+"@"+domain+">")
	header("MIME-Version", "1.0")

	textHeader := textproto.MIMEHeader{"Content-Type": {"text/plain; charset=utf-8"}, "Content-Transfer-Encoding": {"quoted-printable"}}
	writeText := func(w io.Writer) error {
		q := quotedprintable.NewWriter(w)
		if _, err := io.WriteString(q, strings.ReplaceAll(text, "\r\n", "\n")); err != nil {
			return err
		}
		return q.Close()
	}
	if len(files) == 0 {
		for name, v := range textHeader {
			header(name, v[0])
		}
		buf.WriteString("\r\n")
		err := writeText(&buf)
		return buf.Bytes(), err
	}

	m := multipart.NewWriter(&buf)
	header("Content-Type", "multipart/mixed; boundary="+m.Boundary())
	buf.WriteString("\r\n")
	part, err := m.CreatePart(textHeader)
	if err == nil {
		err = writeText(part)
	}
	if err != nil {
		return nil, err
	}
	for _, f := range files {
		part, err := m.CreatePart(textproto.MIMEHeader{
			"Content-Type":              {f.Type},
			"Content-Disposition":       {mime.FormatMediaType("attachment", map[string]string{"filename": f.Name})},
			"Content-Transfer-Encoding": {"base64"}})
		if err != nil {
			return nil, err
		}
		const lineBytes = 57 // 76 characters in base64
		line := make([]byte, base64.StdEncoding.EncodedLen(lineBytes))
		for data := f.Data; len(data) > 0; {
			n := min(lineBytes, len(data))
			base64.StdEncoding.Encode(line, data[:n])
			part.Write(line[:base64.StdEncoding.EncodedLen(n)]) //nolint:errcheck // a buffer
			io.WriteString(part, "\r\n")                        //nolint:errcheck
			data = data[n:]
		}
	}
	err = m.Close()
	return buf.Bytes(), err
}

// --- the IMAP server ---

// putMailDraft puts message in the server's drafts folder, and says which folder that is.
func putMailDraft(srv *serverconfig.TServer, folder string, message []byte) (string, error) {
	port := srv.Port
	useTLS := srv.SSL != "" // as mailfilters and organise_files read it
	if port == 0 {
		port = 143
		if useTLS {
			port = 993
		}
	}
	addr := net.JoinHostPort(srv.Hostname, strconv.Itoa(port))
	dialer := &net.Dialer{Timeout: mailDialTimeout}
	var c *client.Client
	var err error
	if useTLS {
		c, err = client.DialWithDialerTLS(dialer, addr, &tls.Config{ServerName: srv.Hostname})
	} else {
		c, err = client.DialWithDialer(dialer, addr)
	}
	if err != nil {
		return "", fmt.Errorf("cannot reach %s: %w", addr, err)
	}
	defer c.Logout() //nolint:errcheck
	c.Timeout = mailStoreTimeout
	if err := c.Login(srv.Username, srv.Password); err != nil {
		return "", fmt.Errorf("cannot log in to %s: %w", srv.Hostname, err)
	}
	if folder == "" {
		folder = markedDraftsFolder(c)
	}
	if err := c.Append(folder, []string{imap.DraftFlag, imap.SeenFlag}, time.Now(), bytes.NewBuffer(message)); err != nil {
		return "", fmt.Errorf("%s did not take the draft in %s: %w", srv.Hostname, folder, err)
	}
	return folder, nil
}

// markedDraftsFolder is the folder that the server marks as the one for drafts (RFC 6154),
// or the usual name.
func markedDraftsFolder(c *client.Client) string {
	boxes := make(chan *imap.MailboxInfo, 50)
	done := make(chan error, 1)
	go func() { done <- c.List("", "*", boxes) }()
	folder := ""
	for box := range boxes {
		for _, a := range box.Attributes {
			if strings.EqualFold(a, imap.DraftsAttr) && folder == "" {
				folder = box.Name
			}
		}
	}
	<-done
	if folder == "" {
		return defaultDrafts
	}
	return folder
}

// --- the web UI ---

// draftMail makes the e-mail asked for and puts it in the drafts folder; it says what it did.
func draftMail(req TMailRequest) (string, error) {
	if !req.BibInText && !req.BibFile && !req.PDFs {
		return "", fmt.Errorf("choose at least one: BibTeX in the text, BibTeX attached, or the PDFs")
	}
	if len(req.Keys) == 0 {
		return "", fmt.Errorf("no entries chosen")
	}
	srv, from, err := mailServer()
	if err != nil {
		return "", err
	}
	var to []*mail.Address
	if strings.TrimSpace(req.To) != "" {
		if to, err = mail.ParseAddressList(req.To); err != nil {
			return "", fmt.Errorf("To is not a list of e-mail addresses, with commas between them (%v)", err)
		}
	}
	var gone, names, paths []string
	bib := ""
	err = withLibraryForMail(func() {
		for _, key := range req.Keys {
			if !loadEntryFromDb(key).Exists() { // also keeps a path out of entryPDFPath
				gone = append(gone, key)
			} else if _, err := os.Stat(entryPDFPath(key)); err == nil {
				names = append(names, mailName(key))
				paths = append(paths, entryPDFPath(key))
			}
		}
		if req.BibInText || req.BibFile {
			bib = mailBibTeX(req.Keys)
		}
	})
	switch {
	case err != nil:
		return "", err
	case len(gone) > 0:
		return "", fmt.Errorf("no longer in the library: %s", strings.Join(gone, ", "))
	case req.PDFs && len(paths) == 0 && !req.BibInText && !req.BibFile:
		return "", fmt.Errorf("none of these entries has a PDF")
	}
	text := strings.TrimRight(req.Text, " \t\r\n") + "\n"
	if req.BibInText {
		text = strings.TrimLeft(text+"\n"+bib, "\n")
	}
	var files []TMailFile
	if req.BibFile {
		files = append(files, TMailFile{mailBibFile, "text/plain; charset=utf-8", []byte(bib)})
	}
	if req.PDFs {
		pdfs, err := mailPDFs(names, paths)
		if err != nil {
			return "", err
		}
		files = append(files, pdfs...)
	}
	message, err := mailMessage(from, to, req.Subject, text, files)
	if err != nil {
		return "", err
	}
	folder, err := putMailDraft(srv, mailDrafts.Folder, message)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("The draft is in %s on %s.", folder, mailDrafts.Server), nil
}

// handleMail serves the form's facts (GET /api/mail?keys=…) and makes the draft (POST).
func (w *TWebUI) handleMail(rw http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		var req TMailRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(rw, err.Error(), http.StatusBadRequest)
			return
		}
		said, err := draftMail(req)
		if err != nil {
			fmt.Fprintf(os.Stderr, "%s  e-mail: no draft made: %s\n", time.Now().Format(time.DateTime), err)
			http.Error(rw, err.Error(), http.StatusConflict)
			return
		}
		fmt.Fprint(rw, said)
		return
	}
	out := struct {
		Problem string       `json:"problem"`
		From    string       `json:"from"`
		Server  string       `json:"server"`
		Folder  string       `json:"folder"`
		Large   int64        `json:"large"`
		Loose   int          `json:"loose"`
		Entries []TMailEntry `json:"entries"`
	}{Large: largeMail, Loose: maxLoosePDFs, Entries: []TMailEntry{}}
	if _, from, err := mailServer(); err != nil {
		out.Problem = err.Error()
	} else {
		out.From, out.Server, out.Folder = from.Address, mailDrafts.Server, mailDrafts.Folder
	}
	ro, err := openReadOnly()
	if err != nil {
		http.Error(rw, err.Error(), http.StatusInternalServerError)
		return
	}
	defer ro.Close()
	for _, key := range strings.Split(r.URL.Query().Get("keys"), ",") {
		if key == "" {
			continue
		}
		e := TMailEntry{Key: key, Name: key}
		rows, err := ro.Query(`SELECT field, value FROM bib_entries WHERE entry_key = ?`, key)
		if err != nil {
			http.Error(rw, err.Error(), http.StatusInternalServerError)
			return
		}
		for rows.Next() {
			var f, v string
			if rows.Scan(&f, &v) != nil {
				continue
			}
			e.Found = true
			switch {
			case f == PreferredAliasField && v != "":
				e.Name = v
			case f == "title":
				e.Title = v
			}
		}
		rows.Close()
		if e.Found {
			if info, err := os.Stat(entryPDFPath(key)); err == nil {
				e.PDF = info.Size()
			}
		}
		out.Entries = append(out.Entries, e)
	}
	writeJSON(rw, out)
}
