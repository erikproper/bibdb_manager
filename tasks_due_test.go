package main

import (
	"strings"
	"testing"
)

// A task is due once entries changed after its last good run, whichever way it ran.
func TestTasksDue(t *testing.T) {
	savedFolder, savedBase := localDBFolder, bibTeXBaseName
	localDBFolder, bibTeXBaseName = t.TempDir()+"/", "Test"
	tasksStateLoaded = nil
	defer func() { localDBFolder, bibTeXBaseName, tasksStateLoaded = savedFolder, savedBase, nil }()

	if due := tasksDue(); len(due) != 0 {
		t.Errorf("no changes yet: %v", due)
	}
	noteEntryChanges(3)
	if due := tasksDue(); !strings.HasPrefix(due["check"], "3 entry changes") {
		t.Errorf("never ran: %v", due)
	}
	noteTaskRun([]string{"-base", "x"}) // a Check (no command), from the command line
	if _, due := tasksDue()["check"]; due {
		t.Error("due right after its run")
	}
	if _, due := tasksDue()["entry_actions"]; !due {
		t.Error("Entry actions did not run: still due")
	}
	noteEntryChanges(1)
	tasksStateLoaded = nil // read again from its file
	if due := tasksDue()["check"]; !strings.HasPrefix(due, "1 entry change since its last run") {
		t.Errorf("after one more change: %q", due)
	}
	noteTaskRun([]string{"-fix_entries", "K"}) // not one of the tasks
	if _, due := tasksDue()["check"]; !due {
		t.Error("another job counted as a Check")
	}
}
