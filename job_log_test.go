package main

import (
	"reflect"
	"testing"
)

// TestJobLog: the latest job gets its own part of the service log, which a task's report
// shows without the service's bookkeeping and the blocks the Statistics tab shows.
func TestJobLog(t *testing.T) {
	webLog.write("before any job\n")
	j := newJob("test", "Tasks tab")
	webLog.write("2026-11-28 23:08:21  job (web UI): Check: -check\n")
	webLog.write("Opening the library:\n  Initialising library\n\n\n")
	webLog.write("Library statistics:\n  Entries:   256220\n  Groups:  25\n\n")
	webLog.write("WARNING:  something\n  library kept loaded\n")
	webLog.write("Homework:\n  Superseded values awaiting triage:  0\n\n")
	webLog.write("Fixing: 10%\rFixing: 20%\n[ended with code 0]\n")
	lines, _, _ := j.log.since(0)
	got := jobLogLines(lines)
	want := []string{"Opening the library:", "  Initialising library", "", "WARNING:  something", "Fixing: 20%"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("jobLogLines = %q, want %q", got, want)
	}
	k := newJob("next", "command line in ~/x")
	webLog.write("for the next one\n")
	if lines, _, _ := k.log.since(0); !reflect.DeepEqual(lines, []string{"for the next one"}) {
		t.Errorf("the next job's log = %q", lines)
	}
	if lines, _, _ := j.log.since(0); len(lines) == 0 || lines[len(lines)-1] == "for the next one" {
		t.Errorf("the first job's log got the next one's line: %q", lines)
	}
}
