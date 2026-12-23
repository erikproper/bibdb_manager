package main

// What a job wrote (plan step 22.2b, follow-up 2026-11-23). SQLite's pre-update
// hook reports every row an INSERT, UPDATE or DELETE touches, with its table, on
// every connection of the library database. After a write job the service
// refreshes only what the job wrote (refreshAfterWrites), instead of loading the
// whole library afresh; that also covers writes done in SQL directly, which the
// loaded library does not follow by itself.

import (
	"database/sql"
	"fmt"
	"strings"
	"sync"
	"time"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

// TDbWrites is what was written: rows per table, and the entries (with the
// fields, or for contributor_roles the roles) of bib_entries and contributor_roles.
type TDbWrites struct {
	tables  map[string]int
	entries map[string]map[string]bool
	kept    map[string]bool            // tables the job kept up to date in memory itself (see writesKeptInMemory)
	values  map[[2]string]*tFieldWrite // per entry, a field's value (or a role position's contributor) before the first write and after the last
	reload  string                     // why the loaded library must be loaded afresh (writesNeedReload); "" when not
}

// tFieldWrite is a field's value before the job's first write of it and after its last
// ("set" false: no such row), to tell a change from a rewrite of the same value.
type tFieldWrite struct {
	before, after       string
	beforeSet, afterSet bool
}

func newDbWrites() TDbWrites {
	return TDbWrites{tables: map[string]int{}, entries: map[string]map[string]bool{}, kept: map[string]bool{},
		values: map[[2]string]*tFieldWrite{}}
}

// changedEntries counts the entries of which a field has another value now than before
// the job (tasks_due): a field written again with the value it had is no change.
func (w TDbWrites) changedEntries() int {
	changed := map[string]bool{}
	for kf, v := range w.values {
		if v.beforeSet != v.afterSet || v.before != v.after {
			changed[kf[0]] = true
		}
	}
	return len(changed)
}

// writesNeedReload tells that the running job changed what the loaded library holds
// beyond what a refresh in place mends (e.g. -names_last_first: the author and editor
// text of most entries, which a refresh of the contributors leaves as it was): the service
// loads the library afresh after it.
func writesNeedReload(why string) {
	dbWritesMu.Lock()
	defer dbWritesMu.Unlock()
	dbWrites.reload = why
}

// writesKeptInMemory tells that the running job keeps the loaded library up to
// date with its writes to tables itself, and which entries to refresh (e.g.
// -rename_contributor: the contributor in memory, and the author fields of
// their entries, which name them).
func writesKeptInMemory(tables []string, entries []string) {
	dbWritesMu.Lock()
	defer dbWritesMu.Unlock()
	for _, t := range tables {
		dbWrites.kept[t] = true
	}
	for _, key := range entries {
		if dbWrites.entries[key] == nil {
			dbWrites.entries[key] = map[string]bool{}
		}
		dbWrites.entries[key]["author"] = true
	}
}

var (
	dbWritesMu sync.Mutex
	dbWrites   = newDbWrites()
	// dbWriteHookActive: record (set by the service; a run on its own does not).
	dbWriteHookActive bool
)

func init() {
	sqlite.RegisterConnectionHook(func(conn sqlite.ExecQuerierContext, dsn string) error {
		// Only the library database, not the DBLP store, the ORCID cache or a .sync file.
		if !strings.Contains(dsn, bibTeXBaseName+cacheFileExtension) {
			return nil
		}
		if hooker, ok := conn.(sqlite.HookRegisterer); ok {
			hooker.RegisterPreUpdateHook(recordDbWrite)
		}
		return nil
	})
}

// recordDbWrite is the pre-update hook.
func recordDbWrite(data sqlite.SQLitePreUpdateData) {
	if !dbWriteHookActive {
		return
	}
	var key, field string
	var oldValue, newValue string
	hasOld, hasNew := data.Op != sqlite3.SQLITE_INSERT, data.Op != sqlite3.SQLITE_DELETE
	if data.TableName == "bib_entries" || data.TableName == "contributor_roles" || data.TableName == "entry_values" {
		values := make([]any, data.Count())
		var err error
		if data.Op == sqlite3.SQLITE_DELETE {
			err = data.Old(values...)
		} else {
			err = data.New(values...)
		}
		if err == nil && len(values) >= 2 {
			key, _ = values[0].(string)
			field, _ = values[1].(string)
		}
		// The value written: a field's value; a role position's contributor (its row's
		// role and position belong to what is written, as the field's name does).
		valueAt := 2
		if data.TableName == "entry_values" { // a row per value: the value is part of what is written
			if len(values) >= 3 {
				field = fmt.Sprint(values[1]) + "#" + fmt.Sprint(values[2])
			}
			if hasOld && !hasNew {
				old := make([]any, data.Count())
				if data.Old(old...) == nil && len(old) >= 3 {
					field = fmt.Sprint(old[1]) + "#" + fmt.Sprint(old[2])
				}
			}
			valueAt = len(values) // no value of its own: being there is what is written
		}
		if data.TableName == "contributor_roles" {
			valueAt = 3
			if len(values) >= 4 {
				field = fmt.Sprint(values[1]) + "#" + fmt.Sprint(values[2])
			}
		}
		if len(values) > valueAt {
			if hasNew && err == nil {
				newValue = fmt.Sprint(values[valueAt])
			}
			if hasOld {
				old := make([]any, data.Count())
				if data.Old(old...) == nil {
					oldValue = fmt.Sprint(old[valueAt])
					if data.TableName == "contributor_roles" && !hasNew {
						field = fmt.Sprint(old[1]) + "#" + fmt.Sprint(old[2])
					}
				}
			}
		}
	}
	dbWritesMu.Lock()
	defer dbWritesMu.Unlock()
	dbWrites.tables[data.TableName]++
	if key != "" {
		if dbWrites.entries[key] == nil {
			dbWrites.entries[key] = map[string]bool{}
		}
		if data.TableName == "contributor_roles" || data.TableName == "entry_values" {
			dbWrites.entries[key][strings.SplitN(field, "#", 2)[0]] = true // the role or field, as before
		} else {
			dbWrites.entries[key][field] = true
		}
		{
			kf := [2]string{key, data.TableName + ":" + field}
			v := dbWrites.values[kf]
			if v == nil {
				v = &tFieldWrite{before: oldValue, beforeSet: hasOld}
				dbWrites.values[kf] = v
			}
			v.after, v.afterSet = newValue, hasNew
		}
	}
}

// resetDbWrites starts recording afresh; takeDbWrites returns what was recorded.
func resetDbWrites() {
	dbWritesMu.Lock()
	dbWrites = newDbWrites()
	dbWritesMu.Unlock()
}

func takeDbWrites() TDbWrites {
	dbWritesMu.Lock()
	defer dbWritesMu.Unlock()
	w := dbWrites
	dbWrites = newDbWrites()
	return w
}

// Tables the loaded library does not hold (read from the database when needed),
// so writing them leaves it current.
var tablesNotInMemory = map[string]bool{
	"doi_check_entries":   true,
	"title_abbreviations": true, "title_locations": true,
	"config":                    true, // read into settings at connect; writes are the version row
	"entry_abstracts":           true, // abstracts.go: read from the database when shown
	"entry_abstract_candidates": true,
	"entry_keyword_candidates":  true, // keywords.go: read from the database when shown
	"doi_checks":                true, // doi_check.go: read from the database when shown
	"watch_orcid_dois":          true, // main.go, the watch's ORCID pass: read from the database
	"url_checks":                true, // url_check.go
	"url_short_links":           true, // url_short.go: read when a bib file is written
	"shorten_derived":           true, // shorten_derived.go: read when a bib file is written
	"non_double_contributors":   true, // read from the database when asked (isNonDoubleContributorPair)
	"contributor_orcid_seen":    true, // read from the database when asked (per contributor and ORCID)
	"table_modification_times":  true,
	"entry_warnings":            true,
	// Erik, 2026-11-29: these made the next job load the library afresh (about 30 s)
	// after small edits.
	"bib_entry_keys":          true, // the anchor of the entries' foreign keys; the entries are refreshed
	"entry_contributor_names": true, // read per entry when needed
}

// What the loaded library builds from a table, read again after a write instead of
// loading the whole library: in this order, as a later one reads what an earlier one
// built (the entry-field aliases normalise names with the contributors; the groups
// map keys with the key aliases). The repairs and checks a load does on the way
// (CheckNameFormConsistency, maybeMergeSpuriousContributors, …) are not repeated:
// they ran when the library was loaded (Erik, 2026-11-23).
type tInPlaceRefresh struct {
	name   string // in the service log
	tables []string
	read   func()
}

var inPlaceRefreshes = []tInPlaceRefresh{
	// About 1 s on the full library: a merge writes old keys (Erik, 2026-11-29).
	// dblp_canonical: a DBLP key as an alias of its entry (buildKeyAliasesFromDb); a harvest
	// writes it, which made the next job load the library afresh (Erik, 2026-12-24: a
	// Zotero harvest reloaded the library after each entry).
	{"key aliases", []string{"old_keys", "key_aliases", "dblp_canonical"}, refreshKeyAliasesInPlace},
	// The lineage of the field values and the sources' signatures, as the load reads them
	// (loadEntryMetadata): written by every merge and harvest; a few seconds on the full
	// library, against minutes for a load (v30.454).
	{"lineage", []string{"entry_lineage", "source_field_signatures"}, func() {
		Library.LineageMap = map[string]map[string]TLineageRecord{}
		Library.SourceSignatures = map[string]map[string]map[string]string{}
		loadEntryLineageFromDb(&Library)
		loadSourceFieldSignaturesFromDb(&Library)
	}},
	// About 5 s on the full library (330,000 contributors), against about 30 s for a load.
	{"contributors", []string{"contributors", "contributor_names", "contributor_orcids", "contributor_id_oldies"},
		refreshContributorsInPlace},
	{"metadata", []string{"entry_metadata"}, func() {
		Library.Metadata = TEntryMetadata{}
		loadEntryMetadataFromDb(&Library)
	}},
	// The entry-field aliases (a superseded value and its winner), as the load reads them
	// (loadMappingFiles, loadBibFromDb); after the entries are refreshed, as the
	// author/editor ones take their winners from the entry cache.
	{"superseded values", []string{"superseded_field_values"}, func() {
		Library.EntryFieldSourceToTarget = TStringStringStringMap{}
		Library.EntryFieldTargetToSource = TStringStringStringSetMap{}
		loadEntryFieldMappingsFromDb(&Library)
		if contributorRolesActive {
			loadAuthorEditorFieldMappingsFromCache(&Library)
		}
	}},
	{"groups", []string{"bib_groups"}, func() {
		Library.GroupEntries = TStringSetMap{}
		loadGroupsFromDb(&Library)
		resolveGroupEntriesKeys(&Library)
	}},
}

// refreshKeyAliasesInPlace reads the key aliases again as the load does (ReadOldKeysFile,
// ReadKeyAliasesFile, buildKeyAliasesFromDb): the stored ones, then the preferred
// aliases and DBLP keys of the entries.
func refreshKeyAliasesInPlace() {
	Library.OldKeys = newOldKeysTable()
	Library.OldKeys.Load()
	Library.AliasToKey = newKeyAliasesTable()
	Library.AliasToKey.Load()
	buildKeyAliasesFromDb(&Library)
}

// refreshContributorsInPlace reads the contributors again as the load does
// (ReadNameFormsFile): the maps from their names, ORCIDs and DBLP keys.
func refreshContributorsInPlace() {
	l := &Library
	l.NameAliasToName = TStringMap{}
	l.NameToAliases = TStringSetMap{}
	l.NameToContributorID = map[string]string{}
	l.AmbiguousNameToContributorIDs = map[string][]string{}
	l.ContributorByID = map[string]*TContributor{}
	l.ContributorIDOldies = map[string]string{}
	l.ORCIDToContributorID = map[string]string{}
	l.DblpKeyToContributorID = map[string]string{}
	loadContributorsFromDb(l)
	loadContributorIDOldiesFromDB(l)
}

// refreshingInPlace is set while refreshAfterWrites reads tables again: it reads with a
// connection of its own, read-only, so a write (a clean-up a loader does on the way)
// is not made (bibExec); refreshWantedWrite then has the next job load the library afresh.
var refreshingInPlace, refreshWantedWrite bool

// Fields whose change also changes the key aliases (a preferred alias, a DBLP key).
var fieldsFeedingKeyAliases = map[string]bool{PreferredAliasField: true, DBLPField: true}

// refreshAfterWrites brings the loaded library up to date with what a job wrote:
// the entries written (entry cache, title index), and what inPlaceRefreshes reads
// again (named in the string returned, for the log). It returns false, with the
// reason, when the writes go beyond that: the library is then loaded afresh by the
// next job.
func refreshAfterWrites(w TDbWrites) (bool, string) {
	if w.reload != "" {
		return false, w.reload
	}
	refreshed := map[string]int{} // table → its refresh in inPlaceRefreshes
	for i, r := range inPlaceRefreshes {
		for _, table := range r.tables {
			refreshed[table] = i
		}
	}
	read := map[int]bool{}
	for table := range w.tables {
		i, inPlace := refreshed[table]
		switch {
		case tablesNotInMemory[table], w.kept[table]:
		case inPlace:
			read[i] = true
		case table == "bib_entries" || table == "contributor_roles" || table == "entry_values":
		default:
			return false, "wrote " + table
		}
	}
	for _, fields := range w.entries {
		for field := range fields {
			if fieldsFeedingKeyAliases[field] {
				read[refreshed["old_keys"]] = true
			}
		}
	}
	if entryCache == nil {
		return false, "no entry cache"
	}

	// Read with a connection of its own: the job's is closed by now.
	ro, err := sql.Open(sqliteDatabaseDriver, "file:"+dbPath()+"?mode=ro")
	if err != nil {
		return false, err.Error()
	}
	defer ro.Close()
	savedDb, savedTx := db, activeTx
	db, activeTx = ro, nil
	defer func() { db, activeTx = savedDb, savedTx }()

	for key := range w.entries {
		oldTitle := ""
		if old := entryCache[key]; old != nil {
			oldTitle = old.Fields[TitleField]
		}
		fresh := loadEntryFromDbDirect(key)
		if len(fresh.Fields) == 0 {
			delete(entryCache, key)
		} else {
			entryCache[key] = fresh
		}
		if newTitle := fresh.Fields[TitleField]; newTitle != oldTitle {
			if oldTitle != "" {
				Library.TitleIndex.DeleteValueFromStringSetMap(TeXStringIndexer(oldTitle), key)
			}
			if newTitle != "" {
				Library.TitleIndex.AddValueToStringSetMap(TeXStringIndexer(newTitle), key)
			}
		}
	}
	if read[refreshed["old_keys"]] {
		read[refreshed["bib_groups"]] = true // a group names an entry by a key that may be an old one
	}
	refreshingInPlace, refreshWantedWrite = true, false
	defer func() { refreshingInPlace = false }()
	start := time.Now()
	var names []string
	for i, r := range inPlaceRefreshes {
		if read[i] {
			r.read()
			names = append(names, r.name)
		}
	}
	if refreshWantedWrite {
		return false, "refreshing in place needed a write"
	}
	if len(names) == 0 {
		return true, ""
	}
	return true, fmt.Sprintf("%s read again (%.1f s)", strings.Join(names, ", "), time.Since(start).Seconds())
}
