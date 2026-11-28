package bridge_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/jpatters/home-calendar/internal/reminders/remindertest"
)

func get(t *testing.T, url, token string) *http.Response {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, url, nil)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { res.Body.Close() })
	return res
}

func TestEveryRequestNeedsTheToken(t *testing.T) {
	srv := remindertest.New(t, remindertest.List{ID: "L1", Title: "Groceries", Items: []string{"Milk"}})
	for _, path := range []string{"/lists", "/lists/L1/items"} {
		for _, token := range []string{"", "wrong", remindertest.Token + "x"} {
			if res := get(t, srv.URL+path, token); res.StatusCode != http.StatusUnauthorized {
				t.Errorf("GET %s with %q = %d, want 401", path, token, res.StatusCode)
			}
		}
	}
	if res := get(t, srv.URL+"/lists", remindertest.Token); res.StatusCode != http.StatusOK {
		t.Fatalf("GET /lists with the token = %d", res.StatusCode)
	}
}

func TestALongListIsCutOff(t *testing.T) {
	var items []string
	for i := range 250 {
		items = append(items, fmt.Sprintf("thing %d", i))
	}
	srv := remindertest.New(t, remindertest.List{ID: "L1", Title: "Groceries", Items: items})
	var got []map[string]any
	if err := json.NewDecoder(get(t, srv.URL+"/lists/L1/items", remindertest.Token).Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 200 {
		t.Fatalf("got %d items, want 200", len(got))
	}
}
