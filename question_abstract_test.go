package main

import "testing"

// TestQuestionEntryHasNoAbstract: a question never shows an abstract (Erik, 2026-11-30).
func TestQuestionEntryHasNoAbstract(t *testing.T) {
	q := questionEntryOfFields("Source entry", "k", map[string]string{
		EntryTypeField: "article", TitleField: "T", AbstractField: "A long abstract.",
	})
	for _, p := range q.Fields {
		if p.Name == AbstractField {
			t.Fatalf("abstract shown in a question: %+v", q.Fields)
		}
	}
	if len(q.Fields) != 1 {
		t.Fatalf("fields: %+v", q.Fields)
	}
}
