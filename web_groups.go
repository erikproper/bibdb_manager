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
	rows, err := ro.Query(`SELECT entry_key FROM bib_groups WHERE group_name = ?`, group)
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
	if req.Group == "" || len(req.Add)+len(req.Remove) == 0 {
		http.Error(rw, "give the group and the entries", http.StatusBadRequest)
		return
	}
	data, _ := json.Marshal(req)
	cwd, _ := os.Getwd()
	what := fmt.Sprintf("%d added to, %d taken out of %s", len(req.Add), len(req.Remove), req.Group)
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

// doGroupMembers is -group_members <json {group, add, remove}>: entries into a group and
// out of it, in one write session.
func doGroupMembers(args []string) {
	var req TGroupMembers
	if err := json.Unmarshal([]byte(args[0]), &req); err != nil || req.Group == "" {
		messagef("group_members: not a valid request\n")
		endRun(1)
	}
	if !openLibraryToUpdate() {
		return
	}
	added, removed := 0, 0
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
	}
	for _, k := range req.Remove {
		key := resolveUserKey(k)
		if err := removeBibGroupEntry(req.Group, key); err != nil {
			messagef("Could not remove %s from group %s: %s\n", key, req.Group, err)
			continue
		}
		Library.GroupEntries.DeleteValueFromStringSetMap(req.Group, key)
		removed++
	}
	bibEntriesModified = true
	resultf("Group %s: %d added, %d taken out\n", req.Group, added, removed)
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
