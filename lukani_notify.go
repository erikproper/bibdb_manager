/*
 *
 * Module:    bibdb_manager
 * Component:
 * - service
 *   - lukani_notify
 *
 * A job's question announced on Lukani (Erik, 2026-12-15): with the setting
 * question_notify "lukani", the service posts a notification for this Mac's notifier
 * (the Lukani macOS Notification Client), which shows it with the sound of kind
 * "question". The web page then leaves out its chime and browser notification, unless
 * the notifier did not declare the notification shown: then the page uses them after
 * all. With "browser" (the default) the page alone announces it, as before.
 *
 * On Lukani the bib manager is the agent bib-manager. An agent has one connection, so
 * only the service posts (runService sets jobAskNotify): not a command line, an -mcp
 * process, or a test.
 *
 * Creator: Henderik A. Proper (e.proper@acm.org), Luxembourg, in collaboration with Claude.ai
 *
 * Version of: 15.12.2026
 *
 */

package main

import (
	"fmt"
	"os"
	"sync"
	"time"

	"github.com/erikproper/lukani/go/lukani"
	"github.com/erikproper/lukani/go/lukani/notify"
)

const (
	lukaniAgent        = "bib-manager"
	lukaniQuestionKind = "question"
	lukaniAwait        = 10 * time.Second // how long the notifier may take to declare it shown
	lukaniTextMax      = 200              // a longer question is cut
)

var (
	// questionNotifyDelay: a question answered within it is not announced (Erik,
	// 2026-12-15: answering one after another in the Dialogue tab needs no notice).
	// The page waits as long before its chime and browser notification.
	questionNotifyDelay = 5 * time.Second // a var: tests shorten it
)

// jobAskNotify announces a job's question when it is first asked; nil (nothing) unless
// the service runs.
// open says whether the question still waits for its answer.
var jobAskNotify func(jobTitle, questionID, question string, open func() bool)

// TLukaniPoster is a connection to Lukani: made at its first notification, and again
// after a failure.
type TLukaniPoster struct {
	mu          sync.Mutex
	bus         *lukani.TBus
	agent       string // bib-manager; a test uses one of its own (an agent has one connection)
	environment string // "desktop"; a test uses one of its own
	notifier    string // this Mac's notifier; a test uses one of its own
	down        bool   // the last notification failed (logged once per outage)
}

// lukaniPoster is the service's connection to Lukani.
var lukaniPoster = &TLukaniPoster{agent: lukaniAgent, environment: "desktop", notifier: notify.LocalNotifier()}

// The notice of the last question: its id, when it was asked, and "pending" (to be
// posted, or posted and not yet declared shown), "shown", or "failed".
var lukaniNotice struct {
	mu    sync.Mutex
	id    string
	at    time.Time
	state string
}

// questionNotifyLukani says whether questions are announced on Lukani.
func questionNotifyLukani() bool {
	return questionNotifyBy == "lukani"
}

// noteQuestionAsked notes a job's new question: the page announces it, and Lukani,
// only questionNotifyDelay later.
func noteQuestionAsked(id string) {
	lukaniNotice.mu.Lock()
	defer lukaniNotice.mu.Unlock()
	lukaniNotice.id, lukaniNotice.at, lukaniNotice.state = id, time.Now(), "pending"
}

// questionNotice is the id of the last question, and how the web page announces it:
// "wait" (asked less than questionNotifyDelay ago), "lukani" (Lukani does it, or is
// about to), or "browser" (the page's chime and notification).
func questionNotice() (string, string) {
	lukaniNotice.mu.Lock()
	defer lukaniNotice.mu.Unlock()
	switch {
	case time.Since(lukaniNotice.at) < questionNotifyDelay:
		return lukaniNotice.id, "wait"
	case questionNotifyLukani() && jobAskNotify != nil && lukaniNotice.state != "failed":
		return lukaniNotice.id, "lukani"
	}
	return lukaniNotice.id, "browser"
}

// notifyQuestion posts that a job's question waits for an answer, when it still does
// after questionNotifyDelay; in the background, so a job never waits for Lukani.
func notifyQuestion(jobTitle, questionID, question string, open func() bool) {
	if !questionNotifyLukani() {
		return
	}
	text := "A question waits for your answer"
	if jobTitle != "" {
		text += " (" + jobTitle + ")"
	}
	if question != "" {
		if r := []rune(question); len(r) > lukaniTextMax {
			question = string(r[:lukaniTextMax]) + "…"
		}
		text += ": " + question
	}
	go func() {
		time.Sleep(questionNotifyDelay)
		if !open() {
			return
		}
		state := "shown"
		if err := postOnLukani(text, lukaniQuestionKind); err != nil {
			state = "failed"
		}
		setLukaniNotice(questionID, state)
	}()
}

// setLukaniNotice notes the outcome of a question's notice, unless a later question
// came since.
func setLukaniNotice(id, state string) {
	lukaniNotice.mu.Lock()
	defer lukaniNotice.mu.Unlock()
	if lukaniNotice.id == id {
		lukaniNotice.state = state
	}
}

// postOnLukani posts a notification and waits until the notifier declared it shown.
// The first failure of an outage is logged, and the first success after it.
func postOnLukani(text, kind string) error {
	p := lukaniPoster
	p.mu.Lock()
	defer p.mu.Unlock()
	err := p.post(text, kind)
	switch {
	case err != nil && !p.down:
		fmt.Fprintf(os.Stderr, "%s  Lukani unreachable (questions are announced in the browser): %v\n", time.Now().Format(time.DateTime), err)
	case err == nil && p.down:
		fmt.Fprintf(os.Stderr, "%s  Lukani reachable again\n", time.Now().Format(time.DateTime))
	}
	p.down = err != nil
	return err
}

// post connects when needed, posts, and awaits the notifier's answer; after a failure
// the connection is made anew the next time.
func (p *TLukaniPoster) post(text, kind string) error {
	if p.bus == nil {
		settings, err := lukani.LocalBrokerSettings()
		if err != nil {
			return err
		}
		events, err := lukani.ConnectMQTT(settings, p.agent)
		if err != nil {
			return err
		}
		p.bus = lukani.NewBus(p.agent, p.environment, events)
	}
	id, err := notify.Send(p.bus, p.notifier, text, kind)
	if err == nil {
		err = notify.Await(p.bus, p.notifier, id, lukaniAwait)
	}
	if err != nil {
		p.bus.Close()
		p.bus = nil
	}
	return err
}
