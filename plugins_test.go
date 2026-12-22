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

	if _, args := pluginCommand(plugins[0], plugins[0].Tasks[0]); !strings.Contains(args[1], "base="+libraryBase()) {
		t.Errorf("{base} not filled in: %q", args[1])
	}
	if err := startPluginTask("Repo", "Nope", "test"); err == nil {
		t.Errorf("an unknown task started")
	}
	if err := startPluginTask("Repo", "Run", "test"); err != nil {
		t.Fatal(err)
	}
	if err := startPluginTask("Repo", "Run", "test"); err == nil {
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
	if err := startPluginTask("Repo", "Run", "test"); err != nil {
		t.Errorf("not started again after the first ended: %v", err)
	}
}
