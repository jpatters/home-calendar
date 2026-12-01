package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jpatters/home-calendar/internal/config"
	"github.com/jpatters/home-calendar/internal/diary"
	"github.com/jpatters/home-calendar/internal/hobbies"
	"github.com/jpatters/home-calendar/internal/memories"
	"github.com/jpatters/home-calendar/internal/secrets"
	"github.com/jpatters/home-calendar/internal/voices"
)

const nightlyEntry = `{"entry":"I read on my rug. Ellie asked about dinner.","biscuit":"Biscuit began a tunnel behind her wheel."}`

// fakeNightModel answers the two kinds of background request by the name of
// the structured output they ask for: a hobby's drawing or a diary entry. An
// empty reply for a kind is a 400. While a kind is held, its requests wait
// for the hold to close after arriving is signalled.
type fakeNightModel struct {
	*httptest.Server
	mu      sync.Mutex
	replies map[string]string
	holds   map[string]chan struct{}
	bodies  []map[string]any
	arrived chan string
}

func newFakeNightModel(t *testing.T, diaryReply string) *fakeNightModel {
	t.Helper()
	f := &fakeNightModel{
		replies: map[string]string{"hobby": beanbagDrawing, "diary": diaryReply},
		holds:   map[string]chan struct{}{},
		arrived: make(chan string, 16),
	}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body struct {
			Text struct {
				Format struct {
					Name string `json:"name"`
				} `json:"format"`
			} `json:"text"`
		}
		json.Unmarshal(raw, &body)
		var whole map[string]any
		json.Unmarshal(raw, &whole)
		kind := body.Text.Format.Name
		f.mu.Lock()
		f.bodies = append(f.bodies, whole)
		reply, hold := f.replies[kind], f.holds[kind]
		f.mu.Unlock()
		f.arrived <- kind
		if hold != nil {
			select {
			case <-hold:
			case <-r.Context().Done():
				return
			}
		}
		if reply == "" {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			io.WriteString(w, `{"error":{"message":"secret upstream detail","type":"invalid_request_error"}}`)
			return
		}
		final := fmt.Sprintf(`{"id":"resp_1","object":"response","created_at":1764200000,"status":"completed","model":"gpt-test","output":[{"type":"message","id":"msg_1","role":"assistant","status":"completed","content":[{"type":"output_text","text":%q,"annotations":[]}]}]}`, reply)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "event: response.completed\ndata: {\"type\":\"response.completed\",\"sequence_number\":0,\"response\":%s}\n\n", final)
	}))
	t.Cleanup(f.Close)
	return f
}

func (f *fakeNightModel) hold(kind string) chan struct{} {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.holds[kind] = make(chan struct{})
	return f.holds[kind]
}

func (f *fakeNightModel) setReply(kind, reply string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.replies[kind] = reply
}

// asked is how many requests of kind the model has received.
func (f *fakeNightModel) asked(kind string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, b := range f.bodies {
		text, _ := b["text"].(map[string]any)
		format, _ := text["format"].(map[string]any)
		if format["name"] == kind {
			n++
		}
	}
	return n
}

// lastDiaryRequest is everything the latest diary request told the model.
func (f *fakeNightModel) lastDiaryRequest() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := len(f.bodies) - 1; i >= 0; i-- {
		text, _ := f.bodies[i]["text"].(map[string]any)
		format, _ := text["format"].(map[string]any)
		if format["name"] == "diary" {
			raw, _ := json.Marshal(f.bodies[i]["input"])
			return string(raw)
		}
	}
	return ""
}

type diaryApp struct {
	srv   *Server
	app   *httptest.Server
	dir   string
	clk   *testClock
	model *fakeNightModel
}

// newDiaryApp is a server whose agent is enabled with apiKey against model, its
// clock at now and its diary schedule ticking every every (never, when zero).
func newDiaryApp(t *testing.T, apiKey string, model *fakeNightModel, now time.Time, every time.Duration, edit ...func(*Options)) diaryApp {
	t.Helper()
	t.Setenv("OPENAI_API_KEY", apiKey)
	t.Setenv("OPENAI_BASE_URL", model.URL)
	t.Setenv("GOOGLE_SERVICE_ACCOUNT_JSON", "")
	dir := t.TempDir()
	clk := &testClock{now: now}
	srv, app := startServerWith(t, dir, true, "", func(o *Options) {
		o.Now = clk.Now
		o.hobbyEvery = time.Hour
		o.diaryEvery = every
		if every == 0 {
			o.diaryEvery = time.Hour
		}
		for _, e := range edit {
			e(o)
		}
	})
	return diaryApp{srv: srv, app: app, dir: dir, clk: clk, model: model}
}

// at is a time on 2026-11-29 (or a day later) in the server's local zone.
func at(day, hour, minute int) time.Time {
	return time.Date(2026, 11, day, hour, minute, 0, 0, time.Local)
}

func (d diaryApp) entries(t *testing.T) []diary.Entry {
	t.Helper()
	return d.srv.diary.List()
}

func (d diaryApp) logOne(t *testing.T, when time.Time, speaker, heard, reply string) {
	t.Helper()
	if err := d.srv.diary.AddLog(diary.LogItem{At: when, Speaker: speaker, Heard: heard, Reply: reply}); err != nil {
		t.Fatal(err)
	}
}

func setQuietHours(t *testing.T, d diaryApp, start, end string) {
	t.Helper()
	cfg := d.srv.cfg.Get()
	cfg.Agent.QuietStart, cfg.Agent.QuietEnd = start, end
	if _, err := d.srv.cfg.Replace(cfg); err != nil {
		t.Fatal(err)
	}
}

// --- what is kept of each conversation ---

func converseApp(t *testing.T, reply string) (*Server, *httptest.Server, *testClock) {
	t.Helper()
	openai := newFakeResponses(t, reply)
	t.Setenv("OPENAI_API_KEY", "sk-test")
	t.Setenv("OPENAI_BASE_URL", openai.URL)
	t.Setenv("GOOGLE_SERVICE_ACCOUNT_JSON", "")
	clk := &testClock{now: time.Date(2026, 11, 27, 15, 0, 0, 0, time.UTC)}
	srv, app := startServerWith(t, t.TempDir(), true, "", func(o *Options) { o.Now = clk.Now })
	return srv, app, clk
}

func TestASpokenTurnWithANamedVoiceIsLoggedWithTheName(t *testing.T) {
	srv, app, clk := converseApp(t, "Pasta, I think.")
	hear(t, app, ellieVoice)
	renameVoice(t, app, "v1", "Ellie")
	hear(t, app, ellieVoice)

	postConverse(t, app, `{"conversation_id":"c1","query":"  what's for dinner  ","device_id":"echo"}`)

	srv.waitForLog()
	log := srv.diary.Log(clk.Now())
	if len(log) != 1 || log[0].Speaker != "Ellie" || log[0].Heard != "what's for dinner" || log[0].Reply != "Pasta, I think." || !log[0].At.Equal(clk.Now()) {
		t.Errorf("log = %+v, want one item from Ellie", log)
	}
}

func TestASpokenTurnWithAnUnnamedVoiceIsLoggedWithoutAName(t *testing.T) {
	srv, app, clk := converseApp(t, "Pasta, I think.")
	hear(t, app, samVoice)

	postConverse(t, app, `{"conversation_id":"c1","query":"what's for dinner","device_id":"echo"}`)

	srv.waitForLog()
	log := srv.diary.Log(clk.Now())
	if len(log) != 1 || log[0].Speaker != "" || log[0].Heard != "what's for dinner" {
		t.Errorf("log = %+v, want one item with nobody named", log)
	}
}

func TestATypedTurnIsLoggedWithoutAName(t *testing.T) {
	srv, app, clk := converseApp(t, "Pasta, I think.")
	hear(t, app, ellieVoice)
	renameVoice(t, app, "v1", "Ellie")
	hear(t, app, ellieVoice)

	postConverse(t, app, `{"conversation_id":"c1","query":"what's for dinner"}`)

	srv.waitForLog()
	log := srv.diary.Log(clk.Now())
	if len(log) != 1 || log[0].Speaker != "" {
		t.Errorf("log = %+v, want one item with nobody named, as a typed turn has no speaker", log)
	}
}

func TestAStreamedTurnIsLoggedWithItsWholeReply(t *testing.T) {
	srv, app, clk := converseApp(t, "Pasta, I think.")

	resp, err := http.Post(app.URL+"/api/agent/converse", "application/json", strings.NewReader(`{"conversation_id":"c1","query":"what's for dinner","stream":true}`))
	if err != nil {
		t.Fatal(err)
	}
	io.Copy(io.Discard, resp.Body)
	resp.Body.Close()

	srv.waitForLog()
	if log := srv.diary.Log(clk.Now()); len(log) != 1 || log[0].Reply != "Pasta, I think." {
		t.Errorf("log = %+v, want the whole reply", log)
	}
}

func TestATurnThatFailedIsNotLogged(t *testing.T) {
	srv, app, clk := converseApp(t, "")

	status, body := postConverse(t, app, `{"conversation_id":"c1","query":"what's for dinner"}`)

	if status != http.StatusOK || body["output"] == "" {
		t.Fatalf("converse = %d %v, want an apology", status, body)
	}
	srv.waitForLog()
	if log := srv.diary.Log(clk.Now()); len(log) != 0 {
		t.Errorf("log = %+v, want nothing from a failed turn", log)
	}
}

func TestATurnWhileZiggyIsSwitchedOffIsNotLogged(t *testing.T) {
	openai := newFakeResponses(t, "Hi.")
	t.Setenv("OPENAI_API_KEY", "sk-test")
	t.Setenv("OPENAI_BASE_URL", openai.URL)
	srv, app := startServerWith(t, t.TempDir(), false, "", nil)

	postConverse(t, app, `{"conversation_id":"c1","query":"hello"}`)

	srv.waitForLog()
	if log := srv.diary.Log(time.Now()); len(log) != 0 {
		t.Errorf("log = %+v, want nothing while Ziggy is off", log)
	}
}

// --- the diary date and the schedule ---

func TestZiggyWritesOneEntryAfterDarkAndNoSecondForTheSameDate(t *testing.T) {
	model := newFakeNightModel(t, nightlyEntry)
	d := newDiaryApp(t, "sk-test", model, at(29, 22, 5), 0)
	d.logOne(t, at(29, 18, 30), "Ellie", "what's for dinner", "Pasta.")

	d.srv.writeDiaryIfDue(context.Background())
	d.srv.writeDiaryIfDue(context.Background())
	d.clk.Advance(3*time.Hour + 55*time.Minute) // 02:00 the next morning, the same night
	d.srv.writeDiaryIfDue(context.Background())

	got := d.entries(t)
	if len(got) != 1 || got[0].Date != "2026-11-29" || got[0].Text != "I read on my rug. Ellie asked about dinner." || got[0].Biscuit != "Biscuit began a tunnel behind her wheel." {
		t.Errorf("entries = %+v, want one for Sunday", got)
	}
	if !got[0].Written.Equal(at(29, 22, 5)) {
		t.Errorf("written = %v, want when it was written", got[0].Written)
	}
	if n := model.asked("diary"); n != 1 {
		t.Errorf("model asked %d times, want once", n)
	}
	if left := d.srv.diary.Log(d.clk.Now()); len(left) != 0 {
		t.Errorf("log = %+v, want the covered conversation gone", left)
	}
	asked := model.lastDiaryRequest()
	for _, want := range []string{"what's for dinner", "Pasta.", "Ellie", "Sunday 2026-11-29"} {
		if !strings.Contains(asked, want) {
			t.Errorf("the request doesn't carry %q: %s", want, asked)
		}
	}
}

func TestTheNextNightGetsItsOwnEntry(t *testing.T) {
	model := newFakeNightModel(t, nightlyEntry)
	d := newDiaryApp(t, "sk-test", model, at(29, 22, 5), 0)
	d.srv.writeDiaryIfDue(context.Background())

	d.clk.Advance(24 * time.Hour)
	d.srv.writeDiaryIfDue(context.Background())

	got := d.entries(t)
	if len(got) != 2 || got[0].Date != "2026-11-29" || got[1].Date != "2026-11-30" {
		t.Errorf("entries = %+v, want one for each night", got)
	}
	if asked := model.lastDiaryRequest(); !strings.Contains(asked, "I read on my rug.") || !strings.Contains(asked, "Biscuit began a tunnel") {
		t.Errorf("the second night's request doesn't carry the first entry and its Biscuit line: %s", asked)
	}
}

func TestZiggyWritesNothingByDay(t *testing.T) {
	model := newFakeNightModel(t, nightlyEntry)
	d := newDiaryApp(t, "sk-test", model, at(29, 15, 0), 0)

	d.srv.writeDiaryIfDue(context.Background())

	if n := model.asked("diary"); n != 0 || len(d.entries(t)) != 0 {
		t.Errorf("model asked %d times, %d entries, want nothing by day", n, len(d.entries(t)))
	}
}

func TestANightThatStartsAfterMidnightIsOneEntryForTheDayBefore(t *testing.T) {
	model := newFakeNightModel(t, nightlyEntry)
	d := newDiaryApp(t, "sk-test", model, at(30, 0, 30), 0)
	setQuietHours(t, d, "01:00", "06:00")

	d.srv.writeDiaryIfDue(context.Background()) // 00:30, still awake
	d.clk.Advance(40 * time.Minute)             // 01:10
	d.srv.writeDiaryIfDue(context.Background())
	d.clk.Advance(4 * time.Hour) // 05:10
	d.srv.writeDiaryIfDue(context.Background())

	got := d.entries(t)
	if len(got) != 1 || got[0].Date != "2026-11-29" {
		t.Errorf("entries = %+v, want a single entry for the day that ended at midnight", got)
	}
	if n := model.asked("diary"); n != 1 {
		t.Errorf("model asked %d times, want once", n)
	}
}

func TestZiggyWritesNothingWhenSwitchedOffOrNotSetUp(t *testing.T) {
	model := newFakeNightModel(t, nightlyEntry)
	notReady := newDiaryApp(t, "", model, at(29, 22, 5), 0)
	notReady.srv.writeDiaryIfDue(context.Background())

	off := newDiaryApp(t, "sk-test", model, at(29, 22, 5), 0)
	cfg := off.srv.cfg.Get()
	cfg.Agent.Enabled = false
	off.srv.cfg.Replace(cfg)
	off.srv.writeDiaryIfDue(context.Background())

	if n := model.asked("diary"); n != 0 {
		t.Errorf("model asked %d times, want none", n)
	}
}

func TestAFailedNightIsRetriedAtMostOnceAnHourWhileItIsStillDark(t *testing.T) {
	model := newFakeNightModel(t, "")
	d := newDiaryApp(t, "sk-test", model, at(30, 1, 0), 0)
	run := func() { d.srv.writeDiaryIfDue(context.Background()) }

	run()
	run()
	d.clk.Advance(59 * time.Minute)
	run()
	if n := model.asked("diary"); n != 1 {
		t.Fatalf("model asked %d times in the first hour, want one attempt", n)
	}
	d.clk.Advance(2 * time.Minute) // 02:01
	run()
	if n := model.asked("diary"); n != 2 {
		t.Errorf("model asked %d times an hour after the failure, want a second attempt", n)
	}
	model.setReply("diary", nightlyEntry)
	d.clk.Advance(61 * time.Minute) // 03:02
	run()

	if got := d.entries(t); len(got) != 1 || got[0].Date != "2026-11-29" {
		t.Errorf("entries = %+v, want the entry once the model works", got)
	}
}

func TestANightThatEndsWithoutAnEntryLeavesItsConversationsForTheNext(t *testing.T) {
	model := newFakeNightModel(t, "")
	d := newDiaryApp(t, "sk-test", model, at(29, 22, 5), 0)
	d.logOne(t, at(29, 18, 30), "Ellie", "tell me a story about a fox", "Once there was a fox.")
	d.srv.writeDiaryIfDue(context.Background())
	d.clk.Advance(9 * time.Hour) // 07:05, the night is over
	d.srv.writeDiaryIfDue(context.Background())
	if n := model.asked("diary"); n != 1 || len(d.entries(t)) != 0 {
		t.Fatalf("model asked %d times, %d entries, want a failed attempt and no more", n, len(d.entries(t)))
	}
	d.logOne(t, at(30, 17, 0), "Sam", "what's the score", "Three to two.")

	model.setReply("diary", nightlyEntry)
	d.clk.Advance(15 * time.Hour) // 22:05 the next night
	d.srv.writeDiaryIfDue(context.Background())

	got := d.entries(t)
	if len(got) != 1 || got[0].Date != "2026-11-30" {
		t.Fatalf("entries = %+v, want the next night's entry", got)
	}
	asked := model.lastDiaryRequest()
	if !strings.Contains(asked, "a story about a fox") || !strings.Contains(asked, "the score") {
		t.Errorf("the next night's request doesn't carry both days' conversations: %s", asked)
	}
	if left := d.srv.diary.Log(d.clk.Now()); len(left) != 0 {
		t.Errorf("log = %+v, want both days' conversations covered", left)
	}
}

func TestAConversationDuringTheWritingIsLeftForTheNextEntry(t *testing.T) {
	model := newFakeNightModel(t, nightlyEntry)
	release := model.hold("diary")
	d := newDiaryApp(t, "sk-test", model, at(29, 22, 5), 0)
	d.logOne(t, at(29, 18, 30), "Ellie", "before", "ok")
	done := make(chan struct{})
	go func() {
		defer close(done)
		d.srv.writeDiaryIfDue(context.Background())
	}()
	<-model.arrived

	d.logOne(t, at(29, 22, 6), "Sam", "during", "ok")
	close(release)
	<-done

	left := d.srv.diary.Log(d.clk.Now())
	if len(left) != 1 || left[0].Heard != "during" {
		t.Errorf("log = %+v, want only the conversation that came during the writing", left)
	}
}

func TestADeletedEntryIsNotWrittenAgainTheSameNight(t *testing.T) {
	model := newFakeNightModel(t, nightlyEntry)
	d := newDiaryApp(t, "sk-test", model, at(29, 22, 5), 0)
	d.srv.writeDiaryIfDue(context.Background())
	if status, raw := hobbyRequest(t, http.MethodDelete, d.app.URL+"/api/diary/2026-11-29"); status != http.StatusNoContent {
		t.Fatalf("DELETE = %d %s", status, raw)
	}

	d.clk.Advance(30 * time.Minute)
	d.srv.writeDiaryIfDue(context.Background())

	if n := model.asked("diary"); n != 1 || len(d.entries(t)) != 0 {
		t.Errorf("model asked %d times, %d entries, want the deleted entry left deleted", n, len(d.entries(t)))
	}
	d.clk.Advance(24 * time.Hour)
	d.srv.writeDiaryIfDue(context.Background())
	if got := d.entries(t); len(got) != 1 || got[0].Date != "2026-11-30" {
		t.Errorf("entries = %+v, want the next night's entry", got)
	}
}

func TestTheScheduleChecksOnItsOwn(t *testing.T) {
	model := newFakeNightModel(t, nightlyEntry)
	d := newDiaryApp(t, "sk-test", model, at(29, 22, 5), 5*time.Millisecond)

	deadline := time.Now().Add(5 * time.Second)
	for !d.srv.diary.Has("2026-11-29") && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}

	if !d.srv.diary.Has("2026-11-29") {
		t.Error("the schedule never wrote the entry")
	}
}

// --- sharing the model with hobby invention ---

func TestTheDiaryIsNotWrittenWhileAHobbyIsBeingInvented(t *testing.T) {
	model := newFakeNightModel(t, nightlyEntry)
	release := model.hold("hobby")
	d := newDiaryApp(t, "sk-test", model, at(29, 22, 5), 0)
	inventing := make(chan struct{})
	go func() {
		defer close(inventing)
		d.srv.inventIfDue(context.Background())
	}()
	<-model.arrived

	d.srv.writeDiaryIfDue(context.Background())

	if n := model.asked("diary"); n != 0 {
		t.Errorf("model asked for the diary %d times while a hobby was being invented, want none", n)
	}
	close(release)
	<-inventing
	d.srv.writeDiaryIfDue(context.Background())
	if n := model.asked("diary"); n != 1 {
		t.Errorf("model asked for the diary %d times once the hobbies were done, want once", n)
	}
}

func TestNoHobbyIsInventedWhileTheDiaryIsBeingWritten(t *testing.T) {
	model := newFakeNightModel(t, nightlyEntry)
	release := model.hold("diary")
	d := newDiaryApp(t, "sk-test", model, at(29, 22, 5), 0)
	writing := make(chan struct{})
	go func() {
		defer close(writing)
		d.srv.writeDiaryIfDue(context.Background())
	}()
	<-model.arrived

	d.srv.inventIfDue(context.Background())
	status, raw := hobbyRequest(t, http.MethodPost, d.app.URL+"/api/hobbies/invent")

	if n := model.asked("hobby"); n != 0 {
		t.Errorf("model asked for a hobby %d times while the diary was being written, want none", n)
	}
	if status != http.StatusConflict {
		t.Errorf("POST invent = %d %s, want 409", status, raw)
	} else {
		errorSentence(t, raw)
	}
	close(release)
	<-writing
}

// --- admin ---

func getEntries(t *testing.T, d diaryApp) []diary.Entry {
	t.Helper()
	status, raw := hobbyRequest(t, http.MethodGet, d.app.URL+"/api/diary")
	if status != http.StatusOK {
		t.Fatalf("GET /api/diary = %d %s", status, raw)
	}
	var body struct {
		Entries []diary.Entry `json:"entries"`
	}
	if err := json.Unmarshal(raw, &body); err != nil || body.Entries == nil {
		t.Fatalf("GET /api/diary = %s, want {\"entries\": [...]}", raw)
	}
	return body.Entries
}

func TestTheEntriesAreListedNewestFirst(t *testing.T) {
	d := newDiaryApp(t, "sk-test", newFakeNightModel(t, nightlyEntry), at(30, 15, 0), 0)
	if got := getEntries(t, d); len(got) != 0 {
		t.Errorf("a fresh diary lists %+v", got)
	}
	for _, date := range []string{"2026-11-27", "2026-11-28", "2026-11-29"} {
		if err := d.srv.diary.Add(diary.Entry{Date: date, Text: "Text " + date, Biscuit: "Biscuit " + date, Written: at(29, 22, 0)}, nil); err != nil {
			t.Fatal(err)
		}
	}

	got := getEntries(t, d)

	if len(got) != 3 || got[0].Date != "2026-11-29" || got[2].Date != "2026-11-27" || got[0].Text != "Text 2026-11-29" || got[0].Biscuit != "Biscuit 2026-11-29" {
		t.Errorf("entries = %+v, want newest first with text and Biscuit line", got)
	}
}

func TestTheConversationLogIsNeverShown(t *testing.T) {
	d := newDiaryApp(t, "sk-test", newFakeNightModel(t, nightlyEntry), at(29, 20, 0), 0)
	d.logOne(t, at(29, 19, 0), "Ellie", "my secret question", "my secret answer")
	conn, ctx := dialWS(t, d.app)
	_, snapshot, err := conn.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}

	_, entries := hobbyRequest(t, http.MethodGet, d.app.URL+"/api/diary")
	_, cfg := hobbyRequest(t, http.MethodGet, d.app.URL+"/api/config")
	_, agentState := hobbyRequest(t, http.MethodGet, d.app.URL+"/api/agent")

	for name, body := range map[string][]byte{"diary": entries, "config": cfg, "agent": agentState, "snapshot frame": snapshot} {
		if strings.Contains(string(body), "secret") {
			t.Errorf("%s shows the conversation log: %s", name, body)
		}
	}
}

func TestDeletingAnEntryRemovesItAndAnUnknownDateIsNotFound(t *testing.T) {
	d := newDiaryApp(t, "sk-test", newFakeNightModel(t, nightlyEntry), at(30, 15, 0), 0)
	d.srv.diary.Add(diary.Entry{Date: "2026-11-28", Text: "Text.", Biscuit: "Biscuit.", Written: at(28, 22, 0)}, nil)

	status, raw := hobbyRequest(t, http.MethodDelete, d.app.URL+"/api/diary/2026-11-28")
	if status != http.StatusNoContent {
		t.Fatalf("DELETE = %d %s, want 204", status, raw)
	}
	status, raw = hobbyRequest(t, http.MethodDelete, d.app.URL+"/api/diary/2026-11-28")

	if status != http.StatusNotFound {
		t.Errorf("DELETE again = %d %s, want 404", status, raw)
	} else {
		errorSentence(t, raw)
	}
	if got := getEntries(t, d); len(got) != 0 {
		t.Errorf("entries = %+v, want none", got)
	}
}

func TestWritingTodaysEntryNowWorksByDayAndAnswersWithIt(t *testing.T) {
	model := newFakeNightModel(t, nightlyEntry)
	d := newDiaryApp(t, "sk-test", model, at(29, 15, 0), 0)
	d.logOne(t, at(29, 12, 0), "Ellie", "what's for dinner", "Pasta.")

	status, raw := hobbyRequest(t, http.MethodPost, d.app.URL+"/api/diary/write")

	if status != http.StatusOK {
		t.Fatalf("POST write = %d %s", status, raw)
	}
	var made diary.Entry
	json.Unmarshal(raw, &made)
	if made.Date != "2026-11-29" || made.Text == "" || made.Biscuit == "" {
		t.Errorf("answered %+v, want the new entry", made)
	}
	if got := getEntries(t, d); len(got) != 1 || got[0].Date != "2026-11-29" {
		t.Errorf("entries = %+v, want it kept", got)
	}
	if left := d.srv.diary.Log(d.clk.Now()); len(left) != 0 {
		t.Errorf("log = %+v, want the covered conversation gone", left)
	}
}

func TestWritingTodaysEntryNowIsRefusedWhenThatDateHasOne(t *testing.T) {
	model := newFakeNightModel(t, nightlyEntry)
	d := newDiaryApp(t, "sk-test", model, at(29, 15, 0), 0)
	d.srv.diary.Add(diary.Entry{Date: "2026-11-29", Text: "Text.", Biscuit: "Biscuit.", Written: at(29, 14, 0)}, nil)

	status, raw := hobbyRequest(t, http.MethodPost, d.app.URL+"/api/diary/write")

	if status != http.StatusConflict {
		t.Errorf("POST write = %d %s, want 409", status, raw)
	} else if msg := errorSentence(t, raw); !strings.Contains(msg, "already") {
		t.Errorf("error = %q, want it to say the day has an entry", msg)
	}
	if n := model.asked("diary"); n != 0 {
		t.Errorf("model asked %d times, want none", n)
	}
}

func TestWritingTodaysEntryNowNeedsZiggySetUp(t *testing.T) {
	d := newDiaryApp(t, "", newFakeNightModel(t, nightlyEntry), at(29, 15, 0), 0)

	status, raw := hobbyRequest(t, http.MethodPost, d.app.URL+"/api/diary/write")

	if status != http.StatusServiceUnavailable {
		t.Errorf("POST write = %d %s, want 503", status, raw)
	} else {
		errorSentence(t, raw)
	}
}

func TestWritingTodaysEntryNowWhileOneIsUnderwayIsAConflict(t *testing.T) {
	model := newFakeNightModel(t, nightlyEntry)
	release := model.hold("diary")
	d := newDiaryApp(t, "sk-test", model, at(29, 15, 0), 0)
	first := make(chan int)
	go func() {
		status, _ := hobbyRequest(t, http.MethodPost, d.app.URL+"/api/diary/write")
		first <- status
	}()
	<-model.arrived

	status, raw := hobbyRequest(t, http.MethodPost, d.app.URL+"/api/diary/write")

	if status != http.StatusConflict {
		t.Errorf("second POST = %d %s, want 409", status, raw)
	} else {
		errorSentence(t, raw)
	}
	close(release)
	if got := <-first; got != http.StatusOK {
		t.Errorf("first POST = %d, want 200", got)
	}
	if n := model.asked("diary"); n != 1 {
		t.Errorf("model asked %d times, want once", n)
	}
}

func TestWritingTodaysEntryNowWhileAHobbyIsBeingInventedIsAConflict(t *testing.T) {
	model := newFakeNightModel(t, nightlyEntry)
	release := model.hold("hobby")
	d := newDiaryApp(t, "sk-test", model, at(29, 15, 0), 0)
	inventing := make(chan struct{})
	go func() {
		defer close(inventing)
		d.srv.inventIfDue(context.Background())
	}()
	<-model.arrived

	status, raw := hobbyRequest(t, http.MethodPost, d.app.URL+"/api/diary/write")

	if status != http.StatusConflict {
		t.Errorf("POST write = %d %s, want 409", status, raw)
	} else {
		errorSentence(t, raw)
	}
	close(release)
	<-inventing
}

func TestAnEntryThatFailsOrIsUnusableIsABadGateway(t *testing.T) {
	cases := map[string]string{
		"model failed": "",
		"not JSON":     "Dear diary.",
		"blank entry":  `{"entry":" ","biscuit":"Biscuit slept."}`,
	}
	for name, reply := range cases {
		t.Run(name, func(t *testing.T) {
			d := newDiaryApp(t, "sk-test", newFakeNightModel(t, reply), at(29, 15, 0), 0)

			status, raw := hobbyRequest(t, http.MethodPost, d.app.URL+"/api/diary/write")

			if status != http.StatusBadGateway {
				t.Fatalf("POST write = %d %s, want 502", status, raw)
			}
			errorSentence(t, raw)
			if got := d.entries(t); len(got) != 0 {
				t.Errorf("entries = %+v, want none kept", got)
			}
		})
	}
}

func TestAFailedWriteFromAdminKeepsTheLogAndIsNotHeldAgainstTheSchedule(t *testing.T) {
	model := newFakeNightModel(t, "")
	d := newDiaryApp(t, "sk-test", model, at(29, 15, 0), 0)
	d.logOne(t, at(29, 12, 0), "Ellie", "hello", "Hi.")
	hobbyRequest(t, http.MethodPost, d.app.URL+"/api/diary/write")

	if left := d.srv.diary.Log(d.clk.Now()); len(left) != 1 {
		t.Errorf("log = %+v, want it kept after a failed write", left)
	}
	if !d.srv.diary.LastFailure().IsZero() {
		t.Error("a failed write from admin was held against the schedule")
	}
}

// --- startup ---

func TestStartupNeedsADiary(t *testing.T) {
	dir := t.TempDir()
	store, _ := config.Open(filepath.Join(dir, "config.json"))
	sec, _ := secrets.Open(filepath.Join(dir, "secrets.json"))
	mem, _ := memories.Open(filepath.Join(dir, "memories.json"))
	vs, _ := voices.Open(filepath.Join(dir, "voices.json"))
	hs, _ := hobbies.Open(filepath.Join(dir, "hobbies.json"))

	if _, _, err := New(context.Background(), Options{Config: store, Secrets: sec, Memories: mem, Voices: vs, Hobbies: hs}); err == nil {
		t.Error("New err = nil, want it to refuse to start without a diary")
	}
}

func TestTheDiaryFileIsPrivateBesideTheConfig(t *testing.T) {
	d := newDiaryApp(t, "sk-test", newFakeNightModel(t, nightlyEntry), at(29, 15, 0), 0)
	d.logOne(t, at(29, 12, 0), "Ellie", "hello", "Hi.")

	info, err := os.Stat(filepath.Join(d.dir, "diary.json"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("diary.json mode = %v, want 0600", info.Mode().Perm())
	}
}

func TestZiggyCanReadHisDiaryOnTheNextTurn(t *testing.T) {
	openai := newFakeResponsesCalling(t, "get_diary", `{"days":null}`, "I read a lot.")
	t.Setenv("OPENAI_API_KEY", "sk-test")
	t.Setenv("OPENAI_BASE_URL", openai.URL)
	t.Setenv("GOOGLE_SERVICE_ACCOUNT_JSON", "")
	srv, app := startServerWith(t, t.TempDir(), true, "", nil)
	srv.diary.Add(diary.Entry{Date: "2026-11-28", Text: "I watched the snow.", Biscuit: "Biscuit found a seed.", Written: at(28, 22, 0)}, nil)

	status, body := postConverse(t, app, `{"conversation_id":"c1","query":"what did you do yesterday"}`)

	if status != http.StatusOK || body["output"] != "I read a lot." {
		t.Fatalf("converse = %d %v", status, body)
	}
	found := false
	for _, tool := range openai.lastTools() {
		found = found || tool == "get_diary"
	}
	if !found {
		t.Errorf("tools offered = %v, want get_diary", openai.lastTools())
	}
	if bodies := openai.requestBodies(); len(bodies) < 2 || !strings.Contains(bodies[1], "I watched the snow.") {
		t.Errorf("the model wasn't given the diary's answer: %v", bodies)
	}
}
