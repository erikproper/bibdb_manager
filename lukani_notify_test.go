package main

import (
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/erikproper/lukani/go/lukani"
	"github.com/erikproper/lukani/go/lukani/notify"
)

// A job's question is posted on Lukani once, also when it is asked again, and the
// page leaves the announcing to Lukani; skipped without a local broker. Everything
// happens in an environment of the test's own, with an agent and notifier of its own.
func TestQuestionOnLukani(t *testing.T) {
	environment := "test-" + lukani.NewID()[:8]
	notifierName, agent := "test-notifier-"+environment, "test-bib-manager-"+environment
	notifier, err := lukani.Connect(notifierName, environment)
	if err != nil {
		t.Skip("no local broker:", err)
	}
	var mu sync.Mutex
	var shown []notify.TNotification
	if err := notify.Serve(notifier, func(n notify.TNotification) error {
		mu.Lock()
		defer mu.Unlock()
		shown = append(shown, n)
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	savedPoster, savedHook, savedBy, savedDelay, savedPage := lukaniPoster, jobAskNotify, notifyBy, questionNotifyDelay, lukaniPage
	lukaniPage = func(tab string) string { return "http://localhost:8401/token/#" + tab }
	lukaniPoster = &TLukaniPoster{agent: agent, environment: environment, notifier: notifierName}
	jobAskNotify, notifyBy, questionNotifyDelay = notifyQuestion, "lukani", 300*time.Millisecond
	defer func() {
		notify.StopServing(notifier)
		notifier.Remove(notifier.ProductionReceiver(notifierName, notify.Model))
		for _, act := range []string{lukani.ActDeclare, lukani.ActDecline} {
			notifier.Remove(notifier.CoordinationInitiator(agent, act, lukani.CoordinationModel))
		}
		notifier.Close()
		if lukaniPoster.bus != nil {
			lukaniPoster.bus.Close()
		}
		lukaniPoster, jobAskNotify, notifyBy, questionNotifyDelay, lukaniPage = savedPoster, savedHook, savedBy, savedDelay, savedPage
	}()

	// Answered within the delay: not announced.
	quick := newJob("Harvest", "test")
	quick.setReply(func(TAnswer) {})
	quick.take(serviceFrame{T: "question", Q: &TQuestion{Kind: "text", Text: "Quick?"}})
	quick.take(serviceFrame{T: "ask"})
	if _, notice := questionNotice(); notice != "wait" {
		t.Errorf("notice %q at once, want wait", notice)
	}
	if _, _, err := quick.takeAnswer(TAnswer{Question: quick.openQuestion().ID, Text: "yes"}); err != nil {
		t.Fatal(err)
	}

	j := newJob("Check", "test")
	j.take(serviceFrame{T: "question", Q: &TQuestion{Kind: "text", Text: "Which DBLP entry?"}})
	j.take(serviceFrame{T: "ask"})
	j.take(serviceFrame{T: "ask"}) // asked again: no second notification
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		lukaniNotice.mu.Lock()
		state := lukaniNotice.state
		lukaniNotice.mu.Unlock()
		if state != "pending" {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if _, notice := questionNotice(); lukaniNotice.state != "shown" || notice != "lukani" {
		t.Errorf("notice %q (%s), want shown (lukani)", lukaniNotice.state, notice)
	}
	time.Sleep(500 * time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	if len(shown) != 1 {
		t.Fatalf("%d notifications, want 1", len(shown))
	}
	if n := shown[0]; n.Producer != agent || n.Kind != "question" || n.Text != "A question waits for your answer (Check): Which DBLP entry?" || n.Link != "http://localhost:8401/token/#dialogue" {
		t.Errorf("notification %+v", n)
	}
	mu.Unlock()

	// A long job's end: posted without awaiting the answer.
	notifyJobEnd("Get from URL", false, 3*time.Minute, "")
	notifyJobEnd("Short", false, 10*time.Second, "")
	time.Sleep(time.Second)
	mu.Lock()
	if len(shown) != 2 || shown[1].Kind != "done" || shown[1].Text != "Done: Get from URL (3 min)" || shown[1].Link != "http://localhost:8401/token/#activity" {
		t.Errorf("shown %+v, want the long job's end", shown)
	}
	mu.Unlock()

	// Proposals that come in together: one notification for those that still wait.
	savedProposals, savedFolder, savedBase, savedCount := proposals, localDBFolder, bibTeXBaseName, proposalCount
	defer func() {
		proposalsMu.Lock()
		defer proposalsMu.Unlock()
		proposals, localDBFolder, bibTeXBaseName, proposalCount = savedProposals, savedFolder, savedBase, savedCount
		proposalNotify = nil
	}()
	localDBFolder, bibTeXBaseName = t.TempDir()+"/", "ProposalTest"
	proposalNotify = notifyProposal
	newOne := func(state string) {
		storeProposal(&TProposal{Client: "test", Reason: "A good abstract", State: state})
	}
	newOne(proposalOpen)
	time.Sleep(time.Second)
	newOne(proposalOpen)
	newOne(proposalOpen)
	newOne(proposalFailed) // decided already
	time.Sleep(time.Second)
	newOne(proposalFailed) // nothing waits: no notification
	time.Sleep(time.Second)
	mu.Lock()
	if len(shown) != 4 || !strings.HasPrefix(shown[2].Text, "A proposal waits for your review (") || !strings.HasSuffix(shown[2].Text, ": A good abstract") ||
		shown[2].Link != "http://localhost:8401/token/#dialogue" || shown[3].Text != "2 proposals wait for your review" {
		t.Errorf("proposals: %+v", shown[min(2, len(shown)):])
	}
	mu.Unlock()

	// Two notifications awaiting their answers at once: each gets its own.
	errs := make(chan error, 2)
	for _, text := range []string{"one", "two"} {
		go func() { errs <- postOnLukani(text, lukaniQuestionKind, "dialogue", true) }()
	}
	for range 2 {
		if err := <-errs; err != nil {
			t.Errorf("at once: %v", err)
		}
	}
	mu.Lock()
}

// Without the service (jobAskNotify nil), or with "browser", the page announces it, after
// the delay.
func TestQuestionNoticeBrowser(t *testing.T) {
	savedHook, savedBy := jobAskNotify, notifyBy
	defer func() { jobAskNotify, notifyBy = savedHook, savedBy }()
	noteQuestionAsked("qtest")
	if _, notice := questionNotice(); notice != "wait" {
		t.Errorf("at once: %q, want wait", notice)
	}
	lukaniNotice.at = time.Now().Add(-questionNotifyDelay)
	jobAskNotify, notifyBy = nil, "lukani"
	if id, notice := questionNotice(); notice != "browser" || id != "qtest" {
		t.Errorf("no service: %q %q, want browser", id, notice)
	}
	jobAskNotify, notifyBy = notifyQuestion, ""
	if _, notice := questionNotice(); notice != "browser" {
		t.Error("default: want browser")
	}
}

// A long job's end is announced (its waits for answers not counted), unless it was
// stopped; a short one's is not.
func TestJobEndNotify(t *testing.T) {
	savedHook := jobEndNotify
	defer func() { jobEndNotify = savedHook }()
	type ending struct {
		title  string
		failed bool
		ran    time.Duration
		reason string
	}
	var got []ending
	jobEndNotify = func(title string, failed bool, ran time.Duration, reason string) {
		got = append(got, ending{title, failed, ran, reason})
	}
	j := newJob("Get from URL", "test")
	j.started = time.Now().Add(-3 * time.Minute)
	j.noteMessage("No connection")
	j.take(serviceFrame{T: "question", Q: &TQuestion{Kind: "text", Text: "Which?"}})
	j.take(serviceFrame{T: "ask"})
	j.askedAt = time.Now().Add(-2 * time.Minute) // waited two of the three minutes
	j.setReply(func(TAnswer) {})
	if _, _, err := j.takeAnswer(TAnswer{Question: j.openQuestion().ID, Text: "x"}); err != nil {
		t.Fatal(err)
	}
	j.finish(1)
	if len(got) != 1 || !got[0].failed || got[0].reason != "No connection" || got[0].ran > 70*time.Second || got[0].ran < 50*time.Second {
		t.Errorf("ended: %+v", got)
	}
	stopped := newJob("Check", "test")
	stopped.started = time.Now().Add(-time.Hour)
	stopped.withdraw()
	stopped.finish(0)
	if len(got) != 1 {
		t.Errorf("a stopped job announced: %+v", got)
	}
	if roughDuration(65*time.Minute) != "1 h 5 min" || roughDuration(90*time.Second) != "2 min" {
		t.Error("roughDuration")
	}
}
