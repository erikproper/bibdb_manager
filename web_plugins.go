/*
 *
 * Module:    bibdb_manager
 * Component:
 * - web UI
 *   - web_plugins
 *
 * The Plugins tab (Erik, 2026-12-23): per plugin, its fields with "lists" (reposiTUm's
 * status: add, submitted, done), and per choice the entries that have it, as the to-do lists
 * that were groups before (ARCHITECTURE §14.11). The Groups tab is for real groups.
 *
 * Creator: Henderik A. Proper (e.proper@acm.org), Luxembourg, in collaboration with Claude.ai
 *
 */

package main

import (
	"database/sql"
	"fmt"
	"html"
	"net/http"
	"slices"
	"strings"
)

// pluginListOpen is up to how many entries a value's list is shown open.
const pluginListOpen = 25

// handlePluginsFrag is the Plugins tab (GET /frag/plugins).
func (w *TWebUI) handlePluginsFrag(rw http.ResponseWriter, _ *http.Request) {
	ro, err := openReadOnly()
	if err != nil {
		http.Error(rw, err.Error(), http.StatusInternalServerError)
		return
	}
	defer ro.Close()
	rw.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprint(rw, pluginsFrag(ro))
}

// pluginsFrag is the Plugins tab's HTML.
func pluginsFrag(ro *sql.DB) string {
	var b strings.Builder
	shown := false
	for _, p := range plugins {
		var lists strings.Builder
		for _, f := range p.Fields {
			values := f.Values
			if f.Groups { // shown as groups: a list per value the library has
				values, _ = pluginFieldValues(ro, f.Name)
			}
			if !(f.Lists || f.Groups) || len(values) == 0 {
				continue
			}
			for _, v := range values {
				keys := entriesWithValue(ro, f.Name, v)
				fmt.Fprintf(&lists, `<details data-plfield="%s" data-plvalue="%s"%s><summary><b>%s: %s</b> <span class="muted">(%d)</span></summary>`,
					html.EscapeString(f.Name), html.EscapeString(v),
					map[bool]string{true: " open", false: ""}[len(keys) > 0 && len(keys) <= pluginListOpen && !f.Groups],
					html.EscapeString(f.Label), html.EscapeString(v), len(keys))
				if len(keys) > 0 {
					lists.WriteString(`<table class="list">`)
					for _, k := range keys {
						title, year := entryTitleYear(ro, k)
						fmt.Fprintf(&lists, `<tr><td><a href="#" data-entry="%s">%s</a></td><td>%s</td><td class="muted">%s</td></tr>`,
							html.EscapeString(k), html.EscapeString(k), html.EscapeString(title), html.EscapeString(year))
					}
					lists.WriteString(`</table>`)
				}
				lists.WriteString(`</details>`)
			}
		}
		if lists.Len() == 0 {
			continue
		}
		shown = true
		fmt.Fprintf(&b, `<div class="card"><h2>%s</h2>%s</div>`, html.EscapeString(p.Name), lists.String())
	}
	if !shown {
		return `<div class="card"><p class="muted">No plugin has a field with lists in the settings.</p></div>`
	}
	return b.String()
}

// handlePluginGroups lists the plugin fields whose values are collections, each with its
// values (its choices first) and how many entries have each (GET /api/plugingroups): the
// Collections tab's frames of plugins.
func (w *TWebUI) handlePluginGroups(rw http.ResponseWriter, _ *http.Request) {
	ro, err := openReadOnly()
	if err != nil {
		http.Error(rw, err.Error(), http.StatusInternalServerError)
		return
	}
	defer ro.Close()
	type value struct {
		Name  string `json:"name"`
		N     int    `json:"n"`
		Fixed bool   `json:"fixed,omitempty"` // its members are set where they come from
	}
	type frame struct {
		Plugin string  `json:"plugin"`
		Field  string  `json:"field"`
		Label  string  `json:"label"`
		Values []value `json:"values"`
	}
	out := []frame{}
	for _, g := range pluginCollectionFields() {
		values, counts := pluginFieldValues(ro, g.Name)
		f := frame{Plugin: g.Plugin, Field: g.Name, Label: g.Label, Values: []value{}}
		for _, v := range g.Values { // its choices first, in their order, also those no entry has
			f.Values = append(f.Values, value{v, counts[v], valueFixed(g.TPluginField, v)})
		}
		for _, v := range values {
			if !slices.Contains(g.Values, v) {
				f.Values = append(f.Values, value{v, counts[v], valueFixed(g.TPluginField, v)})
			}
		}
		out = append(out, f)
	}
	writeJSON(rw, out)
}

// entriesWithValue are the entries with the value in the field (entry_values), newest key first.
func entriesWithValue(ro *sql.DB, field, value string) []string {
	rows, err := ro.Query(`SELECT entry_key FROM entry_values WHERE field = ? AND value = ? ORDER BY entry_key DESC`, field, value)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var keys []string
	for rows.Next() {
		var k string
		if rows.Scan(&k) == nil {
			keys = append(keys, k)
		}
	}
	return keys
}

// entryTitleYear are an entry's title (without braces) and year, the year from its crossref
// parent when it has none.
func entryTitleYear(ro *sql.DB, key string) (title, year string) {
	var parent string
	rows, err := ro.Query(`SELECT field, value FROM bib_entries WHERE entry_key = ? AND field IN ('title', 'year', 'crossref')`, key)
	if err != nil {
		return "", ""
	}
	for rows.Next() {
		var f, v string
		if rows.Scan(&f, &v) != nil {
			continue
		}
		switch f {
		case "title":
			title = strings.NewReplacer("{", "", "}", "").Replace(v)
		case "year":
			year = v
		case "crossref":
			parent = v
		}
	}
	rows.Close()
	if year == "" && parent != "" {
		ro.QueryRow(`SELECT value FROM bib_entries WHERE entry_key = ? AND field = 'year'`, parent).Scan(&year) //nolint:errcheck
	}
	return title, year
}
