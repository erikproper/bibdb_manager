package main

import "testing"

func TestShortLinks(t *testing.T) {
	if !isShortLink("https://tinyurl.com/y4ena42c") || !isShortLink("http://www.bit.ly/x") || isShortLink("https://bregroup.com/store/x") {
		t.Error("isShortLink")
	}
	if !sameURL("http://a.nl/x/", "https://a.nl/x") || sameURL("http://https//a.nl/x", "https://a.nl/x") {
		t.Error("sameURL")
	}
}

func TestSameURLEscapedPercent(t *testing.T) {
	if !sameURL(`http://a.at/K4-Perspectives\%20on`, "http://a.at/K4-Perspectives%20on") {
		t.Error("a LaTeX-escaped % is the same URL")
	}
}
