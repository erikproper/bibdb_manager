/*
 *
 * Module:    bibdb_manager
 * Component:
 * - web_ui
 *   - web_save_queue
 *
 * Saves of the web UI's edit tabs (an entry, a contributor) that wait for the running
 * task (Erik, 2026-11-29): while a job runs, or waits at a question, a save is queued
 * instead of refused ("The service is busy"). It runs as a task of its own as soon as
 * the service is free, in the order the saves came in, after checking that what it
 * changes did not change meanwhile. The tab asks for the outcome (/api/saved/<id>).
 *
 * Creator: Henderik A. Proper (e.proper@acm.org), Luxembourg, in collaboration with Claude.ai
 *
 * Version of: 29.11.2026
 *
 */

package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync"
	"time"
)

// TWebSave is a save of an edit tab: its commands, and once run, its outcome.
type TWebSave struct {
	id      string
	cmds    [][]string
	dir     string
	from    string // the task's trigger ("": web UI)
	out     *collectSink
	check   func() string                           // just before it runs: why not (the entry changed), or ""
	outcome func(codes []int) (ok bool, msg string) // the message for the tab
	asks    bool                                    // it may ask (a merge with a DBLP record): run as the Actions tab's job, its questions answered in the web UI
	queued  time.Time                               // when it began to wait for a running task (zero: it did not wait)

	mu      sync.Mutex
	done    bool
	ok      bool
	message string
	output  string
}

const webSavesRetained = 100

var (
	webSavesMu    sync.Mutex
	webSaveQueue  []*TWebSave              // waiting, oldest first
	webSaves      = map[string]*TWebSave{} // by id, waiting or done (the last webSavesRetained)
	webSaveOrder  []string
	webSaveCount  int
	webSaveDrains bool // the queue's goroutine runs
)

// saveOrQueue runs the save now when the service is free and nothing waits before it,
// and then gives its outcome (queued false). Otherwise the save is queued: it runs as
// soon as the service is free, and the tab asks for its outcome by its id.
func (s *TService) saveOrQueue(v *TWebSave) (queued bool, err error) {
	webSavesMu.Lock()
	webSaveCount++
	v.id = fmt.Sprintf("s%d", webSaveCount)
	webSaves[v.id] = v
	webSaveOrder = append(webSaveOrder, v.id)
	if len(webSaveOrder) > webSavesRetained {
		delete(webSaves, webSaveOrder[0])
		webSaveOrder = webSaveOrder[1:]
	}
	waiting := len(webSaveQueue) > 0
	webSavesMu.Unlock()
	if s.stopping.Load() {
		return false, fmt.Errorf("The service is stopping; your changes are not saved")
	}
	if !waiting && v.asks { // not waited for: it may wait for an answer in the web UI
		if err := s.startWebSave(v, func() {}); err == nil {
			return true, nil
		}
	} else if !waiting {
		done := make(chan struct{})
		if err := s.startWebSave(v, func() { close(done) }); err == nil {
			<-done
			return false, nil
		}
	}
	webSavesMu.Lock()
	v.queued = time.Now()
	webSaveQueue = append(webSaveQueue, v)
	if !webSaveDrains {
		webSaveDrains = true
		go s.drainWebSaves()
	}
	webSavesMu.Unlock()
	fmt.Fprintf(os.Stderr, "%s  save queued (%s): %s\n", time.Now().Format(time.DateTime), v.id, strings.Join(v.cmds[0], " "))
	return true, nil
}

// startWebSave starts the save's commands as one task; ended is called when it is
// over. An error: the service is busy.
func (s *TService) startWebSave(v *TWebSave, ended func()) error {
	if v.asks {
		return s.runActionsJob(jobTitle(v.cmds[0]), v.cmds, false, func(code int) {
			codes := make([]int, len(v.cmds))
			for i := range codes {
				codes[i] = code
			}
			ok, msg := v.outcome(codes)
			v.mu.Lock()
			v.done, v.ok, v.message, v.output = true, ok, msg, strings.TrimSpace(v.out.text())
			v.mu.Unlock()
			ended()
		})
	}
	return s.runWebSteps([]tWebStep{{args: v.cmds[0], check: v.check, from: v.from}}, v.cmds[1:], v.dir, v.out, func(codes []int) {
		ok, msg := v.outcome(codes)
		v.mu.Lock()
		v.done, v.ok, v.message, v.output = true, ok, msg, strings.TrimSpace(v.out.text())
		v.mu.Unlock()
		ended()
	})
}

// drainWebSaves runs the queued saves one by one, each when the service is free.
func (s *TService) drainWebSaves() {
	for {
		time.Sleep(500 * time.Millisecond)
		webSavesMu.Lock()
		if len(webSaveQueue) == 0 {
			webSaveDrains = false
			webSavesMu.Unlock()
			return
		}
		v := webSaveQueue[0]
		webSavesMu.Unlock()
		if s.stopping.Load() {
			webSavesMu.Lock()
			for _, w := range webSaveQueue {
				w.mu.Lock()
				w.done, w.message = true, "Not saved: the service stopped before it was free."
				w.mu.Unlock()
			}
			webSaveQueue, webSaveDrains = nil, false
			webSavesMu.Unlock()
			return
		}
		done := make(chan struct{})
		if s.startWebSave(v, func() { close(done) }) != nil {
			continue // still busy
		}
		webSavesMu.Lock()
		webSaveQueue = webSaveQueue[1:]
		webSavesMu.Unlock()
		<-done
	}
}

// queuedSaveMessage is what the tab says while its save waits.
func (s *TService) queuedSaveMessage() string {
	s.mu.Lock()
	running := s.runningJob()
	s.mu.Unlock()
	return fmt.Sprintf("Waiting: saved as soon as the running task (%s) ends; see the Activity tab. Leave this tab open for the outcome.", running)
}

// handleSaved answers a queued save's state (GET /api/saved/<id>): {done, ok, message,
// output}; while it waits, done is false and message says what it waits for.
func (w *TWebUI) handleSaved(rw http.ResponseWriter, r *http.Request) {
	id := strings.TrimPrefix(r.URL.Path, "/"+w.token+"/api/saved/")
	webSavesMu.Lock()
	v := webSaves[id]
	webSavesMu.Unlock()
	if v == nil {
		http.NotFound(rw, r)
		return
	}
	v.mu.Lock()
	done, ok, msg, output := v.done, v.ok, v.message, v.output
	v.mu.Unlock()
	if !done {
		msg = w.service.queuedSaveMessage()
	}
	writeJSON(rw, map[string]any{"done": done, "ok": ok, "message": msg, "output": output})
}

// answerSave runs or queues an edit tab's save and answers the tab: the outcome
// {ok, message, output}, or {queued: id, message} for a save that waits.
func (w *TWebUI) answerSave(rw http.ResponseWriter, v *TWebSave) {
	queued, err := w.service.saveOrQueue(v)
	switch {
	case err != nil:
		http.Error(rw, err.Error(), http.StatusConflict)
	case queued && v.asks:
		writeJSON(rw, map[string]any{"ok": true, "queued": v.id, "message": "Running; it may ask: answer in the Dialogue tab."})
	case queued:
		writeJSON(rw, map[string]any{"ok": true, "queued": v.id, "message": w.service.queuedSaveMessage()})
	default:
		v.mu.Lock()
		defer v.mu.Unlock()
		writeJSON(rw, map[string]any{"ok": v.ok, "message": v.message, "output": v.output})
	}
}

// queuedSaveSnapshots are the saves waiting for a running task, the latest first, as
// jobs are listed (Erik, 2026-12-11: an edit waited behind an update of all DBLP entries,
// and only the tab it was saved in said so). Status state "waiting"; no report yet.
func queuedSaveSnapshots() []map[string]any {
	webSavesMu.Lock()
	queue := append([]*TWebSave{}, webSaveQueue...)
	webSavesMu.Unlock()
	out := []map[string]any{}
	for i := len(queue) - 1; i >= 0; i-- {
		v := queue[i]
		from := v.from
		if from == "" {
			from = "web UI"
		}
		out = append(out, map[string]any{
			"job": v.id, "title": webSaveTitle(v), "from": from, "started": v.queued.Format(time.RFC3339),
			"waiting": true, "status": TStatus{State: "waiting", Progress: "Waits until the running task ends"},
		})
	}
	return out
}

// webSaveTitle names a save for the job list: "Edit entry <key> (<fields>)" for an entry
// edit, else its first command.
func webSaveTitle(v *TWebSave) string {
	if len(v.cmds) == 0 {
		return "Save"
	}
	c := v.cmds[0]
	if len(c) >= 3 && c[0] == "-edit_entry" {
		var e TEntryEdit
		if json.Unmarshal([]byte(c[2]), &e) == nil {
			var fields []string
			for f := range e.Set {
				fields = append(fields, f)
			}
			sort.Strings(fields)
			if len(fields) > 0 {
				return "Edit entry " + c[1] + " (" + strings.Join(fields, ", ") + ")"
			}
		}
		return "Edit entry " + c[1]
	}
	t := strings.Join(c, " ")
	if len(t) > 100 {
		t = t[:100] + "…"
	}
	return t
}
