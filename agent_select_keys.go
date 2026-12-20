/*
 *
 * Module:    bibdb_manager
 * Component:
 * - service
 *   - agent_select_keys
 *
 * Keys added to (or removed from) a paper's .keys file by an agent (Erik, 2026-12-04:
 * another Claude session edited a .keys file by hand, and a save in the Select tab
 * overwrote its lines). The call "select_keys" (MCP tool bib_select_keys) writes the file
 * as the service does (the old one kept as .keys.old); an open Select tab for it takes the
 * change in (TSelectSession.mergeFromFile), with its ticks.
 *
 * A key may be a global key, an alias, an old key, or the DBLP key of a library entry. A
 * key is added under its preferred alias as its local key (its global key when it has
 * none, or when the file has no local keys: key_mapping off). A publication the library
 * lacks is not added: bib_add_entry first.
 *
 * The .bib file gets the entries at the next sync: with sync, at once (agent_sync.go).
 *
 * Creator: Henderik A. Proper (e.proper@acm.org), Luxembourg, in collaboration with Claude.ai
 *
 * Version of: 04.12.2026
 *
 */

package main

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// TSelectKeyAdded is a key added to a .keys file.
type TSelectKeyAdded struct {
	Asked string `json:"asked"`
	Key   string `json:"key"`   // the global key
	Local string `json:"local"` // the key to cite it with
}

// agentKeysFile is the .keys file of folder named name (with or without .keys or .bib),
// or its only one.
func agentKeysFile(folder, name string) (string, error) {
	if folder == "" {
		return "", fmt.Errorf("select_keys: give folder (the paper's folder, with its .keys file)")
	}
	files := agentKeysFiles(folder)
	names := make([]string, len(files))
	for i, f := range files {
		names[i] = strings.TrimSuffix(filepath.Base(f), KeysFileExtension)
	}
	name = strings.TrimSuffix(strings.TrimSuffix(strings.TrimSpace(name), KeysFileExtension), BibFileExtension)
	switch {
	case name != "":
		for i, n := range names {
			if n == name {
				return files[i], nil
			}
		}
		if len(files) == 0 && FileExists(filepath.Join(folder, "bib.config")) {
			return filepath.Join(folder, name+KeysFileExtension), nil // a new one
		}
		return "", fmt.Errorf("select_keys: no %s%s in %s (there: %s)", name, KeysFileExtension, folder, strings.Join(names, ", "))
	case len(files) == 1:
		return files[0], nil
	case len(files) == 0:
		return "", fmt.Errorf("select_keys: no .keys file in %s; give name (the bib file's name in bib.config) to start one", folder)
	}
	return "", fmt.Errorf("select_keys: %s has several .keys files: give name, one of %s", folder, strings.Join(names, ", "))
}

// agentLibraryKey is the library entry a key names: a global key, alias or old key, or
// the DBLP key of an entry.
func agentLibraryKey(ro *sql.DB, k string) string {
	if g := agentResolveKey(ro, k); g != "" {
		return g
	}
	var g string
	ro.QueryRow(`SELECT entry_key FROM bib_entries WHERE field = 'dblp' AND value = ? LIMIT 1`, strings.TrimSpace(k)).Scan(&g) //nolint:errcheck
	return g
}

// agentSelectKeys is the call "select_keys": it changes the .keys file, and syncs the bib
// file when asked. When it may not be synced, nothing is changed.
func agentSelectKeys(s *TService, ro *sql.DB, a TAgentArgs) (any, error) {
	path, err := agentKeysFile(a.Folder, a.Name)
	if err != nil {
		return nil, err
	}
	if !a.Sync {
		return agentChangeKeys(ro, a)
	}
	name, err := agentSyncFile(a.Folder, strings.TrimSuffix(filepath.Base(path), KeysFileExtension))
	if err != nil {
		return nil, fmt.Errorf("%v (nothing was changed)", err)
	}
	keysBefore, readErr := os.ReadFile(path)
	out, err := agentChangeKeys(ro, a)
	if err != nil {
		return nil, err
	}
	synced, err := s.agentSync(a.Folder, name, a.client)
	if err != nil {
		// The sync did not run (refused, or the service stayed busy): the .keys file is put
		// back, so that nothing is changed, as the tool says (v30.416: it stayed changed).
		var werr error
		switch {
		case readErr == nil:
			werr = os.WriteFile(path, keysBefore, 0o644)
		case os.IsNotExist(readErr):
			werr = os.Remove(path)
		}
		if werr != nil && !os.IsNotExist(werr) {
			return nil, fmt.Errorf("%v; and the .keys file could not be put back: %v", err, werr)
		}
		return nil, fmt.Errorf("%v (nothing was changed: try again when the service is done)", err)
	}
	out["sync"] = synced
	return out, nil
}

// agentChangeKeys adds keys to the .keys file, and takes them out.
func agentChangeKeys(ro *sql.DB, a TAgentArgs) (map[string]any, error) {
	path, err := agentKeysFile(a.Folder, a.Name)
	if err != nil {
		return nil, err
	}
	if len(a.Keys) == 0 && len(a.Remove) == 0 {
		return nil, fmt.Errorf("select_keys: give keys (to add) or remove (keys to take out)")
	}
	keysFileMu.Lock()
	defer keysFileMu.Unlock()

	data, _ := os.ReadFile(path)
	var lines []string
	for _, line := range strings.Split(string(data), "\n") {
		if strings.TrimSpace(line) != "" {
			lines = append(lines, strings.TrimSpace(line))
		}
	}
	// What the file has: per line its entry, and the local keys in use.
	lineKey := make([]string, len(lines))
	has := map[string]string{} // global key → its local key
	usedLocal := map[string]bool{}
	paired, bare := 0, 0
	for i, line := range lines {
		local, canonical, _, isPaired := splitKeysLine(line)
		if isPaired {
			paired++
		} else {
			canonical, local = local, ""
			bare++
		}
		lineKey[i] = agentResolveKey(ro, canonical)
		if local == "" {
			local = canonical
		}
		usedLocal[local] = true
		if lineKey[i] != "" {
			has[lineKey[i]] = local
		}
	}
	keyMapping := paired > 0 || bare == 0 // an empty file: key_mapping on, the default
	if s := openSelectSessionFor(path); s != nil {
		keyMapping = s.File.KeyMapping
	}

	var notFound, removed, notThere []string
	drop := map[string]bool{}
	for _, k := range a.Remove {
		g := agentLibraryKey(ro, k)
		if _, in := has[g]; g == "" || !in {
			notThere = append(notThere, k)
			continue
		}
		drop[g] = true
		removed = append(removed, g)
	}
	var kept []string
	for i, line := range lines {
		if lineKey[i] != "" && drop[lineKey[i]] {
			delete(usedLocal, has[lineKey[i]])
			delete(has, lineKey[i])
			continue
		}
		kept = append(kept, line)
	}

	var added []TSelectKeyAdded
	already := map[string]string{} // asked → its local key
	var problems []string
	for _, k := range a.Keys {
		g := agentLibraryKey(ro, k)
		if g == "" {
			notFound = append(notFound, k)
			continue
		}
		if local, in := has[g]; in {
			already[k] = local
			continue
		}
		preferred := preferredAlias(g)
		local := g
		if keyMapping && preferred != "" && !usedLocal[preferred] {
			local = preferred
		}
		if usedLocal[local] {
			problems = append(problems, fmt.Sprintf("%s: its local key %s is in use for another entry", k, local))
			continue
		}
		line := g
		if keyMapping {
			line = keysLine(local, g, preferred)
		}
		kept = append(kept, line)
		has[g], usedLocal[local] = local, true
		added = append(added, TSelectKeyAdded{Asked: k, Key: g, Local: local})
	}

	if len(added) > 0 || len(removed) > 0 {
		if len(data) > 0 {
			if err := os.WriteFile(path+".old", data, 0o644); err != nil {
				return nil, fmt.Errorf("select_keys: cannot keep %s.old: %v", filepath.Base(path), err)
			}
		}
		tmp := path + ".tmp"
		if err := os.WriteFile(tmp, []byte(strings.Join(kept, "\n")+"\n"), 0o644); err != nil {
			return nil, fmt.Errorf("select_keys: cannot write %s: %v", filepath.Base(path), err)
		}
		if err := os.Rename(tmp, path); err != nil {
			return nil, fmt.Errorf("select_keys: cannot write %s: %v", filepath.Base(path), err)
		}
	}

	msg := fmt.Sprintf("%s: %d added, %d removed.", filepath.Base(path), len(added), len(removed))
	if len(added)+len(removed) > 0 {
		msg += " Cite an added entry with its local key. An open Select tab shows the change."
		if !a.Sync {
			msg += " The .bib file gets it at the next sync: call bib_sync, run `" + syncCommand() + "` in the folder, or ask the person to press Sync in the Select tab."
		}
	}
	if len(notFound) > 0 {
		msg += " Not in the library: " + strings.Join(notFound, ", ") + " (bib_dblp finds a publication in DBLP, bib_add_entry adds it; then call this again)."
	}
	return map[string]any{"file": path, "added": added, "already": already, "removed": removed,
		"not_in_file": notThere, "not_found": notFound, "problems": problems, "message": msg}, nil
}

// openSelectSessionFor is the open Select tab of a .keys file (nil: none).
func openSelectSessionFor(path string) *TSelectSession {
	selectSessionsMu.Lock()
	defer selectSessionsMu.Unlock()
	for _, s := range selectSessions {
		if filepath.Clean(s.File.keysPath()) == filepath.Clean(path) {
			return s
		}
	}
	return nil
}

// syncCommand is the command that syncs a paper's folder with this library (run in the folder).
func syncCommand() string {
	return "bibdb_manager -base " + filepath.Join(bibTeXFolder, bibTeXBaseName) + " -sync"
}
