package main

import (
	"bytes"
	"html/template"
	"strings"
	"testing"
)

func TestEntryGroupsRender(t *testing.T) {
	p := template.Must(template.New("").Funcs(webTemplateFuncs()).Parse(webPages))
	var b bytes.Buffer
	err := p.ExecuteTemplate(&b, "entry", map[string]any{"Key": "K", "Type": "article", "Groups": []string{"G1"}, "AllGroups": []string{"G2"},
		"Relations": []TWebRelation{{Key: "J", Noun: "journal version", Title: "T", Venue: "V", Year: "2008"}}})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`data-groupout="G1" data-key="K"`, `data-groupin="K"`, `<option value="G2">`, `data-entry="J"`} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("missing %s", want)
		}
	}
}
