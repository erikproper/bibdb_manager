/*
 *
 * Module:    bibdb_manager
 * Component:
 * - service
 *   - web_restore
 *
 * The web UI as it was, after a restart of the service (Erik, 2026-12-06):
 *
 * - The address stays the same: the key in it (TWebUI.token) is kept in the local DB folder
 *   (<library>.web_key, readable by the user only), not made anew at each start. An open
 *   page that lost the service reloads itself once the service answers again (web_pages.go,
 *   lost/waitForService), with its tabs.
 * - The Select tabs are opened again: the open ones are kept in <library>.select_tabs.json
 *   (their id and file), and reopened once the library is loaded, with the same id. A tab
 *   whose .keys file is gone is skipped, silently. When the service stops, a tab's ticks
 *   not saved yet are kept too, and taken up again, unless its .keys file changed since
 *   (then the file wins).
 * - The Edit and Contributor tabs are the page's own: it keeps them in the preferences
 *   ("edittabs") and opens them again when it loads; also the search and sort of the Search,
 *   Select and group tabs ("tabviews").
 *
 * Creator: Henderik A. Proper (e.proper@acm.org), Luxembourg, in collaboration with Claude.ai
 *
 * Version of: 06.12.2026
 *
 */

package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"
)

// webKeyPath is the file with the key of the web UI's address.
func webKeyPath() string { return localDBFolder + bibTeXBaseName + ".web_key" }

var webKeyPattern = regexp.MustCompile(`^[0-9a-f]{32}$`)

// webToken is the key of the web UI's address: the kept one, or a new one (then kept).
func webToken() string {
	if data, err := os.ReadFile(webKeyPath()); err == nil {
		if k := strings.TrimSpace(string(data)); webKeyPattern.MatchString(k) {
			return k
		}
	}
	b := make([]byte, 16)
	rand.Read(b) //nolint:errcheck
	k := hex.EncodeToString(b)
	if localDBFolder != "" {
		tmp := webKeyPath() + ".tmp"
		if os.WriteFile(tmp, []byte(k+"\n"), 0o600) == nil {
			os.Rename(tmp, webKeyPath()) //nolint:errcheck
		}
	}
	return k
}

// selectTabsPath is the file with the open Select tabs.
func selectTabsPath() string { return localDBFolder + bibTeXBaseName + ".select_tabs.json" }

// tSavedSelectTab is an open Select tab, as kept.
type tSavedSelectTab struct {
	ID   string      `json:"id"`
	File TSelectFile `json:"file"`
	// The ticks not saved yet (when the service stopped), and the .keys file they are on.
	Entries  map[string]TSelectEntry `json:"entries,omitempty"`
	Order    []string                `json:"order,omitempty"`
	Touched  []string                `json:"touched,omitempty"`
	Changes  int                     `json:"changes,omitempty"`
	BaseMod  time.Time               `json:"base_mod,omitempty"`
	BaseSize int64                   `json:"base_size,omitempty"`
}

// saveSelectTabsLocked keeps the open Select tabs (selectSessionsMu held).
func saveSelectTabsLocked() { saveSelectTabsWith(false) }

// saveSelectTabsAtStop keeps the open Select tabs with their ticks not saved yet.
func saveSelectTabsAtStop() {
	selectSessionsMu.Lock()
	defer selectSessionsMu.Unlock()
	saveSelectTabsWith(true)
}

func saveSelectTabsWith(ticks bool) {
	if localDBFolder == "" {
		return
	}
	tabs := []tSavedSelectTab{}
	for _, s := range selectSessions {
		t := tSavedSelectTab{ID: s.ID, File: s.File}
		if ticks {
			s.mu.Lock()
			if s.changes > 0 {
				t.Entries = map[string]TSelectEntry{}
				for k, e := range s.entries {
					t.Entries[k] = *e
				}
				t.Order = append([]string(nil), s.order...)
				for k := range s.touched {
					t.Touched = append(t.Touched, k)
				}
				t.Changes, t.BaseMod, t.BaseSize = s.changes, s.base.mod, s.base.size
			}
			s.mu.Unlock()
		}
		tabs = append(tabs, t)
	}
	data, _ := json.MarshalIndent(tabs, "", "  ")
	tmp := selectTabsPath() + ".tmp"
	if os.WriteFile(tmp, data, 0o644) == nil {
		os.Rename(tmp, selectTabsPath()) //nolint:errcheck
	}
}

// restoreSelectTabs opens the kept Select tabs again, those whose .keys file is still there.
func restoreSelectTabs() {
	data, err := os.ReadFile(selectTabsPath())
	if err != nil {
		return
	}
	var tabs []tSavedSelectTab
	if json.Unmarshal(data, &tabs) != nil {
		return
	}
	selectSessionsMu.Lock()
	defer selectSessionsMu.Unlock()
	for _, t := range tabs {
		if t.ID == "" || selectSessions[t.ID] != nil || !FileExists(t.File.keysPath()) {
			continue // its .keys file is gone: skipped
		}
		open := false
		for _, s := range selectSessions {
			open = open || (s.File.Dir == t.File.Dir && s.File.Name == t.File.Name)
		}
		if open {
			continue
		}
		session := &TSelectSession{ID: t.ID, File: t.File, opened: time.Now()}
		session.read()
		if t.Changes > 0 {
			if session.base.mod.Equal(t.BaseMod) && session.base.size == t.BaseSize {
				session.entries = map[string]*TSelectEntry{}
				for k, e := range t.Entries {
					session.entries[k] = &TSelectEntry{Local: e.Local, State: e.State}
				}
				session.order, session.changes = t.Order, t.Changes
				for _, k := range t.Touched {
					session.touched[k] = true
				}
			} else {
				fmt.Fprintf(os.Stderr, "%s  select tab for %s: its ticks not saved are dropped (the file changed since)\n",
					time.Now().Format(time.DateTime), t.File.keysPath())
			}
		}
		selectSessions[session.ID] = session
		fmt.Fprintf(os.Stderr, "%s  select tab for %s reopened (%d entries)\n", time.Now().Format(time.DateTime),
			t.File.keysPath(), len(session.entries))
	}
	saveSelectTabsLocked()
}

// started is when the service started: a page that lost it reloads when this changed.
func (w *TWebUI) started() string {
	if w.service == nil {
		return "0"
	}
	return fmt.Sprint(w.service.started.UnixNano())
}
