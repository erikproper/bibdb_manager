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
 * This file chooses what goes into the e-mail. Making it and logging in to the server is
 * Lukani's package drafting, with two ways (a switch on the Status tab; Erik, 2026-12-17):
 * directly, from this program, to the server of the setting mail_drafts; or through Lukani,
 * whose agent for e-mails has settings of its own. When that agent cannot be asked, the
 * draft goes directly. Not when it declined, nor when it did not answer: then there can be
 * a draft already.
 *
 * The form names each e-mail, so saving it again replaces its earlier draft, whichever way
 * that went (Erik, 2026-12-17); one changed in the mail program stays. Lukani's maildraft
 * does that.
 *
 * Creator: Henderik A. Proper (e.proper@acm.org), Luxembourg, in collaboration with Claude.ai
 *
 * Version of: 17.12.2026
 *
 */

package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/mail"
	"os"
	"strings"
	"time"

	"github.com/erikproper/lukani/go/lukani"
	"github.com/erikproper/lukani/go/lukani/drafting"
	"github.com/erikproper/lukani/go/lukani/files"
	"github.com/erikproper/lukani/go/maildraft"
)

const (
	maxLoosePDFs    = 3               // more PDFs than this go in one zip
	largeMail       = 20 << 20        // many mail servers refuse a larger mail: the form warns
	mailAgent       = "mail"          // the agent for e-mails on Lukani
	mailAgentTakes  = 6 * time.Minute // it gives the mail server 5 for a large draft
	mailLibraryWait = 15 * time.Second
	mailLibraryPoll = 200 * time.Millisecond
	mailBibFile     = "references.bib"
	mailZipFile     = "papers.zip"
)

// mailDrafts is the setting mail_drafts: where "Prepare e-mail" puts its drafts when it does
// that directly, and who they are from (the identities); set by loadBibTeXFolders. nil: not given.
var mailDrafts *maildraft.TSettings

// TMailRequest is an e-mail to make, as the form sends it.
type TMailRequest struct {
	To        string   `json:"to"`
	Subject   string   `json:"subject"`
	Text      string   `json:"text"`
	Keys      []string `json:"keys"`
	BibInText bool     `json:"bib_in_text"`
	BibFile   bool     `json:"bib_file"`
	PDFs      bool     `json:"pdfs"`
	Identity  string   `json:"identity"` // the label of who it is from; empty: the usual one
	Signed    *bool    `json:"signed"`   // with that identity's signature; nil: a page of before v30.404
	Draft     string   `json:"draft"`    // the form's name for this e-mail: a draft saved before with it is replaced; empty: always a new one

	textOnly bool // the text can do without any of these three, and without entries: a proposed one (agent_propose_email.go)
}

// draftReplaced tells what saving the same e-mail again does.
const draftReplaced = " Saving again replaces it, unless you changed it in your mail program: then that one stays next to the new one."

// TMailIdentity is who an e-mail can be from, as the form shows it.
type TMailIdentity struct {
	Label string `json:"label"`
	From  string `json:"from"`
	Usual bool   `json:"usual"`

	Signature string `json:"signature"` // its text, to be shown
}

// TMailEntry is an entry as the form shows it.
type TMailEntry struct {
	Key   string `json:"key"`
	Name  string `json:"name"` // its preferred alias, or its key
	Title string `json:"title"`
	PDF   int64  `json:"pdf"` // the size of its PDF; 0: it has none
	Found bool   `json:"found"`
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
func mailPDFs(names, paths []string) ([]files.TFile, error) {
	var pdfs []files.TFile
	for i, path := range paths {
		pdf, err := files.FromDisk(path)
		if err != nil {
			return nil, err
		}
		pdf.Name = mailFileName(names[i]) + ".pdf"
		pdfs = append(pdfs, pdf)
	}
	if len(pdfs) <= maxLoosePDFs {
		return pdfs, nil
	}
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for _, pdf := range pdfs {
		content, err := pdf.Content()
		if err != nil {
			return nil, err
		}
		w, err := z.CreateHeader(&zip.FileHeader{Name: pdf.Name, Method: zip.Deflate, Modified: time.Now()})
		if err == nil {
			_, err = w.Write(content)
		}
		if err != nil {
			return nil, err
		}
	}
	if err := z.Close(); err != nil {
		return nil, err
	}
	return []files.TFile{files.NewFile(mailZipFile, buf.Bytes())}, nil
}

// --- the two ways ---

// mailDirectProblem says why a draft cannot go directly, as far as the settings tell.
func mailDirectProblem() error {
	if mailDrafts == nil {
		return fmt.Errorf(`no mail server set: give "mail_drafts" in %s%s, e.g. {"servers_file": "~/Filters/Servers.fil", "identities_file": "~/Nextcloud/Systems/Config/identities.config", "identity": "ACM"}`,
			bibTeXBaseName, SettingsFileExtension)
	}
	return mailDrafts.Check()
}

// draftDirectly puts the draft on the server of the settings, and says where it is.
func draftDirectly(m drafting.TEmail) (string, error) {
	if err := mailDirectProblem(); err != nil {
		return "", err
	}
	folder, err := drafting.NewDirect(*mailDrafts).Put(m)
	if err != nil {
		return "", err
	}
	server := mailDrafts.Server
	if of, err := mailDrafts.For(m.Identity); err == nil {
		server = of.Server
	}
	return fmt.Sprintf("The draft is in %s on %s.", folder, server), nil
}

// mailEnvironment is where on Lukani the agent for e-mails is; a test uses one of its own.
var mailEnvironment = lukani.DefaultWeb

// withMailAgent runs f with the way through Lukani.
func withMailAgent(f func(*drafting.TViaLukani) error) error {
	bus, err := lukani.ConnectAs(lukaniAgent+"-mail-"+lukani.NewID()[:8], lukaniAgent, mailEnvironment)
	if err != nil {
		return err
	}
	defer bus.Close()
	answers, err := bus.ListenForAnswers()
	if err != nil {
		return err
	}
	return f(drafting.NewViaLukani(bus, answers, mailAgent, mailAgentTakes))
}

// draftThroughLukani has the agent for e-mails make the draft.
func draftThroughLukani(m drafting.TEmail) error {
	return withMailAgent(func(via *drafting.TViaLukani) error { return via.Draft(m) })
}

// mailSignature is the text of the signature of the identity with this label, read afresh;
// "" when it has none, or it cannot be read here.
func mailSignature(label string) string {
	if mailDrafts == nil {
		return ""
	}
	of, err := mailDrafts.For(label)
	if err != nil {
		return ""
	}
	text, _ := of.Signed("", "")
	return strings.Trim(text, "\r\n")
}

// mailIdentities are who an e-mail can be from: those of the agent for e-mails, or, when it
// is not asked or not there, those of the settings. Without any, a direct e-mail is from the
// sender of the settings, as an identity without a label.
func mailIdentities(throughLukani bool) []maildraft.TIdentity {
	var identities []maildraft.TIdentity
	if throughLukani {
		err := withMailAgent(func(via *drafting.TViaLukani) (err error) {
			identities, err = via.Identities()
			return err
		})
		if err == nil {
			return identities
		}
	}
	if mailDrafts == nil {
		return nil
	}
	identities, _ = mailDrafts.Identities()
	if len(identities) == 0 {
		if sender, err := mailDrafts.Sender(); err == nil {
			return []maildraft.TIdentity{{From: sender.Address, Usual: true}}
		}
	}
	return identities
}

// draftEither makes the draft through Lukani, and directly when that made none because the
// agent could not be asked.
func draftEither(m drafting.TEmail, throughLukani func(drafting.TEmail) error, directly func(drafting.TEmail) (string, error)) (string, error) {
	err := throughLukani(m)
	switch {
	case err == nil:
		return "The draft is in your mailbox (through Lukani).", nil
	case errors.Is(err, drafting.ErrDeclined):
		return "", fmt.Errorf("Lukani's e-mail service made no draft: %w", err)
	case errors.Is(err, drafting.ErrNoAnswer):
		return "", fmt.Errorf("Lukani's e-mail service did not answer in time: the draft may be in your mailbox already, or still come. Look there before you try again")
	}
	said, directErr := directly(m)
	if directErr != nil {
		return "", fmt.Errorf("no draft made. Through Lukani: %v. Directly: %v", err, directErr)
	}
	return said + fmt.Sprintf(" It went directly, as Lukani's e-mail service could not be asked (%v).", err), nil
}

// --- the web UI ---

// draftMail makes the e-mail asked for and puts it in the drafts folder; it says what it did.
func draftMail(req TMailRequest) (string, error) {
	includes := req.BibInText || req.BibFile || req.PDFs
	if !includes && !req.textOnly {
		return "", fmt.Errorf("choose at least one: BibTeX in the text, BibTeX attached, or the PDFs")
	}
	if len(req.Keys) == 0 && (includes || !req.textOnly) {
		return "", fmt.Errorf("no entries chosen")
	}
	if req.Signed == nil { // not left out silently (Erik, 2026-12-17)
		return "", fmt.Errorf("no draft made: this page is of an older version, and does not say whether you want a signature. Copy what you typed, and reload the page")
	}
	throughLukani := agentAccess().MailThroughLukani
	if !throughLukani {
		if err := mailDirectProblem(); err != nil {
			return "", err
		}
	}
	m := drafting.TEmail{Subject: req.Subject, Identity: req.Identity, Unsigned: !*req.Signed,
		DraftName: req.Draft, Producer: lukaniAgent} // the producer as on Lukani: both ways find each other's drafts
	if strings.TrimSpace(req.To) != "" {
		to, err := mail.ParseAddressList(req.To)
		if err != nil {
			return "", fmt.Errorf("To is not a list of e-mail addresses, with commas between them (%v)", err)
		}
		for _, address := range to {
			m.To = append(m.To, address.String())
		}
	}
	var gone, names, paths []string
	bib := ""
	fromLibrary := withLibraryForMail
	if !includes { // the library is not needed
		fromLibrary = func(func()) error { return nil }
	}
	err := fromLibrary(func() {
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
	m.Text = strings.TrimRight(req.Text, " \t\r\n") + "\n"
	if req.BibInText {
		m.Text = strings.TrimLeft(m.Text+"\n"+bib, "\n")
	}
	if req.BibFile {
		file := files.NewFile(mailBibFile, []byte(bib))
		file.MediaType = "text/plain; charset=utf-8"
		m.Files = append(m.Files, file)
	}
	if req.PDFs {
		pdfs, err := mailPDFs(names, paths)
		if err != nil {
			return "", err
		}
		m.Files = append(m.Files, pdfs...)
	}
	if throughLukani {
		return draftEither(m, draftThroughLukani, draftDirectly)
	}
	return draftDirectly(m)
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
		if req.Draft != "" {
			said += draftReplaced
		}
		fmt.Fprint(rw, said)
		return
	}
	out := struct {
		Problem string       `json:"problem"`
		Lukani  bool         `json:"lukani"` // through Lukani; else directly, to:
		Large   int64        `json:"large"`
		Loose   int          `json:"loose"`
		Entries []TMailEntry `json:"entries"`

		Identities []TMailIdentity `json:"identities"`
	}{Large: largeMail, Loose: maxLoosePDFs, Entries: []TMailEntry{}, Identities: []TMailIdentity{}, Lukani: agentAccess().MailThroughLukani}
	if !out.Lukani {
		if err := mailDirectProblem(); err != nil {
			out.Problem = err.Error()
		}
	}
	for _, identity := range mailIdentities(out.Lukani) {
		out.Identities = append(out.Identities, TMailIdentity{Label: identity.Label, From: identity.From, Usual: identity.Usual, Signature: mailSignature(identity.Label)})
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
