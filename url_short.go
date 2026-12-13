package main

// url_short.go — short links of long URLs (Erik, 2026-12-13). An entry's url is
// its full URL, its shorturl a short link to it (until v30.362: url the short link,
// urloriginal the full URL). A follow-mode bib file writes a url longer than
// short_urls (bib.config; default defaultShortURLs) as its short link: the entry's
// shorturl, else one from the cache (url_short_links), else one made at TinyURL and
// kept in the cache. -check_short_urls checks that each short link leads to its url.

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// cmdCheckShortURLs: -check_short_urls.
var cmdCheckShortURLs bool

// ShortURLField is the short link of an entry's url.
const ShortURLField = "shorturl"

// defaultShortURLs is the default length above which a follow-mode bib file writes a
// url as its short link: the URLs Erik shortened by hand were 58 characters and longer.
const defaultShortURLs = 60

// urlShortenerHosts are the hosts of link shorteners.
var urlShortenerHosts = map[string]bool{
	"tinyurl.com": true, "bit.ly": true, "t.co": true, "goo.gl": true, "ow.ly": true,
	"is.gd": true, "v.gd": true, "tiny.cc": true, "rb.gy": true, "shorturl.at": true,
}

// isShortLink tells whether u is a link shortener's link.
func isShortLink(u string) bool {
	p, err := url.Parse(strings.TrimSpace(u))
	if err != nil {
		return false
	}
	return urlShortenerHosts[strings.TrimPrefix(strings.ToLower(p.Host), "www.")]
}

func ensureURLShortTableExists() {
	tryCreateTableIfNeeded(`
		CREATE TABLE IF NOT EXISTS url_short_links (
		  url   TEXT PRIMARY KEY,
		  short TEXT NOT NULL,
		  made  INT  NOT NULL
		);`)
}

// MigrateURLOriginal turns the url/urloriginal pairs of before v30.363 into url/shorturl
// (a load check): a short link in url becomes the shorturl, the urloriginal the url.
func (l *TBibTeXLibrary) MigrateURLOriginal() {
	rows, err := bibQuery(`SELECT entry_key, value FROM bib_entries WHERE field = 'urloriginal'`)
	if err != nil {
		return
	}
	pairs := map[string]string{}
	for rows.Next() {
		var k, v string
		if rows.Scan(&k, &v) == nil {
			pairs[k] = v
		}
	}
	rows.Close()
	for key, original := range pairs {
		original = NormaliseURLOriginalValue(l, original)
		current := l.EntryFieldValueity(key, "url")
		switch {
		case isShortLink(current):
			l.SetEntryFieldValue(key, ShortURLField, current)
			l.SetEntryFieldValue(key, "url", original)
		case current == "" || current == original:
			l.SetEntryFieldValue(key, "url", original)
		default:
			l.ReportEntryWarning(key, "%s", fmt.Sprintf("urloriginal %s is not the url %s, nor is the url a short link: choose one.", original, current))
			continue
		}
		l.SetEntryFieldValue(key, "urloriginal", "")
	}
	if len(pairs) > 0 {
		messagef("Short links: %d urloriginal fields made into url/shorturl.\n", len(pairs))
	}
}

// shortLinkTarget is where a short link leads (its redirect), without following it further.
func shortLinkTarget(short string) (string, error) {
	client := newBibCheckHTTPClient()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	req, err := newBibCheckHTTPRequest(short)
	if err != nil {
		return "", err
	}
	// TinyURL refuses a browser-like agent (HTTP 403), not a plain one.
	req.Header.Set("User-Agent", "bibdb_manager/"+AppVersion)
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 300 || resp.StatusCode >= 400 {
		return "", fmt.Errorf("HTTP %d, not a redirect", resp.StatusCode)
	}
	return resp.Header.Get("Location"), nil
}

// sameURL tells whether two URLs are the same, but for http/https and a trailing slash.
func sameURL(a, b string) bool {
	norm := func(u string) string {
		u = strings.ReplaceAll(strings.TrimSpace(u), `\%`, "%") // a LaTeX-escaped %
		u = strings.TrimPrefix(strings.TrimPrefix(u, "https://"), "http://")
		return strings.TrimSuffix(u, "/")
	}
	return norm(a) == norm(b)
}

// makeShortLink asks TinyURL for a short link to long.
func makeShortLink(long string) (string, error) {
	req, err := newBibCheckHTTPRequest("https://tinyurl.com/api-create.php?url=" + url.QueryEscape(long))
	if err != nil {
		return "", err
	}
	resp, err := newBibCheckHTTPClient().Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
	short := strings.TrimSpace(string(body))
	if resp.StatusCode != http.StatusOK || !isShortLink(short) {
		return "", fmt.Errorf("TinyURL answered HTTP %d: %.80s", resp.StatusCode, short)
	}
	return strings.Replace(short, "http://", "https://", 1), nil
}

// shortLinkFor is the short link a bib file writes for an entry's url: its shorturl,
// else the cached one, else one made (and cached). "" when none can be had (offline,
// the shortener failing): the full URL is written then.
func shortLinkFor(key, long string) string {
	if s := Library.EntryFieldValueity(key, ShortURLField); s != "" {
		return s
	}
	var short string
	if bibQueryRow(`SELECT short FROM url_short_links WHERE url = ?`, long).Scan(&short) == nil && short != "" {
		return short
	}
	if !Online {
		return ""
	}
	short, err := makeShortLink(long)
	if err != nil {
		messagef("No short link for %s (%s): %s\n", key, long, err)
		return ""
	}
	bibExec(`INSERT INTO url_short_links (url, short, made) VALUES (?, ?, ?) ON CONFLICT(url) DO UPDATE SET short = excluded.short, made = excluded.made`, //nolint:errcheck
		long, short, time.Now().Unix())
	return short
}

// CheckShortURLs checks each entry's short link: that it leads to the entry's url. A
// url that is itself a short link gets the full URL it leads to (and becomes the
// shorturl); a short link leading elsewhere is dropped (a new one is made when a bib
// file needs it). The cached links are checked too.
func (l *TBibTeXLibrary) CheckShortURLs() {
	l.MigrateURLOriginal() // also here: a service load skips the load checks
	if !Online {
		messageln("Offline: short links not checked.")
		return
	}
	ensureURLShortTableExists() // also here: a service load skips the load checks
	var keys []string
	forEachBibEntryKey(func(key string) bool {
		if l.EntryFieldValueity(key, ShortURLField) != "" || isShortLink(l.EntryFieldValueity(key, "url")) {
			keys = append(keys, key)
		}
		return true
	})
	checked, fixed, dropped := 0, 0, 0
	for i, key := range keys {
		if l.QuitWasRequested() {
			break
		}
		emit(TMessage{Kind: "progress", Text: fmt.Sprintf("Short links: %d of %d", i+1, len(keys)), Live: true})
		long, short := l.EntryFieldValueity(key, "url"), l.EntryFieldValueity(key, ShortURLField)
		if isShortLink(long) && (short == "" || short == long) {
			target, err := shortLinkTarget(long)
			checked++
			if err != nil || target == "" {
				messagef("%s: the url %s is a short link that leads nowhere (%v)\n", key, long, err)
				continue
			}
			target = NormaliseURLValue(l, target)
			l.SetEntryFieldValue(key, ShortURLField, long)
			l.SetEntryFieldValue(key, "url", target)
			messagef("%s: url %s is now %s (its short link kept as shorturl)\n", key, long, target)
			fixed++
			continue
		}
		target, err := shortLinkTarget(short)
		checked++
		if err != nil {
			// No answer is no evidence: the link is kept (2026-12-13: TinyURL's 403s
			// to a browser-like agent had sixteen good links dropped).
			messagef("%s: the short link %s could not be checked (%s): kept\n", key, short, err)
			continue
		}
		if sameURL(target, long) {
			continue
		}
		messagef("%s: the short link %s does not lead to the url %s (it leads to %s): dropped\n", key, short, long, target)
		l.SetEntryFieldValue(key, ShortURLField, "")
		dropped++
	}
	type tLink struct{ long, short string }
	var cached []tLink
	if rows, err := bibQuery(`SELECT url, short FROM url_short_links`); err == nil {
		for rows.Next() {
			var c tLink
			if rows.Scan(&c.long, &c.short) == nil {
				cached = append(cached, c)
			}
		}
		rows.Close()
	}
	for _, c := range cached {
		if l.QuitWasRequested() {
			break
		}
		checked++
		if target, err := shortLinkTarget(c.short); err == nil && !sameURL(target, c.long) {
			bibExec(`DELETE FROM url_short_links WHERE url = ?`, c.long) //nolint:errcheck
			dropped++
		}
	}
	messagef("Short links: %d checked, %d urls filled in from their short link, %d short links dropped.\n", checked, fixed, dropped)
}

func doCheckShortURLs() {
	if openLibraryToUpdate() {
		Library.CheckShortURLs()
	}
}
