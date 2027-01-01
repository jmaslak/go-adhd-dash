// Copyright (C) 2026-2027 Joelle Maslak
// All Rights Reserved - See License

package session

import (
	"context"
	"slices"
	"testing"

	"github.com/jmaslak/go-adhd-dash/internal/tasks"
)

// unsortedLists is a ListSource in no order.
type unsortedLists struct{}

func (unsortedLists) Boards(context.Context) ([]tasks.Board, error) {
	return []tasks.Board{
		{ID: "w", Name: "work", Lists: []tasks.List{{ID: "1", Name: "Today"}, {ID: "2", Name: "Later"}, {ID: "3", Name: "done"}}},
		{ID: "h", Name: "Home", Lists: []tasks.List{{ID: "4", Name: "Errands"}, {ID: "5", Name: "Attic"}}},
		{ID: tasklistBoard, Lists: []tasks.List{{ID: "6", Name: "Tonight"}, {ID: "7", Name: "Inbox"}}},
	}, nil
}

func (unsortedLists) Destinations() ([]tasks.Destination, error) {
	return []tasks.Destination{{ListID: "1", Tag: "a"}, {ListID: "6", Tag: "b"}, {ListID: "4", Tag: "z"}, {ListID: "5"}}, nil
}

// TestListPickerOrder checks that lists with tags come first, and that both
// they and the rest are sorted by name.
func TestListPickerOrder(t *testing.T) {
	var got []string
	for _, d := range loadListPicker(unsortedLists{}).dests {
		got = append(got, d.String())
	}
	want := []string{"Home / Errands", "Tonight", "work / Today", "Home / Attic", "Inbox", "work / done", "work / Later"}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}
