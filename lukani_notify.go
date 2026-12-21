/*
 *
 * Module:    bibdb_manager
 * Component:
 * - service
 *   - lukani_notify
 *
 * A job's question announced on Lukani (Erik, 2026-12-15): with the setting
 * notify "lukani", the service posts a notification for this Mac's notifier
 * (the Lukani macOS Notification Client), which shows it with the sound of kind
 * "question". The web page then leaves out its chime and browser notification, unless
 * the notifier did not declare the notification shown: then the page uses them after
 * all. With "browser" (the default) the page alone announces it, as before. Only a
 * question that waits longer than 10 seconds is announced. A job that ran longer than a
 * minute (its waits for answers not counted) is announced when it ends: "done", or
 * "error" with its last message; not one stopped by hand.
 *
 * A proposal from an agent or an LLM is announced too, when it still waits for its review
 * after the same 10 seconds; those that come in together, in one notification.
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
	"slices"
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
	// 2026-12-15: answering one after another in the Dialogue tab needs no notice; 10
	// seconds instead of 5 since 2026-12-16, at his request). The page waits as long
	// before its chime and browser notification.
	questionNotifyDelay = 10 * time.Second // a var: tests shorten it
	// jobEndNotifyAfter: a job that ran longer is announced when it ends (Erik,
	// 2026-12-15), as "done" or "error"; a job stopped by hand is not.
	jobEndNotifyAfter = time.Minute
)

// jobAskNotify announces a job's question when it is first asked, and jobEndNotify a
// job's end; nil (nothing) unless the service runs.
// open says whether the question still waits for its answer.
var (
	// lukaniPage is the web UI's address of a tab ("" without a web UI), which a click on
	// a notification opens (Erik, 2026-12-16).
	lukaniPage   func(tab string) string
	jobAskNotify func(jobTitle, questionID, question string, open func() bool)
	jobEndNotify func(jobTitle string, failed bool, ran time.Duration, reason string)
	// proposalNotify announces a new proposal (its id); nil unless the service runs.
	proposalNotify func(id string)
)

// TLukaniPoster is a connection to Lukani: made at its first notification, and again
// after a failure.
type TLukaniPoster struct {
	mu          sync.Mutex
	bus         *lukani.TBus
	answers     *lukani.TAnswers // the notifier's answers, to whichever notification awaits its own
	agent       string           // bib-manager; a test uses one of its own (an agent has one connection)
	environment string           // lukani.DefaultWeb; a test uses one of its own
	notifier    string           // this Mac's notifier; a test uses one of its own
	down        bool             // the last notification failed (logged once per outage)
}

// lukaniPoster is the service's connection to Lukani.
var lukaniPoster = &TLukaniPoster{agent: lukaniAgent, environment: lukani.DefaultWeb, notifier: notify.LocalNotifier()}

// The notice of the last question: its id, when it was asked, and "pending" (to be
// posted, or posted and not yet declared shown), "shown", or "failed".
var lukaniNotice struct {
	mu    sync.Mutex
	id    string
	at    time.Time
	state string
}

// notifyLukani says whether the service announces on Lukani (the setting notify).
func notifyLukani() bool {
	return notifyBy == "lukani"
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
	case notifyLukani() && jobAskNotify != nil && lukaniNotice.state != "failed":
		return lukaniNotice.id, "lukani"
	}
	return lukaniNotice.id, "browser"
}

// notifyQuestion posts that a job's question waits for an answer, when it still does
// after questionNotifyDelay; in the background, so a job never waits for Lukani.
func notifyQuestion(jobTitle, questionID, question string, open func() bool) {
	if !notifyLukani() {
		return
	}
	text := "A question waits for your answer"
	if jobTitle != "" {
		text += " (" + jobTitle + ")"
	}
	if question != "" {
		text += ": " + cutText(question)
	}
	delay := questionNotifyDelay
	go func() {
		time.Sleep(delay)
		if !open() {
			return
		}
		state := "shown"
		if err := postOnLukani(text, lukaniQuestionKind, "dialogue", true); err != nil {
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

// notifyJobEnd posts that a job that ran longer than jobEndNotifyAfter (waiting for
// answers not counted) finished ("done") or failed ("error", with its last message);
// in the background, without awaiting the notifier's answer.
func notifyJobEnd(jobTitle string, failed bool, ran time.Duration, reason string) {
	if !notifyLukani() || ran < jobEndNotifyAfter {
		return
	}
	text, kind := "Done: "+jobTitle, "done"
	if failed {
		text, kind = "Failed: "+jobTitle, "error"
	}
	text += " (" + roughDuration(ran) + ")"
	if failed && reason != "" {
		text += ": " + cutText(reason)
	}
	go postOnLukani(text, kind, "activity", false) //nolint:errcheck // logged by postOnLukani
}

// newProposals are the proposals to announce together, once none came for
// questionNotifyDelay.
var newProposals struct {
	mu    sync.Mutex
	ids   []string
	timer *time.Timer
}

// notifyProposal posts that a proposal waits for its review, when it still does after
// questionNotifyDelay (with the Dialogue tab at hand it may be decided by then).
func notifyProposal(id string) {
	if !notifyLukani() {
		return
	}
	n := &newProposals
	n.mu.Lock()
	defer n.mu.Unlock()
	n.ids = append(n.ids, id)
	if n.timer != nil {
		n.timer.Stop()
	}
	n.timer = time.AfterFunc(questionNotifyDelay, func() {
		n.mu.Lock()
		ids := n.ids
		n.ids = nil
		n.mu.Unlock()
		if text := proposalsNotice(ids); text != "" {
			postOnLukani(text, "info", "dialogue", false) //nolint:errcheck // logged by postOnLukani
		}
	})
}

// proposalsNotice is the notification for the proposals that still wait ("": none do).
func proposalsNotice(ids []string) string {
	proposalsMu.Lock()
	defer proposalsMu.Unlock()
	loadProposals()
	var waiting []*TProposal
	for _, p := range proposals {
		if p.State == proposalOpen && slices.Contains(ids, p.ID) {
			waiting = append(waiting, p)
		}
	}
	switch len(waiting) {
	case 0:
		return ""
	case 1:
		p := waiting[0]
		return "A proposal waits for your review (" + agentDisplayName(p.Client) + ", " + p.ID + "): " + cutText(p.Reason)
	}
	return fmt.Sprintf("%d proposals wait for your review", len(waiting))
}

// roughDuration is a job's run time in minutes ("3 min"), or hours and minutes.
func roughDuration(d time.Duration) string {
	m := int(d.Round(time.Minute) / time.Minute)
	if m < 60 {
		return fmt.Sprintf("%d min", m)
	}
	return fmt.Sprintf("%d h %d min", m/60, m%60)
}

// cutText cuts a long text at lukaniTextMax characters.
func cutText(text string) string {
	if r := []rune(text); len(r) > lukaniTextMax {
		return string(r[:lukaniTextMax]) + "…"
	}
	return text
}

// postOnLukani posts a notification, with a link to the web UI's tab, and when await, waits until the notifier declared it
// shown. The connection is locked only while connecting and posting, so a question never
// waits for another notification's answer; the answers come through one listener for all
// (several questions may await theirs at once). The first failure of an outage is
// logged, and the first success after it.
func postOnLukani(text, kind, tab string, await bool) error {
	p := lukaniPoster
	link := ""
	if lukaniPage != nil {
		link = lukaniPage(tab)
	}
	bus, answer, done, err := p.post(text, kind, link, await)
	if err == nil && await {
		defer done()
		select {
		case act := <-answer:
			if act.Kind == lukani.ActDecline {
				err = fmt.Errorf("%s declined: %s", p.notifier, act.Problem)
			}
		case <-time.After(lukaniAwait):
			err = fmt.Errorf("no answer from %s in %s", p.notifier, lukaniAwait)
			p.drop(bus)
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	switch {
	case err != nil && !p.down:
		fmt.Fprintf(os.Stderr, "%s  Lukani unreachable (questions are announced in the browser): %v\n", time.Now().Format(time.DateTime), err)
	case err == nil && p.down:
		fmt.Fprintf(os.Stderr, "%s  Lukani reachable again\n", time.Now().Format(time.DateTime))
	}
	p.down = err != nil
	return err
}

// post connects when needed and posts; when await, the notifier's answer comes on the
// channel (expected before posting, so none is missed), and done ends the expecting.
// After a failure the connection is made anew the next time.
func (p *TLukaniPoster) post(text, kind, link string, await bool) (*lukani.TBus, <-chan lukani.TAct, func(), error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.bus == nil {
		bus, err := lukani.Connect(p.agent, p.environment)
		if err != nil {
			return nil, nil, nil, err
		}
		answers, err := bus.ListenForAnswers()
		if err != nil {
			bus.Close()
			return nil, nil, nil, err
		}
		p.bus, p.answers = bus, answers
	}
	bus := p.bus
	n := notify.New(bus, text, kind)
	n.Link = link
	var answer <-chan lukani.TAct
	done := func() {}
	if await {
		answer, done = p.answers.Expect(n.ID)
	}
	err := notify.Post(bus, p.notifier, n)
	if err != nil {
		done()
		bus.Close()
		p.bus, p.answers = nil, nil
	}
	return bus, answer, done, err
}

// drop closes the connection after a notification got no answer, unless it was made
// anew since.
func (p *TLukaniPoster) drop(bus *lukani.TBus) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.bus == bus {
		bus.Close()
		p.bus, p.answers = nil, nil
	}
}
