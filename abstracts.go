/*
 *
 * Module:    bibdb_manager
 * Component:
 * - bibtex_library
 *   - abstracts
 *
 * Abstracts (Erik, 2026-11-24/29): kept, until v30.229 dropped on import. An entry's
 * abstract is in a table of its own (entry_abstracts), not among its fields: abstracts
 * are long (all entries together could add ~400 MB), and so stay out of the loaded
 * library's memory, out of the field challenges, and out of what is shown when entries
 * are compared (Erik: there, only what identifies the publication). Each is kept with
 * an MD5 of its normalised text, so that two abstracts are compared quickly. An abstract
 * that differs from the one stored, from an import (harvest, sync), does not replace it:
 * it is kept as a candidate (entry_abstract_candidates), to be decided on later, side by
 * side. One set by hand (the edit tab) replaces it; the old one becomes a candidate.
 *
 * The field "abstract" still passes through the import as a field; the two places that
 * write an entry's fields (upsertBibEntryField, closeEntry) send it here.
 *
 * Creator: Henderik A. Proper (e.proper@acm.org), Luxembourg, in collaboration with Claude.ai
 *
 * Version of: 30.11.2026
 *
 */

package main

import (
	"crypto/md5"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// AbstractField is the field an abstract comes in as.
const AbstractField = "abstract"

var (
	// abstractSource says where abstracts written now come from ("harvest: x.bib",
	// "sync: refs", "edit"), for their record.
	abstractSource = "import"
	// abstractByPerson: an abstract written now is set by hand (it replaces the one stored).
	abstractByPerson bool
)

func ensureEntryAbstractsTablesExist() {
	tryCreateTableIfNeeded(`
		CREATE TABLE IF NOT EXISTS entry_abstracts (
		  entry_key TEXT PRIMARY KEY,
		  abstract  TEXT NOT NULL,
		  md5       TEXT NOT NULL,
		  source    TEXT NOT NULL DEFAULT '',
		  updated   INT  NOT NULL DEFAULT 0
		);`)
	tryCreateTableIfNeeded(`
		CREATE TABLE IF NOT EXISTS entry_abstract_candidates (
		  entry_key TEXT NOT NULL,
		  md5       TEXT NOT NULL,
		  abstract  TEXT NOT NULL,
		  source    TEXT NOT NULL DEFAULT '',
		  added     INT  NOT NULL DEFAULT 0,
		  PRIMARY KEY (entry_key, md5)
		);`)
}

// normaliseAbstract is an abstract as kept: in LaTeX (Erik, 2026-11-30: not HTML, not
// Unicode; see abstractToLaTeX), its whitespace (line breaks of the bib file) as single
// spaces, without a surrounding pair of braces.
func normaliseAbstract(s string) string {
	s = strings.Join(strings.Fields(abstractToLaTeX(s)), " ")
	if strings.HasPrefix(s, "{") && strings.HasSuffix(s, "}") && strings.Count(s, "{") == 1 {
		s = strings.TrimSpace(s[1 : len(s)-1])
	}
	return s
}

var (
	reAbstractJATS      = regexp.MustCompile(`<(/?)jats:([a-zA-Z-]+)[^>]*>`)
	reAbstractBlockTag  = regexp.MustCompile(`(?i)</?(p|br|div|span|sec|title|abstract)(\s[^>]*)?/?>`)
	reAbstractNumEntity = regexp.MustCompile(`&#([xX]?[0-9a-fA-F]+);`)
	reAbstractBare      = regexp.MustCompile(`(^|[^\\])([&%])`)
)

// abstractToLaTeX turns what an abstract may come in with into LaTeX: HTML and JATS
// (Crossref) markup (paragraphs dropped; italics, sub- and superscripts as in
// html_commands_map), entities (html_character_map, numeric ones), Unicode
// (unicode_map), and a bare & or %. An abstract in LaTeX already stays as it is.
func abstractToLaTeX(s string) string {
	s = reAbstractJATS.ReplaceAllStringFunc(s, func(m string) string {
		sub := reAbstractJATS.FindStringSubmatch(m)
		switch strings.ToLower(sub[2]) {
		case "italic":
			return "<" + sub[1] + "i>"
		case "sub", "sup":
			return "<" + sub[1] + strings.ToLower(sub[2]) + ">"
		}
		return " "
	})
	s = reAbstractBlockTag.ReplaceAllString(s, " ")
	s = applyHtmlCmds(s)
	s = strings.NewReplacer("&amp;", "&", "&lt;", "$<$", "&gt;", "$>$", "&quot;", `"`, "&apos;", "'").Replace(s)
	s = reAbstractNumEntity.ReplaceAllStringFunc(s, func(m string) string {
		num := m[2 : len(m)-1]
		base := 10
		if num[0] == 'x' || num[0] == 'X' {
			num, base = num[1:], 16
		}
		if n, err := strconv.ParseInt(num, base, 32); err == nil {
			return string(rune(n))
		}
		return m
	})
	s = applyHtmlCharMap(s)
	s = applyUnicodeMap(s)
	for {
		t := reAbstractBare.ReplaceAllString(s, `$1\$2`)
		if t == s {
			return s
		}
		s = t
	}
}

// abstractMD5 is the MD5 by which two abstracts are compared: of the text in lower case,
// letters and digits only (braces, punctuation, spacing and TeX accents don't count).
func abstractMD5(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(texToText(s)) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	sum := md5.Sum([]byte(b.String()))
	return hex.EncodeToString(sum[:])
}

// setEntryAbstract keeps text as key's abstract: when it has none, or by hand
// (abstractByPerson; "" removes it). The same abstract (by its MD5) changes nothing;
// another one from an import is kept as a candidate.
func setEntryAbstract(key, text string) {
	text = normaliseAbstract(text)
	now := time.Now().Unix()
	var oldText, oldMD5, oldSource string
	has := bibQueryRow(`SELECT abstract, md5, source FROM entry_abstracts WHERE entry_key = ?`, key).Scan(&oldText, &oldMD5, &oldSource) == nil
	if text == "" {
		if abstractByPerson && has {
			keepAbstractCandidate(key, oldText, oldMD5, oldSource)
			dbExecSave("setEntryAbstract: delete", `DELETE FROM entry_abstracts WHERE entry_key = ?`, key)
		}
		return
	}
	sum := abstractMD5(text)
	switch {
	case has && sum == oldMD5:
		return
	case has && !abstractByPerson:
		keepAbstractCandidate(key, text, sum, abstractSource)
		return
	case has:
		keepAbstractCandidate(key, oldText, oldMD5, oldSource)
	}
	dbExecSave("setEntryAbstract", `INSERT INTO entry_abstracts (entry_key, abstract, md5, source, updated) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(entry_key) DO UPDATE SET abstract = excluded.abstract, md5 = excluded.md5, source = excluded.source, updated = excluded.updated`,
		key, text, sum, abstractSource, now)
	dbExecSave("setEntryAbstract: candidate taken", `DELETE FROM entry_abstract_candidates WHERE entry_key = ? AND md5 = ?`, key, sum)
}

// keepAbstractCandidate keeps an abstract of key that is not (or no longer) its own.
func keepAbstractCandidate(key, text, sum, source string) {
	dbExecSave("keepAbstractCandidate", `INSERT OR IGNORE INTO entry_abstract_candidates (entry_key, md5, abstract, source, added) VALUES (?, ?, ?, ?, ?)`,
		key, sum, text, source, time.Now().Unix())
}

// mergeAbstract carries source's abstract (and candidates) over to target, merged into
// it: its abstract when target has none, else a candidate.
func mergeAbstract(source, target string) {
	var text, sum, src string
	if bibQueryRow(`SELECT abstract, md5, source FROM entry_abstracts WHERE entry_key = ?`, source).Scan(&text, &sum, &src) == nil {
		var has int
		bibQueryRow(`SELECT COUNT(*) FROM entry_abstracts WHERE entry_key = ?`, target).Scan(&has) //nolint:errcheck
		if has == 0 {
			dbExecSave("mergeAbstract", `UPDATE entry_abstracts SET entry_key = ? WHERE entry_key = ?`, target, source)
		} else {
			var same int
			bibQueryRow(`SELECT COUNT(*) FROM entry_abstracts WHERE entry_key = ? AND md5 = ?`, target, sum).Scan(&same) //nolint:errcheck
			if same == 0 {
				keepAbstractCandidate(target, text, sum, src)
			}
		}
	}
	dbExecSave("mergeAbstract: candidates", `UPDATE OR IGNORE entry_abstract_candidates SET entry_key = ? WHERE entry_key = ?`, target, source)
}

// deleteEntryAbstracts removes key's abstract and candidates (the entry is deleted, or
// merged away after mergeAbstract).
func deleteEntryAbstracts(key string) {
	dbExecSave("deleteEntryAbstracts", `DELETE FROM entry_abstracts WHERE entry_key = ?`, key)
	dbExecSave("deleteEntryAbstracts: candidates", `DELETE FROM entry_abstract_candidates WHERE entry_key = ?`, key)
}

// entryAbstract is key's abstract ("" when none), read through conn (the web UI's
// read-only connection) or, when nil, the library's.
func entryAbstract(conn *sql.DB, key string) string {
	var text string
	if conn != nil {
		conn.QueryRow(`SELECT abstract FROM entry_abstracts WHERE entry_key = ?`, key).Scan(&text) //nolint:errcheck // no table yet: none
	} else {
		bibQueryRow(`SELECT abstract FROM entry_abstracts WHERE entry_key = ?`, key).Scan(&text) //nolint:errcheck
	}
	return text
}

// entryAbstractCandidates is the number of key's abstract candidates.
func entryAbstractCandidates(conn *sql.DB, key string) int {
	var n int
	conn.QueryRow(`SELECT COUNT(*) FROM entry_abstract_candidates WHERE entry_key = ?`, key).Scan(&n) //nolint:errcheck
	return n
}

// TWebAbstract is an abstract as the web UI shows it.
type TWebAbstract struct {
	MD5    string `json:"md5"`
	Text   string `json:"text"`
	Source string `json:"source"`
	When   int64  `json:"when"`
}

// handleAbstracts serves an entry's abstract and its candidates (GET
// /api/abstracts/<key>), and decides on a candidate (POST, {"action": "choose" |
// "dismiss", "md5": … | "all"}): a task, as an edit is.
func (w *TWebUI) handleAbstracts(rw http.ResponseWriter, r *http.Request) {
	key := strings.TrimPrefix(r.URL.Path, "/"+w.token+"/api/abstracts/")
	if r.Method == http.MethodPost {
		var req struct {
			Action string `json:"action"`
			MD5    string `json:"md5"`
		}
		if json.NewDecoder(http.MaxBytesReader(rw, r.Body, 1<<16)).Decode(&req) != nil || req.MD5 == "" ||
			(req.Action != "choose" && req.Action != "dismiss") || (req.Action == "choose" && req.MD5 == "all") {
			http.Error(rw, "not a valid request", http.StatusBadRequest)
			return
		}
		cmd := []string{"-" + req.Action + "_abstract", key, req.MD5}
		cwd, _ := os.Getwd()
		v := &TWebSave{cmds: [][]string{cmd}, dir: cwd, out: &collectSink{},
			outcome: func(codes []int) (bool, string) {
				if len(codes) == 1 && codes[0] == 0 {
					return true, map[string]string{"choose": "This abstract is the entry's now; the old one is kept among the others.",
						"dismiss": "Dropped."}[req.Action]
				}
				return false, "Not done: see the task's report in the Activity tab."
			}}
		w.answerSave(rw, v)
		return
	}
	ro, err := openReadOnly()
	if err != nil {
		http.Error(rw, err.Error(), http.StatusInternalServerError)
		return
	}
	defer ro.Close()
	out := map[string]any{"key": key}
	var cur TWebAbstract
	if ro.QueryRow(`SELECT md5, abstract, source, updated FROM entry_abstracts WHERE entry_key = ?`, key).Scan(&cur.MD5, &cur.Text, &cur.Source, &cur.When) == nil {
		out["current"] = cur
	}
	others := []TWebAbstract{}
	if rows, err := ro.Query(`SELECT md5, abstract, source, added FROM entry_abstract_candidates WHERE entry_key = ? ORDER BY added DESC`, key); err == nil {
		for rows.Next() {
			var a TWebAbstract
			if rows.Scan(&a.MD5, &a.Text, &a.Source, &a.When) == nil {
				others = append(others, a)
			}
		}
		rows.Close()
	}
	out["others"] = others
	writeJSON(rw, out)
}
