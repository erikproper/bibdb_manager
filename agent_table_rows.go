/*
 *
 * Module:    bibdb_manager
 * Component:
 * - service
 *   - agent_table_rows
 *
 * Table rows proposed by an agent (Erik, 2026-12-03: an AI can extend Locations in titles
 * and Title abbreviations from a paper's .bbl file). Two agent calls, for the tables in
 * agentTables only:
 * - "table" (MCP tool bib_table): a table's rows, filtered by words;
 * - "propose_table_rows" (bib_propose_table_rows): rows to add, or a new value for a row
 *   there (by its key): a proposal like any other (Dialogue tab, or at once with -yes).
 *   Applying runs -table_edit (add_rows for new rows, update for changed ones), as an edit
 *   in the Tables tab does.
 *
 * In a proposal row: field is the row's key column values (joined by " | "), old its value
 * now ("" for a new row), new the proposed value (the other columns, joined by " | "; for
 * a table of one column, the key itself).
 *
 * Creator: Henderik A. Proper (e.proper@acm.org), Luxembourg, in collaboration with Claude.ai
 *
 * Version of: 03.12.2026
 *
 */

package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"
)

// agentTables are the tables an agent may read and propose rows for.
var agentTables = []string{"booktitle_country_names", "country_names", "ignore_titles", "shorten_mappings",
	"state_names", "title_abbreviations", "title_locations"}

const agentTableLimitDefault = 200

// TProposalTable is what makes a proposal one of table rows.
type TProposalTable struct {
	Table string `json:"table"`
	Title string `json:"title"`
}

const tableColumnSeparator = " | "

// agentTable is an agent table by name.
func agentTable(name string) (TWebTable, error) {
	for _, n := range agentTables {
		if n == name {
			return webTables[n], nil
		}
	}
	return TWebTable{}, fmt.Errorf("table: give one of %s", strings.Join(agentTables, ", "))
}

// tableValueColumns are t's columns that are not its keys.
func tableValueColumns(t TWebTable) []string {
	isKey := map[string]bool{}
	for _, k := range t.Keys {
		isKey[k] = true
	}
	var out []string
	for _, c := range t.Columns {
		if !isKey[c] {
			out = append(out, c)
		}
	}
	return out
}

// tableRowNow is the row of t with these key values ("" values, false: none).
func tableRowNow(ro *sql.DB, t TWebTable, keys []string) (map[string]string, bool) {
	where := make([]string, len(t.Keys))
	args := make([]any, len(t.Keys))
	for i, k := range t.Keys {
		where[i], args[i] = k+" = ?", keys[i]
	}
	cols := t.Columns
	vals := make([]sql.NullString, len(cols))
	ptrs := make([]any, len(cols))
	for i := range vals {
		ptrs[i] = &vals[i]
	}
	if ro.QueryRow(`SELECT `+strings.Join(cols, ", ")+` FROM `+t.Name+` WHERE `+strings.Join(where, " AND "), args...).Scan(ptrs...) != nil {
		return nil, false
	}
	row := map[string]string{}
	for i, c := range cols {
		row[c] = vals[i].String
	}
	return row, true
}

func joinColumns(row map[string]string, cols []string) string {
	vals := make([]string, len(cols))
	for i, c := range cols {
		vals[i] = row[c]
	}
	return strings.Join(vals, tableColumnSeparator)
}

func agentTableRows(_ *TService, ro *sql.DB, a TAgentArgs) (any, error) {
	t, err := agentTable(a.Table)
	if err != nil {
		return nil, err
	}
	limit := a.Limit
	if limit <= 0 {
		limit = agentTableLimitDefault
	}
	rows, err := ro.Query(`SELECT ` + strings.Join(t.Columns, ", ") + ` FROM ` + t.Name + ` ORDER BY ` + strings.Join(t.Keys, ", "))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	words := strings.Fields(strings.ToLower(a.Query))
	out := []map[string]string{}
	total := 0
	for rows.Next() {
		vals := make([]sql.NullString, len(t.Columns))
		ptrs := make([]any, len(vals))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if rows.Scan(ptrs...) != nil {
			continue
		}
		row := map[string]string{}
		hay := ""
		for i, c := range t.Columns {
			row[c] = vals[i].String
			hay += " " + strings.ToLower(vals[i].String)
		}
		match := true
		for _, w := range words {
			if !strings.Contains(hay, w) {
				match = false
				break
			}
		}
		if !match {
			continue
		}
		if total++; len(out) < limit {
			out = append(out, row)
		}
	}
	return map[string]any{"table": t.Name, "title": t.Title, "help": t.Help, "columns": t.Columns, "keys": t.Keys,
		"rows": out, "total": total}, nil
}

func agentProposeTableRows(s *TService, ro *sql.DB, a TAgentArgs) (any, error) {
	t, err := agentTable(a.Table)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(a.Reason) == "" {
		return nil, fmt.Errorf("propose_table_rows: give a reason")
	}
	if len(a.Rows) == 0 {
		return nil, fmt.Errorf("propose_table_rows: give rows, each with the columns %s", strings.Join(t.Columns, ", "))
	}
	values := tableValueColumns(t)
	p := &TProposal{Client: a.client, Reason: strings.TrimSpace(a.Reason), Evidence: strings.TrimSpace(a.Evidence),
		State: proposalOpen, Table: &TProposalTable{Table: t.Name, Title: t.Title}}
	for _, r := range a.Rows {
		for c, v := range r {
			r[c] = strings.TrimSpace(v)
		}
		keys := make([]string, len(t.Keys))
		for i, k := range t.Keys {
			keys[i] = r[k]
		}
		row := TProposalRow{Asked: t.Title, Field: strings.Join(keys, tableColumnSeparator)}
		if len(values) == 0 {
			row.New = row.Field
		} else {
			row.New = joinColumns(r, values)
		}
		for _, c := range t.Columns {
			if r[c] == "" {
				row.Problems = append(row.Problems, c+" is empty")
			}
		}
		if t.Name == "title_locations" && strings.Contains(row.New, ",") {
			row.Problems = append(row.Problems, "a location here is one part of a booktitle, between its commas: it has no comma (propose its parts as rows of their own)")
		}
		if now, there := tableRowNow(ro, t, keys); there {
			if len(values) == 0 || joinColumns(now, values) == row.New {
				row.Problems = append(row.Problems, "in the table already")
			} else {
				row.Old = joinColumns(now, values)
			}
		}
		p.Rows = append(p.Rows, row)
	}
	out := storeProposal(p)
	answer := map[string]any{"proposal": out,
		"message": "Proposed: the person reviews the rows in the web UI's Dialogue tab. Ask bib_proposal (or bib_wait) for its outcome."}
	if s != nil && s.web != nil {
		answer["review"] = s.web.URL() + "#dialogue"
		if a.yes {
			answer["message"] = proposalApplyAtOnce(s, out)
		}
	}
	return answer, nil
}

// tableProposalRow is the table row a proposal row stands for, with value as its
// proposed value.
func tableProposalRow(t TWebTable, row TProposalRow, value string) map[string]string {
	out := map[string]string{}
	values := tableValueColumns(t)
	if len(values) == 0 {
		out[t.Keys[0]] = value // the one column
		return out
	}
	keys := strings.Split(row.Field, tableColumnSeparator)
	for i, k := range t.Keys {
		if i < len(keys) {
			out[k] = keys[i]
		}
	}
	vals := strings.SplitN(value, tableColumnSeparator, len(values))
	for i, c := range values {
		if i < len(vals) {
			out[c] = strings.TrimSpace(vals[i])
		}
	}
	return out
}

// tableRowsThere tells, per row, whether the table holds it as proposed.
func tableRowsThere(t TWebTable, rows []map[string]string) []bool {
	there := make([]bool, len(rows))
	ro, err := openReadOnly()
	if err != nil {
		return there
	}
	defer ro.Close()
	for i, r := range rows {
		keys := make([]string, len(t.Keys))
		for j, k := range t.Keys {
			keys[j] = r[k]
		}
		if now, ok := tableRowNow(ro, t, keys); ok {
			there[i] = joinColumns(now, t.Columns) == joinColumns(r, t.Columns)
		}
	}
	return there
}

// tableSave makes the save that applies a table proposal's chosen rows (p.Rows[chosenAt],
// their values in chosen).
func tableSave(p *TProposal, chosen []TProposalRow, chosenAt []int) *TWebSave {
	t := webTables[p.Table.Table]
	var adds []map[string]string
	var cmds [][]string
	rows := make([]map[string]string, len(chosen))
	for n, row := range chosen {
		rows[n] = tableProposalRow(t, row, row.Value)
		if row.Old == "" {
			adds = append(adds, rows[n])
			continue
		}
		old := tableProposalRow(t, row, row.Old)
		data, _ := json.Marshal(TTableEdit{Op: "update", Row: rows[n], Old: old})
		cmds = append(cmds, []string{"-table_edit", t.Name, string(data)})
	}
	if len(adds) > 0 {
		data, _ := json.Marshal(TTableEdit{Op: "add_rows", Rows: adds})
		cmds = append([][]string{{"-table_edit", t.Name, string(data)}}, cmds...)
	}
	cwd, _ := os.Getwd()
	v := &TWebSave{cmds: cmds, dir: cwd, out: &collectSink{}, from: clientSource(p.Client) + ", proposal " + p.ID}
	v.outcome = func(codes []int) (bool, string) {
		there := tableRowsThere(t, rows)
		proposalsMu.Lock()
		defer proposalsMu.Unlock()
		p.Decided = time.Now()
		for i := range p.Rows {
			p.Rows[i].Decision = "rejected"
		}
		applied := 0
		for n, i := range chosenAt {
			row := &p.Rows[i]
			row.Decision, row.Value = "accepted", chosen[n].Value
			if there[n] {
				row.Outcome, row.Stored = "applied", row.Value
				applied++
			} else {
				row.Outcome = "not applied"
			}
		}
		if applied == len(chosen) {
			p.State = proposalApplied
			p.Message = fmt.Sprintf("Applied: %d row%s in %s.", applied, map[bool]string{true: "", false: "s"}[applied == 1], t.Title)
		} else {
			p.State = proposalFailed
			p.Message = fmt.Sprintf("Applied %d of %d rows: see the task's report in the Activity tab.", applied, len(chosen))
		}
		saveProposals()
		return applied == len(chosen), p.Message
	}
	return v
}

// tableProposalFoundApplied tells whether every row without problems is in the table as
// proposed (the service stopped while applying).
func tableProposalFoundApplied(p *TProposal) bool {
	t, ok := webTables[p.Table.Table]
	if !ok {
		return false
	}
	var rows []map[string]string
	var at []int
	for i, r := range p.Rows {
		if len(r.Problems) == 0 {
			rows, at = append(rows, tableProposalRow(t, r, r.New)), append(at, i)
		}
	}
	if len(rows) == 0 {
		return false
	}
	for _, ok := range tableRowsThere(t, rows) {
		if !ok {
			return false
		}
	}
	for _, i := range at {
		p.Rows[i].Decision, p.Rows[i].Value, p.Rows[i].Stored, p.Rows[i].Outcome = "accepted", p.Rows[i].New, p.Rows[i].New, "applied"
	}
	return true
}
