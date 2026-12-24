/*
 *
 * Module:    bibdb_manager
 * Component:
 * - bibtex_library
 *   - bibtex_library_sync_db
 *
 * Per-bib-file SQLite snapshot store for bidirectional sync (.sync file).
 * Records the exact state (field values, group memberships, PDF md5) of each
 * entry as it was written to the bib at the last successful sync. This common-
 * ancestor snapshot enables field-level three-way merge in subsequent syncs.
 *
 * Isolation strategy: home copy lives next to the bib file; a working copy is
 * kept in local_db_folder during the sync session. On open, the home copy is
 * copied to cache (no recovery prompt on stale working copy — unlike the main
 * DB, an interrupted sync's partial working copy is never meaningful). On
 * close, the working copy is copied back to the home path when dirty.
 *
 * Write model: every mutation writes to SQLite immediately (point-write).
 * No batch flush. The in-memory maps serve as a read cache only; they are
 * updated after each successful DB write. If a DB write fails, the in-memory
 * state remains at its pre-call value (consistent with the DB).
 *
 * Creator: Henderik A. Proper (e.proper@acm.org), Luxembourg, in collaboration with Claude.ai
 *
 * Version of: 18.06.2026
 *
 */

package main

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// TSyncHarvestEntry holds a verbatim bib entry to emit in a follow-mode bib.
// Populated by harvest when the user chooses "i" (ignore) for an entry.
type TSyncHarvestEntry struct {
	SourceKey   string
	EntryType   string
	Fields      map[string]string
	Fingerprint string // matches the "ignored:<fp>" status in sync_status
}

// TSyncEntry holds the last-synced state for one entry.
type TSyncEntry struct {
	CanonicalKey string
	OutputKey    string
	Fields       map[string]string // all fields as written to bib (excl. noise)
	Groups       TStringSet        // all group assignments for this entry in the bib (managed + local)
	PDFMd5       string            // MD5 of local PDF copy (pdf_files="local"; "" otherwise)
	DBHash       string            // subsetDBFingerprint at last sync (for db-changed detection)
	BibHash      string            // subsetBibFingerprint of the entry as written (for bib-changed detection)
	SyncTime     int64             // Unix timestamp of last sync
}

// TSyncState holds the full in-memory sync snapshot for one bib file.
type TSyncState struct {
	homePath       string
	workingPath    string
	isolated       bool // whether home ≠ working (local_db_folder active)
	db             *sql.DB
	entries        map[string]*TSyncEntry
	statuses       map[string]string            // source_key → status ("waived", "ignored", …)
	localGroups    TStringSetMap                // entry_key → set of local group names (harvest mode)
	harvestEntries map[string]*TSyncHarvestEntry // source_key → verbatim bib entry (follow mode)
	dirty          bool // true after any successful DB write; gates home-copy on close
}

// Sync status constants used across modes.
const (
	SyncStatusIgnored = "ignored" // harvest: write verbatim to follow bib, do not merge
)

// syncWorkingPath returns the working (cache) path for a given home sync path.
func syncWorkingPath(homePath string) string {
	if localDBFolder == "" {
		return homePath
	}
	return filepath.Join(localDBFolder, filepath.Base(homePath))
}

// openSyncState opens (or creates) the .sync SQLite DB for the bib at
// keysBasePath. It copies the home file to local_db_folder if isolation is
// active, creates the schema if needed, and bulk-loads all tables into memory.
// Returns nil when the open fails (caller should treat as empty state).
func openSyncState(keysBasePath string) *TSyncState {
	homePath := keysBasePath + SyncDbExtension
	workingPath := syncWorkingPath(homePath)
	isolated := workingPath != homePath

	if isolated {
		if err := os.MkdirAll(filepath.Dir(workingPath), 0o755); err != nil {
			dbInteraction.Warning("sync: cannot create cache dir %s: %s", filepath.Dir(workingPath), err)
			return nil
		}
		if FileExists(homePath) {
			// Always overwrite working copy from home — no recovery prompt.
			if err := copyFile(homePath, workingPath); err != nil {
				dbInteraction.Warning("sync: cannot copy %s to cache: %s", homePath, err)
				return nil
			}
		}
	}

	openPath := workingPath
	conn, err := sql.Open(sqliteDatabaseDriver, openPath)
	if err != nil {
		dbInteraction.Warning("sync: cannot open %s: %s", openPath, err)
		return nil
	}

	s := &TSyncState{
		homePath:       homePath,
		workingPath:    workingPath,
		isolated:       isolated,
		db:             conn,
		entries:        make(map[string]*TSyncEntry),
		localGroups:    TStringSetMap{},
		harvestEntries: make(map[string]*TSyncHarvestEntry),
	}
	if !s.ensureSchema() {
		conn.Close()
		return nil
	}
	s.loadAll()
	return s
}

// close closes the DB connection, copies the working DB back to the home path
// if isolation is active and any writes were made, then removes the working copy.
func (s *TSyncState) close() {
	if s == nil || s.db == nil {
		return
	}
	s.db.Close()
	s.db = nil
	if s.isolated {
		if s.dirty {
			if err := copyFile(s.workingPath, s.homePath); err != nil {
				dbInteraction.Warning("sync: cannot copy working sync DB back to %s: %s", s.homePath, err)
			}
		}
		if err := os.Remove(s.workingPath); err != nil && !os.IsNotExist(err) {
			dbInteraction.Warning("sync: cannot remove working sync DB %s: %s", s.workingPath, err)
		}
	}
}

// get returns the snapshot for canonicalKey, or nil if absent.
func (s *TSyncState) get(canonicalKey string) *TSyncEntry {
	if s == nil {
		return nil
	}
	return s.entries[canonicalKey]
}

// set records a snapshot entry (replaces any existing entry for the same key).
// Writes to SQLite first; updates the in-memory cache only on success.
func (s *TSyncState) set(e TSyncEntry) {
	if s == nil {
		return
	}
	syncTime := e.SyncTime
	if syncTime == 0 {
		syncTime = time.Now().Unix()
		e.SyncTime = syncTime
	}

	tx, err := s.db.Begin()
	if err != nil {
		dbInteraction.Warning("sync: set begin tx failed: %s", err)
		return
	}

	if _, err := tx.Exec(
		`INSERT INTO sync_manifest (canonical_key, output_key, db_hash, bib_hash, sync_time)
		 VALUES (?, ?, ?, ?, ?)
		 ON CONFLICT(canonical_key) DO UPDATE SET
		     output_key=excluded.output_key, db_hash=excluded.db_hash,
		     bib_hash=excluded.bib_hash, sync_time=excluded.sync_time`,
		e.CanonicalKey, e.OutputKey, e.DBHash, e.BibHash, syncTime,
	); err != nil {
		tx.Rollback()
		dbInteraction.Warning("sync: set manifest failed: %s", err)
		return
	}

	if _, err := tx.Exec(`DELETE FROM sync_entries WHERE canonical_key = ?`, e.CanonicalKey); err != nil {
		tx.Rollback()
		dbInteraction.Warning("sync: set entries delete failed: %s", err)
		return
	}
	for field, value := range e.Fields {
		if value == "" {
			continue
		}
		if _, err := tx.Exec(
			`INSERT INTO sync_entries (canonical_key, field, value) VALUES (?, ?, ?)`,
			e.CanonicalKey, field, value,
		); err != nil {
			tx.Rollback()
			dbInteraction.Warning("sync: set entry field insert failed: %s", err)
			return
		}
	}

	if _, err := tx.Exec(`DELETE FROM sync_groups WHERE canonical_key = ?`, e.CanonicalKey); err != nil {
		tx.Rollback()
		dbInteraction.Warning("sync: set groups delete failed: %s", err)
		return
	}
	for group := range e.Groups.Elements() {
		if _, err := tx.Exec(
			`INSERT INTO sync_groups (canonical_key, group_name) VALUES (?, ?)`,
			e.CanonicalKey, group,
		); err != nil {
			tx.Rollback()
			dbInteraction.Warning("sync: set group insert failed: %s", err)
			return
		}
	}

	if _, err := tx.Exec(`DELETE FROM sync_pdfs WHERE canonical_key = ?`, e.CanonicalKey); err != nil {
		tx.Rollback()
		dbInteraction.Warning("sync: set pdfs delete failed: %s", err)
		return
	}
	if e.PDFMd5 != "" {
		if _, err := tx.Exec(
			`INSERT INTO sync_pdfs (canonical_key, pdf_md5) VALUES (?, ?)`,
			e.CanonicalKey, e.PDFMd5,
		); err != nil {
			tx.Rollback()
			dbInteraction.Warning("sync: set pdf insert failed: %s", err)
			return
		}
	}

	if err := tx.Commit(); err != nil {
		dbInteraction.Warning("sync: set commit failed: %s", err)
		return
	}

	cp := e
	s.entries[e.CanonicalKey] = &cp
	s.dirty = true
}

// delete removes the snapshot for canonicalKey.
// Writes to SQLite first; updates the in-memory cache only on success.
func (s *TSyncState) delete(canonicalKey string) {
	if s == nil {
		return
	}
	if _, ok := s.entries[canonicalKey]; !ok {
		return
	}

	tx, err := s.db.Begin()
	if err != nil {
		dbInteraction.Warning("sync: delete begin tx failed: %s", err)
		return
	}
	for _, stmt := range []string{
		`DELETE FROM sync_entries WHERE canonical_key = ?`,
		`DELETE FROM sync_groups WHERE canonical_key = ?`,
		`DELETE FROM sync_pdfs WHERE canonical_key = ?`,
		`DELETE FROM sync_manifest WHERE canonical_key = ?`,
	} {
		if _, err := tx.Exec(stmt, canonicalKey); err != nil {
			tx.Rollback()
			dbInteraction.Warning("sync: delete failed: %s", err)
			return
		}
	}
	if err := tx.Commit(); err != nil {
		dbInteraction.Warning("sync: delete commit failed: %s", err)
		return
	}

	delete(s.entries, canonicalKey)
	s.dirty = true
}

// keys returns all canonical keys in the snapshot, sorted.
func (s *TSyncState) keys() []string {
	if s == nil {
		return nil
	}
	keys := make([]string, 0, len(s.entries))
	for k := range s.entries {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// contains reports whether canonicalKey has a snapshot entry.
func (s *TSyncState) contains(canonicalKey string) bool {
	if s == nil {
		return false
	}
	_, ok := s.entries[canonicalKey]
	return ok
}

// --- schema ---

const syncSchemaSQL = `
CREATE TABLE IF NOT EXISTS sync_manifest (
    canonical_key TEXT NOT NULL PRIMARY KEY,
    output_key    TEXT NOT NULL,
    db_hash       TEXT NOT NULL DEFAULT '',
    bib_hash      TEXT NOT NULL DEFAULT '',
    sync_time     INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS sync_entries (
    canonical_key TEXT NOT NULL,
    field         TEXT NOT NULL,
    value         TEXT NOT NULL,
    PRIMARY KEY (canonical_key, field)
);
CREATE TABLE IF NOT EXISTS sync_groups (
    canonical_key TEXT NOT NULL,
    group_name    TEXT NOT NULL,
    PRIMARY KEY (canonical_key, group_name)
);
CREATE TABLE IF NOT EXISTS sync_pdfs (
    canonical_key TEXT NOT NULL PRIMARY KEY,
    pdf_md5       TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS sync_status (
    source_key TEXT NOT NULL PRIMARY KEY,
    status     TEXT NOT NULL,
    set_time   INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS local_groups (
    entry_key  TEXT NOT NULL,
    group_name TEXT NOT NULL,
    PRIMARY KEY (entry_key, group_name)
);
CREATE TABLE IF NOT EXISTS sync_harvest (
    source_key  TEXT NOT NULL PRIMARY KEY,
    entry_type  TEXT NOT NULL DEFAULT '',
    fingerprint TEXT NOT NULL DEFAULT ''
);
CREATE TABLE IF NOT EXISTS sync_harvest_seen (
    source_key  TEXT NOT NULL PRIMARY KEY,
    fingerprint TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS sync_harvest_fields (
    source_key TEXT NOT NULL,
    field      TEXT NOT NULL,
    value      TEXT NOT NULL,
    PRIMARY KEY (source_key, field)
);
`

func (s *TSyncState) ensureSchema() bool {
	// One-time migration: rename old sync_weave tables if they still exist.
	s.db.Exec(`ALTER TABLE sync_weave RENAME TO sync_harvest`)
	s.db.Exec(`ALTER TABLE sync_weave_fields RENAME TO sync_harvest_fields`)
	if _, err := s.db.Exec(syncSchemaSQL); err != nil {
		dbInteraction.Warning("sync: schema creation failed: %s", err)
		return false
	}
	return true
}

// --- bulk load ---

func (s *TSyncState) loadAll() {
	// Load manifest (canonical_key → output_key, sync_time).
	manifest := map[string]*TSyncEntry{}
	rows, err := s.db.Query(`SELECT canonical_key, output_key, db_hash, bib_hash, sync_time FROM sync_manifest`)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var e TSyncEntry
			rows.Scan(&e.CanonicalKey, &e.OutputKey, &e.DBHash, &e.BibHash, &e.SyncTime)
			e.Fields = make(map[string]string)
			e.Groups = TStringSetNew()
			manifest[e.CanonicalKey] = &e
		}
	}

	// Load field values.
	rows2, err := s.db.Query(`SELECT canonical_key, field, value FROM sync_entries`)
	if err == nil {
		defer rows2.Close()
		for rows2.Next() {
			var key, field, value string
			rows2.Scan(&key, &field, &value)
			if e, ok := manifest[key]; ok {
				e.Fields[field] = value
			}
		}
	}

	// Load group memberships.
	rows3, err := s.db.Query(`SELECT canonical_key, group_name FROM sync_groups`)
	if err == nil {
		defer rows3.Close()
		for rows3.Next() {
			var key, group string
			rows3.Scan(&key, &group)
			if e, ok := manifest[key]; ok {
				e.Groups.Add(group)
			}
		}
	}

	// Load PDF md5s.
	rows4, err := s.db.Query(`SELECT canonical_key, pdf_md5 FROM sync_pdfs`)
	if err == nil {
		defer rows4.Close()
		for rows4.Next() {
			var key, md5 string
			rows4.Scan(&key, &md5)
			if e, ok := manifest[key]; ok {
				e.PDFMd5 = md5
			}
		}
	}

	s.entries = make(map[string]*TSyncEntry, len(manifest))
	for k, e := range manifest {
		s.entries[k] = e
	}

	// Load per-source-key status flags.
	s.statuses = make(map[string]string)
	rows5, err := s.db.Query(`SELECT source_key, status FROM sync_status`)
	if err == nil {
		defer rows5.Close()
		for rows5.Next() {
			var key, status string
			rows5.Scan(&key, &status)
			if key != "" && status != "" {
				s.statuses[key] = status
			}
		}
	}

	// Load local group memberships (harvest mode: groups not synced to main DB).
	rows6, err := s.db.Query(`SELECT entry_key, group_name FROM local_groups`)
	if err == nil {
		defer rows6.Close()
		for rows6.Next() {
			var entryKey, groupName string
			rows6.Scan(&entryKey, &groupName)
			if entryKey != "" && groupName != "" {
				s.localGroups.AddValueToStringSetMap(groupName, entryKey)
			}
		}
	}

	// Load harvest entries (follow mode: verbatim bib entries from ignored harvest sources).
	harvestManifest := map[string]*TSyncHarvestEntry{}
	rows7, err := s.db.Query(`SELECT source_key, entry_type, fingerprint FROM sync_harvest`)
	if err == nil {
		defer rows7.Close()
		for rows7.Next() {
			var he TSyncHarvestEntry
			rows7.Scan(&he.SourceKey, &he.EntryType, &he.Fingerprint)
			he.Fields = make(map[string]string)
			harvestManifest[he.SourceKey] = &he
		}
	}
	rows8, err := s.db.Query(`SELECT source_key, field, value FROM sync_harvest_fields`)
	if err == nil {
		defer rows8.Close()
		for rows8.Next() {
			var key, field, value string
			rows8.Scan(&key, &field, &value)
			if he, ok := harvestManifest[key]; ok {
				he.Fields[field] = value
			}
		}
	}
	s.harvestEntries = harvestManifest
}

// SetHarvestEntry records a verbatim bib entry for follow-mode output.
// Writes to SQLite first; updates the in-memory cache only on success.
func (s *TSyncState) SetHarvestEntry(he TSyncHarvestEntry) {
	if s == nil {
		return
	}
	tx, err := s.db.Begin()
	if err != nil {
		dbInteraction.Warning("sync: SetHarvestEntry begin tx failed: %s", err)
		return
	}
	if _, err := tx.Exec(
		`INSERT INTO sync_harvest (source_key, entry_type, fingerprint) VALUES (?, ?, ?)
		 ON CONFLICT(source_key) DO UPDATE SET
		     entry_type=excluded.entry_type, fingerprint=excluded.fingerprint`,
		he.SourceKey, he.EntryType, he.Fingerprint,
	); err != nil {
		tx.Rollback()
		dbInteraction.Warning("sync: SetHarvestEntry harvest upsert failed: %s", err)
		return
	}
	if _, err := tx.Exec(`DELETE FROM sync_harvest_fields WHERE source_key = ?`, he.SourceKey); err != nil {
		tx.Rollback()
		dbInteraction.Warning("sync: SetHarvestEntry fields delete failed: %s", err)
		return
	}
	for field, value := range he.Fields {
		if value == "" || field == EntryTypeField {
			continue
		}
		if _, err := tx.Exec(
			`INSERT INTO sync_harvest_fields (source_key, field, value) VALUES (?, ?, ?)`,
			he.SourceKey, field, value,
		); err != nil {
			tx.Rollback()
			dbInteraction.Warning("sync: SetHarvestEntry field insert failed: %s", err)
			return
		}
	}
	if err := tx.Commit(); err != nil {
		dbInteraction.Warning("sync: SetHarvestEntry commit failed: %s", err)
		return
	}

	cp := he
	cp.Fields = make(map[string]string, len(he.Fields))
	for k, v := range he.Fields {
		cp.Fields[k] = v
	}
	s.harvestEntries[he.SourceKey] = &cp
	s.dirty = true
}

// DeleteHarvestEntry removes the harvest entry for sourceKey (e.g. when user merges it later).
// Writes to SQLite first; updates the in-memory cache only on success.
func (s *TSyncState) DeleteHarvestEntry(sourceKey string) {
	if s == nil {
		return
	}
	if _, ok := s.harvestEntries[sourceKey]; !ok {
		return
	}
	if _, err := s.db.Exec(`DELETE FROM sync_harvest_fields WHERE source_key = ?`, sourceKey); err != nil {
		dbInteraction.Warning("sync: DeleteHarvestEntry fields delete failed: %s", err)
		return
	}
	if _, err := s.db.Exec(`DELETE FROM sync_harvest WHERE source_key = ?`, sourceKey); err != nil {
		dbInteraction.Warning("sync: DeleteHarvestEntry failed: %s", err)
		return
	}
	delete(s.harvestEntries, sourceKey)
	s.dirty = true
}

// ClearHarvestEntries removes all harvest entries (called before rebuilding from current run).
// Writes to SQLite first; updates the in-memory cache only on success.
func (s *TSyncState) ClearHarvestEntries() {
	if s == nil {
		return
	}
	if len(s.harvestEntries) == 0 {
		return
	}
	if _, err := s.db.Exec(`DELETE FROM sync_harvest_fields`); err != nil {
		dbInteraction.Warning("sync: ClearHarvestEntries fields delete failed: %s", err)
		return
	}
	if _, err := s.db.Exec(`DELETE FROM sync_harvest`); err != nil {
		dbInteraction.Warning("sync: ClearHarvestEntries failed: %s", err)
		return
	}
	s.harvestEntries = make(map[string]*TSyncHarvestEntry)
	s.dirty = true
}

// AllHarvestEntries returns all harvest entries sorted by source key.
func (s *TSyncState) AllHarvestEntries() []*TSyncHarvestEntry {
	if s == nil {
		return nil
	}
	entries := make([]*TSyncHarvestEntry, 0, len(s.harvestEntries))
	for _, he := range s.harvestEntries {
		entries = append(entries, he)
	}
	sort.Slice(entries, func(i, j int) bool {
		return entries[i].SourceKey < entries[j].SourceKey
	})
	return entries
}

// GetStatus returns the sync status for sourceKey ("waived", "ignored", etc.) or "".
func (s *TSyncState) GetStatus(sourceKey string) string {
	if s == nil {
		return ""
	}
	return s.statuses[sourceKey]
}

// SetStatus sets or clears the sync status for sourceKey.
// An empty status string removes the entry.
// Writes to SQLite first; updates the in-memory cache only on success.
func (s *TSyncState) SetStatus(sourceKey, status string) {
	if s == nil {
		return
	}
	if status == "" {
		if _, err := s.db.Exec(`DELETE FROM sync_status WHERE source_key = ?`, sourceKey); err != nil {
			dbInteraction.Warning("sync: SetStatus delete failed: %s", err)
			return
		}
		delete(s.statuses, sourceKey)
	} else {
		if _, err := s.db.Exec(
			`INSERT INTO sync_status (source_key, status, set_time) VALUES (?, ?, ?)
			 ON CONFLICT(source_key) DO UPDATE SET status=excluded.status, set_time=excluded.set_time`,
			sourceKey, status, time.Now().Unix(),
		); err != nil {
			dbInteraction.Warning("sync: SetStatus upsert failed: %s", err)
			return
		}
		s.statuses[sourceKey] = status
	}
	s.dirty = true
}

// SeenFingerprint is the content of a harvested entry when it was last harvested into the
// library (v30.467: changed since, it is harvested again); "" when not known.
func (s *TSyncState) SeenFingerprint(sourceKey string) string {
	if s == nil {
		return ""
	}
	var fp string
	s.db.QueryRow(`SELECT fingerprint FROM sync_harvest_seen WHERE source_key = ?`, sourceKey).Scan(&fp) //nolint:errcheck // none: ""
	return fp
}

// SetSeenFingerprint keeps the content of a harvested entry as harvested into the library.
func (s *TSyncState) SetSeenFingerprint(sourceKey, fp string) {
	if s == nil || sourceKey == "" {
		return
	}
	if _, err := s.db.Exec(`INSERT INTO sync_harvest_seen (source_key, fingerprint) VALUES (?, ?)
		ON CONFLICT(source_key) DO UPDATE SET fingerprint = excluded.fingerprint`, sourceKey, fp); err != nil {
		dbInteraction.Warning("sync: SetSeenFingerprint failed: %s", err)
		return
	}
	s.dirty = true
}

// AddLocalGroup records that entryKey belongs to groupName in the local (non-DB) group set.
// Writes to SQLite first; updates the in-memory cache only on success.
func (s *TSyncState) AddLocalGroup(entryKey, groupName string) {
	if s == nil || entryKey == "" || groupName == "" {
		return
	}
	if _, err := s.db.Exec(
		`INSERT OR IGNORE INTO local_groups (entry_key, group_name) VALUES (?, ?)`,
		entryKey, groupName,
	); err != nil {
		dbInteraction.Warning("sync: AddLocalGroup failed: %s", err)
		return
	}
	s.localGroups.AddValueToStringSetMap(groupName, entryKey)
	s.dirty = true
}

// LocalGroups returns the full local-groups map (group → set of entry keys).
func (s *TSyncState) LocalGroups() TStringSetMap {
	if s == nil {
		return TStringSetMap{}
	}
	return s.localGroups
}

// DoSetSyncStatus opens the .sync DB at stemPath and sets (or clears) the status
// for sourceKey. Called directly from the CLI — no main library needed.
func DoSetSyncStatus(status, sourceKey, stemPath string) {
	syncPath, _ := resolveSyncPath(stemPath)
	conn, err := openSyncDirect(syncPath)
	if err != nil {
		messagef("set_sync_status: cannot open %s: %s\n", syncPath, err)
		return
	}
	defer conn.Close()

	if status == "" {
		if _, err := conn.Exec(`DELETE FROM sync_status WHERE source_key = ?`, sourceKey); err != nil {
			messagef("set_sync_status: delete failed: %s\n", err)
			return
		}
		messagef("Cleared status for %s in %s\n", sourceKey, syncPath)
	} else {
		if _, err := conn.Exec(
			`INSERT INTO sync_status (source_key, status, set_time) VALUES (?, ?, ?)
			 ON CONFLICT(source_key) DO UPDATE SET status=excluded.status, set_time=excluded.set_time`,
			sourceKey, status, time.Now().Unix(),
		); err != nil {
			messagef("set_sync_status: upsert failed: %s\n", err)
			return
		}
		messagef("Set status %q for %s in %s\n", status, sourceKey, syncPath)
	}
}

// --- export / import ---

// syncTableNames maps the short names accepted on the CLI to the actual SQL table names.
var syncTableNames = map[string]string{
	"manifest": "sync_manifest",
	"entries":  "sync_entries",
	"groups":   "sync_groups",
	"pdfs":     "sync_pdfs",
}

// syncTableColumns defines the column list for each table (in export/import order).
var syncTableColumns = map[string][]string{
	"sync_manifest": {"canonical_key", "output_key", "db_hash", "bib_hash", "sync_time"},
	"sync_entries":  {"canonical_key", "field", "value"},
	"sync_groups":   {"canonical_key", "group_name"},
	"sync_pdfs":     {"canonical_key", "pdf_md5"},
}

// resolveSyncPath returns (syncFilePath, tablesDir) from a stem (no extension) or
// a full path including .sync.
func resolveSyncPath(stem string) (syncPath, tablesDir string) {
	stem = strings.TrimSuffix(stem, SyncDbExtension)
	return stem + SyncDbExtension, stem + ".tables"
}

// openSyncDirect opens the .sync SQLite at path for direct read/write (no cache
// isolation — for manual export/import operations only).
func openSyncDirect(syncPath string) (*sql.DB, error) {
	conn, err := sql.Open(sqliteDatabaseDriver, syncPath)
	if err != nil {
		return nil, err
	}
	if _, err := conn.Exec(syncSchemaSQL); err != nil {
		conn.Close()
		return nil, err
	}
	return conn, nil
}

// DoExportSync exports the named sync tables (or "all") from stemPath.sync to
// stemPath.tables/<table>.csv. Called from the -export_sync CLI handler.
func DoExportSync(tableSpec, stemPath string) {
	syncPath, tablesDir := resolveSyncPath(stemPath)
	if !FileExists(syncPath) {
		messagef("export_sync: %s not found\n", syncPath)
		return
	}
	conn, err := openSyncDirect(syncPath)
	if err != nil {
		messagef("export_sync: cannot open %s: %s\n", syncPath, err)
		return
	}
	defer conn.Close()

	if err := os.MkdirAll(tablesDir, 0o755); err != nil {
		messagef("export_sync: cannot create %s: %s\n", tablesDir, err)
		return
	}

	tables := resolveSyncTableSpec(tableSpec)
	for _, tbl := range tables {
		csvPath := filepath.Join(tablesDir, tbl+".csv")
		if err := exportSyncTableToCSV(conn, tbl, csvPath); err != nil {
			messagef("export_sync: %s: %s\n", tbl, err)
		} else {
			messagef("Exported %s → %s\n", tbl, csvPath)
		}
	}
}

// DoImportSync imports the named sync tables (or "all") from stemPath.tables/<table>.csv
// into stemPath.sync. Called from the -import_sync CLI handler.
func DoImportSync(tableSpec, stemPath string) {
	syncPath, tablesDir := resolveSyncPath(stemPath)
	conn, err := openSyncDirect(syncPath)
	if err != nil {
		messagef("import_sync: cannot open %s: %s\n", syncPath, err)
		return
	}
	defer conn.Close()

	tables := resolveSyncTableSpec(tableSpec)
	for _, tbl := range tables {
		csvPath := filepath.Join(tablesDir, tbl+".csv")
		if !FileExists(csvPath) {
			messagef("import_sync: %s not found — skipped\n", csvPath)
			continue
		}
		if err := importSyncTableFromCSV(conn, tbl, csvPath); err != nil {
			messagef("import_sync: %s: %s\n", tbl, err)
		} else {
			messagef("Imported %s ← %s\n", tbl, csvPath)
		}
	}
}

func resolveSyncTableSpec(spec string) []string {
	if spec == "all" {
		return []string{"sync_manifest", "sync_entries", "sync_groups", "sync_pdfs"}
	}
	short := strings.ToLower(strings.TrimSpace(spec))
	if full, ok := syncTableNames[short]; ok {
		return []string{full}
	}
	// Accept full names (sync_manifest etc.) directly.
	if _, ok := syncTableColumns[short]; ok {
		return []string{short}
	}
	messagef("export/import_sync: unknown table %q (valid: manifest, entries, groups, pdfs, all)\n", spec)
	return nil
}

func exportSyncTableToCSV(conn *sql.DB, tbl, csvPath string) error {
	cols, ok := syncTableColumns[tbl]
	if !ok {
		return fmt.Errorf("unknown table %q", tbl)
	}
	rows, err := conn.Query(fmt.Sprintf("SELECT %s FROM %s ORDER BY 1, 2", strings.Join(cols, ", "), tbl))
	if err != nil {
		return err
	}
	defer rows.Close()

	f, err := os.Create(csvPath)
	if err != nil {
		return err
	}
	defer f.Close()

	fmt.Fprintf(f, "%s\n", strings.Join(cols, ";"))
	vals := make([]any, len(cols))
	ptrs := make([]any, len(cols))
	for i := range vals {
		ptrs[i] = &vals[i]
	}
	for rows.Next() {
		if err := rows.Scan(ptrs...); err != nil {
			return err
		}
		parts := make([]string, len(cols))
		for i, v := range vals {
			switch t := v.(type) {
			case string:
				parts[i] = t
			case int64:
				parts[i] = fmt.Sprintf("%d", t)
			case []byte:
				parts[i] = string(t)
			default:
				parts[i] = fmt.Sprintf("%v", t)
			}
		}
		fmt.Fprintf(f, "%s\n", strings.Join(parts, ";"))
	}
	return rows.Err()
}

func importSyncTableFromCSV(conn *sql.DB, tbl, csvPath string) error {
	cols, ok := syncTableColumns[tbl]
	if !ok {
		return fmt.Errorf("unknown table %q", tbl)
	}
	data, err := os.ReadFile(csvPath)
	if err != nil {
		return err
	}
	lines := strings.Split(strings.TrimRight(string(data), "\n"), "\n")
	if len(lines) < 1 {
		return nil
	}
	// Skip header line.
	lines = lines[1:]

	tx, err := conn.Begin()
	if err != nil {
		return err
	}
	if _, err := tx.Exec("DELETE FROM " + tbl); err != nil {
		tx.Rollback()
		return err
	}
	placeholders := strings.Repeat("?,", len(cols))
	placeholders = placeholders[:len(placeholders)-1]
	stmt, err := tx.Prepare(fmt.Sprintf("INSERT INTO %s (%s) VALUES (%s)", tbl, strings.Join(cols, ","), placeholders))
	if err != nil {
		tx.Rollback()
		return err
	}
	defer stmt.Close()

	for _, line := range lines {
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, ";", len(cols))
		for len(parts) < len(cols) {
			parts = append(parts, "")
		}
		args := make([]any, len(cols))
		for i, p := range parts {
			args[i] = p
		}
		if _, err := stmt.Exec(args...); err != nil {
			tx.Rollback()
			return fmt.Errorf("inserting row %q: %w", line, err)
		}
	}
	return tx.Commit()
}
