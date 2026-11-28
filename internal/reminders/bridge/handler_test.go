package bridge_test

import (
	"net/http"
	"strings"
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

func post(t *testing.T, url, body string) *http.Response {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, url, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+remindertest.Token)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { res.Body.Close() })
	return res
}

func TestAddedTitlesAreTidiedAndBlankOrHugeOnesRefused(t *testing.T) {
	srv := remindertest.New(t, remindertest.List{ID: "L1", Title: "Groceries"})
	for _, body := range []string{`{"title":"   "}`, `{"title":"` + strings.Repeat("a", 301) + `"}`, `not json`} {
		if res := post(t, srv.URL+"/lists/L1/items", body); res.StatusCode != http.StatusBadRequest {
			t.Errorf("POST %.40s = %d, want 400", body, res.StatusCode)
		}
	}
	if res := post(t, srv.URL+"/lists/L1/items", `{"title":"  oat \n milk "}`); res.StatusCode != http.StatusOK {
		t.Fatalf("POST = %d", res.StatusCode)
	}
	if got := srv.Store.Open("L1"); len(got) != 1 || got[0] != "oat milk" {
		t.Fatalf("open = %q, want just \"oat milk\"", got)
	}
}
