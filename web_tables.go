package main

// Table tabs in the web UI (Erik, 2026-11-24): the mapping, alias and list
// tables, each in a tab of its own: listed (filter, sort, paged), a "+" to add a
// row, a delete per row, a click on a row for its edit pop-up. The Tables tab
// lists them all; a table's tab is shown in the tab bar when chosen there (Erik,
// 2026-11-25: in principle all content is editable). Reads go through a read-only
// connection; writes are jobs (-table_edit). The tables with a memory of their own
// (field_mappings, name_forms, old_keys, key_aliases) change it with the table (no
// load afresh); a change to another table has the library loaded afresh.

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
)

// TWebTable describes a table tab: its rows (a query), the columns, which of them
// identify a row, which can be edited.
type TWebTable struct {
	Name     string   `json:"name"`
	Title    string   `json:"title"`
	Columns  []string `json:"columns"`
	Keys     []string `json:"keys"` // the columns that identify a row
	Help     string   `json:"help"`
	Group    string   `json:"group"`              // the Tables tab's group
	ReadOnly bool     `json:"readonly,omitempty"` // derived data: shown, not edited
	from     string   // the SQL table, or a subquery, the rows are read from
	table    string   // the SQL table written, when not from
}

// inMemory tells whether a change to the table is made in the library's memory
// too (doTableEdit); for the other tables the library is loaded afresh.
func (t TWebTable) inMemory() bool {
	switch t.Name {
	case "field_mappings", "name_forms", "old_keys", "key_aliases", "preferred_aliases":
		return true
	}
	return false
}

// written is the SQL table a change writes.
func (t TWebTable) written() string {
	if t.table != "" {
		return t.table
	}
	return t.from
}

// webTables are the tables with a tab.
var webTables = map[string]TWebTable{
	"field_mappings": {
		Name: "field_mappings", Title: "Field mappings",
		Columns: []string{"source_field", "source_value", "target_field", "target_value"},
		Keys:    []string{"source_field", "source_value", "target_field"},
		Help: "A value of source_field is replaced by target_value in target_field. The same field on both " +
			"sides: a correction; different fields: a value moved or added elsewhere (source_field may carry an " +
			"entry type, e.g. series:techreport). A row added applies at once to the stored entries with that value.",
		Group: "Mappings", from: "field_mappings",
	},
	"name_forms": {
		Name: "name_forms", Title: "Name forms",
		Columns: []string{"form", "canonical", "id"},
		Keys:    []string{"form", "id"},
		Help: "The other forms of a contributor's name, mapped to the contributor (their stored name and id): a form found " +
			"in an entry is taken as that contributor. When adding, canonical may be the stored name or the id (EP-…).",
		Group: "Mappings",
		from:  "(SELECT n.name AS form, c.name AS canonical, n.id AS id FROM contributor_names n JOIN contributors c ON c.id = n.id WHERE n.name != c.name)",
		table: "contributor_names",
	},
	"old_keys": {
		Name: "old_keys", Title: "Old keys",
		Columns: []string{"alias", "key"},
		Keys:    []string{"alias"},
		Help:    "Former keys (EP-…) of entries (e.g. of the entry merged away), mapped to the key used: an old citation still finds its entry.",
		Group:   "Keys and aliases", from: "old_keys",
	},
	"key_aliases": {
		Name: "key_aliases", Title: "Key aliases",
		Columns: []string{"alias", "key"},
		Keys:    []string{"alias"},
		Help:    "Other keys an entry is known by (former preferred aliases, keys used in harvested bib files), mapped to its key: a citation with such a key finds the entry.",
		Group:   "Keys and aliases", from: "key_aliases",
	},
	"preferred_aliases": {
		Name: "preferred_aliases", Title: "Preferred aliases",
		Columns: []string{"alias", "key"},
		Keys:    []string{"key"},
		Help: "The key an entry is cited by in bib files with key mapping (its preferredalias field), e.g. gordijn2002e3value: " +
			"lower case, a name, the year, a word. A changed alias stays a key alias of the entry, so citations of the old one still " +
			"find it. Deleted: the next Check gives the entry a new one.",
		Group: "Keys and aliases",
		from:  "(SELECT value AS alias, entry_key AS key FROM bib_entries WHERE field = 'preferredalias')",
		table: "bib_entries",
	},
}

func init() {
	// The other tables, each with its primary key (Erik, 2026-11-25).
	for _, t := range []TWebTable{
		{Name: "shorten_mappings", Title: "Shortened values", Group: "Mappings", Columns: []string{"field", "original", "shortened"}, Keys: []string{"field", "original"},
			Help: "Short forms used when writing bib files with shortening on (the sync config's \"shorten\"): in that field, the original value is written as the shortened one (e.g. a long booktitle as its acronym). The library itself keeps the original."},
		{Name: "title_abbreviations", Title: "Title abbreviations", Group: "Mappings", Columns: []string{"word", "abbreviation"}, Keys: []string{"word"},
			Help: "Words abbreviated in booktitles (of @inproceedings) and titles of @proceedings when writing bib files with the sync config's \"shorten_proceeding_titles\" on (follow mode), e.g. International → Intl. Whole words; a capitalised word also in its lower-case form. The library itself keeps the full title."},
		{Name: "title_locations", Title: "Locations in titles", Group: "Mappings", Columns: []string{"location"}, Keys: []string{"location"},
			Help: "Parts of a booktitle (between commas) that are a location and are left out with \"shorten_proceeding_titles\" on, e.g. Virtual Event. A country (Country names in titles), with the state and city before it, is left out anyway."},
		{Name: "country_names", Title: "Country names (address)", Group: "Mappings", Columns: []string{"alias", "canonical"}, Keys: []string{"alias"},
			Help: "Every known form of a country name (also in other languages, and ISO codes such as US), mapped to the one used. Used to normalise the address field."},
		{Name: "state_names", Title: "State names", Group: "Mappings", Columns: []string{"alias", "canonical"}, Keys: []string{"alias"},
			Help: "Other forms of a state's name (e.g. abbreviations), mapped to the one used. Used to normalise the address field."},
		{Name: "state_countries", Title: "State countries", Group: "Mappings", Columns: []string{"state", "country"}, Keys: []string{"state"},
			Help: "The country each state lies in: an address with only a state gets its country (e.g. \"Texas\" → \"Texas, USA\")."},
		{Name: "booktitle_country_names", Title: "Country names in titles", Group: "Mappings", Columns: []string{"alias", "canonical"}, Keys: []string{"alias"},
			Help: "Country names as they may appear inside a booktitle (or a title equal to it), e.g. \"…, Toronto, Canada\", mapped to the form used there. English only, without ISO codes: a non-English country name suggests the title is in that language, and two-letter codes are ambiguous in a title. Used by the title alignment check."},
		{Name: "entry_doi_aliases", Title: "DOI aliases", Group: "Keys and aliases", Columns: []string{"doi", "entry_key"}, Keys: []string{"doi"},
			Help: "Other DOIs an entry is known by (e.g. the DOI of a merged duplicate): a bib file or DBLP record with such a DOI is taken as that entry."},
		{Name: "contributor_id_oldies", Title: "Old contributor ids", Group: "Keys and aliases", Columns: []string{"absorbed_id", "canonical_id"}, Keys: []string{"absorbed_id"},
			Help: "Former ids (EP-…) of contributors that were merged into another contributor, mapped to the id used, so that old references still find the contributor."},
		{Name: "deleted_entries", Title: "Deleted entries", Group: "Keys and aliases", Columns: []string{"key"}, Keys: []string{"key"},
			Help: "Keys of entries deleted from the library: a sync does not offer to add them again from older bib files. Delete a row to let an entry come back."},
		{Name: "urls_ignore", Title: "Bad URLs", Group: "Lists", Columns: []string{"url"}, Keys: []string{"url"},
			Help: "URLs not to download PDFs from: Get PDFs (Actions, PDF) skips them. PDF → \"Add failed\" adds the URLs of the last failed downloads here."},
		{Name: "ignore_titles", Title: "Ignored titles", Group: "Lists", Columns: []string{"title"}, Keys: []string{"title"},
			Help: "Titles too general to tell entries apart (e.g. \"Preface\", \"Introduction\"): entries with such a title are not taken as duplicates of one another because of it."},
		{Name: "doi_checks", Title: "DOI checks", Group: "Lists", Columns: []string{"doi", "status", "fails", "failed", "checked", "kept"}, Keys: []string{"doi"},
			Help: "doi.org's answers per DOI (status 200 registered, 404 not found, 0 no answer yet), with when (checked, failed: Unix time). " +
				"A DOI counts as not registered after 3 \"not found\" answers on different days (fails): it is then taken out of the entries that hold it, " +
				"and not stored again (from a URL, DBLP or an import) while an entry still gives it (DOI check entries). kept 1: not registered, but kept by you. Delete a row to have the DOI tried afresh."},
		{Name: "doi_check_entries", Title: "DOI check entries", Group: "Lists", Columns: []string{"doi", "entry_key"}, Keys: []string{"doi", "entry_key"},
			Help: "Which entries each DOI in DOI checks came from: their own DOI, or one derived for them (from a URL, DBLP, an import). A row goes with its entry, and when the entry (or its DBLP record) no longer gives the DOI; a DOI check stays while an entry holds the DOI or a row here is left, so a DOI is not checked afresh at every run and a dead one is not stored again."},
		{Name: "url_checks", Title: "URL checks", Group: "Lists", Columns: []string{"url", "status", "code", "checked", "kept"}, Keys: []string{"url"},
			Help: "The URL check's answers per URL (status 200 reachable, 404 dead, 0 unknown; code: the HTTP status the site gave). kept 1: dead, but kept by you. Delete a row to have the URL checked afresh."},
		{Name: "dblp_waived", Title: "DBLP waived", Group: "Lists", Columns: []string{"key"}, Keys: []string{"key"},
			Help: "Entries that have no DBLP record on purpose: the checks no longer warn that they lack a DBLP key."},
		{Name: "non_double_entries", Title: "Not double: entries", Group: "Not doubles", Columns: []string{"key1", "key2"}, Keys: []string{"key1", "key2"},
			Help: "Pairs of entries that look alike but are different publications (answered \"Keep\" when asked to merge): never offered for merging again."},
		{Name: "non_double_contributors", Title: "Not double: contributors", Group: "Not doubles", Columns: []string{"contributor_id_a", "contributor_id_b"}, Keys: []string{"contributor_id_a", "contributor_id_b"},
			Help: "Pairs of contributors (by id, the smaller first) that are different people: never offered for merging again."},
		{Name: "non_double_contributor_names", Title: "Not double: names", Group: "Not doubles", Columns: []string{"name1", "name2"}, Keys: []string{"name1", "name2"},
			Help: "Pairs of names (the smaller first) of different people (answered \"Different people\" in a name question): never asked about again."},
		{Name: "contributor_orcids", Title: "ORCIDs", Group: "Contributors", Columns: []string{"orcid", "contributor_id", "is_canonical"}, Keys: []string{"orcid"},
			Help: "The ORCIDs of contributors; is_canonical is 1 for the one used when a contributor has several."},
		{Name: "bib_groups", Title: "Group members", Group: "Entries", Columns: []string{"group_name", "entry_key"}, Keys: []string{"group_name", "entry_key"},
			Help: "Which entries are in which group (the groups of BibDesk; also set by Entry actions)."},
		{Name: "entry_metadata", Title: "Entry flags", Group: "Entries", Columns: []string{"entry_key", "property", "value"}, Keys: []string{"entry_key", "property"},
			Help: "Properties of entries kept outside their BibTeX fields (flags such as waivers), as property and value. " +
				"pdf_title_waived: the entry's PDF is right although its own title (the value) differs; delete the row to have it checked again."},
		{Name: "superseded_field_values", Title: "Superseded values", Group: "Entries", Columns: []string{"entry_key", "field", "value", "triage_status", "winner"}, Keys: []string{"entry_key", "field", "value"},
			Help: "Values of fields that lost a challenge (to a newer or preferred value), kept so they are recognised when they come back; triage_status and winner record what Triage author mappings decided."},
		{Name: "config", Title: "Config", Group: "Settings", Columns: []string{"key", "value"}, Keys: []string{"key"},
			Help: "The library's stored configuration (key and value)."},
		{Name: "map_files", Title: "Map files", Group: "Settings", Columns: []string{"name", "content"}, Keys: []string{"name"},
			Help: "The hand-maintained maps kept in the database as whole files (unicode, HTML and LaTeX character maps, hyphenations, harvest keys to ignore). Click a row to edit a file's content."},
		{Name: "dblp_parent", Title: "DBLP parents", Group: "Derived (read-only)", Columns: []string{"child_key", "parent_key"}, Keys: []string{"child_key"}, ReadOnly: true,
			Help: "The crossref parent of each DBLP entry, derived from the DBLP data (read-only)."},
		{Name: "shorten_derived", Title: "Shortened values (from DBLP)", Group: "Derived (read-only)", Columns: []string{"field", "original", "shortened", "entries"}, Keys: []string{"field", "original"}, ReadOnly: true,
			Help: "The short form DBLP uses for a journal, series or publisher we map to an explicit form (the field mapping read backwards), with the number of library entries whose DBLP record has it. Used by \"shorten\" (follow mode) for a whole value without a curated short form (Shortened values). Rebuilt by Tasks, DBLP: Short forms. To overrule one, add the value to Shortened values."},
		{Name: "entry_warnings", Title: "Entry warnings", Group: "Derived (read-only)", Columns: []string{"key", "warning"}, Keys: []string{"key", "warning"}, ReadOnly: true,
			Help: "The warnings of the last check, per entry, derived by the checks (read-only)."},
	} {
		t.from = t.Name
		webTables[t.Name] = t
	}
}

// handleTables lists the tables with a tab (GET /api/tables), for the Tables tab.
func (w *TWebUI) handleTables(rw http.ResponseWriter, r *http.Request) {
	list := make([]TWebTable, 0, len(webTables))
	for _, t := range webTables {
		list = append(list, t)
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].Group != list[j].Group {
			return tableGroupRank(list[i].Group) < tableGroupRank(list[j].Group)
		}
		return list[i].Title < list[j].Title
	})
	writeJSON(rw, list)
}

// tableGroupRank orders the Tables tab's groups.
func tableGroupRank(g string) int {
	for i, name := range []string{"Mappings", "Keys and aliases", "Lists", "Not doubles", "Contributors", "Entries", "Settings", "Derived (read-only)"} {
		if g == name {
			return i
		}
	}
	return 99
}

// handleTable serves a table tab: GET /api/table/<name>?q=…&sort=…&desc=1&from=…&n=…
// (its rows, filtered on any column containing every word of q); POST
// /api/table/<name> {op: add|delete|update, row, old} (a change, run as a job).
func (w *TWebUI) handleTable(rw http.ResponseWriter, r *http.Request) {
	name := strings.TrimPrefix(r.URL.Path, "/"+w.token+"/api/table/")
	t, ok := webTables[name]
	if !ok {
		http.NotFound(rw, r)
		return
	}
	if r.Method == http.MethodPost {
		if t.ReadOnly {
			http.Error(rw, t.Title+" is derived data: not edited here", http.StatusForbidden)
			return
		}
		w.editTable(rw, r, t)
		return
	}
	q := r.URL.Query()
	from, _ := strconv.Atoi(q.Get("from"))
	n, _ := strconv.Atoi(q.Get("n"))
	if n <= 0 || n > 2000 {
		n = 200
	}
	var where []string
	var args []any
	for _, word := range strings.Fields(q.Get("q")) {
		var ors []string
		for _, c := range t.Columns {
			ors = append(ors, c+" LIKE ?")
			args = append(args, "%"+word+"%")
		}
		where = append(where, "("+strings.Join(ors, " OR ")+")")
	}
	cond := ""
	if len(where) > 0 {
		cond = " WHERE " + strings.Join(where, " AND ")
	}
	order := strings.Join(t.Columns, ", ")
	for _, c := range t.Columns {
		if c == q.Get("sort") {
			dir := ""
			if q.Get("desc") == "1" {
				dir = " DESC"
			}
			order = c + " COLLATE NOCASE" + dir + ", " + order
		}
	}
	ro, err := openReadOnly()
	if err != nil {
		http.Error(rw, err.Error(), http.StatusInternalServerError)
		return
	}
	defer ro.Close()
	var total int
	ro.QueryRow(`SELECT COUNT(*) FROM `+t.from+cond, args...).Scan(&total) //nolint:errcheck
	rows, err := ro.Query(`SELECT `+strings.Join(t.Columns, ", ")+` FROM `+t.from+cond+` ORDER BY `+order+` LIMIT ? OFFSET ?`,
		append(args, n, from)...)
	if err != nil {
		http.Error(rw, err.Error(), http.StatusInternalServerError)
		return
	}
	defer rows.Close()
	out := [][]string{}
	for rows.Next() {
		vals := make([]sql.NullString, len(t.Columns))
		ptrs := make([]any, len(vals))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if rows.Scan(ptrs...) != nil {
			continue
		}
		row := make([]string, len(vals))
		for i, v := range vals {
			row[i] = v.String
		}
		out = append(out, row)
	}
	writeJSON(rw, map[string]any{"table": t, "total": total, "from": from, "rows": out})
}

// TTableEdit is a change to a table tab's table: add a row, delete one (by its
// key columns), or update one (old → row).
type TTableEdit struct {
	Op   string              `json:"op"` // add, delete, update; add_rows: Rows, in one go
	Row  map[string]string   `json:"row"`
	Old  map[string]string   `json:"old"`
	Rows []map[string]string `json:"rows,omitempty"`
}

// editTable runs a change as a job (-table_edit) and answers with its messages.
func (w *TWebUI) editTable(rw http.ResponseWriter, r *http.Request, t TWebTable) {
	var e TTableEdit
	if err := json.NewDecoder(http.MaxBytesReader(rw, r.Body, 1<<16)).Decode(&e); err != nil || (e.Op != "add" && e.Op != "delete" && e.Op != "update") {
		http.Error(rw, "not a valid change", http.StatusBadRequest)
		return
	}
	data, _ := json.Marshal(e)
	out := &collectSink{}
	done := make(chan []int, 1)
	cwd, _ := os.Getwd()
	if err := w.service.runWebJobs([][]string{{"-table_edit", t.Name, string(data)}}, cwd, out, func(codes []int) { done <- codes }); err != nil {
		http.Error(rw, err.Error(), http.StatusConflict)
		return
	}
	codes := <-done
	ok := len(codes) == 1 && codes[0] == 0
	msg := strings.TrimSpace(out.text())
	if msg == "" {
		msg = map[bool]string{true: "Saved.", false: "Not saved."}[ok]
	}
	writeJSON(rw, map[string]any{"ok": ok, "message": msg})
}

// doTableEdit is -table_edit <table> <json {op, row, old}> (internal: the table
// tabs of the web UI). Rows are added through the library (normalised, checked, in
// memory too) and deleted from memory and the table alike, so the service keeps
// the library loaded.
func doTableEdit(args []string) {
	t, ok := webTables[args[0]]
	if !ok {
		messagef("table_edit: no such table %q\n", args[0])
		endRun(1)
	}
	var e TTableEdit
	if err := json.Unmarshal([]byte(args[1]), &e); err != nil {
		messagef("table_edit: not a valid change: %s\n", err)
		endRun(1)
	}
	if !openLibraryToUpdate() {
		return
	}
	if t.ReadOnly {
		messagef("%s is derived data: not edited here.\n", t.Title)
		endRun(1)
	}
	isKey := map[string]bool{}
	for _, k := range t.Keys {
		isKey[k] = true
	}
	for _, c := range t.Columns {
		if e.Op == "add_rows" {
			break // each row is checked as it is added
		}
		if t.Name == "name_forms" && (c == "id" || c == "canonical") {
			continue // one of the two names the author
		}
		if !t.inMemory() && !isKey[c] {
			continue // a value may be empty (stored as NULL where the column allows it)
		}
		if e.Op != "delete" && strings.TrimSpace(e.Row[c]) == "" {
			messagef("%s is empty.\n", c)
			endRun(1) // refused: the page keeps its pop-up open
		}
	}
	// A deleted row leaves memory too (the library's own structures), so the change
	// needs no load afresh (Erik, 2026-11-24): the table and memory stay in step.
	forget := func(row map[string]string) {
		switch t.Name {
		case "field_mappings":
			sf, sv, tf := row["source_field"], row["source_value"], row["target_field"]
			if sf == tf {
				if target, ok := Library.GenericFieldSourceToTarget[sf][sv]; ok {
					delete(Library.GenericFieldSourceToTarget[sf], sv)
					if inv := Library.GenericFieldTargetToSource[sf]; inv != nil {
						inv.DeleteValueFromStringSetMap(target, sv)
					}
				}
			} else if m := Library.FieldMappings[sf][sv]; m != nil {
				delete(m, tf)
			}
		case "old_keys":
			Library.OldKeys.Delete(row["alias"])
		case "key_aliases":
			Library.AliasToKey.Delete(row["alias"])
		case "name_forms":
			if Library.NameToContributorID[row["form"]] == row["id"] {
				delete(Library.NameToContributorID, row["form"])
			}
		}
	}
	del := func(row map[string]string) bool {
		if t.Name == "preferred_aliases" {
			key := resolveUserKey(strings.TrimSpace(row["key"]))
			entry := Library.buildEntry(key)
			if !entry.Exists() {
				messagef("Entry %s does not exist.\n", key)
				return false
			}
			Library.deleteEntryField(entry, PreferredAliasField) // the alias stays a key alias
			return true
		}
		if t.Name == "name_forms" {
			var canonical string
			bibQueryRow(`SELECT name FROM contributors WHERE id = ?`, row["id"]).Scan(&canonical) //nolint:errcheck
			if canonical == row["form"] {
				messagef("%q is the contributor's stored name: rename the contributor instead.\n", row["form"])
				return false
			}
			forget(row)
			if err := bibExec(`DELETE FROM contributor_names WHERE id = ? AND name = ?`, row["id"], row["form"]); err != nil {
				messagef("Could not delete: %s\n", err)
				return false
			}
			return true
		}
		forget(row)
		var conds []string
		var vals []any
		for _, k := range t.Keys {
			conds = append(conds, k+" = ?")
			vals = append(vals, row[k])
		}
		if err := bibExec(`DELETE FROM `+t.written()+` WHERE `+strings.Join(conds, " AND "), vals...); err != nil {
			messagef("Could not delete: %s\n", err)
			return false
		}
		return true
	}
	var mapped [][2]string // field mappings added: source field and value
	add := func(row map[string]string) bool {
		get := func(c string) string { return strings.TrimSpace(row[c]) }
		switch t.Name {
		case "field_mappings":
			sf, tf := get("source_field"), get("target_field")
			field, _, _ := strings.Cut(sf, ":")
			sv := Library.MapFieldValue(field, get("source_value"))
			if sf == tf {
				Library.AddGenericFieldAlias(sf, sv, Library.MapFieldValue(tf, get("target_value")), true)
			} else {
				Library.AddFieldMapping(sf, sv, tf, Library.NormaliseFieldValue(tf, get("target_value")))
			}
			mapped = append(mapped, [2]string{sf, sv})
		case "old_keys":
			Library.AddOldKey(get("alias"), get("key"))
		case "key_aliases":
			Library.AddKeyAlias(get("alias"), get("key"))
		case "preferred_aliases": // as -set_preferred_alias
			alias, key := get("alias"), resolveUserKey(get("key"))
			entry := Library.buildEntry(key)
			if !entry.Exists() {
				messagef("Entry %s does not exist.\n", key)
				return false
			}
			if !validPreferredKeyAlias.MatchString(alias) {
				messagef(ErrorSetPreferredAliasInvalidFormat+"\n", alias)
				return false
			}
			if target := Library.AliasToKey.GetValue(alias); target != "" && Library.MapEntryKey(target) != key {
				messagef(ErrorSetPreferredAliasAlreadyInUse+"\n", alias, target)
				return false
			}
			Library.setPreferredAlias(entry, alias)
		case "name_forms":
			id := get("id")
			if id == "" {
				id = get("canonical")
			}
			cid, _, ok := resolveContributorArg(id)
			if !ok {
				messagef("No such contributor: %q\n", id)
				return false
			}
			form := get("form")
			var other string
			bibQueryRow(`SELECT id FROM contributor_names WHERE name = ? AND id != ?`, form, cid).Scan(&other) //nolint:errcheck
			if other == "" {
				bibQueryRow(`SELECT id FROM contributors WHERE name = ? AND id != ?`, form, cid).Scan(&other) //nolint:errcheck
			}
			if other != "" {
				messagef("%q is a name of another contributor (%s); to make them one: Mark for merge, %s and %s\n", form, other, other, cid)
				return false
			}
			upsertContributorNameToDB(cid, form)
			Library.NameToContributorID[form] = cid
		default:
			nullable := tableNullableColumns(t.written())
			var vals []any
			for _, c := range t.Columns {
				if v := get(c); v == "" && nullable[c] {
					vals = append(vals, nil)
				} else {
					vals = append(vals, v)
				}
			}
			marks := strings.TrimSuffix(strings.Repeat("?, ", len(t.Columns)), ", ")
			if err := bibExec(`INSERT INTO `+t.written()+` (`+strings.Join(t.Columns, ", ")+`) VALUES (`+marks+`)`, vals...); err != nil {
				messagef("Could not add: %s\n", err)
				return false
			}
		}
		return true
	}
	done := false
	switch e.Op {
	case "delete":
		if done = del(e.Row); done {
			messagef("Deleted from %s.\n", t.Title)
		}
	case "add":
		if done = add(e.Row); done {
			messagef("Added to %s.\n", t.Title)
		}
	case "add_rows": // many rows in one write session (Erik, 2026-12-02: 374 not-double pairs)
		added, there := 0, 0
		for _, row := range e.Rows {
			var conds []string
			var vals []any
			for _, k := range t.Keys {
				conds = append(conds, k+" = ?")
				vals = append(vals, strings.TrimSpace(row[k]))
			}
			var one int
			if !t.inMemory() && bibQueryRow(`SELECT 1 FROM `+t.written()+` WHERE `+strings.Join(conds, " AND "), vals...).Scan(&one) == nil {
				there++ // in the table already
				continue
			}
			if add(row) {
				added++
			}
		}
		done = added+there > 0
		messagef("Added to %s: %d; there already: %d; refused: %d.\n", t.Title, added, there, len(e.Rows)-added-there)
	case "update":
		if del(e.Old) {
			if done = add(e.Row); done {
				messagef("Changed in %s.\n", t.Title)
			} else {
				add(e.Old) // the new row was refused: the old one back
			}
		}
	}
	if done {
		for _, m := range mapped {
			if n := applyFieldMappingToStored(m[0], m[1]); n > 0 {
				messagef("Applied to %d stored entr%s.\n", n, map[bool]string{true: "y", false: "ies"}[n == 1])
			}
		}
	}
	if done && t.Name == "shorten_mappings" {
		Library.EnforceShortenInverses() // the short form maps to the long one (shorten_derived.go)
	}
	if t.Name == "preferred_aliases" {
		writesKeptInMemory([]string{"key_aliases"}, nil) // its entry is read again (bib_entries), as any edit
	} else if t.inMemory() {
		writesKeptInMemory([]string{t.written()}, nil)
	} // else: the service loads the library afresh (its write hook sees the table changed)
	bibEntriesModified = true
	if !done {
		endRun(1) // refused: the page keeps its pop-up open
	}
}

// tableNullableColumns are the columns of table that may hold NULL.
func tableNullableColumns(table string) map[string]bool {
	out := map[string]bool{}
	rows, err := bibQuery(`SELECT name, "notnull", pk FROM pragma_table_info(?)`, table)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		var notNull, pk int
		if rows.Scan(&name, &notNull, &pk) == nil && notNull == 0 && pk == 0 {
			out[name] = true
		}
	}
	return out
}

// applyFieldMappingToStored applies a field mapping just added (source field sf,
// maybe with an entry type, "series:techreport"; source value sv) to the stored
// entries with that value, which otherwise get it only when read in again (Erik,
// 2026-11-26). Author and editor are left to that: they are stored as
// contributors. It answers how many entries changed.
func applyFieldMappingToStored(sf, sv string) int {
	field, entryType, _ := strings.Cut(sf, ":")
	if field == "author" || field == "editor" {
		return 0
	}
	rows, err := bibQuery(`SELECT DISTINCT entry_key FROM bib_entries WHERE field = ? AND value = ?`, field, sv)
	if err != nil {
		return 0
	}
	var keys []string
	for rows.Next() {
		var k string
		if rows.Scan(&k) == nil {
			keys = append(keys, k)
		}
	}
	rows.Close()
	changed := 0
	beginBibTransaction()
	for _, key := range keys {
		entry := loadEntryFromDb(key)
		if entry == nil || (entryType != "" && entry.EntryType() != entryType) {
			continue
		}
		openEntry(entry)
		if v := Library.MapFieldValue(field, entry.Fields[field]); v != entry.Fields[field] {
			entry.Fields[field] = v // a correction (the same field on both sides)
		}
		Library.MaybeApplyFieldMappings(entry, true)
		if closeEntry(entry) {
			changed++
		}
	}
	commitBibTransaction()
	return changed
}
