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
	"slices"
	"sync"
	"time"

	"github.com/erikproper/lukani/go/lukani"
	"github.com/erikproper/lukani/go/lukani/work"
)

const (
	aiWorkersEvery  = 30 * time.Second // how often to look which AIs stand ready
	aiLukaniTimeout = time.Hour        // an order may wait its turn behind others
)

// aiToolSetSetting is the AI Client's tool set for this library (settings: ai_tool_set).
var aiToolSetSetting string

// TAICustomer orders work from the AIs on Lukani, over a connection of its own.
type TAICustomer struct {
	environment string // "desktop"; a test uses one of its own

	connecting sync.Mutex // one at a time connects or asks who stands ready
	customer   *work.TCustomer

	mu      sync.Mutex
	workers []string // those that stood ready at the last look
	down    bool     // the last look failed (logged once per outage)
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

// look asks Lukani which AIs stand ready now, connecting first when needed.
func (c *TAICustomer) look() {
	if c == nil || aiToolSetSetting == "" {
		return
	}
	c.connecting.Lock()
	defer c.connecting.Unlock()
	workers, err := c.ask()
	c.mu.Lock()
	defer c.mu.Unlock()
	if err != nil && !c.down {
		fmt.Fprintf(os.Stderr, "%s  Lukani's AIs cannot be reached: %v\n", time.Now().Format(time.DateTime), err)
	}
	c.workers, c.down = workers, err != nil
}

// ask connects when needed, and asks who stands ready (c.connecting held).
func (c *TAICustomer) ask() ([]string, error) {
	if c.customer == nil {
		bus, err := lukani.ConnectAs(lukaniAgent+"-work-"+lukani.NewID()[:8], lukaniAgent, c.environment)
		if err != nil {
			return nil, err
		}
		customer, err := work.NewCustomer(bus)
		if err != nil {
			bus.Close()
			return nil, err
		}
		c.customer = customer
	}
	return c.customer.Workers()
}

// aiOnLukani tells, as of the last look, whether the AIs are asked through Lukani (an AI
// Client stands ready on this machine), and whether the AI (claude, codex) is ready there.
func aiOnLukani(id string) (through, ready bool) {
	c := aiCustomer
	if c == nil || aiToolSetSetting == "" {
		return false, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, known := range []string{"claude", "codex"} {
		if slices.Contains(c.workers, lukani.LocalName(known)) {
			through = true
			ready = ready || known == id
		}
	}
	return through, ready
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
