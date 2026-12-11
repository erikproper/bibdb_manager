package main

import (
	"reflect"
	"testing"
)

func TestEditFieldsChanged(t *testing.T) {
	orig := TEditState{Type: "incollection", Fields: map[string]string{"title": "T", "pages": "1--2"}}
	cmd := []string{"-edit_entry", "K", `{"set":{"entrytype":"inbook"}}`}
	// Another job changed other fields: no conflict.
	now := TEditState{Type: "incollection", Fields: map[string]string{"title": "T", "pages": "1--3", "doi": "10.1/x"}}
	if got := editFieldsChanged(now, orig, cmd); got != nil {
		t.Errorf("other fields changed: got %v, want none", got)
	}
	// The type itself changed meanwhile, to something else: a conflict.
	now.Type = "book"
	if got := editFieldsChanged(now, orig, cmd); !reflect.DeepEqual(got, []string{"entrytype"}) {
		t.Errorf("type changed: got %v", got)
	}
	// Changed meanwhile to the value the edit sets: no conflict.
	now.Type = "inbook"
	if got := editFieldsChanged(now, orig, cmd); got != nil {
		t.Errorf("same change made: got %v", got)
	}
}
