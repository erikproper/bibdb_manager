package main

import (
	"strings"
	"testing"
	"time"
)

// noFields gives an entry without fields.
func noFields(string) string { return "" }

// A plugin's task runs its program, with {base} filled in; its output is the record's,
// and a second start while it runs is refused.
func TestPluginTask(t *testing.T) {
	saved := plugins
	defer func() { plugins = saved }()
	plugins = []TPlugin{{Name: "Repo", Program: "/bin/sh", Tasks: []TPluginTask{
		{Label: "Run", Args: []string{"-c", "echo base={base}; sleep 0.3; echo done >&2"}},
	}}}

	if _, args := pluginCommand(plugins[0], plugins[0].Tasks[0], ""); !strings.Contains(args[1], "base="+libraryBase()) {
		t.Errorf("{base} not filled in: %q", args[1])
	}
	if err := startPluginTask("Repo", "Nope", "", nil, noFields, "test"); err == nil {
		t.Errorf("an unknown task started")
	}
	if err := startPluginTask("Repo", "Run", "", nil, noFields, "test"); err != nil {
		t.Fatal(err)
	}
	if err := startPluginTask("Repo", "Run", "", nil, noFields, "test"); err == nil {
		t.Errorf("a second run started while the first runs")
	}

	jobsMu.Lock()
	job := jobs[len(jobs)-1]
	jobsMu.Unlock()
	for i := 0; i < 50 && job.currentStatus().State == jobRunning; i++ {
		time.Sleep(100 * time.Millisecond)
	}
	if s := job.currentStatus().State; s != jobDone {
		t.Fatalf("state %q", s)
	}
	lines, _, _ := job.log.since(0)
	if got := strings.Join(lines, ""); !strings.Contains(got, "base=") || !strings.Contains(got, "done") {
		t.Errorf("output %q", got)
	}
	if job.title != "Repo: Run" {
		t.Errorf("title %q", job.title)
	}
	if err := startPluginTask("Repo", "Run", "", nil, noFields, "test"); err != nil {
		t.Errorf("not started again after the first ended: %v", err)
	}
}

// A task on entries is a button on the entries of its groups only, gets the entry's key,
// and is not in the Tasks tab.
func TestPluginTaskOnEntries(t *testing.T) {
	saved := plugins
	defer func() { plugins = saved }()
	plugins = []TPlugin{{Name: "Repo", Program: "/bin/sh", Tasks: []TPluginTask{
		{Label: "Run", Args: []string{"-c", "true"}},
		{Label: "Submit", Args: []string{"-c", "echo key={key}"}, Groups: []string{"to-add"}},
	}}}

	if tab := plugins[0].TabTasks(); len(tab) != 1 || tab[0].Label != "Run" {
		t.Errorf("Tasks tab: %v", tab)
	}
	if got := entryPluginTasks([]string{"other", "to-add"}, noFields); len(got) != 1 || got[0].Label != "Submit" {
		t.Errorf("on an entry in to-add: %v", got)
	}
	if got := entryPluginTasks([]string{"other"}, noFields); len(got) != 0 {
		t.Errorf("on an entry in none of its groups: %v", got)
	}
	if _, args := pluginCommand(plugins[0], plugins[0].Tasks[1], "k1"); args[1] != "echo key=k1" {
		t.Errorf("{key} not filled in: %q", args[1])
	}
	for _, c := range []struct {
		task, key string
		groups    []string
	}{{"Submit", "", nil}, {"Submit", "k1", []string{"other"}}, {"Run", "k1", []string{"to-add"}}} {
		if err := startPluginTask("Repo", c.task, c.key, c.groups, noFields, "test"); err == nil {
			t.Errorf("%s started on %q in %v", c.task, c.key, c.groups)
		}
	}
	if err := startPluginTask("Repo", "Submit", "k1", []string{"to-add"}, noFields, "test"); err != nil {
		t.Fatal(err)
	}
	if err := startPluginTask("Repo", "Submit", "k2", []string{"to-add"}, noFields, "test"); err != nil {
		t.Errorf("another entry's run refused: %v", err)
	}
	jobsMu.Lock()
	title := jobs[len(jobs)-1].title
	jobsMu.Unlock()
	if title != "Repo: Submit k2" {
		t.Errorf("title %q", title)
	}
}

// A task's needs: the button waits while an entry lacks them, and a run is refused.
func TestPluginTaskNeeds(t *testing.T) {
	saved := plugins
	defer func() { plugins = saved }()
	plugins = []TPlugin{{Name: "Repo", Program: "/bin/sh", Tasks: []TPluginTask{
		{Label: "Submit", Args: []string{"-c", "true"}, Groups: []string{"to-add"}, Needs: map[string]int{"keywords": 3, "doi": 1}},
	}}}
	fields := map[string]string{"keywords": "a, b"}
	value := func(field string) string { return fields[field] }
	if got := entryPluginTasks([]string{"to-add"}, value)[0].Missing; got != "needs doi, at least 3 keywords (has 2)" {
		t.Errorf("missing: %q", got)
	}
	if err := startPluginTask("Repo", "Submit", "k9", []string{"to-add"}, value, "test"); err == nil {
		t.Error("started while it lacks its needs")
	}
	fields["keywords"], fields["doi"] = "a, b; c", "10.1/x"
	if got := entryPluginTasks([]string{"to-add"}, value)[0].Missing; got != "" {
		t.Errorf("missing with all: %q", got)
	}
	if err := startPluginTask("Repo", "Submit", "k9", []string{"to-add"}, value, "test"); err != nil {
		t.Error(err)
	}
}

// A plugin's fields are allowed in every entry, never exported, and shown with the
// entry's values on the entries its tasks are for.
func TestPluginFields(t *testing.T) {
	saved := plugins
	defer func() { plugins = saved }()
	plugins = []TPlugin{{Name: "Repo", Program: "/bin/sh",
		Tasks:  []TPluginTask{{Label: "Submit", Groups: []string{"to-add"}, Needs: map[string]int{"repo_oa": 1}}},
		Fields: []TPluginField{{Name: "repo_oa", Label: "Open access", Values: []string{"yes", "no"}}, {Name: "repo_projects", Label: "Projects"}, {Name: "repo_talk", Label: "Talk", Types: []string{"inproceedings"}}}}}
	registerPluginFields()
	if !BibTeXAllowedEntryFields["article"].Set().Contains("repo_oa") || !bibGetNonExportFields.Contains("repo_projects") || !renderNonExportFields.Contains("repo_oa") {
		t.Error("not allowed, or exported")
	}
	if f, ok := pluginField("repo_oa"); !ok || f.Label != "Open access" {
		t.Errorf("pluginField: %v %v", f, ok)
	}
	fields := map[string]string{}
	value := func(field string) string { return fields[field] }
	if got := entryPlugins("article", []string{"other"}, value); len(got) != 0 {
		t.Errorf("on an entry its tasks are not for: %v", got)
	}
	got := entryPlugins("article", []string{"to-add"}, value)
	if len(got) != 1 || len(got[0].Fields) != 2 || got[0].Tasks[0].Missing != "needs Open access" {
		t.Fatalf("entryPlugins: %+v", got)
	}
	if got := entryPlugins("inproceedings", []string{"to-add"}, value); len(got[0].Fields) != 3 {
		t.Errorf("an inproceedings: %d fields, want 3", len(got[0].Fields))
	}
	fields["repo_oa"] = "yes"
	if got := entryPlugins("article", []string{"to-add"}, value); got[0].Fields[0].Value != "yes" || got[0].Tasks[0].Missing != "" {
		t.Errorf("with a value: %+v", got)
	}
}

// A task with a move is done by the manager: an edit that leaves one group and joins
// another, only for an entry in the group it leaves; never a run of the plugin's program.
func TestPluginTaskMove(t *testing.T) {
	saved := plugins
	defer func() { plugins = saved }()
	plugins = []TPlugin{{Name: "Repo", Program: "/bin/false", Tasks: []TPluginTask{
		{Label: "Submitted", Groups: []string{"to-add"}, Move: &TPluginMove{From: "to-add", To: "submitted"}},
	}}}
	value := func(string) string { return "" }
	v, err := pluginMove("Repo", "Submitted", "k1", []string{"to-add", "mine"}, value)
	if err != nil {
		t.Fatal(err)
	}
	if len(v.cmds) != 1 || v.cmds[0][0] != "-edit_entry" || v.cmds[0][1] != "k1" ||
		!strings.Contains(v.cmds[0][2], `"join":["submitted"]`) || !strings.Contains(v.cmds[0][2], `"leave":["to-add"]`) {
		t.Errorf("save: %q", v.cmds)
	}
	if _, err := pluginMove("Repo", "Submitted", "k1", []string{"mine"}, value); err == nil {
		t.Error("moved an entry not in the group")
	}
	if err := startPluginTask("Repo", "Submitted", "k1", []string{"to-add"}, value, "test"); err == nil {
		t.Error("ran the program for a move")
	}
}

// A task with types is for entries of those types only, as a field with types is.
func TestPluginTaskTypes(t *testing.T) {
	saved := plugins
	defer func() { plugins = saved }()
	plugins = []TPlugin{{Name: "Repo", Program: "/bin/sh", Tasks: []TPluginTask{
		{Label: "Event", Args: []string{"-c", "true"}, Groups: []string{"to-add"}, Types: []string{"inproceedings"}},
	}}}
	of := func(entryType string) func(string) string {
		return func(field string) string { return map[string]string{EntryTypeField: entryType}[field] }
	}
	if got := entryPlugins("article", []string{"to-add"}, of("article")); len(got) != 0 {
		t.Errorf("on an article: %+v", got)
	}
	if got := entryPlugins("inproceedings", []string{"to-add"}, of("inproceedings")); len(got) != 1 {
		t.Errorf("on a paper: %+v", got)
	}
	if err := startPluginTask("Repo", "Event", "k1", []string{"to-add"}, of("article"), "test"); err == nil {
		t.Error("ran on an article")
	}
}

// A task is for the entries with a value in a field ("when"), and one that sets fields is the
// manager's own.
func TestPluginTaskWhen(t *testing.T) {
	task := TPluginTask{Label: "Submitted", When: map[string][]string{"rp_status": {"add"}}, Set: map[string]string{"rp_status": "submitted"}}
	fields := map[string]string{"rp_status": "add"}
	value := func(f string) string { return fields[f] }
	if !task.OnEntries() || !task.ManagerDoes() || !task.appliesTo(nil, value) {
		t.Error("not a task on the entries with add, done by the manager")
	}
	fields["rp_status"] = "done"
	if task.appliesTo(nil, value) {
		t.Error("applies to a done entry")
	}
}

// A plugin field's links: per value, made from the patterns, also another scheme than http;
// javascript: never.
func TestPluginFieldParts(t *testing.T) {
	saved := plugins
	defer func() { plugins = saved }()
	plugins = []TPlugin{{Name: "Z", Fields: []TPluginField{{Name: "z_items", Multi: true, Links: []TPluginLink{
		{"app", "zotero://select/$"}, {"web", "https://www.zotero.org/$"}, {"bad", "javascript:alert('$')"}}}}}}
	registerPluginFields()
	defer delete(valueTableFields, "z_items")
	defer delete(multiValueFields, "z_items")
	parts := pluginFieldParts("z_items", "groups/1/items/A, groups/2/items/B")
	if len(parts) != 2 || len(parts[0].Links) != 2 || parts[0].Links[0].URL != "zotero://select/groups/1/items/A" || parts[1].Links[1].URL != "https://www.zotero.org/groups/2/items/B" {
		t.Errorf("%+v", parts)
	}
	if pluginFieldParts("title", "x") != nil {
		t.Error("parts of another field")
	}
}

// A plugin asks through its output (a frame line) and reads the answer on its stdin: the
// question is the job's open one, as bib.sync's are; Stop ends it, as the answer "q".
func TestPluginDialogue(t *testing.T) {
	saved := plugins
	defer func() { plugins = saved }()
	ask := `echo '@bibdb {"t":"question","q":{"kind":"choice","text":"Which?","options":[{"key":"1","label":"one"},{"key":"q","label":"stop"}]}}'; printf "got "; head -n 1; `
	plugins = []TPlugin{{Name: "Ask", Program: "/bin/sh", Tasks: []TPluginTask{{Label: "Run", Args: []string{"-c", ask + ask}}}}}
	if err := startPluginTask("Ask", "Run", "", nil, noFields, "test"); err != nil {
		t.Fatal(err)
	}
	jobsMu.Lock()
	job := jobs[len(jobs)-1]
	jobsMu.Unlock()
	open := func() *TQuestion {
		for i := 0; i < 50 && job.openQuestion() == nil; i++ {
			time.Sleep(50 * time.Millisecond)
		}
		return job.openQuestion()
	}
	q := open()
	if q == nil || q.Text != "Which?" {
		t.Fatalf("question %+v", q)
	}
	if _, _, err := job.takeAnswer(TAnswer{Question: q.ID, Choice: "2"}); err == nil {
		t.Errorf("an answer not offered was taken")
	}
	_, reply, err := job.takeAnswer(TAnswer{Question: q.ID, Choice: "1"})
	if err != nil {
		t.Fatal(err)
	}
	reply(TAnswer{Question: q.ID, Choice: "1"})
	if q = open(); q == nil {
		t.Fatal("no second question")
	}
	job.mu.Lock()
	halt := job.halt
	job.mu.Unlock()
	halt()
	for i := 0; i < 50 && job.currentStatus().State == jobRunning; i++ {
		time.Sleep(50 * time.Millisecond)
	}
	if s := job.currentStatus().State; s != jobStopped {
		t.Errorf("state %q after Stop", s)
	}
	lines, _, _ := job.log.since(0)
	got := strings.Join(lines, "")
	if !strings.Contains(got, `got {"question":"`+"q") || !strings.Contains(got, `"choice":"1"`) || !strings.Contains(got, `"choice":"q"`) || strings.Contains(got, "@bibdb") {
		t.Errorf("output %q", got)
	}
}
