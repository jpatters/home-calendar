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

	"github.com/coder/websocket"

	"github.com/jpatters/home-calendar/internal/config"
	"github.com/jpatters/home-calendar/internal/hobbies"
	"github.com/jpatters/home-calendar/internal/memories"
	"github.com/jpatters/home-calendar/internal/secrets"
	"github.com/jpatters/home-calendar/internal/types"
	"github.com/jpatters/home-calendar/internal/voices"
)

const beanbagDrawing = `{"name":"Juggling","doing":"juggling three beanbags","posture":"stand","spot":"middle",` +
	`"palette":[{"key":"1","color":"#d83b3b"},{"key":"2","color":"#4f86c6"},{"key":"3","color":"#f2c14e"}],` +
	`"frames":[` +
	`["....11......","...1111.....","....11......","..........2.",".........222","..........2.","............",".3..........","333.........",".3..kk..kk.."],` +
	`["......22....",".....2222...","......22....","..1.........",".111........","..1.........","............",".........3..","........333.","..kk..kk.3.."]]}`

// fakeHobbyModel answers every POST /responses by streaming reply as the
// model's message, or with a 400 when reply is empty. When hold is set, each
// request waits for it to close after arriving is signalled.
type fakeHobbyModel struct {
	*httptest.Server
	mu      sync.Mutex
	bodies  []map[string]any
	arrived chan struct{}
	hold    chan struct{}
}

func newFakeHobbyModel(t *testing.T, reply string) *fakeHobbyModel {
	t.Helper()
	f := &fakeHobbyModel{arrived: make(chan struct{}, 8)}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		json.Unmarshal(raw, &body)
		f.mu.Lock()
		f.bodies = append(f.bodies, body)
		n := len(f.bodies)
		hold := f.hold
		f.mu.Unlock()
		f.arrived <- struct{}{}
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
		// Each later drawing is named apart, as a real model's would be.
		reply := reply
		if n > 1 {
			reply = strings.Replace(reply, `"name":"Juggling"`, fmt.Sprintf(`"name":"Juggling %d"`, n), 1)
		}
		final := fmt.Sprintf(`{"id":"resp_1","object":"response","created_at":1764200000,"status":"completed","model":"gpt-test","output":[{"type":"message","id":"msg_1","role":"assistant","status":"completed","content":[{"type":"output_text","text":%q,"annotations":[]}]}]}`, reply)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "event: response.completed\ndata: {\"type\":\"response.completed\",\"sequence_number\":0,\"response\":%s}\n\n", final)
	}))
	t.Cleanup(f.Close)
	return f
}

func (f *fakeHobbyModel) requests() []map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]map[string]any(nil), f.bodies...)
}

func (f *fakeHobbyModel) holdRequests() chan struct{} {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.hold = make(chan struct{})
	return f.hold
}

type hobbyApp struct {
	srv     *Server
	app     *httptest.Server
	dir     string
	hobbies *hobbies.Store
}

// newHobbyApp is a server whose agent is enabled with apiKey against
// modelURL, its clock fixed at now and its schedule ticking every every
// (never, when zero). seeded hobbies are in its file before it starts.
func newHobbyApp(t *testing.T, apiKey, modelURL string, now time.Time, every time.Duration, seeded ...types.InventedHobby) hobbyApp {
	t.Helper()
	t.Setenv("OPENAI_API_KEY", apiKey)
	t.Setenv("OPENAI_BASE_URL", modelURL)
	t.Setenv("GOOGLE_SERVICE_ACCOUNT_JSON", "")
	dir := t.TempDir()
	if len(seeded) > 0 {
		raw, _ := json.Marshal(map[string]any{"hobbies": seeded, "nextId": len(seeded)})
		if err := os.WriteFile(filepath.Join(dir, "hobbies.json"), raw, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	srv, app := startServerWith(t, dir, true, "", func(o *Options) {
		o.Now = func() time.Time { return now }
		o.hobbyEvery = every
		if every == 0 {
			o.hobbyEvery = time.Hour
		}
	})
	return hobbyApp{srv: srv, app: app, dir: dir, hobbies: srv.hobbies}
}

func seededHobby(id, name string, created time.Time) types.InventedHobby {
	return types.InventedHobby{
		ID: id, Name: name, Doing: "juggling three beanbags", Posture: "stand", Spot: "middle",
		Palette: map[string]string{"1": "#d83b3b", "2": "#4f86c6", "3": "#f2c14e"},
		Frames: [][]string{
			{"....11......", "...1111.....", "....11......", "..........2.", ".........222", "..........2.", "............", ".3..........", "333.........", ".3..kk..kk.."},
			{"......22....", ".....2222...", "......22....", "..1.........", ".111........", "..1.........", "............", ".........3..", "........333.", "..kk..kk.3.."},
		},
		Created: created,
	}
}

// threeAM is in the default quiet hours.
var threeAM = time.Date(2026, 11, 29, 3, 0, 0, 0, time.Local)

func hobbyRequest(t *testing.T, method, url string) (int, []byte) {
	t.Helper()
	req, _ := http.NewRequest(method, url, nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, raw
}

// nextHobbiesFrame reads frames until a hobbies frame.
func nextHobbiesFrame(t *testing.T, ctx context.Context, conn *websocket.Conn) Frame {
	t.Helper()
	for {
		if f := readFrame(t, ctx, conn); f.Type == "hobbies" {
			return f
		}
	}
}

func errorSentence(t *testing.T, raw []byte) string {
	t.Helper()
	var body struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(raw, &body); err != nil || body.Error == "" {
		t.Fatalf("body %s has no error", raw)
	}
	if !strings.HasSuffix(body.Error, ".") || strings.Contains(body.Error, "secret upstream detail") {
		t.Errorf("error = %q, want a sentence without upstream detail", body.Error)
	}
	return body.Error
}

func TestAFreshInstallListsNoInventedHobbiesAnywhere(t *testing.T) {
	model := newFakeHobbyModel(t, beanbagDrawing)
	h := newHobbyApp(t, "sk-test", model.URL, threeAM, 0)
	conn, ctx := dialWS(t, h.app)

	_, raw := hobbyRequest(t, http.MethodGet, h.app.URL+"/api/hobbies")

	if strings.TrimSpace(string(raw)) != `{"hobbies":[]}` {
		t.Errorf("GET = %s, want an empty list", raw)
	}
	_, data, err := conn.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"hobbies":[]`) {
		t.Errorf("snapshot = %s, want hobbies as an empty list", data)
	}
}

func TestInventingOneNowAddsItAndTellsTheDisplays(t *testing.T) {
	model := newFakeHobbyModel(t, beanbagDrawing)
	h := newHobbyApp(t, "sk-test", model.URL, threeAM, 0)
	conn, ctx := dialWS(t, h.app)
	readFrame(t, ctx, conn) // snapshot

	status, raw := hobbyRequest(t, http.MethodPost, h.app.URL+"/api/hobbies/invent")

	if status != http.StatusOK {
		t.Fatalf("POST invent = %d %s", status, raw)
	}
	var made types.InventedHobby
	json.Unmarshal(raw, &made)
	if made.ID != "i1" || made.Name != "Juggling" || made.Created.IsZero() {
		t.Errorf("invented = %+v", made)
	}
	if f := nextHobbiesFrame(t, ctx, conn); f.Hobbies == nil || len(*f.Hobbies) != 1 || (*f.Hobbies)[0].ID != "i1" {
		t.Errorf("hobbies frame = %+v, want the new hobby", f.Hobbies)
	}
	_, raw = hobbyRequest(t, http.MethodGet, h.app.URL+"/api/hobbies")
	if !strings.Contains(string(raw), `"id":"i1"`) {
		t.Errorf("GET = %s, want the new hobby listed", raw)
	}
	if got := model.requests()[0]["model"]; got != types.DefaultConfig().Agent.HobbyModel {
		t.Errorf("model = %v, want the hobby model", got)
	}
}

func TestInventingWhileOneIsUnderwayIsAConflict(t *testing.T) {
	model := newFakeHobbyModel(t, beanbagDrawing)
	release := model.holdRequests()
	h := newHobbyApp(t, "sk-test", model.URL, threeAM, 0)
	first := make(chan int)
	go func() {
		status, _ := hobbyRequest(t, http.MethodPost, h.app.URL+"/api/hobbies/invent")
		first <- status
	}()
	<-model.arrived

	status, raw := hobbyRequest(t, http.MethodPost, h.app.URL+"/api/hobbies/invent")
	scheduled, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	h.srv.inventIfDue(scheduled)

	if status != http.StatusConflict {
		t.Errorf("second POST = %d %s, want 409", status, raw)
	} else {
		errorSentence(t, raw)
	}
	close(release)
	if got := <-first; got != http.StatusOK {
		t.Errorf("first POST = %d, want 200", got)
	}
	if n := len(model.requests()); n != 1 {
		t.Errorf("model received %d requests, want only the first", n)
	}
}

func TestInventingNeedsZiggySetUp(t *testing.T) {
	model := newFakeHobbyModel(t, beanbagDrawing)
	h := newHobbyApp(t, "", model.URL, threeAM, 0)

	status, raw := hobbyRequest(t, http.MethodPost, h.app.URL+"/api/hobbies/invent")

	if status != http.StatusServiceUnavailable {
		t.Errorf("POST invent = %d %s, want 503", status, raw)
	} else {
		errorSentence(t, raw)
	}
}

func TestAFailedOrUnusableInventionIsABadGateway(t *testing.T) {
	bad := strings.Replace(beanbagDrawing, `"....11......"`, `"....11....x."`, 1)
	for name, reply := range map[string]string{"model failed": "", "bad drawing": bad, "not JSON": "Juggling!"} {
		t.Run(name, func(t *testing.T) {
			model := newFakeHobbyModel(t, reply)
			h := newHobbyApp(t, "sk-test", model.URL, threeAM, 0)

			status, raw := hobbyRequest(t, http.MethodPost, h.app.URL+"/api/hobbies/invent")

			if status != http.StatusBadGateway {
				t.Fatalf("POST invent = %d %s, want 502", status, raw)
			}
			msg := errorSentence(t, raw)
			if name == "bad drawing" && !strings.Contains(msg, "isn't a pixel") {
				t.Errorf("error = %q, want the drawing's problem", msg)
			}
			if got := h.hobbies.List(); len(got) != 0 {
				t.Errorf("hobbies = %+v, want none kept", got)
			}
		})
	}
}

func TestDeletingAHobbyTellsTheDisplays(t *testing.T) {
	model := newFakeHobbyModel(t, beanbagDrawing)
	h := newHobbyApp(t, "sk-test", model.URL, threeAM, 0, seededHobby("i1", "Juggling", threeAM))
	conn, ctx := dialWS(t, h.app)
	if snap := readFrame(t, ctx, conn); snap.Hobbies == nil || len(*snap.Hobbies) != 1 {
		t.Fatalf("snapshot hobbies = %v, want the seeded one", snap.Hobbies)
	}

	status, raw := hobbyRequest(t, http.MethodDelete, h.app.URL+"/api/hobbies/i1")

	if status != http.StatusNoContent {
		t.Fatalf("DELETE = %d %s, want 204", status, raw)
	}
	if f := nextHobbiesFrame(t, ctx, conn); f.Hobbies == nil || len(*f.Hobbies) != 0 {
		t.Errorf("hobbies frame = %v, want an empty list", f.Hobbies)
	}
	status, raw = hobbyRequest(t, http.MethodDelete, h.app.URL+"/api/hobbies/i1")
	if status != http.StatusNotFound {
		t.Errorf("DELETE again = %d %s, want 404", status, raw)
	} else {
		errorSentence(t, raw)
	}
}

func TestInventedHobbiesStayOutOfTheConfig(t *testing.T) {
	model := newFakeHobbyModel(t, beanbagDrawing)
	h := newHobbyApp(t, "sk-test", model.URL, threeAM, 0, seededHobby("i1", "Juggling", threeAM))

	_, raw := hobbyRequest(t, http.MethodGet, h.app.URL+"/api/config")

	if strings.Contains(string(raw), "Juggling") || strings.Contains(string(raw), `"hobbies"`) {
		t.Errorf("config = %s, want no invented hobbies", raw)
	}
}

func sixHobbies(newest time.Time) []types.InventedHobby {
	var six []types.InventedHobby
	for i := range 6 {
		six = append(six, seededHobby(fmt.Sprintf("i%d", i+1), fmt.Sprintf("Hobby %d", i+1), newest.Add(time.Duration(i-5)*time.Hour)))
	}
	return six
}

func TestZiggyFillsHisSetOfHobbiesAtOnceAndThenInventsOneAWeekOvernight(t *testing.T) {
	week := 7 * 24 * time.Hour
	midday := threeAM.Add(9 * time.Hour)
	cases := []struct {
		name   string
		now    time.Time
		seeded []types.InventedHobby
		failed time.Time
		want   int
	}{
		{name: "none yet, by day: fills all six", now: midday, want: 6},
		{name: "none yet, at night: fills all six", now: threeAM, want: 6},
		{name: "five, by day: one more", now: midday, seeded: sixHobbies(midday)[:5], want: 6},
		{name: "six, by day", now: midday, seeded: sixHobbies(midday.Add(-week)), want: 6},
		{name: "six, at night, newest a week old: a new one retires the oldest", now: threeAM, seeded: sixHobbies(threeAM.Add(-week)), want: 6},
		{name: "six, at night, newest under a week old", now: threeAM, seeded: sixHobbies(threeAM.Add(-week + time.Hour)), want: 6},
		{name: "failed 19 hours ago", now: midday, failed: midday.Add(-19 * time.Hour), want: 0},
		{name: "failed 21 hours ago", now: midday, failed: midday.Add(-21 * time.Hour), want: 6},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			model := newFakeHobbyModel(t, beanbagDrawing)
			h := newHobbyApp(t, "sk-test", model.URL, tc.now, 0, tc.seeded...)
			if !tc.failed.IsZero() {
				h.hobbies.MarkFailure(tc.failed)
			}

			h.srv.inventIfDue(context.Background())

			if got := len(h.hobbies.List()); got != tc.want {
				t.Errorf("Ziggy has %d hobbies, want %d", got, tc.want)
			}
			wantAsked := tc.want - len(tc.seeded)
			if strings.HasPrefix(tc.name, "six, at night, newest a week old") {
				wantAsked = 1
			}
			if n := len(model.requests()); n != wantAsked {
				t.Errorf("model asked %d times, want %d", n, wantAsked)
			}
		})
	}
}

func TestZiggyInventsNothingOvernightWhenNotSetUpOrSwitchedOff(t *testing.T) {
	model := newFakeHobbyModel(t, beanbagDrawing)
	notReady := newHobbyApp(t, "", model.URL, threeAM, 0)
	notReady.srv.inventIfDue(context.Background())

	off := newHobbyApp(t, "sk-test", model.URL, threeAM, 0)
	cfg := off.srv.cfg.Get()
	cfg.Agent.Enabled = false
	off.srv.cfg.Replace(cfg)
	off.srv.inventIfDue(context.Background())

	if n := len(model.requests()); n != 0 {
		t.Errorf("model received %d requests, want none", n)
	}
}

func TestAFailedInventionIsNotRetriedStraightAway(t *testing.T) {
	model := newFakeHobbyModel(t, "")
	h := newHobbyApp(t, "sk-test", model.URL, threeAM, 0)

	h.srv.inventIfDue(context.Background())
	h.srv.inventIfDue(context.Background())

	if n := len(model.requests()); n != 1 {
		t.Errorf("model received %d requests, want one attempt", n)
	}
}

func TestTheOvernightScheduleChecksOnItsOwn(t *testing.T) {
	model := newFakeHobbyModel(t, beanbagDrawing)
	release := model.holdRequests()
	h := newHobbyApp(t, "sk-test", model.URL, threeAM, 5*time.Millisecond)
	conn, ctx := dialWS(t, h.app)
	readFrame(t, ctx, conn) // snapshot
	close(release)

	f := nextHobbiesFrame(t, ctx, conn)

	if f.Hobbies == nil || len(*f.Hobbies) != 1 || (*f.Hobbies)[0].Name != "Juggling" {
		t.Errorf("hobbies frame = %+v, want the scheduled invention", f.Hobbies)
	}
}

func TestStartupNeedsAHobbyStore(t *testing.T) {
	dir := t.TempDir()
	store, _ := config.Open(filepath.Join(dir, "config.json"))
	sec, _ := secrets.Open(filepath.Join(dir, "secrets.json"))
	mem, _ := memories.Open(filepath.Join(dir, "memories.json"))
	vs, _ := voices.Open(filepath.Join(dir, "voices.json"))

	if _, _, err := New(context.Background(), Options{Config: store, Secrets: sec, Memories: mem, Voices: vs}); err == nil {
		t.Error("New err = nil, want it to refuse to start without hobbies")
	}
}
