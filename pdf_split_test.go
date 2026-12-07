package main

import (
	"encoding/csv"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

func TestSplitPrintedAndWords(t *testing.T) {
	for in, want := range map[string][2]int{"3--7": {3, 7}, "12-18": {12, 18}, "328": {328, 328}} {
		a, b, ok := splitPrinted(in)
		if !ok || a != want[0] || b != want[1] {
			t.Errorf("splitPrinted(%q) = %d, %d, %v", in, a, b, ok)
		}
	}
	if _, _, ok := splitPrinted("e12"); ok {
		t.Errorf("splitPrinted(e12) should fail")
	}
	if got := strings.Join(splitWords(`{\"U}ber {D}igital Twins: {\'E}t\'e`), " "); got != "uber digital twins ete" {
		t.Errorf("splitWords = %q", got)
	}
	if n := splitSurnames("Proper, Henderik A. and others and Jan van Dijk"); !n["proper"] || !n["dijk"] || n["others"] {
		t.Errorf("splitSurnames = %v", n)
	}
}

func TestSplitPlace(t *testing.T) {
	page := func(head, body string) string { return head + "\n" + body + "\n" }
	pages := []string{
		page("Front matter", "Contents . . . . . . 1\nA . . . . . . 3\nB . . . . . . 5"),
		page("Digital Twins of Organisations", "Henderik Proper\nAbstract. ..."),
		page("2 H. Proper", "Digital Twins of Organisations continue"),
		page("Conceptual Models Revisited Today", "Jan Dijk and Ann Lee\nAbstract."),
		page("4 J. Dijk and A. Lee", "text"),
		page("Conceptual Models Revisited Today 5", "text"),
	}
	children := []TSplitChild{
		{Key: "a", Title: "Digital Twins of Organisations", Author: "Proper, Henderik", Pages: "1--2"},
		{Key: "b", Title: "Conceptual Models Revisited Today", Author: "Dijk, Jan and Lee, Ann", Pages: "3--5"},
		{Key: "c", Title: "Not in this Volume at All", Author: "Nobody, Some", Pages: "6--7"},
	}
	splitPlace(children, pages)
	if children[0].First != 2 || children[0].Last != 3 {
		t.Errorf("a: %+v", children[0])
	}
	if children[1].First != 4 || children[1].Last != 6 {
		t.Errorf("b: %+v", children[1])
	}
	if children[2].First != 0 || children[2].Why == "" {
		t.Errorf("c: %+v", children[2])
	}
}

// TestSplitMatchesScript compares the finder with the script's run of 2026-12-06 on
// the real volumes (only on a machine with them: BIBDB_SPLIT_CHECK=1).
func TestSplitMatchesScript(t *testing.T) {
	if os.Getenv("BIBDB_SPLIT_CHECK") == "" {
		t.Skip("BIBDB_SPLIT_CHECK not set")
	}
	home, _ := os.UserHomeDir()
	dir := filepath.Join(home, "BiBTeX.LocalDB", "pdf_split")
	files := filepath.Join(home, "BiBTeX", "ErikProper.files")
	f, err := os.Open(filepath.Join(dir, "children.csv"))
	if err != nil {
		t.Skip(err)
	}
	records, _ := csv.NewReader(f).ReadAll()
	f.Close()
	byParent := map[string][]TSplitChild{}
	var order []string
	for _, r := range records[1:] {
		if _, seen := byParent[r[1]]; !seen {
			order = append(order, r[1])
		}
		byParent[r[1]] = append(byParent[r[1]], TSplitChild{Key: r[0], Pages: r[2], Title: r[3], Author: r[4]})
	}
	var data []byte
	for _, name := range []string{"run.txt", "run-EP-2024-05-25-14-14-43.txt", "run-EP-2024-07-18-12-14-01.txt"} {
		part, _ := os.ReadFile(filepath.Join(dir, name))
		data = append(data, part...)
	}
	want := map[string]string{}
	for _, m := range regexp.MustCompile(`(?m)^cut (\S+)\.pdf: PDF pages (\d+-\d+) of`).FindAllStringSubmatch(string(data), -1) {
		want[m[1]] = m[2]
	}
	same, differ, parents := 0, 0, 0
	for _, parent := range order {
		if parents >= 60 {
			break
		}
		pages, err := pdfPageTexts(filepath.Join(files, parent+".pdf"))
		if err != nil {
			continue
		}
		parents++
		children := byParent[parent]
		splitPlace(children, pages)
		for _, c := range children {
			got := ""
			if c.First > 0 {
				got = strconv.Itoa(c.First) + "-" + strconv.Itoa(c.Last)
			}
			if want[c.Key] == "" && got != "" {
				continue // left open by the script; the volume's PDF may have been replaced since
			}
			if got == want[c.Key] {
				same++
			} else {
				differ++
				t.Logf("%s (%s): Go %q, script %q (%s)", c.Key, parent, got, want[c.Key], c.Why)
			}
		}
	}
	t.Logf("%d parents: %d the same, %d differ", parents, same, differ)
	if differ > 0 {
		t.Fail()
	}
}
