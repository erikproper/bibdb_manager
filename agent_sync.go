/*
 *
 * Module:    bibdb_manager
 * Component:
 * - service
 *   - agent_sync
 *
 * A paper's bib file synced by an agent (Erik, 2026-12-16): the call "sync" (MCP tool
 * bib_sync), and the field sync of select_keys, do what the Select tab's Sync does, wait
 * for its end, and answer which files were written and what went wrong.
 *
 * Only a sync that writes the paper's files, and not the library, is done: one in pull
 * (or follow) mode. The other modes can bring changes of the bib file into the library,
 * so they are refused, and the person is referred to the Select tab. The mode is read
 * again just before the sync runs, and it runs with -pull, which leaves the library alone
 * whatever the mode.
 *
 * Creator: Henderik A. Proper (e.proper@acm.org), Luxembourg, in collaboration with Claude.ai
 *
 * Version of: 16.12.2026
 *
 */

package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const (
	agentSyncSlotWait = 3 * time.Minute // how long to wait for the running task to end
	agentSyncSlotPoll = time.Second
	agentSyncIssues   = 50 // warnings and errors given at most
)

// TAgentSync is the outcome of a sync, for the agent.
type TAgentSync struct {
	File    string   `json:"file"`              // the bib file
	Outcome string   `json:"outcome"`           // in a sentence
	OK      bool     `json:"ok"`                // it ran to its end
	Written []string `json:"written"`           // the paper's files that it changed
	Issues  []string `json:"issues,omitempty"`  // its warnings and errors
	Message string   `json:"message,omitempty"` // what else to know
}

// agentPaperFolder tests that folder is a paper's folder, given with its full path.
func agentPaperFolder(call, folder string) error {
	switch {
	case folder == "":
		return fmt.Errorf("%s: give folder (the paper's folder, with bib.config)", call)
	case !filepath.IsAbs(folder):
		return fmt.Errorf("%s: give folder with its full path, not %q", call, folder)
	case !FileExists(filepath.Join(folder, "bib.config")):
		return fmt.Errorf("%s: no bib.config in %s", call, folder)
	}
	return nil
}

// agentSyncFile is the bib file (its name, without .bib) of the folder that name means,
// when a sync of it leaves the library alone; else the error says why not. It only reads.
func agentSyncFile(folder, name string) (string, error) {
	if err := agentPaperFolder("sync", folder); err != nil {
		return "", err
	}
	read := func(path string) (names, mode string, err error) {
		data, err := os.ReadFile(path)
		if err != nil {
			return "", "", err
		}
		var c struct {
			FileNames string  `json:"file_names"`
			FileName  string  `json:"file_name"`
			Mode      *string `json:"mode"`
		}
		if err := json.Unmarshal(data, &c); err != nil {
			return "", "", fmt.Errorf("cannot read %s: %v", filepath.Base(path), err)
		}
		if c.Mode != nil { // none given: decided below, as defaultSyncMode does
			mode = *c.Mode
		}
		return strings.Trim(c.FileNames+";"+c.FileName, ";"), mode, nil
	}
	listed, mode, err := read(filepath.Join(folder, "bib.config"))
	if err != nil {
		return "", fmt.Errorf("sync: %v", err)
	}
	var names []string
	for _, n := range strings.Split(listed, ";") {
		if n = strings.TrimSpace(n); n != "" {
			names = append(names, n)
		}
	}
	if len(names) == 0 { // as a sync does: the folder's only .keys file is meant
		if files := agentKeysFiles(folder); len(files) == 1 {
			names = []string{strings.TrimSuffix(filepath.Base(files[0]), KeysFileExtension)}
		}
	}
	name = strings.TrimSuffix(strings.TrimSuffix(strings.TrimSpace(name), KeysFileExtension), BibFileExtension)
	switch {
	case len(names) == 0:
		return "", fmt.Errorf("sync: bib.config in %s names no bib file (file_names)", folder)
	case name == "" && len(names) == 1:
		name = names[0]
	case name == "":
		return "", fmt.Errorf("sync: give name, one of the bib files of %s: %s", folder, strings.Join(names, ", "))
	case !slices.Contains(names, name):
		return "", fmt.Errorf("sync: %s is not among the file_names in bib.config (%s)", name, strings.Join(names, ", "))
	}
	if name+ConfigFileExtension != "bib.config" {
		switch _, own, err := read(filepath.Join(folder, name+ConfigFileExtension)); {
		case err == nil: // without a mode of its own: decided below, as readFileConfig does
			mode = own
		case !os.IsNotExist(err):
			return "", fmt.Errorf("sync: %v", err)
		}
	}
	if mode == "" { // as a sync takes it (defaultSyncMode): follow with a .keys (or legacy .map) file
		mode = "harvest"
		if FileExists(filepath.Join(folder, name+KeysFileExtension)) || FileExists(filepath.Join(folder, name+".map")) {
			mode = "follow"
		}
	}
	switch mode {
	case "pull", "follow":
		return name, nil
	}
	return "", fmt.Errorf("sync: %s%s is in %s mode, in which a sync can change the library: an agent may not do that. Ask your user to sync it, with Sync in the Select tab of the bib manager's web UI, or with -sync in the folder", name, BibFileExtension, mode)
}

// agentSyncTool is the call "sync".
func agentSyncTool(s *TService, _ *sql.DB, a TAgentArgs) (any, error) {
	name, err := agentSyncFile(a.Folder, a.Name)
	if err != nil {
		return nil, err
	}
	return s.agentSync(a.Folder, name, a.client)
}

// paperFiles are the times and sizes of the paper's files: those of the bib file name,
// and bib.config.
func paperFiles(folder, name string) map[string]string {
	out := map[string]string{}
	entries, _ := os.ReadDir(folder)
	for _, e := range entries {
		info, err := e.Info()
		if err != nil || e.IsDir() || (!strings.HasPrefix(e.Name(), name+".") && e.Name() != "bib.config") {
			continue
		}
		out[e.Name()] = fmt.Sprint(info.ModTime().UnixNano(), " ", info.Size())
	}
	return out
}

// agentSync syncs the bib file name in folder as a task, for the agent client, and waits
// for its end. While another task runs, it waits its turn, a while.
func (s *TService) agentSync(folder, name, client string) (*TAgentSync, error) {
	bibPath := filepath.Join(folder, name+BibFileExtension)
	out := &TAgentSync{File: bibPath, Written: []string{}}
	if session := openSelectSessionFor(filepath.Join(folder, name+KeysFileExtension)); session != nil && session.info().Changes > 0 {
		out.Message = "The Select tab of this file has ticks that are not saved: they are not in this sync."
	}
	var before map[string]string
	var bibBefore os.FileInfo
	selected, refused := 0, ""
	done := make(chan int, 1)
	step := tWebStep{args: []string{"-sync", "-pull", name}, from: "agent: " + agentDisplayName(client),
		check: func() string { // the mode may have changed while this waited
			if _, err := agentSyncFile(folder, name); err != nil {
				refused = err.Error()
				return refused
			}
			locals, _ := agentReadKeys(filepath.Join(folder, name+KeysFileExtension))
			selected = len(locals)
			before = paperFiles(folder, name)
			bibBefore, _ = os.Stat(bibPath)
			return ""
		},
		then: func(code int) string {
			if refused != "" {
				return ""
			}
			out.OK = code == 0
			out.Outcome = syncOutcome(code, name, bibPath, bibBefore, selected)
			after := paperFiles(folder, name)
			for file, stamp := range after {
				if before[file] != stamp {
					out.Written = append(out.Written, filepath.Join(folder, file))
				}
			}
			slices.Sort(out.Written)
			s.mu.Lock()
			job := s.job
			s.mu.Unlock()
			for _, m := range job.lastResults(agentSyncIssues, "warning", "error") {
				out.Issues = append(out.Issues, m.Kind+": "+strings.TrimSpace(m.Text))
			}
			if code != 0 && len(out.Issues) == 0 {
				out.Issues = job.lastSaid()
			}
			return out.Outcome
		}}
	for waited := time.Duration(0); ; waited += agentSyncSlotPoll {
		err := s.runWebTasks([]tWebStep{step}, folder, func(codes []int) { done <- codes[len(codes)-1] })
		if err == nil {
			break
		}
		if s.stopping.Load() || waited >= agentSyncSlotWait {
			return nil, fmt.Errorf("sync: not done: %v", err)
		}
		time.Sleep(agentSyncSlotPoll)
	}
	<-done
	if refused != "" {
		return nil, fmt.Errorf("%s", refused)
	}
	return out, nil
}
