package main

import "testing"

func TestNormaliseDOIValue(t *testing.T) {
	for in, want := range map[string]string{
		"10.1016/j. jnca.2014.01.014":           "10.1016/j.jnca.2014.01.014",
		"10.1023/A%3A1009604118404":             "10.1023/A:1009604118404",
		"https://doi.org/10.1007/978-3-540-1":   "10.1007/978-3-540-1",
		"10.5555/133549.133574":                 "",
		"10.1109/RCIS.2010.5507402":             "10.1109/RCIS.2010.5507402",
		"10.1046/j.1365-2869.2002.00283.x/full": "10.1046/j.1365-2869.2002.00283.x",
		"10.1177/1077800405284363.":             "10.1177/1077800405284363",
	} {
		if got := NormaliseDOIValue(nil, in); got != want {
			t.Errorf("NormaliseDOIValue(%q) = %q, want %q", in, got, want)
		}
	}
	if got := NormaliseURLValue(nil, "https://doi.org/10.1007/978-3-662-45708-5%5C_14"); got != "https://doi.org/10.1007/978-3-662-45708-5_14" {
		t.Errorf("NormaliseURLValue: %q", got)
	}
}

func TestDoubledURLScheme(t *testing.T) {
	in := "http://https://www.houseofrepresentatives.nl/sites/default/files/x.pdf"
	want := "https://www.houseofrepresentatives.nl/sites/default/files/x.pdf"
	if got := NormaliseURLOriginalValue(nil, in); got != want {
		t.Errorf("NormaliseURLOriginalValue: %q", got)
	}
	if got := NormaliseURLValue(nil, in); got != want {
		t.Errorf("NormaliseURLValue: %q", got)
	}
}
