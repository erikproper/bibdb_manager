/*
 *
 * Module:    bibdb_manager
 * Component:
 * - bibtex_library
 *   - doi_check
 *
 * Checking the DOIs at doi.org (Erik, 2026-11-30): an optional task, as the PDF check
 * (Tasks, DOI: Check / Check from the start), not part of the general check. Each DOI of
 * the library is looked up with the DOI proxy's REST API (doi.org/api/handles/<doi>),
 * several at a time; only doi.org's own "not found" counts as not registered. The outcome is kept per DOI
 * (doi_checks). For a DOI that is not registered the person is asked (Erik): enter the
 * right one, delete it, or keep it as it is (then not asked again).
 * Not at the first "not found" (Erik, 2026-12-02: doi.org may have an outage and answer
 * "not found" by mistake): a DOI counts as not registered after doiFailsToGiveUp of
 * doi.org's own "not found" answers, at least doiFailGap apart (no answer is no fail).
 * Until then an entry keeps it; a DOI read from a URL is tried again at a later check
 * until then too. A "registered" answer starts the count again. Then it is taken out of
 * the entries that hold it (Erik, 2026-12-03: no longer asked; kept 1 in DOI checks
 * keeps it).
 * Lineage (Erik, 2026-12-03): doi_check_entries links each DOI checked to the entries it
 * came from (foreign key: a link goes with its entry). A row stays while an entry holds
 * the DOI or a link is left; a link stays while the entry, or its DBLP record, still gives
 * the DOI. So a DOI read from a URL is not derived and checked afresh at every run (the
 * fail count started again each time), and a dead one stays blocked while it can come
 * back. 10.5555/… (ACM's items without a DOI) is never stored.
 * Proven dead (Erik, 2026-12-02): such a DOI stays in doi_checks, also once deleted from
 * its entries or replaced, so that it does not come back from a URL, DBLP, an import or a
 * challenge: every DOI stored passes doiAcceptable (closeEntry, upsertBibEntryField).
 * A check goes on where the last one stopped (Stop when it is enough); one that reaches
 * the end begins at the first DOI the next time.
 *
 * Creator: Henderik A. Proper (e.proper@acm.org), Luxembourg, in collaboration with Claude.ai
 *
 * Version of: 30.11.2026
 *
 */

package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	// configDOICheckNext is the config key of the DOI the next DOI check begins with.
	configDOICheckNext = "doi_check_next"
	doiCheckWorkers    = 8
	doiCheckBatch      = 200 // DOIs between two looks at Stop, and two saves of the pointer
	doiCheckAPI        = "https://doi.org/api/handles/"
	doiFailsToGiveUp   = 3              // doi.org's "not found" answers before a DOI counts as not registered
	doiFailGap         = 20 * time.Hour // between two counted ones: an outage lasts hours
)

var cmdDOICheckFromStart bool // -doi_check_from_start: -check_dois begins at the first DOI again
var cmdDOICheckUnchecked bool

// doiRetryDueQuery gives the DOIs entries hold that were not found before, fewer than
// doiFailsToGiveUp times, and whose next try is due (argument: the time before which the
// last fail lies).
const doiRetryDueQuery = `SELECT c.doi FROM doi_checks c
	JOIN (SELECT DISTINCT lower(value) AS doi FROM bib_entries WHERE field = 'doi') held ON held.doi = lower(c.doi)
	WHERE c.status = 404 AND c.kept = 0 AND c.fails < 3 AND c.failed < ?`

// doiTestPrefix is the DOI prefix ACM's digital library gives items without a registered
// DOI (dl.acm.org/doi/10.5555/…; also Crossref's test prefix): never registered at doi.org,
// so never stored (Erik, 2026-12-03: 607 were read from URLs in one update).
const doiTestPrefix = "10.5555/"

func isTestDOI(doi string) bool { return strings.HasPrefix(doi, doiTestPrefix) }

// linkDOICheck records that key gave doi (Erik, 2026-12-03: the lineage of the DOIs
// checked): its own DOI, or one derived for it from a URL, DBLP, an import. A link goes
// with its entry (foreign key) and when nothing derives the DOI for the entry any more
// (EnforceDOIChecks); a DOI checked stays in doi_checks while an entry holds it or a link
// is left, so that it is not derived and checked afresh at every run.
func linkDOICheck(doi, key string) {
	if doi == "" || key == "" {
		return
	}
	dbExecSave("linkDOICheck", `INSERT INTO doi_check_entries (doi, entry_key)
		SELECT ?, entry_key FROM bib_entry_keys WHERE entry_key = ? ON CONFLICT DO NOTHING`, doi, key)
}

// mergeDOIChecks moves source's DOI links to target, which takes its place (a merge).
func mergeDOIChecks(source, target string) {
	dbExecSave("mergeDOIChecks", `UPDATE OR IGNORE doi_check_entries SET entry_key = ? WHERE entry_key = ?`, target, source)
}

// doiDerivableFor tells whether something of key, in the library or in the DBLP cache,
// still gives doi: a field (a URL, a note), a superseded value, or its DBLP record.
func doiDerivableFor(key, doi string) bool {
	d := strings.ToLower(doi)
	var n int
	if bibQueryRow(`SELECT (SELECT COUNT(*) FROM bib_entries WHERE entry_key = ? AND instr(lower(value), ?) > 0)
		+ (SELECT COUNT(*) FROM superseded_field_values WHERE entry_key = ? AND instr(lower(value), ?) > 0)`,
		key, d, key, d).Scan(&n) == nil && n > 0 {
		return true
	}
	var dblp string
	if bibQueryRow(`SELECT value FROM bib_entries WHERE entry_key = ? AND field = 'dblp'`, key).Scan(&dblp) != nil || dblp == "" {
		return false
	}
	je := readDblpJSONEntry(dblp)
	if je == nil {
		return !FileExists(dblpDBPath()) // no DBLP cache: nothing to go by, so kept
	}
	for _, v := range je.Fields {
		if strings.Contains(strings.ToLower(v), d) {
			return true
		}
	}
	for _, vs := range je.Multi {
		for _, v := range vs {
			if strings.Contains(strings.ToLower(v), d) {
				return true
			}
		}
	}
	return false
}

// deadDOIsHeldQuery gives the entries holding a DOI that is not registered (not found
// doiFailsToGiveUp times, not kept by the person), or one of the test prefix.
const deadDOIsHeldQuery = `SELECT b.entry_key, b.value FROM bib_entries b
	WHERE b.field = 'doi' AND (b.value LIKE '10.5555/%' OR lower(b.value) IN (SELECT lower(c.doi) FROM doi_checks c
	  WHERE c.status = 404 AND c.kept = 0 AND c.fails >= 3))`

// removeDeadDOIs takes the DOIs that are not registered out of the entries that hold them
// (Erik, 2026-12-03: no longer asked); they stay blocked (doiVerdict) for as long as
// something derives them for an entry. Gives how many.
func removeDeadDOIs() int {
	type held struct{ key, doi string }
	var dead []held
	if rows, err := bibQuery(deadDOIsHeldQuery); err == nil {
		for rows.Next() {
			var h held
			if rows.Scan(&h.key, &h.doi) == nil {
				dead = append(dead, h)
			}
		}
		rows.Close()
	}
	for i, h := range dead {
		linkDOICheck(h.doi, h.key)
		dbExecSave("removeDeadDOIs", `DELETE FROM bib_entries WHERE entry_key = ? AND field = 'doi' AND value = ?`, h.key, h.doi)
		if i < 10 {
			messagef("DOI %s removed from %s: not registered at doi.org.\n", h.doi, h.key)
		} else if i == 10 {
			messagef("… and %d more.\n", len(dead)-10)
		}
	}
	if len(dead) > 0 {
		bibEntriesModified = true
	}
	return len(dead)
}

// linkCheckedDOIsOnce links the DOIs checked before v30.302 to the entries holding them,
// or with them in a URL (a DOI read from a URL), once. In Go: SQL comparing every DOI with
// every URL took minutes.
func linkCheckedDOIsOnce() {
	const done = "doi_check_entries_linked"
	if GetConfig(done, "") != "" {
		return
	}
	checked := map[string]string{} // lower DOI → as stored in doi_checks
	if rows, err := bibQuery(`SELECT doi FROM doi_checks`); err == nil {
		for rows.Next() {
			var d string
			if rows.Scan(&d) == nil {
				checked[strings.ToLower(d)] = d
			}
		}
		rows.Close()
	}
	type link struct{ doi, key string }
	var links []link
	if rows, err := bibQuery(`SELECT entry_key, field, value FROM bib_entries WHERE field IN ('doi', 'url')
		AND entry_key IN (SELECT entry_key FROM bib_entry_keys)`); err == nil {
		for rows.Next() {
			var k, f, v string
			if rows.Scan(&k, &f, &v) != nil {
				continue
			}
			v = strings.ToLower(v)
			if f == "url" {
				i := strings.Index(v, "10.")
				if i < 0 {
					continue
				}
				v = strings.TrimRight(v[i:], "/")
			}
			if d, ok := checked[v]; ok {
				links = append(links, link{d, k})
			}
		}
		rows.Close()
	}
	beginBibTransaction()
	for _, l := range links {
		bibExec(`INSERT OR IGNORE INTO doi_check_entries (doi, entry_key) VALUES (?, ?)`, l.doi, l.key) //nolint:errcheck
	}
	commitBibTransaction()
	SetConfig(done, "1")
}

// EnforceDOIChecks keeps doi_checks and its links in step with the library (Erik,
// 2026-12-03), when the library is opened: the DOIs not registered are taken out of the
// entries; a link whose entry no longer holds or derives its DOI goes (and the test
// prefix's); a DOI checked that no entry holds and no link keeps is forgotten.
func EnforceDOIChecks() {
	linkCheckedDOIsOnce()
	removed := removeDeadDOIs()
	type link struct{ doi, key string }
	var loose []link
	if rows, err := bibQuery(`SELECT l.doi, l.entry_key FROM doi_check_entries l
		WHERE NOT EXISTS (SELECT 1 FROM bib_entries b WHERE b.entry_key = l.entry_key AND b.field = 'doi' AND lower(b.value) = lower(l.doi))`); err == nil {
		for rows.Next() {
			var k link
			if rows.Scan(&k.doi, &k.key) == nil {
				loose = append(loose, k)
			}
		}
		rows.Close()
	}
	unlinked := 0
	for _, k := range loose {
		if isTestDOI(k.doi) || !doiDerivableFor(k.key, k.doi) {
			dbExecSave("EnforceDOIChecks: link", `DELETE FROM doi_check_entries WHERE doi = ? AND entry_key = ?`, k.doi, k.key)
			unlinked++
		}
	}
	res, err := bibExecResult(`DELETE FROM doi_checks WHERE doi LIKE '10.5555/%' OR (
		lower(doi) NOT IN (SELECT lower(value) FROM bib_entries WHERE field = 'doi')
		AND doi NOT IN (SELECT doi FROM doi_check_entries))`)
	forgotten := int64(0)
	if err == nil {
		forgotten, _ = res.RowsAffected()
	}
	if removed+unlinked > 0 || forgotten > 0 {
		Library.Progress("  DOI checks: %d not registered taken out of entries; %d links to entries that no longer give the DOI dropped; %d DOIs no entry holds or gives forgotten.",
			removed, unlinked, forgotten)
	}
}

func ensureDOIChecksTableExists() {
	tryCreateTableIfNeeded(`
		CREATE TABLE IF NOT EXISTS doi_checks (
		  doi     TEXT PRIMARY KEY,
		  status  INT  NOT NULL, -- 200 registered, 404 not registered (doi.org says so), 0 unknown
		  checked INT  NOT NULL,
		  kept    INT  NOT NULL DEFAULT 0, -- not registered, but kept as it is (by the person): not asked again
		  fails   INT  NOT NULL DEFAULT 0, -- doi.org's "not found" answers so far (doiFailGap apart)
		  failed  INT  NOT NULL DEFAULT 0  -- when the last counted one came
		);`)
	// The DOIs of ORCID works the watch fetched and did not add (main.go, watchORCIDSkip).
	tryCreateTableIfNeeded(`
		CREATE TABLE IF NOT EXISTS watch_orcid_dois (
		  doi     TEXT PRIMARY KEY,
		  checked INT NOT NULL
		);`)
	// Which entries gave each DOI (v30.302): a link goes with its entry.
	tryCreateTableIfNeeded(`
		CREATE TABLE IF NOT EXISTS doi_check_entries (
		  doi       TEXT NOT NULL,
		  entry_key TEXT NOT NULL,
		  PRIMARY KEY (doi, entry_key),
		  FOREIGN KEY (entry_key) REFERENCES bib_entry_keys(entry_key) ON DELETE CASCADE
		);`)
	// Tables from before the fails (v30.279): a "not found" so far is one.
	if _, err := db.Exec(`ALTER TABLE doi_checks ADD COLUMN fails INT NOT NULL DEFAULT 0`); err == nil {
		db.Exec(`ALTER TABLE doi_checks ADD COLUMN failed INT NOT NULL DEFAULT 0`)      //nolint:errcheck
		db.Exec(`UPDATE doi_checks SET fails = 1, failed = checked WHERE status = 404`) //nolint:errcheck
	}
}

// recordDOIAnswer stores doi.org's answer for doi (200, 404, or 0: none) and gives the
// "not found" answers counted so far. A 404 counts when the last counted one is at least
// doiFailGap ago; a 200 starts the count again; no answer changes nothing known.
func recordDOIAnswer(doi string, status int) int {
	now := time.Now().Unix()
	switch status {
	case http.StatusOK:
		dbExecSave("recordDOIAnswer", `INSERT INTO doi_checks (doi, status, checked) VALUES (?, 200, ?)
			ON CONFLICT(doi) DO UPDATE SET status = 200, checked = excluded.checked, fails = 0, failed = 0`, doi, now)
	case http.StatusNotFound:
		dbExecSave("recordDOIAnswer", `INSERT INTO doi_checks (doi, status, checked, fails, failed) VALUES (?, 404, ?, 1, ?)
			ON CONFLICT(doi) DO UPDATE SET status = 404, checked = excluded.checked,
			  fails = CASE WHEN doi_checks.status != 404 THEN 1 WHEN ? - doi_checks.failed >= ? THEN doi_checks.fails + 1 ELSE doi_checks.fails END,
			  failed = CASE WHEN doi_checks.status != 404 OR ? - doi_checks.failed >= ? THEN ? ELSE doi_checks.failed END`,
			doi, now, now, now, int64(doiFailGap.Seconds()), now, int64(doiFailGap.Seconds()), now)
	default:
		dbExecSave("recordDOIAnswer", `INSERT INTO doi_checks (doi, status, checked) VALUES (?, 0, ?) ON CONFLICT(doi) DO NOTHING`, doi, now)
	}
	var fails int
	bibQueryRow(`SELECT fails FROM doi_checks WHERE doi = ? AND status = 404`, doi).Scan(&fails) //nolint:errcheck
	return fails
}

// doiCheckClient asks doi.org; it does not follow redirects (the API answers itself).
var doiCheckClient = &http.Client{Timeout: 30 * time.Second}

// doiStatus is doi.org's answer for doi: 200 registered, 404 not registered, 0 unknown.
// Only doi.org's own statement counts as "not registered" (Erik, 2026-11-30): the
// responseCode 100 (handle not found) or 301 (no registry has that prefix). Everything
// else, no answer, an error, a busy doi.org (tried a few times), is unknown: never taken
// as evidence that a DOI does not exist.
func doiStatus(doi string) int { return doiStatusWith(doiCheckClient, doi, 4) }

// doiStatusWith is doiStatus through client, with at most tries tries.
func doiStatusWith(client *http.Client, doi string, tries int) int {
	for attempt := 1; attempt <= tries; attempt++ {
		req, err := http.NewRequest("GET", doiCheckAPI+url.PathEscape(doi), nil)
		if err != nil {
			return 0
		}
		req.Header.Set("User-Agent", "bibdb-manager-doi-check/1.0")
		resp, err := client.Do(req)
		if err == nil {
			var answer struct {
				ResponseCode int `json:"responseCode"`
			}
			decodeErr := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&answer)
			resp.Body.Close()
			if resp.StatusCode != http.StatusTooManyRequests && resp.StatusCode < 500 {
				switch {
				case decodeErr != nil:
					return 0
				case answer.ResponseCode == 1:
					return http.StatusOK
				case answer.ResponseCode == 100 || answer.ResponseCode == 301:
					return http.StatusNotFound
				default:
					return 0
				}
			}
		}
		if attempt < tries {
			time.Sleep(time.Duration(2*attempt) * time.Second)
		}
	}
	return 0
}

// libraryDOIs are the library's DOIs (sorted), each with its entries.
func libraryDOIs() ([]string, map[string][]string) {
	byDOI := map[string][]string{}
	rows, err := bibQuery(`SELECT value, entry_key FROM bib_entries WHERE field = 'doi' AND value != ''`)
	if err != nil {
		return nil, byDOI
	}
	defer rows.Close()
	for rows.Next() {
		var doi, key string
		if rows.Scan(&doi, &key) == nil {
			byDOI[doi] = append(byDOI[doi], key)
		}
	}
	dois := make([]string, 0, len(byDOI))
	for doi := range byDOI {
		dois = append(dois, doi)
	}
	sort.Strings(dois)
	return dois, byDOI
}

// CheckDOIs looks the library's DOIs up at doi.org, going on where the last check stopped.
func (l *TBibTeXLibrary) CheckDOIs() {
	if !probeConnectivity() {
		messageln("No internet connection: the DOI check needs doi.org.")
		return
	}
	dois, byDOI := libraryDOIs()
	resume := !cmdDOICheckUnchecked // the unchecked ones only: where the full check stands is kept
	if cmdDOICheckUnchecked {
		dois = uncheckedDOIs(byDOI)
		messagef("Checking the %d DOIs stored without doi.org's answer.\n", len(dois))
	}
	all := len(dois)
	if cmdDOICheckFromStart && resume {
		SetConfig(configDOICheckNext, "")
	}
	if next := GetConfig(configDOICheckNext, ""); next != "" && resume {
		if from := sort.SearchStrings(dois, next); from < len(dois) {
			messagef("Going on with the DOI check at %s (%d of %d); Check from the start begins again.\n", dois[from], from+1, all)
			dois = dois[from:]
		}
	}
	before := all - len(dois)
	var notRegistered, notFoundYet, noAnswer int
	lastPct := -1
	ticker := l.NewProgressTicker("Checking DOIs", len(dois))
	if ticker != nil {
		ticker.NoLog = true // logged below, as a percentage of all DOIs
	}
	defer ticker.Done()
	for start := 0; start < len(dois); start += doiCheckBatch {
		if ticker.SetCount(start) || l.QuitWasRequested() {
			if !resume {
				l.reportDOICheck(notRegistered, notFoundYet, noAnswer)
				return
			}
			SetConfig(configDOICheckNext, dois[start])
			messagef("DOI check stopped at %s (%d of %d); Check goes on there.\n", dois[start], before+start+1, all)
			l.reportDOICheck(notRegistered, notFoundYet, noAnswer)
			return
		}
		if resume {
			SetConfig(configDOICheckNext, dois[start])
		}
		if pct := (before + start) * 100 / max(all, 1); pct != lastPct {
			lastPct = pct
			emit(TMessage{Kind: "progress", Text: fmt.Sprintf("Checking DOIs: %d%% (%d of %d)", pct, before+start, all)})
		}
		batch := dois[start:min(start+doiCheckBatch, len(dois))]
		status := make([]int, len(batch))
		var wg sync.WaitGroup
		next := make(chan int)
		for w := 0; w < doiCheckWorkers; w++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for i := range next {
					status[i] = doiStatus(batch[i])
				}
			}()
		}
		for i := range batch {
			next <- i
		}
		close(next)
		wg.Wait()
		fails := make([]int, len(batch))
		for i, doi := range batch {
			fails[i] = recordDOIAnswer(doi, status[i])
			for _, k := range byDOI[doi] {
				linkDOICheck(doi, k)
			}
		}
		for i, doi := range batch {
			switch status[i] {
			case http.StatusOK:
			case 0:
				noAnswer++
			case http.StatusNotFound:
				if fails[i] < doiFailsToGiveUp {
					notFoundYet++ // not asked yet: maybe doi.org's mistake
					continue
				}
				if len(byDOI[doi]) == 0 {
					notRegistered++ // a DOI read from a URL, which no entry holds: nobody to ask
					continue
				}
				notRegistered++
			}
		}
	}
	if n := removeDeadDOIs(); n > 0 { // not asked any more (Erik, 2026-12-03)
		messagef("DOIs not registered at doi.org taken out of their entries: %d (they are not stored again while something gives them).\n", n)
	}
	if resume {
		SetConfig(configDOICheckNext, "") // done: the next check begins at the first DOI
	}
	l.reportDOICheck(notRegistered, notFoundYet, noAnswer)
}

// uncheckedDOIs are the library's DOIs stored without doi.org's answer (status 0; such a
// DOI the library no longer has is forgotten), and the DOIs entries hold that are due for
// another try after a "not found" (doiRetryDueQuery).
func uncheckedDOIs(byDOI map[string][]string) []string {
	rows, err := bibQuery(`SELECT doi FROM doi_checks WHERE status = 0`)
	if err != nil {
		return nil
	}
	var out, gone []string
	for rows.Next() {
		var doi string
		if rows.Scan(&doi) == nil {
			if len(byDOI[doi]) > 0 {
				out = append(out, doi)
			} else {
				gone = append(gone, doi)
			}
		}
	}
	rows.Close()
	// And those doi.org did not find before, fewer than doiFailsToGiveUp times, due for
	// their next try (only DOIs entries hold).
	if rows, err = bibQuery(doiRetryDueQuery, time.Now().Unix()-int64(doiFailGap.Seconds())); err == nil {
		for rows.Next() {
			var doi string
			if rows.Scan(&doi) == nil {
				out = append(out, doi)
			}
		}
		rows.Close()
	}
	for _, doi := range gone {
		dbExecSave("uncheckedDOIs", `DELETE FROM doi_checks WHERE doi = ? AND status = 0`, doi)
	}
	sort.Strings(out)
	return out
}

// doiBrokenInEntriesQuery counts the DOIs not registered at doi.org that entries still hold
// and the person has not kept: the ones that wait for a decision. Duds (DOIs guessed from
// URLs) and DOIs since corrected or deleted stay in doi_checks but are no entry's.
const doiBrokenInEntriesQuery = `WITH held AS (SELECT DISTINCT lower(value) AS doi FROM bib_entries WHERE field = 'doi')
	SELECT COUNT(*) FROM doi_checks c JOIN held ON held.doi = lower(c.doi) WHERE c.status = 404 AND c.kept = 0 AND c.fails >= 3`

func (l *TBibTeXLibrary) reportDOICheck(notRegistered, notFoundYet, noAnswer int) {
	var total int
	bibQueryRow(doiBrokenInEntriesQuery).Scan(&total) //nolint:errcheck
	msg := fmt.Sprintf("DOIs not registered at doi.org, this run: %d (unknown, doi.org gave no clear answer: %d)", notRegistered, noAnswer)
	if notFoundYet > 0 {
		msg += fmt.Sprintf("; not found, but fewer than %d times on different days (asked about later): %d", doiFailsToGiveUp, notFoundYet)
	}
	if total > 0 {
		msg += fmt.Sprintf("; DOIs in entries not registered, still to decide: %d", total)
	}
	messagef("%s.\n", msg)
}

// doiCheckPercent is how much of the DOIs a check that goes on at next has done, read
// through the web UI's read-only connection.
func doiCheckPercent(ro *sql.DB, next string) (int, bool) {
	var done, all int
	if ro.QueryRow(`SELECT COUNT(DISTINCT value) FROM bib_entries WHERE field = 'doi' AND value != '' AND value < ?`, next).Scan(&done) != nil ||
		ro.QueryRow(`SELECT COUNT(DISTINCT value) FROM bib_entries WHERE field = 'doi' AND value != ''`).Scan(&all) != nil || all == 0 {
		return 0, false
	}
	return done * 100 / all, true
}

func doCheckDOIs() {
	if openLibraryToUpdate() {
		Library.CheckDOIs()
	}
}

// doiCheckOnWrite: a DOI about to be stored is checked first (doiAcceptable). Off in
// tests (no network there).
var doiCheckOnWrite = !testing.Testing()

// doiQuickClient asks doi.org when a DOI is stored: two tries of at most 15 s (doi.org
// takes up to ~6 s at times), so that a slow
// or absent network does not hold a harvest up (no answer: the DOI is taken).
var doiQuickClient = &http.Client{Timeout: 15 * time.Second}

// doiAcceptable tells whether doi may be stored as key's DOI (Erik, 2026-11-30: when
// online, always cross-check DOIs). Refused: a DOI the DOI check found not registered
// (doi_checks, unless kept), or, when online and not checked yet, one doi.org says is
// not registered. Any other case, also no clear answer, is taken.
//
// A DOI proven dead that this entry gave before is refused without a word (Erik,
// 2026-12-11): it was reported when it was taken out, and its DBLP record offers it at
// every run (10.1109/ASWEC.2008.12, reported five times). Reported: the first refusal for
// an entry, and any refusal of a DOI not yet given up on.
func doiAcceptable(key, doi string) bool {
	var one int
	knownDead := bibQueryRow(`SELECT 1 FROM doi_checks c JOIN doi_check_entries l ON l.doi = c.doi
		WHERE c.doi = ? AND l.entry_key = ? AND c.status = ? AND c.kept = 0 AND c.fails >= ?`,
		doi, key, http.StatusNotFound, doiFailsToGiveUp).Scan(&one) == nil
	ok, why := doiVerdict(key, doi)
	if !ok && !knownDead {
		messagef("Not storing DOI %s for %s: %s.\n", doi, key, why)
	}
	return ok
}

// noteDOIUnchecked records that doi is stored without doi.org's answer (offline, or no
// answer): status 0 in doi_checks, the DOI tasks' "Unchecked" homework (Erik, 2026-12-01).
func noteDOIUnchecked(doi string) {
	dbExecSave("noteDOIUnchecked", `INSERT INTO doi_checks (doi, status, checked) VALUES (?, 0, ?) ON CONFLICT(doi) DO NOTHING`, doi, time.Now().Unix())
}

// doiChecksDeferred: a bulk run (a Check, Update all DBLP entries) asks doi.org nothing
// itself (Erik, 2026-12-03: one DOI after another, seconds each, made an update of all
// DBLP entries take an hour): a DOI never checked is stored and noted as unchecked, one
// that doi.org did not find before (fewer than doiFailsToGiveUp times) is not stored;
// the DOI tasks' Unchecked asks doi.org about both, 8 at a time.
var doiChecksDeferred bool

// deferDOIChecks starts deferring the DOI checks; the function it gives ends it.
func deferDOIChecks() func() {
	was := doiChecksDeferred
	doiChecksDeferred = true
	return func() { doiChecksDeferred = was }
}

// doiVerdict is doiAcceptable without a word: whether doi may be stored, and if not, why.
func doiVerdict(key, doi string) (bool, string) {
	if isTestDOI(doi) {
		return false, "10.5555/… is the prefix of items without a registered DOI (ACM's digital library): never registered at doi.org"
	}
	if doi == "" || !doiCheckOnWrite {
		return true, ""
	}
	var stored string
	if bibQueryRow(`SELECT value FROM bib_entries WHERE entry_key = ? AND field = 'doi'`, key).Scan(&stored) == nil && stored == doi {
		return true, "" // unchanged
	}
	var status, kept, fails int
	var failed int64
	pending := false // not found before, fewer than doiFailsToGiveUp times
	switch bibQueryRow(`SELECT status, kept, fails, failed FROM doi_checks WHERE doi = ?`, doi).Scan(&status, &kept, &fails, &failed) {
	case nil:
		linkDOICheck(doi, key) // key gives it (again)
		switch {
		case status == http.StatusNotFound && kept == 0 && fails >= doiFailsToGiveUp:
			return false, fmt.Sprintf("not registered at doi.org (not found %d times, on different days)", fails)
		case status == http.StatusNotFound && kept == 0:
			if time.Since(time.Unix(failed, 0)) < doiFailGap {
				return false, fmt.Sprintf("doi.org did not find it (%d of %d tries; tried again at a later check)", fails, doiFailsToGiveUp)
			}
			pending = true // due for its next try
		case status != 0:
			return true, ""
		}
	}
	if doiChecksDeferred || !onlineNow() {
		if pending {
			return false, fmt.Sprintf("doi.org did not find it (%d of %d tries; tried again by the DOI tasks' Unchecked)", fails, doiFailsToGiveUp)
		}
		noteDOIUnchecked(doi)
		linkDOICheck(doi, key)
		return true, ""
	}
	status = doiStatusWith(doiQuickClient, doi, 2)
	fails = recordDOIAnswer(doi, status)
	linkDOICheck(doi, key)
	switch {
	case status == http.StatusNotFound && fails >= doiFailsToGiveUp:
		return false, fmt.Sprintf("not registered at doi.org (not found %d times, on different days)", fails)
	case status == http.StatusNotFound:
		return false, fmt.Sprintf("doi.org did not find it (%d of %d tries; tried again at a later check)", fails, doiFailsToGiveUp)
	case status == 0 && pending:
		return false, fmt.Sprintf("doi.org did not find it before, and gave no answer now (%d of %d tries)", fails, doiFailsToGiveUp)
	}
	return true, ""
}

var (
	onlineMu      sync.Mutex
	onlineChecked time.Time
	onlineState   bool
)

// onlineNow tells whether the internet is there, probed again at most once a minute (the
// service runs for days; Online is only how it was when the program began).
func onlineNow() bool {
	onlineMu.Lock()
	defer onlineMu.Unlock()
	if time.Since(onlineChecked) > time.Minute {
		onlineState, onlineChecked = probeConnectivity(), time.Now()
	}
	return onlineState
}
