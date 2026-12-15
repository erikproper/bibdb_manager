package main

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/erikproper/lukani/go/lukani"
	"github.com/erikproper/lukani/go/lukani/work"
)

// The AIs are asked through Lukani when one stands ready there; skipped without a local
// broker. It happens in an environment of the test's own, with a stand-in for the AI.
func TestAIOnLukani(t *testing.T) {
	savedCustomer, savedSet, savedAgent, savedAgents := aiCustomer, aiToolSetSetting, aiAgentSetting, aiAgentsSetting
	savedBase, savedFolder := bibTeXBaseName, localDBFolder
	aiMu.Lock()
	savedRequests := aiRequests
	aiRequests = nil
	aiMu.Unlock()
	defer func() {
		aiCustomer, aiToolSetSetting, aiAgentSetting, aiAgentsSetting = savedCustomer, savedSet, savedAgent, savedAgents
		bibTeXBaseName, localDBFolder = savedBase, savedFolder
		aiMu.Lock()
		aiRequests = savedRequests
		aiMu.Unlock()
	}()
	bibTeXBaseName, localDBFolder = "AITest", t.TempDir()+"/"
	aiAgentSetting, aiAgentsSetting = "", nil

	environment := "test-" + lukani.NewID()[:8]
	name := lukani.LocalName("codex")
	bus, err := lukani.ConnectAs(name+"-"+environment, name, environment)
	if err != nil {
		t.Skip("no local broker:", err)
	}
	defer bus.Close()
	var mu sync.Mutex
	var orders []work.TOrder
	worker, err := work.Serve(bus, 2, func(_ context.Context, order work.TOrder) (string, error) {
		mu.Lock()
		orders = append(orders, order)
		mu.Unlock()
		switch order.Instruction {
		case "limit":
			return "", &work.TPostponed{Limit: "weekly", Reason: "19% of the weekly limit is left"}
		case "fail":
			return "", errors.New("not today")
		}
		return "Nothing to propose.", nil
	})
	if err != nil {
		t.Fatal(err)
	}

	aiCustomer = &TAICustomer{environment: environment}
	aiToolSetSetting = ""
	aiCustomer.look()
	if through, _ := aiOnLukani("codex"); through {
		t.Error("without a tool set: asked through Lukani")
	}
	aiToolSetSetting = "bibliography"
	aiCustomer.look()
	if agents := aiAgents(); !slices.Equal(agents, []TAIAgent{{"codex", "ChatGPT"}}) {
		t.Errorf("offered: %v, want only the one that stands ready", agents)
	}
	if _, err := startAI("claude", "EP-1", "test", "Test", "x", ""); err == nil {
		t.Error("an AI that does not stand ready was asked")
	}

	for _, c := range []struct {
		prompt, state, said string
		postponed           bool
	}{
		{"do", "done", "Nothing to propose.", false},
		{"limit", "failed", "19% of the weekly limit is left", true},
		{"fail", "failed", "not today", false},
	} {
		req, err := startAI("codex", "EP-1", "test "+c.prompt, "Test "+c.prompt, c.prompt, "")
		if err != nil {
			t.Fatal(err)
		}
		var got TAIRequest
		for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
			aiMu.Lock()
			got = *req
			aiMu.Unlock()
			if got.State != "running" {
				break
			}
		}
		if got.State != c.state || !strings.Contains(got.Said, c.said) || got.postponed != c.postponed || got.here {
			t.Errorf("%s: %s, %q, postponed %v, here %v", c.prompt, got.State, got.Said, got.postponed, got.here)
		}
	}
	mu.Lock()
	if len(orders) != 3 || orders[0].ToolSet != "bibliography" || orders[0].Producer != lukaniAgent {
		t.Errorf("orders: %+v", orders)
	}
	mu.Unlock()

	// No AI Client any more: the AIs are started here again.
	worker.Stop()
	time.Sleep(200 * time.Millisecond)
	aiCustomer.look()
	if through, _ := aiOnLukani("codex"); through {
		t.Error("stopped: still asked through Lukani")
	}
	for _, topic := range []string{
		bus.ProductionReceiver(lukaniAgent, work.ResultModel),
		bus.CoordinationInitiator(lukaniAgent, lukani.ActDeclare, lukani.CoordinationModel),
		bus.CoordinationInitiator(lukaniAgent, lukani.ActDecline, lukani.CoordinationModel),
	} {
		bus.Remove(topic) //nolint:errcheck
	}
}
