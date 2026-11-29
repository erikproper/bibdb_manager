package main

import "testing"

// A task is named in words, not by its option (Erik, 2026-11-29: "-push").
func TestJobTitle(t *testing.T) {
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"-push"}, "Push"},
		{[]string{"-base", "x", "-merge_entries", "-keep_target", "A", "B"}, "Merge entries: -keep_target A B"},
		{nil, "Check"},
		{[]string{"-pdf_check_from_start", "-check_pdfs"}, "Check PDFs from the start"},
		{[]string{"-fix_entries", "K"}, "Check entry: K"},
		{[]string{"-set_field", "K", "author", "X"}, "Set field: K author X"},
	} {
		if got := jobTitle(c.args); got != c.want {
			t.Errorf("jobTitle(%q) = %q, want %q", c.args, got, c.want)
		}
	}
}
