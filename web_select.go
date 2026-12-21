package main

// Select tabs in the web UI (Erik, 2026-11-24): `-select [<file>]`, run in a
// project folder, opens for each of its bib files (file_names in ./bib.config,
// with a .keys file: all modes but full and harvest), or for <file> only, a tab
// "Select: <file>" in the web UI. The tab is the Search table with a tick box
// before each entry: ticking an entry adds it to the file's .keys, unticking
// removes it.
//
// Ticks: yellow = selected. Unticking an entry whose local key (in .keys)
// differs from its preferred alias turns the tick blue: the old local key is
// kept until the next save, so ticking it again restores it ("oops"). Ticking
// an unselected entry adds it under its preferred alias (the canonical key
// when key_mapping is off).
//
// The selection lives in the service (a page reload keeps it); Save writes the
// .keys file (the old one kept as .keys.old, as a sync does); Sync saves, then
// runs -sync <file> in the project folder as a job (output in the Log tab;
// without a person there, so a sync asking questions stops at the first).
// Lines of the .keys file whose entry the library does not know are kept as
// they are.

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

var cmdSelect bool

// TSelectFile is one bib file of a project, as -select sends it to the service.
type TSelectFile struct {
	Dir        string `json:"dir"`
	Name       string `json:"name"`
	KeyMapping bool   `json:"key_mapping"`
}

// Tick states of an entry in a Select tab.
const (
	selectOff  = 0
	selectOn   = 1 // yellow
	selectKept = 2 // blue: unticked, its old local key kept until the next save
)

// TSelectEntry is an entry of a selection: its local key (On), or the old one
// kept (Kept).
type TSelectEntry struct {
	Local string
	State int
}

// TSelectSession is one Select tab.
type TSelectSession struct {
	ID       string
	File     TSelectFile
	mu       sync.Mutex
	entries  map[string]*TSelectEntry // by canonical key
	order    []string                 // canonical keys: the .keys file's order, added ones after
	unknown  []string                 // .keys lines whose entry the library does not know (kept as they are)
	changes  int                      // changes since the last save
	edits    int                      // changes ever (the "only selected" list is redone after one)
	message  string                   // the last save's or sync's outcome
	opened   time.Time
	base     tKeysFile       // the .keys file as last read or saved here
	touched  map[string]bool // entries ticked or unticked here since the last save
	external int             // changes taken in from the file (the page reloads its list)
	outside  string          // what was taken in last
	gitOnce  sync.Once
	git      bool // the folder is in a git working tree (gitOnce)
}

var (
	selectSessions   = map[string]*TSelectSession{}
	selectSessionsMu sync.Mutex
	keysFileMu       sync.Mutex // a .keys file read and written by the service (a Select tab, select_keys)
)

func (f TSelectFile) keysPath() string { return filepath.Join(f.Dir, f.Name+KeysFileExtension) }

// ---- the command line side ----

// selectFiles reads ./bib.config and returns the files a Select tab is for:
// those with a .keys file in use (all modes but full and harvest), or only only.
func selectFiles(only string) ([]TSelectFile, error) {
	if !FileExists("bib.config") {
		return nil, fmt.Errorf("there is no bib.config in this folder")
	}
	base, ok := readBibGetConfig()
	if !ok {
		return nil, fmt.Errorf("bib.config could not be read")
	}
	dir, _ := os.Getwd()
	names := base.FileNames
	if names == "" {
		names = base.FileName
	}
	var files []TSelectFile
	var skipped []string // the files in a mode without a .keys file
	found := false
	for _, name := range strings.Split(names, ";") {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		if only != "" && name != only && name != strings.TrimSuffix(only, BibFileExtension) {
			continue
		}
		found = true
		cfg, ok := readFileConfig(base, name, ".")
		if !ok {
			continue
		}
		if cfg.Mode == "full" || cfg.Mode == "harvest" { // the modes without a .keys file
			if only != "" {
				return nil, fmt.Errorf("%s is synced in mode %q, which has no .keys file", name, cfg.Mode)
			}
			skipped = append(skipped, fmt.Sprintf("%s (mode %q)", name, cfg.Mode))
			continue
		}
		files = append(files, TSelectFile{Dir: dir, Name: name, KeyMapping: cfg.KeyMapping})
	}
	if only != "" && !found {
		return nil, fmt.Errorf("%s is not among the file_names in bib.config (%s)", only, names)
	}
	if len(files) == 0 {
		if len(skipped) > 0 {
			return nil, fmt.Errorf("bib.config has no file in a mode with a .keys file (pull, follow or subset): %s; set its \"mode\" in bib.config to \"follow\" when the library is to fill it", strings.Join(skipped, ", "))
		}
		return nil, fmt.Errorf("bib.config names no bib file (file_names)")
	}
	return files, nil
}

// doSelect is -select [<file>]: the service opens a Select tab per file, and
// the web UI is brought up on the first.
func doSelect() {
	only := ""
	if len(flag.Args()) > 0 {
		only = flag.Args()[0]
	}
	files, err := selectFiles(only)
	if err != nil {
		messagef("-select: %s.\n", err)
		endRun(1)
	}
	conn := dialService()
	if conn == nil {
		messagef("No service runs for %s; start it with -start.\n", bibTeXBaseName)
		endRun(1)
	}
	defer conn.Close()
	data, _ := json.Marshal(files)
	newFrameSender(conn).send(serviceFrame{T: "select", D: string(data)}) //nolint:errcheck
	var f serviceFrame
	if json.NewDecoder(bufio.NewReader(conn)).Decode(&f) != nil || f.T != "out" {
		messageln("The service did not open the Select tabs.")
		endRun(1)
	}
	address, hash, _ := strings.Cut(strings.TrimSpace(f.D), "#")
	for _, file := range files {
		messagef("Select tab for %s.\n", file.Name)
	}
	if !reuseBrowserTabAt(address, "#"+hash) {
		if err := openInBrowser(address + "#" + hash); err != nil {
			messagef("Open %s#%s in a browser (%s).\n", address, hash, err)
		}
	}
}

// ---- the service side ----

// openSelectSessions opens (or reuses) a session per file; it returns the id
// of the first.
func openSelectSessions(files []TSelectFile) string {
	selectSessionsMu.Lock()
	defer selectSessionsMu.Unlock()
	first := ""
	for _, f := range files {
		var session *TSelectSession
		for _, s := range selectSessions {
			if s.File.Dir == f.Dir && s.File.Name == f.Name {
				session = s // already open: keep its state
			}
		}
		if session == nil {
			b := make([]byte, 4)
			rand.Read(b) //nolint:errcheck
			session = &TSelectSession{ID: hex.EncodeToString(b), File: f, opened: time.Now()}
			session.read()
			selectSessions[session.ID] = session
			fmt.Fprintf(os.Stderr, "%s  select tab for %s (%d entries)\n", time.Now().Format(time.DateTime),
				f.keysPath(), len(session.entries))
			saveSelectTabsLocked()
		}
		if first == "" {
			first = session.ID
		}
	}
	return first
}

// tKeysFile is a .keys file as a Select tab reads it: canonical keys in the file's order,
// their local keys, and the lines whose entry the library does not know.
type tKeysFile struct {
	order   []string
	local   map[string]string
	unknown []string
	mod     time.Time // the file's modification time ("" when it is missing)
	size    int64
}

// readKeysForSelect reads a .keys file: "local;canonical" lines, or with the preferred
// alias as a third column (a bare key is a canonical one; its local key is "" here). Old
// keys are mapped to their entry.
func readKeysForSelect(path string) tKeysFile {
	kf := tKeysFile{local: map[string]string{}}
	if fi, err := os.Stat(path); err == nil {
		kf.mod, kf.size = fi.ModTime(), fi.Size()
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return kf
	}
	ro, err := openReadOnly()
	if err != nil {
		return kf
	}
	defer ro.Close()
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		local, canonical, _, paired := splitKeysLine(line)
		if !paired {
			canonical, local = local, ""
		}
		key := agentResolveKey(ro, canonical)
		if key == "" {
			kf.unknown = append(kf.unknown, line)
			continue
		}
		if _, dup := kf.local[key]; dup {
			kf.unknown = append(kf.unknown, line)
			continue
		}
		kf.local[key] = local
		kf.order = append(kf.order, key)
	}
	return kf
}

// read loads the session's .keys file.
func (s *TSelectSession) read() {
	s.entries = map[string]*TSelectEntry{}
	s.order, s.unknown, s.changes = nil, nil, 0
	s.touched = map[string]bool{}
	kf := readKeysForSelect(s.File.keysPath())
	s.unknown = kf.unknown
	for _, key := range kf.order {
		local := kf.local[key]
		if local == "" {
			local = s.newLocal(key)
		}
		kf.local[key] = local
		s.entries[key] = &TSelectEntry{Local: local, State: selectOn}
		s.order = append(s.order, key)
	}
	s.base = kf
}

// mergeFromFile takes in what someone else changed in the .keys file since the tab read
// or saved it (Erik, 2026-12-04: another Claude session added keys, and a save here
// overwrote them): keys added there are ticked here, keys removed there are dropped here,
// a new local key there is taken; an entry ticked or unticked here since the last save
// keeps what was done here. The lines of unknown entries are the file's. It tells whether
// anything changed (s.mu held).
func (s *TSelectSession) mergeFromFile() bool {
	path := s.File.keysPath()
	var mod time.Time
	var size int64
	if fi, err := os.Stat(path); err == nil {
		mod, size = fi.ModTime(), fi.Size()
	}
	if mod.Equal(s.base.mod) && size == s.base.size {
		return false
	}
	now := readKeysForSelect(path)
	for _, key := range now.order {
		if now.local[key] == "" {
			now.local[key] = s.newLocal(key)
		}
	}
	changed, added, removed := false, 0, 0
	for _, key := range now.order {
		local := now.local[key]
		if was, had := s.base.local[key]; (had && was == local) || s.touched[key] {
			continue
		}
		if e := s.entries[key]; e != nil {
			e.Local, e.State = local, selectOn
		} else {
			s.entries[key] = &TSelectEntry{Local: local, State: selectOn}
			s.order = append(s.order, key)
			added++
		}
		changed = true
	}
	for key := range s.base.local {
		if _, still := now.local[key]; !still && !s.touched[key] && s.entries[key] != nil {
			delete(s.entries, key)
			s.removeFromOrder(key)
			changed = true
			removed++
		}
	}
	if strings.Join(now.unknown, "\n") != strings.Join(s.unknown, "\n") {
		s.unknown = now.unknown
		changed = true
	}
	s.base = now
	if changed {
		s.edits++
		s.external++
		if added+removed > 0 {
			s.outside = fmt.Sprintf("Taken in from %s at %s: %d added, %d removed outside this tab.",
				filepath.Base(path), time.Now().Format("15:04:05"), added, removed)
		}
		fmt.Fprintf(os.Stderr, "%s  select: %s changed outside the tab (%d added, %d removed); taken in\n",
			time.Now().Format(time.DateTime), path, added, removed)
	}
	return changed
}

// preferredAlias is an entry's preferred alias ("" when it has none).
func preferredAlias(key string) string {
	ro, err := openReadOnly()
	if err != nil {
		return ""
	}
	defer ro.Close()
	var alias string
	ro.QueryRow(`SELECT value FROM bib_entries WHERE entry_key = ? AND field = 'preferredalias'`, key).Scan(&alias) //nolint:errcheck
	return alias
}

// preferredAliases are the preferred aliases of these entries.
func preferredAliases(keys []string) map[string]string {
	out := map[string]string{}
	ro, err := openReadOnly()
	if err != nil {
		return out
	}
	defer ro.Close()
	for _, key := range keys {
		var alias string
		if ro.QueryRow(`SELECT value FROM bib_entries WHERE entry_key = ? AND field = 'preferredalias'`, key).Scan(&alias) == nil {
			out[key] = alias
		}
	}
	return out
}

// newLocal is the local key an entry gets when it is added: its preferred
// alias, or its own key when there is none or key_mapping is off.
func (s *TSelectSession) newLocal(key string) string {
	if !s.File.KeyMapping {
		return key
	}
	if alias := preferredAlias(key); alias != "" {
		return alias
	}
	return key
}

// toggle turns an entry's tick: on → off (or kept, when its local key is not
// its preferred alias), kept → on (with its old local key), off → on (with its
// preferred alias). It returns the new state, or an error (a local key in use).
func (s *TSelectSession) toggle(key string) (int, error) {
	if ro, err := openReadOnly(); err == nil { // an old key: its entry
		var canonical string
		if ro.QueryRow(`SELECT key FROM old_keys WHERE alias = ?`, key).Scan(&canonical) == nil {
			key = canonical
		}
		ro.Close()
	}
	keysFileMu.Lock()
	defer keysFileMu.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.mergeFromFile()
	s.touched[key] = true
	e := s.entries[key]
	switch {
	case e != nil && e.State == selectOn:
		if s.File.KeyMapping && e.Local != preferredAlias(key) {
			e.State = selectKept
		} else {
			delete(s.entries, key)
			s.removeFromOrder(key)
		}
	case e != nil && e.State == selectKept:
		if other := s.localInUse(e.Local, key); other != "" {
			return e.State, fmt.Errorf("the local key %s is in use for %s", e.Local, other)
		}
		e.State = selectOn
	default:
		local := s.newLocal(key)
		if other := s.localInUse(local, key); other != "" {
			return selectOff, fmt.Errorf("the local key %s is in use for %s", local, other)
		}
		s.entries[key] = &TSelectEntry{Local: local, State: selectOn}
		s.order = append(s.order, key)
	}
	s.changes++
	s.edits++
	if e := s.entries[key]; e != nil {
		return e.State, nil
	}
	return selectOff, nil
}

// localInUse returns the entry (other than key) that has local as its local
// key in the selection, ticked or kept.
func (s *TSelectSession) localInUse(local, key string) string {
	for k, e := range s.entries {
		if k != key && e.Local == local {
			return k
		}
	}
	return ""
}

func (s *TSelectSession) removeFromOrder(key string) {
	for i, k := range s.order {
		if k == key {
			s.order = append(s.order[:i], s.order[i+1:]...)
			return
		}
	}
}

// state is an entry's tick state.
func (s *TSelectSession) state(key string) int {
	if e := s.entries[key]; e != nil {
		return e.State
	}
	return selectOff
}

// save writes the .keys file: the ticked entries in order, then the lines of
// unknown entries; the kept (blue) ones are dropped. The old file is kept as
// .keys.old.
func (s *TSelectSession) save() error {
	keysFileMu.Lock()
	defer keysFileMu.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.mergeFromFile()
	var b strings.Builder
	var order []string
	preferred := preferredAliases(s.order)
	for _, key := range s.order {
		e := s.entries[key]
		if e == nil {
			continue
		}
		if e.State != selectOn {
			delete(s.entries, key)
			continue
		}
		order = append(order, key)
		if s.File.KeyMapping {
			b.WriteString(keysLine(e.Local, key, preferred[key]) + "\n")
		} else {
			b.WriteString(key + "\n")
		}
	}
	for _, line := range s.unknown {
		b.WriteString(line + "\n")
	}
	path := s.File.keysPath()
	if FileExists(path) {
		if err := os.Rename(path, path+".old"); err != nil {
			return err
		}
	}
	if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
		return err
	}
	s.order, s.changes = order, 0
	s.edits++
	s.touched, s.outside = map[string]bool{}, ""
	s.base = tKeysFile{local: map[string]string{}, unknown: s.unknown}
	for _, key := range order {
		s.base.order = append(s.base.order, key)
		s.base.local[key] = s.entries[key].Local
	}
	if fi, err := os.Stat(path); err == nil {
		s.base.mod, s.base.size = fi.ModTime(), fi.Size()
	}
	s.message = fmt.Sprintf("Saved %s (%d entries) at %s.", filepath.Base(path), len(order), time.Now().Format("15:04:05"))
	fmt.Fprintf(os.Stderr, "%s  select: saved %s (%d entries)\n", time.Now().Format(time.DateTime), path, len(order))
	return nil
}

// selectedPositions are the index positions of the entries ticked or kept.
func (s *TSelectSession) selectedPositions(x *TWebIndex) map[int32]bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[int32]bool{}
	for key := range s.entries {
		if i, ok := x.pos[key]; ok {
			out[i] = true
		}
	}
	return out
}

// TSelectInfo is a Select tab as the page sees it.
type TSelectInfo struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Dir      string `json:"dir"`
	Selected int    `json:"selected"`
	Kept     int    `json:"kept"`
	Unknown  int    `json:"unknown"`
	Changes  int    `json:"changes"`
	Message  string `json:"message"`
	Git      bool   `json:"git,omitempty"` // the files are in a git repository: Git Push
	External int    `json:"external"`      // changes taken in from the .keys file
	Outside  string `json:"outside"`       // what was taken in last
}

func (s *TSelectSession) info() TSelectInfo {
	keysFileMu.Lock()
	defer keysFileMu.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.mergeFromFile()
	s.gitOnce.Do(func() {
		out, err := exec.Command("git", "-C", s.File.Dir, "rev-parse", "--is-inside-work-tree").Output()
		s.git = err == nil && strings.TrimSpace(string(out)) == "true"
	})
	info := TSelectInfo{ID: s.ID, Name: s.File.Name, Dir: tildePath(s.File.Dir), Unknown: len(s.unknown),
		Changes: s.changes, Message: s.message, Git: s.git, External: s.external, Outside: s.outside}
	for _, e := range s.entries {
		if e.State == selectOn {
			info.Selected++
		} else {
			info.Kept++
		}
	}
	return info
}

func selectSession(id string) *TSelectSession {
	selectSessionsMu.Lock()
	defer selectSessionsMu.Unlock()
	return selectSessions[id]
}

// handleSelects answers the open Select tabs (GET /api/selects), in the order
// they were opened.
func (w *TWebUI) handleSelects(rw http.ResponseWriter, r *http.Request) {
	selectSessionsMu.Lock()
	list := make([]*TSelectSession, 0, len(selectSessions))
	for _, s := range selectSessions {
		list = append(list, s)
	}
	selectSessionsMu.Unlock()
	sort.Slice(list, func(i, j int) bool { return list[i].opened.Before(list[j].opened) })
	infos := make([]TSelectInfo, 0, len(list))
	for _, s := range list {
		infos = append(infos, s.info())
	}
	writeJSON(rw, infos)
}

// handleSelect acts on a Select tab (POST /api/select/<id>/<action>): toggle
// (key=…), save, sync, close (discard=1 closes with unsaved changes).
func (w *TWebUI) handleSelect(rw http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(rw, "not allowed", http.StatusMethodNotAllowed)
		return
	}
	id, action, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"+w.token+"/api/select/"), "/")
	s := selectSession(id)
	if s == nil {
		http.Error(rw, "this Select tab is closed", http.StatusNotFound)
		return
	}
	reply := func(extra map[string]any) {
		out := map[string]any{"info": s.info()}
		for k, v := range extra {
			out[k] = v
		}
		writeJSON(rw, out)
	}
	switch action {
	case "toggle":
		state, err := s.toggle(r.FormValue("key"))
		extra := map[string]any{"state": state}
		if err != nil {
			extra["error"] = err.Error()
		}
		s.mu.Lock()
		if e := s.entries[r.FormValue("key")]; e != nil {
			extra["local"] = e.Local
		}
		s.mu.Unlock()
		reply(extra)
	case "save":
		if err := s.save(); err != nil {
			http.Error(rw, err.Error(), http.StatusInternalServerError)
			return
		}
		reply(nil)
	case "sync":
		if err := s.save(); err != nil {
			http.Error(rw, err.Error(), http.StatusInternalServerError)
			return
		}
		bibPath := filepath.Join(s.File.Dir, s.File.Name+BibFileExtension)
		before, _ := os.Stat(bibPath)
		selected := s.info().Selected
		s.mu.Lock()
		s.message = "Saved; syncing " + s.File.Name + " (see the Activity tab)…" // before the job: it may end at once
		s.mu.Unlock()
		if err := w.service.runWebJob([]string{"-sync", s.File.Name}, s.File.Dir, func(code int) {
			msg := syncOutcome(code, s.File.Name, bibPath, before, selected)
			fmt.Fprintf(os.Stderr, "%s  select: %s\n", time.Now().Format(time.DateTime), msg)
			s.mu.Lock()
			s.message = msg
			s.mu.Unlock()
		}); err != nil {
			http.Error(rw, err.Error(), http.StatusConflict)
			return
		}
		reply(nil)
	case "candidates": // the selected entries with DBLP candidates (-1: not known yet)
		keys, known := s.dblpCandidates()
		n := len(keys)
		if !known {
			n = -1
		}
		reply(map[string]any{"candidates": n})
	case "match": // run the DBLP match for them, questions in the Dialogue tab
		keys, _ := s.dblpCandidates()
		if len(keys) == 0 {
			http.Error(rw, "No selected entry has DBLP candidates.", http.StatusConflict)
			return
		}
		title := fmt.Sprintf("DBLP candidates of %d entr%s in %s", len(keys), map[bool]string{true: "y", false: "ies"}[len(keys) == 1], s.File.Name)
		if err := w.service.runActionsJob(title, [][]string{append([]string{"-fix_candidates"}, keys...)}, false, nil); err != nil {
			http.Error(rw, err.Error(), http.StatusConflict)
			return
		}
		reply(map[string]any{"started": len(keys)})
	case "duplicates": // the selected entries whose title group has unresolved duplicates (-1: not known yet)
		keys, known := s.selectedWith(duplicateKeys)
		n := len(keys)
		if !known {
			n = -1
		}
		reply(map[string]any{"duplicates": n})
	case "fixdup": // fix their duplicates, questions in the Dialogue tab
		keys, _ := s.selectedWith(duplicateKeys)
		if len(keys) == 0 {
			http.Error(rw, "No selected entry has possible duplicates.", http.StatusConflict)
			return
		}
		title := fmt.Sprintf("Duplicates of %d entr%s in %s", len(keys), map[bool]string{true: "y", false: "ies"}[len(keys) == 1], s.File.Name)
		if err := w.service.runActionsJob(title, [][]string{append([]string{"-fix_duplicates"}, keys...)}, false, nil); err != nil {
			http.Error(rw, err.Error(), http.StatusConflict)
			return
		}
		reply(map[string]any{"started": len(keys)})
	case "gitpush":
		// Three tasks in a row, each with its report (Erik, 2026-11-29): save the .keys
		// file, sync the .bib file, commit and push the two.
		bibPath := filepath.Join(s.File.Dir, s.File.Name+BibFileExtension)
		var before os.FileInfo
		selected := 0
		outcome := func(msg string) {
			fmt.Fprintf(os.Stderr, "%s  select: %s\n", time.Now().Format(time.DateTime), msg)
			s.mu.Lock()
			s.message = msg
			s.mu.Unlock()
		}
		steps := []tWebStep{
			{title: "Save " + s.File.Name + KeysFileExtension, run: func() int {
				if err := s.save(); err != nil {
					outcome("Not saved: " + err.Error())
					fmt.Fprintln(os.Stderr, "Not saved: "+err.Error())
					return 1
				}
				before, _ = os.Stat(bibPath)
				selected = s.info().Selected
				s.mu.Lock()
				msg := s.message
				s.message = msg + " Syncing " + s.File.Name + " (see the Activity tab)…"
				s.mu.Unlock()
				fmt.Fprintln(os.Stderr, msg)
				return 0
			}},
			{args: []string{"-sync", s.File.Name}, then: func(code int) string {
				msg := syncOutcome(code, s.File.Name, bibPath, before, selected)
				outcome(msg)
				return msg
			}},
			{title: "Git Push: " + s.File.Name, run: func() int {
				msg, err := s.gitPush(func(line string) { fmt.Fprintln(os.Stderr, "  "+line) })
				fmt.Fprintln(os.Stderr, msg)
				outcome(msg)
				if err != nil {
					return 1
				}
				return 0
			}},
		}
		s.mu.Lock()
		s.message = "Saving, syncing and pushing " + s.File.Name + " (see the Activity tab)…"
		s.mu.Unlock()
		if err := w.service.runWebTasks(steps, s.File.Dir, func([]int) {}); err != nil {
			http.Error(rw, err.Error(), http.StatusConflict)
			return
		}
		reply(nil)
	case "close":
		if s.info().Changes > 0 && r.FormValue("discard") != "1" {
			http.Error(rw, "unsaved changes", http.StatusConflict)
			return
		}
		selectSessionsMu.Lock()
		delete(selectSessions, id)
		saveSelectTabsLocked()
		selectSessionsMu.Unlock()
		fmt.Fprintf(os.Stderr, "%s  select tab for %s closed\n", time.Now().Format(time.DateTime), s.File.keysPath())
		rw.WriteHeader(http.StatusNoContent)
	default:
		http.NotFound(rw, r)
	}
}

// runWebJob runs a command as a job started from the web UI, in dir, in the
// background (output to the service log and the Log tab; no person to answer
// questions). done gets its exit code. An error: another job runs.
func (s *TService) runWebJob(args []string, dir string, done func(int)) error {
	return s.runWebJobs([][]string{args}, dir, nil, func(codes []int) { done(codes[0]) })
}

// runWebJobs runs commands one after the other as jobs in one go (no other job
// in between), in dir, in the background; their output also goes to out (when
// not nil). done gets their exit codes; a command that fails ends the run (the
// codes stop there).
func (s *TService) runWebJobs(cmds [][]string, dir string, out frameSink, done func([]int)) error {
	if len(cmds) == 0 {
		done(nil)
		return nil
	}
	return s.runWebSteps([]tWebStep{{args: cmds[0]}}, cmds[1:], dir, out, done)
}

// tWebStep is one task of a row of tasks started from the web UI, each with its own
// report in the Activity tab: a command run as a job (args), or the service's own work
// (run, named title). then, when set, is told the step's exit code and says its outcome,
// the last line of its report.
type tWebStep struct {
	args  []string
	title string
	run   func() int
	then  func(code int) string
	check func() string // a command's: just before it runs, why it may not (said in its report), or ""
	from  string        // the task's trigger ("": web UI)
}

// runWebTasks runs the steps one after the other, each as a task of its own, in one go
// (no other job in between), in dir, in the background. done gets their exit codes; a
// step that fails ends the row (the codes stop there).
func (s *TService) runWebTasks(steps []tWebStep, dir string, done func([]int)) error {
	if len(steps) == 0 {
		done(nil)
		return nil
	}
	return s.runWebSteps(steps, nil, dir, nil, done)
}

// runWebSteps runs the steps, each as a task of its own; more are commands run after
// the last step as part of its task (runWebJobs: one task).
func (s *TService) runWebSteps(steps []tWebStep, more [][]string, dir string, out frameSink, done func([]int)) error {
	argsOf := func(st tWebStep) []string {
		if st.args != nil {
			return st.args
		}
		return []string{"(" + st.title + ")"}
	}
	fromOf := func(st tWebStep) string {
		if st.from != "" {
			return st.from
		}
		return "web UI"
	}
	titleOf := func(st tWebStep) string {
		if st.args != nil {
			return jobTitle(st.args)
		}
		return st.title
	}
	s.mu.Lock()
	if s.busy || s.stopping.Load() {
		running := s.runningJob()
		s.mu.Unlock()
		return fmt.Errorf("The service is busy (%s); try again when it is done", running)
	}
	job := newJob(titleOf(steps[0]), fromOf(steps[0]))
	s.busy, s.ownJob, s.jobStop, s.jobArgs, s.jobFrom = true, false, nil, argsOf(steps[0]), time.Now()
	s.job = job
	s.mu.Unlock()
	var sink frameSink = logSink{}
	if out != nil {
		sink = teeSink{logSink{}, out}
	}
	go func() {
		var codes []int
		for i, st := range steps {
			if i > 0 { // the previous task's last lines are in its report: a task of its own
				flushServiceStderr()
				job = newJob(titleOf(st), fromOf(st))
				s.mu.Lock()
				s.job, s.jobStop = job, nil
				s.mu.Unlock()
			}
			s.mu.Lock()
			s.jobArgs = argsOf(st)
			s.mu.Unlock()
			code := 0
			why := ""
			if st.check != nil {
				why = st.check()
			}
			switch {
			case why != "":
				fmt.Fprintln(os.Stderr, why)
				code = 1
			case st.args != nil:
				for _, args := range append([][]string{st.args}, more...) {
					if code = s.runWebCommand(job, args, dir, sink); code != 0 {
						break
					}
				}
			default:
				code = st.run()
			}
			if st.then != nil {
				if line := st.then(code); line != "" {
					fmt.Fprintln(os.Stderr, line)
				}
			}
			codes = append(codes, code)
			if code != 0 {
				break
			}
			if i < len(steps)-1 {
				flushServiceStderr()
				job.finish(0)
			}
		}
		if readLibraryUnpushed() != nil {
			s.schedulePush()
		}
		s.mu.Lock()
		s.busy, s.jobStop, s.job, s.lastActive = false, nil, nil, time.Now()
		s.mu.Unlock()
		job.finish(codes[len(codes)-1])
		done(codes)
	}()
	return nil
}

// runWebCommand runs a command as (part of) the job, in dir, and is its exit code.
func (s *TService) runWebCommand(job *TJob, args []string, dir string, sink frameSink) int {
	s.mu.Lock()
	s.jobArgs = args
	s.mu.Unlock()
	fmt.Fprintf(os.Stderr, "%s  job (web UI): %s (in %s)\n", time.Now().Format(time.DateTime), strings.Join(args, " "), dir)
	req := serviceFrame{T: "run", Args: append([]string{"-base", libraryBase()}, args...), Version: AppVersion,
		Base: libraryBase(), Cwd: dir}
	sio := &TSocketIO{out: sink, lines: make(chan string), job: job}
	sio.endInput()
	code := 2
	if positional, ok := parseJobArguments(req.Args); ok {
		s.mu.Lock()
		s.jobStop = func() { job.withdraw(); sio.interrupt() }
		s.mu.Unlock()
		deferServicePush = true
		cwd, _ := os.Getwd()
		if err := os.Chdir(dir); err == nil {
			code = s.runJobInService(req, positional, sio)
			os.Chdir(cwd) //nolint:errcheck
		} else {
			fmt.Fprintf(os.Stderr, "%s  cannot use the folder %s: %s\n", time.Now().Format(time.DateTime), dir, err)
		}
	}
	sio.finished.Store(true)
	fmt.Fprintf(os.Stderr, "%s  job (web UI) ended with code %d\n", time.Now().Format(time.DateTime), code)
	return code
}

// teeSink sends a job's output to two sinks.
type teeSink struct{ a, b frameSink }

func (t teeSink) send(f serviceFrame) error {
	t.a.send(f) //nolint:errcheck
	return t.b.send(f)
}

// collectSink keeps a job's messages (for a reply to the page).
type collectSink struct {
	mu sync.Mutex
	b  strings.Builder
}

func (c *collectSink) send(f serviceFrame) error {
	if f.T != "out" && f.T != "err" && f.T != "info" {
		return nil
	}
	c.mu.Lock()
	c.b.WriteString(f.D)
	c.mu.Unlock()
	return nil
}

func (c *collectSink) text() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return reANSIEscape.ReplaceAllString(c.b.String(), "")
}

// version counts the session's changes (and saves, which drop the kept ones).
func (s *TSelectSession) version() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.edits
}

// gitPush commits the project's .bib and .keys files, and only these two (Erik,
// 2026-11-27), when they changed, and pushes the repository's branch. say (when not nil)
// is told each step.
func (s *TSelectSession) gitPush(say func(string)) (string, error) {
	if say == nil {
		say = func(string) {}
	}
	dir, files := s.File.Dir, []string{s.File.Name + BibFileExtension, s.File.Name + KeysFileExtension}
	git := func(args ...string) (string, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		out, err := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...).CombinedOutput()
		return strings.TrimSpace(string(out)), err
	}
	var present []string
	for _, f := range files {
		if FileExists(filepath.Join(dir, f)) {
			present = append(present, f)
		}
	}
	say("Committing and pushing " + strings.Join(present, " and ") + " in " + dir + ":")
	if out, err := git(append([]string{"add", "--"}, present...)...); err != nil {
		return "Git Push: git add failed: " + out, err
	}
	committed := false
	if _, err := git(append([]string{"diff", "--cached", "--quiet", "--"}, present...)...); err != nil { // staged changes
		say("Committing the changes")
		if out, err := git(append([]string{"commit", "-m", "Update " + strings.Join(present, " and "), "--"}, present...)...); err != nil {
			return "Git Push: git commit failed: " + out, err
		}
		committed = true
	} else {
		say("No changes to commit")
	}
	files2 := strings.Join(present, " and ")
	// Nothing new to push (the files unchanged, nothing waiting): no push at all.
	if out, err := git("rev-list", "--count", "@{upstream}..HEAD"); err == nil && strings.TrimSpace(out) == "0" {
		return fmt.Sprintf("%s unchanged: nothing to push.", files2), nil
	}
	// The remote may have commits of its own (Overleaf: edits made there): ours go on top
	// of them first. Other local changes are set aside meanwhile, and put back as they
	// were, staged or not (git's --autostash unstages them).
	stashed := false
	if out, _ := git("status", "--porcelain", "--untracked-files=no"); out != "" {
		if out, err := git("stash", "push", "-q", "-m", "bibdb_manager Git Push"); err != nil {
			return "Git Push: could not set the other local changes aside (git stash): " + out, err
		}
		stashed = true
	}
	restore := func() string {
		if !stashed {
			return ""
		}
		if out, err := git("stash", "pop", "-q", "--index"); err != nil {
			return " Your other local changes are in the stash (git stash pop): " + out
		}
		return ""
	}
	say("Taking in the remote's changes (git pull --rebase)")
	if out, err := git("pull", "--rebase"); err != nil {
		git("rebase", "--abort") //nolint:errcheck // leave the repository as it was
		return "Git Push: the remote has changes that do not combine with this commit (git pull --rebase failed); " +
			"the commit is made, not pushed: settle it in the repository. " + out + restore(), err
	}
	if note := restore(); note != "" {
		return "Git Push: not pushed." + note, fmt.Errorf("stash pop failed")
	}
	say("Pushing")
	if out, err := git("push"); err != nil {
		return "Git Push: git push failed: " + out, err
	}
	at := time.Now().Format("15:04")
	if committed {
		return fmt.Sprintf("Committed and pushed %s at %s.", files2, at), nil
	}
	return fmt.Sprintf("%s unchanged; pushed the commits waiting at %s.", files2, at), nil
}

// syncOutcome says what a sync from a Select tab did: the .bib written (its
// entries: the selected ones and the crossref parents they bring along), left
// as it was, or the exit code. before is the .bib's state before the sync.
func syncOutcome(code int, name, bibPath string, before os.FileInfo, selected int) string {
	at := time.Now().Format("15:04:05")
	if code != 0 {
		return fmt.Sprintf("The sync of %s ended with code %d at %s; see the Activity tab.", name, code, at)
	}
	after, err := os.Stat(bibPath)
	if err != nil {
		return fmt.Sprintf("Synced %s at %s.", name, at)
	}
	data, _ := os.ReadFile(bibPath)
	n := 0
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(line, "@") && !strings.HasPrefix(strings.ToLower(line), "@comment") &&
			!strings.HasPrefix(strings.ToLower(line), "@string") && !strings.HasPrefix(strings.ToLower(line), "@preamble") {
			n++
		}
	}
	what := "written"
	if before != nil && after.ModTime().Equal(before.ModTime()) && after.Size() == before.Size() {
		what = "unchanged"
	}
	detail := fmt.Sprintf("%d entries", n)
	if parents := n - selected; parents > 0 {
		plural := "s"
		if parents == 1 {
			plural = ""
		}
		detail = fmt.Sprintf("%d entries: %d selected, %d crossref parent%s", n, selected, parents, plural)
	}
	return fmt.Sprintf("%s %s at %s (%s).", filepath.Base(bibPath), what, at, detail)
}

// handleSelState answers an entry's tick in each open Select tab (GET
// /api/selstate?key=…; an old key counts as its entry), for its pop-up.
func (w *TWebUI) handleSelState(rw http.ResponseWriter, r *http.Request) {
	key := r.URL.Query().Get("key")
	if ro, err := openReadOnly(); err == nil {
		var canonical string
		if ro.QueryRow(`SELECT key FROM old_keys WHERE alias = ?`, key).Scan(&canonical) == nil {
			key = canonical
		}
		ro.Close()
	}
	selectSessionsMu.Lock()
	list := make([]*TSelectSession, 0, len(selectSessions))
	for _, s := range selectSessions {
		list = append(list, s)
	}
	selectSessionsMu.Unlock()
	sort.Slice(list, func(i, j int) bool { return list[i].opened.Before(list[j].opened) })
	type state struct {
		ID    string `json:"id"`
		Name  string `json:"name"`
		Dir   string `json:"dir"`
		Key   string `json:"key"`
		State int    `json:"state"`
	}
	out := []state{}
	for _, s := range list {
		s.mu.Lock()
		out = append(out, state{s.ID, s.File.Name, tildePath(s.File.Dir), key, s.state(key)})
		s.mu.Unlock()
	}
	writeJSON(rw, out)
}

// handleSelStates answers the ticks of entries in one Select tab (GET
// /api/selstates?sel=<id>&keys=k1,k2,…), for an author's pop-up.
func (w *TWebUI) handleSelStates(rw http.ResponseWriter, r *http.Request) {
	s := selectSession(r.URL.Query().Get("sel"))
	if s == nil {
		http.Error(rw, "this Select tab is closed", http.StatusNotFound)
		return
	}
	out := map[string]int{}
	s.mu.Lock()
	for _, key := range strings.Split(r.URL.Query().Get("keys"), ",") {
		if key != "" {
			out[key] = s.state(key)
		}
	}
	s.mu.Unlock()
	writeJSON(rw, out)
}

// dblpCandidates are the selected entries without a DBLP key that have DBLP candidates;
// known is false while the library is not loaded, or busy being written.
func (s *TSelectSession) dblpCandidates() (keys []string, known bool) {
	return s.selectedWith(dblpCandidateKeys)
}

// selectedWith is pick applied to the selected entries, read from the loaded library;
// known false when the library is not at hand (loading, or a job writing).
func (s *TSelectSession) selectedWith(pick func([]string) []string) (keys []string, known bool) {
	s.mu.Lock()
	var selected []string
	for _, k := range s.order {
		if e := s.entries[k]; e != nil && e.State == selectOn {
			selected = append(selected, k)
		}
	}
	s.mu.Unlock()
	if serviceLibraryLevel == libraryNotLoaded || !libraryLock.TryRLock() {
		return nil, false
	}
	defer libraryLock.RUnlock()
	defer func() { recover() }() //nolint:errcheck // a count that needs more than the loaded library is left out
	if entryCache == nil {
		return nil, false
	}
	return pick(selected), true
}
