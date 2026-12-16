package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/erikproper/lukani/go/lukani"
	"github.com/erikproper/lukani/go/lukani/usage"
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

	if err := usage.Post(bus, "codex", []usage.TLimit{{Name: usage.Weekly, Left: 42}}); err != nil {
		t.Fatal(err)
	}
	defer usage.Remove(bus) //nolint:errcheck

	aiCustomer = &TAICustomer{environment: environment}
	aiToolSetSetting = ""
	aiCustomer.look()
	if len(aisOnLukani()) > 0 {
		t.Error("without a tool set: asked through Lukani")
	}
	aiToolSetSetting = "bibliography"
	aiCustomer.look()
	if agents := aiAgents(); len(agents) != 1 || agents[0].ID != "codex" || agents[0].Name != "ChatGPT" ||
		!slices.Equal(agents[0].Limits, []TAILimit{{Name: "weekly", Left: 42}}) {
		t.Errorf("offered: %+v, want only the one that stands ready, with its limit", agents)
	}
	if aiAgents()[0].Kept != "" {
		t.Error("kept for the person, without a reserve")
	}
	if err := usage.PostWithReserve(bus, "codex", []usage.TLimit{{Name: usage.Session, Left: 80}, {Name: usage.Weekly, Left: 12}}, 20); err != nil {
		t.Fatal(err)
	}
	aiCustomer.look()
	if kept := aiAgents()[0].Kept; kept != usage.Weekly {
		t.Errorf("kept for the person: %q, want the weekly limit", kept)
	}
	if aiName("gemini") != "Gemini" {
		t.Error("an AI not known here has no name")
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
	if len(aisOnLukani()) > 0 {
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

// TestLukaniReached: the web UI's sign follows a broker that goes away and comes back;
// skipped without mosquitto. The broker is the test's own.
func TestLukaniReached(t *testing.T) {
	program, err := exec.LookPath("mosquitto")
	if err != nil {
		if program = "/opt/homebrew/sbin/mosquitto"; !FileExists(program) {
			t.Skip("no mosquitto")
		}
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	os.MkdirAll(home+"/.config/lukani", 0o700)                                                                 //nolint:errcheck
	os.WriteFile(home+"/.config/lukani/local-broker.json", []byte(`{"host":"127.0.0.1","port":18853}`), 0o600) //nolint:errcheck
	os.WriteFile(home+"/broker.conf", []byte("listener 18853 127.0.0.1\nallow_anonymous true\n"), 0o600)       //nolint:errcheck
	broker := func() *exec.Cmd {
		c := exec.Command(program, "-c", home+"/broker.conf")
		if err := c.Start(); err != nil {
			t.Fatal(err)
		}
		return c
	}
	c := &TAICustomer{environment: "test"}
	reaches := func(want bool) {
		t.Helper()
		for start := time.Now(); time.Since(start) < 45*time.Second; time.Sleep(200 * time.Millisecond) {
			if c.look(); c.onLukani() == want {
				return
			}
		}
		t.Fatalf("reached: %v, want %v", !want, want)
	}
	reaches(false)
	first := broker()
	reaches(true)
	first.Process.Kill() //nolint:errcheck
	first.Wait()         //nolint:errcheck
	reaches(false)
	second := broker()
	defer second.Process.Kill() //nolint:errcheck
	reaches(true)
}
