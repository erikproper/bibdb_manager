package main

import "testing"

// Names stored "Last, First" (step 23): BibTeX's own reading of "First von Last".
func TestBibTeXLastFirst(t *testing.T) {
	for in, want := range map[string]string{
		"Kohei Arai":                           "Arai, Kohei",
		"Henderik A. Proper":                   "Proper, Henderik A.",
		"Ludwig van Beethoven":                 "van Beethoven, Ludwig",
		"Jean de La Fontaine":                  "de La Fontaine, Jean",
		"Ruud W. van der Pol":                  "van der Pol, Ruud W.",
		"Valter de Assis Moreno Jr.":           "de Assis Moreno, Jr., Valter",
		"Fran{\\c c}ois Rameau":                "Rameau, Fran{\\c c}ois",
		"Ayse K{\\\"u}{\\c c}{\\\"u}kyilmaz":   "K{\\\"u}{\\c c}{\\\"u}kyilmaz, Ayse",
		"Guilherme Concei{\\c c}{\\~a}o Rocha": "Rocha, Guilherme Concei{\\c c}{\\~a}o",
		"Jan {van Dijk}":                       "{van Dijk}, Jan",
		"Proper, Henderik A.":                  "",
		"Rajni":                                "",
		"{Standish Group}":                     "",
		"Hui Yang 0001":                        "",
		"others":                               "",
	} {
		if got := bibtexLastFirst(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

// clip_contributors (follow mode): more than max(2, n) names become the first max(2, n)-1
// and "others".
func TestClipContributors(t *testing.T) {
	four := "A, a and B, b and C, c and D, d"
	for _, c := range []struct {
		in   string
		n    int
		want string
	}{
		{four, 1, "A, a and others"},
		{four, 2, "A, a and others"},
		{four, 3, "A, a and B, b and others"},
		{four, 4, four},
		{four, 9, four},
		{"A, a and B, b", 2, "A, a and B, b"},
		{"A, a and B, b and others", 2, "A, a and B, b and others"},
		{"A, a and B, b and C, c and others", 2, "A, a and others"},
	} {
		if got := clipContributors(c.in, c.n); got != c.want {
			t.Errorf("%q, %d: %q, want %q", c.in, c.n, got, c.want)
		}
	}
}
