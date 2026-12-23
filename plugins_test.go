package main

import (
	"strings"
	"testing"
	"time"
)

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
	if err := startPluginTask("Repo", "Nope", "", nil, "test"); err == nil {
		t.Errorf("an unknown task started")
	}
	if err := startPluginTask("Repo", "Run", "", nil, "test"); err != nil {
		t.Fatal(err)
	}
	if err := startPluginTask("Repo", "Run", "", nil, "test"); err == nil {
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
	if err := startPluginTask("Repo", "Run", "", nil, "test"); err != nil {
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
	if got := entryPluginTasks([]string{"other", "to-add"}); len(got) != 1 || got[0].Label != "Submit" {
		t.Errorf("on an entry in to-add: %v", got)
	}
	if got := entryPluginTasks([]string{"other"}); len(got) != 0 {
		t.Errorf("on an entry in none of its groups: %v", got)
	}
	if _, args := pluginCommand(plugins[0], plugins[0].Tasks[1], "k1"); args[1] != "echo key=k1" {
		t.Errorf("{key} not filled in: %q", args[1])
	}
	for _, c := range []struct {
		task, key string
		groups    []string
	}{{"Submit", "", nil}, {"Submit", "k1", []string{"other"}}, {"Run", "k1", []string{"to-add"}}} {
		if err := startPluginTask("Repo", c.task, c.key, c.groups, "test"); err == nil {
			t.Errorf("%s started on %q in %v", c.task, c.key, c.groups)
		}
	}
	if err := startPluginTask("Repo", "Submit", "k1", []string{"to-add"}, "test"); err != nil {
		t.Fatal(err)
	}
	if err := startPluginTask("Repo", "Submit", "k2", []string{"to-add"}, "test"); err != nil {
		t.Errorf("another entry's run refused: %v", err)
	}
	jobsMu.Lock()
	title := jobs[len(jobs)-1].title
	jobsMu.Unlock()
	if title != "Repo: Submit k2" {
		t.Errorf("title %q", title)
	}
}
