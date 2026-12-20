/*
 *
 * Module:    bibdb_manager
 * Component:
 * - service
 *   - web_dblp
 *
 * The local DBLP store in the web UI (Erik, 2026-12-03):
 * - a dblp field opens the record as the local store has it (a pop-up, its BibTeX with
 *   links: the DBLP key to dblp.org, a crossref to its own record, a DOI or URL to the
 *   web), rather than dblp.org;
 * - the Search DBLP tab searches the store: by words (of the title, venue, year, authors
 *   and editors; the search_words index of the store), a DBLP key or part of one, or an
 *   ORCID. Only what a search finds is shown: the store is far too large to list (and is
 *   not in memory). A record the library holds has a fixed tick; one it does not can be
 *   ticked, which adds it (-add_dblp_entry: preferred key, checks), after which its tick
 *   is fixed too.
 * The agents' bib_dblp searches by words the same way (dblpFind).
 *
 * Creator: Henderik A. Proper (e.proper@acm.org), Luxembourg, in collaboration with Claude.ai
 *
 * Version of: 03.12.2026
 *
 */

package main

import (
	"fmt"
	"html"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
)

const (
	dblpFindLimitDefault = 200
	dblpFindLimitMax     = 200
)

// dblpSearchWords is the text of a DBLP record that search_words indexes.
func dblpSearchWords(je *TDblpJSONEntry) string {
	var parts []string
	for _, f := range []string{"title", "booktitle", "journal", "series", "year"} {
		if v := je.Fields[f]; v != "" {
			parts = append(parts, v)
		}
	}
	for _, p := range append(je.Authors, je.Editors...) {
		parts = append(parts, p.Name)
	}
	return strings.Join(parts, " ")
}

// dblpWordsMatch is query as an FTS5 match of search_words: every word, a word of three
// letters or more also as the start of a longer one ("archit" finds "architecture").
// "" when query has no words.
func dblpWordsMatch(query string) string {
	words := strings.FieldsFunc(query, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	terms := make([]string, 0, len(words))
	for _, w := range words {
		t := `"` + w + `"`
		if len([]rune(w)) >= 3 {
			t += "*"
		}
		terms = append(terms, t)
	}
	return strings.Join(terms, " ")
}

// searchDblpWords gives the DBLP keys whose words match query, the best matches first,
// from offset on, at most limit+1 (one more tells there are more). ok is false when the
// store has no word index (built before v30.298).
func searchDblpWords(query string, offset, limit int) (keys []string, ok bool) {
	match := dblpWordsMatch(query)
	if match == "" {
		return nil, true
	}
	s := dblpStmt("words")
	if s == nil {
		return nil, false
	}
	rows, err := s.Query(match, limit+1, offset)
	if err != nil {
		return nil, true
	}
	defer rows.Close()
	for rows.Next() {
		var k string
		if rows.Scan(&k) == nil {
			keys = append(keys, k)
		}
	}
	return keys, true
}

var orcidPattern = regexp.MustCompile(`^(https://orcid\.org/)?\d{4}-\d{4}-\d{4}-\d{3}[\dX]$`)

// dblpFind searches the DBLP store: an ORCID gives its records; a DBLP key its record, a
// part of a key (with a "/") the keys that contain it; anything else is searched by
// words. Gives at most limit keys from offset on (no person pages), whether there are
// more, and a note when nothing could be searched.
func dblpFind(query string, offset, limit int) (keys []string, more bool, note string) {
	query = strings.TrimSpace(query)
	var found []string
	paged := false // found starts at offset already
	switch {
	case query == "":
		return nil, false, ""
	case orcidPattern.MatchString(query):
		found = readDblpORCIDEntries(strings.TrimPrefix(query, "https://orcid.org/"))
	case strings.Contains(query, "/") && !strings.ContainsAny(query, " \t"):
		key := normalizeDblpKey(strings.TrimPrefix(strings.TrimPrefix(query, "https://dblp.org/rec/"), "https://dblp.org/rec/bibtex/"))
		key = strings.TrimSuffix(strings.TrimSuffix(key, ".html"), ".bib")
		if readDblpJSONEntry(key) != nil {
			found = []string{key}
		} else {
			found = searchDblpKeysContaining(key, offset+limit)
		}
	default:
		var ok bool
		if found, ok = searchDblpWords(query, offset, limit); ok {
			paged = true
		} else {
			// An older store: a whole title, or an author's name as DBLP has it.
			found = readDblpTitleLinks(libraryTitleHash(query))
			if len(found) == 0 {
				found = readDblpPersonEntries(query)
			}
			note = "Searching by words needs the DBLP cache's word index, which this cache does not have yet (it is built by Update cache, under Tasks, DBLP). Until then, only a whole title or an author's full name (as DBLP has it) is found."
		}
	}
	skip := offset
	if paged {
		skip = 0
	}
	for _, k := range found {
		if strings.HasPrefix(k, "homepages/") {
			continue
		}
		if skip > 0 {
			skip--
			continue
		}
		if len(keys) == limit {
			more = true
			break
		}
		keys = append(keys, k)
	}
	return keys, more, note
}

// TDblpFound is one record a DBLP search found.
type TDblpFound struct {
	DBLP       string `json:"dblp"`
	Type       string `json:"type"`
	Title      string `json:"title"`
	Authors    string `json:"authors"`
	Venue      string `json:"venue"`
	Year       string `json:"year"`
	LibraryKey string `json:"library_key,omitempty"` // the entry that holds it
	Adding     string `json:"adding,omitempty"`      // "queued", "adding", or why adding it failed
}

// dblpAdds are the records ticked in the Search DBLP tab (DBLP key → "queued", "adding",
// or why adding it failed); a record added is held by an entry, and forgotten here. Ticks
// are queued (Erik, 2026-12-04: waiting for each one was annoying): one job adds all that
// are queued, and when it ends the next job takes those ticked meanwhile. A busy service
// (another job) is tried again every few seconds.
var dblpAdds = struct {
	sync.Mutex
	state   map[string]string
	queue   []string
	running bool
	retry   bool
}{state: map[string]string{}}

const dblpAddRetry = 5 * time.Second

// kickDblpAdds starts a job for the queued records, unless one runs.
func (w *TWebUI) kickDblpAdds() {
	dblpAdds.Lock()
	if dblpAdds.running || len(dblpAdds.queue) == 0 {
		dblpAdds.Unlock()
		return
	}
	keys := dblpAdds.queue
	dblpAdds.queue, dblpAdds.running = nil, true
	for _, k := range keys {
		dblpAdds.state[k] = "adding"
	}
	dblpAdds.Unlock()
	title := "Add DBLP entry " + keys[0]
	if len(keys) > 1 {
		title = fmt.Sprintf("Add %d DBLP entries", len(keys))
	}
	err := w.service.runActionsJob(title, [][]string{append([]string{"-add_dblp_entry"}, keys...)}, false, func(int) {
		held := map[string]string{}
		if ro, err := openReadOnly(); err == nil {
			held = agentDblpLibraryKeys(ro, keys)
			ro.Close()
		}
		dblpAdds.Lock()
		for _, k := range keys {
			if held[k] != "" {
				delete(dblpAdds.state, k)
			} else {
				dblpAdds.state[k] = "not added: see the task's report in the Activity tab"
			}
		}
		dblpAdds.running = false
		dblpAdds.Unlock()
		w.kickDblpAdds()
	})
	if err != nil { // the service is busy: back in the queue, tried again shortly
		dblpAdds.Lock()
		dblpAdds.queue = append(keys, dblpAdds.queue...)
		for _, k := range keys {
			dblpAdds.state[k] = "queued"
		}
		dblpAdds.running = false
		again := !dblpAdds.retry
		dblpAdds.retry = true
		dblpAdds.Unlock()
		if again {
			time.AfterFunc(dblpAddRetry, func() {
				dblpAdds.Lock()
				dblpAdds.retry = false
				dblpAdds.Unlock()
				w.kickDblpAdds()
			})
		}
	}
}

// dblpFoundRecords describes the records keys, with the entries that hold them.
func dblpFoundRecords(keys []string) []TDblpFound {
	out := make([]TDblpFound, 0, len(keys))
	held := map[string]string{}
	if ro, err := openReadOnly(); err == nil {
		held = agentDblpLibraryKeys(ro, keys)
		ro.Close()
	}
	dblpAdds.Lock()
	defer dblpAdds.Unlock()
	for _, k := range keys {
		e := dblpEntryFromStore(k)
		if e == nil {
			continue
		}
		authors := e.Fields["author"]
		if authors == "" {
			authors = e.Fields["editor"]
		}
		names := strings.Split(authors, " and ")
		if len(names) > 4 {
			names = append(names[:3], "others")
		}
		venue := e.Fields["journal"]
		if venue == "" {
			venue = e.Fields["booktitle"]
		}
		if venue == "" {
			venue = e.Fields["publisher"]
		}
		f := TDblpFound{DBLP: k, Type: e.Fields[EntryTypeField], Title: texToText(e.Fields["title"]),
			Authors: texToText(strings.Join(names, "; ")), Venue: texToText(venue), Year: e.Fields["year"],
			LibraryKey: held[k]}
		if f.LibraryKey != "" {
			delete(dblpAdds.state, k)
		} else {
			f.Adding = dblpAdds.state[k]
		}
		out = append(out, f)
	}
	return out
}

// handleDBLPFind is the Search DBLP tab: GET ?q= searches; POST {dblp} adds a record.
func (w *TWebUI) handleDBLPFind(rw http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		w.dblpAdd(rw, r)
		return
	}
	q := r.URL.Query().Get("q")
	offset := 0
	fmt.Sscan(r.URL.Query().Get("from"), &offset) //nolint:errcheck // none: 0
	offset = max(offset, 0)
	limit := dblpFindLimitDefault
	if n, err := fmt.Sscan(r.URL.Query().Get("limit"), &limit); n != 1 || err != nil || limit <= 0 {
		limit = dblpFindLimitDefault
	}
	limit = min(limit, dblpFindLimitMax)
	var keys []string
	more, note := false, ""
	if ks := r.URL.Query().Get("keys"); ks != "" { // the records shown, again (after a tick)
		keys = strings.Split(ks, ",")
	} else {
		keys, more, note = dblpFind(q, offset, limit)
	}
	answer := map[string]any{"records": dblpFoundRecords(keys), "more": more}
	if note != "" {
		answer["note"] = note
	}
	writeJSON(rw, answer)
}

// dblpAdd queues a DBLP record to be added to the library: -add_dblp_entry as a job (its
// questions in the Dialogue tab; see dblpAdds).
func (w *TWebUI) dblpAdd(rw http.ResponseWriter, r *http.Request) {
	key := normalizeDblpKey(strings.TrimSpace(r.FormValue("dblp")))
	if key == "" || readDblpJSONEntry(key) == nil {
		http.Error(rw, "No DBLP record "+key+" in the local DBLP store.", http.StatusNotFound)
		return
	}
	if ro, err := openReadOnly(); err == nil {
		held := agentDblpLibraryKey(ro, key)
		ro.Close()
		if held != "" {
			writeJSON(rw, map[string]any{"library_key": held})
			return
		}
	}
	dblpAdds.Lock()
	if st := dblpAdds.state[key]; st == "adding" || st == "queued" {
		dblpAdds.Unlock()
		writeJSON(rw, map[string]any{"adding": st})
		return
	}
	dblpAdds.state[key] = "queued"
	dblpAdds.queue = append(dblpAdds.queue, key)
	dblpAdds.Unlock()
	w.kickDblpAdds()
	dblpAdds.Lock()
	st := dblpAdds.state[key]
	dblpAdds.Unlock()
	writeJSON(rw, map[string]any{"adding": st})
}

// dblpRecordURL is the page of a DBLP record at dblp.org. A DBLP record links its key there;
// a library entry's DBLP key opens the record in the local store (Erik, 2026-12-20).
func dblpRecordURL(key string) string {
	return "https://dblp.org/rec/" + strings.ReplaceAll(url.PathEscape(key), "%2F", "/")
}

// handleDBLPFrag is a DBLP record's pop-up (?key=): its BibTeX as the local store has
// it, with links.
func (w *TWebUI) handleDBLPFrag(rw http.ResponseWriter, r *http.Request) {
	key := normalizeDblpKey(strings.TrimSpace(r.URL.Query().Get("key")))
	rw.Header().Set("Content-Type", "text/html; charset=utf-8")
	rw.Header().Set("Cache-Control", "no-store")
	web := dblpRecordURL(key)
	e := dblpEntryFromStore(key)
	if e == nil {
		fmt.Fprintf(rw, `<div class="card"><p class="muted">No record %s in the local DBLP store.</p><p><a href="%s" target="_blank" rel="noopener">%s at dblp.org</a></p></div>`,
			html.EscapeString(key), html.EscapeString(web), html.EscapeString(key))
		return
	}
	delete(e.Fields, "stream")
	held := ""
	if ro, err := openReadOnly(); err == nil {
		held = agentDblpLibraryKey(ro, key)
		ro.Close()
	}
	var b strings.Builder
	b.WriteString(`<div class="card"><div class="line"><span class="label">Library</span>`)
	if held != "" {
		fmt.Fprintf(&b, `<span class="tick on" title="In the library">✓</span> <a href="#" data-entry="%s">%s</a>`, html.EscapeString(held), html.EscapeString(held))
	} else {
		fmt.Fprintf(&b, `<span class="muted">not in the library</span> <button class="plain" data-dblpadd="%s">Add it</button>`, html.EscapeString(key))
	}
	b.WriteString(`</div><pre class="dblpbib">`)
	fmt.Fprintf(&b, "@%s{<a href=\"%s\" target=\"_blank\" rel=\"noopener\" title=\"At dblp.org\">%s</a>,\n",
		html.EscapeString(e.Fields[EntryTypeField]), html.EscapeString(web), html.EscapeString(KeyForDBLP(key)))
	names := make([]string, 0, len(e.Fields))
	for f := range e.Fields {
		if f != EntryTypeField {
			names = append(names, f)
		}
	}
	sort.Strings(names)
	for _, f := range names {
		v := e.Fields[f]
		value := html.EscapeString(v)
		switch link := webFieldLink(f, v); {
		case f == "crossref":
			value = fmt.Sprintf(`<a href="#" data-dblp="%s">%s</a>`, html.EscapeString(normalizeDblpKey(v)), value)
		case f == "dblp":
		case link != "":
			value = fmt.Sprintf(`<a href="%s" target="_blank" rel="noopener">%s</a>`, html.EscapeString(link), value)
		case f == "url" || f == "ee":
			if strings.HasPrefix(v, "http") {
				value = fmt.Sprintf(`<a href="%s" target="_blank" rel="noopener">%s</a>`, html.EscapeString(v), value)
			}
		}
		fmt.Fprintf(&b, "  %s = {%s},\n", html.EscapeString(f), value)
	}
	b.WriteString("}</pre></div>")
	rw.Write([]byte(b.String())) //nolint:errcheck
}

// dblpStoreHasWordIndex tells whether the DBLP store has its word index (search_words).
func dblpStoreHasWordIndex() bool {
	return dblpStmt("words") != nil
}
