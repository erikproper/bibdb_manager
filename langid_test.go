package main

import (
	"testing"
	"time"
)

func TestSyncLangID(t *testing.T) {
	saved := defaultLangID
	defer func() { defaultLangID = saved }()
	defaultLangID = "english"
	for _, c := range []struct {
		defaults []string
		value    string
		want     string
	}{
		{[]string{"english"}, "", ""},
		{[]string{"english"}, "en", ""},
		{[]string{"english"}, "English", ""},
		{[]string{"english"}, "dutch", "dutch"},
		{[]string{"english", "dutch"}, "nl", ""},
		{[]string{"dutch"}, "", "english"},
		{[]string{"dutch"}, "ger", "german"},
		{nil, "en", "en"}, // no defaults: as stored
	} {
		if got := syncLangID(c.defaults, c.value); got != c.want {
			t.Errorf("syncLangID(%v, %q) = %q, want %q", c.defaults, c.value, got, c.want)
		}
	}
	if got := NormaliseLanguageID(nil, "EN"); got != "" {
		t.Errorf("NormaliseLanguageID(EN) = %q, want \"\"", got)
	}
	if got := NormaliseLanguageID(nil, "Dut"); got != "dutch" {
		t.Errorf("NormaliseLanguageID(Dut) = %q, want dutch", got)
	}
}

func TestJoinNoteAndToAppear(t *testing.T) {
	if got := joinNote("", "To appear"); got != "To appear" {
		t.Errorf("joinNote empty = %q", got)
	}
	if got := joinNote("Extended abstract", "To appear"); got != "Extended abstract, to appear" {
		t.Errorf("joinNote = %q", got)
	}
	today := time.Now().Format(time.DateOnly)
	for in, want := range map[string]string{"yes": today, "True": today, "To appear.": today, "(Forthcoming)": today, "2026-05-01": "2026-05-01", "no": "", "": ""} {
		if got := NormaliseToAppear(nil, in); got != want {
			t.Errorf("NormaliseToAppear(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestAIToolsHaveAllLibraryTools(t *testing.T) {
	for _, want := range []string{"mcp__bibdb__bib_propose_merge", "mcp__bibdb__bib_dblp", "WebSearch"} {
		if !containsString(aiTools, want) {
			t.Errorf("aiTools lacks %s", want)
		}
	}
}
