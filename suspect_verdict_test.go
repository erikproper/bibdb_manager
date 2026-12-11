package main

import "testing"

func TestAIVerdict(t *testing.T) {
	cases := map[string]string{
		"I checked.\n\nNothing found.\nVerdict: already fixed (no U+0308 left)": "already fixed (no U+0308 left)",
		"**Verdict: not an error**":                     "not an error",
		"Proposed p12.\nVerdict: error, proposed p12\n": "error, proposed p12",
		"No verdict here":                               "",
	}
	for in, want := range cases {
		if got := aiVerdict(in); got != want {
			t.Errorf("aiVerdict(%q) = %q, want %q", in, got, want)
		}
	}
}
