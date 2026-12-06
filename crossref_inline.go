/*
 *
 * Module:    bibdb_manager
 * Component:
 * - bibtex_get
 *   - crossref_inline
 *
 * Crossrefs taken into the entries of a paper's bib file (Erik, 2026-12-06: as
 * bibtex -min-crossrefs=<large> does, for Overleaf and co-authors). With inline_crossrefs on
 * (follow mode; bib.config or the file's own <name>.config), an entry with a crossref gets
 * the fields it lacks from its parent (and the parent's parent), as BibTeX would inherit
 * them, and is written without its crossref field. A proceedings' title becomes the
 * booktitle of an entry that has none (as biblatex maps it). Not inherited: what belongs to
 * the parent itself (doi, url, urldate, dblp, pages, …), and fields ignore_fields_file leaves
 * out of the parent's type (no editors of proceedings: proceedings;editor). Parents are no
 * longer added to the .keys file for their children; a parent there already is still
 * written (it is harmless: BibTeX lists only what is cited).
 *
 * Creator: Henderik A. Proper (e.proper@acm.org), Luxembourg, in collaboration with Claude.ai
 *
 * Version of: 06.12.2026
 *
 */

package main

// crossrefNotInherited are the fields of a parent an entry does not take over.
var crossrefNotInherited = map[string]bool{
	"crossref": true, "doi": true, "url": true, "urldate": true, DBLPField: true, "researchgate": true,
	"pages": true, PreferredAliasField: true, LocalURLField: true, JabrefFileField: true, ToAppearField: true,
	AbstractField: true, "note": true, "isbn": true,
}

// crossrefDepth is how far up a chain of crossrefs fields are taken from.
const crossrefDepth = 3

// crossrefInherited are the fields entry takes from its crossref parents: field → value.
func (l *TBibTeXLibrary) crossrefInherited(entry *TBibTeXEntry, cfg TBibGetConfig) map[string]string {
	out := map[string]string{}
	has := func(f string) bool { return entry.FieldValue(f) != "" || out[f] != "" }
	typ := entry.EntryType()
	allowed := BibTeXAllowedEntryFields[typ].Set()
	key := entry.FieldValue("crossref")
	for depth := 0; key != "" && depth < crossrefDepth; depth++ {
		pk := l.MapEntryKey(key)
		if pk == "" {
			pk = key
		}
		parent := loadEntryFromDb(pk)
		if !parent.Exists() {
			break
		}
		ptype := parent.EntryType()
		ignored := func(f string) bool { return cfg.ignoredFields[ptype][f] || cfg.ignoredFields["*"][f] }
		if allowed.Contains("booktitle") && !has("booktitle") && BibTeXBookish.Contains(ptype) {
			if v := parent.FieldValue("booktitle"); v != "" && !ignored("booktitle") {
				out["booktitle"] = v
			} else if v := parent.FieldValue("title"); v != "" {
				out["booktitle"] = v
			}
		}
		for _, f := range BibTeXAllowedEntryFields[ptype].Set().ElementsSorted() {
			if f == EntryTypeField || crossrefNotInherited[f] || !allowed.Contains(f) || has(f) || ignored(f) {
				continue
			}
			if v := parent.FieldValue(f); v != "" {
				out[f] = v
			}
		}
		key = parent.FieldValue("crossref")
	}
	return out
}
