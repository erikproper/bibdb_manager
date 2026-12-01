package main

import (
	"strings"
	"testing"
)

// TestAgentPaperAcross: a preprint, mixed forms of one organisation, one title twice.
func TestAgentPaperAcross(t *testing.T) {
	suspectsLoaded = true // no suspects file in a test
	mk := func(key, typ string, f map[string]string) *TAgentEntry {
		return &TAgentEntry{Key: key, Type: typ, Fields: f}
	}
	entries := []*TAgentEntry{
		mk("EP-1", "article", map[string]string{"title": "A Paper", "journal": "CoRR"}),
		mk("EP-2", "misc", map[string]string{"title": "SysML", "organization": "OMG"}),
		mk("EP-3", "techreport", map[string]string{"title": "UML", "institution": "OMG"}),
		mk("EP-4", "inproceedings", map[string]string{"title": "A {P}aper"}),
	}
	cites := []TAgentCitation{{Local: "a", Key: "EP-1"}, {Local: "b", Key: "EP-2"}, {Local: "c", Key: "EP-3"}, {Local: "d", Key: "EP-4"}}
	agentPaperAcross(cites, entries)
	has := func(i int, s string) bool { return strings.Contains(strings.Join(cites[i].Problems, "|"), s) }
	if !has(0, "preprint") || !has(1, "mixed forms") || !has(2, "mixed forms") || !has(3, "same title as a") {
		for _, c := range cites {
			t.Logf("%s: %v", c.Local, c.Problems)
		}
		t.Fatal("problems across citations not found")
	}
}
