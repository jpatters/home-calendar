package tools

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/jpatters/home-calendar/internal/agent"
	"github.com/jpatters/home-calendar/internal/reminders"
)

// ListsControl is satisfied by *reminders.Client.
type ListsControl interface {
	Lists(ctx context.Context) ([]reminders.List, error)
	Items(ctx context.Context, listID string) ([]reminders.Item, error)
	Add(ctx context.Context, listID, title string) (reminders.Item, error)
	Complete(ctx context.Context, listID, itemID string) (reminders.Item, error)
}

var (
	errNoLists     = errors.New("no Reminders lists have been shared with Ziggy yet; they're picked in the calendar's admin page")
	errListNotOpen = errors.New("that list isn't one of the lists Ziggy can use")
)

// allowedList returns the shared list with id listID.
func allowedList(ctx context.Context, d Deps, listID string) (reminders.List, error) {
	if !slices.Contains(d.Config().Agent.ReminderLists, listID) {
		return reminders.List{}, errListNotOpen
	}
	lists, err := d.Lists.Lists(ctx)
	if err != nil {
		return reminders.List{}, err
	}
	i := slices.IndexFunc(lists, func(l reminders.List) bool { return l.ID == listID })
	if i < 0 {
		return reminders.List{}, reminders.ErrNotFound
	}
	return lists[i], nil
}

type sharedList struct {
	ID    string           `json:"id"`
	Name  string           `json:"name"`
	Items []reminders.Item `json:"items"`
}

func getLists(d Deps) agent.Tool {
	return tool[noArgs]{
		name:        "get_lists",
		description: "Get the household's shared Apple Reminders lists (such as the grocery list) with each list's id and its open items (id and title). Use it before adding to or checking off a list.",
		schema:      object(map[string]any{}),
		fn: func(ctx context.Context, _ noArgs) (any, error) {
			allowed := d.Config().Agent.ReminderLists
			if len(allowed) == 0 {
				return nil, errNoLists
			}
			lists, err := d.Lists.Lists(ctx)
			if err != nil {
				return nil, err
			}
			out := []sharedList{}
			for _, l := range lists {
				if !slices.Contains(allowed, l.ID) {
					continue
				}
				items, err := d.Lists.Items(ctx, l.ID)
				if err != nil {
					return nil, err
				}
				out = append(out, sharedList{ID: l.ID, Name: l.Title, Items: items})
			}
			return map[string]any{"lists": out}, nil
		},
	}
}

// failure is an item the Mac couldn't change, and why. A batch carries on
// past one, so Ziggy can say exactly what did change.
type failure struct {
	Item  string `json:"item"`
	Error string `json:"error"`
}

type addArgs struct {
	ListID string   `json:"list_id"`
	Items  []string `json:"items"`
}

func sameItem(a, b string) bool {
	return strings.EqualFold(strings.Join(strings.Fields(a), " "), strings.Join(strings.Fields(b), " "))
}

func addToList(d Deps) agent.Tool {
	return tool[addArgs]{
		name:        "add_to_list",
		description: "Add items to a shared list from get_lists, one title per item (\"Milk\", \"Eggs\"). Items already on the list aren't added again.",
		schema: object(map[string]any{
			"list_id": prop("string", "The list's id from get_lists."),
			"items":   map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "The items to add, one title each."},
		}),
		fn: func(ctx context.Context, a addArgs) (any, error) {
			list, err := allowedList(ctx, d, a.ListID)
			if err != nil {
				return nil, err
			}
			open, err := d.Lists.Items(ctx, list.ID)
			if err != nil {
				return nil, err
			}
			added, already, failed := []string{}, []string{}, []failure{}
			for _, title := range a.Items {
				if strings.TrimSpace(title) == "" {
					continue
				}
				if slices.ContainsFunc(open, func(it reminders.Item) bool { return sameItem(it.Title, title) }) {
					already = append(already, title)
					continue
				}
				item, err := d.Lists.Add(ctx, list.ID, title)
				if err != nil {
					failed = append(failed, failure{title, err.Error()})
					continue
				}
				open = append(open, item)
				added = append(added, item.Title)
			}
			return map[string]any{"list": list.Title, "added": added, "already_on_list": already, "failed": failed}, nil
		},
	}
}

type checkOffArgs struct {
	ListID  string   `json:"list_id"`
	ItemIDs []string `json:"item_ids"`
}

func checkOff(d Deps) agent.Tool {
	return tool[checkOffArgs]{
		name:        "check_off",
		description: "Check items off a shared list (mark them done), by the item ids from get_lists. Use it when something has been bought or done, or should come off the list.",
		schema: object(map[string]any{
			"list_id":  prop("string", "The list's id from get_lists."),
			"item_ids": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "The ids of the items to check off."},
		}),
		fn: func(ctx context.Context, a checkOffArgs) (any, error) {
			list, err := allowedList(ctx, d, a.ListID)
			if err != nil {
				return nil, err
			}
			done, missing, failed := []string{}, []string{}, []failure{}
			for _, id := range a.ItemIDs {
				item, err := d.Lists.Complete(ctx, list.ID, id)
				if errors.Is(err, reminders.ErrNotFound) {
					missing = append(missing, id)
					continue
				}
				if err != nil {
					failed = append(failed, failure{id, err.Error()})
					continue
				}
				done = append(done, item.Title)
			}
			return map[string]any{"list": list.Title, "checked_off": done, "not_found": missing, "failed": failed}, nil
		},
	}
}
