// Tests of TeX's accents and letters as text (bibtex_library_render.go).

package main

import "testing"

func TestTeXAccents(t *testing.T) {
	for in, want := range map[string]string{
		`Uluda{\u{g}}, {\"O}mer`:           "Uludağ, Ömer",
		`R{\k{e}}biasz`:                    "Rębiasz",
		`Sz{\H{u}}cs`:                      "Szűcs",
		`{\.Z}abi{\'n}ski`:                 "Żabiński",
		`{\v{R}}epa and {\v S}krjanc`:      "Řepa and Škrjanc",
		`S{\u{a}}c{\u{a}}rea`:              "Săcărea",
		`M\"uller, Gu\'edria, I\~nesta`:    "Müller, Guédria, Iñesta",
		`Garc{\'{\i}}a, Garc{\'\i}a`:       "García, García",
		`Garc\'{\i}a, Garc{\'i}a, {\`:      `García, García, \`,
		`{\TH}{\'o}r{\dh}arson`:            "Þórðarson",
		`{\DJ}urkovi{\'c}, H{\"o}r{\dj}ur`: "Đurković, Hörđur",
		`Stra{\ss}e, {\O}rsted, {\L}ukasz`: "Straße, Ørsted, Łukasz",
		`J\=anis, {\=a}, {\r{A}}`:          "Jānis, ā, Å",
		`Quang \"Neo\" Bui`:                `Quang \"Neo\" Bui`, // quotes, no accents
		`\textit{x} \omega`:                `x \omega`,
		`{\relax et al.}`:                  "et al.",
		`plain~text`:                       "plain text",
	} {
		if got := texToText(in); got != want {
			t.Errorf("%s: %q, want %q", in, got, want)
		}
	}
	if got := foldText(`Uluda{\u{g}}`); got != "uludag" {
		t.Errorf("searched as %q", got)
	}
}
