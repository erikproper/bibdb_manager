package main

// Crossref typing conflicts (Erik, 2026-12-10): a paper whose crossref parent has the
// wrong type, e.g. two BIR 2026 inproceedings in a volume typed book, not proceedings.
// The per-entry check (CheckCrossref) only warned, and only when it ran on the paper.
// countCrossrefTypeConflicts gives the Tasks tab its count; -fix_crossref_types offers,
// per parent, the type every child needs. A parent whose children need different types
// (an inproceedings and an incollection) is reported, not changed.

import (
	"database/sql"
	"sort"
)

// tCrossrefConflict is a parent whose type is not the one its children need.
type tCrossrefConflict struct {
	parent, have string
	need         map[string]int // the type each child needs → the number of such children
}

// crossrefTypeConflicts reads the parents whose type differs from what their children
// (inproceedings, incollection, inbook) need, by parent key.
func crossrefTypeConflicts(q *sql.DB) []tCrossrefConflict {
	rows, err := q.Query(`
		SELECT ct.value, c.value, pt.value
		FROM bib_entries c
		JOIN bib_entries ct ON ct.entry_key = c.entry_key AND ct.field = 'entrytype'
		JOIN bib_entries pt ON pt.entry_key = c.value AND pt.field = 'entrytype'
		WHERE c.field = 'crossref' AND ct.value IN ('inproceedings', 'incollection', 'inbook')`)
	if err != nil {
		return nil
	}
	defer rows.Close()
	byParent := map[string]*tCrossrefConflict{}
	for rows.Next() {
		var childType, parent, parentType string
		if rows.Scan(&childType, &parent, &parentType) != nil {
			continue
		}
		need := BibTeXCrossrefType[childType]
		c := byParent[parent]
		if c == nil {
			c = &tCrossrefConflict{parent: parent, have: parentType, need: map[string]int{}}
			byParent[parent] = c
		}
		c.need[need]++
	}
	var out []tCrossrefConflict
	for _, c := range byParent {
		if len(c.need) > 1 || c.need[c.have] == 0 {
			out = append(out, *c)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].parent < out[j].parent })
	return out
}

// countCrossrefTypeConflicts is the number of parents with a typing conflict.
func countCrossrefTypeConflicts(q *sql.DB) int {
	return len(crossrefTypeConflicts(q))
}

// doFixCrossrefTypes is -fix_crossref_types: per parent with a conflict, asks to give it
// the type all its children need.
func doFixCrossrefTypes() {
	if !openLibraryToUpdate() {
		return
	}
	conflicts := crossrefTypeConflicts(db)
	changed := 0
	for _, c := range conflicts {
		if Library.QuitWasRequested() {
			break
		}
		title := Library.EntryFieldValueity(c.parent, TitleField)
		if len(c.need) > 1 {
			Library.ReportEntryWarning(c.parent, "Its children need different types (%v): split them, or retype a child.", c.need)
			continue
		}
		var need string
		var n int
		for t, k := range c.need {
			need, n = t, k
		}
		if Library.WarningYesNoQuestion("Change it to "+need,
			"Crossref parent %s (%s) is a %s, but its %d child(ren) need a %s: %s", c.parent, Library.EntryFieldValueity(c.parent, PreferredAliasField), c.have, n, need, title) {
			beginBibTransaction()
			Library.SetEntryType(c.parent, need)
			commitBibTransaction()
			changed++
		}
	}
	Library.Progress("Crossref typing conflicts: %d, of which %d fixed", len(conflicts), changed)
}
