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

func TestUnknownListIsNotFound(t *testing.T) {
	srv := remindertest.New(t, groceries())
	_, err := reminders.New(srv.URL, remindertest.Token).Items(context.Background(), "nope")
	if !errors.Is(err, reminders.ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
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

func TestAJSONServiceWithoutListsIsNotTheRemindersService(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		w.Write([]byte(`{"message":"Not Found"}`))
	}))
	defer srv.Close()
	_, err := reminders.New(srv.URL, remindertest.Token).Lists(context.Background())
	if err == nil || !strings.Contains(err.Error(), "isn't the Reminders service") {
		t.Fatalf("err = %v", err)
	}
}
