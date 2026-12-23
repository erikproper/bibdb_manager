package main

import (
	"os"
	"testing"
)

// biblatex_entrytype is kept, never exported, not inherited, and normalised to a bare type name.
func TestBibLaTeXTypeField(t *testing.T) {
	if !bibGetNonExportFields.Contains(BibLaTeXTypeField) || !renderNonExportFields.Contains(BibLaTeXTypeField) {
		t.Errorf("%s is exported", BibLaTeXTypeField)
	}
	if !crossrefNotInherited[BibLaTeXTypeField] {
		t.Errorf("%s is inherited", BibLaTeXTypeField)
	}
	if got := fieldNormalisers[BibLaTeXTypeField](nil, " @Legislation "); got != "legislation" {
		t.Errorf("normalised: %q", got)
	}
}

// A harvested bib file's biblatex types: mapped to BibTeX ones, kept in biblatex_entrytype
// where those say less; an entry's own biblatex_entrytype wins; report says no more.
func TestHarvestKeepsBibLaTeXType(t *testing.T) {
	path := t.TempDir() + "/h.bib"
	bib := `@online{a, title = {A site}, url = {https://x.org}}
@legislation{b, title = {Data Act}, year = {2023}}
@webpage{c, title = {C}, biblatex_entrytype = {dataset}}
@report{d, title = {D}, institution = {U}, year = {2020}}
`
	if err := os.WriteFile(path, []byte(bib), 0o644); err != nil {
		t.Fatal(err)
	}
	var lib TBibTeXLibrary
	lib.Initialise(TInteraction{}, t.TempDir()+"/", "t")
	entries, ok := lib.parseHarvestBib(path)
	if !ok || len(entries) != 4 {
		t.Fatalf("parsed %d entries (%v)", len(entries), ok)
	}
	want := map[string][2]string{"a": {"misc", "online"}, "b": {"misc", "legislation"}, "c": {"misc", "dataset"}, "d": {"techreport", ""}}
	for _, e := range entries {
		w := want[e.Key]
		if e.Fields[EntryTypeField] != w[0] || e.Fields[BibLaTeXTypeField] != w[1] {
			t.Errorf("%s: %s, %q; want %s, %q", e.Key, e.Fields[EntryTypeField], e.Fields[BibLaTeXTypeField], w[0], w[1])
		}
	}
}
