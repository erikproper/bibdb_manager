package main

import "testing"

func TestVonInFront(t *testing.T) {
	for _, c := range [][2]string{
		{`Souza, Rodrigo Santos de`, `de Souza, Rodrigo Santos`},
		{`Ven, Rick van de`, `van de Ven, Rick`},
		{`Broek, J. van den`, `van den Broek, J.`},
		{`Can, Ashley T. van`, `van Can, Ashley T.`},
		{`Costa, J{\'e}ssica Cristina Teixeira da`, `da Costa, J{\'e}ssica Cristina Teixeira`},
		{`Mohrenfels, Hannah Winkler von`, `von Mohrenfels, Hannah Winkler`},
		{`King, Jr, Martin van`, `van King, Jr, Martin`},
		{`Proper, Henderik A.`, ``},
		{`van der Aalst, Wil M. P.`, ``},
		{`Souza, de`, ``},
		{`Henderik Proper`, ``},
		{`Li, Wei bin`, ``},
	} {
		if got := vonInFront(c[0]); got != c[1] {
			t.Errorf("%s: got %q, want %q", c[0], got, c[1])
		}
	}
}
