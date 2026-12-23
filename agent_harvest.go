/*
 *
 * Module:    BibTeX Library Manager
 * Package:   Main
 * Component: Agent interface: harvesting fields into an entry
 *
 * The agent call "harvest" (v30.451): a source's values of an entry's fields, harvested into
 * it as a bib file's entry is (-harvest): a value that differs is a challenge, decided with
 * the field's lineage as in any merge, its questions in the Dialogue tab; the entry's checks
 * follow, the double-entry check among them. For a plugin that syncs with a source of its
 * own (zotero_sync: what changed in Zotero since the last run; Erik, 2026-12-23: "sync mode,
 * where we apply data lineage as usual"). The call waits until the service is free, and then
 * until the harvest ends, as "check" does.
 *
 * Not on Lukani and not an MCP tool (agentNotTools): it puts questions to the person.
 *
 * Creator: Henderik A. Proper (e.proper@acm.org), Luxembourg, in collaboration with Claude.ai
 *
 */

package main

import (
	"database/sql"
	"fmt"
	"os"
	"sort"
	"strings"
)

func agentHarvest(s *TService, ro *sql.DB, a TAgentArgs) (any, error) {
	key := agentResolveKey(ro, a.Key)
	if key == "" {
		return nil, fmt.Errorf("no entry %q", a.Key)
	}
	entryType := strings.ToLower(strings.TrimSpace(a.Type))
	if entryType == "" {
		ro.QueryRow(`SELECT value FROM bib_entries WHERE entry_key = ? AND field = ?`, key, EntryTypeField).Scan(&entryType) //nolint:errcheck
	}
	text, skipped, err := agentHarvestBib(key, entryType, a.Fields)
	if err != nil {
		return nil, fmt.Errorf("harvest: %w", err)
	}
	f, err := os.CreateTemp(localDBFolder, stdinFilePrefix+"*.bib") // removed by the harvest (doHarvest)
	if err != nil {
		return nil, fmt.Errorf("harvest: %w", err)
	}
	if _, err := f.WriteString(text); err != nil {
		f.Close()           //nolint:errcheck
		os.Remove(f.Name()) //nolint:errcheck
		return nil, fmt.Errorf("harvest: %w", err)
	}
	f.Close() //nolint:errcheck
	id, code, stopped, err := agentRunAndWait(s, "Harvest into "+key, []string{"-harvest", f.Name()}, a.client)
	if err != nil {
		os.Remove(f.Name()) //nolint:errcheck
		return nil, fmt.Errorf("harvest: %w", err)
	}
	out := map[string]any{"job": id, "exit": code, "key": key}
	if stopped {
		out["stopped"] = true // the person stopped it: not all may be harvested
	}
	if len(skipped) > 0 {
		out["skipped"] = skipped
	}
	if now := agentResolveKey(ro, key); now != "" && now != key {
		out["key"], out["merged_from"] = now, key // merged into another entry
	}
	return out, nil
}

// agentHarvestBib is the entry as a bib file has it, under its own key, so that the harvest
// merges it into the entry; a value with unbalanced braces is left out (skipped).
func agentHarvestBib(key, entryType string, fields map[string]string) (string, []string, error) {
	if entryType == "" {
		return "", nil, fmt.Errorf("no entry type for %s", key)
	}
	names := make([]string, 0, len(fields))
	for f := range fields {
		names = append(names, f)
	}
	sort.Strings(names)
	var b strings.Builder
	var skipped []string
	fmt.Fprintf(&b, "@%s{%s,\n", entryType, key)
	for _, f := range names {
		v := strings.TrimSpace(fields[f])
		name := strings.ToLower(strings.TrimSpace(f))
		switch {
		case v == "" || name == "" || name == EntryTypeField:
			continue
		case !bracesBalanced(v) || strings.ContainsAny(name, " ,={}\"@"):
			skipped = append(skipped, f)
			continue
		}
		fmt.Fprintf(&b, "  %s = {%s},\n", name, v)
	}
	b.WriteString("}\n")
	return b.String(), skipped, nil
}

// bracesBalanced tells whether every { in v has its }, in order (a \{ or \} not counted).
func bracesBalanced(v string) bool {
	depth := 0
	for i := 0; i < len(v); i++ {
		switch {
		case v[i] == '\\':
			i++
		case v[i] == '{':
			depth++
		case v[i] == '}':
			depth--
			if depth < 0 {
				return false
			}
		}
	}
	return depth == 0
}
