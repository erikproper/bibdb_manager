/*
 *
 * Module:    bibdb_manager
 * Component:
 * - service
 *   - ai_lukani
 *
 * The two ways to ask an AI, with one interface (Lukani's package aiwork; Erik,
 * 2026-12-17). Through Lukani: its AI Client on this machine queues what is asked of
 * Claude Code and ChatGPT's codex, and keeps a part of their limits for the person. That
 * is the normal way. Directly: this programme starts the AI, with the same code, the same
 * specification (~/.config/lukani/ai-client.json) and the same reserve; only when the AI
 * does not stand ready on Lukani, and never after it declined: there was a reason. The
 * prompts, and what happens with the outcome, are ai_suggest.go's.
 *
 * Either way the AI gets its tools from a tool set of that specification, which is for one
 * library: the setting ai_tool_set names this library's. Without it (the test library) no
 * AI is offered: it would have no tools, or those of another library.
 *
 * Only the service orders (runService starts followAIWorkers): not a command line, an
 * -mcp process, or a test.
 *
 * Creator: Henderik A. Proper (e.proper@acm.org), Luxembourg, in collaboration with Claude.ai
 *
 * Version of: 17.12.2026
 *
 */

package main

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/erikproper/lukani/go/lukani"
	"github.com/erikproper/lukani/go/lukani/aiwork"
	"github.com/erikproper/lukani/go/lukani/usage"
	"github.com/erikproper/lukani/go/lukani/work"
)

const (
	aiWorkersEvery = 10 * time.Second // how often to look which AIs stand ready, and whether Lukani is there
	aiUsageWithin  = 300 * time.Millisecond
)

// aiToolSetSetting is the tool set for this library (settings: ai_tool_set).
var aiToolSetSetting string

// TAICustomer orders work from the AIs on Lukani, over a connection of its own.
type TAICustomer struct {
	environment string // lukani.DefaultWeb; a test uses one of its own

	connecting sync.Mutex // one at a time connects or asks who stands ready
	bus        *lukani.TBus
	customer   *work.TCustomer

	mu      sync.Mutex
	workers []string        // those that stood ready at the last look
	reports []usage.TReport // what was left of their limits then
	down    bool            // the last look failed (logged once per outage)
	reached bool            // the last look reached Lukani
}

// aiCustomer is the service's customer; nil (the AIs are started here) elsewhere.
var aiCustomer *TAICustomer

// followAIWorkers keeps up which AIs stand ready on Lukani; aiAgents is asked for each page.
func followAIWorkers() {
	for {
		aiCustomer.look()
		time.Sleep(aiWorkersEvery)
	}
}

// look asks Lukani which AIs stand ready now, connecting first when needed. It looks for a
// library without a tool set too: whether Lukani is reached shows in the web UI's bar.
func (c *TAICustomer) look() {
	if c == nil {
		return
	}
	c.connecting.Lock()
	defer c.connecting.Unlock()
	workers, reports, err := c.ask()
	c.mu.Lock()
	defer c.mu.Unlock()
	if err != nil && !c.down && aiToolSetSetting != "" {
		fmt.Fprintf(os.Stderr, "%s  Lukani's AIs cannot be reached: %v\n", time.Now().Format(time.DateTime), err)
	}
	c.workers, c.reports, c.down, c.reached = workers, reports, err != nil, err == nil
}

// onLukani tells whether the service reached Lukani at its last look.
func (c *TAICustomer) onLukani() bool {
	if c == nil {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.reached
}

// ask connects when needed, and asks who stands ready, and what is left of the limits
// (c.connecting held). Without the limits the AIs can be asked all the same.
func (c *TAICustomer) ask() ([]string, []usage.TReport, error) {
	if c.customer == nil {
		bus, err := lukani.ConnectAs(lukaniAgent+"-work-"+lukani.NewID()[:8], lukaniAgent, c.environment)
		if err != nil {
			return nil, nil, err
		}
		customer, err := work.NewCustomer(bus)
		if err != nil {
			bus.Close()
			return nil, nil, err
		}
		c.bus, c.customer = bus, customer
	}
	workers, err := c.customer.Workers()
	if err != nil {
		return nil, nil, err
	}
	reports, _ := usage.Latest(c.bus, aiUsageWithin)
	return workers, reports, nil
}

// aisOnLukani are the AIs that stood ready on Lukani on this machine at the last look,
// whichever they are, with what is left of their limits. None: no AI Client, or this
// library has no tool set there.
func aisOnLukani() []TAIAgent {
	c := aiCustomer
	if c == nil || aiToolSetSetting == "" {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []TAIAgent
	for _, worker := range c.workers {
		id, here := strings.CutSuffix(worker, lukani.LocalName(""))
		if !here || id == "" {
			continue // another machine's: its tools are for the library there
		}
		ai := TAIAgent{ID: id, Name: aiName(id)}
		for _, r := range c.reports {
			if r.Producer != worker {
				continue
			}
			for _, l := range r.Limits {
				ai.Limits = append(ai.Limits, TAILimit{l.Name, l.Left, l.Resets})
			}
			if limit, kept := r.Kept(); kept {
				ai.Kept = limit.Name
			}
		}
		out = append(out, ai)
	}
	return out
}

// The direct way, kept as long as the specification stays the same: it counts how many
// sessions of an AI run at once.
var (
	aiSpecificationFile = aiwork.SpecificationFile() // a test uses one of its own
	aiDirectMu          sync.Mutex
	aiDirect            *aiwork.TDirect
	aiDirectOf          time.Time // when the specification that it follows was changed
)

// directAIs is the direct way; its error says why there is none.
func directAIs() (*aiwork.TDirect, error) {
	info, err := os.Stat(aiSpecificationFile)
	if err != nil {
		return nil, err
	}
	aiDirectMu.Lock()
	defer aiDirectMu.Unlock()
	if aiDirect == nil || !info.ModTime().Equal(aiDirectOf) {
		specification, err := aiwork.ReadSpecification(aiSpecificationFile)
		if err != nil {
			return nil, err
		}
		aiDirect, aiDirectOf = aiwork.NewDirect(specification), info.ModTime()
	}
	return aiDirect, nil
}

// aisStartedHere are the AIs that this programme can start itself.
func aisStartedHere() []TAIAgent {
	if aiToolSetSetting == "" {
		return nil
	}
	direct, err := directAIs()
	if err != nil {
		return nil
	}
	ids, _ := direct.AIs()
	var out []TAIAgent
	for _, id := range ids {
		out = append(out, TAIAgent{ID: id, Name: aiName(id)})
	}
	return out
}

// whyNoAI says why an AI that was asked for cannot be asked.
func whyNoAI() string {
	if aiToolSetSetting == "" {
		return "this library's settings name no ai_tool_set"
	}
	if _, err := directAIs(); err != nil {
		return fmt.Sprintf("it does not stand ready on Lukani, and cannot be started here (%v)", err)
	}
	return "it does not stand ready on Lukani, and is not installed here or left out by ai_agents in the settings"
}

// viaLukani is the way through Lukani; nil when the last look did not reach it.
func (c *TAICustomer) viaLukani() aiwork.TWay {
	if !c.onLukani() {
		return nil
	}
	c.connecting.Lock()
	defer c.connecting.Unlock()
	return aiwork.NewViaLukani(c.customer)
}

// askAI has the AI do the work, through Lukani or else directly, and returns its last
// words. Through Lukani, the end of ctx ends only the waiting.
func askAI(id, what, prompt string) tAIAsk {
	return func(ctx context.Context) (string, error) {
		request := aiwork.TRequest{AI: id, Title: what, Instruction: prompt, ToolSet: aiToolSetSetting}
		way := aiCustomer.viaLukani()
		direct, err := directAIs()
		switch {
		case way == nil && err != nil:
			return "", err
		case way == nil:
			way = direct
		case err == nil:
			way = aiwork.OrElse(way, direct)
		}
		return way.Do(ctx, request)
	}
}
