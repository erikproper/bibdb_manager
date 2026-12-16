/*
 *
 * Module:    bibdb_manager
 * Component:
 * - service
 *   - ai_lukani
 *
 * Asking an AI through Lukani (Erik, 2026-12-15): the Lukani AI Client of this machine
 * starts Claude Code and ChatGPT's codex, restricts them, queues what is asked of them,
 * and keeps a part of their limits for the person. The bib manager orders the work; the
 * prompts, and what happens with the outcome, are ai_suggest.go's.
 *
 * The AI gets its tools from a tool set of the AI Client, which is for one library: the
 * setting ai_tool_set names this library's. Without it (the test library), or while no AI
 * Client stands ready on this machine, ai_suggest.go starts the AIs itself, as before
 * (for some weeks, until the AI Client has proven itself). An order that is declined is
 * never asked again that way: that would pass by the limits.
 *
 * Only the service orders (runService starts followAIWorkers): not a command line, an
 * -mcp process, or a test.
 *
 * Creator: Henderik A. Proper (e.proper@acm.org), Luxembourg, in collaboration with Claude.ai
 *
 * Version of: 15.12.2026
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
	"github.com/erikproper/lukani/go/lukani/usage"
	"github.com/erikproper/lukani/go/lukani/work"
)

const (
	aiWorkersEvery  = 10 * time.Second // how often to look which AIs stand ready, and whether Lukani is there
	aiLukaniTimeout = time.Hour        // an order may wait its turn behind others
	aiUsageWithin   = 300 * time.Millisecond
)

// aiToolSetSetting is the AI Client's tool set for this library (settings: ai_tool_set).
var aiToolSetSetting string

// TAICustomer orders work from the AIs on Lukani, over a connection of its own.
type TAICustomer struct {
	environment string // "desktop"; a test uses one of its own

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

// askThroughLukani orders the work from the AI of this machine, and waits for its last
// words. The end of ctx ends only the waiting.
func askThroughLukani(id, what, prompt string) tAIAsk {
	return func(ctx context.Context) (string, error) {
		ordered, err := aiCustomer.customer.Order(lukani.LocalName(id), what, prompt, aiToolSetSetting)
		if err != nil {
			return "", err
		}
		result, err := ordered.Await(ctx)
		return result.Text, err
	}
}
