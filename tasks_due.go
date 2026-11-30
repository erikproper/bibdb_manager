/*
 *
 * Module:    bibdb_manager
 * Component:
 * - web_ui
 *   - tasks_due
 *
 * When running a task makes sense again (PROJECT.md 22.3, Erik 2026-11-23): Check and
 * Entry actions once entries changed since their last run (an entry added by a harvest
 * or a watch, a field set by hand). The service counts the entry changes of each job
 * (the write hook's record), and notes, per task, the count at its last good run; a
 * task whose count is behind is due, and its button in the Tasks tab lights up. A
 * change made outside the service (the database changed between jobs) counts too.
 * Kept in <base>.tasks.json in the local DB folder.
 *
 * Creator: Henderik A. Proper (e.proper@acm.org), Luxembourg, in collaboration with Claude.ai
 *
 * Version of: 29.11.2026
 *
 */

package main

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"sync"
	"time"
)

// tasksDueOnEntryChanges are the tasks (webActions) that are due when entries changed
// since their last run.
var tasksDueOnEntryChanges = []string{"check", "entry_actions"}

// TTaskRun is a task's last good run: when, and the entry changes counted by then.
type TTaskRun struct {
	At      time.Time `json:"at"`
	Changes int64     `json:"changes"`
}

// TTasksState is what tasks_due keeps.
type TTasksState struct {
	Changes int64               `json:"changes"` // entry changes counted so far
	Changed time.Time           `json:"changed"` // the last one
	Runs    map[string]TTaskRun `json:"runs"`
}

var (
	tasksStateMu     sync.Mutex
	tasksStateLoaded *TTasksState
)

func tasksStatePath() string { return localDBFolder + bibTeXBaseName + ".tasks.json" }

// tasksState is the state, read from its file the first time. The caller holds
// tasksStateMu.
func tasksState() *TTasksState {
	if tasksStateLoaded == nil {
		st := &TTasksState{}
		if data, err := os.ReadFile(tasksStatePath()); err == nil {
			json.Unmarshal(data, st) //nolint:errcheck // a damaged file: start afresh
		}
		if st.Runs == nil {
			st.Runs = map[string]TTaskRun{}
		}
		tasksStateLoaded = st
	}
	return tasksStateLoaded
}

// saveTasksState writes the state. The caller holds tasksStateMu.
func saveTasksState() {
	if data, err := json.MarshalIndent(tasksStateLoaded, "", "  "); err == nil {
		tmp := tasksStatePath() + ".tmp"
		if os.WriteFile(tmp, append(data, '\n'), 0o644) == nil {
			os.Rename(tmp, tasksStatePath()) //nolint:errcheck
		}
	}
}

// noteEntryChanges counts n entry changes (a job's, or 1 for a change made outside
// the service).
func noteEntryChanges(n int) {
	if n <= 0 {
		return
	}
	tasksStateMu.Lock()
	defer tasksStateMu.Unlock()
	st := tasksState()
	st.Changes += int64(n)
	st.Changed = time.Now()
	saveTasksState()
}

// noteTaskRun notes a job that ended well: when it is one of the due-able tasks (its
// arguments are the task's command, from any trigger), its run mark moves up to now.
func noteTaskRun(args []string) {
	if len(args) >= 2 && args[0] == "-base" {
		args = args[2:]
	}
	for _, name := range tasksDueOnEntryChanges {
		if a, ok := webActions[name]; ok && slices.Equal(a.Args, args) {
			tasksStateMu.Lock()
			st := tasksState()
			st.Runs[name] = TTaskRun{At: time.Now(), Changes: st.Changes}
			saveTasksState()
			tasksStateMu.Unlock()
		}
	}
}

// tasksDue are the tasks that are due, each with why ("12 entry changes since its last
// run, 29 Nov 14:02"), for the Tasks tab.
func tasksDue() map[string]string {
	tasksStateMu.Lock()
	defer tasksStateMu.Unlock()
	st := tasksState()
	out := map[string]string{}
	for _, name := range tasksDueOnEntryChanges {
		run, ran := st.Runs[name]
		switch {
		case !ran && st.Changes > 0:
			out[name] = fmt.Sprintf("%d entry change%s since the service began to count them; no run noted yet",
				st.Changes, plural(st.Changes))
		case ran && st.Changes > run.Changes:
			n := st.Changes - run.Changes
			out[name] = fmt.Sprintf("%d entry change%s since its last run (%s)", n, plural(n), run.At.Format("2 Jan 15:04"))
		}
	}
	return out
}

func plural(n int64) string {
	if n == 1 {
		return ""
	}
	return "s"
}
