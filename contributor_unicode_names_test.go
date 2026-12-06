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
