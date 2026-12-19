package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/jpatters/home-calendar/internal/types"
)

func setPersona(t *testing.T, app *httptest.Server, persona string) {
	t.Helper()
	resp, err := http.Get(app.URL + "/api/config")
	if err != nil {
		t.Fatalf("GET config: %v", err)
	}
	var cfg types.Config
	json.NewDecoder(resp.Body).Decode(&cfg)
	resp.Body.Close()
	cfg.Agent.Persona = persona
	raw, _ := json.Marshal(cfg)
	req, _ := http.NewRequest(http.MethodPut, app.URL+"/api/config", bytes.NewReader(raw))
	if resp, err := http.DefaultClient.Do(req); err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("PUT config: %v %v", err, resp)
	}
}

// The diary is Ziggy's own story about his day and Biscuit, so Vikram is
// neither told about it nor able to read it.
func TestOnlyZiggyIsGivenHisDiary(t *testing.T) {
	openai := newFakeResponses(t, "ok")
	t.Setenv("OPENAI_API_KEY", "sk-test")
	t.Setenv("OPENAI_BASE_URL", openai.URL)
	t.Setenv("GOOGLE_SERVICE_ACCOUNT_JSON", "")
	_, app := startServerWith(t, t.TempDir(), true, "", nil)

	for _, tc := range []struct {
		persona string
		diary   bool
	}{{"callcentre", false}, {"ziggy", true}} {
		setPersona(t, app, tc.persona)

		if status, body := postConverse(t, app, `{"conversation_id":"c-`+tc.persona+`","query":"what did you do today"}`); status != http.StatusOK {
			t.Fatalf("%s: converse = %d %v", tc.persona, status, body)
		}

		bodies := openai.requestBodies()
		last := bodies[len(bodies)-1]
		if got := slices.Contains(openai.lastTools(), "get_diary"); got != tc.diary {
			t.Errorf("%s: get_diary offered = %v, want %v (tools %v)", tc.persona, got, tc.diary, openai.lastTools())
		}
		if got := strings.Contains(last, "You keep a diary"); got != tc.diary {
			t.Errorf("%s: told about the diary = %v, want %v", tc.persona, got, tc.diary)
		}
		if !tc.diary && strings.Contains(last, "Biscuit") {
			t.Errorf("%s: the request mentions Biscuit", tc.persona)
		}
	}
}
