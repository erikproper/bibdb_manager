package main

// A plugin's task of choosing (v30.457; Erik, 2026-12-24: Zotero's Subscribe): a pop-up
// with a table of what the plugin lists, each row with ticks up front, one per choice
// (harvest, sync, control), of which at most one is ticked. The plugin lists the rows and
// saves what is chosen; the manager keeps a copy of the last choices, for the values of a
// fixed field that may still be changed here (TPluginChoose.Open).

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"time"
)

// TPluginChoose makes a plugin's task one of choosing.
type TPluginChoose struct {
	// List are the arguments with which the plugin prints its rows, as JSON:
	// {"rows": [{"id", "group", "label", "choice"}]} (TChooseRow).
	List []string `json:"list"`
	// Save are the arguments with which the plugin saves the choices, given as JSON on its
	// standard input: {"rows": [{"id", "choice"}]}, "" for none.
	Save []string `json:"save"`
	// Choices are the ticks of each row, in their order (harvest, sync, control).
	Choices []string `json:"choices"`
	// Icons and Titles show a choice as an icon, its column's heading, with its title as
	// the tooltip (Erik, 2026-12-24: compact columns); none: the choice itself.
	Icons  map[string]string `json:"icons,omitempty"`
	Titles map[string]string `json:"titles,omitempty"`
	// Field and Open: a row's id is a value of the field (Zotero: zotero_collections), and
	// a fixed field's value is changed here after all when its row (or one of a path above
	// it) has one of these choices (Zotero: sync, control).
	Field string   `json:"field,omitempty"`
	Open  []string `json:"open,omitempty"`
}

// TChooseRow is a row of a choosing task: what the plugin lists, and what is chosen.
type TChooseRow struct {
	ID     string `json:"id"`
	Group  string `json:"group,omitempty"` // a heading the rows come under (Zotero's library)
	Label  string `json:"label,omitempty"` // as shown; the id when none
	Choice string `json:"choice"`          // one of the choices, or ""
	// Warn are warnings per choice, shown when it is ticked (Erik, 2026-12-24: control of a
	// Zotero collection never synced with may override what is there).
	Warn map[string]string `json:"warn,omitempty"`
}

// chooseTimeout is how long a plugin may take to list or save its rows.
const chooseTimeout = 2 * time.Minute

// choicesPath keeps the last choices per task ("plugin/task" → id → choice).
func choicesPath() string { return localDBFolder + bibTeXBaseName + ".plugin_choices.json" }

var (
	choicesMu     sync.Mutex
	choicesLoaded bool
	choices       = map[string]map[string]string{}
)

// taskChoices are the last choices of a task, by the row's id.
func taskChoices(id string) map[string]string {
	choicesMu.Lock()
	defer choicesMu.Unlock()
	if !choicesLoaded {
		choicesLoaded = true
		if data, err := os.ReadFile(choicesPath()); err == nil {
			json.Unmarshal(data, &choices) //nolint:errcheck // none kept: all fixed
		}
	}
	return choices[id]
}

// keepChoices keeps the choices of a task's rows.
func keepChoices(id string, rows []TChooseRow) {
	taskChoices(id) // loaded
	chosen := map[string]string{}
	for _, r := range rows {
		if r.Choice != "" {
			chosen[r.ID] = r.Choice
		}
	}
	choicesMu.Lock()
	defer choicesMu.Unlock()
	choices[id] = chosen
	if data, err := json.MarshalIndent(choices, "", "  "); err == nil {
		os.WriteFile(choicesPath(), data, 0o644) //nolint:errcheck // kept again at the next list
	}
}

// valueFixed tells whether a value of a plugin field is set where it comes from: the field
// is fixed, and no choosing task opens it (TPluginChoose.Open).
func valueFixed(f TPluginField, value string) bool {
	if !f.Fixed {
		return false
	}
	for _, p := range plugins {
		for _, t := range p.Tasks {
			if t.Choose == nil || t.Choose.Field != f.Name {
				continue
			}
			for id, c := range taskChoices(p.Name + "/" + t.Label) {
				if slices.Contains(t.Choose.Open, c) && (value == id || strings.HasPrefix(value, id+"/")) {
					return false
				}
			}
		}
	}
	return true
}

// runChoose runs a choosing task's plugin with these arguments, input on its standard
// input, and gives its standard output.
func runChoose(p TPlugin, args []string, input []byte) ([]byte, error) {
	program, args := pluginCommand(p, TPluginTask{Args: args}, "")
	ctx, cancel := context.WithTimeout(context.Background(), chooseTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, program, args...)
	cmd.Stdin = bytes.NewReader(input)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return nil, fmt.Errorf("%s: %s", p.Name, msg)
	}
	return out, nil
}

// handlePluginChoose lists a choosing task's rows (GET /api/pluginchoose?plugin=&task=), or
// saves the choices (POST, {"rows": [{"id", "choice"}]}).
func (w *TWebUI) handlePluginChoose(rw http.ResponseWriter, r *http.Request) {
	plugin, task := r.URL.Query().Get("plugin"), r.URL.Query().Get("task")
	p, t, ok := pluginTask(plugin, task)
	if !ok || t.Choose == nil {
		http.Error(rw, "no such task of choosing", http.StatusNotFound)
		return
	}
	id := p.Name + "/" + t.Label
	type list struct {
		Rows []TChooseRow `json:"rows"`
	}
	if r.Method == http.MethodPost {
		var req list
		if json.NewDecoder(http.MaxBytesReader(rw, r.Body, 4<<20)).Decode(&req) != nil {
			http.Error(rw, "not a valid request", http.StatusBadRequest)
			return
		}
		for _, row := range req.Rows {
			if row.Choice != "" && !slices.Contains(t.Choose.Choices, row.Choice) {
				http.Error(rw, fmt.Sprintf("%s: not a choice of %s", row.Choice, task), http.StatusBadRequest)
				return
			}
		}
		input, _ := json.Marshal(req)
		out, err := runChoose(p, t.Choose.Save, input)
		if err != nil {
			http.Error(rw, err.Error(), http.StatusBadGateway)
			return
		}
		keepChoices(id, req.Rows)
		fmt.Fprintf(os.Stderr, "%s  %s (web UI): %s\n", time.Now().Format(time.DateTime), id, strings.TrimSpace(string(out)))
		writeJSON(rw, map[string]string{"message": strings.TrimSpace(string(out))})
		return
	}
	out, err := runChoose(p, t.Choose.List, nil)
	if err != nil {
		http.Error(rw, err.Error(), http.StatusBadGateway)
		return
	}
	var rows list
	if err := json.Unmarshal(out, &rows); err != nil {
		http.Error(rw, p.Name+": its list is not readable: "+err.Error(), http.StatusBadGateway)
		return
	}
	keepChoices(id, rows.Rows)
	writeJSON(rw, map[string]any{"title": t.Title, "choices": t.Choose.Choices, "icons": t.Choose.Icons, "titles": t.Choose.Titles, "rows": rows.Rows})
}
