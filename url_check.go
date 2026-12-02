/*
 *
 * Module:    bibdb_manager
 * Component:
 * - bibtex_library
 *   - url_check
 *
 * Checking the URLs (Erik, 2026-11-30): an optional task, as the DOI check (Tasks, URL:
 * Check / Check from the start). Each URL of the library is visited, several at a time,
 * and its state kept (url_checks). Only an active statement counts as dead: the site
 * answers 404 or 410, or the host name does not exist. A timeout, a refusal (403), a
 * server error: unknown, never taken as dead.
 *
 * A dead URL that is not needed to find the publication (the entry has a DOI, DBLP key,
 * ISBN or ISSN): the person is asked to drop it, keep it (not asked again), or skip it.
 * A dead URL that is the entry's only anchor is kept, with its urldate (when it was seen),
 * and shown in red in the entry pop-up.
 *
 * Creator: Henderik A. Proper (e.proper@acm.org), Luxembourg, in collaboration with Claude.ai
 *
 * Version of: 30.11.2026
 *
 */

package main

import (
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	// configURLCheckNext is the config key of the URL the next URL check begins with.
	configURLCheckNext = "url_check_next"
	urlCheckWorkers    = 8
	urlCheckBatch      = 200
)

var cmdURLCheckFromStart bool // -url_check_from_start: -check_urls begins at the first URL again

func ensureURLChecksTableExists() {
	tryCreateTableIfNeeded(`
		CREATE TABLE IF NOT EXISTS url_checks (
		  url     TEXT PRIMARY KEY,
		  status  INT  NOT NULL, -- 200 reachable, 404 dead (404, 410, or no such host), 0 unknown
		  code    INT  NOT NULL DEFAULT 0, -- the HTTP status the site gave (0: none)
		  checked INT  NOT NULL,
		  kept    INT  NOT NULL DEFAULT 0 -- dead, but kept (by the person): not asked again
		);`)
}

var urlCheckClient = &http.Client{Timeout: 20 * time.Second}

// urlStatus visits u: 200 reachable, 404 dead, 0 unknown; with the HTTP status the site
// gave. A HEAD first; a GET when the site does not answer a HEAD as it should.
func urlStatus(u string) (status, code int) {
	for _, method := range []string{http.MethodHead, http.MethodGet} {
		req, err := http.NewRequest(method, u, nil)
		if err != nil {
			return 0, 0
		}
		req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; bibdb-manager-url-check/1.0)")
		resp, err := urlCheckClient.Do(req)
		if err != nil {
			var dnsErr *net.DNSError
			if errors.As(err, &dnsErr) && dnsErr.IsNotFound {
				return http.StatusNotFound, 0 // the host name does not exist
			}
			if method == http.MethodHead {
				continue
			}
			return 0, 0
		}
		io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16)) //nolint:errcheck
		resp.Body.Close()
		code = resp.StatusCode
		switch {
		case code >= 200 && code < 400:
			return http.StatusOK, code
		case code == http.StatusNotFound || code == http.StatusGone:
			if method == http.MethodHead {
				continue // some sites answer a HEAD wrongly: the GET decides
			}
			return http.StatusNotFound, code
		default:
			if method == http.MethodHead {
				continue
			}
			return 0, code
		}
	}
	return 0, code
}

// libraryURLs are the library's URLs (sorted), each with its entries.
func libraryURLs() ([]string, map[string][]string) {
	byURL := map[string][]string{}
	rows, err := bibQuery(`SELECT value, entry_key FROM bib_entries WHERE field = 'url' AND value != ''`)
	if err != nil {
		return nil, byURL
	}
	defer rows.Close()
	for rows.Next() {
		var u, key string
		if rows.Scan(&u, &key) == nil && (strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://")) {
			byURL[u] = append(byURL[u], key)
		}
	}
	urls := make([]string, 0, len(byURL))
	for u := range byURL {
		urls = append(urls, u)
	}
	sort.Strings(urls)
	return urls, byURL
}

// urlIsCritical tells whether key's URL is what finds the publication: no DOI, DBLP key,
// ISBN or ISSN beside it (the urldate rule, CheckURLDateNeed).
func (l *TBibTeXLibrary) urlIsCritical(key string) bool {
	for _, f := range []string{"doi", DBLPField, "isbn", "issn"} {
		if l.EntryFieldValueity(key, f) != "" {
			return false
		}
	}
	return true
}

// CheckURLs visits the library's URLs, going on where the last check stopped.
func (l *TBibTeXLibrary) CheckURLs() {
	if !probeConnectivity() {
		messageln("No internet connection: the URL check needs it.")
		return
	}
	urls, byURL := libraryURLs()
	all := len(urls)
	if cmdURLCheckFromStart {
		SetConfig(configURLCheckNext, "")
	}
	if next := GetConfig(configURLCheckNext, ""); next != "" {
		if from := sort.SearchStrings(urls, next); from < len(urls) {
			messagef("Going on with the URL check at %s (%d of %d); Check from the start begins again.\n", urls[from], from+1, all)
			urls = urls[from:]
		}
	}
	before := all - len(urls)
	var dead, unknown int
	lastPct := -1
	ticker := l.NewProgressTicker("Checking URLs", len(urls))
	if ticker != nil {
		ticker.NoLog = true
	}
	defer ticker.Done()
	for start := 0; start < len(urls); start += urlCheckBatch {
		if ticker.SetCount(start) || l.QuitWasRequested() {
			SetConfig(configURLCheckNext, urls[start])
			messagef("URL check stopped at %s (%d of %d); Check goes on there.\n", urls[start], before+start+1, all)
			l.reportURLCheck(dead, unknown)
			return
		}
		SetConfig(configURLCheckNext, urls[start])
		if pct := (before + start) * 100 / max(all, 1); pct != lastPct {
			lastPct = pct
			emit(TMessage{Kind: "progress", Text: fmt.Sprintf("Checking URLs: %d%% (%d of %d)", pct, before+start, all)})
		}
		batch := urls[start:min(start+urlCheckBatch, len(urls))]
		status, code := make([]int, len(batch)), make([]int, len(batch))
		var wg sync.WaitGroup
		next := make(chan int)
		for w := 0; w < urlCheckWorkers; w++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for i := range next {
					status[i], code[i] = urlStatus(batch[i])
				}
			}()
		}
		for i := range batch {
			next <- i
		}
		close(next)
		wg.Wait()
		now := time.Now().Unix()
		for i, u := range batch {
			dbExecSave("CheckURLs", `INSERT INTO url_checks (url, status, code, checked) VALUES (?, ?, ?, ?)
				ON CONFLICT(url) DO UPDATE SET status = excluded.status, code = excluded.code, checked = excluded.checked`, u, status[i], code[i], now)
		}
		for i, u := range batch {
			switch status[i] {
			case http.StatusOK:
			case http.StatusNotFound:
				dead++
				if l.handleDeadURL(u, code[i], byURL[u]) {
					SetConfig(configURLCheckNext, u)
					messagef("URL check stopped at %s; Check goes on there.\n", u)
					l.reportURLCheck(dead, unknown)
					return
				}
			default:
				unknown++
			}
		}
	}
	SetConfig(configURLCheckNext, "")
	l.reportURLCheck(dead, unknown)
}

// deadURLReason says why u counts as dead.
func deadURLReason(code int) string {
	if code == 0 {
		return "its host name does not exist"
	}
	return fmt.Sprintf("the site answers %d", code)
}

// handleDeadURL deals with u, dead, in keys: where it is the only anchor it is kept (and
// shown in red); elsewhere the person is asked to drop it, keep it, or skip it. True: quit.
func (l *TBibTeXLibrary) handleDeadURL(u string, code int, keys []string) bool {
	var critical, optional []string
	for _, k := range keys {
		if l.urlIsCritical(k) {
			critical = append(critical, k)
		} else {
			optional = append(optional, k)
		}
	}
	if len(critical) > 0 {
		messagef("  URL %s is dead (%s); kept, as it is the only way to find %s (shown in red).\n",
			u, deadURLReason(code), strings.Join(critical, ", "))
	}
	if len(optional) == 0 {
		return false
	}
	var kept int
	bibQueryRow(`SELECT kept FROM url_checks WHERE url = ?`, u).Scan(&kept) //nolint:errcheck
	if kept != 0 {
		return false
	}
	entries := make([]string, 0, len(optional))
	for _, k := range optional {
		entries = append(entries, fmt.Sprintf("%s (%s)", k, l.EntryFieldValueity(k, TitleField)))
	}
	for {
		answer := l.WarningQuestionOrdered("What to do? (d=drop it, k=keep it, s=skip, q=quit)",
			[]string{"d", "k", "s", "q"},
			"URL %s is dead (%s); not needed to find (DOI, DBLP key, ISBN or ISSN): %s", u, deadURLReason(code), strings.Join(entries, "; "))
		switch answer {
		case "d":
			for _, k := range optional {
				setFieldByHand(k, "url", "")
				if l.EntryFieldValueity(k, "urldate") != "" {
					setFieldByHand(k, "urldate", "")
				}
			}
			bibEntriesModified = true
			if len(critical) == 0 {
				dbExecSave("handleDeadURL: gone", `DELETE FROM url_checks WHERE url = ?`, u)
			}
			messagef("URL %s dropped from %s\n", u, strings.Join(optional, ", "))
			return false
		case "k":
			dbExecSave("handleDeadURL: kept", `UPDATE url_checks SET kept = 1 WHERE url = ?`, u)
			return false
		case "s":
			return false
		case "q":
			return true
		}
	}
}

func (l *TBibTeXLibrary) reportURLCheck(dead, unknown int) {
	var total int
	bibQueryRow(`SELECT COUNT(*) FROM url_checks WHERE status = 404`).Scan(&total) //nolint:errcheck
	messagef("URLs dead, this run: %d (unknown, no clear answer: %d); dead of all checked so far: %d.\n", dead, unknown, total)
}

// urlCheckPercent is how much of the URLs a check that goes on at next has done.
func urlCheckPercent(ro *sql.DB, next string) (int, bool) {
	var done, all int
	if ro.QueryRow(`SELECT COUNT(DISTINCT value) FROM bib_entries WHERE field = 'url' AND value LIKE 'http%' AND value < ?`, next).Scan(&done) != nil ||
		ro.QueryRow(`SELECT COUNT(DISTINCT value) FROM bib_entries WHERE field = 'url' AND value LIKE 'http%'`).Scan(&all) != nil || all == 0 {
		return 0, false
	}
	return done * 100 / all, true
}

// deadLinks are, of values (URLs, DOIs), those found dead (url_checks) or not registered
// (doi_checks), for showing them in red; read through ro.
func deadLinks(ro *sql.DB, urls, dois []string) map[string]bool {
	dead := map[string]bool{}
	for _, u := range urls {
		var one int
		if ro.QueryRow(`SELECT 1 FROM url_checks WHERE url = ? AND status = 404`, u).Scan(&one) == nil {
			dead[u] = true
		}
	}
	for _, d := range dois {
		var one int
		if ro.QueryRow(`SELECT 1 FROM doi_checks WHERE doi = ? AND status = 404 AND fails >= 3`, d).Scan(&one) == nil {
			dead[d] = true
		}
	}
	return dead
}

func doCheckURLs() {
	if openLibraryToUpdate() {
		Library.CheckURLs()
	}
}
