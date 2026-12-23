/*
 *
 * Module:    bibdb_manager
 * Component:
 * - plugins
 *
 * Plugins (Erik, 2026-12-18 and 2026-12-22): integrations of one institution or person, such
 * as reposiTUm (TU Wien), are programs of their own, not code of the manager. The settings
 * declare them ("plugins"), each with its tasks: a button in the Tasks tab per task. A
 * plugin reaches the library only through -agent calls, so its changes come as proposals
 * in the Dialogue tab. Its run is a record in the Activity tab, with its output; the
 * service is not held meanwhile (the plugin's own -agent calls are jobs of their own).
 * A task can be one on an entry instead (Erik, 2026-12-23): a button in the pop-up of each
 * entry in one of its groups, such as "Prepare submission" on those in repositum-add.
 *
 * Creator: Henderik A. Proper (e.proper@acm.org), Luxembourg, in collaboration with Claude.ai
 *
 */

package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"time"
)

// TPlugin is a plugin as the settings declare it.
type TPlugin struct {
	// Name is shown as the heading of its card in the Tasks tab.
	Name string `json:"name"`
	// Program is the plugin's program; ~ and $VARIABLES are expanded.
	Program string `json:"program"`
	// Tasks are its buttons.
	Tasks []TPluginTask `json:"tasks"`
}

// TPluginTask is a button of a plugin: a run of its program with these arguments.
// In the arguments, {base} is the library (as -base gives it), {manager} this program,
// and {key} the entry of a task on entries; ~ and $VARIABLES are expanded.
type TPluginTask struct {
	Label string   `json:"label"`
	Title string   `json:"title,omitempty"` // the button's tooltip
	Args  []string `json:"args,omitempty"`
	// Groups make it a task on an entry: a button on each entry in one of them, not in
	// the Tasks tab.
	Groups []string `json:"groups,omitempty"`
	// Needs are what an entry must have for it: per field, how many values (keywords:
	// how many keywords; another field: 1 when it is filled in).
	Needs map[string]int `json:"needs,omitempty"`
}

// missing says what an entry lacks of the task's needs ("" when nothing); value gives the
// entry's fields.
func (t TPluginTask) missing(value func(field string) string) string {
	var lacks []string
	fields := make([]string, 0, len(t.Needs))
	for field := range t.Needs {
		fields = append(fields, field)
	}
	slices.Sort(fields)
	for _, field := range fields {
		need, has := t.Needs[field], 0
		switch v := value(field); {
		case field == KeywordsField:
			has = len(splitKeywords(v))
		case strings.TrimSpace(v) != "":
			has = 1
		}
		if has < need {
			if need == 1 {
				lacks = append(lacks, field)
			} else {
				lacks = append(lacks, fmt.Sprintf("at least %d %s (has %d)", need, field, has))
			}
		}
	}
	if len(lacks) == 0 {
		return ""
	}
	return "needs " + strings.Join(lacks, ", ")
}

// TabTasks are the plugin's tasks of the Tasks tab.
func (p TPlugin) TabTasks() []TPluginTask {
	var tasks []TPluginTask
	for _, t := range p.Tasks {
		if !t.OnEntries() {
			tasks = append(tasks, t)
		}
	}
	return tasks
}

// OnEntries tells whether the task is one on an entry.
func (t TPluginTask) OnEntries() bool { return len(t.Groups) > 0 }

// TEntryPluginTask is a plugin's task on an entry, as its pop-up shows it.
type TEntryPluginTask struct {
	Plugin, Label, Title string
	Missing              string // what the entry lacks for it: the button waits
}

// entryPluginTasks are the tasks on an entry in these groups; value gives its fields.
func entryPluginTasks(groups []string, value func(field string) string) []TEntryPluginTask {
	var tasks []TEntryPluginTask
	for _, p := range plugins {
		for _, t := range p.Tasks {
			if slices.ContainsFunc(t.Groups, func(g string) bool { return slices.Contains(groups, g) }) {
				tasks = append(tasks, TEntryPluginTask{Plugin: p.Name, Label: t.Label, Title: t.Title, Missing: t.missing(value)})
			}
		}
	}
	return tasks
}

// plugins are those of the settings (loadSettings).
var plugins []TPlugin

// pluginRuns are the tasks running now ("plugin/task" → true): one run of a task at a time.
var (
	pluginRunsMu sync.Mutex
	pluginRuns   = map[string]bool{}
)

// pluginTask is the plugin's task by their names.
func pluginTask(plugin, task string) (TPlugin, TPluginTask, bool) {
	for _, p := range plugins {
		if p.Name != plugin {
			continue
		}
		for _, t := range p.Tasks {
			if t.Label == task {
				return p, t, true
			}
		}
	}
	return TPlugin{}, TPluginTask{}, false
}

// pluginCommand is the command line of a plugin's task, on the entry key for a task on entries.
func pluginCommand(p TPlugin, t TPluginTask, key string) (string, []string) {
	manager, err := os.Executable()
	if err != nil {
		manager = "bibdb_manager"
	}
	expand := func(s string) string {
		s = strings.NewReplacer("{base}", libraryBase(), "{manager}", manager, "{key}", key).Replace(s)
		return expandHome(os.ExpandEnv(s))
	}
	args := make([]string, len(t.Args))
	for i, a := range t.Args {
		args[i] = expand(a)
	}
	return expand(p.Program), args
}

// startPluginTask runs a plugin's task, its output going to a record in the Activity tab. A
// task on entries is given the entry's key, groups and fields (value); another one none.
func startPluginTask(plugin, task, key string, groups []string, value func(field string) string, from string) error {
	p, t, ok := pluginTask(plugin, task)
	switch {
	case !ok:
		return fmt.Errorf("no plugin task %q of %q in the settings", task, plugin)
	case t.OnEntries() && key == "":
		return fmt.Errorf("%s: %s is a task on an entry", plugin, task)
	case !t.OnEntries() && key != "":
		return fmt.Errorf("%s: %s is not a task on an entry", plugin, task)
	case t.OnEntries() && !slices.ContainsFunc(t.Groups, func(g string) bool { return slices.Contains(groups, g) }):
		return fmt.Errorf("%s: %s is for the entries in %s; %s is in none of them", plugin, task, strings.Join(t.Groups, ", "), key)
	case t.OnEntries() && t.missing(value) != "":
		return fmt.Errorf("%s: %s %s", plugin, task, t.missing(value))
	}
	id, title := plugin+"/"+task, plugin+": "+task
	if key != "" {
		id, title = id+"/"+key, title+" "+key
	}
	pluginRunsMu.Lock()
	if pluginRuns[id] {
		pluginRunsMu.Unlock()
		return fmt.Errorf("%s: %s runs already", plugin, task)
	}
	pluginRuns[id] = true
	pluginRunsMu.Unlock()

	program, args := pluginCommand(p, t, key)
	cmd := exec.Command(program, args...)
	cmd.Stdin = nil
	out, err := cmd.StdoutPipe()
	if err == nil {
		cmd.Stderr = cmd.Stdout // one stream, in order
		err = cmd.Start()
	}
	if err != nil {
		pluginRunsMu.Lock()
		delete(pluginRuns, id)
		pluginRunsMu.Unlock()
		return fmt.Errorf("%s: %s cannot be started: %v", plugin, task, err)
	}
	job := newRecordJob(title, from+", plugin "+plugin, time.Now())
	go func() {
		defer func() {
			pluginRunsMu.Lock()
			delete(pluginRuns, id)
			pluginRunsMu.Unlock()
		}()
		copyLines(out, job.log.write)
		code := 0
		if err := cmd.Wait(); err != nil {
			code = 1
			if exit, ok := err.(*exec.ExitError); ok {
				code = exit.ExitCode()
			}
			job.log.write(fmt.Sprintf("\n%s ended: %v\n", program, err))
		}
		job.finish(code)
	}()
	return nil
}

// copyLines hands what r gives to write, line by line.
func copyLines(r io.Reader, write func(string)) {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 64*1024), 1024*1024)
	for scanner.Scan() {
		write(scanner.Text() + "\n")
	}
}
