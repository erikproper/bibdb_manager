// Tests of the search index's columns (web_index.go).

package main

import "testing"

// TestVenueColumn: the booktitle or the journal, an entry's own before its parent's.
func TestVenueColumn(t *testing.T) {
	x := &TWebIndex{keys: []string{"paper", "book", "article", "own", "none"}, parent: []int32{1, -1, -1, 1, -1},
		cols: map[string][]string{
			"booktitle": {"", "The Book", "", "", ""},
			"journal":   {"", "", "The Journal", "Its Own", ""},
		}}
	if err := x.loadColumn(nil, webVenueColumn); err != nil {
		t.Fatal(err)
	}
	for i, want := range []struct {
		value     string
		inherited bool
	}{{"The Book", true}, {"The Book", false}, {"The Journal", false}, {"Its Own", false}, {"", false}} {
		if v, inherited := x.valueInherited(webVenueColumn, int32(i)); v != want.value || inherited != want.inherited {
			t.Errorf("%s: %q %v", x.keys[i], v, inherited)
		}
	}
}
