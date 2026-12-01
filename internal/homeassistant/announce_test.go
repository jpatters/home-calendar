package homeassistant_test

import (
	"context"
	"errors"
	"net"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jpatters/home-calendar/internal/homeassistant"
	"github.com/jpatters/home-calendar/internal/homeassistant/hatest"
)

// voiceHome has two voice devices that aren't exposed to Assist (as is usual
// for satellites), an exposed one, and a light.
func voiceHome(t *testing.T) *hatest.Server {
	t.Helper()
	return hatest.New(t,
		[]hatest.Entity{
			{EntityID: "assist_satellite.kitchen_voice", State: "idle", Attributes: map[string]any{"friendly_name": "Kitchen Voice", "supported_features": 3.0}},
			{EntityID: "assist_satellite.den", State: "idle", Exposed: true, Attributes: map[string]any{"supported_features": 1.0}},
			{EntityID: "light.kitchen", State: "on", Exposed: true, Attributes: map[string]any{"friendly_name": "Kitchen Ceiling"}},
		},
		nil, nil)
}

func TestAnnounceAsksTheVoiceDeviceToSayTheMessage(t *testing.T) {
	s := voiceHome(t)

	err := client(s).Announce(context.Background(), "assist_satellite.kitchen_voice", "Your pasta timer is done.")

	if err != nil {
		t.Fatalf("Announce: %v", err)
	}
	want := []hatest.Call{{Domain: "assist_satellite", Service: "announce", EntityID: "assist_satellite.kitchen_voice", Data: map[string]any{"message": "Your pasta timer is done."}}}
	if got := s.Calls(); !reflect.DeepEqual(got, want) {
		t.Errorf("calls = %+v, want %+v", got, want)
	}
}

// notOneVoiceDevice are ids that aren't exactly one voice device's: Home
// Assistant would split a list and make several devices speak.
var notOneVoiceDevice = []string{
	"",
	"assist_satellite",
	"assist_satellite.",
	"assist_satellite.x,light.kitchen",
	"assist_satellite.a, assist_satellite.b",
	"assist_satellite.kitchen\nlight.kitchen",
	"assist_satellite.kitchen\n",
	"assist_satellite.kitchen ",
	" assist_satellite.kitchen",
	"assist_satellite.Kitchen",
	"Assist_satellite.kitchen",
	"assist_satellite.kitchen.voice",
	"assist_satellite..kitchen",
	"assist_satellite.kitchen-voice",
	"assist_satellite.küche",
}

func TestOnlyOneCanonicalVoiceDeviceIdIsAVoiceDevice(t *testing.T) {
	for _, id := range []string{"assist_satellite.kitchen_voice", "assist_satellite.den", "assist_satellite.x", "assist_satellite.room_2", "assist_satellite._"} {
		if !homeassistant.IsSatelliteID(id) {
			t.Errorf("IsSatelliteID(%q) = false, want true", id)
		}
	}
	for _, id := range append([]string{"light.kitchen", "media_player.assist_satellite"}, notOneVoiceDevice...) {
		if homeassistant.IsSatelliteID(id) {
			t.Errorf("IsSatelliteID(%q) = true, want false", id)
		}
	}
}

func TestAnnounceRefusesAnythingButAVoiceDeviceWithoutCallingHomeAssistant(t *testing.T) {
	s := voiceHome(t)

	for _, id := range append([]string{"light.kitchen", "lock.front_door", "script.goodnight", "media_player.assist_satellite"}, notOneVoiceDevice...) {
		err := client(s).Announce(context.Background(), id, "Hello.")

		if err == nil || !strings.Contains(err.Error(), "voice device") {
			t.Errorf("Announce(%q) err = %v, want a refusal", id, err)
		}
	}
	if s.Attempts() != 0 {
		t.Errorf("Home Assistant was contacted %d times", s.Attempts())
	}
}

func TestAnnounceToABusyVoiceDeviceFails(t *testing.T) {
	s := voiceHome(t)
	s.BusySatellite(1)

	first := client(s).Announce(context.Background(), "assist_satellite.kitchen_voice", "Your timer is done.")
	second := client(s).Announce(context.Background(), "assist_satellite.kitchen_voice", "Your timer is done.")

	if first == nil || errors.Is(first, homeassistant.ErrUnconfirmed) {
		t.Errorf("the busy announcement: err = %v, want a failure", first)
	}
	if second != nil {
		t.Errorf("the next announcement: err = %v", second)
	}
	if got := len(s.Calls()); got != 1 {
		t.Errorf("%d announcements were made, want 1", got)
	}
}

func TestTwoAnnouncementsAtOnceMakeTheSecondBusy(t *testing.T) {
	s := voiceHome(t)
	s.DelayServices(300 * time.Millisecond)
	done := make(chan error)
	go func() { done <- client(s).Announce(context.Background(), "assist_satellite.kitchen_voice", "One.") }()
	time.Sleep(100 * time.Millisecond)

	overlapping := client(s).Announce(context.Background(), "assist_satellite.kitchen_voice", "Two.")

	if overlapping == nil {
		t.Error("an announcement during another one succeeded")
	}
	if err := <-done; err != nil {
		t.Errorf("the first announcement: %v", err)
	}
}

// An announcement blocks until it has been played, so one that outlasts the
// deadline may well have been heard and must not be taken for a failure.
func TestASlowAnnouncementIsReportedAsUnconfirmed(t *testing.T) {
	s := voiceHome(t)
	s.DelayServices(2 * time.Second)
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()

	err := client(s).Announce(ctx, "assist_satellite.kitchen_voice", "Your timer is done.")

	if !errors.Is(err, homeassistant.ErrUnconfirmed) {
		t.Errorf("err = %v, want ErrUnconfirmed", err)
	}
}

// Once the command is on its way the device may be speaking, so a connection
// that drops before the answer must not be taken for a failure.
func TestAnAnnouncementWhoseConnectionDropsBeforeTheAnswerIsUnconfirmed(t *testing.T) {
	s := voiceHome(t)
	s.DropAfterAnnounce(1)

	err := client(s).Announce(context.Background(), "assist_satellite.kitchen_voice", "Your timer is done.")

	if !errors.Is(err, homeassistant.ErrUnconfirmed) {
		t.Errorf("err = %v, want ErrUnconfirmed", err)
	}
	if got := len(s.Calls()); got != 1 {
		t.Errorf("Home Assistant took %d announcements, want 1", got)
	}
}

func TestAnAnnouncementHomeAssistantRefusesIsAnOrdinaryFailure(t *testing.T) {
	s := voiceHome(t)
	s.FailServices("home_assistant_error", "Entity is not available")

	err := client(s).Announce(context.Background(), "assist_satellite.kitchen_voice", "Your timer is done.")

	if err == nil || errors.Is(err, homeassistant.ErrUnconfirmed) || !strings.Contains(err.Error(), "Entity is not available") {
		t.Errorf("err = %v, want Home Assistant's refusal", err)
	}
}

func TestAnAnnouncementThatCantReachHomeAssistantIsAnOrdinaryFailure(t *testing.T) {
	s := voiceHome(t)
	s.Close()

	err := client(s).Announce(context.Background(), "assist_satellite.kitchen_voice", "Your timer is done.")

	if err == nil || errors.Is(err, homeassistant.ErrUnconfirmed) || errors.Is(err, homeassistant.ErrBadToken) {
		t.Errorf("err = %v, want a failure to connect", err)
	}
}

// silentHost takes connections and never answers, as a hung Home Assistant
// or a host that black-holes traffic does.
func silentHost(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var held []net.Conn
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			mu.Lock()
			held = append(held, c)
			mu.Unlock()
		}
	}()
	t.Cleanup(func() {
		ln.Close()
		mu.Lock()
		defer mu.Unlock()
		for _, c := range held {
			c.Close()
		}
	})
	return "http://" + ln.Addr().String()
}

// Connecting and signing in have the client's usual short limit; only the
// wait for the device to finish speaking has the long one.
func TestAnAnnouncementGivesUpOnAHomeAssistantThatDoesntAnswerAsSoonAsAnyCall(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	start := time.Now()

	err := homeassistant.New(silentHost(t), hatest.Token).Announce(ctx, "assist_satellite.kitchen_voice", "Hi.")

	took := time.Since(start)
	if err == nil || errors.Is(err, homeassistant.ErrUnconfirmed) {
		t.Errorf("err = %v, want a failure to connect", err)
	}
	if took > 12*time.Second {
		t.Errorf("Announce gave up after %v, want the 8 s limit of the client's other calls", took)
	}
}

func TestAnnounceWithAWrongTokenIsErrBadToken(t *testing.T) {
	s := voiceHome(t)

	err := homeassistant.New(s.URL, "wrong").Announce(context.Background(), "assist_satellite.kitchen_voice", "Hi.")

	if !errors.Is(err, homeassistant.ErrBadToken) {
		t.Errorf("err = %v, want ErrBadToken", err)
	}
}

func TestSatellitesListsEveryVoiceDeviceExposedOrNot(t *testing.T) {
	s := voiceHome(t)

	got, err := client(s).Satellites(context.Background())

	if err != nil {
		t.Fatalf("Satellites: %v", err)
	}
	want := []homeassistant.Satellite{
		{EntityID: "assist_satellite.den", Name: "assist_satellite.den"},
		{EntityID: "assist_satellite.kitchen_voice", Name: "Kitchen Voice"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("satellites = %+v, want %+v", got, want)
	}
	if calls := s.Calls(); len(calls) != 0 {
		t.Errorf("listing called a service: %+v", calls)
	}
}

func TestSatellitesIsAnEmptyListWhenThereAreNone(t *testing.T) {
	got, err := client(home(t)).Satellites(context.Background())

	if err != nil || got == nil || len(got) != 0 {
		t.Errorf("Satellites = %#v, %v; want an empty list", got, err)
	}
}

func TestControlStillCannotDoAnythingToAVoiceDevice(t *testing.T) {
	s := voiceHome(t)

	den := mustFind(t, mustDevices(t, s), "assist_satellite.den")
	_, err := client(s).Control(context.Background(), "assist_satellite.den", "announce", nil, "Hi.")

	if len(den.Actions) != 0 {
		t.Errorf("the exposed voice device offers %v, want nothing", den.Actions)
	}
	if err == nil || len(s.Calls()) != 0 {
		t.Errorf("Control of a voice device: err = %v, calls %+v; want a refusal", err, s.Calls())
	}
}
