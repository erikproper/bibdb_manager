/*
 *
 * Module:    bibdb_manager
 * Component:
 * - sync
 *   - sync_file_names
 *
 * A bib file of a folder may not be named "bib" (Erik, 2026-12-07): its own config,
 * bib.config, would be the folder's bib.config, and each sync then mixed the two (the
 * FWF PI folder lost its biber_mode and file_names). Such files are renamed at the start
 * of a sync: bib.bib, bib.keys, … become reference.bib, reference.keys, … (the first of
 * reference, references, bibliography that is free), in bib.config's file_names and in
 * the folder's LaTeX files (\addbibresource{bib.bib}, \bibliography{…,bib,…}).
 *
 * Creator: Henderik A. Proper (e.proper@acm.org), Luxembourg, in collaboration with Claude.ai
 *
 * Version of: 07.12.2026
 *
 */

package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// reservedBibName is the bib file name that clashes with the folder's bib.config.
const reservedBibName = "bib"

// renameReservedBibNames renames the files of a bib file named "bib" in the folder dir,
// and the name in file_names (rawMap, bib.config's) and the LaTeX files; it tells
// whether file_names changed. A clash it cannot solve (every new name taken) is an error.
func renameReservedBibNames(dir string, rawMap map[string]json.RawMessage) (bool, error) {
	var fileNames string
	json.Unmarshal(rawMap["file_names"], &fileNames) //nolint:errcheck
	names := strings.Split(fileNames, ";")
	at := -1
	for i, n := range names {
		if strings.TrimSpace(n) == reservedBibName {
			at = i
		}
	}
	if at < 0 && fileNames == "" && FileExists(filepath.Join(dir, reservedBibName+KeysFileExtension)) {
		at = len(names) - 1 // no file_names: the folder's only .keys file is meant
	}
	if at < 0 {
		return false, nil
	}
	files := reservedBibFiles(dir)
	newName := ""
	for _, candidate := range []string{"reference", "references", "bibliography"} {
		free := true
		for _, f := range files {
			free = free && !FileExists(filepath.Join(dir, candidate+strings.TrimPrefix(f, reservedBibName)))
		}
		if free && !strings.Contains(";"+fileNames+";", ";"+candidate+";") {
			newName = candidate
			break
		}
	}
	if newName == "" {
		return false, fmt.Errorf("a bib file may not be named %q (it clashes with the folder's bib.config), and reference, references and bibliography are taken: rename %s.* by hand", reservedBibName, reservedBibName)
	}
	for _, f := range files {
		to := newName + strings.TrimPrefix(f, reservedBibName)
		if err := os.Rename(filepath.Join(dir, f), filepath.Join(dir, to)); err != nil {
			return false, fmt.Errorf("renaming %s to %s: %w", f, to, err)
		}
		messagef("Renamed %s to %s: a bib file may not be named %q (it clashes with the folder's bib.config)\n", f, to, reservedBibName)
	}
	for _, tex := range renameBibInLaTeX(dir, newName) {
		messagef("Changed %s: %s.bib is now %s.bib\n", tex, reservedBibName, newName)
	}
	if fileNames == "" {
		return false, nil
	}
	names[at] = newName
	rawMap["file_names"], _ = json.Marshal(strings.Join(names, ";"))
	return true, nil
}

// reservedBibFiles are the files of the bib file "bib" in dir (bib.bib, bib.keys,
// bib.bib.md5, …), not bib.config.
func reservedBibFiles(dir string) []string {
	found, _ := filepath.Glob(filepath.Join(dir, reservedBibName+".*"))
	var out []string
	for _, f := range found {
		if base := filepath.Base(f); base != reservedBibName+ConfigFileExtension && !strings.HasPrefix(base, reservedBibName+ConfigFileExtension+".") {
			out = append(out, base)
		}
	}
	return out
}

var (
	reAddBibResource = regexp.MustCompile(`(\\addbibresource(?:\[[^\]]*\])?\{)` + reservedBibName + `(\.bib)?\}`)
	reBibliography   = regexp.MustCompile(`(\\(?:bibliography|nobibliography|putbib)(?:\[[^\]]*\])?\{)([^}]*)\}`)
)

// renameBibInLaTeX replaces the bib file "bib" by newName in dir's LaTeX files; it gives
// the files changed.
func renameBibInLaTeX(dir, newName string) []string {
	found, _ := filepath.Glob(filepath.Join(dir, "*.tex"))
	var changed []string
	for _, path := range found {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		text := renameBibInText(string(data), newName)
		if text != string(data) && os.WriteFile(path, []byte(text), 0o644) == nil {
			changed = append(changed, filepath.Base(path))
		}
	}
	return changed
}

// renameBibInText is renameBibInLaTeX for one text.
func renameBibInText(text, newName string) string {
	text = reAddBibResource.ReplaceAllString(text, "${1}"+newName+"${2}}")
	return reBibliography.ReplaceAllStringFunc(text, func(m string) string {
		parts := reBibliography.FindStringSubmatch(m)
		files := strings.Split(parts[2], ",")
		for i, f := range files {
			switch strings.TrimSpace(f) {
			case reservedBibName:
				files[i] = strings.Replace(f, reservedBibName, newName, 1)
			case reservedBibName + ".bib":
				files[i] = strings.Replace(f, reservedBibName+".bib", newName+".bib", 1)
			}
		}
		return parts[1] + strings.Join(files, ",") + "}"
	})
}
