/*
 *
 * Module:    bibdb_manager
 * Component:
 * - bibtex_get
 *   - field_overrides
 *
 * Per-entry field overrides of a paper's bib file (Erik, 2026-12-05: to squeeze a bib file
 * for a page limit, beyond what the general rules do). With field_overrides on in
 * bib.config, <file name>.fields next to it (erik.fields for erik.bib) has one
 * "<key>;<field>;<value>" per line ("#"
 * starts a comment): the key is the paper's local key or a library key (global key, alias,
 * old key); an empty value leaves the field out. An override is applied last, after every
 * other rule (shortening, ignore_fields_file, clipping), and may also give a field the
 * entry lacks (when its type has it). Follow mode only.
 *
 * A sync names the lines that matched nothing written: a key not in the bib file, a field
 * its type does not have.
 *
 * The MCP tool bib_field_overrides (agent call "field_overrides") lists, sets and deletes
 * lines, so a paper's Claude can squeeze its bib file; setting one turns field_overrides on.
 *
 * Creator: Henderik A. Proper (e.proper@acm.org), Luxembourg, in collaboration with Claude.ai
 *
 * Version of: 05.12.2026
 *
 */

package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

const (
	fieldOverridesConfigKey = "field_overrides"
	FieldOverridesExtension = ".fields"
)

// tFieldOverride is a line of a field overrides file.
type tFieldOverride struct {
	Key   string `json:"key"`
	Field string `json:"field"`
	Value string `json:"value"`
}

// TFieldOverrides are the overrides of a sync: key (as written in the file, and the
// global key it names) → field → value; used tells which lines were applied.
type TFieldOverrides struct {
	path  string
	lines []tFieldOverride
	byKey map[string]map[string]int // key → field → line
	mu    sync.Mutex
	used  map[int]bool
}

// splitFieldOverrideLine is a line's key, field and value (ok false: not such a line).
func splitFieldOverrideLine(line string) (tFieldOverride, bool) {
	parts := strings.SplitN(line, ";", 3)
	if len(parts) != 3 {
		return tFieldOverride{}, false
	}
	o := tFieldOverride{Key: strings.TrimSpace(parts[0]), Field: strings.ToLower(strings.TrimSpace(parts[1])), Value: strings.TrimSpace(parts[2])}
	return o, o.Key != "" && o.Field != ""
}

// readFieldOverridesLines reads a field overrides file: its lines, and the lines that are
// not "<key>;<field>;<value>".
func readFieldOverridesLines(path string) (lines []tFieldOverride, bad []string, err error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, err
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if o, ok := splitFieldOverrideLine(line); ok {
			lines = append(lines, o)
		} else {
			bad = append(bad, line)
		}
	}
	return lines, bad, nil
}

// readFieldOverrides reads a field_overrides_file for a sync. A key is known by itself
// (the paper's local key) and by the global key it names in the library.
func readFieldOverrides(path string) *TFieldOverrides {
	lines, bad, err := readFieldOverridesLines(path)
	if os.IsNotExist(err) {
		return nil // none yet
	}
	if err != nil {
		messagef("field_overrides: cannot read %s: %s\n", path, err)
		return nil
	}
	for _, b := range bad {
		messagef("field_overrides: %q is not \"<key>;<field>;<value>\"\n", b)
	}
	f := &TFieldOverrides{path: path, lines: lines, byKey: map[string]map[string]int{}, used: map[int]bool{}}
	add := func(key, field string, i int) {
		if f.byKey[key] == nil {
			f.byKey[key] = map[string]int{}
		}
		f.byKey[key][field] = i
	}
	for i, o := range lines {
		add(o.Key, o.Field, i)
		if g := Library.entryKeyOf(o.Key); g != "" && g != o.Key { // an alias or old key: its entry
			add(g, o.Field, i)
		}
	}
	return f
}

// get is the override of field for an entry written as outputKey (its global key
// canonical); has false: none. It marks the line as applied.
func (f *TFieldOverrides) get(canonical, outputKey, field string) (string, bool) {
	if f == nil {
		return "", false
	}
	i, has := f.byKey[outputKey][field]
	if !has {
		i, has = f.byKey[canonical][field]
	}
	if !has {
		return "", false
	}
	f.mu.Lock()
	f.used[i] = true
	f.mu.Unlock()
	return f.lines[i].Value, true
}

// coverKey counts the lines of key (a global key) as applied: a crossref parent whose
// fields are inlined (inline_crossrefs), even those it was not asked for.
func (f *TFieldOverrides) coverKey(key string) {
	if f == nil {
		return
	}
	f.mu.Lock()
	for _, i := range f.byKey[key] {
		f.used[i] = true
	}
	f.mu.Unlock()
}

// fields are the overridden fields of an entry (outputKey, canonical).
func (f *TFieldOverrides) fields(canonical, outputKey string) []string {
	if f == nil {
		return nil
	}
	seen := map[string]bool{}
	var out []string
	for _, m := range []map[string]int{f.byKey[outputKey], f.byKey[canonical]} {
		for field := range m {
			if !seen[field] {
				seen[field] = true
				out = append(out, field)
			}
		}
	}
	sort.Strings(out)
	return out
}

// reportUnused names the lines that were not applied.
func (f *TFieldOverrides) reportUnused() {
	if f == nil {
		return
	}
	var unused []string
	for i, o := range f.lines {
		if !f.used[i] {
			unused = append(unused, o.Key+";"+o.Field)
		}
	}
	if len(unused) > 0 {
		messagef("field_overrides (%s): %d line(s) matched nothing written (a key not in the bib file, or a field its type does not have): %s\n",
			filepath.Base(f.path), len(unused), strings.Join(unused, ", "))
	}
}

// ---- the agent call ----

// agentFieldOverridesFile is the overrides file of the paper in folder: <name>.fields, for
// the bib file name of bib.config's file_names (or its only one). on tells whether
// field_overrides is on (bib.config, overlaid by the file's own <name>.config, as a sync
// reads them); with create, it is turned on where the setting belongs: <name>.config when
// there is one, else bib.config (turnedOn: the one it was turned on in).
func agentFieldOverridesFile(folder, name string, create bool) (path string, on bool, turnedOn string, err error) {
	cfgPath := filepath.Join(folder, "bib.config")
	data, err := os.ReadFile(cfgPath)
	if err != nil {
		return "", false, "", fmt.Errorf("field_overrides: no bib.config in %s", folder)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return "", false, "", fmt.Errorf("field_overrides: cannot read bib.config: %v", err)
	}
	var files string
	json.Unmarshal(raw["file_names"], &files) //nolint:errcheck
	if files == "" {
		json.Unmarshal(raw["file_name"], &files) //nolint:errcheck
	}
	var names []string
	for _, n := range strings.Split(files, ";") {
		if n = strings.TrimSuffix(strings.TrimSpace(n), BibFileExtension); n != "" {
			names = append(names, n)
		}
	}
	name = strings.TrimSuffix(strings.TrimSuffix(strings.TrimSpace(name), FieldOverridesExtension), BibFileExtension)
	switch {
	case name != "":
		found := false
		for _, n := range names {
			found = found || n == name
		}
		if !found {
			return "", false, "", fmt.Errorf("field_overrides: %s is not among the file_names in bib.config (%s)", name, strings.Join(names, ", "))
		}
	case len(names) == 1:
		name = names[0]
	default:
		return "", false, "", fmt.Errorf("field_overrides: give name, one of the file_names in bib.config: %s", strings.Join(names, ", "))
	}
	// The setting: in the file's own <name>.config when it has one (it overlays bib.config).
	setPath, setRaw := cfgPath, raw
	json.Unmarshal(raw[fieldOverridesConfigKey], &on) //nolint:errcheck
	ownPath := filepath.Join(folder, name+ConfigFileExtension)
	if ownData, err := os.ReadFile(ownPath); err == nil {
		var own map[string]json.RawMessage
		if json.Unmarshal(ownData, &own) == nil {
			setPath, setRaw = ownPath, own
			if v, has := own[fieldOverridesConfigKey]; has {
				json.Unmarshal(v, &on) //nolint:errcheck
			}
		}
	}
	if !on && create {
		setRaw[fieldOverridesConfigKey] = json.RawMessage(`true`)
		out, _ := json.MarshalIndent(setRaw, "", "  ")
		if err := os.WriteFile(setPath, append(out, '\n'), 0o644); err != nil {
			return "", false, "", fmt.Errorf("field_overrides: cannot write %s: %v", filepath.Base(setPath), err)
		}
		on, turnedOn = true, filepath.Base(setPath)
	}
	return filepath.Join(folder, name+FieldOverridesExtension), on, turnedOn, nil
}

// agentLocalKeys are the local key → global key pairs of the folder's .keys files.
func agentLocalKeys(folder string) map[string]string {
	out := map[string]string{}
	for _, f := range agentKeysFiles(folder) {
		locals, global := agentReadKeys(f)
		for _, l := range locals {
			out[l] = global[l]
		}
	}
	return out
}

func agentFieldOverrides(_ *TService, ro *sql.DB, a TAgentArgs) (any, error) {
	if a.Folder == "" {
		return nil, fmt.Errorf("field_overrides: give folder (the paper's folder, with bib.config)")
	}
	changing := len(a.Rows) > 0
	path, on, turnedOn, err := agentFieldOverridesFile(a.Folder, a.Name, changing)
	if err != nil {
		return nil, err
	}
	keysFileMu.Lock()
	defer keysFileMu.Unlock()
	lines, _, _ := readFieldOverridesLines(path)
	locals := agentLocalKeys(a.Folder)

	var problems []string
	set, deleted := 0, 0
	for _, r := range a.Rows {
		o := tFieldOverride{Key: strings.TrimSpace(r["key"]), Field: strings.ToLower(strings.TrimSpace(r["field"])), Value: strings.TrimSpace(r["value"])}
		del := strings.EqualFold(strings.TrimSpace(r["delete"]), "yes") || strings.EqualFold(strings.TrimSpace(r["delete"]), "true")
		if o.Key == "" || o.Field == "" {
			problems = append(problems, fmt.Sprintf("%v: give key and field", r))
			continue
		}
		if strings.ContainsAny(o.Value, "\n\r") {
			problems = append(problems, o.Key+";"+o.Field+": a value is one line")
			continue
		}
		at := -1
		for i, l := range lines {
			if l.Key == o.Key && l.Field == o.Field {
				at = i
			}
		}
		if del {
			if at < 0 {
				problems = append(problems, o.Key+";"+o.Field+": no such override")
				continue
			}
			lines = append(lines[:at], lines[at+1:]...)
			deleted++
			continue
		}
		global := locals[o.Key]
		if global == "" {
			global = o.Key
		}
		g := agentResolveKey(ro, global)
		if g == "" {
			problems = append(problems, o.Key+": not a key of this paper, nor of the library")
			continue
		}
		var typ string
		ro.QueryRow(`SELECT value FROM bib_entries WHERE entry_key = ? AND field = 'entrytype'`, g).Scan(&typ) //nolint:errcheck
		if allowed, ok := BibTeXAllowedEntryFields[typ]; ok && !allowed.Set().Contains(o.Field) {
			problems = append(problems, fmt.Sprintf("%s;%s: a @%s has no field %s", o.Key, o.Field, typ, o.Field))
			continue
		}
		if at >= 0 {
			lines[at] = o
		} else {
			lines = append(lines, o)
		}
		set++
	}
	if set+deleted > 0 {
		var b strings.Builder
		b.WriteString("# Field overrides: <key>;<field>;<value> (an empty value leaves the field out). Applied last, by -sync.\n")
		for _, l := range lines {
			b.WriteString(l.Key + ";" + l.Field + ";" + l.Value + "\n")
		}
		if data, err := os.ReadFile(path); err == nil {
			os.WriteFile(path+".old", data, 0o644) //nolint:errcheck
		}
		tmp := path + ".tmp"
		if err := os.WriteFile(tmp, []byte(b.String()), 0o644); err != nil {
			return nil, fmt.Errorf("field_overrides: cannot write %s: %v", filepath.Base(path), err)
		}
		if err := os.Rename(tmp, path); err != nil {
			return nil, fmt.Errorf("field_overrides: cannot write %s: %v", filepath.Base(path), err)
		}
	}
	msg := fmt.Sprintf("%s: %d override(s); %d set, %d deleted.", filepath.Base(path), len(lines), set, deleted)
	if turnedOn != "" {
		msg += " " + turnedOn + " now has field_overrides on."
	} else if !on {
		msg += " field_overrides is off (bib.config, or the file's own <name>.config): a sync does not apply them (setting one turns it on)."
	}
	if set+deleted > 0 {
		msg += " The bib file gets them at the next sync: run `" + syncCommand() + "` in the folder."
	}
	if lines == nil {
		lines = []tFieldOverride{}
	}
	return map[string]any{"file": path, "overrides": lines, "problems": problems, "message": msg}, nil
}
