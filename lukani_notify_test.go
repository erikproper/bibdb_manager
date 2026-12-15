package main

import (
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
	settings, err := lukani.LocalBrokerSettings()
	if err != nil {
		t.Skip("no local broker:", err)
	}
	environment := "test-" + lukani.NewID()[:8]
	notifierName, agent := "test-notifier-"+environment, "test-bib-manager-"+environment
	events, err := lukani.ConnectMQTT(settings, notifierName)
	if err != nil {
		t.Skip("no local broker:", err)
	}
	notifier := lukani.NewBus(notifierName, environment, events)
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

	savedPoster, savedHook, savedBy := lukaniPoster, jobAskNotify, questionNotifyBy
	lukaniPoster = &TLukaniPoster{agent: agent, environment: environment, notifier: notifierName}
	jobAskNotify, questionNotifyBy = notifyQuestion, "lukani"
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
		lukaniPoster, jobAskNotify, questionNotifyBy = savedPoster, savedHook, savedBy
	}()

	j := newJob("Check", "test")
	j.take(serviceFrame{T: "question", Q: &TQuestion{Kind: "text", Text: "Which DBLP entry?"}})
	j.take(serviceFrame{T: "ask"})
	j.take(serviceFrame{T: "ask"}) // asked again: no second notification
	if questionNotice() != "lukani" {
		t.Error("the page would announce it too")
	}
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
	if lukaniNotice.state != "shown" || questionNotice() != "lukani" {
		t.Errorf("notice %q, want shown", lukaniNotice.state)
	}
	time.Sleep(500 * time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	if len(shown) != 1 {
		t.Fatalf("%d notifications, want 1", len(shown))
	}
	if n := shown[0]; n.Producer != agent || n.Kind != "question" || n.Text != "A question waits for your answer (Check): Which DBLP entry?" {
		t.Errorf("notification %+v", n)
	}
}

// Without the service (jobAskNotify nil), or with "browser", the page announces it.
func TestQuestionNoticeBrowser(t *testing.T) {
	savedHook, savedBy := jobAskNotify, questionNotifyBy
	defer func() { jobAskNotify, questionNotifyBy = savedHook, savedBy }()
	jobAskNotify, questionNotifyBy = nil, "lukani"
	if questionNotice() != "browser" {
		t.Error("no service: want browser")
	}
	jobAskNotify, questionNotifyBy = notifyQuestion, ""
	if questionNotice() != "browser" {
		t.Error("default: want browser")
	}
}
