package tools_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/jpatters/home-calendar/internal/agent/tools"
	"github.com/jpatters/home-calendar/internal/reminders"
	"github.com/jpatters/home-calendar/internal/reminders/remindertest"
	"github.com/jpatters/home-calendar/internal/types"
)

// listDeps connects Ziggy to a Mac with a Groceries list he may use and a
// Private list he may not.
func listDeps(t *testing.T) (tools.Deps, *remindertest.Server) {
	t.Helper()
	mac := remindertest.New(t,
		remindertest.List{ID: "groc", Title: "Groceries", Items: []string{"Milk", "Eggs"}},
		remindertest.List{ID: "priv", Title: "Private", Items: []string{"Birthday gift"}},
	)
	d := withConfig(baseDeps(t), func(c *types.Config) { c.Agent.ReminderLists = []string{"groc"} })
	d.Lists = reminders.New(mac.URL, remindertest.Token)
	return d, mac
}

func TestGetListsShowsOnlyTheSharedListsAndTheirOpenItems(t *testing.T) {
	d, _ := listDeps(t)

	out := mustCall(t, d, "get_lists", `{}`)

	for _, want := range []string{`"id":"groc"`, "Groceries", "Milk", "Eggs"} {
		if !strings.Contains(out, want) {
			t.Errorf("get_lists = %s, missing %s", out, want)
		}
	}
	for _, hidden := range []string{"Private", "Birthday gift", "priv"} {
		if strings.Contains(out, hidden) {
			t.Errorf("get_lists = %s, shows %s from a list Ziggy can't use", out, hidden)
		}
	}
}

func TestAddToListAddsNewItemsAndSkipsOnesAlreadyThere(t *testing.T) {
	d, mac := listDeps(t)

	out := mustCall(t, d, "add_to_list", `{"list_id":"groc","items":["Bread","milk"]}`)

	if got := mac.Store.Open("groc"); !slices.Equal(got, []string{"Milk", "Eggs", "Bread"}) {
		t.Errorf("Groceries = %v, want Bread added once and Milk not doubled", got)
	}
	if !strings.Contains(out, `"added":["Bread"]`) || !strings.Contains(out, `"already_on_list":["milk"]`) {
		t.Errorf("result = %s, want it to say what was added and what was already there", out)
	}
}

func TestCheckOffCompletesItemsAndSaysWhich(t *testing.T) {
	d, mac := listDeps(t)
	eggs := mac.Store.ItemID("groc", "Eggs")

	out := mustCall(t, d, "check_off", `{"list_id":"groc","item_ids":["`+eggs+`","item-404"]}`)

	if got := mac.Store.Open("groc"); !slices.Equal(got, []string{"Milk"}) {
		t.Errorf("Groceries = %v, want Eggs checked off", got)
	}
	if !strings.Contains(out, `"checked_off":["Eggs"]`) || !strings.Contains(out, `"not_found":["item-404"]`) {
		t.Errorf("result = %s, want what was checked off and what wasn't found", out)
	}
}

func TestListToolsRefuseListsThatArentShared(t *testing.T) {
	d, mac := listDeps(t)
	gift := mac.Store.ItemID("priv", "Birthday gift")
	for _, tc := range []struct{ name, args string }{
		{"add_to_list", `{"list_id":"priv","items":["Socks"]}`},
		{"check_off", `{"list_id":"priv","item_ids":["` + gift + `"]}`},
	} {
		if err := mustFail(t, d, tc.name, tc.args); !strings.Contains(err.Error(), "isn't one of the lists Ziggy can use") {
			t.Errorf("%s err = %v", tc.name, err)
		}
	}
	if got := mac.Store.Open("priv"); !slices.Equal(got, []string{"Birthday gift"}) {
		t.Errorf("Private = %v, want it untouched", got)
	}
}

func TestGetListsExplainsWhenNoListIsShared(t *testing.T) {
	d, _ := listDeps(t)
	d = withConfig(d, func(c *types.Config) { c.Agent.ReminderLists = nil })

	if err := mustFail(t, d, "get_lists", `{}`); !strings.Contains(err.Error(), "admin") {
		t.Errorf("err = %v, want it to point at admin", err)
	}
}

func TestListToolsAreOnlyOfferedWhenRemindersIsConnected(t *testing.T) {
	names := func(d tools.Deps) []string {
		var out []string
		for _, tool := range tools.All(d) {
			out = append(out, tool.Name())
		}
		return out
	}
	connected, _ := listDeps(t)
	for _, name := range []string{"get_lists", "add_to_list", "check_off"} {
		if !slices.Contains(names(connected), name) {
			t.Errorf("%s not offered when Reminders is connected", name)
		}
		if slices.Contains(names(baseDeps(t)), name) {
			t.Errorf("%s offered without Reminders", name)
		}
	}
}
