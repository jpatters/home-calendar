package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/jpatters/home-calendar/internal/reminders/remindertest"
	"github.com/jpatters/home-calendar/internal/types"
)

func fakeMac(t *testing.T) *remindertest.Server {
	t.Helper()
	return remindertest.New(t,
		remindertest.List{ID: "groc", Title: "Groceries", Items: []string{"Milk"}},
		remindertest.List{ID: "priv", Title: "Private", Items: []string{"Birthday gift"}},
	)
}

type remindersStatus struct {
	Reminders struct {
		Set     bool   `json:"set"`
		FromEnv bool   `json:"fromEnv"`
		URL     string `json:"url"`
	} `json:"reminders"`
	Error string `json:"error"`
}

func putReminders(t *testing.T, base, url, token string) (int, remindersStatus, string) {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"url": url, "token": token})
	status, raw := memoriesRequest(t, http.MethodPut, base+"/api/agent/auth/reminders", string(body))
	var st remindersStatus
	json.Unmarshal(raw, &st)
	return status, st, string(raw)
}

func getRemindersStatus(t *testing.T, base string) remindersStatus {
	t.Helper()
	_, raw := memoriesRequest(t, http.MethodGet, base+"/api/agent/auth", "")
	var st remindersStatus
	if err := json.Unmarshal(raw, &st); err != nil {
		t.Fatalf("decode %s: %v", raw, err)
	}
	return st
}

func noRemindersEnv(t *testing.T) {
	t.Setenv("REMINDERS_URL", "")
	t.Setenv("REMINDERS_TOKEN", "")
}

// shareLists sets which Reminders lists Ziggy may use, as admin does.
func shareLists(t *testing.T, base string, ids ...string) {
	t.Helper()
	resp, err := http.Get(base + "/api/config")
	if err != nil {
		t.Fatal(err)
	}
	var cfg types.Config
	json.NewDecoder(resp.Body).Decode(&cfg)
	resp.Body.Close()
	cfg.Agent.ReminderLists = ids
	raw, _ := json.Marshal(cfg)
	req, _ := http.NewRequest(http.MethodPut, base+"/api/config", bytes.NewReader(raw))
	if resp, err := http.DefaultClient.Do(req); err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("PUT config: %v %v", err, resp)
	}
}

func TestConnectingRemindersChecksTheMacAndNeverEchoesTheToken(t *testing.T) {
	noRemindersEnv(t)
	openai, _ := fakeResponsesAPI(t, "ok")
	app := agentApp(t, true, "sk-test", openai.URL)
	mac := fakeMac(t)

	status, st, raw := putReminders(t, app.URL, mac.URL+"/lists", remindertest.Token)

	if status != http.StatusOK || !st.Reminders.Set || st.Reminders.URL != mac.URL {
		t.Fatalf("PUT = %d %s, want connected and saved as %s", status, raw, mac.URL)
	}
	_, got := memoriesRequest(t, http.MethodGet, app.URL+"/api/agent/auth", "")
	for _, body := range []string{raw, string(got)} {
		if strings.Contains(body, remindertest.Token) {
			t.Errorf("a response contains the token: %s", body)
		}
	}
	if status, _ := memoriesRequest(t, http.MethodDelete, app.URL+"/api/agent/auth/reminders", ""); status != http.StatusOK {
		t.Errorf("DELETE = %d", status)
	}
	if st := getRemindersStatus(t, app.URL); st.Reminders.Set {
		t.Errorf("after DELETE = %+v, want disconnected", st.Reminders)
	}
}

func TestConnectingRemindersRejectsABadTokenOrAddress(t *testing.T) {
	noRemindersEnv(t)
	openai, _ := fakeResponsesAPI(t, "ok")
	app := agentApp(t, true, "sk-test", openai.URL)
	mac := fakeMac(t)

	cases := []struct{ name, url, token, says string }{
		{"wrong token", mac.URL, "nope", "refused the token"},
		{"not a web address", "mac-mini.local", remindertest.Token, "address"},
		{"no token", mac.URL, " ", "token"},
		{"nothing there", "http://127.0.0.1:1", remindertest.Token, "reach the Reminders service"},
		{"a password in the address", strings.Replace(mac.URL, "http://", "http://me:secret@", 1), remindertest.Token, "address"},
		{"something else", openai.URL, remindertest.Token, "isn't the Reminders service"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			status, st, raw := putReminders(t, app.URL, tc.url, tc.token)
			if status != http.StatusBadRequest || !strings.Contains(st.Error, tc.says) {
				t.Errorf("PUT = %d %s, want 400 saying %q", status, raw, tc.says)
			}
		})
	}
	if st := getRemindersStatus(t, app.URL); st.Reminders.Set {
		t.Errorf("a rejected connection was saved: %+v", st.Reminders)
	}
}

func TestRemindersSetByTheEnvironmentCantBeChangedInAdmin(t *testing.T) {
	mac := fakeMac(t)
	t.Setenv("REMINDERS_URL", mac.URL)
	t.Setenv("REMINDERS_TOKEN", remindertest.Token)
	openai, _ := fakeResponsesAPI(t, "ok")
	app := agentApp(t, true, "sk-test", openai.URL)

	if status, _, raw := putReminders(t, app.URL, mac.URL, remindertest.Token); status != http.StatusConflict {
		t.Errorf("PUT = %d %s, want 409", status, raw)
	}
	if status, raw := memoriesRequest(t, http.MethodDelete, app.URL+"/api/agent/auth/reminders", ""); status != http.StatusConflict {
		t.Errorf("DELETE = %d %s, want 409", status, raw)
	}
	if st := getRemindersStatus(t, app.URL).Reminders; !st.Set || !st.FromEnv || st.URL != mac.URL {
		t.Errorf("status = %+v, want set by the environment with its URL", st)
	}
}

func TestAdminCanSeeTheMacsListsToChooseFrom(t *testing.T) {
	noRemindersEnv(t)
	openai, _ := fakeResponsesAPI(t, "ok")
	app := agentApp(t, true, "sk-test", openai.URL)

	if status, raw := memoriesRequest(t, http.MethodGet, app.URL+"/api/agent/reminders/lists", ""); status != http.StatusConflict {
		t.Errorf("before connecting = %d %s, want 409", status, raw)
	}

	mac := fakeMac(t)
	putReminders(t, app.URL, mac.URL, remindertest.Token)
	status, raw := memoriesRequest(t, http.MethodGet, app.URL+"/api/agent/reminders/lists", "")
	var lists []struct{ ID, Title string }
	json.Unmarshal(raw, &lists)
	if status != http.StatusOK || len(lists) != 2 || lists[0].Title != "Groceries" || lists[1].Title != "Private" {
		t.Errorf("lists = %d %s, want Groceries and Private", status, raw)
	}

	mac.Close()
	if status, raw := memoriesRequest(t, http.MethodGet, app.URL+"/api/agent/reminders/lists", ""); status != http.StatusBadGateway || !strings.Contains(string(raw), "reach the Reminders service") {
		t.Errorf("with the Mac gone = %d %s, want 502 saying it couldn't reach it", status, raw)
	}
}

func TestZiggyCanReadASharedListOnceRemindersIsConnected(t *testing.T) {
	noRemindersEnv(t)
	openai := newFakeResponsesCalling(t, "get_lists", "{}", "Milk is on the list.")
	app := agentApp(t, true, "sk-test", openai.URL)
	mac := fakeMac(t)
	if status, _, raw := putReminders(t, app.URL, mac.URL, remindertest.Token); status != http.StatusOK {
		t.Fatalf("PUT = %d %s", status, raw)
	}
	shareLists(t, app.URL, "groc")

	postConverse(t, app, `{"conversation_id":"c","query":"what's on the grocery list?"}`)

	bodies := openai.requestBodies()
	if len(bodies) < 2 || !strings.Contains(bodies[1], "Milk") || strings.Contains(bodies[1], "Birthday gift") {
		t.Errorf("the tool result should show Groceries but not Private: %v", bodies)
	}
}

func TestZiggyIsOfferedNoListToolsWithoutReminders(t *testing.T) {
	noRemindersEnv(t)
	openai := newFakeResponsesCalling(t, "get_lists", "{}", "ok")
	app := agentApp(t, true, "sk-test", openai.URL)
	mac := fakeMac(t)
	putReminders(t, app.URL, mac.URL, remindertest.Token)
	memoriesRequest(t, http.MethodDelete, app.URL+"/api/agent/auth/reminders", "")

	postConverse(t, app, `{"conversation_id":"c","query":"what's on the grocery list?"}`)

	if bodies := openai.requestBodies(); len(bodies) == 0 || strings.Contains(bodies[0], `"name":"get_lists"`) {
		t.Errorf("get_lists was offered after disconnecting: %v", bodies)
	}
}
