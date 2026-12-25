/*
 *
 * Module:    bibdb_manager
 * Component:
 * - service
 *   - agent_activity
 *
 * What the agents do, in the web UI (Erik, 2026-12-01: the Activity tab shows ALL
 * activities with their source: the web UI, a command line, or an AI agent, and which).
 * Each agent call (agent_api.go) is an entry of the Activity tab's "Tasks so far", as any
 * task is: its source "agent: <the agent>" (Claude Code, Claude desktop, ChatGPT, …; a plugin: "plugin <name>"), its
 * title the call and what it was about, its report what it answered. Every call is also
 * appended to <local DB folder>/<library>.agents.log.
 *
 * Creator: Henderik A. Proper (e.proper@acm.org), Luxembourg, in collaboration with Claude.ai
 *
 * Version of: 01.12.2026
 *
 */

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	agentLogExtension   = ".agents.log"
	agentWhatMaxLength  = 120
	agentClientUnnamed  = "agent"
	agentCallsTimestamp = "2006-01-02 15:04:05"
)

// TAgentCall is one call, as recorded.
type TAgentCall struct {
	Time    time.Time
	Client  string
	Call    string
	What    string
	Outcome string
	Failed  bool
	Ms      int64
}

func agentLogPath() string { return localDBFolder + bibTeXBaseName + agentLogExtension }

// clientPlugin is the plugin whose program makes calls under this client's name
// (bibagent.NewClient: zotero_sync, repositum_sync); "" for an agent.
func clientPlugin(client string) string {
	name, _, _ := strings.Cut(strings.TrimSpace(client), " ")
	if name == "" {
		return ""
	}
	for _, p := range plugins {
		if strings.EqualFold(strings.TrimSuffix(filepath.Base(p.Program), ".exe"), name) {
			return p.Name
		}
	}
	return ""
}

// clientLabel names who made a call or proposal: a plugin as "plugin <name>" (v30.466; Erik,
// 2026-12-24: zotero_sync is no agent), an agent by its display name.
func clientLabel(client string) string {
	if p := clientPlugin(client); p != "" {
		return "plugin " + p
	}
	return agentDisplayName(client)
}

// clientSource is where a job or a value comes from, for a call or proposal: "plugin
// <name>", or "agent: <name>".
func clientSource(client string) string {
	if p := clientPlugin(client); p != "" {
		return "plugin " + p
	}
	return "agent: " + agentDisplayName(client)
}

// agentDisplayName is how the Activity tab names an agent (its MCP client's name).
func agentDisplayName(client string) string {
	c := strings.ToLower(client)
	for prefix, name := range map[string]string{"claude-code-": "Claude Code", "codex-": "ChatGPT", "chatgpt-": "ChatGPT"} {
		if session, ok := strings.CutPrefix(c, prefix); ok && !strings.Contains(session, " ") { // a session on Lukani
			return name + " (" + session + ")"
		}
	}
	switch {
	case strings.HasPrefix(c, "claude-code"):
		return "Claude Code"
	case strings.HasPrefix(c, "claude-ai"), strings.HasPrefix(c, "claude desktop"):
		return "Claude desktop"
	case strings.Contains(c, "codex"), strings.Contains(c, "chatgpt"), strings.Contains(c, "openai"):
		return "ChatGPT"
	case c == "terminal":
		return "a terminal (-agent)"
	}
	if name, _, ok := strings.Cut(client, " "); ok { // drop the version
		return name
	}
	return client
}

// agentCallTitles name the calls in the Activity tab.
var agentCallTitles = map[string]string{
	"where": "Looked up the service", "jobs": "Looked up the tasks", "entry": "Read entry", "search": "Searched",
	"resolve": "Resolved a citation key", "paper": "Audited a paper", "author": "Looked up an author",
	"pdf_text": "Read the PDF text", "pdf": "Got the PDF", "propose": "Proposed changes", "propose_pdf": "Proposed a PDF", "propose_email": "Proposed an e-mail", "propose_contributor": "Proposed a change of contributors", "propose_relation": "Proposed a relation", "propose_alias": "Proposed moving an alias", "proposal": "Looked up a proposal",
	"report_suspect": "Reported a suspected error", "suspects": "Looked up suspected errors",
	"other_abstracts": "Listed entries with other abstracts", "abstract_sources": "Looked up abstract sources",
	"add_entry": "Proposed a new entry", "check": "Checked an entry", "harvest": "Harvested values into an entry", "sync_bib": "Synced a bib file", "harvest_entries": "Harvested a source's entries", "source_entries": "Read entries for a source", "offer_pdf": "Offered a PDF", "dblp": "Looked up DBLP", "wait": "Waited for an answer", "propose_merge": "Proposed a merge", "table": "Read a table", "propose_table_rows": "Proposed table rows", "report_app_problem": "Reported a problem with the app", "app_problems": "Read the problems with the app", "app_problem": "Settled a problem with the app", "select_keys": "Changed a paper's .keys file", "field_overrides": "Field overrides of a paper", "sync": "Synced a paper's bib file",
}

// recordAgentCall makes c an entry of the Activity tab (a finished task with its source)
// and appends it to the agents log.
func recordAgentCall(c TAgentCall) {
	title := agentCallTitles[c.Call]
	if title == "" {
		title = c.Call
	}
	if c.What != "" {
		title += ": " + c.What
	}
	j := newRecordJob(title, clientSource(c.Client), c.Time)
	j.log.write(fmt.Sprintf("%s (%s) called %s", agentDisplayName(c.Client), c.Client, c.Call))
	if c.What != "" {
		j.log.write(" about " + c.What)
	}
	j.log.write(fmt.Sprintf("\nAnswered in %d ms: %s\n", c.Ms, c.Outcome))
	code := 0
	if c.Failed {
		code = 1
	}
	j.finish(code)
	if f, err := os.OpenFile(agentLogPath(), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); err == nil {
		fmt.Fprintf(f, "%s\t%s\t%s\t%s\t%s\t%dms\n", c.Time.Format(agentCallsTimestamp), c.Client, c.Call, c.What, c.Outcome, c.Ms) //nolint:errcheck
		f.Close()
	}
}

// agentWhat is what a call was about, from its arguments.
func agentWhat(a TAgentArgs) string {
	var what string
	switch {
	case a.Kind != "" && a.Evidence != "":
		what = a.Kind + ": " + strings.TrimSpace(strings.Join(a.Keys, " ")+" "+a.Key)
	case len(a.Contributors) > 0:
		what = strings.Join(a.Contributors, " = ")
		if a.Name != "" {
			what += " → " + a.Name
		}
	case a.Subject != "":
		what = fmt.Sprintf("%q, %d entries", a.Subject, len(a.Keys))
	case a.Type != "" && a.Fields != nil:
		what = fmt.Sprintf("@%s %s: %s", a.Type, a.Key, a.Fields["title"])
	case a.DBLP != "":
		what = "DBLP:" + a.DBLP
		if a.Key != "" {
			what = a.Key + " ← " + what
		}
	case a.Title != "":
		what = fmt.Sprintf("title %q", a.Title)
	case a.ORCID != "":
		what = "ORCID " + a.ORCID
	case len(a.Changes) > 0:
		what = fmt.Sprintf("%d change(s): %s", len(a.Changes), a.Reason)
	case a.ID != "":
		what = a.ID
	case a.Query != "":
		what = fmt.Sprintf("%q", a.Query)
		if a.Abstracts {
			what += " (also abstracts)"
		}
		if a.Group != "" {
			what += " in " + a.Group
		}
	case a.DOI != "":
		what = "DOI " + a.DOI
	case a.Key != "" && a.Folder != "":
		what = a.Key + " in " + a.Folder
	case a.Key != "":
		what = a.Key
		if a.From > 0 {
			what += fmt.Sprintf(", pages %d–%d", a.From, max(a.To, a.From))
		}
	case a.Folder != "":
		what = a.Folder
	case a.Name != "":
		what = a.Name
	}
	if len(what) > agentWhatMaxLength {
		what = what[:agentWhatMaxLength] + "…"
	}
	return what
}

// agentOutcome says in a few words what a call answered.
func agentOutcome(result any) string {
	switch r := result.(type) {
	case *TAgentSync:
		return r.Outcome
	case *TAgentEntry:
		return r.Key
	case *TAgentPDFFile:
		return r.FileName
	case TProposal:
		return r.ID + ": " + r.State
	case map[string]any:
		switch {
		case r["proposal"] != nil:
			if p, ok := r["proposal"].(TProposal); ok {
				return fmt.Sprintf("proposal %s (%d rows), in the Dialogue tab", p.ID, len(p.Rows))
			}
		case r["sources"] != nil:
			if list, ok := r["sources"].([]TAbstractSource); ok {
				var with []string
				for _, src := range list {
					if src.Abstract != "" {
						with = append(with, src.Source)
					}
				}
				if len(with) == 0 {
					return fmt.Sprintf("none of %d sources has an abstract", len(list))
				}
				return fmt.Sprintf("%d of %d sources have an abstract (%s)", len(with), len(list), strings.Join(with, ", "))
			}
		case r["suspects"] != nil:
			return "suspects listed"
		case r["id"] != nil && r["state"] != nil:
			return fmt.Sprintf("%v: %v", r["id"], r["state"])
		case r["proposals"] != nil:
			return "proposals listed"
		case r["citations"] != nil:
			return fmt.Sprintf("%v citations, %v with problems", r["count"], r["with_problems"])
		case r["entries"] != nil && r["total"] != nil:
			return fmt.Sprintf("%v found", r["total"])
		case r["authors"] != nil:
			if list, ok := r["authors"].([]map[string]any); ok {
				return fmt.Sprintf("%d authors", len(list))
			}
		case r["pages"] != nil:
			if pages, ok := r["pages"].([]string); ok {
				return fmt.Sprintf("%d pages of text", len(pages))
			}
		case r["key"] != nil:
			return fmt.Sprint(r["key"])
		case r["version"] != nil:
			return "version " + fmt.Sprint(r["version"])
		}
	case []map[string]any:
		return fmt.Sprintf("%d tasks", len(r))
	}
	return "answered"
}
