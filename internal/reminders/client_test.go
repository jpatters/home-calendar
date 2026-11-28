package reminders_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/jpatters/home-calendar/internal/reminders"
	"github.com/jpatters/home-calendar/internal/reminders/remindertest"
)

func groceries() remindertest.List {
	return remindertest.List{ID: "L1", Title: "Groceries", Items: []string{"Milk", "Eggs"}}
}

func TestListsReturnsTheMacsLists(t *testing.T) {
	srv := remindertest.New(t, groceries(), remindertest.List{ID: "L2", Title: "Work"})
	lists, err := reminders.New(srv.URL, remindertest.Token).Lists(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []reminders.List{{ID: "L1", Title: "Groceries"}, {ID: "L2", Title: "Work"}}
	if !slices.Equal(lists, want) {
		t.Fatalf("lists = %v, want %v", lists, want)
	}
}

func TestItemsAreTheOpenOnes(t *testing.T) {
	srv := remindertest.New(t, groceries())
	c := reminders.New(srv.URL, remindertest.Token)
	ctx := context.Background()
	if _, err := c.Complete(ctx, "L1", srv.Store.ItemID("L1", "Milk")); err != nil {
		t.Fatal(err)
	}
	items, err := c.Items(ctx, "L1")
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].Title != "Eggs" {
		t.Fatalf("items = %v, want just Eggs", items)
	}
}

func TestAddPutsTheItemOnTheList(t *testing.T) {
	srv := remindertest.New(t, groceries())
	item, err := reminders.New(srv.URL, remindertest.Token).Add(context.Background(), "L1", "Bread")
	if err != nil {
		t.Fatal(err)
	}
	if item.Title != "Bread" || item.ID == "" {
		t.Fatalf("added = %+v", item)
	}
	if got := srv.Store.Open("L1"); !slices.Equal(got, []string{"Milk", "Eggs", "Bread"}) {
		t.Fatalf("open = %v", got)
	}
}

func TestCompleteChecksTheItemOff(t *testing.T) {
	srv := remindertest.New(t, groceries())
	item, err := reminders.New(srv.URL, remindertest.Token).Complete(context.Background(), "L1", srv.Store.ItemID("L1", "Eggs"))
	if err != nil {
		t.Fatal(err)
	}
	if item.Title != "Eggs" {
		t.Fatalf("completed = %+v", item)
	}
	if got := srv.Store.Open("L1"); !slices.Equal(got, []string{"Milk"}) {
		t.Fatalf("open = %v", got)
	}
}

func TestCompleteRefusesAnItemFromAnotherList(t *testing.T) {
	srv := remindertest.New(t, groceries(), remindertest.List{ID: "L2", Title: "Private", Items: []string{"Gift"}})
	_, err := reminders.New(srv.URL, remindertest.Token).Complete(context.Background(), "L1", srv.Store.ItemID("L2", "Gift"))
	if !errors.Is(err, reminders.ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
	if got := srv.Store.Open("L2"); !slices.Equal(got, []string{"Gift"}) {
		t.Fatalf("private list changed: %v", got)
	}
}

func TestUnknownListIsNotFound(t *testing.T) {
	srv := remindertest.New(t, groceries())
	_, err := reminders.New(srv.URL, remindertest.Token).Items(context.Background(), "nope")
	if !errors.Is(err, reminders.ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}

func TestWrongTokenIsRejected(t *testing.T) {
	srv := remindertest.New(t, groceries())
	_, err := reminders.New(srv.URL, "wrong").Lists(context.Background())
	if !errors.Is(err, reminders.ErrBadToken) {
		t.Fatalf("err = %v, want ErrBadToken", err)
	}
}

func TestUnreachableServiceSaysSo(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	addr := srv.URL
	srv.Close()
	_, err := reminders.New(addr, remindertest.Token).Lists(context.Background())
	if err == nil || !strings.Contains(err.Error(), "couldn't reach the Reminders service at "+strings.TrimPrefix(addr, "http://")) {
		t.Fatalf("err = %v", err)
	}
}

func TestSomethingElseAnsweringSaysSo(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("<html>router login</html>"))
	}))
	defer srv.Close()
	_, err := reminders.New(srv.URL, remindertest.Token).Lists(context.Background())
	if err == nil || !strings.Contains(err.Error(), "isn't the Reminders service") {
		t.Fatalf("err = %v", err)
	}
}

func TestServiceErrorsArePassedOn(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusServiceUnavailable)
		w.Write([]byte(`{"error":"Reminders access isn't granted on the Mac"}`))
	}))
	defer srv.Close()
	_, err := reminders.New(srv.URL, remindertest.Token).Lists(context.Background())
	if err == nil || err.Error() != "Reminders access isn't granted on the Mac" {
		t.Fatalf("err = %v", err)
	}
}
