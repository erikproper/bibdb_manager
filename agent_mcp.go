/*
 *
 * Module:    bibdb_manager
 * Component:
 * - service
 *   - agent_mcp
 *
 * The MCP server (step 19.2, Erik, 2026-12-01): "bibdb_manager -base … -mcp" speaks the
 * Model Context Protocol (JSON-RPC 2.0, one message per line on stdin/stdout), so that an
 * AI agent (a Claude shell, ChatGPT) reads the library through tools. Each tool call is
 * one agent call to the running service (agent_api.go), which is started when it does
 * not run. An agent writes nothing: it proposes changes (bib_propose, agent_proposals.go).
 *
 * For Claude Code:
 *   claude mcp add --scope user bibdb -- $HOME/go/bin/bibdb_manager -base $HOME/BiBTeX/ErikProper -mcp
 *
 * -agent '<json>' makes one such call from a terminal (for testing, and scripts).
 *
 * Creator: Henderik A. Proper (e.proper@acm.org), Luxembourg, in collaboration with Claude.ai
 *
 * Version of: 01.12.2026
 *
 */

package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
)

// agentCallService sends one call to the service (starting it when it does not run) and
// returns its JSON answer.
func agentCallService(request string) (string, error) {
	conn := dialService()
	if conn == nil {
		startService()
		if conn = dialService(); conn == nil {
			return "", fmt.Errorf("cannot reach the service for %s", bibTeXBaseName)
		}
	}
	defer conn.Close()
	if err := newFrameSender(conn).send(serviceFrame{T: "agent", D: request}); err != nil {
		return "", err
	}
	dec := json.NewDecoder(bufio.NewReader(conn))
	var answer strings.Builder
	for {
		var f serviceFrame
		if err := dec.Decode(&f); err != nil {
			if answer.Len() > 0 {
				return answer.String(), nil
			}
			return "", fmt.Errorf("no answer from the service: one older than 30.246 does not know agent calls (deploy, then -restart)")
		}
		switch f.T {
		case "out":
			answer.WriteString(f.D)
		case "info", "err":
			os.Stderr.WriteString(f.D) //nolint:errcheck
		case "exit":
			return answer.String(), nil
		}
	}
}

// withAgentClient adds the client's name to a call that does not name one.
func withAgentClient(request, client string) string {
	var req TAgentRequest
	if json.Unmarshal([]byte(request), &req) != nil {
		return request
	}
	if req.Client == "" {
		req.Client = client
	}
	req.Yes = req.Yes || cmdYes
	req.Via = viaTerminal
	data, _ := json.Marshal(req)
	return string(data)
}

// --- the tools ---

// TMCPTool is a tool as MCP lists it.
type TMCPTool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

// mcpWritingTools are the tools that leave something behind (a proposal, a report); the
// library itself is never changed by a tool.
var mcpWritingTools = map[string]bool{"bib_propose": true, "bib_propose_pdf": true, "bib_propose_email": true, "bib_propose_contributor": true, "bib_propose_relation": true, "bib_propose_alias": true, "bib_propose_keywords": true, "bib_report_suspect": true, "bib_add_entry": true, "bib_propose_merge": true, "bib_propose_table_rows": true, "bib_report_app_problem": true, "bib_app_problem": true, "bib_select_keys": true, "bib_field_overrides": true, "bib_sync": true}

// mcpToolList is the tools as tools/list gives them, with their annotations (read-only
// or not; never destructive).
// None while the library is not reached directly (the switch on the Status tab).
func mcpToolList() []map[string]any {
	out := make([]map[string]any, 0, len(mcpTools))
	if !cmdOrdered && !agentAccess().Direct {
		return out
	}
	for _, t := range mcpTools {
		w := mcpWritingTools[t.Name]
		ann := map[string]any{"readOnlyHint": !w, "destructiveHint": false, "openWorldHint": false}
		if w {
			ann["idempotentHint"] = false
		}
		out = append(out, map[string]any{"name": t.Name, "description": t.Description, "inputSchema": t.InputSchema, "annotations": ann})
	}
	return out
}

// mcpObject is a JSON schema of an object with the given properties (name → type and
// description), required naming those that must be given.
func mcpObject(props map[string][2]string, required ...string) map[string]any {
	p := map[string]any{}
	for name, td := range props {
		p[name] = map[string]any{"type": td[0], "description": td[1]}
	}
	schema := map[string]any{"type": "object", "properties": p}
	if len(required) > 0 {
		schema["required"] = required
	}
	return schema
}

// mcpTools are the tools; each "bib_<call>" is agent call <call>.
var mcpTools = []TMCPTool{
	{"bib_where", "Where the library is and what runs: version, library, bib file, PDF folder, entry count, web UI address, running jobs with an open question (text and options) the person is to answer in the web UI's Dialogue tab.",
		mcpObject(nil)},
	{"bib_jobs", "The service's recent jobs (latest first): title, trigger, state, progress, an open question, exit code.",
		mcpObject(nil)},
	{"bib_entry", "One library entry by its global key (EP-…), preferred alias or old key: type, fields as stored (authors as \"A and B\"), the source of each field, fields set by hand, abstract with its source, groups, PDF (path, size), crossref parent, children, and a link that opens it in the web UI.",
		mcpObject(map[string][2]string{"key": {"string", "global key, preferred alias or old key"}}, "key")},
	{"bib_search", "Search the library as the web UI's Search tab does: every word must occur (title, authors, venue, year, key, DOI, repository handle, …); abstracts=true also searches the abstracts. Answers the total and a page of entries (key, alias, type, year, title).",
		mcpObject(map[string][2]string{
			"query":     {"string", "words that must all occur"},
			"abstracts": {"boolean", "also search in abstracts"},
			"group":     {"string", "only entries in this group"},
			"offset":    {"integer", "first hit to return (0-based)"},
			"limit":     {"integer", "hits to return (default 50, at most 1000)"},
		})},
	{"bib_resolve", "Resolve a citation key as a paper does: through the .keys files of the paper's folder (local key → global key), else as a global key, alias or old key. Answers the global key and the entry (with its crossref parent).",
		mcpObject(map[string][2]string{"key": {"string", "the key as cited"}, "folder": {"string", "the paper's folder (with its .keys file)"}}, "key")},
	{"bib_paper", "Audit a paper's citations: every key of the .keys files in the folder, with its global key, alias, type, year, title, crossref parent, PDF, and problems for its reference (not in the library, missing parent, no author, no venue, year, publisher or address).",
		mcpObject(map[string][2]string{"folder": {"string", "the paper's folder"}}, "folder")},
	{"bib_author", "Find authors by (part of) a name, or by contributor id: id, stored name, ORCID, DBLP key, other name forms, number of entries.",
		mcpObject(map[string][2]string{"name": {"string", "(part of) a name, or a contributor id"}}, "name")},
	{"bib_pdf", "The PDF of an entry, as a file: for its figures, tables or layout. When the text is enough, use bib_pdf_text, which is much lighter. Answers the file's name, size and title, and where it is. Only look at it: never change the file, and do not pass it on.",
		mcpObject(map[string][2]string{"key": {"string", "global key, alias or old key"}}, "key")},
	{"bib_pdf_text", "The text of an entry's PDF, per page (pdftotext; at most 30 pages per call): to check what a cited source says, or to find its abstract. Answers total_pdf_pages (the PDF's page count; a range past it gives fewer or no pages, and says so), and unreadable: the pages without readable text (a scan, or a font whose text cannot be extracted). Ask again for those pages with ocr: true to read them by OCR (slower: a few seconds a page).",
		mcpObject(map[string][2]string{
			"key":  {"string", "global key, alias or old key"},
			"from": {"integer", "first page (default 1)"},
			"to":   {"integer", "last page (default from+1)"},
			"ocr":  {"boolean", "OCR the pages without readable text (tesseract)"},
		}, "key")},
	{"bib_propose", "Propose changes to entries the library has (a key it does not know is refused: a publication it lacks is proposed with bib_add_entry, from DBLP when bib_dblp finds it); the person reviews them in the web UI (accept, reject or adjust per row) and nothing changes until then. Give a reason and the evidence (e.g. the DOI landing page, Crossref, the PDF's first page). Each change: key (global key or alias), field (e.g. title, doi, pages, journal, entrytype, abstract), value (\"\" removes the field). The pseudo field pdf_pages, value \"first-last\" (PDF pages of its volume's PDF), places a paper in its volume's PDF: applying it cuts the paper's PDF from the volume's. The pseudo field pdf, value a URL of the PDF (the file itself, not its landing page) or the absolute path of a local PDF file, stores it as the entry's PDF: applying it fetches it, checks it is a PDF and that its title is the entry's (an entry's PDF it has is replaced; the old one goes to the Trash). Check first with the PDF's own text that it is this publication. The manager checks each row (entry exists, field fits the type), normalises the values as for any edit, and records the source as this agent. Answers the proposal's id and what the manager found per row.",
		map[string]any{"type": "object", "required": []string{"reason", "changes"}, "properties": map[string]any{
			"reason":   map[string]any{"type": "string", "description": "why these changes"},
			"evidence": map[string]any{"type": "string", "description": "where the new values come from (URLs, sources, quotes)"},
			"changes": map[string]any{"type": "array", "description": "the changes", "items": map[string]any{
				"type": "object", "required": []string{"key", "field", "value"}, "properties": map[string]any{
					"key":   map[string]any{"type": "string", "description": "global key (EP-…) or alias"},
					"field": map[string]any{"type": "string", "description": "field name (lower case)"},
					"value": map[string]any{"type": "string", "description": "the new value; empty removes the field"},
				}}},
		}}},
	{"bib_propose_pdf", "Contribute the PDF of an entry that the library has, from a file. The person looks at it in the web UI's Dialogue tab, next to the PDF that the entry has, if any, and accepts or rejects it; nothing changes until then. Make sure that it is the entry's own version (not a preprint of a published paper, nor the whole volume of a paper), and that your user may have it. Whether the title and the DOI are in its text is checked, and shown. At most 300 MB. For a PDF that you only have the URL of, use bib_propose with the field pdf.",
		mcpObject(map[string][2]string{
			"key":      {"string", "global key, alias or old key"},
			"file":     {"string", "the PDF file: its absolute path on this machine"},
			"reason":   {"string", "where the PDF comes from (e.g. its URL, or that your user gave it), and why it is the entry's"},
			"evidence": {"string", "URLs, quotes from its first page"},
		}, "key", "file", "reason")},
	{"bib_propose_email", "Propose an e-mail about entries of the library, e.g. with citations of them, or with their BibTeX or PDFs. Use this when your user asks for such an e-mail. The person looks at it in the web UI's Dialogue tab, can change everything in it, and saves it as a draft in the own mailbox, or rejects it; nothing is sent from here. Write the whole text, as plain text, with the citations and their links (https://doi.org/…) where the e-mail needs them, but no closing lines: the person's signature goes below it, greeting included. Mark what you are not sure of in the text itself, e.g. [CHECK]. Leave the recipients out when your user named none: never guess an address.",
		map[string]any{"type": "object", "required": []string{"keys", "subject", "text", "reason"}, "properties": map[string]any{
			"keys":            map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "the entries that it is about (global keys or aliases)"},
			"subject":         map[string]any{"type": "string", "description": "the subject"},
			"text":            map[string]any{"type": "string", "description": "the text, as plain text, without closing lines"},
			"recipients":      map[string]any{"type": "string", "description": "e-mail addresses, with commas between them; leave out when not known"},
			"identity":        map[string]any{"type": "string", "description": "the label of the identity that it is from, when your user named one; else the usual one"},
			"bibtex_in_text":  map[string]any{"type": "boolean", "description": "also put the BibTeX of the entries below the text"},
			"bibtex_attached": map[string]any{"type": "boolean", "description": "attach the BibTeX of the entries"},
			"pdfs_attached":   map[string]any{"type": "boolean", "description": "attach the PDFs of the entries; only when your user asked for that"},
			"reason":          map[string]any{"type": "string", "description": "what the e-mail is for, and how you chose the entries"},
			"evidence":        map[string]any{"type": "string", "description": "what the person should check, e.g. the sources of what the text says"},
		}}},
	{"bib_propose_contributor", "Propose that contributors (authors, editors) are one person, merged into the first, and/or a better name for the first. E.g. \"Boehm, B. W.\" and \"Boehm, Barry W.\", which the library keeps as two, so a paper prints two names for him. Look them up with bib_author first (ids, name forms, ORCIDs, entries), and check that they are one person, e.g. by the publications or the ORCID. The person reviews it in the web UI's Dialogue tab; a merge may ask there. A name is \"Last, First\", with the full first names where known.",
		map[string]any{"type": "object", "required": []string{"contributors", "reason"}, "properties": map[string]any{
			"contributors": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "contributor ids (or name forms that only one has), as bib_author gives them; the one to keep first"},
			"name":         map[string]any{"type": "string", "description": "a better name for the first, \"Last, First\"; leave out to keep its name"},
			"reason":       map[string]any{"type": "string", "description": "why they are one person, or why this name"},
			"evidence":     map[string]any{"type": "string", "description": "URLs, ORCIDs, publications"},
		}}},
	{"bib_propose_alias", "Propose that a key alias names another entry, e.g. royce1970managing, an alias of the 1987 reprint, for Royce's 1970 original (add that one first with bib_add_entry, with no key or another one). With preferred, it also becomes that entry's preferred alias, the key to cite. An entry's preferred alias is not moved: propose another one for it first (bib_propose). Papers that cite the alias keep their entry: their .keys file holds its global key. The person reviews it in the web UI's Dialogue tab.",
		map[string]any{"type": "object", "required": []string{"alias", "key", "reason"}, "properties": map[string]any{
			"alias":     map[string]any{"type": "string", "description": "the alias to move"},
			"key":       map[string]any{"type": "string", "description": "the entry it is to name (global key or alias)"},
			"preferred": map[string]any{"type": "boolean", "description": "also the entry's preferred alias"},
			"reason":    map[string]any{"type": "string", "description": "why the alias names that entry"},
			"evidence":  map[string]any{"type": "string", "description": "URLs, DOIs, pages"},
		}}},
	{"bib_propose_keywords", "Offer keywords for an entry, e.g. those a repository or the publication gives: the ones the entry lacks are kept among its other keywords, and the person adds them, or not, in the entry's pop-up (Keywords). The entry's own keywords are not changed.",
		map[string]any{"type": "object", "required": []string{"key", "keywords", "reason"}, "properties": map[string]any{
			"key":      map[string]any{"type": "string", "description": "the entry (global key or alias)"},
			"keywords": map[string]any{"type": "string", "description": "the keywords, separated by commas"},
			"reason":   map[string]any{"type": "string", "description": "where they come from, shown with them, e.g. reposiTUm 20.500.12708/191647"},
		}}},
	{"bib_propose_relation", "Propose that two entries are versions of one work, e.g. a reprint and its original, a preprint and the published paper, a conference paper and its journal version. They stay two entries; the relation keeps them from being taken for doubles, and shows on their pages. keys: [the entry that the kind names first, the other]; e.g. kind version for a reprint and its original. A wrong kind is refused with the list of kinds. The person reviews it in the web UI's Dialogue tab.",
		map[string]any{"type": "object", "required": []string{"keys", "kind", "reason"}, "properties": map[string]any{
			"keys":     map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "[first, second] (global keys or aliases)"},
			"kind":     map[string]any{"type": "string", "description": "preprint, report, extended, journal_version, presentation, thesis, version, or another kind of the library's"},
			"reason":   map[string]any{"type": "string", "description": "why they are versions of one work"},
			"evidence": map[string]any{"type": "string", "description": "URLs, DOIs, pages"},
		}}},
	{"bib_proposal", "A proposal's state and outcome per row (id), or the recent proposals (no id): open, applied (with what the library stored), rejected, failed or undone.",
		mcpObject(map[string][2]string{"id": {"string", "the proposal's id (p…); none: the recent ones"}})},
	{"bib_report_suspect", "File a suspected data error as homework for the owner (shown in the web UI with your evidence), instead of only mentioning it, when you cannot or need not settle it yourself. A fix you are sure of is proposed instead, which the owner can accept at once: two entries you checked are one publication (title, authors, venue, year, DOI) go to bib_propose_merge, a wrong value to bib_propose. Suspects are for e.g. a possible duplicate, a wrong entry type, venue or publisher, a missing field, a preprint superseded by a published version, an eprint that does not match the DOI, swapped given and family names. One the owner decided is not a problem is not filed again (the answer says so). If you know the fix, also propose it with bib_propose.",
		map[string]any{"type": "object", "required": []string{"keys", "kind", "evidence"}, "properties": map[string]any{
			"keys":       map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "the entries concerned (global keys or aliases)"},
			"kind":       map[string]any{"type": "string", "description": "duplicate, wrong entry type, wrong venue, wrong publisher, missing field, preprint superseded, eprint vs DOI mismatch, swapped names, wrong year, wrong title, other"},
			"evidence":   map[string]any{"type": "string", "description": "what you found, with sources (URLs, pages)"},
			"suggestion": map[string]any{"type": "string", "description": "what you would do"},
		}}},
	{"bib_suspects", "The suspected data errors filed so far (latest first): open, fixed, or decided 'not a problem' by the owner (do not file those again). Filter by state or by an entry.",
		mcpObject(map[string][2]string{"state": {"string", "open, fixed or 'not a problem'"}, "key": {"string", "only those about this entry (global key)"}})},
	{"bib_other_abstracts", "The entries that have other abstracts not decided on (kept from imports, or an older one), with how many and whether they have an abstract. To choose the right one: read the entry with bib_entry (its abstract and the others), check against the PDF (bib_pdf_text) or the publisher, and propose the right text with bib_propose (field abstract).",
		mcpObject(map[string][2]string{"offset": {"integer", "first entry (0-based)"}, "limit": {"integer", "entries to return (default 50, at most 1000)"}})},
	{"bib_abstract_sources", "What machine-readable sources say about a DOI's abstract: Crossref, OpenAlex, and the DOI landing page's abstract meta tags (which publisher pages that are hard to read automatically still carry), each with its title, as LaTeX. Give an entry's key (its DOI is used) or a DOI. Compare them with the PDF before proposing.",
		mcpObject(map[string][2]string{"key": {"string", "global key or alias (its DOI is used)"}, "doi": {"string", "a DOI"}})},
	{"bib_propose_merge", "Propose that two entries are one publication: the second is merged into the first (the one to keep, e.g. the DBLP-linked one). The person reviews it in the web UI's Dialogue tab (or it is applied at once with -yes); merging asks the person there where the two differ, so call bib_wait afterwards. Check first that they are the same publication (title, authors, venue, year, DOI). Versions of one work (a preprint or technical report and its published version) are not merged on your own judgement: they stay two entries. But when the owner asks to retire one version in favour of the other (its keys then resolve to the kept one, its own metadata is not kept), propose that merge too, keeping the version the owner names, and say in the reason that the owner asked for it.",
		map[string]any{"type": "object", "required": []string{"keys", "reason"}, "properties": map[string]any{
			"keys":     map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "[the entry to keep, the entry to merge into it] (global keys or aliases)"},
			"reason":   map[string]any{"type": "string", "description": "why they are one publication"},
			"evidence": map[string]any{"type": "string", "description": "URLs, DOIs, pages"},
		}}},
	{"bib_table", "Read one of the library's editable tables (" + strings.Join(agentTables, ", ") + "): its help text, columns, key columns, and its rows (filtered by words in query). E.g. title_locations (parts of a booktitle that are a location, left out with shorten_proceeding_titles) and title_abbreviations (words abbreviated in proceedings titles). Read it before proposing rows.",
		mcpObject(map[string][2]string{
			"table": {"string", "the table"},
			"query": {"string", "only the rows that contain every word"},
			"limit": {"integer", "rows to return (default 200)"},
		})},
	{"bib_propose_table_rows", "Propose rows for one of the editable tables (see bib_table): new rows, or a new value for a row there (same key). E.g. from a paper's .bbl file: the locations its booktitles still carry (title_locations: one column, location) or words to abbreviate (title_abbreviations: word, abbreviation, in the style of the rows there). The person reviews them in the web UI's Dialogue tab (or they are applied at once with -yes).",
		map[string]any{"type": "object", "required": []string{"table", "rows", "reason"}, "properties": map[string]any{
			"table":    map[string]any{"type": "string", "description": "the table"},
			"rows":     map[string]any{"type": "array", "items": map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "string"}}, "description": "each row: column → value, all the table's columns"},
			"reason":   map[string]any{"type": "string", "description": "why these rows"},
			"evidence": map[string]any{"type": "string", "description": "where they were seen (e.g. the .bbl file and its lines)"},
		}}},
	{"bib_select_keys", "Add entries to a paper's .keys file (the keys its .bib file is made of), or take them out. Never edit a .keys file yourself: the web UI's Select tab would overwrite your lines; this tool writes the file as the app does, and an open Select tab takes the change in. A key may be a global key, alias, old key or the DBLP key of a library entry; it is added under its preferred alias, the local key to cite it with (answered per key). A publication the library lacks is not added (not_found): find it with bib_dblp, add it with bib_add_entry, then call this again. The .bib file gets the change at the next sync: give sync: true to do that at once, or call bib_sync.",
		map[string]any{"type": "object", "required": []string{"folder"}, "properties": map[string]any{
			"folder": map[string]any{"type": "string", "description": "the paper's folder (with bib.config and its .keys file)"},
			"name":   map[string]any{"type": "string", "description": "which .keys file, when the folder has several (the bib file's name, e.g. references)"},
			"keys":   map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "entries to add"},
			"remove": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "entries to take out"},
			"sync":   map[string]any{"type": "boolean", "description": "then sync the .bib file too, as bib_sync does (the answer then has its outcome, under sync); when that may not be done, nothing is changed"},
		}}},
	{"bib_sync", "Sync a paper's .bib file with the library, from its .keys file, as Sync in the web UI's Select tab does, and wait for the end. It writes the paper's files only, never the library. Answers the files written, the number of entries, and the warnings and errors. Refused for a file whose mode (in bib.config) lets a sync change the library (full, subset, harvest): the person does that.",
		mcpObject(map[string][2]string{
			"folder": {"string", "the paper's folder (with bib.config), with its full path"},
			"name":   {"string", "which bib file (a name of bib.config's file_names), when there are several"},
		}, "folder")},
	{"bib_field_overrides", "A paper's field overrides: per entry, a field written differently in the paper's bib file than the library has it (the library itself is not changed), e.g. to squeeze the bib file for a page limit: a shorter title or booktitle, a note left out. Without rows: the overrides there are. Each row: key (the paper's local key, or a global key/alias), field, value (\"\" leaves the field out of the bib file); delete \"yes\" removes that override. Kept in <bib file name>.fields; setting one turns field_overrides on in bib.config. Applied last, after the general rules (shorten, shorten_proceeding_titles, ignore_fields_file, clip_contributors), at the next sync (bib_sync). Keep each value a correct reference; prefer the general rules (and bib_propose_table_rows for title_abbreviations) over many overrides.",
		map[string]any{"type": "object", "required": []string{"folder"}, "properties": map[string]any{
			"folder": map[string]any{"type": "string", "description": "the paper's folder (with bib.config)"},
			"name":   map[string]any{"type": "string", "description": "which bib file (a name of bib.config's file_names), when there are several"},
			"rows": map[string]any{"type": "array", "items": map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "string"}},
				"description": "each: key, field, value; or key, field, delete: yes"},
		}}},
	{"bib_report_app_problem", "Report a problem with this app itself (not with the library's data: that is bib_report_suspect): a tool that refuses what it should take, an answer that is wrong or misleading, a tool that is missing or too slow, an error you cannot get past. A development session fixes it structurally, with the person's go-ahead. Give what you tried (tool, sent), what came back (answer), what you expected, and why it matters for your task (context). Report it as soon as you meet it, then carry on as well as you can.",
		map[string]any{"type": "object", "required": []string{"summary"}, "properties": map[string]any{
			"summary":  map[string]any{"type": "string", "description": "the problem in one line"},
			"tool":     map[string]any{"type": "string", "description": "the tool you used (e.g. bib_propose)"},
			"sent":     map[string]any{"type": "string", "description": "what you sent (the arguments)"},
			"answer":   map[string]any{"type": "string", "description": "what came back (the answer or error)"},
			"expected": map[string]any{"type": "string", "description": "what you expected"},
			"evidence": map[string]any{"type": "string", "description": "context: your task, why it matters"},
			"keys":     map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "entries involved, if any"},
		}}},
	{"bib_app_problems", "The problems with this app reported so far (latest first), by state: open, fixed (note: in which version) or declined (note: why). Check before reporting one, and to see whether one you reported is fixed.",
		mcpObject(map[string][2]string{"state": {"string", "open, fixed or declined"}})},
	{"bib_app_problem", "Settle a reported problem with the app (for a development session, once the person agreed): state fixed (note: the version that fixes it), declined (note: why) or open.",
		mcpObject(map[string][2]string{
			"id":    {"string", "the problem (a…)"},
			"state": {"string", "fixed, declined or open"},
			"note":  {"string", "fixed: the version; declined: why"},
		})},
	{"bib_wait", "Wait for the person to answer in the web UI's Dialogue tab, instead of asking them to say \"continue\": returns once no job has an open question and the proposal named (id) is no longer open or being applied, or when the time is up (default 300 s, at most 600 s; then call it again). Call it right after a proposal or link asks a question, or after asking the person to review a proposal; then read the outcome (it includes the proposal) and carry on.",
		mcpObject(map[string][2]string{
			"id":      {"string", "a proposal (p…) to wait for, too"},
			"seconds": {"integer", "at most this long (default 300, at most 600)"},
		})},
	{"bib_dblp", "Look up the local DBLP store: by words alone (query: words of the title, venue, year, authors or editors; case and accents do not count; a word of 3+ letters also matches longer words; best matches first), by DBLP key (or part of one), by title (matched apart from case, accents and punctuation), by a library entry (key: its title; also says its current DBLP key), or by an author's DBLP name or ORCID, narrowed by words of the title or year (query). Each record: its DBLP key, type, fields, as BibTeX, its crossref parent, and library_key when the library already has it. Use it before bib_add_entry: a DBLP record gives a better entry than typed fields. Link a record to a library entry with bib_propose (field dblp, value the DBLP key): the entry is then merged with the record.",
		mcpObject(map[string][2]string{
			"dblp":   {"string", "a DBLP key (e.g. conf/er/Proper22), or part of one"},
			"title":  {"string", "a title"},
			"key":    {"string", "a library entry (global key or alias): look up its title"},
			"name":   {"string", "an author's name as DBLP has it"},
			"orcid":  {"string", "an author's ORCID"},
			"query":  {"string", "alone: words to search the whole store by (title, venue, year, authors); with name or orcid: words that must occur in the title, venue or year"},
			"limit":  {"integer", "records to return (default 20, at most 200)"},
			"offset": {"integer", "with query alone: skip this many matches (the next page)"},
		})},
	{"bib_add_entry", "Propose a publication the library does not have as a new entry (e.g. from a paper's own bib file). First make sure it is not in the library (bib_resolve on its key, bib_search on its DOI and title words): the manager refuses it when an entry has the same DOI or title, naming them; if you checked those and they are other publications, call again with their keys in keys. Give the entry type, the fields (BibTeX/LaTeX values: authors as \"Last, First and Last, First\", braces for capitals to keep, \\& for &; correct and complete them first from the DOI metadata or the publisher), its key in the source file (kept as a key alias), a reason and the evidence. When DBLP has it (bib_dblp), give its DBLP key in dblp instead of type and fields: the entry is then added from DBLP (with its crossref parent), and fields you give only fill in what DBLP lacks (e.g. an abstract). It is a proposal: the person reviews it in the web UI, or it is applied at once when the server runs with -yes. bib_proposal then gives its new key (new_entry.key).",
		map[string]any{"type": "object", "required": []string{"reason"}, "properties": map[string]any{
			"dblp":     map[string]any{"type": "string", "description": "its DBLP key (from bib_dblp): add it from DBLP"},
			"type":     map[string]any{"type": "string", "description": "without dblp: entry type: article, inproceedings, incollection, book, proceedings, misc, techreport, phdthesis, …"},
			"fields":   map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "string"}, "description": "without dblp: field name to value (title, author, year, journal or booktitle, volume, number, pages, publisher, doi, url, abstract, …)"},
			"key":      map[string]any{"type": "string", "description": "its key in the source bib file (kept as a key alias)"},
			"keys":     map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "library entries with the same DOI or title that you checked and that are other publications"},
			"reason":   map[string]any{"type": "string", "description": "where it comes from, and why it is not in the library"},
			"evidence": map[string]any{"type": "string", "description": "URLs, PDF pages"},
		}}},
}

// --- JSON-RPC ---

type mcpMessage struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type mcpError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// mcpClient is the agent this server serves (its MCP client's name and version, from
// initialize): each call names it, for the Activity tab.
var mcpClient = "MCP client"

// mcpProtocolVersions are the MCP versions understood, the latest first.
var mcpProtocolVersions = []string{"2025-06-18", "2025-03-26", "2024-11-05"}

// runMCPServer answers MCP messages on stdin until it closes.
func runMCPServer() {
	serveMCP(os.Stdin, os.Stdout)
}

func serveMCP(in io.Reader, out io.Writer) {
	enc := json.NewEncoder(out)
	scanner := bufio.NewScanner(in)
	scanner.Buffer(make([]byte, 1<<20), 1<<26)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var msg mcpMessage
		if json.Unmarshal([]byte(line), &msg) != nil {
			enc.Encode(map[string]any{"jsonrpc": "2.0", "id": nil, "error": mcpError{-32700, "parse error"}}) //nolint:errcheck
			continue
		}
		if len(msg.ID) == 0 { // a notification (initialized, cancelled): no answer
			continue
		}
		result, rpcErr := handleMCP(msg)
		reply := map[string]any{"jsonrpc": "2.0", "id": msg.ID}
		if rpcErr != nil {
			reply["error"] = rpcErr
		} else {
			reply["result"] = result
		}
		enc.Encode(reply) //nolint:errcheck
	}
}

// mcpInstructions is what the AI should know to use the tools well together.
func mcpInstructions() string {
	if !cmdOrdered && !agentAccess().Direct {
		return "The BibTeX library of " + bibTeXBaseName + " is not reached through this server now, so it has no tools. Use the tools bib_… of Lukani's MCP server; when you need one that is not there, ask your user to switch on Direct on the Status tab of the bib manager."
	}
	return "The BibTeX library of " + bibTeXBaseName + ". You read it; you change nothing yourself: bib_propose proposes changes, which the person reviews in the web UI. Identify entries by their global key (EP-…); " +
		"aliases are labels. Abstracts and PDFs are available per entry. Do not rely on a PDF's metadata: use its text. " +
		"A paper's references are its .keys file: change it with bib_select_keys, then write its bib file with bib_sync. " +
		"Never work around a tool by editing the app's files yourself (a .keys or .bib file it writes, bib.config, the library): the app overwrites such edits. " +
		"When a tool is missing, refuses what it should take or falls short, report it with bib_report_app_problem: a development session improves the app. Then carry on as well as you can."
}

func handleMCP(msg mcpMessage) (any, *mcpError) {
	switch msg.Method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
			ClientInfo      struct {
				Name    string `json:"name"`
				Version string `json:"version"`
			} `json:"clientInfo"`
		}
		json.Unmarshal(msg.Params, &p) //nolint:errcheck
		if p.ClientInfo.Name != "" {
			mcpClient = strings.TrimSpace(p.ClientInfo.Name + " " + p.ClientInfo.Version)
		}
		version := mcpProtocolVersions[0]
		for _, v := range mcpProtocolVersions {
			if v == p.ProtocolVersion {
				version = v
			}
		}
		return map[string]any{
			"protocolVersion": version,
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": "bibdb_manager", "version": AppVersion},
			"instructions":    mcpInstructions(),
		}, nil
	case "ping":
		return map[string]any{}, nil
	case "tools/list":
		return map[string]any{"tools": mcpToolList()}, nil
	case "tools/call":
		var p struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if json.Unmarshal(msg.Params, &p) != nil {
			return nil, &mcpError{-32602, "invalid params"}
		}
		return mcpCallTool(p.Name, p.Arguments), nil
	}
	return nil, &mcpError{-32601, "method not found: " + msg.Method}
}

// mcpCallTool runs a tool: its agent call, the answer as text (JSON).
func mcpCallTool(name string, args json.RawMessage) map[string]any {
	call, ok := strings.CutPrefix(name, "bib_")
	if _, known := agentCalls[call]; !ok || !known || agentNotTools[call] {
		return mcpToolResult("no tool "+name, true)
	}
	request, _ := json.Marshal(TAgentRequest{Call: call, Args: args, Client: mcpClient, Yes: cmdYes, Via: mcpVia()})
	answer, err := agentCallService(string(request))
	if err != nil {
		return mcpToolResult(err.Error(), true)
	}
	return mcpToolResult(agentAnswerText(answer))
}

// mcpVia is how this MCP server's calls reach the service (agent_access.go).
func mcpVia() string {
	if cmdOrdered {
		return viaOrdered
	}
	return viaDirect
}

// agentAnswerText is the text of an agent call's answer for the AI, and whether it is an error.
func agentAnswerText(answer string) (string, bool) {
	var parsed struct {
		Error  string          `json:"error"`
		Result json.RawMessage `json:"result"`
	}
	if json.Unmarshal([]byte(answer), &parsed) != nil {
		return answer, true
	}
	if parsed.Error != "" {
		return parsed.Error, true
	}
	return string(parsed.Result), false
}

func mcpToolResult(text string, isError bool) map[string]any {
	return map[string]any{"content": []map[string]any{{"type": "text", "text": text}}, "isError": isError}
}

// mcpProposingTools are the tools that make a proposal; each takes a headline for it.
var mcpProposingTools = []string{"bib_propose", "bib_propose_pdf", "bib_propose_email", "bib_propose_contributor", "bib_propose_relation", "bib_propose_alias", "bib_add_entry", "bib_propose_merge", "bib_propose_table_rows"}

// init gives each proposing tool its headline: a few words, that the person sees in the
// Dialogue tab and the outcome message names the proposal by.
func init() {
	for _, name := range mcpProposingTools {
		for _, t := range mcpTools {
			if t.Name != name {
				continue
			}
			props, _ := t.InputSchema["properties"].(map[string]any)
			if props == nil {
				panic("tool without properties: " + name)
			}
			props["headline"] = map[string]any{"type": "string", "description": `a few words naming the proposal, e.g. "merge Boehm's names"`}
		}
	}
}
