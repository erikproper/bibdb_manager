package main

import "testing"

func TestTexToZoteroRich(t *testing.T) {
	for in, want := range map[string]string{
		`Hello: {W}orld`:                   `Hello: <span class="nocase">W</span>orld`,
		`On {NIAM} and Sch{\"o}n`:          `On <span class="nocase">NIAM</span> and Schön`,
		`The \emph{very} best -- {a} test`: `The <i>very</i> best – a test`,
		`Business \& {IS} Engineering`:     `Business & <span class="nocase">IS</span> Engineering`,
		`{KQML} -- {A} Language`:           `<span class="nocase">KQML</span> – <span class="nocase">A</span> Language`,
		`Plain title`:                      `Plain title`,
	} {
		if got := texToZoteroRich(in); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}

func TestTextNames(t *testing.T) {
	for in, want := range map[string]string{
		`{IEEE} and Sch{\"o}n, Anna`:                  `{IEEE} and Schön, Anna`,
		`Proper, Henderik A. and {Bruza}, Peter`:      `Proper, Henderik A. and Bruza, Peter`,
		`{Research and Development Unit} and Doe, J.`: `{Research and Development Unit} and Doe, J.`,
	} {
		if got := textNames(in); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}
