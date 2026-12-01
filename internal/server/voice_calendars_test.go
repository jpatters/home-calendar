package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jpatters/home-calendar/internal/types"
)

// Calendar ids used by the tests; "gone" is never configured.
const (
	calEllie  = "cal-ellie"
	calSchool = "cal-school"
	calWork   = "cal-work"
	calFamily = "cal-family"
)

// calendarApp is voiceApp with four configured calendars, and Ellie (v1) and
// Dad (v2) heard and named.
func calendarApp(t *testing.T, openai *fakeResponses) (*httptest.Server, *testClock) {
	t.Helper()
	t.Setenv("OPENAI_API_KEY", "sk-test")
	t.Setenv("OPENAI_BASE_URL", openai.URL)
	t.Setenv("GOOGLE_SERVICE_ACCOUNT_JSON", "")
	clk := &testClock{now: time.Date(2026, 11, 27, 15, 0, 0, 0, time.UTC)}
	app := startAppWith(t, t.TempDir(), true, "", func(o *Options) {
		o.Now = clk.Now
		cfg := o.Config.Get()
		cfg.Calendars = []types.Calendar{
			{ID: calEllie, Name: "Ellie"}, {ID: calSchool, Name: "School"},
			{ID: calWork, Name: "Work"}, {ID: calFamily, Name: "Family"},
		}
		if _, err := o.Config.Replace(cfg); err != nil {
			t.Fatalf("Replace: %v", err)
		}
	})
	hear(t, app, ellieVoice)
	hear(t, app, samVoice)
	renameVoice(t, app, "v1", "Ellie")
	renameVoice(t, app, "v2", "Dad")
	return app, clk
}

func putCalendars(t *testing.T, app *httptest.Server, id string, ids ...string) (int, []byte) {
	t.Helper()
	body, _ := json.Marshal(map[string][]string{"calendars": ids})
	return memoriesRequest(t, http.MethodPut, app.URL+"/api/voices/"+id, string(body))
}

func mustPutCalendars(t *testing.T, app *httptest.Server, id string, ids ...string) {
	t.Helper()
	if status, raw := putCalendars(t, app, id, ids...); status != http.StatusOK {
		t.Fatalf("PUT calendars = %d %s", status, raw)
	}
}

func voiceByID(t *testing.T, app *httptest.Server, id string) voiceJSON {
	t.Helper()
	for _, v := range listVoices(t, app) {
		if v.ID == id {
			return v
		}
	}
	t.Fatalf("voice %s not listed", id)
	return voiceJSON{}
}

func TestACalendarListIsSavedForANamedVoiceAndListed(t *testing.T) {
	app, _ := calendarApp(t, newFakeResponses(t, "Hi."))

	status, raw := putCalendars(t, app, "v1", " "+calEllie+" ", calSchool, calEllie)

	if status != http.StatusOK {
		t.Fatalf("PUT calendars = %d %s", status, raw)
	}
	var v voiceJSON
	json.Unmarshal(raw, &v)
	if v.ID != "v1" || strings.Join(v.Calendars, ",") != calEllie+","+calSchool {
		t.Errorf("PUT returned %+v, want v1 with the two calendars once each", v)
	}
	if got := voiceByID(t, app, "v1").Calendars; strings.Join(got, ",") != calEllie+","+calSchool {
		t.Errorf("listed calendars = %v", got)
	}
	if got := voiceByID(t, app, "v2").Calendars; got == nil || len(got) != 0 {
		t.Errorf("Dad's calendars = %#v, want an empty list", got)
	}
}

func TestCalendarsCannotBeSavedForAnUnnamedOrUnknownVoice(t *testing.T) {
	app, _ := calendarApp(t, newFakeResponses(t, "Hi."))
	hear(t, app, []float32{0, 0, 1, 0})

	if status, raw := putCalendars(t, app, "v3", calWork); status != http.StatusBadRequest {
		t.Errorf("unnamed voice: PUT = %d %s, want 400", status, raw)
	}
	if status, raw := putCalendars(t, app, "v99", calWork); status != http.StatusNotFound {
		t.Errorf("unknown voice: PUT = %d %s, want 404", status, raw)
	}
	if status, raw := memoriesRequest(t, http.MethodPut, app.URL+"/api/voices/v1", `{"calendars":`); status != http.StatusBadRequest {
		t.Errorf("bad body: PUT = %d %s, want 400", status, raw)
	}
}

func TestMergingAndDeletingVoicesOverHTTPKeepAndDropCalendars(t *testing.T) {
	app, _ := calendarApp(t, newFakeResponses(t, "Hi."))
	mustPutCalendars(t, app, "v1", calEllie)
	mustPutCalendars(t, app, "v2", calWork)

	if status, raw := memoriesRequest(t, http.MethodPost, app.URL+"/api/voices/v1/merge", `{"into":"v2"}`); status != http.StatusNoContent {
		t.Fatalf("merge = %d %s", status, raw)
	}
	if got := voiceByID(t, app, "v2").Calendars; strings.Join(got, ",") != calWork+","+calEllie {
		t.Errorf("merged calendars = %v, want the union", got)
	}
	if status, raw := memoriesRequest(t, http.MethodDelete, app.URL+"/api/voices/v2", ""); status != http.StatusNoContent {
		t.Fatalf("delete = %d %s", status, raw)
	}
	if vs := listVoices(t, app); len(vs) != 0 {
		t.Errorf("voices after delete = %+v", vs)
	}
}

func askAloudAs(t *testing.T, app *httptest.Server, clk *testClock, voice []float32, conv string) {
	t.Helper()
	hear(t, app, voice)
	clk.Advance(time.Second)
	askAloud(t, app, conv)
}

func TestZiggyIsToldWhichCalendarsAreTheSpeakersOthersAndNobodys(t *testing.T) {
	openai := newFakeResponses(t, "Hi.")
	app, clk := calendarApp(t, openai)
	mustPutCalendars(t, app, "v1", calEllie, calSchool)
	mustPutCalendars(t, app, "v2", calWork)

	askAloudAs(t, app, clk, ellieVoice, "c1")

	told := toldIn(t, openai, 0)
	for _, want := range []string{
		"The person speaking sounds like Ellie (voice v1). Ellie's calendars are: Ellie, School. Calendars that belong to other people: Work. Calendars that belong to nobody in particular: Family. " +
			`When Ellie says "my" day, schedule, week or calendar, answer from Ellie's calendars and from the calendars that belong to nobody, and leave out events that are only on other people's calendars unless they ask for them.`,
	} {
		if !strings.Contains(told, want) {
			t.Errorf("Ziggy is told:\n%s\nwant it to contain:\n%s", told, want)
		}
	}
}

func TestACalendarThatNoLongerExistsIsLeftOutAndASharedOneCountsAsEachPersons(t *testing.T) {
	openai := newFakeResponses(t, "Hi.")
	app, clk := calendarApp(t, openai)
	mustPutCalendars(t, app, "v1", calEllie, "gone", calSchool)
	mustPutCalendars(t, app, "v2", "gone", calSchool, calWork)

	askAloudAs(t, app, clk, ellieVoice, "c1")

	told := toldIn(t, openai, 0)
	want := "Ellie's calendars are: Ellie, School. Calendars that belong to other people: Work. Calendars that belong to nobody in particular: Family. "
	if !strings.Contains(told, want) {
		t.Errorf("Ziggy is told:\n%s\nwant it to contain %q", told, want)
	}
	if strings.Contains(told, "gone") {
		t.Errorf("Ziggy is told about a stale calendar id:\n%s", told)
	}
}

func TestZiggyIsToldNothingAboutCalendarsForOtherSpeakers(t *testing.T) {
	openai := newFakeResponses(t, "Hi.")
	app, clk := calendarApp(t, openai)
	mustPutCalendars(t, app, "v1", calEllie)
	mustPutCalendars(t, app, "v2", "gone")
	hear(t, app, []float32{0, 0, 1, 0})
	clk.Advance(time.Second)

	askTyped(t, app, "typed")
	askAloud(t, app, "unnamed")
	askAloud(t, app, "unknown")
	askAloudAs(t, app, clk, samVoice, "no-calendars")

	for i := range 4 {
		told := toldIn(t, openai, i)
		for _, never := range []string{"'s calendars are:", "belong to", `"my" day`} {
			if strings.Contains(told, never) {
				t.Errorf("request %d told %q:\n%s", i, never, told)
			}
		}
	}
}

func TestTheOpeningInstructionsAreTheSameWithAndWithoutCalendarLinks(t *testing.T) {
	openai := newFakeResponses(t, "Hi.")
	app, clk := calendarApp(t, openai)
	askAloudAs(t, app, clk, ellieVoice, "c1")
	mustPutCalendars(t, app, "v1", calEllie, calSchool)
	askAloudAs(t, app, clk, ellieVoice, "c2")

	bodies := openai.requestBodies()
	if len(bodies) != 2 {
		t.Fatalf("model received %d requests, want 2", len(bodies))
	}
	opening := func(body string) string {
		var req struct {
			Input []json.RawMessage `json:"input"`
		}
		if err := json.Unmarshal([]byte(body), &req); err != nil || len(req.Input) == 0 {
			t.Fatalf("request %s: %v", body, err)
		}
		return string(req.Input[0])
	}
	if a, b := opening(bodies[0]), opening(bodies[1]); a != b {
		t.Errorf("opening instructions differ:\n%s\n%s", a, b)
	}
}
