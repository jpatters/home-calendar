package bridge

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	ek "github.com/BRO3886/go-eventkit/reminders"
	"github.com/jpatters/home-calendar/internal/reminders"
)

// fakeKit behaves as go-eventkit v0.16.0 does on a Mac: lists are matched
// by title, case-insensitively; Reminder matches an id prefix; a reminder is
// created on the first list with the given title; and "not found" errors
// name every list.
type fakeKit struct {
	lists []ek.List
	items []ek.Reminder
	next  int
}

func (f *fakeKit) Lists() ([]ek.List, error) { return slices.Clone(f.lists), nil }

func (f *fakeKit) names() string {
	var n []string
	for _, l := range f.lists {
		n = append(n, l.Title)
	}
	return strings.Join(n, ", ")
}

func (f *fakeKit) OpenIn(title string) ([]ek.Reminder, error) {
	var ids []string
	for _, l := range f.lists {
		if strings.EqualFold(l.Title, title) {
			ids = append(ids, l.ID)
		}
	}
	if len(ids) == 0 {
		return nil, fmt.Errorf("list not found: %s (available: %s)", title, f.names())
	}
	var out []ek.Reminder
	for _, r := range f.items {
		if slices.Contains(ids, r.ListID) && !r.Completed {
			out = append(out, r)
		}
	}
	return out, nil
}

func (f *fakeKit) find(id string) int {
	return slices.IndexFunc(f.items, func(r ek.Reminder) bool { return strings.HasPrefix(r.ID, id) })
}

func (f *fakeKit) Reminder(id string) (*ek.Reminder, error) {
	i := f.find(id)
	if i < 0 {
		return nil, fmt.Errorf("%w: reminder not found: %s", ek.ErrNotFound, id)
	}
	r := f.items[i]
	return &r, nil
}

func (f *fakeKit) CreateReminder(in ek.CreateReminderInput) (*ek.Reminder, error) {
	i := slices.IndexFunc(f.lists, func(l ek.List) bool { return strings.EqualFold(l.Title, in.ListName) })
	if i < 0 {
		return nil, fmt.Errorf("list not found: %s (available: %s)", in.ListName, f.names())
	}
	f.next++
	r := ek.Reminder{ID: fmt.Sprintf("R%d-uuid", f.next), Title: in.Title, List: f.lists[i].Title, ListID: f.lists[i].ID}
	f.items = append(f.items, r)
	return &r, nil
}

func (f *fakeKit) CompleteReminder(id string) (*ek.Reminder, error) {
	i := f.find(id)
	if i < 0 {
		return nil, ek.ErrNotFound
	}
	f.items[i].Completed = true
	r := f.items[i]
	return &r, nil
}

func (f *fakeKit) DeleteReminder(id string) error {
	i := f.find(id)
	if i < 0 {
		return ek.ErrNotFound
	}
	f.items = slices.Delete(f.items, i, i+1)
	return nil
}

func (f *fakeKit) put(listID, id, title string, done bool) {
	f.items = append(f.items, ek.Reminder{ID: id, Title: title, ListID: listID, Completed: done})
}

func titles(items []reminders.Item) []string {
	var out []string
	for _, it := range items {
		out = append(out, it.Title)
	}
	return out
}

// twoGroceries has two lists both titled Groceries (the family's shared one
// and an old one) and a private list.
func twoGroceries() *fakeKit {
	f := &fakeKit{lists: []ek.List{
		{ID: "old-list", Title: "Groceries"},
		{ID: "family-list", Title: "groceries"},
		{ID: "private-list", Title: "Private"},
	}}
	f.put("old-list", "A1-uuid", "Old thing", false)
	f.put("family-list", "B1-uuid", "Milk", false)
	f.put("family-list", "B2-uuid", "Eggs", true)
	f.put("private-list", "C1-uuid", "Birthday gift", false)
	return f
}

func TestItemsAreTheOpenItemsOfThatListOnly(t *testing.T) {
	store := &EventKit{c: twoGroceries()}

	items, err := store.Items("family-list")

	if err != nil {
		t.Fatal(err)
	}
	if got := titles(items); !slices.Equal(got, []string{"Milk"}) {
		t.Fatalf("items = %v, want [Milk]", got)
	}
}

func TestItemsOfAMissingListIsNotFound(t *testing.T) {
	store := &EventKit{c: twoGroceries()}
	if _, err := store.Items("gone"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}

func TestAddPutsTheItemOnThatList(t *testing.T) {
	kit := &fakeKit{lists: []ek.List{{ID: "family-list", Title: "Groceries"}}}
	store := &EventKit{c: kit}

	item, err := store.Add("family-list", "Bread")

	if err != nil || item.Title != "Bread" {
		t.Fatalf("Add = %+v, %v", item, err)
	}
	items, _ := store.Items("family-list")
	if got := titles(items); !slices.Equal(got, []string{"Bread"}) {
		t.Fatalf("items = %v, want [Bread]", got)
	}
}

func TestAddRefusesWhenAnotherListHasTheSameNameAndLeavesNothingBehind(t *testing.T) {
	kit := twoGroceries()
	store := &EventKit{c: kit}

	_, err := store.Add("family-list", "Bread")

	if err == nil || !strings.Contains(err.Error(), "more than one list is named") {
		t.Fatalf("err = %v, want it to say two lists share the name", err)
	}
	for _, r := range kit.items {
		if r.Title == "Bread" {
			t.Fatalf("Bread was left on %s", r.ListID)
		}
	}
}

func TestCompleteChecksOffOnlyAnOpenItemOfThatList(t *testing.T) {
	cases := []struct{ name, list, id string }{
		{"an item on another list", "family-list", "C1-uuid"},
		{"an id prefix", "family-list", "B1"},
		{"an item already done", "family-list", "B2-uuid"},
		{"no such item", "family-list", "Z9-uuid"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			kit := twoGroceries()
			if _, err := (&EventKit{c: kit}).Complete(tc.list, tc.id); !errors.Is(err, ErrNotFound) {
				t.Fatalf("err = %v, want ErrNotFound", err)
			}
			for _, r := range kit.items {
				if r.ID != "B2-uuid" && r.Completed {
					t.Fatalf("%s was checked off", r.Title)
				}
			}
		})
	}

	kit := twoGroceries()
	item, err := (&EventKit{c: kit}).Complete("family-list", "B1-uuid")
	if err != nil || item.Title != "Milk" || !kit.items[1].Completed {
		t.Fatalf("Complete = %+v, %v; want Milk checked off", item, err)
	}
}
