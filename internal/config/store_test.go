package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/jpatters/home-calendar/internal/types"
)

func TestReplaceRoundTripsConfig(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(filepath.Join(dir, "config.json"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	input := types.Config{
		Calendars: []types.Calendar{
			{ID: "cal-1", Name: "Family", Color: "#ff0000", URL: "https://example.com/a.ics"},
		},
		Weather: types.Weather{
			Latitude:  49.2827,
			Longitude: -123.1207,
			Units:     "imperial",
			Timezone:  "America/Vancouver",
			Location:  "Vancouver, BC, Canada",
		},
		Tide: types.Tide{
			StationCode: "07120",
			Units:       "imperial",
			Location:    "Victoria",
		},
		SnowDay: types.SnowDay{URL: "https://example.com/snow"},
		Hockey:  types.Hockey{Enabled: true, TeamAbbr: "TOR", TeamName: "Toronto Maple Leafs"},
		Pool:    types.Pool{DeviceURL: "http://pool.example"},
		HotTub:  types.HotTub{Enabled: true, Host: "192.168.1.50"},
		Agent:   types.Agent{Model: "gpt-6-luna", Effort: "none", HobbyModel: "gpt-6-sol", Persona: "callcentre", PersonaVoices: map[string]string{"ziggy": "z", "callcentre": "v"}, VoicePipeline: "01kitchen", QuietStart: "23:00", QuietEnd: "06:00", ReminderLists: []string{"groc"}, RoomLights: []string{"light.kitchen"}},
		Display: types.Display{
			DefaultView:            "day",
			CalendarRefreshSeconds: 120,
			WeatherRefreshSeconds:  600,
			TideRefreshSeconds:     1800,
			BaseballRefreshSeconds: 900,
			HockeyRefreshSeconds:   450,
			PoolRefreshSeconds:     45,
			HotTubRefreshSeconds:   20,
			Theme:                  "ocean",
			Mode:                   "dark",
		},
	}

	saved, err := s.Replace(input)
	if err != nil {
		t.Fatalf("Replace: %v", err)
	}
	if !reflect.DeepEqual(saved, input) {
		t.Errorf("Replace return value differed from input.\ninput=%+v\nsaved=%+v", input, saved)
	}

	reopened, err := Open(filepath.Join(dir, "config.json"))
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	got := reopened.Get()
	if !reflect.DeepEqual(got, input) {
		t.Errorf("persisted config differed from input.\ninput=%+v\ngot=%+v", input, got)
	}
}

func TestNormalizeFillsTideDefaultsWhenEmpty(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	if err := os.WriteFile(path, []byte(`{}`), 0o644); err != nil {
		t.Fatalf("write seed: %v", err)
	}
	s, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	cfg := s.Get()
	if cfg.Tide.Units != "metric" {
		t.Errorf("Tide.Units = %q, want %q", cfg.Tide.Units, "metric")
	}
	if cfg.Display.TideRefreshSeconds <= 0 {
		t.Errorf("Display.TideRefreshSeconds = %d, want positive default",
			cfg.Display.TideRefreshSeconds)
	}
}

func TestNormalizeFillsThemeAndModeDefaultsWhenEmpty(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	if err := os.WriteFile(path, []byte(`{}`), 0o644); err != nil {
		t.Fatalf("write seed: %v", err)
	}
	s, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	got := s.Get().Display
	if got.Theme != "default" {
		t.Errorf("Theme = %q, want %q", got.Theme, "default")
	}
	if got.Mode != "light" {
		t.Errorf("Mode = %q, want %q", got.Mode, "light")
	}
}

func TestNormalizeMigratesLegacyDarkTheme(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	if err := os.WriteFile(path, []byte(`{"display":{"theme":"dark"}}`), 0o644); err != nil {
		t.Fatalf("write seed: %v", err)
	}
	s, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	got := s.Get().Display
	if got.Theme != "default" {
		t.Errorf("Theme = %q, want %q", got.Theme, "default")
	}
	if got.Mode != "dark" {
		t.Errorf("Mode = %q, want %q", got.Mode, "dark")
	}
}

func TestNormalizeMigratesLegacyLightTheme(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	if err := os.WriteFile(path, []byte(`{"display":{"theme":"light"}}`), 0o644); err != nil {
		t.Fatalf("write seed: %v", err)
	}
	s, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	got := s.Get().Display
	if got.Theme != "default" {
		t.Errorf("Theme = %q, want %q", got.Theme, "default")
	}
	if got.Mode != "light" {
		t.Errorf("Mode = %q, want %q", got.Mode, "light")
	}
}

func TestNormalizePreservesValidPaletteAndAutoMode(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	if err := os.WriteFile(path, []byte(`{"display":{"theme":"ocean","mode":"auto"}}`), 0o644); err != nil {
		t.Fatalf("write seed: %v", err)
	}
	s, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	got := s.Get().Display
	if got.Theme != "ocean" {
		t.Errorf("Theme = %q, want %q", got.Theme, "ocean")
	}
	if got.Mode != "auto" {
		t.Errorf("Mode = %q, want %q", got.Mode, "auto")
	}
}

func TestNormalizeFallsBackOnUnknownPalette(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	if err := os.WriteFile(path, []byte(`{"display":{"theme":"neon","mode":"dark"}}`), 0o644); err != nil {
		t.Fatalf("write seed: %v", err)
	}
	s, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	got := s.Get().Display
	if got.Theme != "default" {
		t.Errorf("Theme = %q, want %q", got.Theme, "default")
	}
	if got.Mode != "dark" {
		t.Errorf("Mode = %q, want %q", got.Mode, "dark")
	}
}

func TestBackfillEnabledDefaultsTrueWhenAbsent(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	raw := `{"weather":{"latitude":1,"longitude":2,"units":"metric","timezone":"UTC","location":"x"},"tide":{"latitude":3,"longitude":4},"snowDay":{"url":"z"},"display":{}}`
	if err := os.WriteFile(path, []byte(raw), 0o644); err != nil {
		t.Fatalf("write seed: %v", err)
	}
	s, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	got := s.Get()
	if !got.Weather.Enabled {
		t.Errorf("Weather.Enabled = false, want true")
	}
	if !got.Tide.Enabled {
		t.Errorf("Tide.Enabled = false, want true")
	}
	if !got.SnowDay.Enabled {
		t.Errorf("SnowDay.Enabled = false, want true")
	}
	if !got.Hockey.Enabled {
		t.Errorf("Hockey.Enabled = false, want true")
	}
	if !got.Display.CalendarEnabled {
		t.Errorf("Display.CalendarEnabled = false, want true")
	}
	if !got.Display.ClockEnabled {
		t.Errorf("Display.ClockEnabled = false, want true")
	}
}

func TestBackfillPreservesExplicitFalseAndFillsAbsentFields(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	// Weather and hockey are explicitly disabled; tide present but without
	// enabled; snowDay absent entirely; display present but without the new
	// fields.
	raw := `{"weather":{"enabled":false,"latitude":1,"longitude":2},"tide":{"latitude":3,"longitude":4},"hockey":{"enabled":false,"teamAbbr":"TOR"},"display":{"theme":"ocean"}}`
	if err := os.WriteFile(path, []byte(raw), 0o644); err != nil {
		t.Fatalf("write seed: %v", err)
	}
	s, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	got := s.Get()
	if got.Weather.Enabled {
		t.Errorf("Weather.Enabled = true, want false (explicit)")
	}
	if got.Hockey.Enabled {
		t.Errorf("Hockey.Enabled = true, want false (explicit)")
	}
	if !got.Tide.Enabled {
		t.Errorf("Tide.Enabled = false, want true (absent field)")
	}
	if !got.SnowDay.Enabled {
		t.Errorf("SnowDay.Enabled = false, want true (absent section)")
	}
	if !got.Display.CalendarEnabled {
		t.Errorf("Display.CalendarEnabled = false, want true (absent field)")
	}
	if !got.Display.ClockEnabled {
		t.Errorf("Display.ClockEnabled = false, want true (absent field)")
	}
}

func TestReplacePreservesExplicitlyDisabledFlags(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	s, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	in := s.Get()
	in.Weather.Enabled = false
	in.Tide.Enabled = false
	in.SnowDay.Enabled = false
	in.Hockey.Enabled = false
	in.Display.CalendarEnabled = false
	in.Display.ClockEnabled = false
	if _, err := s.Replace(in); err != nil {
		t.Fatalf("Replace: %v", err)
	}

	reopened, err := Open(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	got := reopened.Get()
	if got.Weather.Enabled {
		t.Errorf("Weather.Enabled = true, want false")
	}
	if got.Tide.Enabled {
		t.Errorf("Tide.Enabled = true, want false")
	}
	if got.SnowDay.Enabled {
		t.Errorf("SnowDay.Enabled = true, want false")
	}
	if got.Hockey.Enabled {
		t.Errorf("Hockey.Enabled = true, want false")
	}
	if got.Display.CalendarEnabled {
		t.Errorf("Display.CalendarEnabled = true, want false")
	}
	if got.Display.ClockEnabled {
		t.Errorf("Display.ClockEnabled = true, want false")
	}
}

func TestEcowittURLRoundTrips(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	s, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	in := s.Get()
	in.Weather.EcowittURL = "http://192.0.2.42/get_livedata_info"
	if _, err := s.Replace(in); err != nil {
		t.Fatalf("Replace: %v", err)
	}
	reopened, err := Open(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	if got := reopened.Get().Weather.EcowittURL; got != in.Weather.EcowittURL {
		t.Errorf("EcowittURL = %q, want %q", got, in.Weather.EcowittURL)
	}
}

func TestNormalizeFallsBackOnUnknownMode(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	if err := os.WriteFile(path, []byte(`{"display":{"theme":"forest","mode":"sunset"}}`), 0o644); err != nil {
		t.Fatalf("write seed: %v", err)
	}
	s, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	cfg := s.Get()
	if _, err := s.Replace(cfg); err != nil {
		t.Fatalf("Replace: %v", err)
	}
	reopened, err := Open(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	got := reopened.Get().Display
	if got.Theme != "forest" {
		t.Errorf("Theme = %q, want %q", got.Theme, "forest")
	}
	if got.Mode != "light" {
		t.Errorf("Mode = %q, want %q", got.Mode, "light")
	}
}

func TestOpenAcceptsConfigWrittenBeforeStationCodes(t *testing.T) {
	// Configs written against the old coordinate-based tide source must still
	// load. The widget stays dormant until a station is chosen rather than
	// failing to start or guessing a station from the coordinates.
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	legacy := `{
	  "tide": {
	    "enabled": true,
	    "latitude": 46.15012,
	    "longitude": -63.29869,
	    "units": "metric",
	    "timezone": "America/Halifax",
	    "location": "Canoe Cove, Prince Edward Island, Canada"
	  }
	}`
	if err := os.WriteFile(path, []byte(legacy), 0o644); err != nil {
		t.Fatalf("write seed: %v", err)
	}

	s, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if code := s.Get().Tide.StationCode; code != "" {
		t.Errorf("Tide.StationCode = %q, want empty; coordinates must not be guessed into a station", code)
	}
}

func TestNormalizeFillsHockeyRefreshDefaultWhenEmpty(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	if err := os.WriteFile(path, []byte(`{}`), 0o644); err != nil {
		t.Fatalf("write seed: %v", err)
	}
	s, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if got := s.Get().Display.HockeyRefreshSeconds; got != 600 {
		t.Errorf("Display.HockeyRefreshSeconds = %d, want default 600", got)
	}
}

func TestNormalizeUpperCasesAndTrimsHockeyAbbrev(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(filepath.Join(dir, "config.json"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	cfg := s.Get()
	cfg.Hockey = types.Hockey{Enabled: true, TeamAbbr: " tor ", TeamName: " Toronto Maple Leafs "}
	saved, err := s.Replace(cfg)
	if err != nil {
		t.Fatalf("Replace: %v", err)
	}
	if saved.Hockey.TeamAbbr != "TOR" {
		t.Errorf("TeamAbbr = %q, want TOR", saved.Hockey.TeamAbbr)
	}
	if saved.Hockey.TeamName != "Toronto Maple Leafs" {
		t.Errorf("TeamName = %q, want trimmed", saved.Hockey.TeamName)
	}
}

func openSeeded(t *testing.T, seed string) *Store {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(seed), 0o644); err != nil {
		t.Fatalf("write seed: %v", err)
	}
	s, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	return s
}

func TestAgentIsDisabledWithDefaultsOnConfigWrittenBeforeAgentExisted(t *testing.T) {
	got := openSeeded(t, `{"weather":{"enabled":true}}`).Get().Agent
	want := types.Agent{
		Enabled:          false,
		Model:            "gpt-6.1-terra",
		Effort:           "low",
		HobbyModel:       "gpt-6.2-astra",
		Persona:          "ziggy",
		PersonaVoices:    map[string]string{"ziggy": "", "callcentre": "uBy7Ka07RtFbWRbno0s3"},
		TextInputEnabled: false,
		QuietStart:       "22:00",
		QuietEnd:         "07:00",
		ReminderLists:    []string{},
		RoomLights:       []string{},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("agent defaults:\n got=%+v\nwant=%+v", got, want)
	}
}

func TestAgentSettingsRoundTrip(t *testing.T) {
	s := openSeeded(t, `{}`)
	in := s.Get()
	in.Agent = types.Agent{
		Enabled:          true,
		Model:            "gpt-6-luna",
		Effort:           "none",
		HobbyModel:       "gpt-6-sol",
		Persona:          "callcentre",
		PersonaVoices:    map[string]string{"ziggy": "zigVoice", "callcentre": ""},
		VoicePipeline:    "01kitchen",
		TextInputEnabled: true,
		QuietStart:       "21:30",
		QuietEnd:         "06:15",
		VoiceDelayMs:     1500,
		ReminderLists:    []string{"groc"},
		RoomLights:       []string{"light.kitchen"},
	}
	saved, err := s.Replace(in)
	if err != nil {
		t.Fatalf("Replace: %v", err)
	}
	if !reflect.DeepEqual(saved.Agent, in.Agent) {
		t.Errorf("saved agent=%+v want %+v", saved.Agent, in.Agent)
	}
}

func TestAgentVoiceDelayIsClampedToZeroToTenSeconds(t *testing.T) {
	for _, tc := range []struct{ in, want int }{{-200, 0}, {0, 0}, {1500, 1500}, {10000, 10000}, {60000, 10000}} {
		s := openSeeded(t, `{}`)
		in := s.Get()
		in.Agent.VoiceDelayMs = tc.in
		saved, err := s.Replace(in)
		if err != nil {
			t.Fatalf("Replace: %v", err)
		}
		if saved.Agent.VoiceDelayMs != tc.want {
			t.Errorf("voice delay %d saved as %d, want %d", tc.in, saved.Agent.VoiceDelayMs, tc.want)
		}
	}
}

func TestAgentPersonaVoicesAreTrimmedAndOnlyForKnownPersonas(t *testing.T) {
	s := openSeeded(t, `{}`)
	in := s.Get()
	in.Agent.PersonaVoices = map[string]string{"ziggy": "  zigVoice ", "pirate": "arr"}
	in.Agent.VoicePipeline = " 01kitchen "

	saved, err := s.Replace(in)

	if err != nil {
		t.Fatalf("Replace: %v", err)
	}
	want := map[string]string{"ziggy": "zigVoice", "callcentre": ""}
	if !reflect.DeepEqual(saved.Agent.PersonaVoices, want) {
		t.Errorf("persona voices = %v, want %v", saved.Agent.PersonaVoices, want)
	}
	if saved.Agent.VoicePipeline != "01kitchen" {
		t.Errorf("voice pipeline = %q, want it trimmed", saved.Agent.VoicePipeline)
	}
}

func TestAgentNormalizeRepairsInvalidValues(t *testing.T) {
	s := openSeeded(t, `{}`)
	in := s.Get()
	in.Agent = types.Agent{
		Enabled:    true,
		Model:      "  ",
		Effort:     "turbo",
		HobbyModel: " ",
		Persona:    "pirate",
		QuietStart: "25:00",
		QuietEnd:   "7am",
	}
	saved, err := s.Replace(in)
	if err != nil {
		t.Fatalf("Replace: %v", err)
	}
	a := saved.Agent
	if a.Model != "gpt-6.1-terra" || a.HobbyModel != "gpt-6.2-astra" || a.Effort != "low" || a.Persona != "ziggy" || a.QuietStart != "22:00" || a.QuietEnd != "07:00" {
		t.Errorf("normalized agent=%+v", a)
	}
}

func TestAgentReminderListsAreAnEmptyListUntilChosen(t *testing.T) {
	s := openSeeded(t, `{"agent":{"enabled":true}}`)
	raw, err := json.Marshal(s.Get().Agent)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"reminderLists":[]`) {
		t.Fatalf("agent = %s, want reminderLists to be []", raw)
	}
}

func TestAgentReminderListsKeepTheChosenListsOnce(t *testing.T) {
	s := openSeeded(t, `{}`)
	in := s.Get()
	in.Agent.ReminderLists = []string{"groc", " ", "groc", "costco"}
	saved, err := s.Replace(in)
	if err != nil {
		t.Fatal(err)
	}
	if got := saved.Agent.ReminderLists; !slices.Equal(got, []string{"groc", "costco"}) {
		t.Fatalf("lists = %v, want [groc costco]", got)
	}
}

func TestAgentRoomLightsAreAnEmptyListUntilChosen(t *testing.T) {
	s := openSeeded(t, `{"agent":{"enabled":true}}`)
	raw, err := json.Marshal(s.Get().Agent)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"roomLights":[]`) {
		t.Fatalf("agent = %s, want roomLights to be []", raw)
	}
}

func TestAgentAnnounceDeviceIsTrimmedAndEmptyUntilChosen(t *testing.T) {
	s := openSeeded(t, `{"agent":{"enabled":true}}`)
	raw, err := json.Marshal(s.Get().Agent)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"announceDevice":""`) {
		t.Fatalf("agent = %s, want announceDevice to be empty", raw)
	}
	in := s.Get()
	in.Agent.AnnounceDevice = "  assist_satellite.kitchen \n"
	saved, err := s.Replace(in)
	if err != nil {
		t.Fatal(err)
	}
	if got := saved.Agent.AnnounceDevice; got != "assist_satellite.kitchen" {
		t.Fatalf("announceDevice = %q, want it trimmed", got)
	}
}

func TestAgentAnnounceDeviceThatIsntExactlyOneVoiceDeviceIsDropped(t *testing.T) {
	for _, id := range []string{"assist_satellite.x,light.kitchen", "assist_satellite.a, assist_satellite.b", "assist_satellite.Kitchen", "assist_satellite.kitchen.voice", "light.kitchen"} {
		s := openSeeded(t, `{}`)
		in := s.Get()
		in.Agent.AnnounceDevice = id
		saved, err := s.Replace(in)
		if err != nil {
			t.Fatal(err)
		}
		if got := saved.Agent.AnnounceDevice; got != "" {
			t.Errorf("announceDevice %q was kept as %q, want it empty", id, got)
		}
	}
}

func TestAgentRoomLightsKeepTheChosenLightsOnce(t *testing.T) {
	s := openSeeded(t, `{}`)
	in := s.Get()
	in.Agent.RoomLights = []string{"light.kitchen", " ", " light.kitchen ", "switch.island"}
	saved, err := s.Replace(in)
	if err != nil {
		t.Fatal(err)
	}
	if got := saved.Agent.RoomLights; !slices.Equal(got, []string{"light.kitchen", "switch.island"}) {
		t.Fatalf("lights = %v, want [light.kitchen switch.island]", got)
	}
}
