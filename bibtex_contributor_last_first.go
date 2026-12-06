/*
 *
 * Module:    bibdb_manager
 * Component:
 * - bibtex_library
 *   - bibtex_contributor_last_first
 *
 * Contributor names stored as "Last, First" (step 23, Erik 2026-12-02). 98k contributors
 * were stored "First Last" (mostly made from DBLP's names), against 232k "Last, First";
 * the web UI showed them in a form of their own that reads the other way round (v30.224).
 * Now the stored name is "Last, First":
 * - a contributor made from now on is stored "Last, First" (lastFirstName), the name it was
 *   made from kept as a name form;
 * - -names_last_first turns the stored "First Last" names into "Last, First", once: the
 *   contributor's own form that reads as its name the other way round, else BibTeX's own
 *   reading of the name. The old name stays a name form, so nothing that used it is lost.
 *
 * BibTeX's own reading (bibtexLastFirst): "First von Last" has as last part the last word,
 * with the lower-case words before it (von, van der, de la) in front of it: "Ludwig van
 * Beethoven" → "van Beethoven, Ludwig". BibTeX reads "First Last" and "Last, First" alike,
 * so a reference renders as before. A name of one word, a braced name ("{Standish Group}"),
 * DBLP's numbered names ("Hui Yang 0001") and "others" stay as they are.
 *
 * Creator: Henderik A. Proper (e.proper@acm.org), Luxembourg, in collaboration with Claude.ai
 *
 * Version of: 02.12.2026
 *
 */

package main

import (
	"fmt"
	"os"
	"sort"
	"strings"
	"time"
	"unicode"
)

// bibtexNameWords are the words of a name, split at spaces outside braces.
func bibtexNameWords(name string) []string {
	var words []string
	depth, start := 0, -1
	for i, r := range name {
		switch {
		case r == '{':
			depth++
		case r == '}':
			depth--
		}
		if r == ' ' && depth == 0 {
			if start >= 0 {
				words = append(words, name[start:i])
				start = -1
			}
			continue
		}
		if start < 0 {
			start = i
		}
	}
	if start >= 0 {
		words = append(words, name[start:])
	}
	return words
}

// bibtexWordLower tells whether a word starts with a lower-case letter, as BibTeX sees it:
// braces and an accent command ("{\"u}", "{\c c}") are looked through. A word that starts
// with a brace group of its own ("{van}") counts as upper case, as in BibTeX.
func bibtexWordLower(word string) bool {
	if strings.HasPrefix(word, "{") && !strings.HasPrefix(word, "{\\") {
		return false
	}
	s := strings.TrimLeft(word, "{")
	if strings.HasPrefix(s, "\\") { // an accent command: \" \' \^ \~ \` \= \. or \c, \v, \H, ...
		s = s[1:]
		if s != "" && !unicode.IsLetter(rune(s[0])) {
			s = s[1:]
		} else if len(s) > 1 && (s[1] == ' ' || s[1] == '{') {
			s = s[1:]
		}
		s = strings.TrimLeft(s, " {")
	}
	for _, r := range s {
		if unicode.IsLetter(r) {
			return unicode.IsLower(r)
		}
	}
	return false
}

// bibtexLastFirst is name ("First von Last") as "von Last, First", as BibTeX reads it; ""
// when it is not such a name (it has a comma, is one word, ends in a number, or "others").
func bibtexLastFirst(name string) string {
	name = strings.TrimSpace(name)
	if name == "" || strings.Contains(name, ",") || strings.EqualFold(name, "others") {
		return ""
	}
	w := bibtexNameWords(name)
	n := len(w)
	if n < 2 || strings.Trim(w[n-1], "0123456789") == "" {
		return ""
	}
	gen := "" // a generation at the end: "von Last, Jr., First"
	if n >= 3 && nameGenerations[strings.TrimSuffix(w[n-1], ".")] {
		gen, w, n = w[n-1], w[:n-1], n-1
	}
	join := func(last, first string) string {
		if gen != "" {
			return last + ", " + gen + ", " + first
		}
		return last + ", " + first
	}
	von := -1 // the first lower-case word after the first, before the last
	for i := 1; i < n-1; i++ {
		if bibtexWordLower(w[i]) {
			von = i
			break
		}
	}
	if von < 0 {
		return join(w[n-1], strings.Join(w[:n-1], " "))
	}
	return join(strings.Join(w[von:], " "), strings.Join(w[:von], " ")) // von and Last together
}

// nameGenerations are the words of a generation at the end of a name.
var nameGenerations = map[string]bool{"Jr": true, "Sr": true, "Jun": true, "Sen": true, "II": true, "III": true, "IV": true}

// lastFirstName is the name a contributor made from name is stored under: name as "Last,
// First" (bibtexLastFirst), unless it is not such a name, or another contributor is
// stored under that form already (a homonym kept apart by the order of its name).
func (l *TBibTeXLibrary) lastFirstName(name string) string {
	lf := bibtexLastFirst(name)
	if lf == "" {
		lf = vonInFront(name) // "Souza, Rodrigo Santos de" → "de Souza, Rodrigo Santos"
	}
	if lf == "" {
		return name
	}
	if _, held := l.NameToContributorID[lf]; held {
		return name
	}
	if _, shared := l.AmbiguousNameToContributorIDs[lf]; shared {
		return name
	}
	return lf
}

// newContributor makes a contributor from name: stored under lastFirstName(name), with
// name (and the stored name) as its name forms. Gives its id.
func (l *TBibTeXLibrary) newContributor(name string) string {
	stored := l.lastFirstName(name)
	id := l.NewKey()
	l.ContributorByID[id] = &TContributor{Name: stored}
	l.NameToContributorID[name] = id
	l.NameToContributorID[stored] = id
	upsertContributorToDB(id, stored, "")
	upsertContributorNameToDB(id, stored)
	upsertContributorNameToDB(id, name)
	return id
}

// doNamesLastFirst is -names_last_first: the contributors stored "First Last" are stored
// "Last, First" (bibtexLastFirst), in one transaction; the old name stays a name form.
// Left as they are: names that are not "First Last" (one word, braced, numbered), and
// those whose "Last, First" another contributor holds, as its stored name (a homonym) or as
// a name form (probably the same person, kept apart): listed in names_last_first.log, to
// merge or keep apart by hand. The service loads the library afresh after it.
func doNamesLastFirst() {
	if !openLibraryToUpdate() {
		return
	}
	type tContributor struct{ id, name string }
	var all []tContributor
	rows, err := bibQuery(`SELECT id, name FROM contributors`)
	if err != nil {
		Library.Error("names_last_first: %s", err)
		return
	}
	for rows.Next() {
		var c tContributor
		if rows.Scan(&c.id, &c.name) == nil {
			all = append(all, c)
		}
	}
	rows.Close()
	// Who holds a name, as stored name or as name form: a name another contributor holds
	// would become shared, and the checks then give that one the positions (a merge
	// nobody decided: 150 positions on the test library).
	held := map[string][]string{}
	note := func(name, id string) {
		for _, h := range held[name] {
			if h == id {
				return
			}
		}
		held[name] = append(held[name], id)
	}
	for _, c := range all {
		note(c.name, c.id)
	}
	if rows, err = bibQuery(`SELECT id, name FROM contributor_names WHERE name LIKE '%,%'`); err == nil {
		for rows.Next() {
			var id, name string
			if rows.Scan(&id, &name) == nil {
				note(name, id)
			}
		}
		rows.Close()
	}
	stored := map[string]string{}
	for _, c := range all {
		stored[c.id] = c.name
	}
	var clashes []string
	changed := 0
	beginBibTransaction()
	for _, c := range all {
		lf := bibtexLastFirst(c.name)
		if lf == "" {
			lf = vonInFront(c.name) // the von part in front (bibtex_contributor_von_first.go)
		}
		if lf == "" {
			continue
		}
		var others []string
		for _, h := range held[lf] {
			if h != c.id {
				others = append(others, fmt.Sprintf("%s (%q)", h, stored[h]))
			}
		}
		if len(others) > 0 {
			clashes = append(clashes, fmt.Sprintf("%s %q: %q is held by %s", c.id, c.name, lf, strings.Join(others, ", ")))
			continue
		}
		if bibExec(`UPDATE contributors SET name = ? WHERE id = ?`, lf, c.id) != nil {
			rollbackBibTransaction()
			Library.Error("names_last_first: could not rename %s", c.id)
			return
		}
		upsertContributorNameToDB(c.id, c.name)
		upsertContributorNameToDB(c.id, lf)
		changed++
	}
	commitBibTransaction()
	setTableDate("contributors", time.Now().UnixMicro())
	if changed > 0 {
		bibEntriesModified = true
		// The entries in memory hold their author and editor text as built from the old
		// names: a refresh of the contributors leaves them so (a sync after it wrote "Qin Ma").
		writesNeedReload("contributor names changed (names_last_first)")
	}
	sort.Strings(clashes)
	if len(clashes) > 0 {
		logPath := libraryBase() + tablesFolderSuffix + "/names_last_first.log"
		text := fmt.Sprintf("# %s: stored \"First Last\", left so: another contributor holds \"Last, First\" (its name, or a name form: probably the same person)\n%s\n",
			time.Now().Format(time.DateTime), strings.Join(clashes, "\n"))
		os.MkdirAll(libraryBase()+tablesFolderSuffix, 0o755) //nolint:errcheck // OpenFile reports a failure
		if f, err := os.OpenFile(logPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err != nil {
			messagef("Could not write %s: %s\n", logPath, err)
		} else {
			f.WriteString(text) //nolint:errcheck
			f.Close()
		}
	}
	resultf("Contributors now stored \"von Last, First\": %d; left as they were (another contributor holds that name: a homonym, or probably the same person): %d, see names_last_first.log.\n",
		changed, len(clashes))
}
