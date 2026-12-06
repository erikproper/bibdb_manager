package main

import (
	"os"
	"strings"
	"testing"
)

func TestScriptWithoutGroup(t *testing.T) {
	data, err := os.ReadFile("testdata/entry_actions_sample")
	if err != nil {
		t.Skip("no sample rules")
	}
	for _, g := range []string{"repositum-add", "hu-done", "missing_abstract", "erik-ignore", "repositum-done", "researchgate-add", "erik-conference"} {
		out, changes, err := scriptWithoutGroup(string(data), g)
		if err != nil {
			t.Fatalf("%s: %v", g, err)
		}
		if len(changes) == 0 {
			t.Errorf("%s: nothing changed", g)
		}
		p := &scriptParser{lx: newScriptLexer(out)}
		if prog := p.parseProgram(); len(p.errors) > 0 || scriptMentionsGroup(prog, g) {
			t.Errorf("%s: does not parse, or still mentioned: %v", g, p.errors)
		}
		if os.Getenv("SHOW") == g {
			os.WriteFile(os.Getenv("SHOWTO"), []byte(out), 0o644) //nolint:errcheck
			t.Logf("changes: %v", changes)
		}
	}
	if out, changes, _ := scriptWithoutGroup(string(data), "no-such-group"); out != string(data) || len(changes) != 0 {
		t.Errorf("an unknown group changed the rules")
	}
}

func TestScriptWithoutGroupCases(t *testing.T) {
	for _, c := range [][3]string{
		{`if the entry is a member of the group "G" then add it to the group "H";`, "G", ``},
		{`if the entry is not a member of the group "G" then add it to the group "H";`, "G", `add it to the group "H";`},
		{`if the entry is not a member of the group "G" and the year field is empty then add it to the group "H";`, "G", `if the year field is empty then add it to the group "H";`},
		{`if the year field is empty and the entry is a member of the group "G" then add it to the group "H" else add it to the group "K";`, "G", `add it to the group "K";`},
		{`if the year field is empty then begin add it to the group "G"; add it to the group "H" end;`, "G", `if the year field is empty then begin add it to the group "H" end;`},
		{`if the year field is empty then add it to the group "G" else add it to the group "H";`, "G", `if the year field is empty then begin end else add it to the group "H";`},
		{`if the year field is empty then add it to the group "G";`, "G", ``},
		{`if the entry is of type book then add it to the group "A" elif the entry is a member of the group "G" then add it to the group "B" else add it to the group "C";`, "G", `if the entry is of type book then add it to the group "A" else add it to the group "C";`},
		{"define the group set \"S\" as: \"A\" \"G\" \"B\";\n", "G", "define the group set \"S\" as: \"A\" \"B\";\n"},
		{"define the group set \"S\" as:\n  \"G\" \"A\"\n  \"B\";\n", "G", "define the group set \"S\" as:\n  \"A\"\n  \"B\";\n"},
	} {
		out, _, err := scriptWithoutGroup(c[0], c[1])
		if err != nil {
			t.Errorf("%s: %v", c[0], err)
			continue
		}
		if strings.TrimSpace(out) != strings.TrimSpace(c[2]) {
			t.Errorf("%s\n got: %q\nwant: %q", c[0], out, c[2])
		}
	}
}
