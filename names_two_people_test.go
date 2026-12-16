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

// TestKnownPersonByName: the name of a person with an ORCID or a DBLP key is not taken
// as a form of another's without a question (Lin Liu / Ling Liu, 2026-12-16).
func TestKnownPersonByName(t *testing.T) {
	identityFixture(t)
	l := &Library
	l.ContributorByID["ling"] = &TContributor{Name: "Liu, Ling"}
	l.ContributorByID["lin1"] = &TContributor{Name: "Liu, Lin", ORCID: "0000-0002-3704-2322", DblpKey: "homepages/61/2115-1"}
	l.ContributorByID["lin3"] = &TContributor{Name: "Liu, Lin", DblpKey: "homepages/61/2115-3"}
	l.NameToContributorID["Liu, Ling"] = "ling"
	l.NameToContributorID["Liu, Lin"] = "lin3"
	l.AmbiguousNameToContributorIDs["Liu, Lin"] = []string{"lin1", "lin3"}
	for _, c := range []struct {
		kept, other string
		asks        bool
	}{
		{"Liu, Ling", "Liu, Lin", true},
		{"Liu, Lin", "Liu, Ling", false}, // Ling Liu has neither
		{"Wahab, Abdul", "Abdul Wahab", false},
		{"Proper, Erik", "Proper, Henderik A.", true},
		{"Proper, Henderik A.", "Proper, Erik", false}, // nobody's name yet
	} {
		if why := l.knownPersonByName(c.kept, c.other); (why != "") != c.asks {
			t.Errorf("%s as a form of %s: %q", c.other, c.kept, why)
		}
	}
	// The ORCID does not answer by itself for a shared name.
	if got, ok := l.autoResolveByORCIDSide("k", "editor", "Liu, Ling", "Liu, Lin"); ok {
		t.Errorf("answered by the ORCID: %q", got)
	}
}
