/*
 *
 * Module:    BIBTEX
 * Package:   Main
 * Component: Harvest of a source's entries
 *
 * A plugin hands its source's entries to the manager as they are (JSON), not as a bib file
 * (ARCHITECTURE §14.12a; Erik, 2026-12-24): source adapter => field normaliser => internal
 * store => harvest. The plugin is the adapter (its source's quirks); the manager escapes a
 * plain-text source's values for LaTeX, then prepares and harvests them as a bib file's.
 * The source's own fields (Zotero's collections and items) are set from all its entries
 * linked to an entry, never challenged; two source entries that resolve to one entry are
 * reported as doubles of the source.
 *
 * Creator: Henderik A. Proper (e.proper@acm.org), Luxembourg, in collaboration with Claude.ai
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
)

// TSourceEntry is an entry of a source as its plugin hands it: its key in the source, its
// other keys (biblatex's ids: a Zotero item's citation keys), its type and fields.
type TSourceEntry struct {
	Key    string            `json:"key"`
	IDs    []string          `json:"ids,omitempty"`
	Type   string            `json:"type"`
	Fields map[string]string `json:"fields"`
}

// TSourceEntries are a run's entries of a source: the plugin's file (text, owned, entries);
// the manager adds the source, as lineage shows it, and its .sync store.
type TSourceEntries struct {
	Source string   `json:"source,omitempty"` // "plugin Zotero"
	State  string   `json:"state,omitempty"`  // the .sync store's path, without .sync
	Text   bool     `json:"text"`             // the values are plain text (not LaTeX)
	Owned  []string `json:"owned,omitempty"`  // the source's own fields (sourceOwnedFields)
	// Additive: the owned fields' values are only added, never removed (reposiTUm: a handle of
	// an item that is not, or no more, in the person's list is reported, not removed).
	Additive bool `json:"additive,omitempty"`
	// Covers: per owned field, the values the run is about (and those below them, "RIDI"
	// for "RIDI/RIDI paper"): only those are replaced or removed; others an entry has stay
	// (Zotero: the libraries and collections harvested, not those with lead or not
	// subscribed to). Without it for a field, the run covers all its values.
	Covers  map[string][]string `json:"covers,omitempty"`
	Entries []TSourceEntry      `json:"entries"`
}

// literalSourceFields are the fields whose values are not LaTeX, also from a source that
// gives plain text.
var literalSourceFields = map[string]bool{
	"url": true, "doi": true, "isbn": true, "issn": true, BibLaTeXTypeField: true,
	LocalURLField: true, JabrefFileField: true, "crossref": true,
}

// textToTeX is a plain-text value as LaTeX: LaTeX's special characters escaped, unless they
// already are (zotero_sync 0.20 did this; Erik, 2026-12-24: "Business & Information Systems
// Engineering" is "Business \& …"). The field normaliser does the rest (accents, case
// protection), as for any value.
func textToTeX(field, v string) string {
	if literalSourceFields[field] {
		return v
	}
	var b strings.Builder
	for i := 0; i < len(v); i++ {
		c := v[i]
		if strings.IndexByte("&%#$_", c) >= 0 && (i == 0 || v[i-1] != '\\') {
			b.WriteByte('\\')
		}
		b.WriteByte(c)
	}
	return b.String()
}

// splitOwned are an owned field's values: "A, B" as {A, B}.
func splitOwned(v string) []string {
	var values []string
	for _, s := range strings.Split(v, ",") {
		if s = strings.TrimSpace(s); s != "" {
			values = append(values, s)
		}
	}
	return values
}

// joinOwned is a set of an owned field's values as its value: sorted, ", " between.
func joinOwned(values TStringSet) string {
	return strings.Join([]string(values.ElementsSorted()), ", ")
}

// sourceEntriesAsHarvest are the source's entries as a harvest takes them: their type and
// ids as fields, a plain-text source's values as LaTeX; the owned fields' values apart, by
// source key and field.
func sourceEntriesAsHarvest(in TSourceEntries) ([]TBibTeXEntry, map[string]map[string][]string) {
	owned := map[string]bool{}
	for _, f := range in.Owned {
		owned[f] = true
	}
	ownedValues := map[string]map[string][]string{}
	entries := make([]TBibTeXEntry, 0, len(in.Entries))
	for _, s := range in.Entries {
		if s.Key == "" || s.Type == "" {
			continue
		}
		fields := map[string]string{EntryTypeField: strings.ToLower(s.Type)}
		for f, v := range s.Fields {
			f = strings.ToLower(strings.TrimSpace(f))
			if v = strings.TrimSpace(v); v == "" || f == "" || f == EntryTypeField {
				continue
			}
			if owned[f] {
				if ownedValues[s.Key] == nil {
					ownedValues[s.Key] = map[string][]string{}
				}
				ownedValues[s.Key][f] = append(ownedValues[s.Key][f], splitOwned(v)...)
				continue
			}
			if in.Text {
				v = textToTeX(f, v)
			}
			fields[f] = v
		}
		if len(s.IDs) > 0 {
			fields[IDsField] = strings.Join(s.IDs, ", ")
		}
		entries = append(entries, TBibTeXEntry{Key: s.Key, Fields: fields})
	}
	return entries, ownedValues
}

// doHarvestEntries harvests a source's entries (-harvest_entries <file>; the agent call
// harvest_entries writes the file): prepared and harvested as a bib file's, in one job.
func doHarvestEntries(path string) {
	data, err := os.ReadFile(path)
	os.Remove(path) //nolint:errcheck // the manager's copy (agentHarvestEntries)
	if err != nil {
		messagef("harvest_entries: %s\n", err)
		endRun(1)
	}
	var in TSourceEntries
	if err := json.Unmarshal(data, &in); err != nil {
		messagef("harvest_entries: not a valid list of entries: %s\n", err)
		endRun(1)
	}
	if in.State == "" || in.Source == "" {
		messagef("harvest_entries: no source or state\n")
		endRun(1)
	}
	if !openLibraryToUpdate() {
		return
	}
	Library.ReadKeyNonDoublesFile()

	entries, ownedValues := sourceEntriesAsHarvest(in)
	syncState := openSyncState(in.State)
	defer syncState.close()
	Library.harvestSource = in.Source
	Library.harvestSourceDir = filepath.Dir(in.State)
	defer func() { Library.harvestSource = "" }()

	announceStep("Harvest from " + in.Source)
	plural := "ies"
	if len(entries) == 1 {
		plural = "y"
	}
	Library.Progress(ProgressHarvestParsed, len(entries), plural, in.Source)
	sourceKeys := make([]string, 0, len(entries))
	for _, e := range entries {
		sourceKeys = append(sourceKeys, e.Key)
	}
	entries = Library.prepareHarvestEntries(entries)
	Library.runHarvestLoop(entries, syncState)

	// Where each source entry went: its entry in the library, when resolved; one skipped as
	// a double of another of the source went where that one went.
	linked := map[string][]string{} // entry => source keys
	complete := true
	for _, sk := range sourceKeys {
		kept := sk
		if k, double := harvestSourceDoubles[sk]; double {
			kept = k
		}
		status := syncState.GetStatus(kept)
		switch {
		case status == "", strings.HasPrefix(status, "skip-content:"):
			complete = false // skipped for now: where it goes is not known yet, its entry keeps its values
		case !strings.Contains(status, ":"):
			key := Library.MapEntryKey(status)
			linked[key] = append(linked[key], sk)
		}
	}
	reportSourceDoubles(in.Source, linked)
	if len(in.Owned) > 0 && !Library.QuitWasRequested() {
		setSourceOwnedFields(in, linked, ownedValues, complete && !in.Additive)
	}
}

// reportSourceDoubles reports the source entries that resolved to one entry: doubles of the
// source (Zotero: two items of one paper), to be merged there.
func reportSourceDoubles(source string, linked map[string][]string) {
	keys := make([]string, 0, len(linked))
	for key, sourceKeys := range linked {
		if len(sourceKeys) > 1 {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	for _, key := range keys {
		sourceKeys := append([]string(nil), linked[key]...)
		sort.Strings(sourceKeys)
		emit(TMessage{Kind: "warning", Text: fmt.Sprintf("Doubles in %s: %s are all %s (one paper: merge them in the source)", source, strings.Join(sourceKeys, ", "), key)})
	}
}

// setSourceOwnedFields sets the source's own fields of the entries its entries resolved to:
// the union of their values, never challenged. After a complete run (every source entry
// resolved or ignored; none skipped for now) the values it covers are replaced, and an entry
// no source entry links to any more loses those; after an incomplete one, values are only added.
func setSourceOwnedFields(in TSourceEntries, linked map[string][]string, ownedValues map[string]map[string][]string, complete bool) {
	for _, field := range in.Owned {
		covered := func(v string) bool { return coveredValue(in.Covers, field, v) }
		for key, sourceKeys := range linked {
			values := TStringSetNew()
			for _, sk := range sourceKeys {
				values.Add(ownedValues[sk][field]...)
			}
			current := Library.EntryFieldValueity(key, field)
			for _, v := range splitOwned(current) {
				if !complete || !covered(v) { // a value of what the run does not cover stays
					values.Add(v)
				}
			}
			if value := joinOwned(values); value != current {
				setSourceOwnedField(in.Source, key, field, value)
			}
		}
		if !complete {
			continue
		}
		for _, key := range entriesWithField(field) {
			if _, still := linked[key]; still {
				continue
			}
			current := Library.EntryFieldValueity(key, field)
			values := TStringSetNew()
			for _, v := range splitOwned(current) {
				if !covered(v) {
					values.Add(v)
				}
			}
			if value := joinOwned(values); value != current {
				setSourceOwnedField(in.Source, key, field, value)
			}
		}
	}
}

// coveredValue tells whether a run covers an owned field's value (its Covers: the value is
// one of them, or below one: "RIDI" covers "RIDI/RIDI paper"); without Covers for the
// field, a run covers all its values.
func coveredValue(covers map[string][]string, field, v string) bool {
	prefixes, given := covers[field]
	if !given {
		return true
	}
	for _, p := range prefixes {
		if p = strings.TrimSuffix(p, "/"); v == p || strings.HasPrefix(v, p+"/") {
			return true
		}
	}
	return false
}

// setSourceOwnedField writes an owned field's value of an entry, with its source.
func setSourceOwnedField(source, key, field, value string) {
	Library.SetEntryFieldValue(key, field, value)
	Library.setLineage(key, field, value, source, false)
	bibEntriesModified = true
	if value == "" {
		Library.Progress("  %s: %s removed (no entry of %s links to it any more)", key, field, source)
	} else {
		Library.Progress("  %s: %s = %s", key, field, value)
	}
}

// entriesWithField are the keys of the entries that have a value for the field.
func entriesWithField(field string) []string {
	rows, err := bibQuery(`SELECT DISTINCT entry_key FROM bib_entries WHERE field = ? AND value != ''`, field)
	if err != nil {
		Library.Warning("Could not list the entries with %s: %s", field, err)
		return nil
	}
	defer rows.Close()
	var keys []string
	for rows.Next() {
		var key string
		if rows.Scan(&key) == nil {
			keys = append(keys, key)
		}
	}
	return keys
}

// agentHarvestEntries is the call harvest_entries: a plugin's entries of its source
// (its file: {"text", "owned", "entries"}), harvested in one job of the actions, its
// questions in the Dialogue tab; the state in <folder>/<name>.sync. Only a plugin of the
// settings may: it changes the library.
func agentHarvestEntries(s *TService, _ *sql.DB, a TAgentArgs) (any, error) {
	if clientPlugin(a.client) == "" {
		return nil, fmt.Errorf("harvest_entries: only a plugin of the settings may")
	}
	name := strings.TrimSpace(a.Name)
	if a.Folder == "" || name == "" || a.File == "" {
		return nil, fmt.Errorf("harvest_entries: give the folder, the name of its state, and the file of the entries")
	}
	data, err := os.ReadFile(a.File)
	if err != nil {
		return nil, fmt.Errorf("harvest_entries: %w", err)
	}
	var in TSourceEntries
	if err := json.Unmarshal(data, &in); err != nil {
		return nil, fmt.Errorf("harvest_entries: not a valid list of entries: %w", err)
	}
	in.Source = clientLabel(a.client)
	in.State = filepath.Join(a.Folder, name)
	tmp, err := os.CreateTemp("", "harvest_entries_*.json")
	if err != nil {
		return nil, err
	}
	if err := json.NewEncoder(tmp).Encode(in); err != nil {
		tmp.Close()
		os.Remove(tmp.Name()) //nolint:errcheck
		return nil, err
	}
	tmp.Close()
	id, code, stopped, err := agentRunAndWait(s, "Harvest from "+in.Source, []string{"-harvest_entries", tmp.Name()}, a.client, a.Folder)
	if err != nil {
		os.Remove(tmp.Name()) //nolint:errcheck
		return nil, err
	}
	out := map[string]any{"job": id, "exit": code}
	if stopped {
		out["stopped"] = true
	}
	return out, nil
}
