package main

import "testing"

func TestFindAccessedDate(t *testing.T) {
	for in, want := range map[string]string{
		"Last visited 5-Jul-2025":                   "2025-07-05",
		"Accessed: 2024-1-22":                       "2024-01-22",
		"Accessed 2021-Nov-21":                      "2021-11-21",
		"URL last accessed on 18 september 2012":    "2012-09-18",
		"Accessed on February 1st, 2023":            "2023-02-01",
		"Video, 3/4 hour, Accessed 2020-Aug-31":     "2020-08-31",
		"[Accessed: 2023-01-15]":                    "2023-01-15",
		"Last accessed 14 June 2013":                "2013-06-14",
		"Accessed February 24, 2025":                "2025-02-24",
		"abgerufen am 03.04.2019":                   "2019-04-03",
		"Accessed January 2026":                     "", // no day: left as it is
		"Visited by 200 people in 2020-01-01 terms": "",
	} {
		_, _, got := findAccessedDate(in)
		if got != want {
			t.Errorf("findAccessedDate(%q) = %q, want %q", in, got, want)
		}
	}
}
