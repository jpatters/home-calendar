package server

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/jpatters/home-calendar/internal/homeassistant/hatest"
	"github.com/jpatters/home-calendar/internal/timers"
	"github.com/jpatters/home-calendar/internal/types"
)

const kitchenVoice = "assist_satellite.kitchen_voice"

// voiceDevice is a Home Assistant with one voice device, which isn't exposed
// to Assist.
func voiceDevice(t *testing.T) *hatest.Server {
	t.Helper()
	return hatest.New(t, []hatest.Entity{
		{EntityID: kitchenVoice, State: "idle", Attributes: map[string]any{"friendly_name": "Kitchen Voice", "supported_features": 3.0}},
		{EntityID: "light.kitchen", State: "on", Exposed: true, Attributes: map[string]any{"friendly_name": "Kitchen Ceiling"}},
	}, nil, nil)
}

type timerApp struct {
	srv *Server
	app *httptest.Server
	clk *testClock
	ha  *hatest.Server
}

// startTimerApp runs the server on dir with its clock at clk, checking its
// timers every few milliseconds and retrying announcements within
// milliseconds. ha, when set, is the connected Home Assistant; openaiURL,
// when set, is the model with an API key.
func startTimerApp(t *testing.T, dir string, clk *testClock, ha *hatest.Server, openaiURL string, edit ...func(*Options)) timerApp {
	t.Helper()
	haURL, haToken := "", ""
	if ha != nil {
		haURL, haToken = ha.URL, hatest.Token
	}
	t.Setenv("HOME_ASSISTANT_URL", haURL)
	t.Setenv("HOME_ASSISTANT_TOKEN", haToken)
	key := ""
	if openaiURL != "" {
		key = "sk-test"
	}
	t.Setenv("OPENAI_API_KEY", key)
	t.Setenv("OPENAI_BASE_URL", openaiURL)
	t.Setenv("GOOGLE_SERVICE_ACCOUNT_JSON", "")
	srv, app := startServerWith(t, dir, true, "", func(o *Options) {
		o.Now = clk.Now
		o.timerEvery = 2 * time.Millisecond
		o.announceRetry = 5 * time.Millisecond
		for _, e := range edit {
			e(o)
		}
	})
	return timerApp{srv: srv, app: app, clk: clk, ha: ha}
}

// newTimerApp is startTimerApp on a new data directory, with the kitchen voice
// device chosen when ha is set.
func newTimerApp(t *testing.T, ha *hatest.Server) timerApp {
	t.Helper()
	ta := startTimerApp(t, t.TempDir(), &testClock{now: time.Date(2026, 12, 1, 17, 0, 0, 0, time.UTC)}, ha, "")
	if ha != nil {
		ta.chooseVoiceDevice(t, kitchenVoice)
	}
	return ta
}

func (ta timerApp) chooseVoiceDevice(t *testing.T, id string) {
	t.Helper()
	cfg := ta.srv.cfg.Get()
	cfg.Agent.AnnounceDevice = id
	if _, err := ta.srv.cfg.Replace(cfg); err != nil {
		t.Fatal(err)
	}
}

// set sets a timer through the same holder Ziggy's tools use.
func (ta timerApp) set(t *testing.T, label, message string, in time.Duration) types.Timer {
	t.Helper()
	tm, err := ta.srv.timers.Set(label, message, ta.clk.Now().Add(in))
	if err != nil {
		t.Fatalf("Set: %v", err)
	}
	return tm
}

// announcements returns the messages announced so far, in order.
func (ta timerApp) announcements() []string {
	var out []string
	for _, c := range ta.ha.Calls() {
		if c.Domain == "assist_satellite" && c.Service == "announce" && c.EntityID == kitchenVoice {
			out = append(out, c.Data["message"].(string))
		}
	}
	return out
}

// serviceCalls counts the call_service commands Home Assistant received,
// refused ones included.
func serviceCalls(ha *hatest.Server) int {
	n := 0
	for _, c := range ha.Commands() {
		if c == "call_service" {
			n++
		}
	}
	return n
}

func (ta timerApp) list() []types.Timer { return ta.srv.timers.List() }

func nextTimersFrame(t *testing.T, ctx context.Context, conn *websocket.Conn) types.Timers {
	t.Helper()
	for {
		if f := readFrame(t, ctx, conn); f.Type == "timers" {
			if f.Timers == nil {
				t.Fatal("timers frame has no timers")
			}
			return *f.Timers
		}
	}
}

func snapshotFrame(t *testing.T, ctx context.Context, conn *websocket.Conn) Frame {
	t.Helper()
	for {
		if f := readFrame(t, ctx, conn); f.Type == "snapshot" {
			return f
		}
	}
}

// settle waits a moment so that a loop that runs every few milliseconds would
// have done anything more it was going to do.
func settle() { time.Sleep(60 * time.Millisecond) }

func TestTheSnapshotCarriesTheTimersAndTheServersTime(t *testing.T) {
	ta := newTimerApp(t, nil)
	pasta := ta.set(t, "pasta", "", 8*time.Minute)
	conn, ctx := dialWS(t, ta.app)

	snap := snapshotFrame(t, ctx, conn)

	if snap.Timers == nil || len(snap.Timers.Timers) != 1 || snap.Timers.Timers[0].ID != pasta.ID {
		t.Fatalf("snapshot timers = %+v, want the pasta timer", snap.Timers)
	}
	if !snap.Timers.Now.Equal(ta.clk.Now()) {
		t.Errorf("snapshot now = %v, want the server's clock %v", snap.Timers.Now, ta.clk.Now())
	}
}

func TestTheSnapshotHasAnEmptyListOfTimersWhenThereAreNone(t *testing.T) {
	ta := newTimerApp(t, nil)
	conn, ctx := dialWS(t, ta.app)
	_, raw, err := conn.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(string(raw), `"timers":{"now":"2026-12-01T17:00:00Z","timers":[]}`) {
		t.Errorf("snapshot = %s, want an empty list of timers with the server's time", raw)
	}
}

func TestSettingAndCancellingATimerTellsTheDisplays(t *testing.T) {
	ta := newTimerApp(t, nil)
	conn, ctx := dialWS(t, ta.app)
	snapshotFrame(t, ctx, conn)

	pasta := ta.set(t, "pasta", "", 8*time.Minute)
	set := nextTimersFrame(t, ctx, conn)
	if _, err := ta.srv.timers.Cancel(pasta.ID); err != nil {
		t.Fatal(err)
	}
	cancelled := nextTimersFrame(t, ctx, conn)

	if len(set.Timers) != 1 || set.Timers[0].ID != pasta.ID || !set.Now.Equal(ta.clk.Now()) {
		t.Errorf("frame after setting = %+v, want the pasta timer and the server's time", set)
	}
	if cancelled.Timers == nil || len(cancelled.Timers) != 0 {
		t.Errorf("frame after cancelling = %+v, want an empty list", cancelled)
	}
}

func TestATimerThatEndsIsShownEndedAndAnnouncedOnce(t *testing.T) {
	ta := newTimerApp(t, voiceDevice(t))
	pasta := ta.set(t, "pasta", "", 8*time.Minute)
	conn, ctx := dialWS(t, ta.app)
	snapshotFrame(t, ctx, conn)

	ta.clk.Advance(8 * time.Minute)
	ended := nextTimersFrame(t, ctx, conn)

	if len(ended.Timers) != 1 || ended.Timers[0].ID != pasta.ID || !ended.Timers[0].Ended.Equal(ta.clk.Now()) {
		t.Fatalf("frame = %+v, want the pasta timer ended now", ended)
	}
	eventually(t, "the announcement", func() bool { return len(ta.announcements()) == 1 })
	settle()
	if got := ta.announcements(); !slices.Equal(got, []string{"Your pasta timer is done."}) {
		t.Errorf("announcements = %q, want the pasta timer once", got)
	}
}

func TestEachKindOfTimerIsAnnouncedWithItsOwnSentence(t *testing.T) {
	for _, tc := range []struct {
		name, label, message, want string
	}{
		{"a reminder", "", "take out the chicken", "Reminder: take out the chicken."},
		{"a labelled timer", "pasta", "", "Your pasta timer is done."},
		{"a plain timer", "", "", "Your timer is done."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ta := newTimerApp(t, voiceDevice(t))
			ta.set(t, tc.label, tc.message, time.Minute)

			ta.clk.Advance(time.Minute)

			eventually(t, "the announcement", func() bool { return len(ta.announcements()) == 1 })
			if got := ta.announcements()[0]; got != tc.want {
				t.Errorf("announced %q, want %q", got, tc.want)
			}
		})
	}
}

func TestABusyVoiceDeviceIsTriedAgain(t *testing.T) {
	ha := voiceDevice(t)
	ta := newTimerApp(t, ha)
	ha.BusySatellite(2)
	ta.set(t, "pasta", "", time.Minute)

	ta.clk.Advance(time.Minute)

	eventually(t, "the announcement", func() bool { return len(ta.announcements()) == 1 })
	settle()
	if got := serviceCalls(ha); got != 3 {
		t.Errorf("Home Assistant was asked %d times, want 3 (two busy, then said)", got)
	}
}

func TestAnAnnouncementCutOffWhileItIsSaidIsNotSaidAgain(t *testing.T) {
	ha := voiceDevice(t)
	ta := newTimerApp(t, ha)
	ha.DropAfterAnnounce(1)
	ta.set(t, "pasta", "", time.Minute)

	ta.clk.Advance(time.Minute)

	eventually(t, "the announcement", func() bool { return len(ta.announcements()) == 1 })
	settle()
	if got := serviceCalls(ha); got != 1 {
		t.Errorf("Home Assistant was asked %d times, want 1: it may have been said", got)
	}
}

func TestAnAnnouncementThatCantConnectIsTriedAgain(t *testing.T) {
	var tries atomic.Int32
	notHA := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tries.Add(1)
		http.NotFound(w, r)
	}))
	t.Cleanup(notHA.Close)
	ta := newTimerApp(t, &hatest.Server{Server: notHA})
	ta.set(t, "pasta", "", time.Minute)

	ta.clk.Advance(time.Minute)

	eventually(t, "every try", func() bool { return tries.Load() == announceTries })
	settle()
	if got := tries.Load(); got != announceTries {
		t.Errorf("Home Assistant was tried %d times, want %d", got, announceTries)
	}
}

// logLines collects what the server logs from now until the test ends.
type logLines struct {
	mu  sync.Mutex
	buf strings.Builder
}

func (l *logLines) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.Write(p)
}

func (l *logLines) count(part string) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.Count(l.buf.String(), part)
}

func captureLog(t *testing.T) *logLines {
	t.Helper()
	l := &logLines{}
	prev := log.Writer()
	log.SetOutput(io.MultiWriter(prev, l))
	t.Cleanup(func() { log.SetOutput(prev) })
	return l
}

const skipped = "ended; not announced, as it was dismissed, cancelled or removed"

func TestATimerDismissedBeforeItsAnnouncementIsTriedAgainIsNotAnnounced(t *testing.T) {
	logs := captureLog(t)
	ha := voiceDevice(t)
	ha.BusySatellite(1)
	ta := startTimerApp(t, t.TempDir(), &testClock{now: time.Date(2026, 12, 1, 17, 0, 0, 0, time.UTC)}, ha, "", func(o *Options) { o.announceRetry = 300 * time.Millisecond })
	ta.chooseVoiceDevice(t, kitchenVoice)
	pasta := ta.set(t, "pasta", "", time.Minute)
	ta.clk.Advance(time.Minute)
	eventually(t, "the first try", func() bool { return serviceCalls(ha) == 1 })

	if err := ta.srv.timers.Dismiss(pasta.ID); err != nil {
		t.Fatal(err)
	}

	eventually(t, "the skip to be logged", func() bool { return logs.count(pasta.ID+" "+skipped) == 1 })
	settle()
	if got := ha.Attempts(); got != 1 {
		t.Errorf("Home Assistant was contacted %d times, want only the first try", got)
	}
	if got := logs.count(skipped); got != 1 {
		t.Errorf("the skip was logged %d times, want once", got)
	}
}

func TestATimerRemovedAfterFiveMinutesBeforeItsAnnouncementIsTriedAgainIsNotAnnounced(t *testing.T) {
	logs := captureLog(t)
	ha := voiceDevice(t)
	ha.BusySatellite(1)
	ta := startTimerApp(t, t.TempDir(), &testClock{now: time.Date(2026, 12, 1, 17, 0, 0, 0, time.UTC)}, ha, "", func(o *Options) { o.announceRetry = 300 * time.Millisecond })
	ta.chooseVoiceDevice(t, kitchenVoice)
	pasta := ta.set(t, "pasta", "", time.Minute)
	ta.clk.Advance(time.Minute)
	eventually(t, "the first try", func() bool { return serviceCalls(ha) == 1 })

	ta.clk.Advance(timers.ShowEndedFor)
	eventually(t, "the timer to be removed", func() bool { return len(ta.list()) == 0 })

	eventually(t, "the skip to be logged", func() bool { return logs.count(pasta.ID+" "+skipped) == 1 })
	if got := ha.Attempts(); got != 1 {
		t.Errorf("Home Assistant was contacted %d times, want only the first try", got)
	}
}

func TestATimerCancelledWhileAnotherIsBeingAnnouncedIsNotAnnounced(t *testing.T) {
	logs := captureLog(t)
	ha := voiceDevice(t)
	ha.DelayServices(300 * time.Millisecond)
	ta := newTimerApp(t, ha)
	ta.set(t, "pasta", "", time.Minute)
	eggs := ta.set(t, "eggs", "", time.Minute+time.Second)
	ta.clk.Advance(time.Minute + time.Second)
	eventually(t, "the pasta timer's announcement", func() bool { return len(ta.announcements()) == 1 })

	if _, err := ta.srv.timers.Cancel(eggs.ID); err != nil {
		t.Fatal(err)
	}

	eventually(t, "the skip to be logged", func() bool { return logs.count(eggs.ID+" "+skipped) == 1 })
	if got := ta.announcements(); !slices.Equal(got, []string{"Your pasta timer is done."}) {
		t.Errorf("announcements = %q, want only the pasta timer", got)
	}
	if got := ha.Attempts(); got != 1 {
		t.Errorf("Home Assistant was contacted %d times, want only for the pasta timer", got)
	}
}

func TestAVoiceDeviceThatStaysBusyIsGivenUpOn(t *testing.T) {
	ha := voiceDevice(t)
	ta := newTimerApp(t, ha)
	ha.BusySatellite(1000)
	ta.set(t, "pasta", "", time.Minute)

	ta.clk.Advance(time.Minute)

	eventually(t, "the last try", func() bool { return serviceCalls(ha) == announceTries })
	settle()
	if got := serviceCalls(ha); got != announceTries {
		t.Errorf("Home Assistant was asked %d times, want %d", got, announceTries)
	}
	if list := ta.list(); len(list) != 1 || list[0].Ended.IsZero() {
		t.Errorf("timers = %+v, want the timer shown as ended anyway", list)
	}
}

func TestTheDefaultRetriesLastAboutAMinute(t *testing.T) {
	total := time.Duration(0)
	for i := 1; i < announceTries; i++ {
		total += announceWait(defaultAnnounceRetry, i)
	}
	if total < 50*time.Second || total > 70*time.Second {
		t.Errorf("the retries wait %v in all, want about a minute", total)
	}
}

func TestATimerEndsOnTheScreenOnlyWithoutAVoiceDevice(t *testing.T) {
	for name, setup := range map[string]func(t *testing.T) (timerApp, *hatest.Server){
		"no voice device chosen": func(t *testing.T) (timerApp, *hatest.Server) {
			ha := voiceDevice(t)
			ta := startTimerApp(t, t.TempDir(), &testClock{now: time.Date(2026, 12, 1, 17, 0, 0, 0, time.UTC)}, ha, "")
			return ta, ha
		},
		"Home Assistant not connected": func(t *testing.T) (timerApp, *hatest.Server) {
			ha := voiceDevice(t)
			ta := startTimerApp(t, t.TempDir(), &testClock{now: time.Date(2026, 12, 1, 17, 0, 0, 0, time.UTC)}, nil, "")
			ta.chooseVoiceDevice(t, kitchenVoice)
			return ta, ha
		},
	} {
		t.Run(name, func(t *testing.T) {
			ta, ha := setup(t)
			ta.set(t, "pasta", "", time.Minute)
			conn, ctx := dialWS(t, ta.app)
			snapshotFrame(t, ctx, conn)

			ta.clk.Advance(time.Minute)
			ended := nextTimersFrame(t, ctx, conn)

			if len(ended.Timers) != 1 || ended.Timers[0].Ended.IsZero() {
				t.Errorf("frame = %+v, want the timer ended", ended)
			}
			settle()
			if ha.Attempts() != 0 {
				t.Errorf("Home Assistant was contacted %d times", ha.Attempts())
			}
		})
	}
}

func TestADeviceIdThatNamesTwoDevicesIsNeverAnnouncedOn(t *testing.T) {
	ha := voiceDevice(t)
	ta := newTimerApp(t, ha)
	ta.chooseVoiceDevice(t, kitchenVoice+",light.kitchen")
	ta.set(t, "pasta", "", time.Minute)

	ta.clk.Advance(time.Minute)

	eventually(t, "the timer to end", func() bool { return !ta.list()[0].Ended.IsZero() })
	settle()
	if ha.Attempts() != 0 {
		t.Errorf("Home Assistant was contacted %d times", ha.Attempts())
	}
}

func TestTimersThatEndCloseTogetherAreAllAnnouncedOneAfterAnother(t *testing.T) {
	ha := voiceDevice(t)
	ha.DelayServices(40 * time.Millisecond)
	ta := newTimerApp(t, ha)
	ta.set(t, "", "take out the chicken", time.Minute+time.Second)
	ta.set(t, "pasta", "", time.Minute)
	ta.set(t, "", "", time.Minute)

	ta.clk.Advance(time.Minute + time.Second)

	eventually(t, "three announcements", func() bool { return len(ta.announcements()) == 3 })
	settle()
	want := []string{"Your pasta timer is done.", "Your timer is done.", "Reminder: take out the chicken."}
	if got := ta.announcements(); !slices.Equal(got, want) {
		t.Errorf("announcements = %q, want %q", got, want)
	}
	if got := serviceCalls(ha); got != 3 {
		t.Errorf("Home Assistant was asked %d times, want 3: none overlapped and was busy", got)
	}
}

func TestAnEndedTimerIsNotAnnouncedAgainAfterARestart(t *testing.T) {
	ha := voiceDevice(t)
	ha.BusySatellite(1000)
	dir := t.TempDir()
	clk := &testClock{now: time.Date(2026, 12, 1, 17, 0, 0, 0, time.UTC)}
	first := startTimerApp(t, dir, clk, ha, "", func(o *Options) { o.announceRetry = time.Hour })
	first.chooseVoiceDevice(t, kitchenVoice)
	first.set(t, "pasta", "", time.Minute)
	clk.Advance(time.Minute)
	eventually(t, "the first try", func() bool { return serviceCalls(ha) == 1 })
	first.srv.Shutdown()
	ha.BusySatellite(0)

	second := startTimerApp(t, dir, clk, ha, "")
	settle()

	if got := serviceCalls(ha); got != 1 {
		t.Errorf("Home Assistant was asked %d times, want only the one try before the restart", got)
	}
	if list := second.list(); len(list) != 1 || list[0].Ended.IsZero() {
		t.Errorf("timers after the restart = %+v, want the pasta timer still shown as ended", list)
	}
}

func TestATimerThatEndedWhileTheServerWasDownEndsAtStartWhenItIsRecent(t *testing.T) {
	ha := voiceDevice(t)
	dir := t.TempDir()
	clk := &testClock{now: time.Date(2026, 12, 1, 17, 0, 0, 0, time.UTC)}
	first := startTimerApp(t, dir, clk, ha, "")
	first.chooseVoiceDevice(t, kitchenVoice)
	first.set(t, "pasta", "", time.Minute)
	first.set(t, "", "take out the chicken", 2*time.Minute)
	first.srv.Shutdown()

	clk.Advance(time.Minute + timers.MaxLate + time.Second)
	second := startTimerApp(t, dir, clk, ha, "")

	eventually(t, "the announcement", func() bool { return len(second.announcements()) == 1 })
	settle()
	if got := second.announcements(); !slices.Equal(got, []string{"Reminder: take out the chicken."}) {
		t.Errorf("announcements = %q, want only the reminder that is under 15 minutes late", got)
	}
	list := second.list()
	if len(list) != 1 || list[0].Message != "take out the chicken" || !list[0].Ended.Equal(clk.Now()) {
		t.Errorf("timers = %+v, want the reminder ended now and the pasta timer gone", list)
	}
}

func timersRequest(t *testing.T, method, url string) (int, []byte) {
	t.Helper()
	req, _ := http.NewRequest(method, url, nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, raw
}

func TestGetTimersGivesTheListAndTheServersTime(t *testing.T) {
	ta := newTimerApp(t, nil)
	pasta := ta.set(t, "pasta", "", 8*time.Minute)

	status, raw := timersRequest(t, http.MethodGet, ta.app.URL+"/api/timers")

	var got types.Timers
	json.Unmarshal(raw, &got)
	if status != http.StatusOK || len(got.Timers) != 1 || got.Timers[0].ID != pasta.ID || !got.Now.Equal(ta.clk.Now()) {
		t.Errorf("GET /api/timers = %d %s", status, raw)
	}
}

func TestDismissingAnEndedTimerRemovesItFromEveryDisplay(t *testing.T) {
	ta := newTimerApp(t, nil)
	eggs := ta.set(t, "eggs", "", time.Minute)
	pasta := ta.set(t, "pasta", "", 10*time.Minute)
	ta.clk.Advance(time.Minute)
	eventually(t, "the egg timer to end", func() bool { return !ta.list()[0].Ended.IsZero() })
	conn, ctx := dialWS(t, ta.app)
	snapshotFrame(t, ctx, conn)

	running, rawRunning := timersRequest(t, http.MethodDelete, ta.app.URL+"/api/timers/"+pasta.ID)
	unknown, rawUnknown := timersRequest(t, http.MethodDelete, ta.app.URL+"/api/timers/t999")
	status, _ := timersRequest(t, http.MethodDelete, ta.app.URL+"/api/timers/"+eggs.ID)

	if running != http.StatusConflict || !strings.Contains(string(rawRunning), "still running") {
		t.Errorf("dismissing a running timer = %d %s, want 409", running, rawRunning)
	}
	if unknown != http.StatusNotFound || !strings.Contains(string(rawUnknown), "no timer") {
		t.Errorf("dismissing an unknown timer = %d %s, want 404", unknown, rawUnknown)
	}
	if status != http.StatusNoContent {
		t.Fatalf("dismissing the ended timer = %d, want 204", status)
	}
	frame := nextTimersFrame(t, ctx, conn)
	if len(frame.Timers) != 1 || frame.Timers[0].ID != pasta.ID {
		t.Errorf("frame = %+v, want only the running pasta timer", frame)
	}
}

func TestAnEndedTimerIsRemovedAfterFiveMinutes(t *testing.T) {
	ta := newTimerApp(t, nil)
	ta.set(t, "eggs", "", time.Minute)
	conn, ctx := dialWS(t, ta.app)
	snapshotFrame(t, ctx, conn)
	ta.clk.Advance(time.Minute)
	nextTimersFrame(t, ctx, conn)

	ta.clk.Advance(timers.ShowEndedFor)
	frame := nextTimersFrame(t, ctx, conn)

	if frame.Timers == nil || len(frame.Timers) != 0 {
		t.Errorf("frame = %+v, want no timers", frame)
	}
}

func TestShutdownStopsTheTimersWithAnAnnouncementWaiting(t *testing.T) {
	ha := voiceDevice(t)
	ha.BusySatellite(1000)
	clk := &testClock{now: time.Date(2026, 12, 1, 17, 0, 0, 0, time.UTC)}
	ta := startTimerApp(t, t.TempDir(), clk, ha, "", func(o *Options) { o.announceRetry = time.Hour })
	ta.chooseVoiceDevice(t, kitchenVoice)
	ta.set(t, "eggs", "", time.Minute)
	later := ta.set(t, "pasta", "", 10*time.Minute)
	clk.Advance(time.Minute)
	eventually(t, "the first try", func() bool { return serviceCalls(ha) == 1 })

	down := make(chan struct{})
	go func() { ta.srv.Shutdown(); close(down) }()
	select {
	case <-down:
	case <-time.After(3 * time.Second):
		t.Fatal("Shutdown is still waiting for the announcement")
	}

	clk.Advance(10 * time.Minute)
	settle()
	for _, tm := range ta.srv.timers.store.List() {
		if tm.ID == later.ID && !tm.Ended.IsZero() {
			t.Error("a timer ended after Shutdown")
		}
	}
	if got := serviceCalls(ha); got != 1 {
		t.Errorf("Home Assistant was asked %d times, want no try after Shutdown", got)
	}
}

func TestZiggyCanSetATimerWhichTheDisplaysShow(t *testing.T) {
	openai := newFakeResponsesCalling(t, "set_timer", `{"seconds":480,"at":null,"label":"pasta","message":null}`, "Pasta timer set for 8 minutes.")
	ta := startTimerApp(t, t.TempDir(), &testClock{now: time.Date(2026, 12, 1, 17, 0, 0, 0, time.UTC)}, nil, openai.URL)
	conn, ctx := dialWS(t, ta.app)
	snapshotFrame(t, ctx, conn)

	postConverse(t, ta.app, `{"conversation_id":"c1","query":"set a pasta timer for 8 minutes","stream":false}`)

	frame := nextTimersFrame(t, ctx, conn)
	if len(frame.Timers) != 1 || frame.Timers[0].Label != "pasta" || !frame.Timers[0].Due.Equal(ta.clk.Now().Add(8*time.Minute)) {
		t.Errorf("frame = %+v, want the pasta timer due in 8 minutes", frame)
	}
	bodies := openai.requestBodies()
	if len(bodies) < 2 || !strings.Contains(bodies[1], `\"announced_aloud\":false`) {
		t.Errorf("the tool result doesn't say the end won't be announced:\n%s", bodies)
	}
}

func TestZiggyIsToldTheRunningTimersEachTurn(t *testing.T) {
	openai := newFakeResponses(t, "About 8 minutes.")
	// The agent's turns run on the real clock.
	ta := startTimerApp(t, t.TempDir(), &testClock{now: time.Now()}, nil, openai.URL)
	pasta := ta.set(t, "pasta", "", 8*time.Minute)

	postConverse(t, ta.app, `{"conversation_id":"c1","query":"how long is left on my timer?","stream":false}`)

	if told := toldIn(t, openai, 0); !strings.Contains(told, "Timers running: the pasta timer, ") || !strings.Contains(told, "(id "+pasta.ID+").") {
		t.Errorf("Ziggy isn't told the pasta timer:\n%s", told)
	}
}

func TestTheVoiceDevicesAreListedForAdmin(t *testing.T) {
	ta := newTimerApp(t, voiceDevice(t))

	status, raw := timersRequest(t, http.MethodGet, ta.app.URL+"/api/agent/home-assistant/satellites")

	if status != http.StatusOK || strings.TrimSpace(string(raw)) != `[{"entityId":"assist_satellite.kitchen_voice","name":"Kitchen Voice"}]` {
		t.Errorf("GET satellites = %d %s", status, raw)
	}
}

func TestTheVoiceDevicesCantBeListedWithoutHomeAssistant(t *testing.T) {
	ta := newTimerApp(t, nil)

	status, raw := timersRequest(t, http.MethodGet, ta.app.URL+"/api/agent/home-assistant/satellites")

	if status != http.StatusConflict || !strings.Contains(string(raw), "isn't connected") {
		t.Errorf("GET satellites = %d %s, want 409", status, raw)
	}
}

func TestAHomeAssistantThatFailsToListVoiceDevicesIsABadGateway(t *testing.T) {
	ha := voiceDevice(t)
	ta := newTimerApp(t, ha)
	ha.Close()

	status, raw := timersRequest(t, http.MethodGet, ta.app.URL+"/api/agent/home-assistant/satellites")

	if status != http.StatusBadGateway || !strings.Contains(string(raw), "Home Assistant") {
		t.Errorf("GET satellites = %d %s, want 502", status, raw)
	}
}
