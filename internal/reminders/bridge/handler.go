// Package bridge is the HTTP face of the Reminders service that runs on the
// household Mac.
package bridge

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strings"

	"github.com/jpatters/home-calendar/internal/reminders"
)

// ErrNotFound means the list or item doesn't exist (or the item isn't on
// that list, or is already done).
var ErrNotFound = errors.New("not found")

// sayable is an error the service words itself. It is safe to pass on;
// EventKit's own errors can name every list on the Mac, so they're only
// logged.
type sayable string

func (e sayable) Error() string { return string(e) }

// maxTitle bounds an added item's title.
const maxTitle = 300

// Store is Reminders as the service sees it.
type Store interface {
	Lists() ([]reminders.List, error)
	// Items returns a list's open items.
	Items(listID string) ([]reminders.Item, error)
	Add(listID, title string) (reminders.Item, error)
	Complete(listID, itemID string) (reminders.Item, error)
}

// Handler serves store to callers presenting token as a bearer token:
//
//	GET  /lists
//	GET  /lists/{list}/items
//	POST /lists/{list}/items                    {"title": "Milk"}
//	POST /lists/{list}/items/{item}/complete
func Handler(store Store, token string) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /lists", func(w http.ResponseWriter, r *http.Request) {
		lists, err := store.Lists()
		answer(w, lists, err)
	})
	mux.HandleFunc("GET /lists/{list}/items", func(w http.ResponseWriter, r *http.Request) {
		items, err := store.Items(r.PathValue("list"))
		answer(w, items, err)
	})
	mux.HandleFunc("POST /lists/{list}/items", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Title string `json:"title"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body); err != nil {
			writeError(w, http.StatusBadRequest, "the request body isn't valid JSON")
			return
		}
		title := strings.Join(strings.Fields(body.Title), " ")
		if title == "" || len(title) > maxTitle {
			writeError(w, http.StatusBadRequest, "an item needs a title of up to 300 characters")
			return
		}
		item, err := store.Add(r.PathValue("list"), title)
		answer(w, item, err)
	})
	mux.HandleFunc("POST /lists/{list}/items/{item}/complete", func(w http.ResponseWriter, r *http.Request) {
		item, err := store.Complete(r.PathValue("list"), r.PathValue("item"))
		answer(w, item, err)
	})
	want := []byte("Bearer " + token)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), want) != 1 {
			writeError(w, http.StatusUnauthorized, "wrong token")
			return
		}
		mux.ServeHTTP(w, r)
	})
}

func answer(w http.ResponseWriter, v any, err error) {
	switch {
	case errors.Is(err, ErrNotFound):
		writeError(w, http.StatusNotFound, "not found")
	case err != nil:
		log.Printf("reminders: %v", err)
		var said sayable
		if errors.As(err, &said) {
			writeError(w, http.StatusInternalServerError, string(said))
			return
		}
		writeError(w, http.StatusInternalServerError, "Reminders on the Mac couldn't do that; the Mac's reminders-bridge log has the details")
	default:
		writeJSON(w, http.StatusOK, v)
	}
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}
