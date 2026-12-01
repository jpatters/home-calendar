package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/jpatters/home-calendar/internal/homeassistant/hatest"
	"github.com/jpatters/home-calendar/internal/types"
)

func TestTheRoomIsDarkOnlyWhenEveryLightThatReportsIsOff(t *testing.T) {
	cases := []struct {
		name      string
		states    map[string]string
		connected bool
		dark      bool
	}{
		{"the one light is off", map[string]string{"light.a": "off"}, true, true},
		{"the one light is on", map[string]string{"light.a": "on"}, true, false},
		{"every light is off", map[string]string{"light.a": "off", "switch.b": "off"}, true, true},
		{"one light is on and one off", map[string]string{"light.a": "on", "switch.b": "off"}, true, false},
		{"one light is on and one unavailable", map[string]string{"light.a": "on", "switch.b": "unavailable"}, true, false},
		{"one light is off and one unavailable", map[string]string{"light.a": "off", "switch.b": "unavailable"}, true, true},
		{"one light is off and one unknown", map[string]string{"light.a": "off", "switch.b": "unknown"}, true, true},
		{"every light is unavailable", map[string]string{"light.a": "unavailable", "switch.b": "unavailable"}, true, false},
		{"every light is unknown", map[string]string{"light.a": "unknown", "switch.b": "unavailable"}, true, false},
		{"no light has reported", map[string]string{}, true, false},
		{"the states are not known yet", nil, true, false},
		{"the connection is lost", nil, false, false},
		{"the connection is lost with old states", map[string]string{"light.a": "off"}, false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := roomDark(tc.states, tc.connected); got != tc.dark {
				t.Errorf("roomDark(%v, connected=%v) = %v, want %v", tc.states, tc.connected, got, tc.dark)
			}
		})
	}
}

// kitchenHome is a house with two kitchen lights, a switch, a light that
// isn't exposed to Assist and a fan.
func kitchenHome(t *testing.T) *hatest.Server {
	t.Helper()
	return hatest.New(t,
		[]hatest.Entity{
			{EntityID: "light.kitchen", State: "on", Exposed: true, AreaID: "kitchen", Attributes: map[string]any{"friendly_name": "Kitchen Ceiling"}},
			{EntityID: "light.island", State: "on", Exposed: true, AreaID: "kitchen", Attributes: map[string]any{"friendly_name": "Island Pendants"}},
			{EntityID: "switch.under_cabinet", State: "on", Exposed: true, Attributes: map[string]any{"friendly_name": "Under Cabinet"}},
			{EntityID: "light.attic", State: "off", Exposed: false, Attributes: map[string]any{"friendly_name": "Attic"}},
			{EntityID: "fan.vent", State: "off", Exposed: true, Attributes: map[string]any{"friendly_name": "Vent"}},
		},
		[]hatest.Area{{ID: "kitchen", Name: "Kitchen"}}, nil)
}

// roomServer is a running server whose watcher retries within milliseconds.
type roomServer struct {
	*Server
	openai *fakeResponses
	app    *httptest.Server
}

func newRoomServer(t *testing.T) roomServer {
	t.Helper()
	t.Setenv("HOME_ASSISTANT_URL", "")
	t.Setenv("HOME_ASSISTANT_TOKEN", "")
	openai := newFakeResponses(t, "ok")
	t.Setenv("OPENAI_API_KEY", "sk-test")
	t.Setenv("OPENAI_BASE_URL", openai.URL)
	t.Setenv("GOOGLE_SERVICE_ACCOUNT_JSON", "")
	s, app := startServerWith(t, t.TempDir(), true, "", func(o *Options) { o.lightsRetry = time.Millisecond })
	return roomServer{Server: s, app: app, openai: openai}
}

func (rs roomServer) connect(t *testing.T, ha *hatest.Server) {
	t.Helper()
	if status, _, raw := putHome(t, rs.app.URL, homeBody(ha.URL, hatest.Token)); status != http.StatusOK {
		t.Fatalf("PUT home = %d %s", status, raw)
	}
}

// chooseLights sets which lights light the room, as admin does.
func (rs roomServer) chooseLights(t *testing.T, ids ...string) {
	t.Helper()
	rs.setAgent(t, func(a *types.Agent) { a.RoomLights = ids })
}

// setAgent changes the agent's saved config, as admin does.
func (rs roomServer) setAgent(t *testing.T, change func(*types.Agent)) {
	t.Helper()
	resp, err := http.Get(rs.app.URL + "/api/config")
	if err != nil {
		t.Fatal(err)
	}
	var cfg types.Config
	json.NewDecoder(resp.Body).Decode(&cfg)
	resp.Body.Close()
	change(&cfg.Agent)
	raw, _ := json.Marshal(cfg)
	req, _ := http.NewRequest(http.MethodPut, rs.app.URL+"/api/config", bytes.NewReader(raw))
	if resp, err := http.DefaultClient.Do(req); err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("PUT config: %v %v", err, resp)
	}
}

func nextRoomFrame(t *testing.T, ctx context.Context, conn *websocket.Conn) types.Room {
	t.Helper()
	for {
		if f := readFrame(t, ctx, conn); f.Type == "room" {
			if f.Room == nil {
				t.Fatal("room frame has no room")
			}
			return *f.Room
		}
	}
}

func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func watching(ha *hatest.Server, n int) func() bool {
	return func() bool { return ha.Subscribers() == n }
}

func TestARoomWithNothingChosenIsLitInTheSnapshotAndWatchesNothing(t *testing.T) {
	rs := newRoomServer(t)
	ha := kitchenHome(t)
	rs.connect(t, ha)

	conn, ctx := dialWS(t, rs.app)
	snap := readFrame(t, ctx, conn)

	if snap.Room == nil || snap.Room.Dark {
		t.Errorf("snapshot room = %+v, want a lit room", snap.Room)
	}
	for _, c := range ha.Commands() {
		if c == "subscribe_entities" {
			t.Fatal("the server watched Home Assistant with no lights chosen")
		}
	}
}

func TestTurningOffTheKitchenLightDarkensTheRoomOnEveryDisplay(t *testing.T) {
	rs := newRoomServer(t)
	ha := kitchenHome(t)
	rs.connect(t, ha)
	rs.chooseLights(t, "light.kitchen")
	eventually(t, "the server to watch the light", watching(ha, 1))
	conn, ctx := dialWS(t, rs.app)
	if snap := readFrame(t, ctx, conn); snap.Room == nil || snap.Room.Dark {
		t.Fatalf("snapshot room = %+v, want a lit room while the light is on", snap.Room)
	}

	ha.SetState("light.kitchen", "off")
	if room := nextRoomFrame(t, ctx, conn); !room.Dark {
		t.Fatalf("room frame = %+v, want dark", room)
	}
	later, laterCtx := dialWS(t, rs.app)
	if snap := readFrame(t, laterCtx, later); snap.Room == nil || !snap.Room.Dark {
		t.Errorf("a display connecting in the dark gets room %+v, want dark", snap.Room)
	}
	ha.SetState("light.kitchen", "on")
	if room := nextRoomFrame(t, ctx, conn); room.Dark {
		t.Errorf("room frame = %+v, want lit again", room)
	}
}

func TestTheRoomStaysLitWhileAnyChosenLightIsOnAndFramesComeOnlyWhenItChanges(t *testing.T) {
	rs := newRoomServer(t)
	ha := kitchenHome(t)
	rs.connect(t, ha)
	rs.chooseLights(t, "light.kitchen", "light.island", "switch.under_cabinet")
	eventually(t, "the server to watch the lights", watching(ha, 1))
	conn, ctx := dialWS(t, rs.app)
	readFrame(t, ctx, conn)

	ha.SetState("light.kitchen", "off")
	ha.SetState("light.island", "off")
	ha.SetState("light.attic", "on")
	ha.SetState("switch.under_cabinet", "off")

	if room := nextRoomFrame(t, ctx, conn); !room.Dark {
		t.Errorf("first room frame = %+v, want it only once every light is off", room)
	}
	ha.SetState("light.island", "on")
	if room := nextRoomFrame(t, ctx, conn); room.Dark {
		t.Errorf("room frame = %+v, want lit once one light is on", room)
	}
}

func TestTheRoomGoesDarkWhenEveryLightThatReportsIsOffAndAnUnavailableOneDoesNotCount(t *testing.T) {
	rs := newRoomServer(t)
	ha := kitchenHome(t)
	rs.connect(t, ha)
	rs.chooseLights(t, "light.kitchen", "light.island", "switch.under_cabinet")
	eventually(t, "the server to watch the lights", watching(ha, 1))
	conn, ctx := dialWS(t, rs.app)
	readFrame(t, ctx, conn)

	ha.SetState("light.kitchen", "off")
	ha.SetState("light.island", "off")
	ha.SetState("switch.under_cabinet", "unavailable")

	if room := nextRoomFrame(t, ctx, conn); !room.Dark {
		t.Errorf("first room frame = %+v, want dark: the others are off and the unavailable one is no light on", room)
	}
	ha.SetState("switch.under_cabinet", "on")
	if room := nextRoomFrame(t, ctx, conn); room.Dark {
		t.Errorf("room frame = %+v, want lit once the unavailable light is on", room)
	}
}

func TestTheRoomIsLitWhileTheConnectionIsLostAndDarkAgainOnceBack(t *testing.T) {
	rs := newRoomServer(t)
	ha := kitchenHome(t)
	rs.connect(t, ha)
	rs.chooseLights(t, "light.kitchen")
	eventually(t, "the server to watch the light", watching(ha, 1))
	conn, ctx := dialWS(t, rs.app)
	readFrame(t, ctx, conn)
	ha.SetState("light.kitchen", "off")
	if room := nextRoomFrame(t, ctx, conn); !room.Dark {
		t.Fatalf("room frame = %+v, want dark", room)
	}

	ha.Drop()

	if room := nextRoomFrame(t, ctx, conn); room.Dark {
		t.Errorf("room frame after the drop = %+v, want lit while it's unknown", room)
	}
	if room := nextRoomFrame(t, ctx, conn); !room.Dark {
		t.Errorf("room frame after reconnecting = %+v, want dark again, the light is still off", room)
	}
}

func TestChoosingOtherLightsWatchesThemInstead(t *testing.T) {
	rs := newRoomServer(t)
	ha := kitchenHome(t)
	ha.SetState("light.island", "off")
	rs.connect(t, ha)
	rs.chooseLights(t, "light.kitchen")
	eventually(t, "the server to watch the light", watching(ha, 1))
	conn, ctx := dialWS(t, rs.app)
	readFrame(t, ctx, conn)

	rs.chooseLights(t, "light.island")

	if room := nextRoomFrame(t, ctx, conn); !room.Dark {
		t.Errorf("room frame = %+v, want dark: the newly chosen light is off", room)
	}
	eventually(t, "only the new subscription to remain", watching(ha, 1))

	rs.chooseLights(t)

	if room := nextRoomFrame(t, ctx, conn); room.Dark {
		t.Errorf("room frame = %+v, want lit with no lights chosen", room)
	}
	eventually(t, "the watch to stop", watching(ha, 0))
}

func TestSavingOtherSettingsDoesNotReconnectTheWatch(t *testing.T) {
	rs := newRoomServer(t)
	ha := kitchenHome(t)
	rs.connect(t, ha)
	rs.chooseLights(t, "light.kitchen")
	eventually(t, "the server to watch the light", watching(ha, 1))
	before := ha.Connections()

	rs.chooseLights(t, "light.kitchen", "light.kitchen")
	if status, _ := memoriesRequest(t, http.MethodPut, rs.app.URL+"/api/layout", "null"); status != http.StatusOK {
		t.Fatalf("PUT layout = %d", status)
	}
	conn, ctx := dialWS(t, rs.app)
	readFrame(t, ctx, conn)
	ha.SetState("light.kitchen", "off")
	nextRoomFrame(t, ctx, conn)

	if got := ha.Connections(); got != before {
		t.Errorf("Home Assistant saw %d connections, want the same %d", got, before)
	}
}

func TestChangingTheHomeAssistantConnectionMovesTheWatchToTheNewOne(t *testing.T) {
	rs := newRoomServer(t)
	first := kitchenHome(t)
	rs.connect(t, first)
	rs.chooseLights(t, "light.kitchen")
	eventually(t, "the server to watch the first Home Assistant", watching(first, 1))
	conn, ctx := dialWS(t, rs.app)
	readFrame(t, ctx, conn)
	second := kitchenHome(t)
	second.SetState("light.kitchen", "off")

	rs.connect(t, second)

	if room := nextRoomFrame(t, ctx, conn); !room.Dark {
		t.Errorf("room frame = %+v, want dark: the new Home Assistant's light is off", room)
	}
	eventually(t, "the first watch to end", watching(first, 0))
	eventually(t, "the second watch to start", watching(second, 1))

	if status, _ := memoriesRequest(t, http.MethodDelete, rs.app.URL+"/api/agent/auth/home-assistant", ""); status != http.StatusOK {
		t.Fatalf("DELETE home = %d", status)
	}
	if room := nextRoomFrame(t, ctx, conn); room.Dark {
		t.Errorf("room frame = %+v, want lit once Home Assistant is disconnected", room)
	}
	eventually(t, "the watch to end", watching(second, 0))
}

func TestChoosingLightsBeforeConnectingHomeAssistantStartsTheWatchOnConnecting(t *testing.T) {
	rs := newRoomServer(t)
	ha := kitchenHome(t)
	rs.chooseLights(t, "light.kitchen")

	rs.connect(t, ha)

	eventually(t, "the server to watch the light", watching(ha, 1))
}

func TestShuttingTheServerDownEndsTheWatch(t *testing.T) {
	rs := newRoomServer(t)
	ha := kitchenHome(t)
	rs.connect(t, ha)
	rs.chooseLights(t, "light.kitchen")
	eventually(t, "the server to watch the light", watching(ha, 1))

	rs.Shutdown()

	eventually(t, "the watch to end", watching(ha, 0))
}

func TestAdminCanListTheLightsAndSwitchesToChooseFrom(t *testing.T) {
	rs := newRoomServer(t)
	if status, raw := memoriesRequest(t, http.MethodGet, rs.app.URL+"/api/agent/home-assistant/lights", ""); status != http.StatusConflict {
		t.Errorf("before connecting = %d %s, want 409", status, raw)
	}
	ha := kitchenHome(t)
	rs.connect(t, ha)

	status, raw := memoriesRequest(t, http.MethodGet, rs.app.URL+"/api/agent/home-assistant/lights", "")

	type light struct {
		EntityID string `json:"entityId"`
		Name     string `json:"name"`
		Area     string `json:"area"`
	}
	var got []light
	json.Unmarshal(raw, &got)
	want := []light{
		{"light.kitchen", "Kitchen Ceiling", "Kitchen"},
		{"light.island", "Island Pendants", "Kitchen"},
		{"switch.under_cabinet", "Under Cabinet", ""},
	}
	if status != http.StatusOK || !reflect.DeepEqual(got, want) {
		t.Errorf("lights = %d %s, want the exposed lights and switches only: %+v", status, raw, want)
	}

	ha.Close()
	if status, raw := memoriesRequest(t, http.MethodGet, rs.app.URL+"/api/agent/home-assistant/lights", ""); status != http.StatusBadGateway || !strings.Contains(string(raw), "reach Home Assistant") {
		t.Errorf("with Home Assistant gone = %d %s, want 502 saying it couldn't reach it", status, raw)
	}
}

func TestZiggyIsToldTheRoomIsDarkOnlyWhileItIs(t *testing.T) {
	rs := newRoomServer(t)
	ha := kitchenHome(t)
	rs.connect(t, ha)
	// Equal quiet hours never happen, so Ziggy is up whatever time the test runs.
	rs.setAgent(t, func(a *types.Agent) { a.QuietStart, a.QuietEnd = "00:00", "00:00" })
	rs.chooseLights(t, "light.kitchen")
	eventually(t, "the server to watch the light", watching(ha, 1))
	conn, ctx := dialWS(t, rs.app)
	readFrame(t, ctx, conn)
	const sentence = "The kitchen lights are off, so your room is dark and your lamp is on."

	postConverse(t, rs.app, `{"conversation_id":"lit","query":"hello"}`)
	ha.SetState("light.kitchen", "off")
	nextRoomFrame(t, ctx, conn)
	postConverse(t, rs.app, `{"conversation_id":"dark","query":"hello"}`)

	bodies := rs.openai.requestBodies()
	if len(bodies) != 2 {
		t.Fatalf("model got %d requests, want 2", len(bodies))
	}
	if strings.Contains(bodies[0], sentence) {
		t.Errorf("the lit turn says the room is dark:\n%s", bodies[0])
	}
	if !strings.Contains(bodies[1], sentence) {
		t.Errorf("the dark turn doesn't say %q:\n%s", sentence, bodies[1])
	}
}
