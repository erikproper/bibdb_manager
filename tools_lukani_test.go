package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/erikproper/lukani/go/lukani"
	"github.com/erikproper/lukani/go/lukani/tools"
)

// accessForTest gives the test switches of its own.
func accessForTest(t *testing.T) {
	savedBase, savedFolder, savedSet := bibTeXBaseName, localDBFolder, aiToolSetSetting
	bibTeXBaseName, localDBFolder, aiToolSetSetting = "AccessTest", t.TempDir()+"/", "bibliography"
	t.Cleanup(func() { bibTeXBaseName, localDBFolder, aiToolSetSetting = savedBase, savedFolder, savedSet })
}

// TestAgentAccess: both ways are on at first, and each switch holds for its way only.
func TestAgentAccess(t *testing.T) {
	accessForTest(t)
	allowed := func(via, call string) bool { return agentCallAllowed(via, call) == nil }
	if !allowed(viaDirect, "propose") || !allowed("", "entry") || !allowed(viaLukani, "entry") {
		t.Error("not all on at first")
	}
	for _, call := range []string{"field_overrides", "app_problem", "report_app_problem", "nonsense"} {
		if allowed(viaLukani, call) {
			t.Errorf("%s allowed through Lukani", call)
		}
	}
	if err := setAgentAccess(viaDirect, false); err != nil {
		t.Fatal(err)
	}
	if allowed(viaDirect, "entry") || allowed("", "entry") || !allowed(viaOrdered, "propose") || !allowed(viaTerminal, "propose") || !allowed(viaLukani, "entry") {
		t.Error("Direct off: wrong calls allowed")
	}
	if err := agentCallAllowed(viaDirect, "entry"); !strings.Contains(err.Error(), "its tool bib_entry") {
		t.Error(err)
	}
	if err := agentCallAllowed(viaDirect, "field_overrides"); !strings.Contains(err.Error(), "bib_field_overrides is not on Lukani yet") {
		t.Error(err)
	}
	if len(mcpToolList()) != 0 {
		t.Error("Direct off: a new session has tools")
	}
	cmdOrdered = true
	if len(mcpToolList()) != len(mcpTools) {
		t.Error("Direct off: ordered work has no tools")
	}
	cmdOrdered = false
	setAgentAccess(viaLukani, false) //nolint:errcheck
	if allowed(viaLukani, "entry") {
		t.Error("Through Lukani off: a call allowed")
	}
	var s *TService
	if answer := s.answerAgent(`{"call":"where","via":"direct"}`); !strings.Contains(answer, "closed to AI sessions") {
		t.Error(answer)
	}
}

// TestAgentSyncFile: only a file whose sync leaves the library alone may be synced.
func TestAgentSyncFile(t *testing.T) {
	folder := t.TempDir()
	write := func(name, text string) {
		if err := os.WriteFile(filepath.Join(folder, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	check := func(name, want, problem string) {
		t.Helper()
		got, err := agentSyncFile(folder, name)
		if problem == "" && (err != nil || got != want) {
			t.Errorf("%q: %q, %v; want %q", name, got, err, want)
		}
		if problem != "" && (err == nil || !strings.Contains(err.Error(), problem)) {
			t.Errorf("%q: %q, %v; want the problem %q", name, got, err, problem)
		}
	}
	check("", "", "no bib.config")
	write("bib.config", `{"file_names":"references","mode":"pull"}`)
	check("", "references", "")
	check("references.bib", "references", "")
	check("other", "", "not among")
	write("bib.config", `{"file_names":"references"}`)
	check("", "", "harvest mode")
	for _, mode := range []string{"full", "subset", "harvest"} {
		write("bib.config", `{"file_names":"references","mode":"`+mode+`"}`)
		check("", "", mode+" mode")
	}
	write("bib.config", `{"file_names":"a;b;c","mode":"follow"}`)
	write("b.config", `{"mode":"full"}`)
	write("c.config", `{"shorten":true}`)
	check("", "", "give name")
	check("a", "a", "")
	check("b", "", "full mode")
	check("c", "", "harvest mode")
	if _, err := agentSyncFile("paper", ""); err == nil || !strings.Contains(err.Error(), "full path") {
		t.Error(err)
	}
}

// TestLukaniTools: every tool offered exists, its calls keep their types, and what its
// description names and Lukani lacks is said.
func TestLukaniTools(t *testing.T) {
	offered := toolsForLukani()
	if len(offered) != len(lukaniTools) {
		t.Errorf("%d tools, want %d", len(offered), len(lukaniTools))
	}
	for _, tool := range offered {
		if tool.Looks == mcpWritingTools[tool.Name] {
			t.Errorf("%s: Looks is %v", tool.Name, tool.Looks)
		}
		for _, f := range tool.Fields {
			if f.Kind == "" || f.Description == "" {
				t.Errorf("%s: field %+v", tool.Name, f)
			}
		}
		switch tool.Name {
		case "bib_select_keys":
			got := string(lukaniArguments(tool, tools.TValues{"folder": {"/p"}, "keys": {"a", "b"}, "sync": {"true"}}))
			if got != `{"folder":"/p","keys":["a","b"],"sync":true}` {
				t.Error(got)
			}
			if strings.Contains(tool.Description, "(Not on Lukani") {
				t.Error(tool.Description)
			}
		case "bib_propose":
			got := string(lukaniArguments(tool, tools.TValues{"reason": {"r"}, "change_keys": {"a", "b"}, "change_fields": {"title", "doi"}, "change_values": {"T", ""}}))
			var args TAgentArgs
			if json.Unmarshal([]byte(got), &args) != nil || args.joinSideBySide() != nil || len(args.Changes) != 2 || args.Changes[1] != (TProposalChange{"b", "doi", ""}) {
				t.Errorf("%s: %+v", got, args.Changes)
			}
			args.ChangeValues = args.ChangeValues[:1]
			if args.joinSideBySide() == nil {
				t.Error("lists of other lengths")
			}
		case "bib_add_entry":
			got := string(lukaniArguments(tool, tools.TValues{"reason": {"r"}, "type": {"book"}, "field_names": {"title", "year"}, "field_values": {"T", "2003"}}))
			var args TAgentArgs
			if json.Unmarshal([]byte(got), &args) != nil || args.joinSideBySide() != nil || args.Fields["year"] != "2003" || args.Type != "book" {
				t.Errorf("%s: %+v", got, args.Fields)
			}
		case "bib_propose_pdf":
			i := slices.IndexFunc(tool.Fields, func(f tools.TField) bool { return f.Name == "file" })
			if i < 0 || tool.Fields[i].Kind != tools.File || !slices.Equal(tool.Fields[i].MediaTypes, []string{"application/pdf"}) || !tool.Fields[i].Needed {
				t.Errorf("%+v", tool.Fields)
			}
			got := string(lukaniArguments(tool, tools.TValues{"key": {"k"}, "file": {"/tmp/1"}, "file_name": {"a.pdf"}, "reason": {"r"}}))
			if got != `{"file":"/tmp/1","file_name":"a.pdf","key":"k","reason":"r"}` {
				t.Error(got)
			}
		case "bib_pdf_text":
			if got := string(lukaniArguments(tool, tools.TValues{"key": {"12"}, "from": {"3"}})); got != `{"from":3,"key":"12"}` {
				t.Error(got)
			}
		}
	}
}

// TestLibraryOnLukani offers the tools on the bus, and calls one as Lukani's MCP server
// does; skipped without a local broker. It happens in an environment of the test's own.
func TestLibraryOnLukani(t *testing.T) {
	accessForTest(t)
	environment := "test-" + lukani.NewID()[:8]
	agent := "test-bib-manager-" + environment
	bus, err := lukani.Connect("claude-code-"+environment, environment)
	if err != nil {
		t.Skip("no local broker:", err)
	}
	defer bus.Close()
	var s TService
	o := &TLibraryOnLukani{environment: environment, agent: agent, carryOut: s.answerLukani}
	follower, err := tools.Follow(bus, []string{agent}, func() {})
	if err != nil {
		t.Fatal(err)
	}
	offers := func(want bool) *tools.TOffering {
		t.Helper()
		for range 100 {
			if offering := follower.Offering(agent); (offering != nil) == want {
				return offering
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatalf("offered: %v, want %v", !want, want)
		return nil
	}
	o.keep()
	defer o.end()
	offering := offers(true)
	answers, err := bus.ListenForAnswers()
	if err != nil {
		t.Fatal(err)
	}
	caller, err := tools.NewCaller(bus, answers)
	if err != nil {
		t.Fatal(err)
	}
	call := func(name string, values tools.TValues) (string, error) {
		for _, tool := range offering.Tools {
			if tool.Name == name {
				answer, err := caller.Call(context.Background(), agent, tool, values, func() bool { return true })
				return answer.Text, err
			}
		}
		t.Fatal("no tool", name)
		return "", nil
	}
	text, err := call("bib_jobs", nil)
	if err != nil || !json.Valid([]byte(text)) {
		t.Errorf("bib_jobs: %q, %v", text, err)
	}
	if _, err := call("bib_select_keys", tools.TValues{"folder": {"paper"}, "keys": {"x"}}); err == nil || !strings.Contains(err.Error(), "full path") {
		t.Errorf("a folder without its path: %v", err)
	}
	for range 2 { // off and on again, over the same connection
		setAgentAccess(viaLukani, false) //nolint:errcheck
		o.keep()
		offers(false)
		setAgentAccess(viaLukani, true) //nolint:errcheck
		o.keep()
		offers(true)
	}
	if _, err := call("bib_jobs", nil); err != nil {
		t.Error("after off and on:", err)
	}
	o.end()
	offers(false)
}
