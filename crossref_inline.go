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
	"pages": true, PreferredAliasField: true, LocalURLField: true, JabrefFileField: true, ToAppearField: true, PubStateField: true, BibLaTeXTypeField: true,
	AbstractField: true, "note": true, "isbn": true,
}

// crossrefDepth is how far up a chain of crossrefs fields are taken from.
const crossrefDepth = 3

// crossrefInherited are the fields entry takes from its crossref parents: field → value,
// and (final) those a parent has an override for in field_overrides (Erik, 2026-12-06: the
// paper's erik.fields shortens the proceedings, "maass2025conceptual;booktitle;{ER} 2024";
// taken over as they are, since they are what the paper wants written). An override with
// an empty value: not taken over.
func (l *TBibTeXLibrary) crossrefInherited(entry *TBibTeXEntry, cfg TBibGetConfig) (out, final map[string]string) {
	out, final = map[string]string{}, map[string]string{}
	taken := map[string]bool{}
	has := func(f string) bool { return entry.FieldValue(f) != "" || taken[f] }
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
		cfg.fieldOverrides.coverKey(pk) // its overrides serve the inlining: not "matched nothing"
		ptype := parent.EntryType()
		ignored := func(f string) bool { return cfg.ignoredFields[ptype][f] || cfg.ignoredFields["*"][f] }
		// take sets field f of entry from the parent's field pf: its override when it has one.
		take := func(f, pf string) bool {
			if ov, has := cfg.fieldOverrides.get(pk, pk, pf); has {
				taken[f] = true
				if ov != "" {
					final[f] = ov
				}
				return true
			}
			if v := parent.FieldValue(pf); v != "" && !ignored(pf) {
				out[f], taken[f] = v, true
				return true
			}
			return false
		}
		if allowed.Contains("booktitle") && !has("booktitle") && BibTeXBookish.Contains(ptype) {
			if !take("booktitle", "booktitle") {
				take("booktitle", "title")
			}
		}
		for _, f := range BibTeXAllowedEntryFields[ptype].Set().ElementsSorted() {
			if f == EntryTypeField || crossrefNotInherited[f] || !allowed.Contains(f) || has(f) {
				continue
			}
			take(f, f)
		}
		key = parent.FieldValue("crossref")
	}
	return out, final
}
