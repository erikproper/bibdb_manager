package main

import "testing"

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
