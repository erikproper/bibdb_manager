/*
 *
 * Module:    bibdb_manager
 * Component:
 * - web UI
 *   - web_groups
 *
 * The Groups tab (Erik, 2026-12-01): it lists the groups; a group chosen there gets a tab
 * of its own, a Search list as a Select tab is, with a "member" tick per entry instead of
 * the selection tick. A tick (or a shift-click over a range of rows) adds the entries to
 * the group or takes them out, through the save queue (-group_members); "Members" shows
 * only the members. Membership is read from bib_groups on each page, so a change shows
 * once it is saved, before the search index is rebuilt.
 *
 * "Move/add to group" in the search tabs (Erik, 2026-12-16): the ticked entries gather in the
 * tray, and go into a group, out of one, or both in one save: a move, e.g. from hu-add to
 * hu-done.
 *
 * Creator: Henderik A. Proper (e.proper@acm.org), Luxembourg, in collaboration with Claude.ai
 *
 * Version of: 01.12.2026
 *
 */

package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync/atomic"
)

// groupMembersVersion counts the saved membership changes (the index's cache key).
var groupMembersVersion atomic.Int64

// TGroupMembers is -group_members' argument.
type TGroupMembers struct {
	Group  string   `json:"group"`
	Add    []string `json:"add,omitempty"`
	Remove []string `json:"remove,omitempty"`
	From   string   `json:"from,omitempty"` // a move: what is added to Group is taken out of this one
}

// groupMemberSet is the members of group, from the database ("": none).
func groupMemberSet(group string) map[string]bool {
	set := map[string]bool{}
	if group == "" {
		return set
	}
	ro, err := openReadOnly()
	if err != nil {
		return set
	}
	defer ro.Close()
	query, args := `SELECT entry_key FROM bib_groups WHERE group_name = ?`, []any{group}
	if field, value, ok := pluginGroupOf(group); ok { // a plugin's field shown as groups
		query, args = `SELECT entry_key FROM entry_values WHERE field = ? AND value = ?`, []any{field, value}
	}
	rows, err := ro.Query(query, args...)
	if err != nil {
		return set
	}
	defer rows.Close()
	for rows.Next() {
		var k string
		if rows.Scan(&k) == nil {
			set[k] = true
		}
	}
	return set
}

// pluginGroupOf tells whether a group tab's name is a value of a plugin's field shown as
// groups ("<field>=<value>", e.g. zotero_collections=Foundations of Domain Modeling/Own
// papers; Erik, 2026-12-24: a Zotero collection opens as a group's tab), and which.
func pluginGroupOf(group string) (field, value string, ok bool) {
	field, value, ok = strings.Cut(group, "=")
	f, known := pluginField(field)
	return field, value, ok && value != "" && known && f.IsCollection()
}

// handleGroups lists the groups with their sizes (GET /api/groups).
func (w *TWebUI) handleGroups(rw http.ResponseWriter, _ *http.Request) {
	type tGroup struct {
		Name string `json:"name"`
		N    int    `json:"n"`
	}
	out := []tGroup{}
	ro, err := openReadOnly()
	if err != nil {
		http.Error(rw, err.Error(), http.StatusInternalServerError)
		return
	}
	defer ro.Close()
	rows, err := ro.Query(`SELECT group_name, COUNT(*) FROM bib_groups GROUP BY group_name ORDER BY group_name COLLATE NOCASE`)
	if err == nil {
		for rows.Next() {
			var g tGroup
			if rows.Scan(&g.Name, &g.N) == nil {
				out = append(out, g)
			}
		}
		rows.Close()
	}
	writeJSON(rw, out)
}

// handleGroupMembers adds entries to a group or takes them out (POST /api/group/<name>
// {add, remove}), through the save queue.
func (w *TWebUI) handleGroupMembers(rw http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(rw, "not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req TGroupMembers
	if json.NewDecoder(http.MaxBytesReader(rw, r.Body, 4<<20)).Decode(&req) != nil {
		http.Error(rw, "not a valid request", http.StatusBadRequest)
		return
	}
	req.Group = strings.TrimSpace(strings.TrimPrefix(r.URL.Path, "/"+w.token+"/api/group/"))
	req.From = strings.TrimSpace(req.From)
	if field, value, ok := pluginGroupOf(req.Group); ok { // a plugin's collection: its field's value
		f, _ := pluginField(field)
		if valueFixed(f, value) || req.From != "" {
			http.Error(rw, "this collection's members are set where it comes from, not here", http.StatusBadRequest)
			return
		}
		var cmds [][]string
		for _, k := range req.Add {
			cmds = append(cmds, []string{"-change_value", k, field, "+" + value})
		}
		for _, k := range req.Remove {
			cmds = append(cmds, []string{"-change_value", k, field, "-" + value})
		}
		cwd, _ := os.Getwd()
		what := strings.Replace(req.String(), req.Group, f.Label+" "+value, 1)
		w.answerSave(rw, &TWebSave{cmds: cmds, dir: cwd, out: &collectSink{}, outcome: func(codes []int) (bool, string) {
			groupMembersVersion.Add(1)
			for _, c := range codes {
				if c != 0 {
					return false, "Not saved (" + what + "): see the Activity tab."
				}
			}
			return true, "Saved: " + what + "."
		}})
		return
	}
	switch {
	case req.Group == "" || len(req.Add)+len(req.Remove) == 0:
		http.Error(rw, "give the group and the entries", http.StatusBadRequest)
		return
	case req.From == req.Group:
		http.Error(rw, "the two groups are the same", http.StatusBadRequest)
		return
	}
	data, _ := json.Marshal(req)
	cwd, _ := os.Getwd()
	what := req.String()
	v := &TWebSave{cmds: [][]string{{"-group_members", string(data)}}, dir: cwd, out: &collectSink{},
		outcome: func(codes []int) (bool, string) {
			groupMembersVersion.Add(1)
			if len(codes) == 1 && codes[0] == 0 {
				return true, "Saved: " + what + "."
			}
			return false, "Not saved (" + what + "): see the Activity tab."
		}}
	w.answerSave(rw, v)
}

// String says what is asked, in short (the Activity tab, and the page's messages).
func (m TGroupMembers) String() string {
	switch {
	case m.From != "":
		return fmt.Sprintf("%d from %s to %s", len(m.Add), m.From, m.Group)
	case len(m.Remove) == 0:
		return fmt.Sprintf("%d added to %s", len(m.Add), m.Group)
	case len(m.Add) == 0:
		return fmt.Sprintf("%d taken out of %s", len(m.Remove), m.Group)
	}
	return fmt.Sprintf("%d added to, %d taken out of %s", len(m.Add), len(m.Remove), m.Group)
}

// handleGroupsOf counts per group how many of these entries are in it (POST /api/groupsof
// with the keys, a JSON list: there may be many).
func (w *TWebUI) handleGroupsOf(rw http.ResponseWriter, r *http.Request) {
	var keys []string
	if r.Method != http.MethodPost || json.NewDecoder(http.MaxBytesReader(rw, r.Body, 4<<20)).Decode(&keys) != nil {
		http.Error(rw, "not a valid request", http.StatusBadRequest)
		return
	}
	counts := map[string]int{}
	ro, err := openReadOnly()
	if err != nil {
		http.Error(rw, err.Error(), http.StatusInternalServerError)
		return
	}
	defer ro.Close()
	asked := map[string]bool{}
	for _, k := range keys {
		asked[k] = true
	}
	rows, err := ro.Query(`SELECT group_name, entry_key FROM bib_groups`)
	if err != nil {
		http.Error(rw, err.Error(), http.StatusInternalServerError)
		return
	}
	defer rows.Close()
	for rows.Next() {
		var g, k string
		if rows.Scan(&g, &k) == nil && asked[k] {
			counts[g]++
		}
	}
	writeJSON(rw, counts)
}

// doGroupMembers is -group_members <json {group, add, remove, from}>: entries into a group
// and out of it, or from one group to another, in one write session.
func doGroupMembers(args []string) {
	var req TGroupMembers
	if err := json.Unmarshal([]byte(args[0]), &req); err != nil || req.Group == "" {
		messagef("group_members: not a valid request\n")
		endRun(1)
	}
	if !openLibraryToUpdate() {
		return
	}
	added, removed := changeGroupMembers(req)
	bibEntriesModified = true
	if req.From != "" {
		resultf("Group %s: %d added, %d of them taken out of %s\n", req.Group, added, removed, req.From)
		return
	}
	resultf("Group %s: %d added, %d taken out\n", req.Group, added, removed)
}

// changeGroupMembers makes the change in the open library, and counts. An entry leaves the
// group it is moved from only once it is in the other.
func changeGroupMembers(req TGroupMembers) (added, removed int) {
	takeOut := func(group, key string) {
		members := Library.GroupEntries[group]
		was := members.Contains(key)
		if err := removeBibGroupEntry(group, key); err != nil {
			messagef("Could not remove %s from group %s: %s\n", key, group, err)
			return
		}
		Library.GroupEntries.DeleteValueFromStringSetMap(group, key)
		if was {
			removed++
		}
	}
	for _, k := range req.Add {
		key := resolveUserKey(k)
		if !Library.EntryExists(key) {
			messagef("group_members: no entry %s\n", k)
			continue
		}
		if err := addBibGroupEntry(req.Group, key); err != nil {
			messagef("Could not add %s to group %s: %s\n", key, req.Group, err)
			continue
		}
		Library.GroupEntries.AddValueToStringSetMap(req.Group, key)
		added++
		if req.From != "" && req.From != req.Group {
			takeOut(req.From, key)
		}
	}
	for _, k := range req.Remove {
		takeOut(req.Group, resolveUserKey(k))
	}
	return added, removed
}

// handleGroupDelete deletes a group (POST /api/groupdelete?group=…: -delete_group, through
// the save queue), after showing what goes (GET: its members, and the changes in the
// rules; script_group_delete.go).
func (w *TWebUI) handleGroupDelete(rw http.ResponseWriter, r *http.Request) {
	group := strings.TrimSpace(r.FormValue("group"))
	if group == "" {
		http.Error(rw, "give the group", http.StatusBadRequest)
		return
	}
	if r.Method == http.MethodPost {
		cwd, _ := os.Getwd()
		v := &TWebSave{cmds: [][]string{{"-delete_group", group}}, dir: cwd, out: &collectSink{},
			outcome: func(codes []int) (bool, string) {
				groupMembersVersion.Add(1)
				if len(codes) == 1 && codes[0] == 0 {
					return true, "Group " + group + " deleted (see the Activity tab for the changes in the rules)."
				}
				return false, "Group " + group + " not deleted: see the Activity tab."
			}}
		w.answerSave(rw, v)
		return
	}
	out := map[string]any{"group": group, "members": 0, "changes": []string{}}
	if ro, err := openReadOnly(); err == nil {
		var n int
		ro.QueryRow(`SELECT COUNT(*) FROM bib_groups WHERE group_name = ?`, group).Scan(&n) //nolint:errcheck
		out["members"] = n
		ro.Close()
	}
	if data, err := os.ReadFile(libraryBase() + ScriptFilePath); err == nil {
		if _, changes, err := scriptWithoutGroup(string(data), group); err != nil {
			out["error"] = err.Error()
		} else if changes != nil {
			out["changes"] = changes
		}
	}
	writeJSON(rw, out)
}

// webGroupNames are the library's groups but those in skip (an entry's own), for the
// entry pop-up's "add to a group" field.
func webGroupNames(ro *sql.DB, skip []string) []string {
	var out []string
	rows, err := ro.Query(`SELECT DISTINCT group_name FROM bib_groups ORDER BY group_name COLLATE NOCASE`)
	if err != nil {
		return nil
	}
	defer rows.Close()
	for rows.Next() {
		var g string
		if rows.Scan(&g) == nil && !slices.Contains(skip, g) {
			out = append(out, g)
		}
	}
	return out
}
