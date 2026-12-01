package main

import "testing"

func TestSyncLangID(t *testing.T) {
	saved := defaultLangID
	defer func() { defaultLangID = saved }()
	defaultLangID = "english"
	for _, c := range []struct {
		defaults []string
		value    string
		want     string
	}{
		{[]string{"english"}, "", ""},
		{[]string{"english"}, "en", ""},
		{[]string{"english"}, "English", ""},
		{[]string{"english"}, "dutch", "dutch"},
		{[]string{"english", "dutch"}, "nl", ""},
		{[]string{"dutch"}, "", "english"},
		{[]string{"dutch"}, "ger", "german"},
		{nil, "en", "en"}, // no defaults: as stored
	} {
		if got := syncLangID(c.defaults, c.value); got != c.want {
			t.Errorf("syncLangID(%v, %q) = %q, want %q", c.defaults, c.value, got, c.want)
		}
	}
	if got := NormaliseLanguageID(nil, "EN"); got != "" {
		t.Errorf("NormaliseLanguageID(EN) = %q, want \"\"", got)
	}
	if got := NormaliseLanguageID(nil, "Dut"); got != "dutch" {
		t.Errorf("NormaliseLanguageID(Dut) = %q, want dutch", got)
	}
}
