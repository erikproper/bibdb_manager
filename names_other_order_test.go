package main

import "testing"

func TestSameNamesOtherOrder(t *testing.T) {
	l := &TBibTeXLibrary{}
	cases := []struct {
		cur, chal []string
		want      bool
	}{
		{[]string{"Bednar, Peter M.", "Frank, Ulrich", "Kautz, Karlheinz"}, []string{"Frank, U.", "Kautz, K.", "Bednar, P. M."}, true},
		{[]string{"Bednar, Peter M.", "Frank, Ulrich"}, []string{"Bednar, P. M.", "Frank, U."}, false},        // same order
		{[]string{"Bednar, Peter M.", "Frank, Ulrich"}, []string{"Frank, Ulrich", "Kautz, Karlheinz"}, false}, // another person
		{[]string{"Smith, John", "Jones, Ann"}, []string{"Jones, Ann", "Smith, Jane"}, false},                 // Jane is not John
		{[]string{"Smith, John"}, []string{"Smith, J."}, false},
	}
	for _, c := range cases {
		if got := l.sameNamesOtherOrder(c.cur, c.chal); got != c.want {
			t.Errorf("sameNamesOtherOrder(%v, %v) = %v, want %v", c.cur, c.chal, got, c.want)
		}
	}
}
