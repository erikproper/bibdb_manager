/*
 *
 * Module:    bibdb_manager
 * Component:
 * - bibtex_library
 *   - bibtex_library_harvest
 *
 * Harvest mode (step 14.2): ingest entries from an external bib file as candidates
 * for the main library. Entries are processed sequentially and interactively.
 *
 * Three input sources:
 *   - Watch file: mode="harvest" in bib.config; triggered by -sync; state in .sync DB.
 *   - One-off:    -harvest <path>; no state written.
 *   - Stdin:      -harvest (no path); no state written.
 *
 * Creator: Henderik A. Proper (erikproper@gmail.com)
 *
 */

package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
)

// --- Harvest ignore keys ---

// harvestIgnoreKeys holds source keys (lowercased) that must never be treated as a
// real key during harvesting — e.g. some exporters (ResearchGate) emit the literal
// entry type ("article") as every entry's key. Without this, such a non-unique key
// gets registered as a key alias for the first harvested entry and then silently
// matches every later, unrelated entry sharing the same generic key (Step 1 of
// runHarvestEntry, which merges automatically with no user interaction).
var harvestIgnoreKeys = TStringSetNew()

// loadHarvestIgnoreKeys reads localDBFolder/harvest_ignore_keys.csv: one key per
// line, blank lines and lines starting with # ignored. Writes a seeded default
// file when absent so the mechanism is discoverable and extensible by hand.
func loadHarvestIgnoreKeys(path string) {
	if !mapExists(path) {
		writeDefaultHarvestIgnoreKeys(path)
	}
	processMap(path, func(line string) {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			return
		}
		harvestIgnoreKeys.Add(strings.ToLower(line))
	})
}

func writeDefaultHarvestIgnoreKeys(path string) {
	f, err := os.Create(path)
	if err != nil {
		emit(TMessage{Kind: "warning", Text: fmt.Sprintf("Could not write the harvest ignore-keys file %s: %s", path, err)})
		return
	}
	defer f.Close()
	fmt.Fprintln(f, "# harvest_ignore_keys.csv — source keys to ignore during harvesting")
	fmt.Fprintln(f, "# One key per line (case-insensitive). Lines starting with # are ignored.")
	fmt.Fprintln(f, "# Some exporters emit a generic, non-unique key (e.g. ResearchGate uses the")
	fmt.Fprintln(f, "# literal entry type) that must never be matched against as if it were a")
	fmt.Fprintln(f, "# real, stable key.")
	fmt.Fprintln(f, "article")
}

// --- Delta log types and I/O ---

// harvestContentFingerprint returns an MD5 of all non-empty field=value pairs, sorted.
// Used for skip-content tracking in the .sync DB. Of the cleaned source entry, before
// normalising (harvestSourceFingerprints, prepareHarvestEntries): a change of a normaliser
// does not make every source entry harvested again.
func harvestContentFingerprint(e TBibTeXEntry) string {
	if fp, ok := harvestSourceFingerprints[e.Key]; ok && e.Key != "" {
		return fp
	}
	return bibContentFingerprint(e)
}

// harvestSourceFingerprints are the fingerprints of a harvest's source entries, by key, as
// prepareHarvestEntries takes them.
var harvestSourceFingerprints = map[string]string{}

// prepareHarvestEntries is the step between a source's adapter and the harvest
// (ARCHITECTURE §14.12a; Erik, 2026-12-24): the entry's more keys (ids), the source's
// quirks, its fingerprint (of the cleaned source entry), then the field normaliser; then
// the source's own doubles and the order. Nothing after it sees a raw value: not the
// deduplication, not the matching, not a question. Before v30.471 the fields were
// normalised only when an entry was stored (addHarvestEntry).
func (l *TBibTeXLibrary) prepareHarvestEntries(entries []TBibTeXEntry) []TBibTeXEntry {
	for _, e := range entries {
		if ids := strings.TrimSpace(e.Fields[IDsField]); ids != "" && e.Key != "" { // not a field (harvestIDs)
			for _, id := range strings.Split(ids, ",") {
				if id = strings.TrimSpace(id); id != "" && id != e.Key {
					harvestIDs[e.Key] = append(harvestIDs[e.Key], id)
				}
			}
		}
		delete(e.Fields, IDsField)
		applyNoteAccessedFix(e.Fields)
		applyMiscJournalFix(e.Fields)
		applyHowPublishedURLFix(e.Fields)
		if e.Key != "" {
			harvestSourceFingerprints[e.Key] = bibContentFingerprint(e)
		}
		l.normaliseHarvestFields(e.Fields)
	}
	entries = l.preDeduplicateHarvestEntries(entries)
	return reorderHarvestCrossrefsFirst(entries)
}

// normaliseHarvestFields normalises and maps a source entry's values in place, as storing
// them does (ProcessRawEntryFieldValue); not its type, its crossref (a key of the source)
// and its PDF fields.
func (l *TBibTeXLibrary) normaliseHarvestFields(fields map[string]string) {
	for field, value := range fields {
		switch {
		case field == EntryTypeField, field == "crossref", field == LocalURLField, field == JabrefFileField,
			strings.HasPrefix(field, "bdsk-"):
			continue
		}
		if v := l.MapFieldValue(field, l.NormaliseFieldValue(field, value)); v != "" {
			fields[field] = v
		} else {
			delete(fields, field)
		}
	}
}

// IDsField is biblatex's field of an entry's alternative keys (a Zotero item's Better
// BibTeX citation key, zotero_sync).
const IDsField = "ids"

// harvestIDs are the alternative keys of the entries being harvested, by their keys: from
// their ids fields, which are taken out of their fields (v30.467).
var harvestIDs = map[string][]string{}

// collectHarvestKeys keeps a harvested entry's key, and its alternative keys (ids), as
// aliases of the entry it became.
func collectHarvestKeys(l *TBibTeXLibrary, e TBibTeXEntry, key string) {
	maybeCollectKeyAlias(l, e.Key, key)
	for _, id := range harvestIDs[e.Key] {
		maybeCollectKeyAlias(l, id, key)
	}
}

// harvestSkipStatus checks the sync state for e and returns whether it should be
// skipped, and if it was already resolved, returns the canonical key for re-run work.
// Returns (skip, resolvedCanon): skip=true means skip the entry; resolvedCanon is
// non-empty only when the entry was previously resolved (for PDF/hint re-registration).
func harvestSkipStatus(e TBibTeXEntry, syncState *TSyncState, l *TBibTeXLibrary) (skip bool, resolvedCanon string) {
	if syncState == nil || e.Key == "" {
		return false, ""
	}
	status := syncState.GetStatus(e.Key)
	if status == "" {
		return false, ""
	}
	switch {
	case strings.HasPrefix(status, "skip-content:"):
		fp := strings.TrimPrefix(status, "skip-content:")
		return harvestContentFingerprint(e) == fp, ""
	case strings.HasPrefix(status, SyncStatusIgnored+":"):
		fp := strings.TrimPrefix(status, SyncStatusIgnored+":")
		// Same content: skip (caller re-adds to weave). Changed: re-present to user.
		return harvestContentFingerprint(e) == fp, ""
	default:
		canon := l.MapEntryKey(status)
		if !l.EntryExists(canon) {
			return false, ""
		}
		// Harvested before: skipped while its content is as it was then; changed in the
		// source since, it is harvested again, into its entry (v30.467; Erik, 2026-12-24).
		fp := harvestContentFingerprint(e)
		switch seen := syncState.SeenFingerprint(e.Key); {
		case seen == "":
			syncState.SetSeenFingerprint(e.Key, fp) // harvested before this was kept: from now on
		case seen != fp:
			return false, ""
		}
		return true, canon
	}
}

// --- Parsing ---

// countHarvestBibEntries does a fast line scan to count anticipated bib entries:
// any line whose first non-space character is '@' followed by a letter, excluding
// @string, @comment, and @preamble (which are not library entries).
func countHarvestBibEntries(path string) int {
	n := 0
	processFile(path, func(line string) {
		trimmed := strings.TrimLeft(line, " \t")
		if len(trimmed) < 2 || trimmed[0] != '@' {
			return
		}
		rest := strings.ToLower(trimmed[1:])
		if strings.HasPrefix(rest, "string") ||
			strings.HasPrefix(rest, "comment") ||
			strings.HasPrefix(rest, "preamble") {
			return
		}
		if len(rest) > 0 && rest[0] >= 'a' && rest[0] <= 'z' {
			n++
		}
	})
	return n
}

// parseHarvestBib parses a bib file using the existing streaming parser with the
// capturedHarvestEntries mechanism: entries are collected in memory and never written
// to the main DB. Returns the entries and true on a complete parse; false when fewer
// entries were captured than anticipated (malformed source, parsing stopped early).
func (l *TBibTeXLibrary) parseHarvestBib(path string) ([]TBibTeXEntry, bool) {
	if !FileExists(path) {
		return nil, true
	}
	anticipated := countHarvestBibEntries(path)

	entries := make([]TBibTeXEntry, 0, anticipated)
	l.capturedHarvestEntries = &entries
	l.harvestCapturePDFFields = true
	l.harvestSourceDir = filepath.Dir(path)
	l.harvestSource = "harvest " + filepath.Base(path)
	l.ParseRawBibFile(path)
	l.harvestCapturePDFFields = false
	// harvestSourceDir is kept set so maybeHarvestPDF can resolve relative paths
	// during the harvest loop that follows. Overwritten on the next parseHarvestBib call.
	l.capturedHarvestEntries = nil
	l.capturedDBLPEntry = nil // guard: clean up if last entry was never finished

	if len(entries) < anticipated {
		l.Warning("Parsed %d of %d anticipated entries from %s — source file may be malformed (parsing stopped early)",
			len(entries), anticipated, path)
		return entries, false
	}
	return entries, true
}

// --- Source-file pre-deduplication ---

// harvestNormFieldValue returns the fully-normalised value of field for the
// given in-memory harvest entry, applying NormaliseFieldValue + MapFieldValue.
// Mirrors latexNormFieldValue but operates on TBibTeXEntry rather than a DB key.
func (l *TBibTeXLibrary) harvestNormFieldValue(e TBibTeXEntry, field string) string {
	return l.MapFieldValue(field, l.NormaliseFieldValue(field, e.Fields[field]))
}

// harvestContentEqual reports whether two in-memory harvest entries are
// content-wise identical across all LaTeX-visible fields.
func (l *TBibTeXLibrary) harvestContentEqual(a, b TBibTeXEntry) bool {
	for _, field := range latexVisibleFields {
		if l.harvestNormFieldValue(a, field) != l.harvestNormFieldValue(b, field) {
			return false
		}
	}
	return true
}

// preDeduplicateHarvestEntries removes content-equal duplicates within the
// source entries before they enter the interactive harvest pipeline. When two
// entries share the same normalised title index and are content-wise equal, the
// later one is eliminated and a progress message is emitted. The earlier entry
// (lower source-file position) is always kept. No user interaction occurs.
// harvestSourceDoubles are the source entries skipped as doubles of another of the source
// (preDeduplicateHarvestEntries), with the one kept: they go where it goes
// (doHarvestEntries: their owned fields, the doubles reported).
var harvestSourceDoubles = map[string]string{}

func (l *TBibTeXLibrary) preDeduplicateHarvestEntries(entries []TBibTeXEntry) []TBibTeXEntry {
	byTitle := map[string][]int{}
	for i, e := range entries {
		idx := TeXStringIndexer(l.harvestNormFieldValue(e, TitleField))
		if idx != "" {
			byTitle[idx] = append(byTitle[idx], i)
		}
	}
	eliminated := map[int]bool{}
	for _, group := range byTitle {
		if len(group) < 2 {
			continue
		}
		for gi, ai := range group {
			if eliminated[ai] {
				continue
			}
			for _, bi := range group[gi+1:] {
				if eliminated[bi] {
					continue
				}
				if l.harvestContentEqual(entries[ai], entries[bi]) {
					l.Progress("Source file duplicate: skipping %s (same as %s)", entries[bi].Key, entries[ai].Key)
					eliminated[bi] = true
					if entries[bi].Key != "" && entries[ai].Key != "" {
						harvestSourceDoubles[entries[bi].Key] = entries[ai].Key
					}
				}
			}
		}
	}
	if len(eliminated) == 0 {
		return entries
	}
	result := make([]TBibTeXEntry, 0, len(entries)-len(eliminated))
	for i, e := range entries {
		if !eliminated[i] {
			result = append(result, e)
		}
	}
	return result
}

// reorderHarvestCrossrefsFirst performs a stable reorder so that any entry
// whose key is referenced as a crossref by another source entry appears before
// those children. This ensures that by the time a child is processed, the
// parent's key alias (e.g. EP-2013-ECIS-ECIS → EP-2026-06-17-09-15-42) is
// already in KeyToKey, so MapEntryKey silently resolves the crossref and the
// conflict prompt is suppressed entirely — for all children, not only the first.
// BibTeX crossrefs are one level deep, so one stable pass suffices.
func reorderHarvestCrossrefsFirst(entries []TBibTeXEntry) []TBibTeXEntry {
	isParent := map[string]bool{}
	for _, e := range entries {
		if cr := e.Fields["crossref"]; cr != "" {
			isParent[cr] = true
		}
	}
	if len(isParent) == 0 {
		return entries
	}
	parents := make([]TBibTeXEntry, 0, len(isParent))
	others := make([]TBibTeXEntry, 0, len(entries)-len(isParent))
	for _, e := range entries {
		if isParent[e.Key] {
			parents = append(parents, e)
		} else {
			others = append(others, e)
		}
	}
	return append(parents, others...)
}

// --- Entry matching pipeline ---

// harvestKeyMatch returns the canonical library key matching e's source key via
// KeyToKey aliases or AliasToKey. Returns "" when no real library entry is found.
// MapEntryKey returns the key unchanged when not in KeyToKey, so EntryExists guards
// against false positives from key-alias-only keys.
func (l *TBibTeXLibrary) harvestKeyMatch(e TBibTeXEntry) string {
	for _, key := range append([]string{e.Key}, harvestIDs[e.Key]...) { // its key, then its ids
		if key == "" || harvestIgnoreKeys.Contains(strings.ToLower(key)) {
			continue
		}
		if canon := l.MapEntryKey(key); l.EntryExists(canon) {
			return canon
		}
		if hint := l.AliasToKey.GetValue(key); hint != "" {
			if canon := l.MapEntryKey(hint); l.EntryExists(canon) {
				return canon
			}
		}
	}
	return ""
}

// titlesClearlyDiffer tells whether two titles are not those of one publication: they share
// less than half of the words of the shorter one. A subtitle left out, another spelling of a
// word or other markup is no difference; nor is a title that is not there.
func titlesClearlyDiffer(a, b string) bool {
	x, y := titleKeywords(a), titleKeywords(b)
	if len(x) == 0 || len(y) == 0 {
		return false
	}
	joinedX, joinedY := strings.Join(x, ""), strings.Join(y, "")
	if strings.Contains(joinedX, joinedY) || strings.Contains(joinedY, joinedX) {
		return false
	}
	if len(x) > len(y) {
		x, y = y, x
	}
	shared := 0
	for _, word := range x {
		if slices.Contains(y, word) {
			shared++
		}
	}
	return 2*shared < len(x)
}

// harvestKeyDoubtful tells whether e may be another publication than match, the library
// entry its source key stands for: two sources can use one key for different publications
// (Erik, 2026-12-17: a paper under review was merged into a master's thesis). The same DOI
// or DBLP key settles it.
func (l *TBibTeXLibrary) harvestKeyDoubtful(e TBibTeXEntry, match string) bool {
	if !titlesClearlyDiffer(e.Fields[TitleField], l.EntryFieldValueity(match, TitleField)) {
		return false
	}
	for _, field := range []string{"doi", DBLPField} {
		if v := e.Fields[field]; v != "" && strings.EqualFold(l.NormaliseFieldValue(field, v), l.EntryFieldValueity(match, field)) {
			return false
		}
	}
	return true
}

// harvestTitleMatches returns all canonical library keys whose normalised title
// matches e's title via TitleIndex. Returns nil when no match is found.
func (l *TBibTeXLibrary) harvestTitleMatches(e TBibTeXEntry) []string {
	title := e.Fields[TitleField]
	if title == "" {
		return nil
	}
	peers := l.TitleIndex[TeXStringIndexer(title)]
	if peers.Size() == 0 {
		return nil
	}
	seen := TStringSetNew()
	var result []string
	for _, k := range peers.ElementsSorted() {
		canon := l.MapEntryKey(k)
		if l.EntryExists(canon) && !seen.Contains(canon) {
			seen.Add(canon)
			result = append(result, canon)
		}
	}
	return result
}

// askHarvestLibraryChoice asks the user to pick one of the library entries keys (numbered).
// Returns the 1-based index of the match, or 0 for none; and the 1-based index of the
// entry the source is a version of ("v<N>": not the same, but versions of one work), or 0.
// warning, if any, says why it is asked.
func (l *TBibTeXLibrary) askHarvestLibraryChoice(e TBibTeXEntry, keys []string, warning string) (int, int) {
	options := TStringSetNew()
	options.Add("0")
	var offered []*TQuestionEntry
	for i, k := range keys {
		options.Add(fmt.Sprintf("%d", i+1))
		c := l.questionEntryWithParent("", k)
		offered = append(offered, &c)
	}
	candidates := candidateOptions(offered)
	for i := range keys {
		options.Add(fmt.Sprintf("v%d", i+1))
		candidates = append(candidates, TQuestionOption{Key: fmt.Sprintf("v%d", i+1), Label: fmt.Sprintf("a version of %d (added as its own entry)", i+1)})
	}
	about := TQuestion{Topic: "library_candidate", Entries: []TQuestionEntry{questionEntryOfFields("Source entry", e.Key, e.Fields)},
		Options: candidates}
	answer := l.WarningQuestionAbout(about, QuestionHarvestLibraryChoice, options, warning)
	result, version := 0, 0
	if strings.HasPrefix(answer, "v") {
		fmt.Sscanf(answer[1:], "%d", &version)
		return 0, version
	}
	fmt.Sscanf(answer, "%d", &result)
	return result, 0
}

// harvestFindDblpCandidates runs the DBLP title-hash search (step 3 of the pipeline)
// for a harvested entry that has no dblp field. Returns the chosen DBLP key or "".
func (l *TBibTeXLibrary) harvestFindDblpCandidates(e TBibTeXEntry, excludeDblpKeys TStringSet) string {
	title := e.Fields[TitleField]
	if title == "" {
		return ""
	}
	hash := libraryTitleHash(title)
	if hash == "" {
		return ""
	}
	candidates := readDblpTitleLinks(hash)
	if len(candidates) == 0 {
		return ""
	}
	// Drop candidates whose DBLP key belongs to a library entry the user already
	// declined as a match one step earlier (Step 2's title-match prompt) — showing
	// the exact same publication again here would just re-ask a question already
	// answered.
	if excludeDblpKeys.Size() > 0 {
		filtered := candidates[:0]
		for _, c := range candidates {
			if !excludeDblpKeys.Contains(c) {
				filtered = append(filtered, c)
			}
		}
		candidates = filtered
		if len(candidates) == 0 {
			return ""
		}
	}
	if len(candidates) > 9 {
		candidates = candidates[:9]
	}
	// Repeat the source entry right above the candidate list, in the same rendering
	// used for the initial "Source entry:" display — not a separate ad-hoc summary.
	// By this point in the pipeline (after the key-match and library-title-match
	// steps have already scrolled past) it's easy to lose track of what's actually
	// being matched, especially since the candidates themselves can be only loosely
	// related (the title hash ignores case/hyphenation on purpose, to still catch
	// near-duplicate titles).
	options := TStringSetNew()
	options.Add("0", "k")
	for i := range candidates {
		options.Add(fmt.Sprintf("%d", i+1))
	}
	about := TQuestion{Topic: "dblp_candidate", Entries: []TQuestionEntry{questionEntryOfFields("Source entry", e.Key, e.Fields)}}
	var offered []*TQuestionEntry
	for _, c := range candidates {
		offered = append(offered, l.questionDblpCandidate(c))
	}
	about.Options = append(candidateOptions(offered), TQuestionOption{Key: "k", Value: "DBLP key"})
	answer := l.WarningQuestionAbout(about, QuestionHarvestDblpChoose, options,
		WarningHarvestDblpCandidatesFound, e.Fields[TitleField], len(candidates))
	if answer == "k" {
		if typed, err := Reporting.AskForInput("DBLP key"); err == nil && typed != "" {
			return l.resolveTypedDblpKey(e.Key, typed)
		}
		return ""
	}
	n := 0
	fmt.Sscanf(answer, "%d", &n)
	if n <= 0 || n > len(candidates) {
		return ""
	}
	return candidates[n-1]
}

// --- Display ---

// showLibraryEntry shows a library entry under heading, as an "entry" message.
func (l *TBibTeXLibrary) showLibraryEntry(heading, key string) {
	e := l.questionEntryWithParent("", key)
	emit(TMessage{Kind: "entry", Text: heading, Entry: &e})
}

// transferHarvestKey appends localKey;finalKey to the harvest_transfer target's keys file.
func transferHarvestKey(localKey, finalKey string) {
	if cmdHarvestTransferKeysPath != "" {
		appendPairToKeysFile(cmdHarvestTransferKeysPath, localKey, finalKey)
	}
}

// addToHarvestWeave queues e for verbatim inclusion in the harvest_transfer target's
// .sync DB weave table. Accumulates in memory; flushed to DB at end of harvest run.
func addToHarvestWeave(e TBibTeXEntry) {
	if cmdHarvestTransferKeysPath != "" {
		cmdHarvestWeaveEntries = append(cmdHarvestWeaveEntries, e)
	}
}

// maybeCollectKeyAlias adds sourceKey → finalKey to the hints DB when the
// mapping is unambiguous (not already pointing elsewhere).
func maybeCollectKeyAlias(l *TBibTeXLibrary, sourceKey, finalKey string) {
	if sourceKey == "" || finalKey == "" || harvestIgnoreKeys.Contains(strings.ToLower(sourceKey)) {
		return
	}
	if existing := l.AliasToKey.GetValue(sourceKey); existing != "" && l.MapEntryKey(existing) != finalKey {
		return
	}
	l.AddKeyAlias(sourceKey, finalKey)
}

// --- PDF harvesting ---

// jabrefPDFPath extracts the path to the first PDF-typed file from a JabRef file
// field value. Returns "" when no PDF entry is found. Format:
//
//	description:path:type[;description:path:type…]
//
// with ':', ';', and '\' each escaped by '\'.
func jabrefPDFPath(ref string) string {
	// Temporarily replace escape sequences so we can split on bare delimiters.
	safe := strings.ReplaceAll(ref, `\\`, "\x01") // protect escaped backslash
	safe = strings.ReplaceAll(safe, `\:`, "\x02") // protect escaped colon
	safe = strings.ReplaceAll(safe, `\;`, "\x03") // protect escaped semicolon

	restore := func(s string) string {
		s = strings.ReplaceAll(s, "\x03", ";")
		s = strings.ReplaceAll(s, "\x02", ":")
		s = strings.ReplaceAll(s, "\x01", `\`)
		return s
	}

	for _, entry := range strings.Split(safe, ";") {
		parts := strings.SplitN(entry, ":", 3)
		if len(parts) < 3 {
			continue
		}
		if !strings.EqualFold(restore(parts[2]), "pdf") {
			continue
		}
		if p := restore(parts[1]); p != "" {
			return p
		}
	}
	return ""
}

// maybeHarvestPDF copies a PDF referenced by a harvested entry into the library files
// folder under canonicalKey.pdf. Handles both JabRef (file = {:path:PDF}) and
// BibDesk (local-url = {/abs/path}) formats. Relative JabRef paths are resolved
// against l.harvestSourceDir (set during parseHarvestBib, kept through the loop).
func (l *TBibTeXLibrary) maybeHarvestPDF(e TBibTeXEntry, canonicalKey string) {
	if l.PDFFiles[canonicalKey] {
		return // library already has a PDF for this entry
	}
	destPath := l.FilesRoot + l.FilesFolder + canonicalKey + ".pdf"

	var srcPath string
	if ref := e.Fields[JabrefFileField]; ref != "" {
		if raw := jabrefPDFPath(ref); raw != "" {
			if !filepath.IsAbs(raw) && l.harvestSourceDir != "" {
				raw = filepath.Join(l.harvestSourceDir, raw)
			}
			srcPath = raw
		}
	} else if ref := e.Fields[LocalURLField]; ref != "" {
		srcPath = ref
	}

	if srcPath == "" || !FileExists(srcPath) {
		return
	}
	if err := os.MkdirAll(filepath.Dir(destPath), 0750); err != nil {
		l.Warning("Could not create PDF directory %s: %s", filepath.Dir(destPath), err)
		return
	}
	if err := copyFile(srcPath, destPath); err != nil {
		l.Warning("Could not copy PDF %s → %s: %s", srcPath, destPath, err)
		return
	}
	l.PDFFiles[canonicalKey] = true
	l.Progress("Harvested PDF: %s → %s", filepath.Base(srcPath), canonicalKey+".pdf")
}

// migrateLocalGroupsFile imports a legacy .groups CSV file into the sync DB and
// removes the file. Called once per harvest run when the file is still present.
func migrateLocalGroupsFile(path string, syncState *TSyncState) {
	if syncState == nil || !FileExists(path) {
		return
	}
	processFile(path, func(line string) {
		parts := strings.SplitN(line, csvDelimiter, 2)
		if len(parts) == 2 && parts[0] != "" && parts[1] != "" {
			syncState.AddLocalGroup(parts[1], parts[0]) // entryKey, groupName
		}
	})
	os.Remove(path)
	Library.Progress("  Migrated .groups file into .sync DB: %s", path)
}

// maybeHarvestGroups imports the JabRef per-entry groups field from a harvested entry.
// Groups in l.harvestSyncGroups are written to the main bib_groups DB table.
// All other groups are recorded in syncState.localGroups (stored in the .sync DB).
// The groups field value is a comma-separated list of group names. Idempotent.
func (l *TBibTeXLibrary) maybeHarvestGroups(e TBibTeXEntry, canonicalKey string, syncState *TSyncState) {
	raw := e.Fields["groups"]
	if raw == "" {
		return
	}
	for _, group := range strings.Split(raw, ",") {
		group = strings.TrimSpace(group)
		if group == "" {
			continue
		}
		if l.harvestSyncGroups.Contains(group) {
			l.GroupEntries.AddValueToStringSetMap(group, canonicalKey)
			if err := bibExec(
				`INSERT INTO bib_groups (group_name, entry_key) VALUES (?, ?) ON CONFLICT DO NOTHING;`,
				group, canonicalKey); err != nil {
				l.Warning("Could not persist group %q for %s: %s", group, canonicalKey, err)
			}
		} else {
			syncState.AddLocalGroup(canonicalKey, group)
		}
	}
}

// --- Adding entries ---

// addHarvestEntry inserts a harvested TBibTeXEntry as a new library entry and returns
// the new canonical key.
func addHarvestEntry(l *TBibTeXLibrary, e TBibTeXEntry) string {
	key := l.NewKey()
	if l.harvestSource != "" { // its values challenge with their source (v30.470)
		challengeKeySources[key] = l.harvestSource
	}
	l.SetEntryType(key, e.Fields[EntryTypeField])
	for field, value := range e.Fields {
		if field == EntryTypeField || value == "" {
			continue
		}
		switch field {
		case DBLPField, PreferredAliasField:
			// Write directly without registering alias/hint mappings for this
			// temp key — it will be merged immediately and the canonical entry
			// already owns these mappings.
			l.SetEntryFieldValue(key, field, value)
		case "journal":
			// journal is not a legal @misc field. A harvested @misc entry with a
			// journal value almost always means the source considered it a
			// publication venue that just doesn't fit a stricter type — rescue it
			// into howpublished (the closest legal @misc equivalent) instead of
			// letting the later disallowed-field cleanup silently drop it, unless
			// howpublished is already set (don't overwrite an explicit value).
			if e.Fields[EntryTypeField] == "misc" && e.Fields["howpublished"] == "" {
				l.ProcessRawEntryFieldValue(key, "howpublished", value)
			} else {
				l.ProcessRawEntryFieldValue(key, field, value)
			}
		case "date":
			// biblatex date field: derive year if not already present.
			if e.Fields["year"] == "" && len(value) >= 4 {
				year := value[:4]
				allDigits := true
				for _, c := range year {
					if c < '0' || c > '9' {
						allDigits = false
						break
					}
				}
				if allDigits {
					l.ProcessRawEntryFieldValue(key, "year", year)
				}
			}
			// date itself is not stored
		default:
			l.ProcessRawEntryFieldValue(key, field, value)
		}
	}
	return key
}

// applyMiscJournalFix rescues an illegal journal value into howpublished for an
// @misc entry, mutating fields in place. Must run before fingerprinting (see
// runHarvestLoop), not just at write time (addHarvestEntry) — the stored/compared
// skip-content signature has to reflect the entry as it will actually be presented
// for merging, not its raw pre-coercion source form. Otherwise two raw source
// variants (one with journal=X, one already howpublished=X) that coerce to the
// identical final entry would get different fingerprints, and a source that
// legitimately still has the old raw form would never be recognised as
// "already handled" — re-presenting it to the user every run for no real reason.
func applyMiscJournalFix(fields map[string]string) {
	if fields[EntryTypeField] != "misc" {
		return
	}
	journal := fields["journal"]
	if journal == "" || fields["howpublished"] != "" {
		return
	}
	fields["howpublished"] = journal
	delete(fields, "journal")
}

// fixMiscJournalField rescues an illegal journal value into howpublished for an
// already-existing @misc library entry — the same correction addHarvestEntry
// applies to newly-harvested fields. Needed separately because runHarvestEntry's
// Step 1 key-match fast path never revisits an existing entry's fields, so an
// entry harvested before this rule existed would otherwise keep its illegal
// journal value forever, even on a re-harvest.
func (l *TBibTeXLibrary) fixMiscJournalField(key string, sourceFields map[string]string) {
	if l.EntryType(key) != "misc" || l.EntryFieldValueity(key, "howpublished") != "" {
		return
	}
	// Prefer whatever is still sitting on the library entry's own (illegal) journal
	// field, if any.
	if journal := l.EntryFieldValueity(key, "journal"); journal != "" {
		l.SetEntryFieldValue(key, "howpublished", journal)
		l.SetEntryFieldValue(key, "journal", "")
		l.Progress("  Rescued journal into howpublished for %s", key)
		return
	}
	// A library entry harvested before this rule (or applyMiscJournalFix) existed
	// had its illegal journal value silently DELETED — not rescued — by the generic
	// disallowed-field cleanup the first time it was checked. There is nothing left
	// in the DB to recover from at that point; the source .bib file re-harvested
	// just now (sourceFields, already coerced by applyMiscJournalFix) is the only
	// surviving copy of the value.
	if howpublished := sourceFields["howpublished"]; howpublished != "" {
		l.SetEntryFieldValue(key, "howpublished", howpublished)
		l.Progress("  Rescued howpublished for %s from re-harvested source", key)
	}
}

// applyHowPublishedURLFix extracts an embedded \url{...} from howpublished into the
// url field, mutating fields in place. Must run before fingerprinting (see
// applyMiscJournalFix), for the same reason: the stored/compared skip-content
// signature has to reflect the entry as it will actually be presented for merging.
func applyHowPublishedURLFix(fields map[string]string) {
	how := fields["howpublished"]
	if how == "" {
		return
	}
	start, end, extractedURL := findNoteURL(how)
	if start == -1 || extractedURL == "" {
		return
	}
	cleaned := stripAccessedSpan(how, start, end)
	if aStart, aEnd, isoDate := findAccessedDate(cleaned); aStart != -1 {
		cleaned = stripAccessedSpan(cleaned, aStart, aEnd)
		if fields["urldate"] == "" {
			fields["urldate"] = isoDate
		}
	}
	fields["howpublished"] = cleaned
	if fields["url"] == "" {
		fields["url"] = extractedURL
	}
}

// fixHowPublishedURLField rescues an embedded \url{...} in an already-existing library
// entry's howpublished field into url — the same correction applyHowPublishedURLFix
// applies to newly-harvested fields. Needed separately because runHarvestEntry's Step 1
// key-match fast path never revisits an existing entry's fields, so an entry harvested
// before this rule existed would otherwise keep the raw \url{} in howpublished forever,
// even on a re-harvest.
func (l *TBibTeXLibrary) fixHowPublishedURLField(key string) {
	how := l.EntryFieldValueity(key, "howpublished")
	if how == "" {
		return
	}
	start, end, extractedURL := findNoteURL(how)
	if start == -1 || extractedURL == "" {
		return
	}
	cleaned := stripAccessedSpan(how, start, end)
	if aStart, aEnd, isoDate := findAccessedDate(cleaned); aStart != -1 {
		cleaned = stripAccessedSpan(cleaned, aStart, aEnd)
		if l.EntryFieldValueity(key, "urldate") == "" {
			l.SetEntryFieldValue(key, "urldate", isoDate)
		}
	}
	l.SetEntryFieldValue(key, "howpublished", cleaned)
	if l.EntryFieldValueity(key, "url") == "" {
		l.SetEntryFieldValue(key, "url", extractedURL)
		l.Progress("  Extracted URL from howpublished for %s", key)
	}
}

// --- Interactive loop ---

// runHarvestEntry processes one harvested entry through the 4-step pipeline.
// Writes the outcome to syncState when non-nil (watch mode).
// Returns the resolved canonical key (empty if not resolved) and whether the user quit.
func (l *TBibTeXLibrary) runHarvestEntry(e TBibTeXEntry, syncState *TSyncState) (string, bool) {
	// What became of the entry, told as an "outcome" message when it is done.
	var action, target, how string
	defer func() {
		if action != "" {
			emit(TMessage{Kind: "outcome", Indent: "  ", Key: e.Key, Action: action, Target: target, Text: how})
		}
	}()
	done := func(act, finalKey, why string) { action, target, how = act, finalKey, why }
	recordStatus := func(status string) {
		if syncState != nil && e.Key != "" {
			syncState.SetStatus(e.Key, status)
			if !strings.Contains(status, ":") { // harvested into the entry status names: its content as harvested
				syncState.SetSeenFingerprint(e.Key, harvestContentFingerprint(e))
			}
		}
	}
	fixEntry := func(key string) {
		if !cmdFix {
			return
		}
		key = l.MapEntryKey(key)
		if dblpKey := l.EntryFieldValueity(key, DBLPField); dblpKey != "" {
			l.MaybeMergeDBLPEntry(dblpKey, key, true)
		} else {
			if !findLibraryEqualWithDblp(key) {
				maybeFindDBLPCandidates(key)
			}
		}
	}
	mergeAndCheck := func(matchKey string) string {
		// All or nothing (discardOnQuit): stopped at a question, neither a half-changed
		// library entry nor a copy of the harvested one stays behind (Erik, 2026-12-17).
		allOrNothing := activeTx == nil
		if allOrNothing {
			beginBibTransaction()
			discardOnQuit = true
		}
		l.MergeEntries(l.MapEntryKey(addHarvestEntry(l, e)), matchKey)
		if allOrNothing {
			discardOnQuit = false
			commitBibTransaction()
		}
		finalKey := l.MapEntryKey(matchKey)
		// A "q" mid-merge must not lead into doAllChecks/fixEntry's own questions
		// (title-duplicate merges, DBLP candidate search, etc.) — stop immediately.
		if l.QuitWasRequested() {
			return finalKey
		}
		l.Progress("  Checking %s", finalKey)
		doAllChecks(finalKey)
		fixEntry(finalKey)
		return l.MapEntryKey(finalKey)
	}
	// declinedTitleMatches holds Step 1 and 2 candidates the user explicitly said don't
	// match ("0"). Recording them as non-doubles once the entry gets its final key
	// (below, via finish) means MaybeMergeEntries's later double-entry check — which
	// runs the same title-index lookup independently — won't ask about the exact
	// same pair again a moment later.
	var declinedTitleMatches []string
	// versionOf is the Step 2 candidate the harvested entry is a version of (a technical
	// report of a published paper, an arXiv copy, …; Erik, 2026-12-08): it is added as an
	// entry of its own, and the relation is recorded once it has its final key.
	versionOf := ""
	finish := func(key string) (string, bool) {
		for _, c := range declinedTitleMatches {
			l.AddNonDoubleEntries(key, c)
		}
		if versionOf != "" && key != "" && !l.QuitWasRequested() {
			if key, other := l.MapEntryKey(key), l.MapEntryKey(versionOf); key != other && l.EntryExists(key) && l.EntryExists(other) {
				about := TQuestion{Topic: "merge", Warning: "Versions of one work",
					Entries: []TQuestionEntry{l.questionEntryWithParent("First entry (harvested)", key), l.questionEntryWithParent("Second entry (library)", other)}}
				l.askEntryRelation(about, key, other)
			}
		}
		// A "q" answered anywhere during this entry's resolution (e.g. inside
		// mergeAndCheck's field-by-field merge) must propagate up so runHarvestLoop
		// stops instead of moving on to ask about the next entry.
		return key, l.QuitWasRequested()
	}

	// The source entry is named by its "item" message; a question about it carries
	// the entry itself (shown with the question).

	// Step 1: key alias / alias match.
	// The entry is already in the library (matched via KeyToKey alias/oldie or a
	// previously confirmed AliasToKey mapping). The key match only confirms identity,
	// not that the two sides still agree field-for-field — the harvested source may
	// have been independently enriched since the library entry was first created
	// (e.g. a bib.sync-exported file that got hand-edited or re-exported elsewhere).
	// So still run it through the normal merge machinery to pick up additions;
	// MergeEntries/MaybeResolveFieldValue's priority-based lineage check keeps a
	// higher-priority source's recorded value (including a deliberately empty one,
	// e.g. DBLP confirming a field doesn't exist) from being overwritten by a
	// lower-priority challenger. This step is usually still silent (identical
	// content or plain field additions resolve without asking) but, unlike before,
	// may occasionally prompt when the two sides genuinely conflict.
	// When the titles clearly differ, the key alone does not confirm it: it is asked, and
	// unless it is the same publication, the entry goes on as one without a key match.
	keyMatch := l.harvestKeyMatch(e)
	if keyMatch != "" && l.harvestKeyDoubtful(e, keyMatch) {
		pick, version := l.askHarvestLibraryChoice(e, []string{keyMatch}, fmt.Sprintf(WarningHarvestKeyOtherTitle, e.Key))
		if l.QuitWasRequested() {
			return "", true
		}
		if pick == 0 {
			declinedTitleMatches = append(declinedTitleMatches, keyMatch)
			if version > 0 {
				versionOf = keyMatch
			}
			keyMatch = ""
		}
	}
	if keyMatch != "" {
		l.showLibraryEntry("Key match", keyMatch)
		l.Progress("Already in library as %s", keyMatch)
		finalKey := mergeAndCheck(keyMatch)
		l.fixMiscJournalField(finalKey, e.Fields)
		l.fixHowPublishedURLField(finalKey)
		collectHarvestKeys(l, e, finalKey)
		l.maybeHarvestPDF(e, finalKey)
		l.maybeHarvestGroups(e, finalKey, syncState)
		transferHarvestKey(e.Key, finalKey)
		recordStatus(finalKey)
		// "Automatic, no user interaction" no longer holds unconditionally — mergeAndCheck
		// above may have prompted and been answered "q"; propagate that up so
		// runHarvestLoop stops instead of moving on to the next entry.
		done("merged into", finalKey, "key match")
		return finalKey, l.QuitWasRequested()
	}

	// Step 1.5: DBLP key match. An exact dblp field match between source and an
	// existing library entry is conclusive — DBLP keys are unique identifiers for
	// a publication, unlike a title match, which can and does collide on unrelated
	// papers (TeXStringIndexer ignores case/hyphenation on purpose; see the
	// 2026-07-23 Schmidt/Kent incident). Runs before the title-match step so a
	// real DBLP-key match is never intercepted by a fuzzy title-match prompt for
	// the same pair — automatic, no user interaction, same as Step 1.
	if dblpKey := e.Fields[DBLPField]; dblpKey != "" {
		if canon := LookupDblpCanonical(dblpKey); canon != "" {
			if matched := l.MapEntryKey(canon); l.EntryExists(matched) {
				l.showLibraryEntry("DBLP key match in library", matched)
				finalKey := mergeAndCheck(matched)
				collectHarvestKeys(l, e, finalKey)
				l.maybeHarvestPDF(e, finalKey)
				l.maybeHarvestGroups(e, finalKey, syncState)
				transferHarvestKey(e.Key, finalKey)
				recordStatus(finalKey)
				// The DBLP key match itself needs no confirmation, but mergeAndCheck
				// above may still have prompted for a conflicting field and been
				// answered "q" — propagate that up.
				done("merged into", finalKey, "DBLP key match")
				return finish(finalKey)
			}
		}
	}

	// Step 2: title match in library (may find multiple).
	if titleMatches := l.harvestTitleMatches(e); len(titleMatches) > 0 {
		pick, version := l.askHarvestLibraryChoice(e, titleMatches, "") // the matches are in the question
		if l.QuitWasRequested() {
			return "", true
		}
		if version > 0 {
			versionOf = titleMatches[version-1]
		}
		if pick > 0 {
			finalKey := mergeAndCheck(titleMatches[pick-1])
			collectHarvestKeys(l, e, finalKey)
			l.maybeHarvestPDF(e, finalKey)
			l.maybeHarvestGroups(e, finalKey, syncState)
			transferHarvestKey(e.Key, finalKey)
			recordStatus(finalKey)
			done("merged into", finalKey, "title match")
			return finish(finalKey)
		}
		declinedTitleMatches = append(declinedTitleMatches, titleMatches...)
	}

	// Step 3: DBLP title match (only when source has no dblp field yet).
	if e.Fields[DBLPField] == "" {
		excludeDblpKeys := TStringSetNew()
		for _, k := range declinedTitleMatches {
			if dblpKey := l.EntryFieldValueity(k, DBLPField); dblpKey != "" {
				excludeDblpKeys.Add(dblpKey)
			}
		}
		chosen := l.harvestFindDblpCandidates(e, excludeDblpKeys)
		if l.QuitWasRequested() {
			return "", true
		}
		if chosen != "" {
			newKey := addHarvestEntry(l, e)
			l.AssociateDblpKey(newKey, chosen)
			defer func() { done("added as", l.MapEntryKey(newKey), "DBLP "+chosen) }()
			finalKey := l.MapEntryKey(newKey)
			l.Progress("Checking %s", finalKey)
			doAllChecks(finalKey)
			fixEntry(finalKey)
			finalKey = l.MapEntryKey(finalKey)
			collectHarvestKeys(l, e, finalKey)
			l.maybeHarvestPDF(e, finalKey)
			transferHarvestKey(e.Key, finalKey)
			recordStatus(finalKey)
			return finish(finalKey)
		}
	}

	// Step 4: no match — offer add, manual-merge, skip, ignore, or quit.
	// "m" lets the user type an EP key to merge into when they know the entry
	// is already in the library but wasn't found by title/key matching.
	// "i" ignores permanently (re-presents only if content changes) and, when
	// harvest_transfer is configured, also writes the entry verbatim to the
	// follow bib via the .sync DB weave table.
	validActions := TStringSetNew()
	validActions.Add("a").Add("k").Add("m").Add("s").Add("i").Add("q")
	switch l.WarningQuestionAbout(TQuestion{Entries: []TQuestionEntry{questionEntryOfFields("Source entry", e.Key, e.Fields)},
		Options: []TQuestionOption{{Key: "k", Value: "DBLP key"}, {Key: "m", Value: "key to merge into"}}},
		QuestionHarvestAction, validActions, "") {
	case "q":
		done("stopped", "", "")
		return "", true
	case "k":
		typed, err := Reporting.AskForInput("DBLP key")
		if err == nil && typed != "" {
			if dblpKey := l.resolveTypedDblpKey(e.Key, typed); dblpKey != "" {
				newKey := addHarvestEntry(l, e)
				l.AssociateDblpKey(newKey, dblpKey)
				sessionManualDblpAssignments++
				defer func() { done("added as", l.MapEntryKey(newKey), "DBLP "+dblpKey) }()
				finalKey := l.MapEntryKey(newKey)
				doAllChecks(finalKey)
				finalKey = l.MapEntryKey(finalKey)
				fixEntry(finalKey)
				collectHarvestKeys(l, e, finalKey)
				l.maybeHarvestPDF(e, finalKey)
				transferHarvestKey(e.Key, finalKey)
				recordStatus(finalKey)
				return finish(finalKey)
			}
		}
		if typed != "" {
			done("skipped", "", "no DBLP entry "+typed)
		} else {
			done("skipped", "", "no DBLP key given")
		}
		return "", false
	case "m":
		for {
			targetKey, err := l.AskForInput("Merge into EP key")
			if err != nil || l.QuitWasRequested() {
				return "", true
			}
			canon := l.MapEntryKey(targetKey)
			if !l.EntryExists(canon) {
				emit(TMessage{Kind: "warning", Text: fmt.Sprintf("Entry %q is not in the library: try again", targetKey), Tight: true})
				continue
			}
			l.showLibraryEntry("Merging into", canon)
			finalKey := mergeAndCheck(canon)
			done("merged into", finalKey, "chosen")
			collectHarvestKeys(l, e, finalKey)
			l.maybeHarvestPDF(e, finalKey)
			l.maybeHarvestGroups(e, finalKey, syncState)
			transferHarvestKey(e.Key, finalKey)
			recordStatus(finalKey)
			return finish(finalKey)
		}
	case "i":
		recordStatus(SyncStatusIgnored + ":" + harvestContentFingerprint(e))
		addToHarvestWeave(e)
		done("ignored", "", "")
		return "", false
	case "s":
		recordStatus("skip-content:" + harvestContentFingerprint(e))
		done("skipped", "", "")
		return "", false
	default: // "a"
		newKey := addHarvestEntry(l, e)
		defer func() { done("added as", l.MapEntryKey(newKey), "") }()
		l.Progress("  Checking %s", l.MapEntryKey(newKey))
		doAllChecks(newKey)
		finalKey := l.MapEntryKey(newKey)
		fixEntry(finalKey)
		collectHarvestKeys(l, e, finalKey)
		l.maybeHarvestPDF(e, finalKey)
		transferHarvestKey(e.Key, finalKey)
		recordStatus(finalKey)
		return finish(finalKey)
	}
}

// runHarvestLoop processes entries interactively in source-file order.
// Entries already handled (resolved, ignored, or skip-content unchanged) are silently
// skipped when syncState is non-nil. For previously resolved entries, PDF sync and
// key-alias registration are re-run on each pass.
//
// Entries that are not already resolved/skipped are then processed in two passes:
// key-matched first (harvestKeyMatch finds an existing key/hint match — Step 1 of
// runHarvestEntry), then everything else (title match, DBLP match, or a genuinely
// new entry). Step 1 still merges in any field additions/changes from the source
// (see the comment at that step), so it is usually but no longer guaranteedly
// prompt-free; the two-pass split is still worthwhile because it processes the
// most-likely-silent backlog first — including the degenerate case of a non-TTY
// run, where the first interactive question quits the whole loop immediately
// (WarningQuestion returns "q" with no TTY): without this split, everything after
// that point in file order would never even be attempted.
func (l *TBibTeXLibrary) runHarvestLoop(entries []TBibTeXEntry, syncState *TSyncState) {
	var pending []TBibTeXEntry
	for _, e := range entries { // prepared (prepareHarvestEntries): cleaned and normalised
		skip, resolvedCanon := harvestSkipStatus(e, syncState, l)
		if skip {
			if resolvedCanon != "" {
				l.fixMiscJournalField(resolvedCanon, e.Fields)
				l.fixHowPublishedURLField(resolvedCanon)
				l.maybeHarvestPDF(e, resolvedCanon)
				l.maybeHarvestGroups(e, resolvedCanon, syncState)
				if e.Key != "" {
					collectHarvestKeys(l, e, resolvedCanon)
					transferHarvestKey(e.Key, resolvedCanon)
				}
			} else if e.Key != "" && syncState != nil {
				if strings.HasPrefix(syncState.GetStatus(e.Key), SyncStatusIgnored+":") {
					addToHarvestWeave(e) // re-queue; flushed to follow .sync DB at end of run
				}
			}
			continue
		}
		pending = append(pending, e)
	}
	if len(pending) == 0 {
		return
	}

	// Each source entry is an "item" message: "[3/12] krouwel2016…" (its outcome
	// follows as an "outcome" message, from runHarvestEntry).
	n := 0
	item := func(e TBibTeXEntry) {
		n++
		text := e.Key
		if t := e.Fields[TitleField]; t != "" {
			text += ": " + t
		}
		emit(TMessage{Kind: "item", Text: text, Key: e.Key, N: n, Of: len(pending)})
	}
	var interactive []TBibTeXEntry
	autoResolved := 0
	for _, e := range pending {
		if match := l.harvestKeyMatch(e); match == "" || l.harvestKeyDoubtful(e, match) {
			interactive = append(interactive, e)
			continue
		}
		item(e)
		if _, quit := l.runHarvestEntry(e, syncState); quit {
			return
		}
		autoResolved++
	}
	if autoResolved > 0 {
		l.Progress("  Automatic pass: %d/%d entr%s resolved without interaction (%d remaining need input)",
			autoResolved, len(pending), map[bool]string{true: "y", false: "ies"}[autoResolved == 1], len(interactive))
	}

	for _, e := range interactive {
		item(e)
		if _, quit := l.runHarvestEntry(e, syncState); quit {
			return
		}
	}
}

// --- Top-level harvest commands ---

// doHarvest opens the library, parses the source bib, and runs the interactive
// harvest loop. path="" reads from stdin; withLog=false for one-off / stdin runs.
func doHarvest(sourcePath string) {
	// From stdin with no person there: read here. With one, the command line saved
	// stdin to a file for the service (saveStdin).
	tmpPath := ""
	if sourcePath == "" {
		tmpFile, err := os.CreateTemp("", "harvest_*.bib")
		if err != nil {
			emit(TMessage{Kind: "error", Text: fmt.Sprintf("Harvest: cannot create a temporary file: %s", err)})
			return
		}
		tmpPath = tmpFile.Name()
		if _, err := io.Copy(tmpFile, os.Stdin); err != nil {
			tmpFile.Close()
			os.Remove(tmpPath)
			emit(TMessage{Kind: "error", Text: fmt.Sprintf("Harvest: cannot read stdin: %s", err)})
			return
		}
		tmpFile.Close()

	} else if strings.HasPrefix(filepath.Base(sourcePath), stdinFilePrefix) && filepath.Dir(sourcePath) == filepath.Clean(localDBFolder) {
		tmpPath = sourcePath // what a command line got on stdin (saveStdin)
	}

	if !openLibraryToUpdate() {
		if tmpPath != "" {
			os.Remove(tmpPath) //nolint:errcheck
		}
		return
	}
	Library.ReadKeyNonDoublesFile()

	var entries []TBibTeXEntry

	if tmpPath != "" {
		entries, _ = Library.parseHarvestBib(tmpPath)
		os.Remove(tmpPath) //nolint:errcheck // now, not at the end: a run that is stopped does not get there
	} else {
		entries, _ = Library.parseHarvestBib(sourcePath)
	}

	if len(entries) == 0 {
		Library.Progress(ProgressHarvestSkipped)
		return
	}
	plural := "ies"
	if len(entries) == 1 {
		plural = "y"
	}
	name := filepath.Base(sourcePath)
	if tmpPath != "" {
		name = "standard input"
	}
	announceStep("Harvest of " + name)
	Library.Progress(ProgressHarvestParsed, len(entries), plural, name)

	entries = Library.prepareHarvestEntries(entries)
	Library.runHarvestLoop(entries, nil)
}

// runHarvestSync is called from doSync when mode == "harvest". The library is already open.
// State (resolved/ignored/skip-content) is tracked in the .sync DB next to the source bib.
func runHarvestSync(cfg TBibGetConfig, baseDir string) {

	sourcePath := cfg.FileName
	if filepath.Ext(sourcePath) == "" {
		sourcePath += BibFileExtension
	}
	if !filepath.IsAbs(sourcePath) {
		if baseDir != "" {
			sourcePath = filepath.Join(baseDir, sourcePath)
		} else if cwd, err := os.Getwd(); err == nil {
			sourcePath = filepath.Join(cwd, sourcePath)
		}
	}
	keysBasePath := strings.TrimSuffix(sourcePath, filepath.Ext(sourcePath))

	syncState := openSyncState(keysBasePath)
	defer syncState.close()

	// Migrate legacy .groups CSV into the .sync DB if it still exists.
	migrateLocalGroupsFile(keysBasePath+LocalGroupsExtension, syncState)

	syncGroups := TStringSetNew()
	for _, g := range cfg.SyncGroups {
		syncGroups.Add(g)
	}
	Library.harvestSyncGroups = syncGroups

	on := func(b bool) string {
		if b {
			return "on"
		}
		return "off"
	}
	Library.Progress("\nSync harvest: %s", cfg.FileName)
	Library.Progress("  fix=%-3s", on(cmdFix))
	Library.Progress("  Source: %s", sourcePath)

	entries, parseOK := Library.parseHarvestBib(sourcePath)
	if !parseOK {
		Library.Progress("  Harvest sync aborted: fix the source bib and re-run.")
		return
	}
	if len(entries) == 0 {
		Library.Progress("  Source: no entries found")
		return
	}

	entries = Library.prepareHarvestEntries(entries)

	skipped, autoResolvable := 0, 0
	for _, e := range entries {
		if skip, _ := harvestSkipStatus(e, syncState, &Library); skip {
			skipped++
			continue
		}
		if match := Library.harvestKeyMatch(e); match != "" && !Library.harvestKeyDoubtful(e, match) {
			autoResolvable++
		}
	}
	pending := len(entries) - skipped
	Library.Progress("  Source: %d entr%s total; %d synced, %d pending (%d automatic, %d need input)",
		len(entries), map[bool]string{true: "y", false: "ies"}[len(entries) == 1],
		skipped, pending, autoResolvable, pending-autoResolvable)

	pdfsBefore := len(Library.PDFFiles)
	hintsBefore := len(Library.newKeyAliases)
	Library.runHarvestLoop(entries, syncState)
	pdfsHarvested := len(Library.PDFFiles) - pdfsBefore
	hintsAdded := len(Library.newKeyAliases) - hintsBefore

	resolved, skippedContent, ignored, stillPending := 0, 0, 0, 0
	for _, e := range entries {
		if e.Key == "" {
			continue
		}
		status := syncState.GetStatus(e.Key)
		switch {
		case status == "":
			stillPending++
		case strings.HasPrefix(status, "skip-content:"):
			skippedContent++
		case strings.HasPrefix(status, SyncStatusIgnored+":"):
			ignored++
		default:
			resolved++
		}
	}
	printStatBlock("Harvest result for "+cfg.FileName, []statRow{
		{"Total source entries", fmt.Sprintf("%d", len(entries)), ""},
		{"Resolved (merged/added)", fmt.Sprintf("%d", resolved), ""},
		{"Ignored", fmt.Sprintf("%d", ignored), ""},
		{"Skipped (skip-content)", fmt.Sprintf("%d", skippedContent), ""},
		{"Pending (not yet seen)", fmt.Sprintf("%d", stillPending), ""},
		{"PDFs harvested", fmt.Sprintf("%d", pdfsHarvested), ""},
		{"Key aliases added", fmt.Sprintf("%d", hintsAdded), ""},
	}, true)
	// Mirror local groups and weave entries into the harvest_transfer target's .sync DB.
	if cmdHarvestTransferKeysPath != "" {
		followBase := strings.TrimSuffix(cmdHarvestTransferKeysPath, KeysFileExtension)
		if followSync := openSyncState(followBase); followSync != nil {
			for groupName, members := range syncState.LocalGroups() {
				for entryKey := range members.Elements() {
					followSync.AddLocalGroup(entryKey, groupName)
				}
			}
			followSync.ClearHarvestEntries()
			for _, e := range cmdHarvestWeaveEntries {
				fp := strings.TrimPrefix(syncState.GetStatus(e.Key), SyncStatusIgnored+":")
				followSync.SetHarvestEntry(TSyncHarvestEntry{
					SourceKey:   e.Key,
					EntryType:   e.Fields[EntryTypeField],
					Fields:      e.Fields,
					Fingerprint: fp,
				})
			}
			followSync.close()
		}
	}

	Library.harvestSyncGroups = TStringSetNew()

	if cfg.PruneResolved {
		pruneResolvedFromSource(sourcePath, entries, syncState)
	}
}

// pruneResolvedFromSource rewrites sourcePath keeping only entries that still need
// processing: those with no status (pending) or a "skip-content:…" status.
// Resolved and ignored entries are dropped, shrinking the source queue.
func pruneResolvedFromSource(sourcePath string, entries []TBibTeXEntry, syncState *TSyncState) {
	var keep []TBibTeXEntry
	for _, e := range entries {
		status := syncState.GetStatus(e.Key)
		if status == "" || strings.HasPrefix(status, "skip-content:") {
			keep = append(keep, e)
		}
	}
	removed := len(entries) - len(keep)
	if removed == 0 {
		return
	}
	f, err := os.Create(sourcePath)
	if err != nil {
		Library.Warning("harvest: cannot prune source bib %s: %s", sourcePath, err)
		return
	}
	defer f.Close()
	for _, e := range keep {
		entryType := e.Fields[EntryTypeField]
		fmt.Fprintf(f, "@%s{%s,\n", entryType, e.Key)
		fields := make([]string, 0, len(e.Fields))
		for field := range e.Fields {
			if field != EntryTypeField {
				fields = append(fields, field)
			}
		}
		sort.Strings(fields)
		for _, field := range fields {
			if value := e.Fields[field]; value != "" {
				fmt.Fprintf(f, "  %-16s = {%s},\n", field, value)
			}
		}
		fmt.Fprintf(f, "}\n\n")
	}
	Library.Progress("  Pruned source: %d resolved/ignored removed, %d pending remain in %s",
		removed, len(keep), sourcePath)
}

// --- Config patching ---

// patchConfigField reads the JSON config at cfgPath, sets rawKey to rawVal, and writes back.
func patchConfigField(cfgPath, rawKey string, rawVal json.RawMessage) {
	data, err := os.ReadFile(cfgPath)
	if err != nil {
		return
	}
	var m map[string]json.RawMessage
	if json.Unmarshal(data, &m) != nil {
		return
	}
	m[rawKey] = rawVal
	if out, err := json.MarshalIndent(m, "", "  "); err == nil {
		os.WriteFile(cfgPath, append(out, '\n'), 0644) //nolint:errcheck
	}
}
