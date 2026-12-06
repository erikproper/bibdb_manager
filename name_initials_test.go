package main

import "testing"

func TestNameInitials(t *testing.T) {
	for _, c := range [][2]string{
		{`Proper, Henderik A.`, `Proper, H. A.`},
		{`Henderik Alex Proper`, `H. A. Proper`},
		{`Ludwig van Beethoven`, `L. van Beethoven`},
		{`van der Aalst, Wil M. P.`, `van der Aalst, W. M. P.`},
		{`ter Hofstede, Arthur H. M.`, `ter Hofstede, A. H. M.`},
		{`Jean-Pierre Dupont`, `J.-P. Dupont`},
		{`Dupont, Jean-Pierre`, `Dupont, J.-P.`},
		{`{\"O}rjan Svensson`, `{\"O}. Svensson`},
		{`Svensson, {\"O}rjan`, `Svensson, {\"O}.`},
		{`{Complex Names} {Of different forms}`, `{Complex Names} {Of different forms}`},
		{`{World Health Organization}`, `{World Health Organization}`},
		{`King, Jr, Martin Luther`, `King, Jr, M. L.`},
		{`Silva Mercado, Jonathan and Ma, Qin and others`, `Silva Mercado, J. and Ma, Q. and others`},
		{`Proper, Henderik~A. and Guizzardi, Giancarlo`, `Proper, H.~A. and Guizzardi, G.`},
		{`Eikebrokk, Tom Roar AND Olsen, Dag H.`, `Eikebrokk, T. R. AND Olsen, D. H.`},
		{`Brandon and Sons, {Firm}`, `Brandon and Sons, {Firm}`},
		{`{Brandon and Sons}`, `{Brandon and Sons}`},
		{`El{\c c}i, Atilla`, `El{\c c}i, A.`},
		{`Singh Gaur, Manoj`, `Singh Gaur, M.`},
		{`Th. Weide`, `Th. Weide`},
		{`de Vries, Marne`, `de Vries, M.`},
		{`Charles Louis Xavier Joseph de la Vall{\'e}e Poussin`, `C. L. X. J. de la Vall{\'e}e Poussin`},
		{`{\'E}mile Zola`, `{\'E}. Zola`},
		{`Émile Zola`, `É. Zola`},
		{`Mosser, S{\'e}bastien`, `Mosser, S.`},
		{`Bernab{\'e}, C{\'e}sar H.`, `Bernab{\'e}, C. H.`},
		{`Can, Anne T. van`, `Can, A. T. van`},
		{`Lee, Hao-Ping (Hank)`, `Lee, H.-P. H.`},
	} {
		if got := nameInitials(c[0]); got != c[1] {
			t.Errorf("%s: got %q, want %q", c[0], got, c[1])
		}
	}
}
