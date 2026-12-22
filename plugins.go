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
// In the arguments, {base} is the library (as -base gives it) and {manager} this
// program; ~ and $VARIABLES are expanded.
type TPluginTask struct {
	Label string   `json:"label"`
	Title string   `json:"title,omitempty"` // the button's tooltip
	Args  []string `json:"args,omitempty"`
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

// pluginCommand is the command line of a plugin's task.
func pluginCommand(p TPlugin, t TPluginTask) (string, []string) {
	manager, err := os.Executable()
	if err != nil {
		manager = "bibdb_manager"
	}
	expand := func(s string) string {
		s = strings.NewReplacer("{base}", libraryBase(), "{manager}", manager).Replace(s)
		return expandHome(os.ExpandEnv(s))
	}
	args := make([]string, len(t.Args))
	for i, a := range t.Args {
		args[i] = expand(a)
	}
	return expand(p.Program), args
}

// startPluginTask runs a plugin's task, its output going to a record in the Activity tab.
func startPluginTask(plugin, task, from string) error {
	p, t, ok := pluginTask(plugin, task)
	if !ok {
		return fmt.Errorf("no plugin task %q of %q in the settings", task, plugin)
	}
	id := plugin + "/" + task
	pluginRunsMu.Lock()
	if pluginRuns[id] {
		pluginRunsMu.Unlock()
		return fmt.Errorf("%s: %s runs already", plugin, task)
	}
	pluginRuns[id] = true
	pluginRunsMu.Unlock()

	program, args := pluginCommand(p, t)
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
	job := newRecordJob(plugin+": "+task, from+", plugin "+plugin, time.Now())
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
