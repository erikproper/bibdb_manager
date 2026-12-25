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
