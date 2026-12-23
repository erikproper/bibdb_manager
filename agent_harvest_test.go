package main

import (
	"strings"
	"testing"
)

func TestAgentHarvestBib(t *testing.T) {
	text, skipped, err := agentHarvestBib("EP-1", "article", map[string]string{
		"title": "On {D}omain Modelling", "year": "2010", "pages": "1--9", "note": "a } too many", "entrytype": "book", "volume": " ",
	})
	if err != nil {
		t.Fatal(err)
	}
	want := "@article{EP-1,\n  pages = {1--9},\n  title = {On {D}omain Modelling},\n  year = {2010},\n}\n"
	if text != want {
		t.Errorf("got\n%s\nwant\n%s", text, want)
	}
	if strings.Join(skipped, ",") != "note" {
		t.Errorf("skipped %v, want note", skipped)
	}
	if _, _, err := agentHarvestBib("EP-1", "", nil); err == nil {
		t.Error("no entry type: want an error")
	}
	for v, want := range map[string]bool{"a {b} c": true, `a \{ b`: true, "a {b": false, "}{": false} {
		if bracesBalanced(v) != want {
			t.Errorf("bracesBalanced(%q) != %v", v, want)
		}
	}
}
