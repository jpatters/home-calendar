package bridge

import (
	"errors"
	"fmt"
	"slices"

	ek "github.com/BRO3886/go-eventkit/reminders"
	"github.com/jpatters/home-calendar/internal/reminders"
)

// EventKit is the Store backed by the Mac's Reminders, through EventKit.
type EventKit struct{ c *ek.Client }

// NewEventKit asks macOS for Reminders access. It returns ek.ErrAccessDenied
// when access isn't granted and ek.ErrUnsupported off macOS.
func NewEventKit() (*EventKit, error) {
	c, err := ek.New()
	if err != nil {
		return nil, err
	}
	return &EventKit{c: c}, nil
}

func (e *EventKit) Lists() ([]reminders.List, error) {
	lists, err := e.c.Lists()
	if err != nil {
		return nil, err
	}
	out := make([]reminders.List, 0, len(lists))
	for _, l := range lists {
		out = append(out, reminders.List{ID: l.ID, Title: l.Title})
	}
	return out, nil
}

func (e *EventKit) list(id string) (ek.List, error) {
	lists, err := e.c.Lists()
	if err != nil {
		return ek.List{}, err
	}
	i := slices.IndexFunc(lists, func(l ek.List) bool { return l.ID == id })
	if i < 0 {
		return ek.List{}, ErrNotFound
	}
	return lists[i], nil
}

func (e *EventKit) Items(listID string) ([]reminders.Item, error) {
	if _, err := e.list(listID); err != nil {
		return nil, err
	}
	rs, err := e.c.Reminders(ek.WithListID(listID), ek.WithCompleted(false))
	if err != nil {
		return nil, err
	}
	out := make([]reminders.Item, 0, len(rs))
	for _, r := range rs {
		out = append(out, reminders.Item{ID: r.ID, Title: r.Title})
	}
	return out, nil
}

func (e *EventKit) Add(listID, title string) (reminders.Item, error) {
	l, err := e.list(listID)
	if err != nil {
		return reminders.Item{}, err
	}
	// EventKit creates by list name; two lists can share one, so make sure
	// the item landed on the right one.
	r, err := e.c.CreateReminder(ek.CreateReminderInput{Title: title, ListName: l.Title})
	if err != nil {
		return reminders.Item{}, err
	}
	if r.ListID != listID {
		if err := e.c.DeleteReminder(r.ID); err != nil {
			return reminders.Item{}, fmt.Errorf("added %q to another list named %q and couldn't remove it: %w", title, l.Title, err)
		}
		return reminders.Item{}, fmt.Errorf("more than one list is named %q; rename one", l.Title)
	}
	return reminders.Item{ID: r.ID, Title: r.Title}, nil
}

func (e *EventKit) Complete(listID, itemID string) (reminders.Item, error) {
	r, err := e.c.Reminder(itemID)
	if errors.Is(err, ek.ErrNotFound) {
		return reminders.Item{}, ErrNotFound
	}
	if err != nil {
		return reminders.Item{}, err
	}
	// Reminder also matches id prefixes; only the exact item counts.
	if r.ID != itemID || r.ListID != listID || r.Completed {
		return reminders.Item{}, ErrNotFound
	}
	if _, err := e.c.CompleteReminder(itemID); err != nil {
		return reminders.Item{}, err
	}
	return reminders.Item{ID: r.ID, Title: r.Title}, nil
}
