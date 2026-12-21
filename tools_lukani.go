/*
 *
 * Module:    bibdb_manager
 * Component:
 * - service
 *   - tools_lukani
 *
 * The library's tools on Lukani (Erik, 2026-12-16): the service offers those of its MCP
 * tools that read the library, and those that propose (since 2026-12-20 all of them: a
 * session working on a paper proposes the fixes it finds), as the agent bib-manager; Lukani's MCP server gives them to the AI sessions, and passes on their
 * calls. Each is an agent call (agent_api.go), as one of the own MCP server is.
 *
 * Who calls is the session's Lukani name (since 2026-12-20 vouched for by Lukani's Loom); it
 * is recorded as the source. Nothing that changes the library itself is offered, and -yes
 * does not exist here: a proposal changes nothing until the person accepts it.
 *
 * One service at a time can offer them, and only the library that Lukani is set up for:
 * the one with the setting ai_tool_set (not the test library). Only the service offers: not
 * a command line, an -mcp process, or a test.
 *
 * Creator: Henderik A. Proper (e.proper@acm.org), Luxembourg, in collaboration with Claude.ai
 *
 * Version of: 16.12.2026
 *
 */

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/erikproper/lukani/go/lukani"
	"github.com/erikproper/lukani/go/lukani/tools"
)

const (
	lukaniToolsEvery  = 30 * time.Second // how often to try again when the bus cannot be reached
	lukaniToolTakes   = 2 * time.Minute  // a call, unless lukaniToolsTake says otherwise
	lukaniNotOffered  = " (Not on Lukani: %s.)"
	lukaniToolsAdvice = "The BibTeX library of %s. With these tools you read it, and you change nothing in it. Identify entries by their global key (EP-…); " +
		"aliases are labels. Abstracts and PDFs are available per entry. Do not rely on a PDF's metadata: use its text. " +
		"A paper's references are its .keys file: change it with bib_select_keys, and write its bib file with bib_sync (or with sync: true in bib_select_keys). Give a folder with its full path. " +
		"Never work around a tool by editing the app's files yourself (a .keys or .bib file it writes, bib.config, the library): the app overwrites such edits. " +
		"What you find wrong or missing, you propose, with evidence: a value with bib_propose, a duplicate with bib_propose_merge (or bib_report_suspect when unsure), " +
		"one person under two names with bib_propose_contributor, versions of one work with bib_propose_relation, an alias that is to name another entry with bib_propose_alias, a missing publication with bib_add_entry, a PDF with bib_propose_pdf. " +
		"The person reviews each in the bib manager, and nothing changes until then: bib_proposal (or bib_wait) gives the outcome, e.g. a new entry's key. " +
		"An e-mail about entries goes through bib_propose_email: the person changes it as needed, and saves it as a draft."
)

// lukaniTools are the tools that are offered on Lukani.
var lukaniTools = map[string]bool{
	"bib_where": true, "bib_jobs": true, "bib_entry": true, "bib_search": true, "bib_resolve": true, "bib_paper": true,
	"bib_author": true, "bib_pdf_text": true, "bib_pdf": true, "bib_proposal": true, "bib_suspects": true, "bib_other_abstracts": true,
	"bib_abstract_sources": true, "bib_table": true, "bib_app_problems": true, "bib_dblp": true, "bib_wait": true,
	"bib_select_keys": true, "bib_sync": true, "bib_propose_pdf": true, "bib_propose_email": true,
	// Proposals and reports (Erik, 2026-12-20): what a session finds while working on a paper
	"bib_propose": true, "bib_propose_merge": true, "bib_add_entry": true, "bib_report_suspect": true,
	"bib_propose_contributor": true, "bib_propose_relation": true, "bib_propose_alias": true,
}

// lukaniSideBySide are the fields of an object, or of a list of objects, which a tool on
// Lukani cannot have: there they are lists side by side (TAgentArgs.joinSideBySide).
var lukaniSideBySide = map[string]map[string][]tools.TField{
	"bib_propose": {"changes": {
		{Name: "change_keys", Kind: tools.Text, List: true, Description: "per change: the entry (global key or alias)"},
		{Name: "change_fields", Kind: tools.Text, List: true, Description: "per change, in the same order: the field (lower case)"},
		{Name: "change_values", Kind: tools.Text, List: true, Description: "per change, in the same order: the new value; empty removes the field"},
	}},
	"bib_add_entry": {"fields": {
		{Name: "field_names", Kind: tools.Text, List: true, Description: "without dblp: the fields' names (title, author, year, journal or booktitle, …)"},
		{Name: "field_values", Kind: tools.Text, List: true, Description: "their values, in the same order"},
	}},
}

// lukaniFileFields are the fields that hold a file on Lukani, instead of its path, with the
// media type that they take.
var lukaniFileFields = map[string]map[string]string{"bib_propose_pdf": {"file": "application/pdf"}}

// lukaniToolsTake is how long a call of the slower tools may take.
var lukaniToolsTake = map[string]time.Duration{
	"bib_wait":             agentWaitMax + 30*time.Second,
	"bib_pdf_text":         10 * time.Minute, // OCR
	"bib_propose_pdf":      5 * time.Minute,  // OCR of a scan's first page
	"bib_dblp":             5 * time.Minute,
	"bib_paper":            5 * time.Minute,
	"bib_abstract_sources": 5 * time.Minute,
	"bib_select_keys":      agentSyncTakes, // with sync
	"bib_sync":             agentSyncTakes,
}

// agentSyncTakes is how long a sync may take: waiting its turn, and the sync.
const agentSyncTakes = agentSyncSlotWait + 7*time.Minute

var reToolName = regexp.MustCompile(`\bbib_[a-z_]+[a-z]\b`)

// TLibraryOnLukani is the offering of the library's tools, over a connection of its own.
type TLibraryOnLukani struct {
	environment string // lukani.DefaultWeb; a test uses one of its own
	agent       string // bib-manager; a test uses one of its own
	carryOut    func(ctx context.Context, call tools.TCall) (string, error)

	keeping sync.Mutex // one at a time offers or withdraws
	ended   bool       // the service stops: nothing is offered any more
	mu      sync.Mutex
	bus     *lukani.TBus
	offered *tools.TOffered
	problem string // why it is not offered, though it should be
}

// libraryOnLukani is the service's offering; nil elsewhere.
var libraryOnLukani *TLibraryOnLukani

// keepLibraryOnLukani offers the tools, and keeps trying while the bus cannot be reached.
func keepLibraryOnLukani() {
	for {
		libraryOnLukani.keep()
		time.Sleep(lukaniToolsEvery)
	}
}

// keep offers the tools, or withdraws them, as the switch on the Status tab says. After a
// lost connection, an offering is there again by itself.
func (o *TLibraryOnLukani) keep() {
	if o == nil || aiToolSetSetting == "" {
		return
	}
	o.keeping.Lock()
	defer o.keeping.Unlock()
	if o.ended {
		return
	}
	o.mu.Lock()
	bus, offered, before := o.bus, o.offered, o.problem
	o.mu.Unlock()
	var err error
	switch on := agentAccess().Lukani; {
	case on && offered == nil:
		bus, offered, err = o.offer(bus)
	case !on && offered != nil:
		err = offered.Withdraw() // the connection stays: calls that came before are still answered
		offered = nil
	}
	problem := ""
	if err != nil {
		problem = err.Error()
		if before != problem {
			fmt.Fprintf(os.Stderr, "%s  the library's tools on Lukani: %v\n", time.Now().Format(time.DateTime), err)
		}
	}
	o.mu.Lock()
	o.bus, o.offered, o.problem = bus, offered, problem
	o.mu.Unlock()
}

// offer offers the tools over the connection, made when there is none yet.
func (o *TLibraryOnLukani) offer(bus *lukani.TBus) (*lukani.TBus, *tools.TOffered, error) {
	if bus == nil {
		var err error
		if bus, err = lukani.ConnectAs(o.agent+"-tools-"+lukani.NewID()[:8], o.agent, o.environment, lukani.PromiseWill(o.agent, o.environment)); err != nil {
			return nil, nil, err
		}
	}
	offered, err := tools.Offer(bus, tools.TOffering{Advice: fmt.Sprintf(lukaniToolsAdvice, bibTeXBaseName), Tools: toolsForLukani()}, o.carryOut)
	if err != nil {
		if offered != nil {
			offered.Withdraw() //nolint:errcheck
		}
		bus.Close()
		return nil, nil, err
	}
	return bus, offered, nil
}

// end withdraws the offering, when the service stops.
func (o *TLibraryOnLukani) end() {
	if o == nil {
		return
	}
	o.keeping.Lock()
	defer o.keeping.Unlock()
	o.ended = true
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.offered != nil {
		o.offered.Withdraw() //nolint:errcheck
		o.offered = nil
	}
	if o.bus != nil {
		o.bus.Close()
		o.bus = nil
	}
}

// state says, for the Status tab, whether the tools are offered, and if not, why.
func (o *TLibraryOnLukani) state() string {
	switch {
	case aiToolSetSetting == "":
		return "not for this library: its settings name no ai_tool_set"
	case o == nil:
		return ""
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	switch {
	case o.problem != "":
		return "not offered: " + o.problem
	case o.offered != nil:
		return fmt.Sprintf("%d tools are offered", len(lukaniTools))
	}
	return ""
}

// toolsForLukani are the tools offered, made from those of the MCP server.
func toolsForLukani() []tools.TTool {
	kinds := map[string]string{"string": tools.Text, "integer": tools.WholeNumber, "boolean": tools.Truth}
	var out []tools.TTool
	for _, t := range mcpTools {
		if !lukaniTools[t.Name] {
			continue
		}
		takes := lukaniToolsTake[t.Name]
		if takes == 0 {
			takes = lukaniToolTakes
		}
		tool := tools.TTool{Name: t.Name, Description: t.Description, Looks: !mcpWritingTools[t.Name], Takes: takes}
		var missing []string
		for _, other := range reToolName.FindAllString(t.Description, -1) {
			if !lukaniTools[other] && !slices.Contains(missing, other) {
				missing = append(missing, other)
			}
		}
		if len(missing) > 0 {
			tool.Description += fmt.Sprintf(lukaniNotOffered, strings.Join(missing, ", "))
		}
		required, _ := t.InputSchema["required"].([]string)
		properties, _ := t.InputSchema["properties"].(map[string]any)
		for _, name := range slices.Sorted(maps.Keys(properties)) {
			if side := lukaniSideBySide[t.Name][name]; side != nil {
				for _, field := range side {
					field.Needed = slices.Contains(required, name)
					tool.Fields = append(tool.Fields, field)
				}
				continue
			}
			p := properties[name].(map[string]any)
			field := tools.TField{Name: name, Needed: slices.Contains(required, name)}
			field.Description, _ = p["description"].(string)
			kind, _ := p["type"].(string)
			if kind == "array" {
				field.List = true
				items, _ := p["items"].(map[string]any)
				kind, _ = items["type"].(string)
			}
			field.Kind = kinds[kind] // none (an object): tools.Offer refuses it, as the test shows
			if mediaType := lukaniFileFields[t.Name][name]; mediaType != "" {
				field.Kind, field.MediaTypes, field.Description = tools.File, []string{mediaType}, "the file"
			}
			tool.Fields = append(tool.Fields, field)
		}
		out = append(out, tool)
	}
	return out
}

// lukaniArguments are the values of a call as the arguments of an agent call.
func lukaniArguments(tool tools.TTool, values tools.TValues) json.RawMessage {
	args := map[string]any{}
	for _, field := range tool.Fields {
		switch {
		case len(values[field.Name]) == 0:
		case field.List:
			args[field.Name] = values[field.Name]
		case field.Kind == tools.WholeNumber:
			args[field.Name] = values.Whole(field.Name)
		case field.Kind == tools.Truth:
			args[field.Name] = values.True(field.Name)
		default:
			args[field.Name] = values.Text(field.Name)
		}
	}
	if name := values.Text("file_name"); name != "" { // set by answerLukani, and no field of a tool
		args["file_name"] = name
	}
	data, _ := json.Marshal(args)
	return data
}

// answerLukani carries out a call from Lukani, and returns what the MCP server gives. The
// end of ctx ends only the waiting.
func (s *TService) answerLukani(ctx context.Context, call tools.TCall) (string, error) {
	offered := toolsForLukani()
	i := slices.IndexFunc(offered, func(t tools.TTool) bool { return t.Name == call.Tool })
	if i < 0 {
		return "", fmt.Errorf("%s is not on Lukani", call.Tool)
	}
	values := maps.Clone(call.Values)
	for field := range lukaniFileFields[call.Tool] { // the value is the file's name; the agent call needs its path, until it answers
		if given := call.Files(field); len(given) > 0 {
			values[field], values["file_name"] = []string{given[0].Path}, []string{given[0].Name}
		}
	}
	request, _ := json.Marshal(TAgentRequest{Call: strings.TrimPrefix(call.Tool, "bib_"), Args: lukaniArguments(offered[i], values),
		Client: call.Caller, Via: viaLukani})
	type tOutcome struct {
		text string
		err  error
	}
	done := make(chan tOutcome, 1)
	go func() {
		defer func() {
			if failure := recover(); failure != nil {
				fmt.Fprintf(os.Stderr, "internal error in %s, called through Lukani: %v\n", call.Tool, failure)
				done <- tOutcome{"", fmt.Errorf("%s failed: %v", call.Tool, failure)}
			}
		}()
		text, failed := agentAnswerText(s.answerAgent(string(request)))
		if failed {
			done <- tOutcome{"", errors.New(text)}
			return
		}
		done <- tOutcome{text, nil}
	}()
	select {
	case o := <-done:
		if o.err != nil || call.Tool != "bib_pdf" {
			return o.text, o.err
		}
		file, text, err := pdfForLukani(o.text)
		if err != nil {
			return "", err
		}
		call.Attach(file)
		return text, nil
	case <-ctx.Done():
		return "", ctx.Err()
	}
}
