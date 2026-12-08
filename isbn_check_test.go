package main

import "testing"

// TestISBNCheckDigit: the form alone is not enough; the check digit must be right.
func TestISBNCheckDigit(t *testing.T) {
	for isbn, want := range map[string]bool{
		"0761927026":        true,
		"0-7619-2702-6":     true,
		"9780761927020":     true,
		"978-0-7619-2702-0": true,
		"080442957X":        true,
		"9014961587":        false, // Biber's complaint (decaluwe2003learningtochange)
		"9780761927021":     false,
		"07619270":          false,
		"0761927X26":        false,
	} {
		if got := IsValidISBN(isbn); got != want {
			t.Errorf("%s: %v, want %v", isbn, got, want)
		}
	}
	if got := NormaliseISBNValue(nil, "ISBN 9014961587, 0-7619-2702-6"); got != "0-7619-2702-6" {
		t.Errorf("normalise: %q", got)
	}
}
