package main

import (
	"strings"
	"testing"
)

// TestTexAngleBrackets: a literal < or > in a title is text (Erik, 2026-12-01).
func TestTexAngleBrackets(t *testing.T) {
	in := "<x: act> -- a web service for the conversion of {XML} standards"
	if got := texToText(in); got != "<x: act> – a web service for the conversion of XML standards" {
		t.Errorf("texToText: %q", got)
	}
	if got := texToHTML(in); !strings.HasPrefix(got, "&lt;x: act&gt;") {
		t.Errorf("texToHTML: %q", got)
	}
	if got := texToHTML(`\emph{a} < b`); got != "<em>a</em> &lt; b" {
		t.Errorf("texToHTML with markup: %q", got)
	}
}
