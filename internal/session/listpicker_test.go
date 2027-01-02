// Copyright (C) 2026-2027 Joelle Maslak
// All Rights Reserved - See License

package session

import (
	"slices"
	"testing"

	"github.com/jmaslak/go-adhd-dash/internal/tasks"
)

// unsortedLists is a ListSource in no order.
type unsortedLists struct{}

func (unsortedLists) Lists() ([]tasks.Destination, error) {
	return []tasks.Destination{
		{List: "work", Tag: "a"}, {List: "Later"}, {List: "done"}, {List: "Errands", Tag: "z"},
		{List: "Attic", Shown: true}, {List: "Tonight", Tag: "b"}, {List: "Inbox"},
	}, nil
}

// TestListPickerOrder checks that lists with tags come first, and that both
// they and the rest are sorted by name.
func TestListPickerOrder(t *testing.T) {
	var got []string
	for _, d := range loadListPicker(unsortedLists{}).dests {
		got = append(got, d.List)
	}
	want := []string{"Errands", "Tonight", "work", "Attic", "done", "Inbox", "Later"}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}
