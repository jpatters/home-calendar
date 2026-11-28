// Package remindertest runs the real Reminders service handler over an
// in-memory store, standing in for a Mac's EventKit in tests.
package remindertest

import (
	"cmp"
	"fmt"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/jpatters/home-calendar/internal/reminders"
	"github.com/jpatters/home-calendar/internal/reminders/bridge"
)

// Token is the service token the fake accepts.
const Token = "test-reminders-token"

// List is a list in the fake, with its open items' titles.
type List struct {
	ID    string
	Title string
	Items []string
}

// Server is a running fake Reminders service.
type Server struct {
	*httptest.Server
	Store *Store
}

// New starts the service handler over a store holding lists.
func New(t *testing.T, lists ...List) *Server {
	t.Helper()
	store := NewStore(lists...)
	s := &Server{Server: httptest.NewServer(bridge.Handler(store, Token)), Store: store}
	t.Cleanup(s.Close)
	return s
}

type item struct {
	id, list, title string
	done            bool
}

// Store is an in-memory bridge.Store.
type Store struct {
	mu    sync.Mutex
	lists []reminders.List
	items []item
	next  int
	fail  error
	// failWrites fails only Add and Complete.
	failWrites error
}

// FailWrites makes every later Add and Complete fail with err.
func (s *Store) FailWrites(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.failWrites = err
}

// Fail makes every later call fail with err, as EventKit failing would.
func (s *Store) Fail(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fail = err
}

func NewStore(lists ...List) *Store {
	s := &Store{}
	for _, l := range lists {
		s.lists = append(s.lists, reminders.List{ID: l.ID, Title: l.Title})
		for _, title := range l.Items {
			s.add(l.ID, title)
		}
	}
	return s
}

func (s *Store) add(listID, title string) item {
	s.next++
	it := item{id: fmt.Sprintf("item-%d", s.next), list: listID, title: title}
	s.items = append(s.items, it)
	return it
}

func (s *Store) hasList(id string) bool {
	return slices.ContainsFunc(s.lists, func(l reminders.List) bool { return l.ID == id })
}

func (s *Store) Lists() ([]reminders.List, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fail != nil {
		return nil, s.fail
	}
	return slices.Clone(s.lists), nil
}

func (s *Store) Items(listID string) ([]reminders.Item, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fail != nil {
		return nil, s.fail
	}
	if !s.hasList(listID) {
		return nil, bridge.ErrNotFound
	}
	out := []reminders.Item{}
	for _, it := range s.items {
		if it.list == listID && !it.done {
			out = append(out, reminders.Item{ID: it.id, Title: it.title})
		}
	}
	return out, nil
}

func (s *Store) Add(listID, title string) (reminders.Item, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := cmp.Or(s.fail, s.failWrites); err != nil {
		return reminders.Item{}, err
	}
	if !s.hasList(listID) {
		return reminders.Item{}, bridge.ErrNotFound
	}
	it := s.add(listID, title)
	return reminders.Item{ID: it.id, Title: it.title}, nil
}

func (s *Store) Complete(listID, itemID string) (reminders.Item, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := cmp.Or(s.fail, s.failWrites); err != nil {
		return reminders.Item{}, err
	}
	for i, it := range s.items {
		if it.id == itemID && it.list == listID && !it.done {
			s.items[i].done = true
			return reminders.Item{ID: it.id, Title: it.title}, nil
		}
	}
	return reminders.Item{}, bridge.ErrNotFound
}

// Open returns the titles of a list's open items, for assertions.
func (s *Store) Open(listID string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for _, it := range s.items {
		if it.list == listID && !it.done {
			out = append(out, it.title)
		}
	}
	return out
}

// ItemID returns the id of the open item titled title, for tests that check
// items off.
func (s *Store) ItemID(listID, title string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, it := range s.items {
		if it.list == listID && !it.done && strings.EqualFold(it.title, title) {
			return it.id
		}
	}
	return ""
}
