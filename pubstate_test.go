package main

import "testing"

// What a person types is kept as biblatex's pubstate; a date alone is an old toappear.
func TestNormalisePubState(t *testing.T) {
	for in, want := range map[string]string{
		"Under Review": "submitted", "submitted": "submitted", " {In  review} ": "submitted",
		"to appear": "forthcoming", "Accepted.": "forthcoming", "yes": "forthcoming", "2026-12-01": "forthcoming",
		"In press": "inpress", "draft": "inpreparation",
		"": "", "published": "", "no": "",
	} {
		if got := NormalisePubState(nil, in); got != want {
			t.Errorf("NormalisePubState(%q) = %q, want %q", in, got, want)
		}
	}
	if !pubStateToAppear("inpress") || pubStateToAppear("submitted") {
		t.Error("to appear: inpress yes, submitted no")
	}
}
