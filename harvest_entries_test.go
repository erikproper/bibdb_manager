package main

import "testing"

// TestSourceEntriesAsHarvest: a plugin's entries as a harvest takes them (v30.472): type and
// ids as fields, a plain-text source's values escaped for LaTeX (not url, doi), the owned
// fields' values apart.
func TestSourceEntriesAsHarvest(t *testing.T) {
	in := TSourceEntries{Text: true, Owned: []string{"zotero_collections"}, Entries: []TSourceEntry{
		{Key: "zotero-1-A", IDs: []string{"smith2020", "smithX2020"}, Type: "Article", Fields: map[string]string{
			"journal": "Business & Information Systems Engineering", "title": "50% of R\\&D", "url": "https://x.org/a_b?c=1&d=2",
			"doi": "10.1/a_b", "zotero_collections": "RIDI/B, RIDI/A", "note": " "}},
		{Key: "", Type: "article"},
	}}
	entries, owned := sourceEntriesAsHarvest(in)
	if len(entries) != 1 {
		t.Fatalf("entries: %d, want 1", len(entries))
	}
	f := entries[0].Fields
	for field, want := range map[string]string{
		EntryTypeField: "article", IDsField: "smith2020, smithX2020",
		"journal": `Business \& Information Systems Engineering`, "title": `50\% of R\&D`,
		"url": "https://x.org/a_b?c=1&d=2", "doi": "10.1/a_b",
	} {
		if f[field] != want {
			t.Errorf("%s = %q, want %q", field, f[field], want)
		}
	}
	if _, has := f["zotero_collections"]; has {
		t.Errorf("an owned field is not harvested as a field")
	}
	if _, has := f["note"]; has {
		t.Errorf("an empty value is left out")
	}
	if got := owned["zotero-1-A"]["zotero_collections"]; len(got) != 2 || got[0] != "RIDI/B" || got[1] != "RIDI/A" {
		t.Errorf("owned: %v", got)
	}
	values := TStringSetNew()
	values.Add("RIDI/B", "RIDI/A", "RIDI/B")
	if got := joinOwned(values); got != "RIDI/A, RIDI/B" {
		t.Errorf("joinOwned: %q", got)
	}
}

// TestPagesUnicodeDashes: Unicode's dashes in pages are normalised as "-" is (v30.473).
func TestPagesUnicodeDashes(t *testing.T) {
	l := &TBibTeXLibrary{}
	for in, want := range map[string]string{"79–98": "79--98", "79—98": "79--98", "79−98": "79--98", "79-98": "79--98", "12": "12"} {
		if got := l.NormaliseFieldValue("pages", in); got != want {
			t.Errorf("pages %q -> %q, want %q", in, got, want)
		}
	}
}

func TestTextUnicodeDashes(t *testing.T) {
	l := &TBibTeXLibrary{}
	for _, c := range []struct{ field, in, want string }{
		{"number", "CS–94–02", "CS-94-02"},
		{"number", "3–4", "3--4"},
		{"note", "version 1–2 — draft", "version 1--2 --- draft"},
		{"url", "https://example.org/a–b", "https://example.org/a–b"},
	} {
		if got := l.NormaliseFieldValue(c.field, c.in); got != c.want {
			t.Errorf("%s %q: got %q, want %q", c.field, c.in, got, c.want)
		}
	}
}

// TestCoveredValue: a run replaces or removes only the values it covers (v30.476).
func TestCoveredValue(t *testing.T) {
	covers := map[string][]string{"zotero_collections": {"RIDI", "My Library/Lead"}, "zotero_items": {"groups/1/items"}}
	for _, c := range []struct {
		field, v string
		want     bool
	}{
		{"zotero_collections", "RIDI", true},
		{"zotero_collections", "RIDI/RIDI paper", true},
		{"zotero_collections", "RIDIX/A", false},
		{"zotero_collections", "My Library/Lead", true},
		{"zotero_collections", "My Library/Other", false},
		{"zotero_items", "groups/1/items/ABC", true},
		{"zotero_items", "library/items/ABC", false},
		{"other", "anything", true},
	} {
		if got := coveredValue(covers, c.field, c.v); got != c.want {
			t.Errorf("%s %q: got %v", c.field, c.v, got)
		}
	}
}
