/*
 *
 * Module:    bibdb_manager
 * Component:
 * - bibtex_library
 *   - keywords
 *
 * Keywords (Erik, 2026-12-23): until v30.425 dropped on import. An entry's keywords are its
 * field "keywords", kept as "a, b, c" (normaliseKeywords): short, so among the fields, unlike
 * abstracts. In lower case (Erik, 2026-12-23; v30.430): a capitalised word is lowered, an
 * acronym or a name with inner capitals (DSS, LeanIX) is kept (lowerKeyword). An import that brings other keywords than the entry has does not replace them,
 * and is not a question: they are kept as a candidate (entry_keyword_candidates), to be
 * decided on in the entry's pop-up: use them, add them to the entry's, or drop them. Keywords
 * that the entry has already, all of them, are no candidate.
 *
 * Creator: Henderik A. Proper (e.proper@acm.org), Luxembourg, in collaboration with Claude.ai
 *
 * Version of: 23.12.2026
 *
 */

package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"
	"unicode"
)

// KeywordsField is the field of an entry's keywords.
const KeywordsField = "keywords"

func ensureEntryKeywordsTableExists() {
	tryCreateTableIfNeeded(`
		CREATE TABLE IF NOT EXISTS entry_keyword_candidates (
		  entry_key TEXT NOT NULL,
		  set_key   TEXT NOT NULL,
		  keywords  TEXT NOT NULL,
		  source    TEXT NOT NULL DEFAULT '',
		  added     INT  NOT NULL DEFAULT 0,
		  PRIMARY KEY (entry_key, set_key)
		);`)
}

// splitKeywords are the keywords of a value: separated by commas, semicolons or middle
// dots (a line break of a bib file can fall inside one); each with its spacing made
// single, the same one (by keywordLetters) once.
func splitKeywords(value string) []string {
	var keywords []string
	seen := map[string]bool{}
	for _, keyword := range strings.FieldsFunc(value, func(r rune) bool { return r == ',' || r == ';' || r == '·' }) {
		keyword = strings.Join(strings.Fields(keyword), " ")
		if len(keyword) > 1 && strings.HasPrefix(keyword, "{") && strings.HasSuffix(keyword, "}") && strings.Count(keyword, "{") == 1 {
			keyword = strings.TrimSpace(keyword[1 : len(keyword)-1])
		}
		keyword = lowerKeyword(keyword)
		letters := keywordLetters(keyword)
		if letters == "" || seen[letters] {
			continue
		}
		seen[letters] = true
		keywords = append(keywords, keyword)
	}
	return keywords
}

// lowerKeyword is a keyword in lower case: each word (and each part of a hyphenated one)
// that is only capitalised, "Digital", is lowered; an acronym (DSS), a name with inner
// capitals (LeanIX), and anything with TeX in it stay as they are.
func lowerKeyword(keyword string) string {
	words := strings.Split(keyword, " ")
	for n, word := range words {
		parts := strings.Split(word, "-")
		for m, part := range parts {
			runes := []rune(part)
			if len(runes) > 0 && unicode.IsUpper(runes[0]) && !strings.ContainsFunc(string(runes[1:]), func(r rune) bool { return !unicode.IsLower(r) }) {
				parts[m] = strings.ToLower(part)
			}
		}
		words[n] = strings.Join(parts, "-")
	}
	return strings.Join(words, " ")
}

// doLowerKeywords puts the keywords of every entry as kept now (-lower_keywords; once, for
// those kept before v30.430).
func doLowerKeywords() {
	if !openLibraryToUpdate() {
		return
	}
	type tChange struct{ key, value string }
	var changes []tChange
	rows, err := bibQuery(`SELECT entry_key, value FROM bib_entries WHERE field = ?`, KeywordsField)
	if err != nil {
		messagef("lower_keywords: %s\n", err)
		endRun(1)
	}
	for rows.Next() {
		var key, value string
		if rows.Scan(&key, &value) == nil && normaliseKeywords(value) != value {
			changes = append(changes, tChange{key, normaliseKeywords(value)})
		}
	}
	rows.Close()
	for _, c := range changes {
		Library.SetEntryFieldValue(c.key, KeywordsField, c.value)
	}
	if len(changes) > 0 {
		bibEntriesModified = true
	}
	messagef("Keywords put in lower case: %d entries\n", len(changes))
}

// normaliseKeywords is a value of keywords as kept: "a, b, c".
func normaliseKeywords(value string) string { return strings.Join(splitKeywords(value), ", ") }

// keywordLetters is a keyword as compared: lower case, letters and digits only.
func keywordLetters(keyword string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(texToText(keyword)) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// keywordSetKey identifies a set of keywords, whatever their order and spelling.
func keywordSetKey(value string) string {
	var letters []string
	for _, keyword := range splitKeywords(value) {
		letters = append(letters, keywordLetters(keyword))
	}
	slices.Sort(letters)
	return strings.Join(letters, "|")
}

// keywordsWithin tells whether all keywords of value are among those of in.
func keywordsWithin(value, in string) bool {
	have := map[string]bool{}
	for _, keyword := range splitKeywords(in) {
		have[keywordLetters(keyword)] = true
	}
	for _, keyword := range splitKeywords(value) {
		if !have[keywordLetters(keyword)] {
			return false
		}
	}
	return true
}

// addKeywords is current with the keywords of more that it lacks added.
func addKeywords(current, more string) string {
	return normaliseKeywords(current + ", " + more)
}

// resolveKeywords is what an import's keywords make of key's: they fill an empty field;
// others than it has are kept as a candidate, and the entry keeps its own.
func resolveKeywords(key, source, challenge, current string) string {
	challenge, current = normaliseKeywords(challenge), normaliseKeywords(current)
	switch {
	case challenge == "":
		return current
	case current == "":
		return challenge
	case !keywordsWithin(challenge, current):
		keepKeywordCandidate(key, challenge, source)
	}
	return current
}

// keepKeywordCandidate keeps keywords of key that are not (or no longer) its own.
func keepKeywordCandidate(key, keywords, source string) {
	if keywords = normaliseKeywords(keywords); keywords == "" {
		return
	}
	dbExecSave("keepKeywordCandidate", `INSERT OR IGNORE INTO entry_keyword_candidates (entry_key, set_key, keywords, source, added) VALUES (?, ?, ?, ?, ?)`,
		key, keywordSetKey(keywords), keywords, source, time.Now().Unix())
}

// mergeKeywordCandidates carries source's candidates over to target, merged into it (the
// keywords themselves are a field, merged as fields are).
func mergeKeywordCandidates(source, target string) {
	dbExecSave("mergeKeywordCandidates", `UPDATE OR IGNORE entry_keyword_candidates SET entry_key = ? WHERE entry_key = ?`, target, source)
	dbExecSave("mergeKeywordCandidates: left", `DELETE FROM entry_keyword_candidates WHERE entry_key = ?`, source)
}

// deleteKeywordCandidates removes key's candidates (the entry is deleted).
func deleteKeywordCandidates(key string) {
	dbExecSave("deleteKeywordCandidates", `DELETE FROM entry_keyword_candidates WHERE entry_key = ?`, key)
}

// entryKeywordCandidates is the number of key's keyword candidates.
func entryKeywordCandidates(conn *sql.DB, key string) int {
	var n int
	conn.QueryRow(`SELECT COUNT(*) FROM entry_keyword_candidates WHERE entry_key = ?`, key).Scan(&n) //nolint:errcheck // no table yet: none
	return n
}

// --- deciding on a candidate ---

// decideKeywordsCommand checks the arguments of -use_keywords, -add_keywords and
// -dismiss_keywords.
func decideKeywordsCommand(action string, args []string) {
	if len(args) != 2 {
		messagef("Usage: -%s_keywords <key> <set key of a candidate%s>\n", action, map[bool]string{true: " | all"}[action == "dismiss"])
		endRun(1)
	}
	doDecideKeywords(action, args)
}

// doDecideKeywords decides on a candidate of key's keywords (-use_keywords, -add_keywords,
// -dismiss_keywords <key> <set key|all>): use them instead of the entry's (which become a
// candidate), add them to the entry's, or drop them.
func doDecideKeywords(action string, args []string) {
	if !openLibraryToUpdate() {
		return
	}
	key := resolveUserKey(args[0])
	if !Library.EntryExists(key) {
		messagef("%s_keywords: entry not found: %s\n", action, args[0])
		endRun(1)
	}
	if action == "dismiss" && args[1] == "all" {
		dbExecSave("dismissKeywords: all", `DELETE FROM entry_keyword_candidates WHERE entry_key = ?`, key)
		messagef("Other keywords of %s dropped\n", key)
		return
	}
	var keywords, source string
	if bibQueryRow(`SELECT keywords, source FROM entry_keyword_candidates WHERE entry_key = ? AND set_key = ?`, key, args[1]).Scan(&keywords, &source) != nil {
		messagef("%s_keywords: %s has no other keywords %q\n", action, args[0], args[1])
		endRun(1)
	}
	dbExecSave("decideKeywords", `DELETE FROM entry_keyword_candidates WHERE entry_key = ? AND set_key = ?`, key, args[1])
	current := normaliseKeywords(Library.EntryFieldValueity(key, KeywordsField))
	switch action {
	case "use":
		setFieldByHand(key, KeywordsField, keywords)
		keepKeywordCandidate(key, current, "earlier")
		messagef("Keywords of %s: those from %s; the old ones are kept among the others\n", key, source)
	case "add":
		setFieldByHand(key, KeywordsField, addKeywords(current, keywords))
		messagef("Keywords of %s: those from %s added\n", key, source)
	default:
		messagef("Other keywords of %s dropped (from %s)\n", key, source)
	}
}

// --- the web UI ---

// TWebKeywords are keywords as the web UI shows them.
type TWebKeywords struct {
	SetKey   string   `json:"set_key"`
	Keywords []string `json:"keywords"`
	New      []string `json:"new,omitempty"` // those the entry lacks
	Source   string   `json:"source"`
	When     int64    `json:"when"`
}

// handleKeywords serves an entry's keyword candidates (GET /api/keywords/<key>), and
// decides on one (POST, {"action": "use" | "add" | "dismiss", "set_key": … | "all"}): a
// task, as an edit is. {"action": "find", "from": "metadata" | "openalex"} looks for
// keywords elsewhere (findKeywords).
func (w *TWebUI) handleKeywords(rw http.ResponseWriter, r *http.Request) {
	key := strings.TrimPrefix(r.URL.Path, "/"+w.token+"/api/keywords/")
	if r.Method == http.MethodPost {
		var req struct {
			Action string `json:"action"`
			SetKey string `json:"set_key"`
			From    string `json:"from"`    // find: the lookup (keywords_lookup.go)
			Keyword string `json:"keyword"` // remove, addone: the keyword (addone: or several, with commas)
		}
		if json.NewDecoder(http.MaxBytesReader(rw, r.Body, 1<<16)).Decode(&req) != nil {
			http.Error(rw, "not a valid request", http.StatusBadRequest)
			return
		}
		switch req.Action {
		case "find":
			w.findKeywords(rw, key, req.From)
			return
		case "remove", "addone":
			w.changeKeywords(rw, key, req.Action == "remove", req.Keyword)
			return
		}
		if req.SetKey == "" ||
			!slices.Contains([]string{"use", "add", "dismiss"}, req.Action) || (req.Action != "dismiss" && req.SetKey == "all") {
			http.Error(rw, "not a valid request", http.StatusBadRequest)
			return
		}
		cmd := []string{"-" + req.Action + "_keywords", key, req.SetKey}
		cwd, _ := os.Getwd()
		v := &TWebSave{cmds: [][]string{cmd}, dir: cwd, out: &collectSink{},
			outcome: func(codes []int) (bool, string) {
				if len(codes) == 1 && codes[0] == 0 {
					return true, map[string]string{"use": "These are the entry's keywords now; the old ones are kept among the others.",
						"add": "Added to the entry's keywords.", "dismiss": "Dropped."}[req.Action]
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
	var current string
	ro.QueryRow(`SELECT value FROM bib_entries WHERE entry_key = ? AND field = ?`, key, KeywordsField).Scan(&current) //nolint:errcheck // none
	others := []TWebKeywords{}
	if rows, err := ro.Query(`SELECT set_key, keywords, source, added FROM entry_keyword_candidates WHERE entry_key = ? ORDER BY added DESC`, key); err == nil {
		for rows.Next() {
			var k TWebKeywords
			var keywords string
			if rows.Scan(&k.SetKey, &keywords, &k.Source, &k.When) == nil {
				k.Keywords = splitKeywords(keywords)
				for _, keyword := range k.Keywords {
					if !keywordsWithin(keyword, current) {
						k.New = append(k.New, keyword)
					}
				}
				others = append(others, k)
			}
		}
		rows.Close()
	}
	writeJSON(rw, map[string]any{"key": key, "current": splitKeywords(current), "others": others})
}

// changeKeywords takes a keyword away from key's, or adds keywords to them (the pop-up's
// chips and its Add), as an edit of the field.
func (w *TWebUI) changeKeywords(rw http.ResponseWriter, key string, remove bool, keyword string) {
	if normaliseKeywords(keyword) == "" {
		http.Error(rw, "no keyword", http.StatusBadRequest)
		return
	}
	ro, err := openReadOnly()
	if err != nil {
		http.Error(rw, err.Error(), http.StatusInternalServerError)
		return
	}
	var current string
	ro.QueryRow(`SELECT value FROM bib_entries WHERE entry_key = ? AND field = ?`, key, KeywordsField).Scan(&current) //nolint:errcheck // none
	ro.Close()
	value, said := addKeywords(current, keyword), "Added."
	if remove {
		gone := keywordLetters(lowerKeyword(keyword))
		var kept []string
		for _, k := range splitKeywords(current) {
			if keywordLetters(k) != gone {
				kept = append(kept, k)
			}
		}
		value, said = strings.Join(kept, ", "), "Taken away."
	}
	if value == normaliseKeywords(current) {
		writeJSON(rw, map[string]any{"ok": true, "message": "No change."})
		return
	}
	cwd, _ := os.Getwd()
	v := &TWebSave{cmds: [][]string{{"-set_field", key, KeywordsField, value}}, dir: cwd, out: &collectSink{},
		outcome: func(codes []int) (bool, string) {
			if len(codes) == 1 && codes[0] == 0 {
				return true, said
			}
			return false, "Not saved: see the task's report in the Activity tab."
		}}
	w.answerSave(rw, v)
}

// findKeywords asks the sources of a lookup for key's keywords, and keeps what they have as
// candidates: the sources are read first, then a task keeps what they gave.
func (w *TWebUI) findKeywords(rw http.ResponseWriter, key, lookup string) {
	if keywordLookups[lookup] == nil {
		http.Error(rw, "no such lookup", http.StatusBadRequest)
		return
	}
	ro, err := openReadOnly()
	if err != nil {
		http.Error(rw, err.Error(), http.StatusInternalServerError)
		return
	}
	var current string
	ro.QueryRow(`SELECT value FROM bib_entries WHERE entry_key = ? AND field = ?`, key, KeywordsField).Scan(&current) //nolint:errcheck // none
	sources := lookupKeywords(ro, key, lookup)
	ro.Close()
	var said []string
	var cmds [][]string
	for _, src := range sources {
		name := strings.ToUpper(src.Source[:1]) + src.Source[1:]
		switch {
		case src.Keywords == "":
			said = append(said, name+": "+src.Note+".")
		case keywordsWithin(src.Keywords, current):
			said = append(said, name+": only keywords the entry has.")
		default:
			said = append(said, name+": "+src.Keywords+".")
			cmds = append(cmds, []string{"-keep_keywords", key, src.Source, src.Keywords})
		}
	}
	message := strings.Join(said, " ")
	if len(cmds) == 0 {
		writeJSON(rw, map[string]any{"ok": true, "found": false, "message": "Nothing new. " + message})
		return
	}
	cwd, _ := os.Getwd()
	v := &TWebSave{cmds: cmds, dir: cwd, out: &collectSink{},
		outcome: func(codes []int) (bool, string) {
			for _, code := range codes {
				if code != 0 {
					return false, "Not kept: see the task's report in the Activity tab."
				}
			}
			return true, "Kept among the other keywords, to decide on. " + message
		}}
	w.answerSave(rw, v)
}

// agentProposeKeywords offers keywords for an entry (agent call "propose_keywords", MCP tool
// bib_propose_keywords; Erik, 2026-12-23: reposiTUm's keywords, an "add" challenge): those
// it lacks are kept as a candidate, with the reason as their source, for the person to add
// or not. A short task keeps them, as an import's are kept.
func agentProposeKeywords(s *TService, ro *sql.DB, a TAgentArgs) (any, error) {
	key, reason := agentResolveKey(ro, a.Key), strings.TrimSpace(a.Reason)
	switch {
	case key == "":
		return nil, fmt.Errorf("propose_keywords: no entry %q in the library", a.Key)
	case reason == "":
		return nil, fmt.Errorf("propose_keywords: give a reason: where the keywords come from")
	case s == nil:
		return nil, fmt.Errorf("propose_keywords: only the service keeps keywords")
	}
	var current string
	ro.QueryRow(`SELECT value FROM bib_entries WHERE entry_key = ? AND field = ?`, key, KeywordsField).Scan(&current) //nolint:errcheck // none
	var lacking []string
	for _, keyword := range splitKeywords(a.Keywords) {
		if !keywordsWithin(keyword, current) {
			lacking = append(lacking, keyword)
		}
	}
	if len(lacking) == 0 {
		return map[string]any{"key": key, "message": "The entry has these keywords already: nothing kept."}, nil
	}
	cwd, _ := os.Getwd()
	v := &TWebSave{cmds: [][]string{{"-keep_keywords", key, reason, strings.Join(lacking, ", ")}}, dir: cwd, out: &collectSink{}, from: "agent " + a.client,
		outcome: func(codes []int) (bool, string) { return len(codes) == 1 && codes[0] == 0, "" }}
	if _, err := s.saveOrQueue(v); err != nil {
		return nil, fmt.Errorf("propose_keywords: %w", err)
	}
	return map[string]any{"key": key, "new": lacking,
		"message": "Kept among the entry's other keywords (now, or once the running task ends): the person adds them, or not, in its pop-up."}, nil
}
