/*
 *
 * Module:    bibdb_manager
 * Component:
 * - bibtex_library
 *   - abstracts_harvest
 *
 * Harvesting abstracts again from bib files already harvested (Erik, 2026-11-30): until
 * v30.229 the abstracts in harvested files were dropped. -harvest_abstracts reads such
 * files (by default those in Harvest/Done) for their abstracts only: each entry with an
 * abstract is found by its key (the harvest kept it as a key alias), its title is
 * compared with the library's, and the abstract is kept as an import's (abstracts.go):
 * the entry's abstract when it has none, else a candidate. Nothing else of the entry is
 * read, so the matching of a harvest, and its questions, are not done again. Its keywords
 * likewise (v30.425; until then dropped too): the entry's when it has none, else a
 * candidate (keywords.go).
 *
 * Creator: Henderik A. Proper (e.proper@acm.org), Luxembourg, in collaboration with Claude.ai
 *
 * Version of: 30.11.2026
 *
 */

package main

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"
)

// harvestDoneFolder is where harvested files go once done.
func harvestDoneFolder() string { return filepath.Join(harvestFolder(), "Done") }

// abstractBibFiles are the bib files named by args (files, or folders of them); no
// args: those in Harvest/Done.
func abstractBibFiles(args []string) []string {
	if len(args) == 0 {
		args = []string{harvestDoneFolder()}
	}
	var files []string
	for _, a := range args {
		if info, err := os.Stat(a); err == nil && info.IsDir() {
			found, _ := filepath.Glob(filepath.Join(a, "*.bib"))
			sort.Strings(found)
			files = append(files, found...)
		} else {
			files = append(files, a)
		}
	}
	return files
}

// titleLetters is a title as compared here: lower case, letters and digits only.
func titleLetters(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(texToText(s)) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// doHarvestAbstracts keeps the abstracts of the entries in the given bib files.
func doHarvestAbstracts(args []string) {
	if !openLibraryToUpdate() {
		return
	}
	defer func() { abstractSource = "import" }()
	var seen, kept, candidates, same, unknown, otherTitle int
	var kwKept, kwCandidates, kwSame int
	for _, path := range abstractBibFiles(args) {
		entries, ok := Library.parseHarvestBib(path)
		if !ok {
			messagef("harvest_abstracts: cannot read %s\n", path)
			continue
		}
		abstractSource = "harvest again: " + filepath.Base(path)
		for _, e := range entries {
			abs, keywords := e.Fields[AbstractField], normaliseKeywords(e.Fields[KeywordsField])
			if abs == "" && keywords == "" {
				continue
			}
			seen++
			key := Library.entryKeyOf(e.Key)
			if !Library.EntryExists(key) {
				unknown++
				messagef("  %s: %s is not in the library (not under this key)\n", filepath.Base(path), e.Key)
				continue
			}
			if t := Library.EntryFieldValueity(key, TitleField); titleLetters(t) != titleLetters(e.Fields[TitleField]) {
				otherTitle++
				messagef("  %s: %s is %s, with another title:\n    here:    %s\n    library: %s\n",
					filepath.Base(path), e.Key, key, e.Fields[TitleField], t)
				continue
			}
			if keywords != "" {
				current := Library.EntryFieldValueity(key, KeywordsField)
				switch after := resolveKeywords(key, abstractSource, keywords, current); {
				case after != normaliseKeywords(current):
					Library.SetEntryFieldValue(key, KeywordsField, after)
					kwKept++
				case keywordsWithin(keywords, current):
					kwSame++
				default:
					kwCandidates++
				}
			}
			if abs == "" {
				continue
			}
			before := entryAbstract(nil, key)
			had := before != ""
			setEntryAbstract(key, abs)
			switch after := entryAbstract(nil, key); {
			case !had && after != "":
				kept++
			case had && after == before && abstractMD5(abs) != abstractMD5(before):
				candidates++
			default:
				same++
			}
		}
	}
	messagef("Entries with an abstract or keywords: %d; abstracts kept: %d; candidates (another abstract was kept already): %d; the same as kept: %d; key not in the library: %d; another title: %d\n",
		seen, kept, candidates, same, unknown, otherTitle)
	messagef("Keywords kept: %d; candidates (other keywords were kept already): %d; the same as kept: %d\n", kwKept, kwCandidates, kwSame)
}

// doAddAbstract sets key's abstract from a file (-add_abstract <key> <file>): by hand,
// so it replaces the one stored, which is kept as a candidate.
func doAddAbstract(args []string) {
	data, err := os.ReadFile(args[1])
	if err != nil {
		messagef("add_abstract: cannot read %s: %s\n", args[1], err)
		return
	}
	text := normaliseAbstract(string(data))
	if text == "" {
		messagef("add_abstract: %s is empty\n", args[1])
		return
	}
	if !openLibraryToUpdate() {
		return
	}
	key := resolveUserKey(args[0])
	if !Library.EntryExists(key) {
		messagef("add_abstract: entry not found: %s\n", args[0])
		return
	}
	defer func() { abstractSource, abstractByPerson = "import", false }()
	abstractSource, abstractByPerson = "file: "+filepath.Base(args[1]), true
	before := entryAbstract(nil, key)
	setEntryAbstract(key, text)
	switch {
	case abstractMD5(before) == abstractMD5(text) && before != "":
		messagef("%s has this abstract already\n", key)
	case before != "":
		messagef("Abstract of %s replaced; the old one is kept as a candidate\n", key)
	default:
		messagef("Abstract of %s set\n", key)
	}
}

// doChooseAbstract makes a candidate key's abstract (-choose_abstract <key> <md5>): by
// hand, so the one stored becomes a candidate; it keeps the candidate's source.
func doChooseAbstract(args []string) {
	if !openLibraryToUpdate() {
		return
	}
	key := resolveUserKey(args[0])
	var text, source string
	if bibQueryRow(`SELECT abstract, source FROM entry_abstract_candidates WHERE entry_key = ? AND md5 = ?`, key, args[1]).Scan(&text, &source) != nil {
		messagef("choose_abstract: %s has no other abstract %s\n", args[0], args[1])
		endRun(1)
	}
	defer func() { abstractSource, abstractByPerson = "import", false }()
	abstractSource, abstractByPerson = source, true
	setEntryAbstract(key, text)
	messagef("Abstract of %s: the one from %s; the old one is kept as a candidate\n", key, source)
}

// doDismissAbstract drops a candidate of key's abstract, or all (-dismiss_abstract <key>
// <md5|all>).
func doDismissAbstract(args []string) {
	if !openLibraryToUpdate() {
		return
	}
	key := resolveUserKey(args[0])
	if args[1] == "all" {
		dbExecSave("dismissAbstract: all", `DELETE FROM entry_abstract_candidates WHERE entry_key = ?`, key)
		messagef("Other abstracts of %s dropped\n", key)
		return
	}
	dbExecSave("dismissAbstract", `DELETE FROM entry_abstract_candidates WHERE entry_key = ? AND md5 = ?`, key, args[1])
	messagef("Other abstract %s of %s dropped\n", args[1], key)
}
