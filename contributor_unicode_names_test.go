package main

import "testing"

func TestUnicodeCommands(t *testing.T) {
	saved := normaliseUnicodeMap
	defer func() { normaliseUnicodeMap = saved }()
	normaliseUnicodeMap = map[rune]string{322: `{\l}`, 346: `{\'S}`}
	if got := mapUnicodeCommands(`\unicode{346}wi\unicode{261}tek, Mieczys\unicode{322}aw`); got != `{\'S}wi\unicode{261}tek, Mieczys{\l}aw` {
		t.Errorf("mapUnicodeCommands: %q", got)
	}
	if got := texToText(`Sturm, \unicode{1488}\unicode{x5E8}`); got != "Sturm, אר" {
		t.Errorf("texToText: %q", got)
	}
	if got := texToHTML(`a \unicode{60} b`); got != "a &lt; b" {
		t.Errorf("texToHTML: %q", got)
	}
}

func TestCanonicalAccents(t *testing.T) {
	for in, want := range map[string]string{
		`{\'S}wi{\k a}tek, Jerzy`:  `{\'S}wi{\k{a}}tek, Jerzy`,
		`{\'S}wi{\k{a}}tek, Jerzy`: `{\'S}wi{\k{a}}tek, Jerzy`,
		`Fran{\c c}ois`:            `Fran{\c{c}}ois`,
		`Dvo{\v{r}}{\'{a}}k`:       `Dvo{\v{r}}{\'a}k`,
		`B\u{a}dic\u{a}`:           `B\u{a}dic\u{a}`,
		`{\"u}ber {\o}`:            `{\"u}ber {\o}`,
		`\cc x`:                    `\cc x`,
		`plain`:                    `plain`,
		`Gan{\\c c}arski`:          `Gan{\c{c}}arski`,
		`C{\\'e}sar`:               `C{\'e}sar`,
		`Bari{\\v s}i{\\'c}`:       `Bari{\v{s}}i{\'c}`,
	} {
		if got := canonicalAccents(in); got != want {
			t.Errorf("canonicalAccents(%q) = %q, want %q", in, got, want)
		}
	}
}
