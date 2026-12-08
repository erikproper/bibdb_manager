package main

import "testing"

// TestNamesLookLikeTwoPeople: different surnames ask again before "everywhere".
func TestNamesLookLikeTwoPeople(t *testing.T) {
	l := &TBibTeXLibrary{}
	l.NameToContributorID = map[string]string{}
	if l.namesLookLikeTwoPeople("Shapiro, Carl", "Shannon, Claude Elwood") == "" {
		t.Error("Shapiro / Shannon: no warning")
	}
	if why := l.namesLookLikeTwoPeople("Petrie, Charles", "Petrie, Charles J."); why != "" {
		t.Errorf("Petrie: %s", why)
	}
	if why := l.namesLookLikeTwoPeople("St. Amant, Rob", "Rob {St. Amant}"); why != "" {
		t.Errorf("St. Amant: %s", why)
	}
}
