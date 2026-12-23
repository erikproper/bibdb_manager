package main

// Editing an entry in the web UI (plan step 22.3c, Erik 2026-11-24): the
// entry's pop-up has an Edit button, which opens an edit tab (its own colour)
// with the entry type, every field (the output value shown where a mapping
// changes it), the authors and editors ("A and B"), and the groups. Fields can
// be added (from those allowed for the type) and removed.
//
// Save runs the changes as one job, -edit_entry (one write session): per field
// as -set_field (an empty value removes it), per group as -add_to_group and
// -remove_from_group; so a value goes through the same normalisation, mappings
// and winner handling as bib.field. Save is refused when the entry changed
// since the form was read (another job, another tab): read it again then.

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"html/template"
	"net/http"
	"os"
	"sort"
	"strings"
)

// TEditState is an entry as the edit form shows it: stored values.
type TEditState struct {
	Type   string            `json:"type"`
	Fields map[string]string `json:"fields"` // incl. author and editor ("A and B")
	Groups []string          `json:"groups"`
}

// readEditState reads an entry's type, fields (authors and editors from the
// contributors) and groups; false when there is no such entry.
func readEditState(ro *sql.DB, key string) (TEditState, bool) {
	st := TEditState{Fields: map[string]string{}, Groups: []string{}}
	rows, err := ro.Query(`SELECT field, value FROM bib_entries WHERE entry_key = ?`, key)
	if err != nil {
		return st, false
	}
	for rows.Next() {
		var f, v string
		if rows.Scan(&f, &v) != nil {
			continue
		}
		switch f {
		case "entrytype":
			st.Type = v
		case "author", "editor":
			// from the contributors, below
		default:
			st.Fields[f] = v
		}
	}
	rows.Close()
	if st.Type == "" {
		return st, false
	}
	addEntryValueFields(ro.Query, key, st.Fields) // the multi-valued fields (entry_values.go)
	for _, role := range []string{"author", "editor"} {
		var names []string
		for _, p := range webContributors(ro, key, role) {
			names = append(names, p.Name)
		}
		if len(names) > 0 {
			st.Fields[role] = strings.Join(names, " and ")
		}
	}
	if gRows, err := ro.Query(`SELECT group_name FROM bib_groups WHERE entry_key = ? ORDER BY group_name`, key); err == nil {
		for gRows.Next() {
			var g string
			if gRows.Scan(&g) == nil {
				st.Groups = append(st.Groups, g)
			}
		}
		gRows.Close()
	}
	if a := entryAbstract(ro, key); a != "" { // in a table of its own (abstracts.go), edited as a field
		st.Fields[AbstractField] = a
	}
	return st, true
}

// webEditField is a row of the edit form.
type webEditField struct {
	Name, Value, Output string
	Long                bool // shown as a larger box
	Required            bool
	FitTypes            string // the entry types that have this field, separated by spaces
}

// editFieldOrder puts the fields in the order of a reference: people, title,
// venue, then the rest by name.
var editFieldOrder = []string{"author", "editor", "title", "booktitle", "journal", "crossref", "year", "volume", "number", "pages"}

func editFieldRank(f string) int {
	for i, g := range editFieldOrder {
		if g == f {
			return i
		}
	}
	return len(editFieldOrder)
}

// handleEditFrag serves the edit form of an entry (GET /frag/edit/<key>).
func (w *TWebUI) handleEditFrag(rw http.ResponseWriter, r *http.Request) {
	key := strings.TrimPrefix(r.URL.Path, "/"+w.token+"/frag/edit/")
	ro, err := openReadOnly()
	if err != nil {
		http.Error(rw, err.Error(), http.StatusInternalServerError)
		return
	}
	defer ro.Close()
	st, ok := readEditState(ro, key)
	if !ok {
		http.NotFound(rw, r)
		return
	}
	// The output values (mappings), from the loaded library when it is free.
	outputs := map[string]string{}
	webRenderMu.Lock()
	if libraryLock.TryRLock() {
		if serviceLibraryLevel != libraryNotLoaded && entryCache != nil {
			for f, v := range st.Fields {
				if out := Library.MapEntryFieldValue(key, f, v); out != v {
					outputs[f] = out
				}
			}
		}
		libraryLock.RUnlock()
	}
	webRenderMu.Unlock()

	var fields []webEditField
	var pluginGroups []TPluginGroups // fields shown as groups: a card of their own, not a field
	for _, g := range pluginGroupFields() {
		g.Values = splitPluginValues(st.Fields[g.Name])
		g.All, _ = pluginFieldValues(ro, g.Name)
		pluginGroups = append(pluginGroups, g)
	}
	for f, v := range st.Fields {
		if isPluginGroupField(f) {
			continue
		}
		fields = append(fields, webEditField{Name: f, Value: v, Output: outputs[f],
			Long:     len(v) > 70 || f == "author" || f == "editor" || f == "title" || f == "abstract" || f == "note",
			Required: FieldIsRequiredForEntry(st.Type, f), FitTypes: strings.Join(typesWithField(f), " ")})
	}
	sort.Slice(fields, func(i, j int) bool {
		ri, rj := editFieldRank(fields[i].Name), editFieldRank(fields[j].Name)
		if ri != rj {
			return ri < rj
		}
		return fields[i].Name < fields[j].Name
	})
	types := BibTeXAllowedEntries.Set().ElementsSorted()
	// The fields that can be added, per entry type (the page follows a change of type).
	addableByType := map[string][]string{}
	for _, t := range types {
		addableByType[t] = editAddableFields(t)
	}
	var addable []string
	for _, f := range addableByType[st.Type] {
		if _, has := st.Fields[f]; !has {
			addable = append(addable, f)
		}
	}
	addableJSON, _ := json.Marshal(addableByType)
	var allGroups []string
	if gRows, err := ro.Query(`SELECT DISTINCT group_name FROM bib_groups ORDER BY group_name`); err == nil {
		for gRows.Next() {
			var g string
			if gRows.Scan(&g) == nil {
				allGroups = append(allGroups, g)
			}
		}
		gRows.Close()
	}
	state, _ := json.Marshal(st)
	var reference template.HTML
	if refs, ok := renderReferences([]string{key}); ok {
		reference = refs[key]
	}
	w.render(rw, "edit", map[string]any{
		"Key": key, "Type": st.Type, "Types": types, "Fields": fields, "Addable": addable, "AddableByType": string(addableJSON),
		"Groups": st.Groups, "AllGroups": allGroups, "State": string(state), "Reference": reference, "PluginGroups": pluginGroups,
		"Alias": st.Fields["preferredalias"], "PDFSource": editPDFSource(ro, key),
	})
}

// typesWithField are the entry types that have this field; the edit form marks a field that
// the chosen type does not have.
func typesWithField(field string) []string {
	var types []string
	for _, t := range BibTeXAllowedEntries.Set().ElementsSorted() {
		if field == AbstractField || BibTeXAllowedEntryFields[t].Set().Contains(field) {
			types = append(types, t)
		}
	}
	return types
}

// editAddableFields are the fields an entry of entryType can be given in its edit
// tab: those allowed for the type (Erik, 2026-11-26), but for the ones a tool keeps
// itself (BibDesk, JabRef: dates, file links, owner), the
// groups (edited apart) and the entry type.
func editAddableFields(entryType string) []string {
	allowed, ok := BibTeXAllowedEntryFields[entryType]
	if !ok {
		return nil
	}
	var out []string
	for _, f := range allowed.Set().ElementsSorted() {
		switch {
		case strings.HasPrefix(f, "bdsk-"):
		case f == LocalURLField, f == JabrefFileField, f == EntryTypeField,
			f == "date-added", f == "date-modified", f == "owner", f == "creationdate", f == "modificationdate", f == "groups":
		case isPluginGroupField(f): // a card of its own, as groups
		default:
			out = append(out, f)
		}
	}
	return out
}

// editPDFSource is where key's PDF can be downloaded when it has none (step 25),
// for the edit tab's Download PDF; "" otherwise.
func editPDFSource(ro *sql.DB, key string) string {
	if _, err := os.Stat(entryPDFPath(key)); err == nil {
		return ""
	}
	return webPDFSource(ro, key)
}

// preferredAliasProblem says why key cannot get alias as its preferred alias: it breaks the
// rules, or stands for another entry already; "" when it can. One of its own former aliases
// is fine.
func preferredAliasProblem(ro *sql.DB, key, alias string) string {
	if !validPreferredKeyAlias.MatchString(alias) {
		return fmt.Sprintf("%q is not a preferred alias: it is a name, a year and a word, in lower case without accents or spaces, e.g. proper2018enterprise.", alias)
	}
	for _, query := range []string{
		`SELECT entry_key FROM bib_entries WHERE field = '` + PreferredAliasField + `' AND value = ? AND entry_key != ?`,
		`SELECT COALESCE((SELECT o.key FROM old_keys o WHERE o.alias = a.key), a.key) AS now FROM key_aliases a WHERE a.alias = ? AND now != ?`,
		`SELECT key FROM old_keys WHERE alias = ? AND key != ?`,
	} {
		var other string
		if ro.QueryRow(query, alias, key).Scan(&other) == nil && other != "" {
			return fmt.Sprintf("%s is already in use for entry %s.", alias, other)
		}
	}
	return ""
}

// handleEditSave saves an edit tab (POST /api/edit/<key>, JSON {orig, new}):
// refused (409) when the entry no longer has the values the form was read
// with; otherwise the changes run as jobs, and the answer (when they are done)
// gives their output.
func (w *TWebUI) handleEditSave(rw http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(rw, "not allowed", http.StatusMethodNotAllowed)
		return
	}
	key := strings.TrimPrefix(r.URL.Path, "/"+w.token+"/api/edit/")
	var req struct {
		Orig TEditState `json:"orig"`
		New  TEditState `json:"new"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(rw, r.Body, 1<<20)).Decode(&req); err != nil {
		http.Error(rw, "not a valid request", http.StatusBadRequest)
		return
	}
	ro, err := openReadOnly()
	if err != nil {
		http.Error(rw, err.Error(), http.StatusInternalServerError)
		return
	}
	current, ok := readEditState(ro, key)
	aliasProblem := ""
	if alias := strings.TrimSpace(req.New.Fields[PreferredAliasField]); alias != "" && alias != req.Orig.Fields[PreferredAliasField] {
		aliasProblem = preferredAliasProblem(ro, key, alias)
	}
	ro.Close()
	if !ok {
		http.NotFound(rw, r)
		return
	}
	if !sameEditState(current, req.Orig) {
		http.Error(rw, "The entry changed since this form was read (another job or tab). Reload the form; your changes are not saved.", http.StatusConflict)
		return
	}
	if aliasProblem != "" {
		http.Error(rw, "Not saved: "+aliasProblem, http.StatusConflict)
		return
	}
	cmds := editCommands(key, req.Orig, req.New)
	if len(cmds) == 0 {
		writeJSON(rw, map[string]any{"ok": true, "message": "Nothing changed."})
		return
	}
	n := editChanges(req.Orig, req.New)
	cwd, _ := os.Getwd()
	v := &TWebSave{cmds: cmds, dir: cwd, out: &collectSink{},
		check: func() string { // a queued save: the entry may have changed while it waited
			ro, err := openReadOnly()
			if err != nil {
				return "Not saved: " + err.Error()
			}
			defer ro.Close()
			now, ok := readEditState(ro, key)
			if !ok {
				return fmt.Sprintf("Not saved: %s is gone (merged or deleted) while the save waited. The changes were: %s",
					key, strings.Join(cmds[0], " "))
			}
			if changed := editFieldsChanged(now, req.Orig, cmds[0]); len(changed) > 0 {
				return fmt.Sprintf("Not saved: %s changed while the save waited (another job or tab), in %s. The changes were: %s",
					key, strings.Join(changed, ", "), strings.Join(cmds[0], " "))
			}
			return ""
		},
		outcome: func(codes []int) (bool, string) {
			if len(codes) == len(cmds) && codes[len(codes)-1] == 0 {
				return true, fmt.Sprintf("Saved: %d change%s.", n, map[bool]string{true: "", false: "s"}[n == 1])
			}
			if len(codes) == 0 {
				return false, "Not saved."
			}
			return false, fmt.Sprintf("Not all saved: %s ended with code %d.", strings.Join(cmds[len(codes)-1], " "), codes[len(codes)-1])
		}}
	w.answerSave(rw, v)
}

// sameEditState compares what the form was read with to what is stored now.
// editFieldsChanged lists the fields an edit sets whose stored value is no longer the one
// the form was read with (Erik, 2026-12-11: an entry type change waiting behind an update
// of all DBLP entries was refused because the update changed other fields of the entry).
// A field already holding the new value is no conflict.
func editFieldsChanged(now, orig TEditState, cmd []string) []string {
	var edit TEntryEdit
	if len(cmd) < 3 || json.Unmarshal([]byte(cmd[2]), &edit) != nil {
		if sameEditState(now, orig) {
			return nil
		}
		return []string{"the entry"}
	}
	var changed []string
	for f, v := range edit.Set {
		was, is := orig.Fields[f], now.Fields[f]
		if f == "entrytype" {
			was, is = orig.Type, now.Type
		}
		if is != was && is != v {
			changed = append(changed, f)
		}
	}
	sort.Strings(changed)
	return changed
}

func sameEditState(a, b TEditState) bool {
	if a.Type != b.Type || len(a.Fields) != len(b.Fields) || strings.Join(a.Groups, "\n") != strings.Join(b.Groups, "\n") {
		return false
	}
	for f, v := range a.Fields {
		if b.Fields[f] != v {
			return false
		}
	}
	return true
}

// editCommands are the command lines that turn orig into new: one
// -edit_entry, all changes in one write session (none when nothing changed).
func editCommands(key string, orig, new TEditState) [][]string {
	edit := TEntryEdit{Set: map[string]string{}}
	if t := strings.TrimSpace(new.Type); t != "" && t != orig.Type {
		edit.Set["entrytype"] = t
	}
	for f, v := range orig.Fields {
		if _, kept := new.Fields[f]; !kept && v != "" {
			edit.Set[f] = ""
		}
	}
	for f, v := range new.Fields {
		v = strings.TrimSpace(v)
		if f == "" || strings.ContainsAny(f, " \t") || v == orig.Fields[f] {
			continue
		}
		edit.Set[f] = v
	}
	groups := map[string]bool{}
	for _, g := range new.Groups {
		if g = strings.TrimSpace(g); g != "" {
			groups[g] = true
		}
	}
	had := map[string]bool{}
	for _, g := range orig.Groups {
		had[g] = true
		if !groups[g] {
			edit.Leave = append(edit.Leave, g)
		}
	}
	for g := range groups {
		if !had[g] {
			edit.Join = append(edit.Join, g)
		}
	}
	sort.Strings(edit.Join)
	if len(edit.Set) == 0 && len(edit.Join) == 0 && len(edit.Leave) == 0 {
		return nil
	}
	data, _ := json.Marshal(edit)
	return [][]string{{"-edit_entry", key, string(data)}}
}

// editChanges counts the changes of an edit (for the message).
func editChanges(orig, new TEditState) int {
	cmds := editCommands("", orig, new)
	if len(cmds) == 0 {
		return 0
	}
	var edit TEntryEdit
	json.Unmarshal([]byte(cmds[0][2]), &edit) //nolint:errcheck
	return len(edit.Set) + len(edit.Join) + len(edit.Leave)
}

// ---- editing an author (a contributor) ----

// handleEditAuthorFrag serves the edit form of a contributor (GET
// /frag/editauthor/<id>): the stored name (a change keeps the old one as a
// name form), an ORCID to add, and what is known (ORCIDs, DBLP, name forms).
func (w *TWebUI) handleEditAuthorFrag(rw http.ResponseWriter, r *http.Request) {
	id := strings.TrimPrefix(r.URL.Path, "/"+w.token+"/frag/editauthor/")
	ro, err := openReadOnly()
	if err != nil {
		http.Error(rw, err.Error(), http.StatusInternalServerError)
		return
	}
	defer ro.Close()
	var canonical string
	if ro.QueryRow(`SELECT canonical_id FROM contributor_id_oldies WHERE absorbed_id = ?`, id).Scan(&canonical) == nil {
		id = canonical
	}
	var name string
	var dblpKey sql.NullString
	if ro.QueryRow(`SELECT name, dblp_key FROM contributors WHERE id = ?`, id).Scan(&name, &dblpKey) != nil {
		http.NotFound(rw, r)
		return
	}
	list := func(query string, args ...any) []string {
		var out []string
		if rows, err := ro.Query(query, args...); err == nil {
			for rows.Next() {
				var v string
				if rows.Scan(&v) == nil {
					out = append(out, v)
				}
			}
			rows.Close()
		}
		return out
	}
	var entries int
	ro.QueryRow(`SELECT COUNT(DISTINCT entry_key) FROM contributor_roles WHERE contributor_id = ?`, id).Scan(&entries) //nolint:errcheck
	w.render(rw, "editauthor", map[string]any{
		"ID": id, "Name": name, "Entries": entries,
		"ORCIDs": list(`SELECT orcid FROM contributor_orcids WHERE contributor_id = ? ORDER BY is_canonical DESC, orcid`, id),
		"Forms":  list(`SELECT name FROM contributor_names WHERE id = ? AND name != ? ORDER BY name`, id, name),
		"DBLP":   strings.TrimPrefix(dblpKey.String, "homepages/"),
	})
}

// handleEditAuthorSave saves an author edit tab (POST /api/editauthor/<id>,
// JSON {origName, name, orcid}): refused when the name changed meanwhile; the
// changes run as jobs (-rename_contributor, -assign_orcid) in one go.
func (w *TWebUI) handleEditAuthorSave(rw http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(rw, "not allowed", http.StatusMethodNotAllowed)
		return
	}
	id := strings.TrimPrefix(r.URL.Path, "/"+w.token+"/api/editauthor/")
	var req struct {
		OrigName string `json:"origName"`
		Name     string `json:"name"`
		ORCID    string `json:"orcid"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(rw, r.Body, 1<<16)).Decode(&req); err != nil {
		http.Error(rw, "not a valid request", http.StatusBadRequest)
		return
	}
	ro, err := openReadOnly()
	if err != nil {
		http.Error(rw, err.Error(), http.StatusInternalServerError)
		return
	}
	var current, other string
	found := ro.QueryRow(`SELECT name FROM contributors WHERE id = ?`, id).Scan(&current) == nil
	if name := strings.TrimSpace(req.Name); name != "" && name != current {
		ro.QueryRow(`SELECT id FROM contributors WHERE name = ? AND id != ?`, name, id).Scan(&other) //nolint:errcheck
	}
	ro.Close()
	if other != "" {
		http.Error(rw, fmt.Sprintf("%q is the name of another contributor (%s). To make them one, merge them: Mark for merge, %s and %s", strings.TrimSpace(req.Name), other, id, other), http.StatusConflict)
		return
	}
	if !found {
		http.NotFound(rw, r)
		return
	}
	if current != req.OrigName {
		http.Error(rw, "The contributor changed since this form was read. Reload the form; your changes are not saved.", http.StatusConflict)
		return
	}
	var cmds [][]string
	if name := strings.TrimSpace(req.Name); name != "" && name != current {
		cmds = append(cmds, []string{"-rename_contributor", id, name})
	}
	if orcid := strings.TrimSpace(req.ORCID); orcid != "" {
		cmds = append(cmds, []string{"-assign_orcid", id, orcid})
	}
	if len(cmds) == 0 {
		writeJSON(rw, map[string]any{"ok": true, "message": "Nothing changed."})
		return
	}
	cwd, _ := os.Getwd()
	origName := req.OrigName
	v := &TWebSave{cmds: cmds, dir: cwd, out: &collectSink{},
		check: func() string {
			ro, err := openReadOnly()
			if err != nil {
				return "Not saved: " + err.Error()
			}
			defer ro.Close()
			var now string
			if ro.QueryRow(`SELECT name FROM contributors WHERE id = ?`, id).Scan(&now) != nil || now != origName {
				return fmt.Sprintf("Not saved: contributor %s changed while the save waited (another job or tab).", id)
			}
			return ""
		},
		outcome: func(codes []int) (bool, string) {
			if len(codes) == len(cmds) && codes[len(codes)-1] == 0 {
				return true, "Saved."
			}
			if len(codes) == 0 {
				return false, "Not saved."
			}
			return false, fmt.Sprintf("Not all saved: %s ended with code %d.", strings.Join(cmds[len(codes)-1], " "), codes[len(codes)-1])
		}}
	w.answerSave(rw, v)
}

// ---- merging entries or authors (marked in the web UI, compared in the Merge tab) ----

// handleCompare answers the marked items side by side (GET /api/compare?kind=entries|authors&keys=a,b,…):
// for entries their type, fields (authors and editors from the contributors) and
// groups; for authors their name, ORCIDs, DBLP key, name forms and entry count.
func (w *TWebUI) handleCompare(rw http.ResponseWriter, r *http.Request) {
	kind := r.URL.Query().Get("kind")
	keys := strings.Split(r.URL.Query().Get("keys"), ",")
	ro, err := openReadOnly()
	if err != nil {
		http.Error(rw, err.Error(), http.StatusInternalServerError)
		return
	}
	defer ro.Close()
	type item struct {
		Key    string            `json:"key"`
		Fields map[string]string `json:"fields"`
		Found  bool              `json:"found"`
	}
	out := []item{}
	for _, k := range keys {
		k = strings.TrimSpace(k)
		if k == "" {
			continue
		}
		it := item{Key: k, Fields: map[string]string{}}
		if kind == "authors" {
			var name string
			var orcid, dblpKey sql.NullString
			if ro.QueryRow(`SELECT name, orcid, dblp_key FROM contributors WHERE id = ?`, k).Scan(&name, &orcid, &dblpKey) == nil {
				it.Found = true
				it.Fields["name"] = name
				var orcids, forms []string
				if rows, err := ro.Query(`SELECT orcid FROM contributor_orcids WHERE contributor_id = ? ORDER BY is_canonical DESC, orcid`, k); err == nil {
					for rows.Next() {
						var v string
						if rows.Scan(&v) == nil {
							orcids = append(orcids, v)
						}
					}
					rows.Close()
				}
				if len(orcids) == 0 && orcid.String != "" {
					orcids = []string{orcid.String}
				}
				if rows, err := ro.Query(`SELECT name FROM contributor_names WHERE id = ? AND name != ? ORDER BY name`, k, name); err == nil {
					for rows.Next() {
						var v string
						if rows.Scan(&v) == nil {
							forms = append(forms, v)
						}
					}
					rows.Close()
				}
				var n int
				ro.QueryRow(`SELECT COUNT(DISTINCT entry_key) FROM contributor_roles WHERE contributor_id = ?`, k).Scan(&n) //nolint:errcheck
				it.Fields["orcid"] = strings.Join(orcids, ", ")
				it.Fields["dblp"] = strings.TrimPrefix(dblpKey.String, "homepages/")
				it.Fields["name forms"] = strings.Join(forms, "; ")
				it.Fields["entries"] = fmt.Sprint(n)
			}
		} else if st, ok := readEditState(ro, k); ok {
			it.Found = true
			it.Fields = st.Fields
			delete(it.Fields, AbstractField) // no abstracts in a comparison (Erik, 2026-11-30)
			it.Fields["entrytype"] = st.Type
			if len(st.Groups) > 0 {
				it.Fields["groups"] = strings.Join(st.Groups, ", ")
			}
		}
		out = append(out, it)
	}
	writeJSON(rw, out)
}

// handleMerge starts the merge of the marked items into the one kept (POST
// /api/merge {kind, keys, target}), as a job of the Actions tab: -merge_entries
// or -merge_contributors, whose questions (field challenges) come up there.
func (w *TWebUI) handleMerge(rw http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(rw, "not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		Kind    string            `json:"kind"`
		Keys    []string          `json:"keys"`
		Target  string            `json:"target"`
		Choices map[string]string `json:"choices"` // entries: field → the value chosen where they differ
	}
	if err := json.NewDecoder(http.MaxBytesReader(rw, r.Body, 1<<16)).Decode(&req); err != nil {
		http.Error(rw, "not a valid request", http.StatusBadRequest)
		return
	}
	var from []string
	for _, k := range req.Keys {
		if k != "" && k != req.Target {
			from = append(from, k)
		}
	}
	if len(from) == 0 || req.Target == "" {
		http.Error(rw, "choose the one to keep and at least one other", http.StatusBadRequest)
		return
	}
	if req.Kind != "authors" {
		if msg := mergeKeysMoved(append([]string{req.Target}, from...)); msg != "" {
			http.Error(rw, msg, http.StatusConflict)
			return
		}
	}
	cmd, title := "-merge_entries", "Merge entries"
	if req.Kind == "authors" {
		cmd, title = "-merge_contributors", "Merge contributors"
	}
	args := append(append([]string{cmd}, from...), req.Target)
	// The values chosen where the entries differ are set first, on the one kept and on
	// the others (but the preferred alias: two entries cannot share one), so the merge
	// finds nothing left to ask about.
	var cmds, aliasCmds [][]string // the DOI aliases after the edits (the DOI gone from the other entry)
	if req.Kind != "authors" && len(req.Choices) > 0 {
		ro, err := openReadOnly()
		if err == nil {
			for _, k := range append([]string{req.Target}, from...) {
				st, ok := readEditState(ro, k)
				if !ok {
					continue
				}
				edit := TEntryEdit{Set: map[string]string{}}
				for f, v := range req.Choices {
					v = strings.TrimSpace(v)
					cur := st.Fields[f]
					if f == EntryTypeField {
						cur = st.Type
					}
					if v == "" || cur == v {
						continue
					}
					if k != req.Target {
						// The fields that identify an entry go to the one kept only: two
						// entries with one DBLP key or DOI are taken as one by the checks
						// (merged on their own, the older kept). The others lose a
						// differing DBLP key; a differing DOI becomes a DOI alias of the one
						// kept; their preferred alias is left to the merge (its question).
						switch f {
						case PreferredAliasField:
							continue
						case DBLPField:
							edit.Set[f] = ""
							continue
						case "doi":
							aliasCmds = append(aliasCmds, []string{"-add_doi_alias", cur, req.Target})
							edit.Set[f] = ""
							continue
						}
						if cur == "" {
							continue
						}
					}
					edit.Set[f] = v
				}
				if len(edit.Set) > 0 {
					data, _ := json.Marshal(edit)
					cmds = append(cmds, []string{"-edit_entry", k, string(data)})
				}
			}
			ro.Close()
		}
	}
	cmds = append(append(cmds, aliasCmds...), args)
	if err := w.service.runActionsJob(title, cmds, false, nil); err != nil {
		http.Error(rw, err.Error(), http.StatusConflict)
		return
	}
	rw.WriteHeader(http.StatusAccepted)
}

// mergeKeysMoved tells, when one of the keys to merge is no longer an entry of its
// own (merged into another since the list was made), which entry it is now: the
// merge would take that entry along, unseen (Erik, 2026-12-13: an old key of
// another book, merged into it by a harvest an hour earlier). "" when all are entries.
func mergeKeysMoved(keys []string) string {
	ro, err := openReadOnly()
	if err != nil {
		return ""
	}
	defer ro.Close()
	var moved []string
	for _, k := range keys {
		var n int
		if ro.QueryRow(`SELECT COUNT(*) FROM bib_entries WHERE entry_key = ? AND field = 'entrytype'`, k).Scan(&n) == nil && n > 0 {
			continue
		}
		var now, title string
		if ro.QueryRow(`SELECT key FROM old_keys WHERE alias = ?`, k).Scan(&now) != nil || now == "" {
			moved = append(moved, k+" is no longer in the library")
			continue
		}
		ro.QueryRow(`SELECT value FROM bib_entries WHERE entry_key = ? AND field = 'title'`, now).Scan(&title) //nolint:errcheck
		moved = append(moved, fmt.Sprintf("%s was merged into %s (%s)", k, now, title))
	}
	if len(moved) == 0 {
		return ""
	}
	return "Not merged: " + strings.Join(moved, "; ") + ". Reload the list and choose again."
}

// resolveKeyForUI finds the entry a key typed on a command line stands for: an
// entry key, an old key, a preferred alias, a key alias, or a local key of the
// folder's .keys files (dir). "" when none.
func resolveKeyForUI(raw, dir string) string {
	ro, err := openReadOnly()
	if err != nil {
		return ""
	}
	defer ro.Close()
	try := func(k string) string {
		var n int
		if ro.QueryRow(`SELECT COUNT(*) FROM bib_entries WHERE entry_key = ? AND field = 'entrytype'`, k).Scan(&n) == nil && n > 0 {
			return k
		}
		var key string
		for _, q := range []string{
			`SELECT key FROM old_keys WHERE alias = ?`,
			`SELECT entry_key FROM bib_entries WHERE field = 'preferredalias' AND value = ?`,
			`SELECT key FROM key_aliases WHERE alias = ?`,
		} {
			if ro.QueryRow(q, k).Scan(&key) == nil && key != "" {
				return key
			}
		}
		return ""
	}
	if k := try(strings.TrimSpace(raw)); k != "" {
		return k
	}
	if canonical := lookupLocalKey(dir, strings.TrimSpace(raw)); canonical != "" {
		return try(canonical)
	}
	return ""
}
