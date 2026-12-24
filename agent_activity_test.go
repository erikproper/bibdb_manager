package main

import "testing"

// TestClientLabel: a plugin's program as its client is the plugin, not an agent.
func TestClientLabel(t *testing.T) {
	saved := plugins
	t.Cleanup(func() { plugins = saved })
	plugins = []TPlugin{{Name: "Zotero", Program: "~/go/bin/zotero_sync"}}
	for client, want := range map[string]string{"zotero_sync": "plugin Zotero", "zotero_sync 0.20": "plugin Zotero", "claude-code-bibmanager-dev": "agent: Claude Code (bibmanager-dev)"} {
		if got := clientSource(client); got != want {
			t.Errorf("%s: %q, want %q", client, got, want)
		}
	}
}
