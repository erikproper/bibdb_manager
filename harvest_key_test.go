package main

import "testing"

// A source key is not enough when the titles clearly differ (Erik, 2026-12-17).
func TestTitlesClearlyDiffer(t *testing.T) {
	for _, c := range []struct {
		a, b   string
		differ bool
	}{
		{"{MDA} in action: Establishing {IT} platform independence with {pimUML}", "An Agent-Based Architecture for Model-Driven Transformations from Heterogeneous Enterprise Models to Low-Code", true},
		{"{Lost in the Middle: How Language Models Use Long Contexts}", "On the Reliability and Explainability of Language Models for Program Generation", true},
		{"Mendix and SAP", "Mendix and {SAP}: {Do} You Choose or Combine?", false},
		{"Explicating dynamic capabilities: the nature and of (sustainable) enterprise performance", "Explicating Dynamic Capabilities: {The} Nature and Microfoundations of (Sustainable) Enterprise Performance", false},
		{"Data base systems", "Database Systems", false},
		{"", "Database Systems", false},
	} {
		if titlesClearlyDiffer(c.a, c.b) != c.differ || titlesClearlyDiffer(c.b, c.a) != c.differ {
			t.Errorf("%q and %q: want differ %v", c.a, c.b, c.differ)
		}
	}
}
