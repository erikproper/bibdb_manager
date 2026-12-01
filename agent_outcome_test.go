package main

import "testing"

func TestAgentOutcomeSources(t *testing.T) {
	r := map[string]any{"doi": "x", "sources": []TAbstractSource{{Source: "Crossref"}, {Source: "OpenAlex", Abstract: "a"}, {Source: "DOI landing page", Abstract: "a"}}}
	if got := agentOutcome(r); got != "2 of 3 sources have an abstract (OpenAlex, DOI landing page)" {
		t.Errorf("%q", got)
	}
}
