/*
 *
 * Module:    bibdb_manager
 * Component:
 * - bibtex_get
 *
 * Implements -sync (primary) and the deprecated -get alias.
 *
 * -sync dispatches on the "mode" field in the sync config:
 *   "full"  — writes the entire library to the configured bib file
 *   ""/"pull" — subset export: reads <file_name>.map and writes matching entries
 *
 * Config is read from (in order):
 *   <base>.exchange/<basename>.config
 *   <base>.exchange/bib.config
 *   CWD/bib.config   (backward compat for the deprecated -get invocation)
 *
 * Creator: Henderik A. Proper (e.proper@acm.org), Luxembourg, in collaboration with Claude.ai
 *
 * Version of: 01.06.2026
 *
 */

package main

import (
	"bufio"
	"bytes"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// TBibGetConfig mirrors the sync config JSON file.
type TBibGetConfig struct {
	Mode                string   `json:"mode"`                // "full", "pull", or "" (default = pull)
	FileNames           string   `json:"file_names"`          // canonical: semicolon-separated list of file names
	FileName            string   `json:"file_name,omitempty"` // legacy alias for file_names (read-only); also used programmatically for single-file ops
	KeyMapping          bool     `json:"key_mapping"`         // true (default): use aliases from .keys; false: use canonical keys
	IncludeDOI          bool     `json:"include_doi"`
	IncludeISBN         bool     `json:"include_isbn"`
	IncludeDblp         bool     `json:"include_dblp"`
	IncludeResearchgate bool     `json:"include_researchgate"`
	IncludeAbstract     bool     `json:"include_abstract"` // follow: default off; other modes always on
	BiberMode           bool     `json:"biber_mode"`
	Shorten             bool     `json:"shorten"`
	ShortenFile         string   `json:"shorten_file"`
	IncludeURL          bool     `json:"include_url"`
	UrldateAsNote       bool     `json:"urldate_as_note"`
	Hyphenations        bool     `json:"hyphenations"`      // insert \- hints from global_folder/hyphenations.csv
	TrustKeyAliases     bool     `json:"trust_key_aliases"` // harvest: auto-accept key-alias matches without confirmation
	CollectKeys         bool     `json:"collect_keys"`      // harvest: add source keys to hints DB when unambiguous
	HarvestTransfer     string   `json:"harvest_transfer"`  // harvest: base name of target bib to append resolved keys into
	PruneResolved       bool     `json:"prune_resolved"`    // harvest: rewrite source bib keeping only pending/skip-content entries
	TrustedSubset       bool     `json:"trusted_subset"`    // subset: apply changes/adds/deletes without confirmation
	PDFFiles            string   `json:"pdf_files"`         // subset/full: "" | "global" | "local"
	Format              string   `json:"format"`            // output dialect: "bibdesk" (default) | "jabref"
	SyncGroups          []string `json:"groups"`            // group names to sync to main DB; all others stay local

	// Runtime-only (not serialised): all group assignments per canonical key, pre-built
	// from the .sync state before the write phase. When non-nil, entryGetString uses this
	// instead of Library.GroupEntries, so local (non-managed) groups are emitted too.
	entryGroups map[string][]string
}

// migrateRawConfigFileNames migrates "file_name" → "file_names" in a raw JSON map.
// When both keys are present their values are joined with ";".
// Returns true when the map was modified (write-back needed).
func migrateRawConfigFileNames(rawMap map[string]json.RawMessage) bool {
	legacyVal, hasLegacy := rawMap["file_name"]
	if !hasLegacy {
		return false
	}
	var legacy string
	json.Unmarshal(legacyVal, &legacy)
	if newVal, hasNew := rawMap["file_names"]; hasNew {
		var current string
		json.Unmarshal(newVal, &current)
		combined := strings.Trim(current+";"+legacy, ";")
		rawMap["file_names"], _ = json.Marshal(combined)
	} else {
		rawMap["file_names"] = legacyVal
	}
	delete(rawMap, "file_name")
	return true
}

// readBibGetConfig reads bib.config from the current working directory.
// Migrates "file_name" → "file_names" on first use (writes back the updated file).
// Fields absent from the JSON keep their defaults: include_doi=true,
// include_isbn=true, include_url=true, key_mapping=true, biber_mode=false,
// shorten=false, include_dblp=false, include_researchgate=false, urldate_as_note=false.
func readBibGetConfig() (TBibGetConfig, bool) {
	const path = "bib.config"
	data, err := os.ReadFile(path)
	if err != nil {
		messageln("Cannot read bib.config:", err)
		return TBibGetConfig{}, false
	}
	var rawMap map[string]json.RawMessage
	if err := json.Unmarshal(data, &rawMap); err != nil {
		messageln("Cannot parse bib.config:", err)
		return TBibGetConfig{}, false
	}
	needsWriteBack := migrateRawConfigFileNames(rawMap)
	if renameLegacyConfigKeys(rawMap) {
		needsWriteBack = true
	}

	// Seed all absent option fields so bib.config is fully self-documenting.
	// Per-file .config files inherit these and only need to specify overrides.
	for _, opt := range []struct {
		key string
		val json.RawMessage
	}{
		{"mode", json.RawMessage(`"harvest"`)},
		{"key_mapping", json.RawMessage(`true`)},
		{"include_doi", json.RawMessage(`true`)},
		{"include_isbn", json.RawMessage(`true`)},
		{"include_url", json.RawMessage(`true`)},
		{"include_dblp", json.RawMessage(`false`)},
		{"include_researchgate", json.RawMessage(`false`)},
		{"include_abstract", json.RawMessage(`false`)},
		{"biber_mode", json.RawMessage(`false`)},
		{"shorten", json.RawMessage(`false`)},
		{"shorten_file", json.RawMessage(`""`)},
		{"urldate_as_note", json.RawMessage(`false`)},
		{"hyphenations", json.RawMessage(`false`)},
		{"trust_key_aliases", json.RawMessage(`false`)},
		{"collect_keys", json.RawMessage(`false`)},
		{"harvest_transfer", json.RawMessage(`""`)},
		{"prune_resolved", json.RawMessage(`false`)},
		{"trusted_subset", json.RawMessage(`false`)},
		{"pdf_files", json.RawMessage(`""`)},
		{"format", json.RawMessage(`"bibdesk"`)},
		{"groups", json.RawMessage(`[]`)},
	} {
		if _, present := rawMap[opt.key]; !present {
			rawMap[opt.key] = opt.val
			needsWriteBack = true
		}
	}

	if needsWriteBack {
		if written, marshalErr := json.MarshalIndent(rawMap, "", "  "); marshalErr == nil {
			os.WriteFile(path, append(written, '\n'), 0644)
			data = written
		}
	}
	cfg := TBibGetConfig{
		KeyMapping:  true,
		IncludeDOI:  true,
		IncludeISBN: true,
		IncludeURL:  true,
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		messageln("Cannot parse bib.config:", err)
		return TBibGetConfig{}, false
	}
	if cfg.FileNames == "" {
		messageln("bib.config: file_names is required")
		return TBibGetConfig{}, false
	}
	return cfg, true
}

// TBibGetPair holds one row from the .keys file.
// When localKey is empty, the entry is a bare canonical key pending alias resolution.
type TBibGetPair struct {
	localKey     string
	canonicalKey string
}

// bootstrapKeysFromSync generates a .keys file when none exists but a .sync DB does.
// First tries sync_manifest (populated by prior follow-mode syncs). If that is empty
// (harvest→follow transition), falls back to sync_status source keys resolved against
// the live library — entries that were harvested will resolve; unprocessed ones are skipped.
// Returns the bootstrapped pairs, or nil when the .sync is absent or yields nothing.
func bootstrapKeysFromSync(fileName string) []TBibGetPair {
	syncPath := fileName + SyncDbExtension
	if !FileExists(syncPath) {
		return nil
	}
	sdb, err := openSyncDirect(syncPath)
	if err != nil {
		return nil
	}
	defer sdb.Close()

	writePairs := func(pairs []TBibGetPair, source string) []TBibGetPair {
		dbInteraction.Progress("Bootstrapping %s from %s (%d entries)",
			fileName+KeysFileExtension, source, len(pairs))
		rewriteKeysFile(fileName, pairs, true)
		return pairs
	}

	// Primary: sync_manifest — set during prior follow-mode syncs.
	if rows, err := sdb.Query(`SELECT canonical_key, output_key FROM sync_manifest ORDER BY canonical_key`); err == nil {
		seen := map[string]bool{}
		var pairs []TBibGetPair
		for rows.Next() {
			var canonical, output string
			if rows.Scan(&canonical, &output) != nil || canonical == "" || output == "" || seen[canonical] {
				continue
			}
			seen[canonical] = true
			pairs = append(pairs, TBibGetPair{output, canonical})
		}
		rows.Close()
		if len(pairs) > 0 {
			return writePairs(pairs, "sync manifest")
		}
	}

	// Fallback: sync_status source keys resolved via the library key mapping.
	// Handles the harvest→follow transition: source keys that were harvested
	// will resolve to a canonical key; unprocessed entries are naturally skipped.
	if rows, err := sdb.Query(`SELECT source_key FROM sync_status ORDER BY source_key`); err == nil {
		seen := map[string]bool{}
		var pairs []TBibGetPair
		for rows.Next() {
			var sourceKey string
			if rows.Scan(&sourceKey) != nil || sourceKey == "" {
				continue
			}
			resolved := Library.MapEntryKey(sourceKey)
			if resolved == sourceKey {
				if hint, ok := Library.AliasToKey.Get(sourceKey); ok {
					resolved = Library.MapEntryKey(hint)
				}
			}
			if !bibEntryExists(resolved) || seen[resolved] {
				continue
			}
			seen[resolved] = true
			pairs = append(pairs, TBibGetPair{sourceKey, resolved})
		}
		rows.Close()
		if len(pairs) > 0 {
			return writePairs(pairs, "sync status")
		}
	}

	return nil
}

// bootstrapKeysFromBib generates a .keys file from the entry keys in an existing
// .bib output file. Used in follow mode when no .keys file and no .sync DB are present:
// reads the bib file line by line, extracts @type{key, headers, resolves each key
// via the live library, and writes the result to <fileName>.keys.
// Returns the bootstrapped pairs, or nil when no .bib file exists or yields nothing.
func bootstrapKeysFromBib(fileName string) []TBibGetPair {
	f, err := os.Open(fileName + BibFileExtension)
	if err != nil {
		return nil
	}
	defer f.Close()

	seen := map[string]bool{}
	var pairs []TBibGetPair
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "@") {
			continue
		}
		braceIdx := strings.IndexByte(line, '{')
		if braceIdx < 0 {
			continue
		}
		entryType := strings.ToLower(strings.TrimSpace(line[1:braceIdx]))
		if entryType == "comment" || entryType == "preamble" || entryType == "string" {
			continue
		}
		rest := strings.TrimSpace(line[braceIdx+1:])
		commaIdx := strings.IndexByte(rest, ',')
		if commaIdx < 0 {
			continue
		}
		localKey := strings.TrimSpace(rest[:commaIdx])
		if localKey == "" || seen[localKey] {
			continue
		}
		resolved := Library.MapEntryKey(localKey)
		if resolved == localKey {
			if hint, ok := Library.AliasToKey.Get(localKey); ok {
				resolved = Library.MapEntryKey(hint)
			}
		}
		if !bibEntryExists(resolved) {
			continue
		}
		seen[resolved] = true
		pairs = append(pairs, TBibGetPair{localKey, resolved})
	}
	if len(pairs) == 0 {
		return nil
	}
	dbInteraction.Progress("Bootstrapping %s from existing bib file (%d entries)",
		fileName+KeysFileExtension, len(pairs))
	rewriteKeysFile(fileName, pairs, true)
	return pairs
}

// readKeysFile reads <fileName>.keys (local_key;canonical_key, or with the preferred
// alias as a third column, which is not used here).
// Lines without a ';' are bare canonical keys; localKey is left empty and
// the caller must resolve them against the open library.
// modified is true when a bare-key line was found (requiring a write-back).
// Migration from the legacy .map extension is handled externally by bib.sync.
func readKeysFile(fileName string) (pairs []TBibGetPair, modified bool, ok bool) {
	keysPath := fileName + KeysFileExtension

	if !FileExists(keysPath) {
		if bootstrapped := bootstrapKeysFromSync(fileName); bootstrapped != nil {
			return bootstrapped, false, true
		}
		return nil, false, true // absent is valid — treat as empty
	}

	rawCanonicalSeen := map[string]bool{}

	ok = processFile(keysPath, func(line string) {
		if !strings.Contains(line, csvDelimiter) {
			// Legacy space delimiter
			if strings.Contains(line, " ") {
				parts := strings.SplitN(line, " ", 2)
				local := strings.TrimSpace(parts[0])
				canonical := strings.TrimSpace(parts[1])
				if local == "" || canonical == "" {
					return
				}
				if rawCanonicalSeen[canonical] {
					messagef("WARNING: %s: %q appears more than once (first kept) — deduplicating\n", keysPath, canonical)
					modified = true // trigger rewrite to remove the duplicate
					return
				}
				rawCanonicalSeen[canonical] = true
				pairs = append(pairs, TBibGetPair{local, canonical})
				modified = true
				return
			}
			// Bare canonical key — will be resolved to alias;canonical by caller.
			bare := strings.TrimSpace(line)
			if bare != "" {
				pairs = append(pairs, TBibGetPair{"", bare})
				modified = true
			}
			return
		}
		local, canonical, _, _ := splitKeysLine(line)
		if local == "" || canonical == "" {
			return
		}
		if rawCanonicalSeen[canonical] {
			messagef("WARNING: %s: %q appears more than once (first kept) — deduplicating\n", keysPath, canonical)
			modified = true // trigger rewrite to remove the duplicate
			return
		}
		rawCanonicalSeen[canonical] = true
		pairs = append(pairs, TBibGetPair{local, canonical})
	})

	return
}

// rewriteKeysFile writes pairs back to <fileName>.keys.
// When keyMapping is true, each line is localKey;canonicalKey;preferredAlias.
// When keyMapping is false, each line is canonicalKey only.
func rewriteKeysFile(fileName string, pairs []TBibGetPair, keyMapping bool) {
	path := fileName + KeysFileExtension
	known := keysFilePreferred(path) // kept for an entry the library does not know
	FileRename(path, path+".old")
	f, err := os.Create(path)
	if err != nil {
		messageln("Cannot rewrite keys file:", err)
		return
	}
	defer f.Close()
	w := bufio.NewWriter(f)
	for _, p := range pairs {
		if keyMapping {
			preferred := Library.PreferredKey(p.canonicalKey)
			if preferred == "" && !bibEntryExists(p.canonicalKey) {
				preferred = known[p.canonicalKey]
			}
			w.WriteString(keysLine(p.localKey, p.canonicalKey, preferred) + "\n")
		} else {
			w.WriteString(p.canonicalKey + "\n")
		}
	}
	w.Flush()
}

// TSelectStatement is one parsed statement from a .select file.
type TSelectStatement struct {
	Kind   string   // "group", "groups", "name", "orcid", "contributor", "has_pdf", "only_these", "watched", "dblp_waived"
	Values []string // one or more quoted values (empty for bare-keyword operators)
}

// readSelectFile parses <fileName>.select. Each statement is:
//
//	group   "name";
//	groups  "name1" "name2";
//	name    "Canonical Author Name";
//	orcid   "0000-0001-2345-6789";
//	has_pdf;          (bare keyword — no values)
//	only_these;       (bare keyword — no values)
//
// Blank lines and lines starting with # are ignored.
// Returns (statements, fileExists).
func readSelectFile(fileName string) ([]TSelectStatement, bool) {
	selectPath := fileName + ".select"
	if !FileExists(selectPath) {
		return nil, false
	}
	var stmts []TSelectStatement
	var badLines []string
	processFile(selectPath, func(line string) {
		line = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(line), ";"))
		if line == "" || strings.HasPrefix(line, "#") {
			return
		}
		idx := strings.IndexByte(line, '"')
		if idx < 0 {
			// Bare-keyword operators (no quoted values).
			switch line {
			case "has_pdf", "only_these", "watched", "warnings", "dblp_waived":
				stmts = append(stmts, TSelectStatement{line, nil})
			default:
				badLines = append(badLines, line)
			}
			return
		}
		kind := strings.TrimSpace(line[:idx])
		rest := line[idx:]
		var values []string
		for {
			start := strings.IndexByte(rest, '"')
			if start < 0 {
				break
			}
			rest = rest[start+1:]
			end := strings.IndexByte(rest, '"')
			if end < 0 {
				break
			}
			v := rest[:end]
			if v != "" {
				values = append(values, v)
			}
			rest = rest[end+1:]
		}
		if kind != "" && len(values) > 0 {
			stmts = append(stmts, TSelectStatement{kind, values})
		} else {
			badLines = append(badLines, line)
		}
	})
	for _, bl := range badLines {
		messagef("WARNING: %s: unrecognised line (expected: kind \"value\";): %q\n", selectPath, bl)
	}
	return stmts, true
}

// expandSelectStmts resolves .select statements into a set of canonical library keys,
// excluding any keys already present in the explicit keys set.
// only_these and has_pdf (bare-keyword operators) are handled as follows:
//   - only_these: no-op here; caller uses selectOnlyThese to detect it.
//   - has_pdf: adds all library entries that have a non-empty local-url field.
func expandSelectStmts(stmts []TSelectStatement, alreadyIncluded map[string]bool) []string {
	seen := map[string]bool{}
	var extra []string
	add := func(key string) {
		if !alreadyIncluded[key] && !seen[key] {
			seen[key] = true
			extra = append(extra, key)
		}
	}
	for _, s := range stmts {
		switch s.Kind {
		case "group", "groups":
			for _, pattern := range s.Values {
				for grp, grpSet := range Library.GroupEntries {
					matched, err := filepath.Match(pattern, grp)
					if err != nil || !matched {
						continue
					}
					for key := range grpSet.Elements() {
						resolved := Library.MapEntryKey(key)
						if resolved == "" {
							resolved = key
						}
						add(resolved)
					}
				}
			}
		case "name":
			for _, name := range s.Values {
				orcid := resolveNameToORCID(name)
				var dblpKeys []string
				if orcid != "" {
					dblpKeys = readDblpORCIDEntries(orcid)
				} else {
					dblpKeys = readDblpPersonEntries(name)
				}
				for _, dk := range dblpKeys {
					if libKey := Library.LookupDBLPKey(dk); libKey != "" {
						add(libKey)
					}
				}
			}
		case "orcid":
			for _, orcid := range s.Values {
				for _, dk := range readDblpORCIDEntries(orcid) {
					if libKey := Library.LookupDBLPKey(dk); libKey != "" {
						add(libKey)
					}
				}
			}
		case "contributor":
			// Include all library entries in which the contributor appears as author/editor.
			for _, id := range s.Values {
				for _, key := range contributorEntryKeys(id) {
					resolved := Library.MapEntryKey(key)
					if resolved == "" {
						resolved = key
					}
					add(resolved)
				}
			}
		case "has_pdf":
			for key := range Library.PDFFiles {
				if resolved := Library.MapEntryKey(key); resolved != "" {
					add(resolved)
				} else {
					add(key)
				}
			}
		case "warnings":
			// Include all entries recorded in entry_warnings (primary and involved),
			// resolving through the key alias table.
			for _, key := range allEntryWarningKeys() {
				if resolved := Library.MapEntryKey(key); resolved != "" {
					add(resolved)
				} else {
					add(key)
				}
			}
		case "watched":
			// Select all library entries whose DBLP key belongs to a watched person.
			// Uses watchEntryDblpKeys which unions ORCID index + person-name index.
			// NOTE: when non-DBLP sources (ORCID direct, other databases) are added,
			// revisit this together with the watch script commands (see CHECKPOINT).
			watchPath := libraryBase() + scriptsFolderSuffix + "/watch"
			for _, w := range ReadWatchFile(watchPath) {
				for _, dk := range watchEntryDblpKeys(w) {
					if libKey := Library.LookupDBLPKey(dk); libKey != "" {
						add(libKey)
					}
				}
			}
		case "dblp_waived":
			Library.DblpWaived.ForEach(func(key string, _ bool) {
				if resolved := Library.MapEntryKey(key); resolved != "" {
					add(resolved)
				} else {
					add(key)
				}
			})
		}
	}
	return extra
}

// selectOnlyThese reports whether the select statements include the only_these operator,
// meaning the select file defines the complete output set (the .keys file is ignored).
func selectOnlyThese(stmts []TSelectStatement) bool {
	for _, s := range stmts {
		if s.Kind == "only_these" {
			return true
		}
	}
	return false
}

// TShortenMappings maps field name to an ordered list of (from, to) pairs.
type TShortenMappings map[string][][2]string

// readShortenMappingsFile reads a shorten-mappings CSV from the given file path.
func readShortenMappingsFile(path string) TShortenMappings {
	result := TShortenMappings{}
	processFile(path, func(line string) {
		if strings.HasPrefix(strings.TrimSpace(line), "#") {
			return
		}
		parts := strings.SplitN(line, csvDelimiter, 3)
		if len(parts) != 3 {
			return
		}
		field := strings.TrimSpace(parts[0])
		from := strings.TrimSpace(parts[1])
		to := strings.TrimSpace(parts[2])
		if field == "" || from == "" {
			return
		}
		result[field] = append(result[field], [2]string{from, to})
	})
	return result
}

// readShortenMappings loads shorten_mappings from the DB.
// Update via -import shorten_mappings; the DB is the primary source.
func readShortenMappings() TShortenMappings {
	return loadShortenMappingsFromDb()
}

// applyShorten applies shorten_mappings substitutions to a field value.
func applyShorten(mappings TShortenMappings, field, value string) string {
	for _, pair := range mappings[field] {
		value = strings.ReplaceAll(value, pair[0], pair[1])
	}
	return value
}

// mergeShortenMappings merges override into base: for each field, override entries
// replace base entries with the same "from" value; remaining base entries are kept first.
func mergeShortenMappings(base, override TShortenMappings) TShortenMappings {
	result := TShortenMappings{}
	for field, pairs := range base {
		overrideFroms := map[string]bool{}
		for _, p := range override[field] {
			overrideFroms[p[0]] = true
		}
		for _, p := range pairs {
			if !overrideFroms[p[0]] {
				result[field] = append(result[field], p)
			}
		}
	}
	for field, pairs := range override {
		result[field] = append(result[field], pairs...)
	}
	return result
}

// THyphenations maps lowercase word → word-with-\- hints (as stored in hyphenations.csv).
type THyphenations map[string]string

// readHyphenations loads hyphenations.csv from the local DB folder.
// Each line contains only the hinted form with \- markers; the original word
// is derived by stripping \- (e.g. "ma\-ni\-fe\-sto" → key "manifesto").
// Blank lines and lines starting with # are ignored.
func readHyphenations() THyphenations {
	result := THyphenations{}
	path := localDBFolder + "hyphenations.csv"
	if !mapExists(path) {
		return result
	}
	var bad []string
	processMap(path, func(line string) {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			return
		}
		stripped := strings.ReplaceAll(line, `\-`, "")
		if stripped == line {
			bad = append(bad, line)
			return
		}
		if stripped == "" {
			bad = append(bad, line)
			return
		}
		key := strings.ToLower(stripped)
		if existing, dup := result[key]; dup {
			messagef("WARNING: %s: duplicate entry for %q — keeping %q, ignoring %q\n", path, stripped, existing, line)
			return
		}
		result[key] = line
	})
	for _, bl := range bad {
		messagef("WARNING: %s: line has no \\- markers — skipped: %q\n", path, bl)
	}
	dbInteraction.Progress("Hyphenations: %d entr%s from %s", len(result), map[bool]string{true: "y", false: "ies"}[len(result) == 1], path)
	return result
}

// splitWordWrappers separates leading non-letter characters (e.g. `{`), the
// bare alphabetic core, and trailing non-letter characters (e.g. `},`).
func splitWordWrappers(word string) (prefix, bare, suffix string) {
	start := 0
	for start < len(word) {
		r, size := utf8.DecodeRuneInString(word[start:])
		if unicode.IsLetter(r) {
			break
		}
		start += size
	}
	end := len(word)
	for end > start {
		r, size := utf8.DecodeLastRuneInString(word[:end])
		if unicode.IsLetter(r) {
			break
		}
		end -= size
	}
	return word[:start], word[start:end], word[end:]
}

// applyHyphenation replaces words in value with their \- hinted forms.
// Leading/trailing wrapper characters (braces, punctuation) are preserved.
// Matching is case-insensitive; the case of the first letter is preserved.
func applyHyphenation(h THyphenations, value string) string {
	if len(h) == 0 {
		return value
	}
	words := strings.Fields(value)
	for i, word := range words {
		prefix, bare, suffix := splitWordWrappers(word)
		if bare == "" {
			continue
		}
		if hinted, ok := h[strings.ToLower(bare)]; ok {
			if len(bare) > 0 && unicode.IsUpper(rune(bare[0])) {
				r := []rune(hinted)
				if len(r) > 0 && unicode.IsLower(r[0]) {
					r[0] = unicode.ToUpper(r[0])
					hinted = string(r)
				}
			}
			words[i] = prefix + hinted + suffix
		}
	}
	return strings.Join(words, " ")
}

// hyphenateFields is the set of BibTeX fields where \- hints are applied.
// Limited to title fields where long compound words may cause line overflow.
var hyphenateFields = func() TStringSet {
	s := TStringSetNew()
	s.Add("title", "booktitle", "journal")
	return s
}()

// biberMonth maps month names and three-letter abbreviations to BibLaTeX integer strings.
var biberMonth = map[string]string{
	"January": "1", "jan": "1",
	"February": "2", "feb": "2",
	"March": "3", "mar": "3",
	"April": "4", "apr": "4",
	"May": "5", "may": "5",
	"June": "6", "jun": "6",
	"July": "7", "jul": "7",
	"August": "8", "aug": "8",
	"September": "9", "sep": "9",
	"October": "10", "oct": "10",
	"November": "11", "nov": "11",
	"December": "12", "dec": "12",
}

// biberEditionOrdinals maps ordinal strings to numeric strings.
var biberEditionOrdinals = map[string]string{
	"1st": "1", "2nd": "2", "3rd": "3", "4th": "4", "5th": "5",
	"6th": "6", "7th": "7", "8th": "8", "9th": "9", "10th": "10",
}

// applyBiberMode converts month and edition values to biber-friendly form.
// jabrefEscapePath escapes a file path for use inside a JabRef file = {:path:type} field.
// Backslash, colon and semicolon must be escaped with a preceding backslash.
func jabrefEscapePath(path string) string {
	path = strings.ReplaceAll(path, `\`, `\\`)
	path = strings.ReplaceAll(path, `:`, `\:`)
	path = strings.ReplaceAll(path, `;`, `\;`)
	return path
}

func applyBiberMode(field, value string) string {
	switch field {
	case "month":
		if abbr, ok := biberMonth[value]; ok {
			return abbr
		}
	case "edition":
		if num, ok := biberEditionOrdinals[value]; ok {
			return num
		}
	}
	return value
}

// bibEditorNoiseFields is the set of fields excluded from all content fingerprints
// (harvest, subset sync). Includes editor-injected housekeeping fields, local-url/file
// (derived from disk state), and groups (managed separately via syncGroupMembershipsFromBib
// and bib_groups — never stored in bib_entries, so the DB fingerprint never includes it).
var bibEditorNoiseFields = func() TStringSet {
	s := TStringSetNew()
	s.Add(
		LocalURLField,
		"groups",
		"date-added", "date-modified",
		"owner", "creationdate", "modificationdate",
		JabrefFileField,
		"bdsk-url-1", "bdsk-url-2", "bdsk-url-3", "bdsk-url-4", "bdsk-url-5",
		"bdsk-url-6", "bdsk-url-7", "bdsk-url-8", "bdsk-url-9",
		"bdsk-file-1", "bdsk-file-2", "bdsk-file-3", "bdsk-file-4", "bdsk-file-5",
		"bdsk-file-6", "bdsk-file-7", "bdsk-file-8", "bdsk-file-9",
	)
	return s
}()

// bibContentFingerprint returns an MD5 of all bibliographically meaningful field=value
// pairs in e. Fields are sorted before hashing so the result is independent of Go's
// random map iteration order. Editor-injected noise fields are excluded so that
// BibDesk/JabRef housekeeping writes do not falsely register as content changes.
// Used by both harvest and subset-sync change detection.
func bibContentFingerprint(e TBibTeXEntry) string {
	fields := make([]string, 0, len(e.Fields))
	for f, v := range e.Fields {
		if v != "" && !bibEditorNoiseFields.Contains(f) {
			fields = append(fields, f+"="+v)
		}
	}
	sort.Strings(fields)
	h := md5.Sum([]byte(strings.Join(fields, ";")))
	return hex.EncodeToString(h[:])
}

// bibGetNonExportFields is the set of fields never written to a get-output file.
// local-url and preferredalias are excluded here but allowed through for mode="subset"
// via explicit per-field checks in entryGetString.
var bibGetNonExportFields = func() TStringSet {
	s := TStringSetNew()
	s.Add(
		GroupsField, EntryTypeField,
		"date-added", "date-modified",
		"keywords", "repositum", // abstract: written when include_abstract (entryGetString)
		"owner", "creationdate", "modificationdate", JabrefFileField,
		"bdsk-url-1", "bdsk-url-2", "bdsk-url-3", "bdsk-url-4", "bdsk-url-5",
		"bdsk-url-6", "bdsk-url-7", "bdsk-url-8", "bdsk-url-9",
		"bdsk-file-1", "bdsk-file-2", "bdsk-file-3", "bdsk-file-4", "bdsk-file-5",
		"bdsk-file-6", "bdsk-file-7", "bdsk-file-8", "bdsk-file-9",
	)
	return s
}()

// entryGetString produces the BibTeX export string for one entry.
// outputKey is the local key used as the @Type{key} identifier.
// crossrefLocalKey is the local key of the crossref parent (empty if none).
// localFilesDir is the absolute path to the local .files/ folder for pdf_files="local"
// (empty string when local mode is not active).
func (l *TBibTeXLibrary) entryGetString(
	canonicalKey, outputKey, crossrefLocalKey, localFilesDir string,
	cfg TBibGetConfig,
	shorten TShortenMappings,
	hyphenations THyphenations,
) string {
	entry := loadEntryFromDb(canonicalKey)
	if !entry.Exists() {
		return ""
	}

	// Emit % WARNING: comment lines above the entry for each non-empty recorded warning.
	// Empty-warning rows (involved entries) produce no comment.
	result := ""
	for _, w := range entryWarningTexts(canonicalKey) {
		result += "% WARNING: " + w + "\n"
	}
	result += "@" + entry.EntryType() + "{" + outputKey + ",\n"

	// When urldate_as_note is set, fold urldate into the note field.
	var urldateNote string
	if cfg.UrldateAsNote {
		if urldate := entry.FieldValue("urldate"); urldate != "" {
			if note := entry.FieldValue("note"); note == "" {
				urldateNote = "Last visited on: " + urldate
			} else {
				urldateNote = note + ", last visited on: " + urldate
			}
		}
	}

	isSubset := cfg.Mode == "subset"

	for _, field := range BibTeXAllowedEntryFields[entry.EntryType()].Set().ElementsSorted() {
		if field == EntryTypeField {
			continue
		}
		if !isSubset {
			if bibGetNonExportFields.Contains(field) {
				continue
			}
			if field == LocalURLField && cfg.PDFFiles == "" {
				continue
			}
			if field == PreferredAliasField {
				continue
			}
			if !cfg.IncludeDOI && field == "doi" {
				continue
			}
			if !cfg.IncludeISBN && (field == "isbn" || field == "issn") {
				continue
			}
			if !cfg.IncludeDblp && field == DBLPField {
				continue
			}
			if !cfg.IncludeResearchgate && field == "researchgate" {
				continue
			}
		}

		// local-url / file: derived from PDFFiles map, never stored in DB.
		// BibDesk format emits local-url; JabRef format emits file = {:path:PDF}.
		if field == LocalURLField {
			if cfg.PDFFiles != "" && l.PDFFiles[canonicalKey] {
				if cfg.Format == "jabref" {
					var pdfPath string
					switch cfg.PDFFiles {
					case "global":
						pdfPath = l.FilesRoot + l.FilesFolder + canonicalKey + ".pdf"
					case "local":
						if localFilesDir != "" {
							// Relative path from bib directory: <stem>.files/<outputKey>.pdf
							pdfPath = filepath.Base(strings.TrimSuffix(localFilesDir, string(filepath.Separator))) +
								string(filepath.Separator) + outputKey + ".pdf"
						}
					}
					if pdfPath != "" {
						result += FormatBibTeXFieldAssignment("", "file", ":"+jabrefEscapePath(pdfPath)+":PDF")
					}
				} else {
					switch cfg.PDFFiles {
					case "global":
						result += FormatBibTeXFieldAssignment("", field, l.FilesRoot+l.FilesFolder+canonicalKey+".pdf")
					case "local":
						if localFilesDir != "" {
							result += FormatBibTeXFieldAssignment("", field, localFilesDir+outputKey+".pdf")
						}
					}
				}
			}
			continue
		}

		// abstract: kept apart (entry_abstracts), written when include_abstract.
		if field == AbstractField {
			if cfg.IncludeAbstract {
				if abs := entryAbstract(nil, canonicalKey); abs != "" {
					result += FormatBibTeXFieldAssignment("", field, abs)
				}
			}
			continue
		}

		value := entry.FieldValue(field)
		if value == "" {
			continue
		}

		// URL handling: when include_url is false, skip url unless urldate is present.
		if !isSubset && field == "url" && !cfg.IncludeURL {
			if entry.FieldValue("urldate") == "" {
				continue
			}
		}

		// urldate_as_note: suppress urldate and original note (written merged after loop).
		if cfg.UrldateAsNote && urldateNote != "" && (field == "urldate" || field == "note") {
			continue
		}

		// crossref: write the local key directly — skip MapEntryFieldValue because
		// it would resolve the local key back to the canonical via MapEntryKey.
		if field == "crossref" {
			if crossrefLocalKey != "" {
				result += FormatBibTeXFieldAssignment("", field, crossrefLocalKey)
			}
			continue
		}

		if cfg.Shorten {
			value = applyShorten(shorten, field, value)
		}
		if cfg.Hyphenations && hyphenateFields.Contains(field) {
			value = applyHyphenation(hyphenations, value)
		}

		mapped := l.MapEntryFieldValue(canonicalKey, field, value)
		// biber-mode conversion must be the last transformation: MapEntryFieldValue
		// applies stored field-value preferences (e.g. a prior "June" vs "6" conflict
		// resolved in a non-biber context, favouring the text form) that would
		// otherwise silently convert a freshly biber-ified value like "6" straight
		// back to "June" — defeating the whole point of biber mode.
		if cfg.BiberMode {
			mapped = applyBiberMode(field, mapped)
		}
		result += FormatBibTeXFieldAssignment("", field, mapped)
	}

	if urldateNote != "" {
		result += FormatBibTeXFieldAssignment("", "note", urldateNote)
	}

	// JabRef format: emit groups = {Group A, Group B} for each group this entry belongs to.
	// When cfg.entryGroups is set (subset sync with .sync DB populated), emit all groups
	// (managed + local) from that map. Otherwise fall back to Library.GroupEntries for
	// managed groups only (non-subset modes: pull, follow, full).
	if cfg.Format == "jabref" {
		var entryGroups []string
		if cfg.entryGroups != nil {
			entryGroups = cfg.entryGroups[canonicalKey]
		} else {
			for group, members := range l.GroupEntries {
				if !groupInScope(group, cfg.SyncGroups) {
					continue
				}
				if members.Set().Contains(canonicalKey) {
					entryGroups = append(entryGroups, group)
				}
			}
			sort.Strings(entryGroups)
		}
		if len(entryGroups) > 0 {
			result += FormatBibTeXFieldAssignment("", "groups", strings.Join(entryGroups, ", "))
		}
	}

	result += "}\n"
	return result
}

// doGetWithConfig implements the subset bib export with a pre-read config.
// baseDir is the directory used to resolve relative file_name paths; pass ""
// to resolve relative to the current working directory (deprecated -get behaviour).
// writePullSync performs the subset bib export assuming the library is already open.
// Returns the full list of (canonicalKey, outputKey) pairs written, including
// .select extras and auto-added crossref parents, for use by subset-sync fingerprinting.
func writePullSync(cfg TBibGetConfig, baseDir string) []TBibGetPair {
	resolveRelative := func(path string) string {
		if filepath.IsAbs(path) {
			return path
		}
		if baseDir != "" {
			return filepath.Join(baseDir, path)
		}
		cwd, err := os.Getwd()
		if err == nil {
			return filepath.Join(cwd, path)
		}
		return path
	}

	// Resolve the keys file path (base name without extension).
	mapFilePath := resolveRelative(cfg.FileName)

	pairs, keysModified, ok := readKeysFile(mapFilePath)
	if !ok {
		messageln("Cannot read keys file:", mapFilePath+KeysFileExtension)
		return nil
	}

	// Follow mode with no keys file and no sync DB: offer to bootstrap from
	// the existing bib file so a first follow sync does not produce an empty result.
	if cfg.Mode == "follow" && len(pairs) == 0 && !FileExists(mapFilePath+KeysFileExtension) {
		if bootstrapped := bootstrapKeysFromBib(mapFilePath); bootstrapped != nil {
			pairs = bootstrapped
		}
	}

	// Resolve all canonical keys through the key alias / oldies table.
	// Bare keys (localKey == "") are resolved to their preferred alias when
	// key_mapping is on; in no-mapping mode bare keys stay as canonical keys.
	resolvedSeen := map[string]string{} // canonical → first local key seen
	for i, p := range pairs {
		resolved := Library.MapEntryKey(p.canonicalKey)
		if resolved == p.canonicalKey {
			// Key didn't move through the alias table — try hints (preferred aliases, source keys).
			if hint, ok := Library.AliasToKey.Get(p.canonicalKey); ok {
				resolved = Library.MapEntryKey(hint)
			}
		}
		// The canonical key itself may be stale (e.g. the entry was merged/re-keyed
		// since this .keys file was last written), with nothing pointing forward from
		// it in either old_keys or key_aliases. Try the local (human-readable) key as
		// a hint instead — if that resolves to a live entry, register the stale
		// canonical as an oldie so future lookups resolve directly, without this
		// fallback.
		if !bibEntryExists(resolved) && p.localKey != "" {
			if hint, ok := Library.AliasToKey.Get(p.localKey); ok {
				if hinted := Library.MapEntryKey(hint); bibEntryExists(hinted) {
					Library.AddOldKey(resolved, hinted)
					resolved = hinted
				}
			}
		}
		pairs[i].canonicalKey = resolved
		if p.localKey == "" && cfg.KeyMapping {
			// Bare key: preserve the original key as the local alias unless it IS the
			// canonical (didn't move through any table), in which case upgrade to the
			// preferred alias so the output uses the human-readable form.
			localKey := p.canonicalKey
			if localKey == resolved {
				if preferred := Library.PreferredKey(resolved); preferred != "" {
					localKey = preferred
				}
			}
			pairs[i].localKey = localKey
			keysModified = true
		}
		if pairs[i].localKey != p.localKey || pairs[i].canonicalKey != p.canonicalKey {
			keysModified = true
		}
		// When key_mapping is off, any two-column pair must be rewritten as single-column.
		if !cfg.KeyMapping && p.localKey != "" {
			keysModified = true
		}
		// Homonym check: warn when the same canonical maps to more than one local key.
		if firstLocal, seen := resolvedSeen[resolved]; seen {
			if firstLocal == pairs[i].localKey {
				// Exact duplicate (same local key and same canonical) — silently remove.
				pairs[i] = TBibGetPair{}
				keysModified = true
			} else {
				// Different local keys for the same canonical — warn, keep both.
				Library.Warning(WarningKeysFileDuplicateCanonical, mapFilePath+KeysFileExtension, resolved, firstLocal, pairs[i].localKey)
			}
		} else {
			resolvedSeen[resolved] = pairs[i].localKey
		}
	}
	// Remove skip-marked entries.
	filtered := pairs[:0]
	for _, p := range pairs {
		if p.canonicalKey != "" {
			filtered = append(filtered, p)
		}
	}
	pairs = filtered

	// Warn about keys that resolved but point to entries absent from the library.
	for _, p := range pairs {
		if !bibEntryExists(p.canonicalKey) {
			Library.Warning(WarningKeysFileUnknownKey, mapFilePath+KeysFileExtension, p.canonicalKey, p.localKey)
		}
	}

	if cfg.KeyMapping && !keysModified {
		keysModified = preferredOutOfDate(mapFilePath+KeysFileExtension, pairs)
	}
	if keysModified {
		rewriteKeysFile(mapFilePath, pairs, cfg.KeyMapping)
	}

	// Expand .select statements into additional canonical keys.
	selectStmts, selectFileFound := readSelectFile(mapFilePath)

	// When only_these is present, the select file defines the complete output set.
	// The .keys file is ignored — clear pairs so all entries come from the select expansion.
	if selectOnlyThese(selectStmts) {
		pairs = nil
		keysModified = false
	}

	explicitKeys := map[string]bool{}
	for _, p := range pairs {
		explicitKeys[p.canonicalKey] = true
	}
	extraCanonicals := expandSelectStmts(selectStmts, explicitKeys)

	// Progress: file name, all options, source counts.
	{
		on := func(b bool) string {
			if b {
				return "on"
			}
			return "off"
		}
		modeLabel := cfg.Mode
		if modeLabel == "" {
			modeLabel = "pull"
		}
		dbInteraction.Progress("\nSync %s: %s", modeLabel, cfg.FileName)
		dbInteraction.Progress("  doi=%-3s  isbn=%-3s  url=%-3s  dblp=%-3s  researchgate=%-3s  key_mapping=%-3s",
			on(cfg.IncludeDOI), on(cfg.IncludeISBN), on(cfg.IncludeURL), on(cfg.IncludeDblp), on(cfg.IncludeResearchgate), on(cfg.KeyMapping))
		dbInteraction.Progress("  biber=%-3s  shorten=%-3s  urldate_as_note=%-3s  hyphenations=%-3s  fix=%-3s  format=%s",
			on(cfg.BiberMode), on(cfg.Shorten), on(cfg.UrldateAsNote), on(cfg.Hyphenations), on(cmdFix), cfg.Format)
		dbInteraction.Progress("  Keys  : %d entr%s from %s", len(pairs), map[bool]string{true: "y", false: "ies"}[len(pairs) == 1], mapFilePath+KeysFileExtension)
		if selectFileFound {
			dbInteraction.Progress("  Select: %d statement(s) → %d extra entr%s from %s", len(selectStmts), len(extraCanonicals), map[bool]string{true: "y", false: "ies"}[len(extraCanonicals) == 1], mapFilePath+".select")
		}
	}

	var shorten TShortenMappings
	if cfg.Shorten {
		shorten = readShortenMappings()
		if cfg.ShortenFile != "" {
			localPath := resolveRelative(cfg.ShortenFile)
			shorten = mergeShortenMappings(shorten, readShortenMappingsFile(localPath))
		}
	}

	var hyphenations THyphenations
	if cfg.Hyphenations {
		hyphenations = readHyphenations()
	}

	// Build canonical->outputKey index from explicit .keys pairs.
	// When key_mapping=false, canonical keys are used as output keys throughout.
	canonicalToLocal := map[string]string{}
	for _, p := range pairs {
		outputKey := p.localKey
		if !cfg.KeyMapping {
			outputKey = p.canonicalKey
		}
		canonicalToLocal[p.canonicalKey] = outputKey
	}

	// Convert .select extras to TBibGetPair and register in canonicalToLocal.
	var extraPairs []TBibGetPair
	for _, canonical := range extraCanonicals {
		outputKey := canonical
		if cfg.KeyMapping {
			if preferred := Library.PreferredKey(canonical); preferred != "" {
				outputKey = preferred
			}
		}
		extraPairs = append(extraPairs, TBibGetPair{outputKey, canonical})
		canonicalToLocal[canonical] = outputKey
	}
	sort.Slice(extraPairs, func(i, j int) bool { // by key: the same file at every sync
		a, b := extraPairs[i], extraPairs[j]
		return a.localKey < b.localKey || a.localKey == b.localKey && a.canonicalKey < b.canonicalKey
	})

	// Follow mode: build entryGroups from managed groups (Library.GroupEntries) plus
	// local groups mirrored into the follow bib's .sync DB by the harvest phase.
	if cfg.Mode == "follow" && cfg.entryGroups == nil {
		keysBasePath := resolveRelative(cfg.FileName)
		followSync := openSyncState(keysBasePath)
		cfg.entryGroups = buildEntryGroupsForFollow(followSync, canonicalToLocal)
		if followSync != nil {
			followSync.close()
		}
	}

	// Collect crossref parents not already covered and auto-add them.
	type autoParent struct {
		localKey     string
		canonicalKey string
	}
	var autoParents []autoParent
	autoParentLocal := map[string]string{}

	allCoveredCanonicalsIncludingExtras := make([]string, 0, len(canonicalToLocal))
	for c := range canonicalToLocal {
		allCoveredCanonicalsIncludingExtras = append(allCoveredCanonicalsIncludingExtras, c)
	}
	for _, resolved := range allCoveredCanonicalsIncludingExtras {
		crossref := Library.EntryFieldValueity(resolved, "crossref")
		if crossref == "" {
			continue
		}
		resolvedCrossref := Library.MapEntryKey(crossref)
		if resolvedCrossref == "" {
			resolvedCrossref = crossref
		}
		if _, inMap := canonicalToLocal[resolvedCrossref]; inMap {
			continue
		}
		if _, alreadyAuto := autoParentLocal[resolvedCrossref]; alreadyAuto {
			continue
		}
		localKey := resolvedCrossref
		if cfg.KeyMapping {
			if preferred := Library.PreferredKey(resolvedCrossref); preferred != "" {
				localKey = preferred
			}
		}
		autoParentLocal[resolvedCrossref] = localKey
		autoParents = append(autoParents, autoParent{localKey, resolvedCrossref})
	}
	// By key: the same file at every sync (they were collected over a map).
	sort.Slice(autoParents, func(i, j int) bool {
		a, b := autoParents[i], autoParents[j]
		return a.localKey < b.localKey || a.localKey == b.localKey && a.canonicalKey < b.canonicalKey
	})

	// effectiveLocalKey returns the output key for a canonical used in a crossref field.
	effectiveLocalKey := func(canonical string) string {
		if lk, ok := canonicalToLocal[canonical]; ok {
			return lk
		}
		if lk, ok := autoParentLocal[canonical]; ok {
			return lk
		}
		return canonical
	}

	// Write output file.
	outPath := resolveRelative(cfg.FileName + BibFileExtension)

	// Compute local files dir and sync PDFs before writing (pdf_files="local").
	localFilesDir := ""
	if cfg.PDFFiles == "local" {
		stem := strings.TrimSuffix(outPath, BibFileExtension)
		localFilesDir = stem + ".files/"
		localTrashDir := stem + ".trash/"
		allOutputPairs := make([]TBibGetPair, 0, len(pairs)+len(extraPairs)+len(autoParents))
		for _, p := range pairs {
			allOutputPairs = append(allOutputPairs, TBibGetPair{canonicalToLocal[p.canonicalKey], p.canonicalKey})
		}
		for _, p := range extraPairs {
			allOutputPairs = append(allOutputPairs, p)
		}
		for _, ap := range autoParents {
			allOutputPairs = append(allOutputPairs, TBibGetPair{ap.localKey, ap.canonicalKey})
		}
		Library.syncLocalPDFs(localFilesDir, localTrashDir, allOutputPairs, cfg.TrustedSubset)
	}

	// Build new content into a buffer so we can MD5 it before touching the file.
	var buf bytes.Buffer
	w := bufio.NewWriter(&buf)

	if cfg.Mode != "subset" {
		w.WriteString("%\n% THIS FILE IS AUTOMATICALLY GENERATED.\n% THEREFORE, DO NOT EDIT THIS FILE!!\n%\n\n")
	}

	// writeOneEntry emits entry + blank separator; skips entirely when the entry no longer exists.
	writeOneEntry := func(canonical, outputKey, crossrefLocal string) {
		s := Library.entryGetString(canonical, outputKey, crossrefLocal, localFilesDir, cfg, shorten, hyphenations)
		if s != "" {
			w.WriteString(s)
			w.WriteString("\n")
		}
	}

	// writeEntry emits one entry, resolving its crossref to an output key.
	writeEntry := func(canonical, outputKey string) {
		crossref := Library.EntryFieldValueity(canonical, "crossref")
		crossrefLocal := ""
		if crossref != "" {
			resolvedCrossref := Library.MapEntryKey(crossref)
			if resolvedCrossref == "" {
				resolvedCrossref = crossref
			}
			crossrefLocal = effectiveLocalKey(resolvedCrossref)
		}
		writeOneEntry(canonical, outputKey, crossrefLocal)
	}

	// Non-bookish entries first (children before parents): explicit .keys pairs then .select extras.
	for _, p := range pairs {
		if !BibTeXBookish.Contains(Library.EntryType(p.canonicalKey)) {
			writeEntry(p.canonicalKey, canonicalToLocal[p.canonicalKey])
		}
	}
	for _, p := range extraPairs {
		if !BibTeXBookish.Contains(Library.EntryType(p.canonicalKey)) {
			writeEntry(p.canonicalKey, p.localKey)
		}
	}

	// Bookish entries: explicit .keys pairs then .select extras.
	for _, p := range pairs {
		if BibTeXBookish.Contains(Library.EntryType(p.canonicalKey)) {
			writeOneEntry(p.canonicalKey, canonicalToLocal[p.canonicalKey], "")
		}
	}
	for _, p := range extraPairs {
		if BibTeXBookish.Contains(Library.EntryType(p.canonicalKey)) {
			writeOneEntry(p.canonicalKey, p.localKey, "")
		}
	}

	// Auto-added crossref parents.
	for _, ap := range autoParents {
		writeOneEntry(ap.canonicalKey, ap.localKey, "")
	}

	// Trailing format block: group definitions.
	// For BibDesk: emit @comment{BibDesk Static Groups{...}} (subset-only; entry-based groups
	// have no place in non-subset bibs since the full library is not present).
	// For JabRef: emit jabref-meta: databaseType + grouping block for any bib mode.
	if cfg.Format == "jabref" {
		// Always emit the database type declaration first.
		w.WriteString("@" + CommentEntryType + "{jabref-meta: databaseType:bibtex;}\n\n")

		// Carry through any other jabref-meta blocks verbatim (content selectors, etc.).
		for _, block := range Library.jabrefMetaBlocks {
			w.WriteString(block)
			w.WriteString("\n\n")
		}

		// Always replay the jabref-meta grouping block verbatim — never touch it.
		// Group membership is managed via the groups field on individual entries only.
		if Library.jabrefGroupingBlock != "" {
			w.WriteString(Library.jabrefGroupingBlock)
			w.WriteString("\n\n")
		}
	} else if cfg.Mode == "subset" {
		// Carry through any non-static-groups BibDesk blocks verbatim.
		for _, block := range Library.bibdeskMetaBlocks {
			w.WriteString(block)
			w.WriteString("\n\n")
		}
		{
			// BibDesk static groups — restricted to entries written here.
			// When cfg.entryGroups is set, invert it to group → output keys (all groups,
			// managed + local). Otherwise fall back to Library.GroupEntries (managed only).
			outputKeyFor := func(canonical string) string {
				if k, ok := canonicalToLocal[canonical]; ok {
					return k
				}
				if k, ok := autoParentLocal[canonical]; ok {
					return k
				}
				return ""
			}
			type groupRow struct{ name, keys string }
			var rows []groupRow
			if cfg.entryGroups != nil {
				groupToKeys := map[string][]string{}
				for canonKey, groups := range cfg.entryGroups {
					if outKey := outputKeyFor(canonKey); outKey != "" {
						for _, g := range groups {
							groupToKeys[g] = append(groupToKeys[g], outKey)
						}
					}
				}
				// Ensure every managed group appears even when it has no members in scope.
				bibMappings := parseGroupMappings(cfg.SyncGroups)
				for dbGroup := range Library.GroupEntries {
					if localGroup := dbGroupToLocal(dbGroup, bibMappings); localGroup != "" {
						if _, exists := groupToKeys[localGroup]; !exists {
							groupToKeys[localGroup] = nil
						}
					}
				}
				for g, outKeys := range groupToKeys {
					sort.Strings(outKeys)
					rows = append(rows, groupRow{g, strings.Join(outKeys, ",")})
				}
			} else {
				for group, members := range Library.GroupEntries {
					if !groupInScope(group, cfg.SyncGroups) {
						continue
					}
					var outputKeys []string
					for key := range members.Elements() {
						if outKey := outputKeyFor(Library.MapEntryKey(key)); outKey != "" {
							outputKeys = append(outputKeys, outKey)
						}
					}
					// Always emit managed groups, even when empty.
					sort.Strings(outputKeys)
					rows = append(rows, groupRow{group, strings.Join(outputKeys, ",")})
				}
			}
			if len(rows) > 0 {
				sort.Slice(rows, func(i, j int) bool { return rows[i].name < rows[j].name })
				w.WriteString("@" + CommentEntryType + "{BibDesk Static Groups{\n")
				w.WriteString("<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n")
				w.WriteString("<!DOCTYPE plist PUBLIC \"-//Apple//DTD PLIST 1.0//EN\" \"http://www.apple.com/DTDs/PropertyList-1.0.dtd\">\n")
				w.WriteString("<plist version=\"1.0\">\n<array>\n")
				for _, r := range rows {
					w.WriteString("\t<dict>\n\t\t<key>group name</key>\n\t\t<string>" + r.name + "</string>\n")
					w.WriteString("\t\t<key>keys</key>\n\t\t<string>" + r.keys + "</string>\n\t</dict>\n")
				}
				w.WriteString("</array>\n</plist>\n}}\n\n")
			}
		}
	}

	w.Flush()
	newContent := buf.Bytes()
	h := md5.New()
	h.Write(newContent)
	newMD5 := hex.EncodeToString(h.Sum(nil))

	md5Path := outPath + ".md5"

	// For pull/follow mode: check whether the bib was manually edited since last generation.
	// Subset mode owns its bib and always overwrites — MD5 check skipped.
	// Follow mode also always overwrites but warns loudly (it owns the file; edits are mistakes).
	// Pull mode asks before overwriting.
	if cfg.Mode != "subset" {
		if existingData, errRead := os.ReadFile(outPath); errRead == nil {
			if storedMD5bytes, errMD5 := os.ReadFile(md5Path); errMD5 == nil {
				storedMD5 := strings.TrimSpace(string(storedMD5bytes))
				hExisting := md5.New()
				hExisting.Write(existingData)
				existingMD5 := hex.EncodeToString(hExisting.Sum(nil))
				if existingMD5 != storedMD5 {
					if cfg.Mode == "follow" {
						Reporting.Warning("Follow mode: %s was edited manually — overwriting (do not edit this file)", outPath)
					} else if !Reporting.WarningYesNoQuestion(QuestionGetBibOverwrite, WarningGetBibFileModified, outPath) {
						return nil
					}
				}
			}
		}
	}

	Reporting.Progress(ProgressWritingGetBib, outPath)

	if err := os.MkdirAll(filepath.Dir(outPath), 0755); err != nil {
		messageln("Cannot create output directory:", err)
		endRun(1)
	}

	// Follow mode: emit verbatim sync_harvest entries from the .sync DB.
	if cfg.Mode == "follow" {
		keysBase := resolveRelative(cfg.FileName)
		if followSync := openSyncState(keysBase); followSync != nil {
			harvests := followSync.AllHarvestEntries()
			followSync.close()
			if len(harvests) > 0 {
				newContent = append(newContent, '\n')
				for _, we := range harvests {
					newContent = append(newContent, fmt.Sprintf("@%s{%s,\n", we.EntryType, we.SourceKey)...)
					fields := make([]string, 0, len(we.Fields))
					for f := range we.Fields {
						fields = append(fields, f)
					}
					sort.Strings(fields)
					for _, f := range fields {
						newContent = append(newContent, fmt.Sprintf("  %-16s = {%s},\n", f, we.Fields[f])...)
					}
					newContent = append(newContent, "}\n\n"...)
				}
				Reporting.Progress("  Harvest : %d verbatim entries from .sync DB", len(harvests))
			}
		}
	}

	if err := os.WriteFile(outPath, newContent, 0644); err != nil {
		messageln("Cannot write output file:", err)
		endRun(1)
	}

	// Subset mode owns its bib and always regenerates it — no manual-edit detection needed.
	if cfg.Mode != "subset" {
		if err := os.WriteFile(md5Path, []byte(newMD5+"\n"), 0644); err != nil {
			messageln("Cannot write MD5 file:", err)
		}
	}

	// Return only pairs that were actually written (entry exists in library).
	// Entries deleted during subset phase 1 must not appear in the keys file or state.
	allPairs := make([]TBibGetPair, 0, len(pairs)+len(extraPairs)+len(autoParents))
	for _, p := range pairs {
		if bibEntryExists(p.canonicalKey) {
			allPairs = append(allPairs, p)
		}
	}
	for _, p := range extraPairs {
		if bibEntryExists(p.canonicalKey) {
			allPairs = append(allPairs, p)
		}
	}
	for _, ap := range autoParents {
		if bibEntryExists(ap.canonicalKey) {
			allPairs = append(allPairs, TBibGetPair{ap.localKey, ap.canonicalKey})
		}
	}
	return allPairs
}

// doGetWithConfig opens the library and runs a pull sync.
func doGetWithConfig(cfg TBibGetConfig, baseDir string) {
	if !openLibraryToReport() {
		return
	}
	writePullSync(cfg, baseDir)
}

// defaultSyncConfig returns a TBibGetConfig with sensible defaults.
func defaultSyncConfig() TBibGetConfig {
	return TBibGetConfig{KeyMapping: true, IncludeDOI: true, IncludeISBN: true, IncludeURL: true}
}

// renameLegacyConfigKeys gives a bib.config's settings named before step 22.4d their
// new names (trust_hints, as it was called, becomes trust_key_aliases), and tells whether it did.
func renameLegacyConfigKeys(rawMap map[string]json.RawMessage) bool {
	renamed := false
	for old, now := range map[string]string{"trust_hints": "trust_key_aliases"} {
		if v, ok := rawMap[old]; ok {
			if _, has := rawMap[now]; !has {
				rawMap[now] = v
			}
			delete(rawMap, old)
			renamed = true
		}
	}
	return renamed
}

// applyJSONOverlay unmarshals data into cfg, overriding only the fields present
// in the JSON. Returns false and prints an error when the JSON is malformed.
func applyJSONOverlay(cfg *TBibGetConfig, data []byte, path string) bool {
	if err := json.Unmarshal(data, cfg); err != nil {
		messagef("Cannot parse %s: %s\n", path, err)
		return false
	}
	return true
}

// validPDFFiles tells whether v is a value of the pdf_files option.
func validPDFFiles(v string) bool { return v == "" || v == "global" || v == "local" }

// enforceInfoPolicy silently resets information-limiting options to their permissive
// defaults for subset and full modes. Only follow mode may restrict output fields.
func enforceInfoPolicy(cfg TBibGetConfig) TBibGetConfig {
	if cfg.Mode != "follow" {
		cfg.IncludeDOI = true
		cfg.IncludeISBN = true
		cfg.IncludeURL = true
		cfg.IncludeDblp = true
		cfg.IncludeResearchgate = true
		cfg.IncludeAbstract = true
		cfg.UrldateAsNote = false
		cfg.BiberMode = false
		cfg.Shorten = false
	}
	return cfg
}

// readFileConfig reads the per-file sync config for a single bib file and overlays
// it on baseCfg. If the file exists but has no "mode" key, "harvest" is written back.
// If the file does not exist, baseCfg is returned with mode defaulting to "pull".
func readFileConfig(baseCfg TBibGetConfig, name, baseDir string) (TBibGetConfig, bool) {
	cfgPath := filepath.Join(baseDir, name+ConfigFileExtension)
	cfg := baseCfg
	cfg.FileName = name // default: file name matches config name

	rawData, err := os.ReadFile(cfgPath)
	if err != nil {
		// No per-file config; default mode to "pull".
		if cfg.Mode == "" {
			cfg.Mode = "pull"
		}
		return cfg, true
	}

	// Parse raw JSON to detect absent keys before overlay.
	var rawMap map[string]json.RawMessage
	if jsonErr := json.Unmarshal(rawData, &rawMap); jsonErr != nil {
		messagef("Cannot parse %s: %s\n", cfgPath, jsonErr)
		return TBibGetConfig{}, false
	}
	renameLegacyConfigKeys(rawMap) // an overlay is not written back: read under its new name

	// file_name and file_names are not meaningful in per-file configs — warn and strip.
	for _, key := range []string{"file_name", "file_names"} {
		if _, has := rawMap[key]; has {
			messagef("WARNING: %s: %q is not allowed in a per-file config (ignored; using %q)\n", cfgPath, key, name)
			delete(rawMap, key)
		}
	}

	needsWriteBack := false

	// Write "mode": "harvest" back when absent (inherits bib.config default).
	if _, hasMode := rawMap["mode"]; !hasMode {
		cfg.Mode = "harvest"
		rawMap["mode"] = json.RawMessage(`"harvest"`)
		needsWriteBack = true
	}

	// Seed pdf_files="global" for subset configs that predate this field.
	if _, hasPDFFiles := rawMap["pdf_files"]; !hasPDFFiles {
		var modeStr string
		if modeRaw, hasMode := rawMap["mode"]; hasMode {
			json.Unmarshal(modeRaw, &modeStr) //nolint:errcheck
		}
		if modeStr == "subset" {
			rawMap["pdf_files"] = json.RawMessage(`"global"`)
			needsWriteBack = true
		}
	}

	// Strip options from rawMap whose value matches the bib.config default — per-file
	// configs should only contain overrides. "mode" is always kept since it is the
	// primary per-file identifier.
	defaultsData, _ := json.Marshal(baseCfg)
	var defaultsMap map[string]json.RawMessage
	json.Unmarshal(defaultsData, &defaultsMap) //nolint:errcheck
	for key, val := range rawMap {
		if key == "mode" {
			continue // always kept: mode is the primary per-file identifier
		}
		if defVal, inDefaults := defaultsMap[key]; inDefaults {
			if string(val) == string(defVal) {
				delete(rawMap, key)
				needsWriteBack = true
			}
		}
	}

	// Rebuild clean rawData for overlay (file_name/file_names already stripped).
	cleanData, marshalErr := json.Marshal(rawMap)
	if marshalErr != nil {
		messagef("Cannot re-encode %s: %s\n", cfgPath, marshalErr)
		return TBibGetConfig{}, false
	}

	if !applyJSONOverlay(&cfg, cleanData, cfgPath) {
		return TBibGetConfig{}, false
	}

	// Per-file operations always use the config file's own name.
	cfg.FileName = name

	if needsWriteBack {
		if data, marshalErr2 := json.MarshalIndent(rawMap, "", "  "); marshalErr2 == nil {
			os.WriteFile(cfgPath, append(data, '\n'), 0644)
		}
	}

	return cfg, true
}

// buildSyncBibContent renders the full library to a byte slice with a progress spinner.
// Non-bookish entries first (crossref-friendly), then bookish — same order as WriteBibTeXFile.
// local-url is derived from Library.PDFFiles; absolute paths are emitted for each key that has a PDF.
func buildSyncBibContent(label string, entryTypes map[string]string) []byte {
	total := len(entryTypes)
	ticker := Library.NewProgressTicker(fmt.Sprintf(ProgressBuildingSyncBib, label), total)

	var buf bytes.Buffer
	w := bufio.NewWriter(&buf)

	entries := make([]string, 0, total) // by key: the same file at every sync
	for entry := range entryTypes {
		entries = append(entries, entry)
	}
	sort.Strings(entries)
	for _, entry := range entries {
		entryType := entryTypes[entry]
		if ticker.WasAborted() {
			break
		}
		if !BibTeXBookish.Contains(entryType) {
			w.WriteString(Library.EntryString(entry, ""))
			w.WriteString("\n")
			ticker.Step()
		}
	}
	for _, entry := range entries {
		entryType := entryTypes[entry]
		if ticker.WasAborted() {
			break
		}
		if BibTeXBookish.Contains(entryType) {
			w.WriteString(Library.EntryString(entry, ""))
			w.WriteString("\n")
			ticker.Step()
		}
	}
	for _, comment := range Library.Comments {
		w.WriteString("@" + CommentEntryType + "{" + comment + "}\n\n")
	}
	// BibDesk static groups — sorted for deterministic output.
	if len(Library.GroupEntries) > 0 {
		type groupRow struct{ name, keys string }
		var groupRows []groupRow
		for group, members := range Library.GroupEntries {
			var outKeys []string
			for key := range members.Elements() {
				outKeys = append(outKeys, Library.MapEntryKey(key))
			}
			sort.Strings(outKeys)
			groupRows = append(groupRows, groupRow{group, strings.Join(outKeys, ",")})
		}
		sort.Slice(groupRows, func(i, j int) bool { return groupRows[i].name < groupRows[j].name })
		w.WriteString("@" + CommentEntryType + "{BibDesk Static Groups{")
		w.WriteString("<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n")
		w.WriteString("<!DOCTYPE plist PUBLIC \"-//Apple//DTD PLIST 1.0//EN\" \"http://www.apple.com/DTDs/PropertyList-1.0.dtd\">\n")
		w.WriteString("<plist version=\"1.0\">\n<array>\n")
		for _, r := range groupRows {
			w.WriteString("\t<dict>\n\t\t<key>group name</key>\n\t\t<string>" + r.name + "</string>\n")
			w.WriteString("\t\t<key>keys</key>\n\t\t<string>" + r.keys + "</string>\n\t</dict>\n")
		}
		w.WriteString("</array>\n</plist>\n}}\n\n")
	}

	w.Flush()
	ticker.Done()
	return buf.Bytes()
}

// fullSyncOutPath resolves the output path for a full-mode sync config.
func fullSyncOutPath(cfg TBibGetConfig, baseDir string) string {
	fileName := cfg.FileName
	if fileName == "" {
		fileName = bibTeXBaseName
	}
	outPath := fileName + BibFileExtension
	if !filepath.IsAbs(outPath) {
		outPath = filepath.Join(baseDir, outPath)
	}
	return outPath
}

// runFullPhase1 detects whether the full sync bib was manually edited and re-imports
// it into the DB when the user confirms. Must run in phase 1 (before subset/harvest)
// so edits from the full bib reach the DB before other modes process their own changes.
// Returns false only when a re-import was attempted but failed — phase 2 should be
// skipped in that case to avoid overwriting the bib with stale content.
func runFullPhase1(cfg TBibGetConfig, baseDir string) bool {
	outPath := fullSyncOutPath(cfg, baseDir)
	mdatePath := outPath + ".mdate"

	// Detect manual edits: compare stored write-time against current bib mtime.
	bibWasEdited := false
	if bibInfo, errBib := os.Stat(outPath); errBib == nil {
		if mdateData, errMD := os.ReadFile(mdatePath); errMD == nil {
			if storedUnix, parseErr := strconv.ParseInt(strings.TrimSpace(string(mdateData)), 10, 64); parseErr == nil {
				bibWasEdited = bibInfo.ModTime().Unix() != storedUnix
			}
		}
	}
	if !bibWasEdited {
		return true
	}

	// The sync bib was edited externally (e.g. BibDesk): ask before re-importing;
	// in non-interactive mode (scripted / piped) skip re-import and just overwrite.
	if !Reporting.InteractionIsOff() {
		var about TQuestion
		// Warn when the DB has also been modified since the last export.
		if mdateData, errMD := os.ReadFile(mdatePath); errMD == nil {
			if storedUnix, parseErr := strconv.ParseInt(strings.TrimSpace(string(mdateData)), 10, 64); parseErr == nil {
				if tableModTime("bib_entries") > storedUnix*1_000_000 {
					about.Warning = "The DB has been modified since the last sync export: re-importing will overwrite those changes"
				}
			}
		}
		if !Reporting.ConfirmActionAbout(about, fmt.Sprintf("Sync bib was edited externally — re-import %s?", outPath)) {
			return true
		}
	} else {
		dbInteraction.Progress("Sync bib edited externally — overwriting without re-import: %s", outPath)
		return true
	}

	dbInteraction.Progress("Re-importing edited sync bib: %s", outPath)
	if !parseSyncBibFile(outPath) {
		messagef("WARNING: re-import failed for %s — skipping write\n", outPath)
		return false
	}
	return true
}

// writeFullSync writes the full library bib file assuming the library is already open
// and phase 1 (runFullPhase1) has already run. Always rebuilds content from the DB.
func writeFullSync(cfg TBibGetConfig, baseDir string) error {
	outPath := fullSyncOutPath(cfg, baseDir)

	entryTypes := map[string]string{}
	forEachBibEntryType(func(key, entryType string) {
		entryTypes[key] = entryType
	})

	newContent := buildSyncBibContent(cfg.FileName, entryTypes)
	mdatePath := outPath + ".mdate"

	dbInteraction.Progress("\nSync full: %s → %s (%d entries)", cfg.FileName, outPath, len(entryTypes))
	if err := os.MkdirAll(filepath.Dir(outPath), 0755); err != nil {
		messageln("Cannot create output directory:", err)
		return errReported
	}
	if err := os.WriteFile(outPath, newContent, 0644); err != nil {
		messageln("Cannot write output file:", err)
		return errReported
	}
	// Record the bib file's mtime so the next run can detect external edits cheaply.
	if bibInfo, err := os.Stat(outPath); err == nil {
		mdate := strconv.FormatInt(bibInfo.ModTime().Unix(), 10)
		if err := os.WriteFile(mdatePath, []byte(mdate+"\n"), 0644); err != nil {
			messageln("Cannot write mdate file:", err)
		}
	}
	return nil
}

// doFullSync opens the library for update (needed for re-import on edit) and writes.
func doFullSync(cfg TBibGetConfig, baseDir string) {
	if !openLibraryToUpdate() {
		return
	}
	if runFullPhase1(cfg, baseDir) {
		endRunOnError(writeFullSync(cfg, baseDir))
	}
}

// doSync is the -sync entry point.
//
// bib.config is always read from the current working directory — the same
// convention as the deprecated -get. Run -sync from whichever directory holds
// the relevant bib.config (a project folder, the exchange folder, etc.).
//
// When file_name lists multiple files (";"-separated), all are synced unless
// a filter argument narrows the run to one. Per-file configs (<name>.config)
// are also read from CWD.
//
// Library access: read-only when all files are pull mode; read-write when any
// file is full mode (full-mode sync may re-import an edited bib back into DB).
func doSync(filter string) error {
	baseCfg, ok := readBibGetConfig()
	if !ok {
		return errReported
	}

	var fileNames []string
	for _, name := range strings.Split(baseCfg.FileNames, ";") {
		name = strings.TrimSpace(name)
		if name != "" {
			fileNames = append(fileNames, name)
		}
	}
	if len(fileNames) == 0 {
		messageln("sync: file_names is not set in bib.config")
		return errReported
	}

	if filter != "" {
		found := false
		for _, name := range fileNames {
			if name == filter {
				found = true
				break
			}
		}
		if !found {
			messagef("sync: %q is not in the file_names list (%s)\n", filter, baseCfg.FileNames)
			return errReported
		}
		fileNames = []string{filter}
	}

	// Read all per-file configs first so we can determine the required library
	// access level before opening the library.
	type fileEntry struct {
		cfg        TBibGetConfig
		skipPhase2 bool        // subset only: skip phase 2 (fresh export done, or up-sync aborted)
		syncState  *TSyncState // subset only: open sync DB passed from phase 1 to phase 2
	}
	var files []fileEntry
	needsWrite := false
	for _, name := range fileNames {
		cfg, ok := readFileConfig(baseCfg, name, "")
		if !ok {
			return errReported
		}
		cfg = enforceInfoPolicy(cfg)
		if !validPDFFiles(cfg.PDFFiles) {
			// Before, any other value ("true") was taken as "": no PDFs, without a word.
			messagef("sync: %s: \"pdf_files\": %q is not one of \"\" (no PDFs), \"global\" (links to the library's PDFs) or \"local\" (copies in %s.files/)\n",
				name, cfg.PDFFiles, name)
			return errReported
		}
		files = append(files, fileEntry{cfg: cfg})
		if !cmdPull && (cfg.Mode == "full" || cfg.Mode == "harvest" || cfg.Mode == "subset") {
			needsWrite = true
		}
	}

	// Process files in a fixed mode order regardless of their order in file_names:
	// full → subset → harvest → follow/pull.
	sort.SliceStable(files, func(i, j int) bool {
		order := map[string]int{"full": 0, "subset": 1, "harvest": 2}
		pi, pj := order[files[i].cfg.Mode], order[files[j].cfg.Mode]
		// Modes not in the map (follow, pull, "") default to 3.
		if _, ok := order[files[i].cfg.Mode]; !ok {
			pi = 3
		}
		if _, ok := order[files[j].cfg.Mode]; !ok {
			pj = 3
		}
		return pi < pj
	})

	if needsWrite {
		if !openLibraryToUpdate() {
			return nil
		}
	} else {
		if !openLibraryToReport() {
			return nil
		}
	}

	if cmdFix {
		Library.Progress("Fix mode: active (full per-entry checks applied to each touched entry)")
	}

	// Note: ScanOrphanPDFs is intentionally not called here — it is only run
	// during a full bib.manager (doDefaultRun), not during sync.

	// Phase 1: merge all bib-side changes into the DB before writing any output.
	// Skipped entirely when -pull is active — DB is left untouched.
	// Order (enforced by sort above): full → subset → harvest → follow/pull.
	if !cmdPull {
		defer func() { abstractSource = "import" }()
		for i := range files {
			abstractSource = files[i].cfg.Mode + ": " + files[i].cfg.FileName // where abstracts come from (abstracts.go)
			switch files[i].cfg.Mode {
			case "full":
				if !runFullPhase1(files[i].cfg, "") {
					files[i].skipPhase2 = true
				}
			case "harvest":
				allCfgs := make([]TBibGetConfig, len(files))
				for j, f := range files {
					allCfgs[j] = f.cfg
				}
				cmdHarvestTransferKeysPath = resolveHarvestTransferPath(files[i].cfg, allCfgs)
				runHarvestSync(files[i].cfg, "")
				cmdHarvestTransferKeysPath = ""
				cmdHarvestWeaveEntries = nil
			case "subset":
				files[i].skipPhase2, files[i].syncState = runSubsetPhase1(files[i].cfg, "")
			}
			if Library.QuitWasRequested() {
				break
			}
		}
	}

	// Phase 2: write all output bib files from the (now fully updated) DB.
	// On quit, skip output but still close any subset sync states opened in Phase 1.
	for _, f := range files {
		if Library.QuitWasRequested() {
			if f.syncState != nil {
				f.syncState.close()
			}
			continue
		}
		switch f.cfg.Mode {
		case "full":
			if !f.skipPhase2 {
				endRunOnError(writeFullSync(f.cfg, ""))
			}
		case "harvest":
			// harvest has no bib output
		case "subset":
			if !f.skipPhase2 {
				runSubsetPhase2(f.cfg, "", f.syncState)
			} else {
				f.syncState.close()
			}
		default: // "pull", "follow"
			writePullSync(f.cfg, "")
		}
	}

	return nil
}

// resolveHarvestTransferPath validates the harvest_transfer target and returns the
// absolute path to its .keys file, or "" when transfer is disabled or invalid.
func resolveHarvestTransferPath(harvestCfg TBibGetConfig, cfgs []TBibGetConfig) string {
	target := harvestCfg.HarvestTransfer
	if target == "" {
		return ""
	}
	for _, cfg := range cfgs {
		if cfg.FileName != target {
			continue
		}
		if !cfg.KeyMapping {
			Library.Warning("harvest_transfer target %q has key_mapping=false — transfer disabled (key_mapping must be true)", target)
			return ""
		}
		cwd, _ := os.Getwd()
		return filepath.Join(cwd, target+KeysFileExtension)
	}
	Library.Warning("harvest_transfer target %q not found in file_names — transfer disabled", target)
	return ""
}

// appendPairToKeysFile appends localKey;canonicalKey;preferredAlias to keysFilePath if neither the
// exact pair nor the canonical key (with any local key) is already present.
// Creates the file if absent.
func appendPairToKeysFile(keysFilePath, localKey, canonicalKey string) {
	if keysFilePath == "" || localKey == "" || canonicalKey == "" {
		return
	}
	line := keysLine(localKey, canonicalKey, Library.PreferredKey(canonicalKey))
	if data, err := os.ReadFile(keysFilePath); err == nil {
		for _, existing := range strings.Split(string(data), "\n") {
			// Skip if this canonical key is already mapped (possibly with a different
			// local key) — keep the first occurrence.
			if _, canonical, _, paired := splitKeysLine(existing); paired && canonical == canonicalKey {
				return
			}
		}
	}
	f, err := os.OpenFile(keysFilePath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		Library.Warning("harvest_transfer: cannot open %s: %s", keysFilePath, err)
		return
	}
	defer f.Close()
	fmt.Fprintln(f, line)
}

// appendToKeysFile appends alias;canonicalKey;preferredAlias to the .keys file named in bib.config.
func appendToKeysFile(alias, canonicalKey string) {
	if canonicalKey == "" {
		messageln("-map: key not found in library, cannot add to keys file")
		return
	}
	data, err := os.ReadFile("bib.config")
	if err != nil {
		messageln("-map: no bib.config in current directory")
		return
	}
	var cfg TBibGetConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		messageln("-map: cannot parse bib.config:", err)
		return
	}
	// Use the first file name from file_names (the most common case for -map).
	firstName := strings.SplitN(strings.TrimSpace(cfg.FileNames), ";", 2)[0]
	if firstName == "" {
		messageln("-map: bib.config has no file_names")
		return
	}
	pairs, _, _ := readKeysFile(firstName)
	keysPath := firstName + KeysFileExtension
	for _, p := range pairs {
		if p.canonicalKey == canonicalKey {
			if p.localKey != alias {
				messagef("-map: %s is already in %s as %s\n", canonicalKey, keysPath, p.localKey)
			} else {
				messagef("-map: %s is already in %s\n", alias, keysPath)
			}
			return
		}
	}
	f, err := os.OpenFile(keysPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		messageln("-map: cannot open keys file:", err)
		return
	}
	defer f.Close()
	fmt.Fprintln(f, keysLine(alias, canonicalKey, Library.PreferredKey(canonicalKey)))
}
