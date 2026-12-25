package main

import "testing"

// TestChallengeKeySource: a harvest's temporary entry challenges with its source, which is
// named for lineage only; DBLP alone decides on its own (v30.470).
func TestChallengeKeySource(t *testing.T) {
	challengeKeySources["EP-test-harvest"] = "harvest Foo.bib"
	defer delete(challengeKeySources, "EP-test-harvest")
	for _, c := range []struct {
		key, source   string
		authoritative bool
	}{
		{"DBLP:conf/er/Proper21", "dblp", true},
		{"EP-test-harvest", "harvest Foo.bib", false},
		{"EP-test-other", "", false},
	} {
		if got := sourceFromChallengeKey(c.key); got != c.source {
			t.Errorf("sourceFromChallengeKey(%s) = %q, want %q", c.key, got, c.source)
		}
		if got := authoritativeSource(sourceFromChallengeKey(c.key)); got != c.authoritative {
			t.Errorf("authoritativeSource(%s) = %v, want %v", c.key, got, c.authoritative)
		}
	}
	if got := lineageSourceDisplay(sourceFromChallengeKey("EP-test-harvest")); got != "harvest Foo.bib, priority 0" {
		t.Errorf("display: %q", got)
	}
}

// TestLineageFromSignatures: a value without a lineage record of its own has the source
// that last delivered it, the one of highest priority (v30.477).
func TestLineageFromSignatures(t *testing.T) {
	l := &TBibTeXLibrary{SourceSignatures: map[string]map[string]map[string]string{
		"K": {"booktitle": {"dblp": "Foo {EDOC} 2025", "plugin Zotero": "Foo {EDOC} 2025", "orcid": "Other"}},
	}}
	if got := l.lineageFromSignatures("K", "booktitle", "Foo {EDOC} 2025").Source; got != "dblp" {
		t.Errorf("got %q, want dblp", got)
	}
	if got := l.lineageFromSignatures("K", "booktitle", "Something else").Source; got != "" {
		t.Errorf("no source delivered it: got %q", got)
	}
}

// TestLineageSourcelessRecord: a record without a source, of a value a source delivered
// otherwise, is that source's, edited (v30.478: DBLP's "Gemany" kept as "Germany").
func TestLineageSourcelessRecord(t *testing.T) {
	l := &TBibTeXLibrary{SourceSignatures: map[string]map[string]map[string]string{
		"K": {"booktitle": {"dblp": "In Gemany"}},
	}}
	if got := l.deliveringSource("K", "booktitle"); got != "dblp" {
		t.Errorf("got %q, want dblp", got)
	}
	if got := l.deliveringSource("K", "title"); got != "" {
		t.Errorf("none delivered a title: got %q", got)
	}
}
