package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestMCPHandshake: initialize, tools/list and an unknown method, without a service.
func TestMCPHandshake(t *testing.T) {
	in := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26"}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"nope"}`,
	}, "\n")
	var out bytes.Buffer
	serveMCP(strings.NewReader(in), &out)
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 3 {
		t.Fatalf("want 3 answers (no answer to a notification), got %d: %s", len(lines), out.String())
	}
	var init struct {
		Result struct {
			ProtocolVersion string `json:"protocolVersion"`
		} `json:"result"`
	}
	json.Unmarshal([]byte(lines[0]), &init) //nolint:errcheck
	if init.Result.ProtocolVersion != "2025-03-26" {
		t.Errorf("protocol version: %s", lines[0])
	}
	var list struct {
		Result struct {
			Tools []TMCPTool `json:"tools"`
		} `json:"result"`
	}
	json.Unmarshal([]byte(lines[1]), &list) //nolint:errcheck
	if len(list.Result.Tools) != len(agentCalls)-len(agentNotTools) {
		t.Errorf("tools: %d, calls: %d, of which no tool: %d", len(list.Result.Tools), len(agentCalls), len(agentNotTools))
	}
	for call := range agentNotTools {
		if r := mcpCallTool("bib_"+call, nil); r["isError"] != true {
			t.Errorf("bib_%s is an MCP tool: %v", call, r)
		}
	}
	for _, tool := range list.Result.Tools {
		if _, ok := agentCalls[strings.TrimPrefix(tool.Name, "bib_")]; !ok {
			t.Errorf("tool %s has no call", tool.Name)
		}
	}
	if !strings.Contains(lines[2], `"code":-32601`) {
		t.Errorf("unknown method: %s", lines[2])
	}
}

// TestAgentReadKeys: local;global[;alias] lines, bare global keys, comments.
func TestAgentReadKeys(t *testing.T) {
	path := filepath.Join(t.TempDir(), "references.keys")
	os.WriteFile(path, []byte("Yan2009;EP-1;yan2009x\n% a comment\nEP-2\nZha05;EP-3\n"), 0o644) //nolint:errcheck
	locals, global := agentReadKeys(path)
	if strings.Join(locals, ",") != "Yan2009,EP-2,Zha05" || global["Yan2009"] != "EP-1" || global["EP-2"] != "EP-2" || global["Zha05"] != "EP-3" {
		t.Errorf("locals %v, global %v", locals, global)
	}
}
