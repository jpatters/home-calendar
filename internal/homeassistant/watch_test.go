package homeassistant_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/jpatters/home-calendar/internal/homeassistant"
	"github.com/jpatters/home-calendar/internal/homeassistant/hatest"
)

const waitFor = 5 * time.Second

// update is one call to a watcher's OnChange.
type update struct {
	states    map[string]string
	connected bool
}

// watching starts a watcher on ha's lights and returns it with the updates
// it reports. It retries a lost connection within milliseconds.
func watching(t *testing.T, ha *hatest.Server, token string, ids ...string) (*homeassistant.Watcher, <-chan update) {
	t.Helper()
	updates := make(chan update, 64)
	w := homeassistant.NewWatcher(homeassistant.WatcherOptions{
		OnChange: func(states map[string]string, connected bool) {
			updates <- update{states: states, connected: connected}
		},
		RetryMin: time.Millisecond,
		RetryMax: 5 * time.Millisecond,
	})
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(func() { cancel(); w.Stop() })
	w.Start(ctx, homeassistant.New(ha.URL, token), ids)
	return w, updates
}

func next(t *testing.T, updates <-chan update) update {
	t.Helper()
	select {
	case u := <-updates:
		return u
	case <-time.After(waitFor):
		t.Fatal("no update from the watcher")
		return update{}
	}
}

// nextWhere reads updates until one satisfies ok.
func nextWhere(t *testing.T, updates <-chan update, ok func(update) bool) update {
	t.Helper()
	for {
		if u := next(t, updates); ok(u) {
			return u
		}
	}
}

func noUpdate(t *testing.T, updates <-chan update) {
	t.Helper()
	select {
	case u := <-updates:
		t.Fatalf("unexpected update %+v", u)
	case <-time.After(50 * time.Millisecond):
	}
}

// eventually polls cond until it holds.
func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(waitFor)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func lights() []hatest.Entity {
	return []hatest.Entity{
		{EntityID: "light.kitchen", State: "on", Exposed: true, Attributes: map[string]any{"friendly_name": "Kitchen"}},
		{EntityID: "light.island", State: "off", Exposed: true},
		{EntityID: "light.hall", State: "off", Exposed: true},
	}
}

func TestWatcherReportsTheStateOfEachWatchedLightAtOnce(t *testing.T) {
	ha := hatest.New(t, lights(), nil, nil)

	_, updates := watching(t, ha, hatest.Token, "light.kitchen", "light.island")

	got := next(t, updates)
	want := update{states: map[string]string{"light.kitchen": "on", "light.island": "off"}, connected: true}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("first update = %+v, want %+v", got, want)
	}
}

func TestWatcherReportsAChangeWhenItHappensAndIgnoresOtherEntities(t *testing.T) {
	ha := hatest.New(t, lights(), nil, nil)
	_, updates := watching(t, ha, hatest.Token, "light.kitchen")
	next(t, updates)

	ha.SetState("light.hall", "on")
	ha.SetState("light.kitchen", "off")

	got := next(t, updates)
	want := update{states: map[string]string{"light.kitchen": "off"}, connected: true}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("update = %+v, want only the watched light, off", got)
	}
}

func TestWatcherSeesALightThatAppearsLaterAndOneThatIsRemoved(t *testing.T) {
	ha := hatest.New(t, lights(), nil, nil)
	_, updates := watching(t, ha, hatest.Token, "light.kitchen", "light.new")
	if got := next(t, updates); !reflect.DeepEqual(got.states, map[string]string{"light.kitchen": "on"}) {
		t.Fatalf("first update = %+v, want only the light that exists", got)
	}

	ha.SetState("light.new", "off")
	if got := next(t, updates); !reflect.DeepEqual(got.states, map[string]string{"light.kitchen": "on", "light.new": "off"}) {
		t.Errorf("after the light appeared = %+v", got)
	}
	ha.RemoveEntity("light.kitchen")
	if got := next(t, updates); !reflect.DeepEqual(got.states, map[string]string{"light.new": "off"}) {
		t.Errorf("after a light was removed = %+v", got)
	}
}

func TestWatcherUsesOneConnectionThatOnlyReads(t *testing.T) {
	ha := hatest.New(t, lights(), nil, nil)
	_, updates := watching(t, ha, hatest.Token, "light.kitchen")
	next(t, updates)
	for _, state := range []string{"off", "on", "off"} {
		ha.SetState("light.kitchen", state)
		next(t, updates)
	}

	if n := ha.Connections(); n != 1 {
		t.Errorf("Home Assistant saw %d connections, want 1 that stays open", n)
	}
	if got := ha.Commands(); !slices.Equal(got, []string{"subscribe_entities"}) {
		t.Errorf("commands sent = %v, want only subscribe_entities", got)
	}
}

func TestWatcherSaysItLostTheConnectionThenReconnectsWithTheCurrentState(t *testing.T) {
	ha := hatest.New(t, lights(), nil, nil)
	_, updates := watching(t, ha, hatest.Token, "light.kitchen")
	next(t, updates)

	ha.Drop()
	lost := next(t, updates)
	if lost.connected || lost.states != nil {
		t.Errorf("update after the drop = %+v, want disconnected with no states", lost)
	}
	ha.SetState("light.kitchen", "off")

	back := nextWhere(t, updates, func(u update) bool { return u.connected && u.states["light.kitchen"] == "off" })
	if !reflect.DeepEqual(back.states, map[string]string{"light.kitchen": "off"}) {
		t.Errorf("after reconnecting = %+v", back)
	}
}

func TestWatcherKeepsTryingWhileHomeAssistantIsUnreachableAndSaysNothing(t *testing.T) {
	var mu sync.Mutex
	requests := 0
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		requests++
		mu.Unlock()
		http.Error(w, "down", http.StatusServiceUnavailable)
	}))
	t.Cleanup(down.Close)
	updates := make(chan update, 64)
	w := homeassistant.NewWatcher(homeassistant.WatcherOptions{
		OnChange: func(states map[string]string, connected bool) {
			updates <- update{states: states, connected: connected}
		},
		RetryMin: time.Millisecond,
		RetryMax: 5 * time.Millisecond,
	})
	w.Start(context.Background(), homeassistant.New(down.URL, hatest.Token), []string{"light.kitchen"})
	t.Cleanup(w.Stop)

	eventually(t, "a second attempt", func() bool { mu.Lock(); defer mu.Unlock(); return requests >= 2 })
	noUpdate(t, updates)
	done := make(chan struct{})
	go func() { w.Stop(); close(done) }()
	select {
	case <-done:
	case <-time.After(waitFor):
		t.Fatal("Stop didn't return while the watcher was retrying")
	}
}

func TestWatcherTriesOnceWhenTheTokenIsRejectedAndSaysTheStateIsUnknown(t *testing.T) {
	ha := hatest.New(t, lights(), nil, nil)
	_, updates := watching(t, ha, "a-token-it-rejects", "light.kitchen")

	got := next(t, updates)
	if got.connected || got.states != nil {
		t.Errorf("update = %+v, want unknown state (nil, not connected)", got)
	}
	// The retry delay is a millisecond, so a watcher that kept trying would
	// have made many more attempts in this time.
	time.Sleep(100 * time.Millisecond)
	if n := ha.Attempts(); n != 1 {
		t.Errorf("login attempts after a rejected token = %d, want 1", n)
	}
	noUpdate(t, updates)
}

func TestWatcherStartedAgainWithAGoodTokenWorksAfterGivingUpOnABadOne(t *testing.T) {
	ha := hatest.New(t, lights(), nil, nil)
	w, updates := watching(t, ha, "a-token-it-rejects", "light.kitchen")
	next(t, updates)
	eventually(t, "the one attempt", func() bool { return ha.Attempts() == 1 })

	w.Start(context.Background(), homeassistant.New(ha.URL, hatest.Token), []string{"light.kitchen"})
	t.Cleanup(w.Stop)

	got := nextWhere(t, updates, func(u update) bool { return u.connected })
	if !reflect.DeepEqual(got.states, map[string]string{"light.kitchen": "on"}) {
		t.Errorf("update after the restart = %+v", got)
	}
	w.Stop()
	eventually(t, "Home Assistant to see the connection close", func() bool { return ha.Subscribers() == 0 })
}

func TestWatcherStopsAfterGivingUpOnABadToken(t *testing.T) {
	ha := hatest.New(t, lights(), nil, nil)
	w, updates := watching(t, ha, "a-token-it-rejects", "light.kitchen")
	next(t, updates)

	done := make(chan struct{})
	go func() { w.Stop(); w.Stop(); close(done) }()
	select {
	case <-done:
	case <-time.After(waitFor):
		t.Fatal("Stop didn't return after the watcher gave up")
	}
}

func TestWatcherStopLeavesNothingRunning(t *testing.T) {
	ha := hatest.New(t, lights(), nil, nil)
	w, updates := watching(t, ha, hatest.Token, "light.kitchen")
	next(t, updates)

	w.Stop()

	eventually(t, "Home Assistant to see the connection close", func() bool { return ha.Subscribers() == 0 })
	ha.SetState("light.kitchen", "off")
	noUpdate(t, updates)
	w.Stop()
}

func TestWatcherStartedAgainWatchesTheNewLightsOnly(t *testing.T) {
	ha := hatest.New(t, lights(), nil, nil)
	w, updates := watching(t, ha, hatest.Token, "light.kitchen")
	next(t, updates)

	w.Start(context.Background(), homeassistant.New(ha.URL, hatest.Token), []string{"light.island"})
	t.Cleanup(w.Stop)

	got := nextWhere(t, updates, func(u update) bool { _, ok := u.states["light.island"]; return ok })
	if !reflect.DeepEqual(got.states, map[string]string{"light.island": "off"}) {
		t.Errorf("update = %+v, want only the new light", got)
	}
	eventually(t, "the first subscription to end", func() bool { return ha.Subscribers() == 1 })
	ha.SetState("light.kitchen", "off")
	noUpdate(t, updates)
}

func TestWatcherGivesUpOnAConnectionThatStopsAnswering(t *testing.T) {
	// A Home Assistant that signs in and subscribes, then never reads again,
	// so it never answers a ping.
	var mu sync.Mutex
	connections := 0
	mux := http.NewServeMux()
	mux.HandleFunc("/api/websocket", func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		ctx := r.Context()
		wsjson.Write(ctx, conn, map[string]any{"type": "auth_required"})
		var auth map[string]any
		wsjson.Read(ctx, conn, &auth)
		wsjson.Write(ctx, conn, map[string]any{"type": "auth_ok"})
		var sub map[string]any
		wsjson.Read(ctx, conn, &sub)
		wsjson.Write(ctx, conn, map[string]any{"id": sub["id"], "type": "result", "success": true, "result": nil})
		wsjson.Write(ctx, conn, map[string]any{"id": sub["id"], "type": "event", "event": map[string]any{"a": map[string]any{
			"light.kitchen": map[string]any{"s": "off"}}}})
		mu.Lock()
		connections++
		mu.Unlock()
		<-ctx.Done()
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	updates := make(chan update, 16)
	w := homeassistant.NewWatcher(homeassistant.WatcherOptions{
		OnChange:  func(states map[string]string, connected bool) { updates <- update{states, connected} },
		RetryMin:  time.Millisecond,
		RetryMax:  5 * time.Millisecond,
		PingEvery: 20 * time.Millisecond,
	})
	t.Cleanup(w.Stop)

	w.Start(context.Background(), homeassistant.New(srv.URL, hatest.Token), []string{"light.kitchen"})

	if got := next(t, updates); !got.connected || got.states["light.kitchen"] != "off" {
		t.Fatalf("first update = %+v", got)
	}
	if got := next(t, updates); got.connected {
		t.Errorf("update = %+v, want the silent connection reported as lost", got)
	}
	eventually(t, "a reconnect", func() bool { mu.Lock(); defer mu.Unlock(); return connections >= 2 })
}
