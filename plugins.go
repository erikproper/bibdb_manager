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
 * A plugin can also declare fields of its own (Erik, 2026-12-23: "a plug-in specific data
 * element"), such as reposiTUm's open access and projects: allowed in every entry, never
 * exported, and set in the pop-up of the entries its tasks are for. The core names none.
 * Its fields are kept in entry_values, out of bib_entries (v30.443, ARCHITECTURE §14.11), and
 * a plugin's state of an entry is a field of its own (reposiTUm: repositum_status), not
 * groups: its tasks are for the entries with a value ("when"), and the Plugins tab lists
 * the entries per value.
 *
 * Creator: Henderik A. Proper (e.proper@acm.org), Luxembourg, in collaboration with Claude.ai
 *
 */

package main

import (
	"bufio"
	"database/sql"
	"encoding/json"
	"fmt"
	"html/template"
	"io"
	"maps"
	"net/http"
	"net/url"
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
	// Fields are its own fields.
	Fields []TPluginField `json:"fields,omitempty"`
}

// TPluginField is a field of a plugin's own.
type TPluginField struct {
	Name  string `json:"name"`            // the field, e.g. repositum_open_access
	Label string `json:"label"`           // as the pop-up shows it
	Title string `json:"title,omitempty"` // its tooltip
	// Values are its choices; none: free text.
	Values []string `json:"values,omitempty"`
	// Default is what the plugin takes when the entry has none (shown, not stored).
	Default string `json:"default,omitempty"`
	// Types are the entry types it applies to, e.g. a presentation for inproceedings; none:
	// all.
	Types []string `json:"types,omitempty"`
	// Lists shows it in the Plugins tab: per value (of Values), the entries with it, as a
	// plugin's to-do lists (reposiTUm's status).
	Lists bool `json:"lists,omitempty"`
	// Links are links per value, e.g. Zotero's item in the app ("zotero://select/$") and on
	// the web ("https://www.zotero.org/$"); "$" is the value. Shown after each value in the
	// pop-up.
	Links []TPluginLink `json:"links,omitempty"`
	// Multi makes it a field of several values (a row per value), such as the kinds of a CV.
	Multi bool `json:"multi,omitempty"`
	// Groups shows its values as groups (v30.450; Erik, 2026-12-23: Zotero's collections, by
	// their path): chips in the plugin's own frame, beside the groups, in the pop-up, the
	// edit form and the Groups tab, edited as groups are; a field of several values.
	Groups bool `json:"groups,omitempty"`
	// Collections shows each of its values as a collection in the Collections tab, opened
	// as a group's tab (v30.456; Erik, 2026-12-24: reposiTUm's status, add, submitted,
	// done); Groups implies it. Fixed: its members are set where they come from (Zotero's
	// collections in a harvest): the tab shows them, and does not change them.
	Collections bool `json:"collections,omitempty"`
	// Prefix names its values in the rules as groups are named: `<prefix>:"<value>"`
	// (v30.457; Erik, 2026-12-24: zotero:"Foundations of Domain Modelling/Own papers").
	Prefix string `json:"prefix,omitempty"`
	Fixed  bool   `json:"fixed,omitempty"`
	// FromField and FromGroups move what an earlier setup kept elsewhere into the field,
	// once (at the opening of the library): a field's values (reposiTUm: "repositum"), and
	// membership of groups as values ("repositum-add": "add"), the groups then deleted.
	FromField  string            `json:"from_field,omitempty"`
	FromGroups map[string]string `json:"from_groups,omitempty"`
}

// registerPluginFields allows the plugins' fields in every entry, and keeps them out of
// what is exported (loadSettings).
func registerPluginFields() {
	for _, p := range plugins {
		for _, f := range p.Fields {
			valueTableFields[f.Name] = true // entry_values.go
			if f.Multi || f.Groups {
				multiValueFields[f.Name] = true
			}
			AddAllowedFields(f.Name)
			bibGetNonExportFields.Add(f.Name)
			renderNonExportFields.Add(f.Name)
		}
	}
}

// TPluginLink is a link of a plugin field's value.
type TPluginLink struct {
	Label string `json:"label"`
	URL   string `json:"url"` // "$": the value
}

// webFieldPart is a value of a plugin field with its links (the pop-up).
type webFieldPart struct {
	Value string
	Links []webFieldPartLink
}

// webFieldPartLink is one link of a value. Its URL is trusted: made from the settings'
// pattern, and it may be another scheme than http (zotero://).
type webFieldPartLink struct {
	Label string
	URL   template.URL
}

// pluginFieldParts are the values of a plugin field with links, each with its links; nil
// for another field.
func pluginFieldParts(field, value string) []webFieldPart {
	f, ok := pluginField(field)
	if !ok || len(f.Links) == 0 {
		return nil
	}
	var parts []webFieldPart
	for _, v := range splitFieldValues(field, value) {
		part := webFieldPart{Value: v}
		escaped := strings.ReplaceAll(url.PathEscape(v), "%2F", "/")
		for _, l := range f.Links {
			u := strings.ReplaceAll(l.URL, "$", escaped)
			if scheme, _, found := strings.Cut(u, ":"); !found || strings.ContainsAny(scheme, "/ ") || strings.EqualFold(scheme, "javascript") {
				continue // not a URL with a scheme, or one that runs code
			}
			part.Links = append(part.Links, webFieldPartLink{Label: l.Label, URL: template.URL(u)})
		}
		parts = append(parts, part)
	}
	return parts
}

// migratePluginFields moves into the plugins' fields what their from_field and from_groups
// name, once: after it, those are gone (ensureEntryValuesTableExists).
func migratePluginFields() {
	for _, p := range plugins {
		for _, f := range p.Fields {
			if f.FromField != "" && f.FromField != f.Name {
				migrateFieldToEntryValues(f.FromField, f.Name)
			}
			for _, group := range slices.Sorted(maps.Keys(f.FromGroups)) {
				migrateGroupToField(group, f.Name, f.FromGroups[group])
			}
		}
	}
}

// migrateGroupToField makes the members of the group have the value in the field, and
// deletes the group. An entry with a value already keeps it.
func migrateGroupToField(group, field, value string) {
	rows, err := db.Query(`SELECT entry_key FROM bib_groups WHERE group_name = ?`, group)
	if err != nil {
		return
	}
	var keys []string
	for rows.Next() {
		var k string
		if rows.Scan(&k) == nil {
			keys = append(keys, k)
		}
	}
	rows.Close()
	if len(keys) == 0 {
		return
	}
	tx, err := db.Begin()
	if err != nil {
		dbInteraction.Warning("plugin field %s: cannot move the group %s: %s", field, group, err)
		return
	}
	for _, k := range keys {
		var has int
		tx.QueryRow(`SELECT count(*) FROM entry_values WHERE entry_key = ? AND field = ?`, k, field).Scan(&has) //nolint:errcheck
		if has == 0 || multiValueFields[field] {
			tx.Exec(`INSERT OR IGNORE INTO entry_values (entry_key, field, value) VALUES (?, ?, ?)`, k, field, value) //nolint:errcheck
		}
	}
	tx.Exec(`DELETE FROM bib_groups WHERE group_name = ?`, group) //nolint:errcheck
	if err := tx.Commit(); err != nil {
		dbInteraction.Warning("plugin field %s: cannot move the group %s: %s", field, group, err)
		return
	}
	dbInteraction.Progress("Moved the group %s (%d entries) to the field %s: %s", group, len(keys), field, value)
}

// pluginField is the plugin field of that name.
func pluginField(name string) (TPluginField, bool) {
	for _, p := range plugins {
		for _, f := range p.Fields {
			if f.Name == name {
				return f, true
			}
		}
	}
	return TPluginField{}, false
}

// TEntryPlugin is a plugin as an entry's pop-up shows it: its fields, with the entry's
// values, and its tasks.
type TEntryPlugin struct {
	Name   string
	Fields []TEntryPluginField
	Tasks  []TEntryPluginTask
}

// TEntryPluginField is a plugin field with the entry's value; for a field shown as groups,
// its values (Chips) and all values the library has (All, to add from).
type TEntryPluginField struct {
	TPluginField
	Value string
	Chips []string
	All   []string
}

// TPluginGroups is a plugin field shown as groups, with values: an entry's, and all the
// library has.
type TPluginGroups struct {
	Plugin string
	TPluginField
	Values []string
	All    []string
}

// pluginPrefixField is the plugin field with this prefix (groupRef).
func pluginPrefixField(prefix string) (string, bool) {
	for _, p := range plugins {
		for _, f := range p.Fields {
			if f.Prefix != "" && strings.EqualFold(f.Prefix, prefix) {
				return f.Name, true
			}
		}
	}
	return "", false
}

// pluginGroupFields are the plugin fields shown as groups, each with its plugin's name.
func pluginGroupFields() []TPluginGroups {
	var out []TPluginGroups
	for _, p := range plugins {
		for _, f := range p.Fields {
			if f.Groups {
				out = append(out, TPluginGroups{Plugin: p.Name, TPluginField: f})
			}
		}
	}
	return out
}

// IsCollection tells whether the field's values are collections (the Collections tab).
func (f TPluginField) IsCollection() bool { return f.Collections || f.Groups }

// pluginCollectionFields are the plugin fields whose values are collections, each with its
// plugin's name.
func pluginCollectionFields() []TPluginGroups {
	var out []TPluginGroups
	for _, p := range plugins {
		for _, f := range p.Fields {
			if f.IsCollection() {
				out = append(out, TPluginGroups{Plugin: p.Name, TPluginField: f})
			}
		}
	}
	return out
}

// isPluginGroupField tells whether field is a plugin field shown as groups.
func isPluginGroupField(field string) bool {
	f, ok := pluginField(field)
	return ok && f.Groups
}

// pluginFieldValues are the values of a field in the library (entry_values), each with how
// many entries have it, sorted.
func pluginFieldValues(ro *sql.DB, field string) ([]string, map[string]int) {
	rows, err := ro.Query(`SELECT value, COUNT(*) FROM entry_values WHERE field = ? GROUP BY value ORDER BY value COLLATE NOCASE`, field)
	if err != nil {
		return nil, nil
	}
	defer rows.Close()
	var values []string
	counts := map[string]int{}
	for rows.Next() {
		var v string
		var n int
		if rows.Scan(&v, &n) == nil {
			values, counts[v] = append(values, v), n
		}
	}
	return values, counts
}

// splitPluginValues are the values of a field of several values as one string.
func splitPluginValues(v string) []string {
	var out []string
	for _, s := range strings.Split(v, ",") {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// entryPlugins are the plugins with tasks on an entry of this type in these groups, with
// their fields for its type (value gives the entry's).
func entryPlugins(entryType string, groups []string, value func(field string) string) []TEntryPlugin {
	var out []TEntryPlugin
	for _, p := range plugins {
		var tasks []TEntryPluginTask
		for _, t := range p.Tasks {
			if t.appliesTo(groups, value) && t.forType(entryType) {
				tasks = append(tasks, TEntryPluginTask{Plugin: p.Name, Label: t.Label, Title: t.Title, Missing: t.missing(value)})
			}
		}
		groupsField := slices.ContainsFunc(p.Fields, func(f TPluginField) bool { return f.Groups })
		if len(tasks) == 0 && !groupsField { // a field shown as groups: on every entry, as groups are
			continue
		}
		entry := TEntryPlugin{Name: p.Name, Tasks: tasks}
		for _, f := range p.Fields {
			if (len(tasks) > 0 || f.Groups) && (len(f.Types) == 0 || slices.Contains(f.Types, entryType)) {
				ef := TEntryPluginField{TPluginField: f, Value: value(f.Name)}
				if f.Groups {
					ef.Chips = splitPluginValues(ef.Value)
				}
				entry.Fields = append(entry.Fields, ef)
			}
		}
		out = append(out, entry)
	}
	return out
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
	// When makes it a task on an entry as well: a button on each entry with one of these
	// values in the field (reposiTUm: {"repositum_status": ["add", "submitted"]}).
	When map[string][]string `json:"when,omitempty"`
	// Set makes it a task the manager does itself: it sets these fields of the entry
	// (Erik, 2026-12-23: "Submitted" sets repositum_status to submitted).
	Set map[string]string `json:"set,omitempty"`
	// Needs are what an entry must have for it: per field, how many values (keywords:
	// how many keywords; another field: 1 when it is filled in).
	Needs map[string]int `json:"needs,omitempty"`
	// Move makes it a task the manager does itself, without the plugin's program: the
	// entry moves from one group to another (Erik, 2026-12-23: "Submitted", from
	// repositum-add to repositum-submitted, pressed by the person once the e-mail is sent).
	Move *TPluginMove `json:"move,omitempty"`
	// Types are the entry types it is for, as for a plugin's field (Erik, 2026-12-23: finding
	// the event of a conference paper); none: all.
	Types []string `json:"types,omitempty"`
	// Choose makes it a task of choosing: a pop-up with the rows the plugin lists, each with
	// a tick per choice (plugin_choose.go; Zotero's Subscribe).
	Choose *TPluginChoose `json:"choose,omitempty"`
}

// appliesTo tells whether the task is one on this entry, with these groups and fields (value).
func (t TPluginTask) appliesTo(groups []string, value func(field string) string) bool {
	if slices.ContainsFunc(t.Groups, func(g string) bool { return slices.Contains(groups, g) }) {
		return true
	}
	for field, values := range t.When {
		have := splitFieldValues(field, value(field))
		if slices.ContainsFunc(values, func(v string) bool { return slices.Contains(have, v) }) {
			return true
		}
	}
	return false
}

// whenText says which entries a task on entries is for.
func (t TPluginTask) whenText() string {
	var parts []string
	if len(t.Groups) > 0 {
		parts = append(parts, "the entries in "+strings.Join(t.Groups, ", "))
	}
	for _, field := range slices.Sorted(maps.Keys(t.When)) {
		parts = append(parts, "the entries with "+field+" "+strings.Join(t.When[field], " or "))
	}
	return strings.Join(parts, "; ")
}

// forType tells whether the task is for an entry of this type.
func (t TPluginTask) forType(entryType string) bool {
	return len(t.Types) == 0 || slices.Contains(t.Types, entryType)
}

// TPluginMove is a move of an entry between groups.
type TPluginMove struct {
	From string `json:"from"`
	To   string `json:"to"`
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
			name := field
			if f, ok := pluginField(field); ok {
				name = f.Label
			}
			if need == 1 {
				lacks = append(lacks, name)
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
func (t TPluginTask) OnEntries() bool { return len(t.Groups) > 0 || len(t.When) > 0 }

// ManagerDoes tells whether the manager does the task itself, without the plugin's program.
func (t TPluginTask) ManagerDoes() bool { return t.Move != nil || len(t.Set) > 0 }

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
			if t.appliesTo(groups, value) {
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
	p, t, err := checkPluginTask(plugin, task, key, groups, value)
	if err != nil {
		return err
	}
	if t.ManagerDoes() {
		return fmt.Errorf("%s: %s changes the entry: the manager does it (pluginMove)", plugin, task)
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
	in, err := cmd.StdinPipe() // its answers
	var out io.ReadCloser
	if err == nil {
		out, err = cmd.StdoutPipe()
	}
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
	answers := &TPluginAnswers{in: in}
	job.onAsk = func() { actionsTab.show(job) } // its question in the Dialogue tab
	job.setReply(answers.send)
	job.mu.Lock()
	job.halt = func() { // as an answer "q", also when it asks nothing now
		job.withdraw()
		answers.send(TAnswer{Choice: "q"})
		answers.close()
	}
	job.mu.Unlock()
	go func() {
		defer func() {
			pluginRunsMu.Lock()
			delete(pluginRuns, id)
			pluginRunsMu.Unlock()
		}()
		copyLines(out, func(line string) {
			if f, ok := pluginFrame(line); ok {
				job.take(f)
				if f.T == "question" {
					job.log.write("QUESTION: " + f.Q.Text + "\n")
					job.take(serviceFrame{T: "ask"})
				}
				return
			}
			job.log.write(line)
		})
		answers.close()
		code := 0
		if err := cmd.Wait(); err != nil {
			code = 1
			if exit, ok := err.(*exec.ExitError); ok {
				code = exit.ExitCode()
			}
			job.log.write(fmt.Sprintf("\n%s ended: %v\n", program, err))
		}
		job.finish(code)
		actionsTab.finishIf(job, code)
	}()
	return nil
}

// A plugin's dialogue (v30.446, ARCHITECTURE §15.11): a line of its output that starts with
// pluginFramePrefix is a frame, as a job in the service sends it: {"t":"question","q":{…}}
// (asked in the Dialogue tab, as bib.sync's questions are), {"t":"status","s":{…}}, or
// {"t":"result","r":{…}}. Each answer goes to its stdin as one line of JSON (a TAnswer);
// Stop sends the answer "q" and closes its stdin.
const pluginFramePrefix = "@bibdb "

// pluginFrame is the frame a line of a plugin's output is, if it is one.
func pluginFrame(line string) (serviceFrame, bool) {
	text, ok := strings.CutPrefix(strings.TrimRight(line, "\r\n"), pluginFramePrefix)
	if !ok {
		return serviceFrame{}, false
	}
	var f serviceFrame
	if json.Unmarshal([]byte(text), &f) != nil {
		return serviceFrame{}, false
	}
	switch {
	case f.T == "question" && f.Q != nil:
		f.Q.PDF = "" // a plugin names no file for the service to open
		return f, true
	case f.T == "status" && f.S != nil, f.T == "result" && f.R != nil:
		return f, true
	}
	return serviceFrame{}, false
}

// TPluginAnswers writes the answers to a plugin's run, until it is closed.
type TPluginAnswers struct {
	mu     sync.Mutex
	in     io.WriteCloser
	closed bool
}

func (a *TPluginAnswers) send(answer TAnswer) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed {
		return
	}
	line, _ := json.Marshal(answer)
	a.in.Write(append(line, '\n')) //nolint:errcheck // it ended: nothing to answer
}

func (a *TPluginAnswers) close() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.closed {
		a.closed = true
		a.in.Close() //nolint:errcheck
	}
}

// pluginMove is the save that moves the entry for a plugin's task with a move: an edit, as
// the person's own (the rules keep groups set in the same edit).
func pluginMove(plugin, task, key string, groups []string, value func(field string) string) (*TWebSave, error) {
	_, t, err := checkPluginTask(plugin, task, key, groups, value)
	switch {
	case err != nil:
		return nil, err
	case !t.ManagerDoes():
		return nil, fmt.Errorf("%s: %s is not a move", plugin, task)
	case t.Move != nil && !slices.Contains(groups, t.Move.From):
		return nil, fmt.Errorf("%s: %s: %s is not in %s", plugin, task, key, t.Move.From)
	}
	set, join, leave, done := map[string]string{}, []string{}, []string{}, ""
	if t.Move != nil {
		join, leave, done = []string{t.Move.To}, []string{t.Move.From}, fmt.Sprintf("moved from %s to %s", t.Move.From, t.Move.To)
	}
	for _, field := range slices.Sorted(maps.Keys(t.Set)) {
		set[field] = t.Set[field]
		if done != "" {
			done += "; "
		}
		done += fmt.Sprintf("%s set to %s", field, t.Set[field])
	}
	edit, _ := json.Marshal(map[string]any{"set": set, "join": join, "leave": leave, "source": "plugin " + plugin + ": " + task})
	cwd, _ := os.Getwd()
	return &TWebSave{cmds: [][]string{{"-edit_entry", key, string(edit)}}, dir: cwd, out: &collectSink{}, from: "plugin " + plugin,
		outcome: func(codes []int) (bool, string) {
			if len(codes) == 1 && codes[0] == 0 {
				return true, fmt.Sprintf("%s: %s.", task, done)
			}
			return false, "Not done: see the task's report in the Activity tab."
		}}, nil
}

// checkPluginTask finds the plugin's task and checks that it may run, on the entry key (with
// these groups and fields) for a task on entries.
func checkPluginTask(plugin, task, key string, groups []string, value func(field string) string) (TPlugin, TPluginTask, error) {
	p, t, ok := pluginTask(plugin, task)
	switch {
	case !ok:
		return TPlugin{}, TPluginTask{}, fmt.Errorf("no plugin task %q of %q in the settings", task, plugin)
	case t.OnEntries() && key == "":
		return TPlugin{}, TPluginTask{}, fmt.Errorf("%s: %s is a task on an entry", plugin, task)
	case !t.OnEntries() && key != "":
		return TPlugin{}, TPluginTask{}, fmt.Errorf("%s: %s is not a task on an entry", plugin, task)
	case t.OnEntries() && !t.appliesTo(groups, value):
		return TPlugin{}, TPluginTask{}, fmt.Errorf("%s: %s is for %s; %s is not one of them", plugin, task, t.whenText(), key)
	case t.OnEntries() && !t.forType(value(EntryTypeField)):
		return TPlugin{}, TPluginTask{}, fmt.Errorf("%s: %s is for entries of type %s", plugin, task, strings.Join(t.Types, ", "))
	case t.OnEntries() && t.missing(value) != "":
		return TPlugin{}, TPluginTask{}, fmt.Errorf("%s: %s %s", plugin, task, t.missing(value))
	}
	return p, t, nil
}

// copyLines hands what r gives to write, line by line.
func copyLines(r io.Reader, write func(string)) {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 64*1024), 1024*1024)
	for scanner.Scan() {
		write(scanner.Text() + "\n")
	}
}

// handlePluginField sets a plugin field of an entry (POST /api/pluginfield/<key>, {"field",
// "value"}; "" removes it): a task, as an edit is. A field with choices takes only those.
func (w *TWebUI) handlePluginField(rw http.ResponseWriter, r *http.Request) {
	key := strings.TrimPrefix(r.URL.Path, "/"+w.token+"/api/pluginfield/")
	var req struct {
		Field  string `json:"field"`
		Value  string `json:"value"`
		Add    string `json:"add"`    // a field of several values: this value added
		Remove string `json:"remove"` // … or taken away
	}
	if r.Method != http.MethodPost || json.NewDecoder(http.MaxBytesReader(rw, r.Body, 1<<16)).Decode(&req) != nil || key == "" {
		http.Error(rw, "not a valid request", http.StatusBadRequest)
		return
	}
	f, ok := pluginField(req.Field)
	switch {
	case !ok:
		http.Error(rw, "no plugin field "+req.Field, http.StatusBadRequest)
		return
	case req.Value != "" && len(f.Values) > 0 && !slices.Contains(f.Values, req.Value):
		http.Error(rw, fmt.Sprintf("%s: not one of its choices: %s", f.Label, req.Value), http.StatusBadRequest)
		return
	}
	cmd := []string{"-set_field", key, req.Field, req.Value}
	switch { // one value of several: worked out when the save runs (-change_value), after those queued before it
	case strings.Contains(req.Add, ","):
		http.Error(rw, "a value has no comma", http.StatusBadRequest)
		return
	case strings.TrimSpace(req.Add) != "":
		cmd = []string{"-change_value", key, req.Field, "+" + strings.TrimSpace(req.Add)}
	case strings.TrimSpace(req.Remove) != "":
		cmd = []string{"-change_value", key, req.Field, "-" + strings.TrimSpace(req.Remove)}
	}
	cwd, _ := os.Getwd()
	v := &TWebSave{cmds: [][]string{cmd}, dir: cwd, out: &collectSink{},
		outcome: func(codes []int) (bool, string) {
			if len(codes) == 1 && codes[0] == 0 {
				return true, f.Label + ": saved."
			}
			return false, "Not saved: see the task's report in the Activity tab."
		}}
	w.answerSave(rw, v)
}
