package main

// The publication state of an entry that is not out yet (Erik, 2026-12-23): biblatex's
// pubstate, so the field is already what the biblatex work will use. Its values here:
// submitted (under review), forthcoming (to appear), inpress, inpreparation, prepublished;
// empty: published. Kept in the library, never written to a bib file (a forthcoming or
// inpress entry can say "To appear" in its note: to_appear_as_note). Since v30.440 it
// replaces toappear, which held the date an entry became "to appear".
//
// When it got its state is entry metadata (pubstate_since: "<state> <date>"), set by the
// check when the state changes: after six months to appear, or twelve under review, the
// check asks whether that is still so.

import (
	"regexp"
	"strings"
	"time"
)

// MetaPropPubStateSince is when an entry got its pubstate: "<state> <YYYY-MM-DD>".
const MetaPropPubStateSince = "pubstate_since"

// pubStateWords are what a person may type for a pubstate, with biblatex's value.
var pubStateWords = map[string]string{
	"submitted": "submitted", "under review": "submitted", "in review": "submitted", "review": "submitted",
	"under submission": "submitted",
	"forthcoming":      "forthcoming", "to appear": "forthcoming", "accepted": "forthcoming",
	"yes": "forthcoming", "y": "forthcoming", "true": "forthcoming", "1": "forthcoming", "on": "forthcoming",
	"inpress": "inpress", "in press": "inpress",
	"inpreparation": "inpreparation", "in preparation": "inpreparation", "draft": "inpreparation",
	"prepublished": "prepublished",
}

// NormalisePubState is a pubstate as kept: biblatex's value, "" for anything else (published).
// A date alone is an old toappear value: forthcoming.
func NormalisePubState(_ *TBibTeXLibrary, value string) string {
	v := strings.ToLower(strings.Join(strings.Fields(strings.Trim(strings.TrimSpace(value), "{}.()")), " "))
	if IsValidDate(v) {
		return "forthcoming"
	}
	return pubStateWords[v]
}

// pubStateNotes are what a plain bib file says in the note for a pubstate, as biblatex would
// print it (Erik, 2026-12-23; to_appear_as_note).
var pubStateNotes = map[string]string{
	"forthcoming":   "To appear",
	"inpress":       "In press",
	"submitted":     "Submitted",
	"inpreparation": "In preparation",
	"prepublished":  "Preprint",
}

// pubStateNote is the note text for a pubstate; "" when published.
func pubStateNote(value string) string { return pubStateNotes[NormalisePubState(nil, value)] }

// pubStateCheckAfter is how many months a state may last before the check asks about it.
var pubStateCheckAfter = map[string]int{"forthcoming": 6, "inpress": 6, "submitted": 12}

var reSinceDate = regexp.MustCompile(`\d{4}-\d{2}-\d{2}$`)

// CheckPubState keeps an entry's pubstate as biblatex has it, moves an old toappear into it,
// records when the state began, and warns about one that has lasted long.
func (l *TBibTeXLibrary) CheckPubState(entry *TBibTeXEntry) {
	since := ""
	if old := entry.FieldValue(ToAppearField); old != "" { // before v30.440
		if date := NormaliseToAppear(l, old); date != "" {
			if entry.FieldValue(PubStateField) == "" {
				l.setEntryField(entry, PubStateField, "forthcoming")
			}
			since = date
		}
		l.setEntryField(entry, ToAppearField, "")
	}
	value := entry.FieldValue(PubStateField)
	state := NormalisePubState(l, value)
	if state != value {
		l.setEntryField(entry, PubStateField, state)
	}
	if state == "" {
		l.DeleteMetadata(entry.Key, MetaPropPubStateSince)
		return
	}
	recorded := l.GetMetadata(entry.Key, MetaPropPubStateSince)
	if !strings.HasPrefix(recorded, state+" ") {
		if since == "" {
			since = time.Now().Format(time.DateOnly)
		}
		recorded = state + " " + since
		l.SetMetadata(entry.Key, MetaPropPubStateSince, recorded)
	}
	date := reSinceDate.FindString(recorded)
	months := pubStateCheckAfter[state]
	if t, err := time.Parse(time.DateOnly, date); err == nil && months > 0 && time.Now().After(t.AddDate(0, months, 0)) {
		if state == "submitted" {
			l.ReportEntryWarning(entry.Key, WarningUnderReviewOld, date, months)
		} else {
			l.ReportEntryWarning(entry.Key, WarningToAppearOld, date, months)
		}
	}
}
