package types

import (
	"encoding/json"
	"time"
)

type Calendar struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Color string `json:"color"`
	URL   string `json:"url"`
}

type Weather struct {
	Enabled    bool    `json:"enabled"`
	Latitude   float64 `json:"latitude"`
	Longitude  float64 `json:"longitude"`
	Units      string  `json:"units"`
	Timezone   string  `json:"timezone"`
	Location   string  `json:"location"`
	EcowittURL string  `json:"ecowittUrl"`
}

// Tide identifies a CHS tide station by its five-character station code
// (e.g. "01710" for Canoe Cove). Location holds the station's official name.
type Tide struct {
	Enabled     bool   `json:"enabled"`
	StationCode string `json:"stationCode"`
	Units       string `json:"units"`
	Location    string `json:"location"`
}

type Display struct {
	DefaultView            string `json:"defaultView"`
	CalendarRefreshSeconds int    `json:"calendarRefreshSeconds"`
	WeatherRefreshSeconds  int    `json:"weatherRefreshSeconds"`
	TideRefreshSeconds     int    `json:"tideRefreshSeconds"`
	BaseballRefreshSeconds int    `json:"baseballRefreshSeconds"`
	HockeyRefreshSeconds   int    `json:"hockeyRefreshSeconds"`
	PoolRefreshSeconds     int    `json:"poolRefreshSeconds"`
	HotTubRefreshSeconds   int    `json:"hotTubRefreshSeconds"`
	Theme                  string `json:"theme"`
	Mode                   string `json:"mode"`
	CalendarEnabled        bool   `json:"calendarEnabled"`
	ClockEnabled           bool   `json:"clockEnabled"`
}

type SnowDay struct {
	Enabled bool   `json:"enabled"`
	URL     string `json:"url"`
}

type Baseball struct {
	Enabled  bool   `json:"enabled"`
	TeamID   int    `json:"teamId"`
	TeamName string `json:"teamName"`
	TeamAbbr string `json:"teamAbbr"`
}

// Hockey configures the NHL widget. TeamAbbr is the league's three-letter
// team code (e.g. "TOR"), which is how every NHL schedule endpoint is keyed.
type Hockey struct {
	Enabled  bool   `json:"enabled"`
	TeamAbbr string `json:"teamAbbr"`
	TeamName string `json:"teamName"`
}

type Pool struct {
	Enabled   bool   `json:"enabled"`
	DeviceURL string `json:"deviceUrl"`
}

// Agent configures the personal assistant. Model and Effort are passed to the
// OpenAI Responses API. QuietStart/QuietEnd ("HH:MM", local time) are the hours
// the on-screen character sleeps. API credentials are never stored here; they come from the environment.
type Agent struct {
	Enabled bool   `json:"enabled"`
	Model   string `json:"model"`
	Effort  string `json:"effort"`
	// HobbyModel is the model Ziggy invents new hobbies with.
	HobbyModel string `json:"hobbyModel"`
	// Persona picks who the assistant is: "ziggy", the pixel housemate, or
	// "callcentre", Vikram from the call centre.
	Persona string `json:"persona"`
	// PersonaVoices are the ElevenLabs voice ids each persona speaks in, by
	// persona; "" leaves the voice pipeline's voice as it is.
	PersonaVoices map[string]string `json:"personaVoices"`
	// VoicePipeline is the id of the Home Assistant Assist pipeline whose
	// voice follows the persona; "" for none.
	VoicePipeline    string `json:"voicePipeline"`
	TextInputEnabled bool   `json:"textInputEnabled"`
	QuietStart       string `json:"quietStart"`
	QuietEnd         string `json:"quietEnd"`
	// VoiceDelayMs is how long the display waits before Ziggy starts talking
	// on a spoken turn, so the animation lines up with the voice device.
	VoiceDelayMs int `json:"voiceDelayMs"`
	// ReminderLists are the ids of the Apple Reminders lists Ziggy may read
	// and change.
	ReminderLists []string `json:"reminderLists"`
	// RoomLights are the Home Assistant entity ids of the lights (or switches)
	// whose state lights or darkens Ziggy's room on the display.
	RoomLights []string `json:"roomLights"`
	// AnnounceDevice is the Home Assistant assist_satellite entity id of the
	// voice device that says when a timer ends; empty for none.
	AnnounceDevice string `json:"announceDevice"`
}

// Room is the state of Ziggy's room as the display draws it. Dark is true
// when the room's lights are known to be off.
type Room struct {
	Dark bool `json:"dark"`
}

// InventedHobby is a hobby Ziggy made up and drew himself. Doing completes
// "Ziggy is ...". Frames are two 12x10 drawings of the prop he holds, one
// char per pixel: "." transparent, "k" the room's ink, or a Palette key
// ("1".."6") whose colour is "#rrggbb".
type InventedHobby struct {
	ID      string            `json:"id"`
	Name    string            `json:"name"`
	Doing   string            `json:"doing"`
	Posture string            `json:"posture"`
	Spot    string            `json:"spot"`
	Palette map[string]string `json:"palette"`
	Frames  [][]string        `json:"frames"`
	Created time.Time         `json:"created"`
}

// HotTub configures the Gecko in.touch2 hot tub widget. Host is the module's
// LAN address as "ip" or "ip:port"; the port defaults to 10022.
type HotTub struct {
	Enabled bool   `json:"enabled"`
	Host    string `json:"host"`
}

type Config struct {
	Calendars []Calendar `json:"calendars"`
	Weather   Weather    `json:"weather"`
	Tide      Tide       `json:"tide"`
	SnowDay   SnowDay    `json:"snowDay"`
	Baseball  Baseball   `json:"baseball"`
	Hockey    Hockey     `json:"hockey"`
	Pool      Pool       `json:"pool"`
	HotTub    HotTub     `json:"hotTub"`
	Agent     Agent      `json:"agent"`
	Display   Display    `json:"display"`
	// Layout is the display's serialized dockview layout. The server treats
	// it as opaque; only the frontend interprets it.
	Layout json.RawMessage `json:"layout,omitempty"`
}

type Event struct {
	ID            string    `json:"id"`
	CalendarID    string    `json:"calendarId"`
	CalendarName  string    `json:"calendarName"`
	CalendarColor string    `json:"calendarColor"`
	Title         string    `json:"title"`
	Start         time.Time `json:"start"`
	End           time.Time `json:"end"`
	AllDay        bool      `json:"allDay"`
	Location      string    `json:"location,omitempty"`
	Description   string    `json:"description,omitempty"`
}

// MarshalJSON emits Start/End as date-only strings ("YYYY-MM-DD") for all-day
// events so browsers don't timezone-shift them. Timed events use RFC3339.
func (e Event) MarshalJSON() ([]byte, error) {
	type alias Event
	startFmt, endFmt := time.RFC3339, time.RFC3339
	if e.AllDay {
		startFmt, endFmt = "2006-01-02", "2006-01-02"
	}
	return json.Marshal(&struct {
		alias
		Start string `json:"start"`
		End   string `json:"end"`
	}{
		alias: alias(e),
		Start: e.Start.Format(startFmt),
		End:   e.End.Format(endFmt),
	})
}

type WeatherCurrent struct {
	Time          time.Time `json:"time"`
	TemperatureC  float64   `json:"temperatureC"`
	ApparentC     float64   `json:"apparentC"`
	Humidity      int       `json:"humidity"`
	WindSpeed     float64   `json:"windSpeed"`
	WeatherCode   int       `json:"weatherCode"`
	IsDay         bool      `json:"isDay"`
	Precipitation float64   `json:"precipitation"`
}

type WeatherDaily struct {
	Date         string  `json:"date"`
	MaxC         float64 `json:"maxC"`
	MinC         float64 `json:"minC"`
	WeatherCode  int     `json:"weatherCode"`
	Sunrise      string  `json:"sunrise"`
	Sunset       string  `json:"sunset"`
	PrecipMM     float64 `json:"precipMM"`
	WindSpeedMax float64 `json:"windSpeedMax"`
}

type WeatherSnapshot struct {
	UpdatedAt time.Time       `json:"updatedAt"`
	Units     string          `json:"units"`
	Timezone  string          `json:"timezone"`
	Current   WeatherCurrent  `json:"current"`
	Daily     []WeatherDaily  `json:"daily"`
	Station   *WeatherStation `json:"station,omitempty"`
}

type WeatherStation struct {
	UpdatedAt      time.Time `json:"updatedAt"`
	HasOutdoor     bool      `json:"hasOutdoor"`
	HasIndoor      bool      `json:"hasIndoor"`
	IndoorTempC    float64   `json:"indoorTempC"`
	IndoorHumidity int       `json:"indoorHumidity"`
	PressureHPa    float64   `json:"pressureHPa"`
	WindGust       float64   `json:"windGust"`
	WindDirection  int       `json:"windDirection"`
	HasSolar       bool      `json:"hasSolar"`
	SolarWM2       float64   `json:"solarWM2"`
	HasRain        bool      `json:"hasRain"`
	RainRate       float64   `json:"rainRate"`
	RainEvent      float64   `json:"rainEvent"`
	RainDaily      float64   `json:"rainDaily"`
	RainWeekly     float64   `json:"rainWeekly"`
	RainMonthly    float64   `json:"rainMonthly"`
	RainYearly     float64   `json:"rainYearly"`
}

type TideEvent struct {
	Time         time.Time `json:"time"`
	Type         string    `json:"type"`
	HeightMeters float64   `json:"heightMeters"`
}

type TideSnapshot struct {
	UpdatedAt     time.Time   `json:"updatedAt"`
	Units         string      `json:"units"`
	CurrentMeters float64     `json:"currentMeters"`
	Events        []TideEvent `json:"events"`
}

type SnowDaySnapshot struct {
	UpdatedAt   time.Time `json:"updatedAt"`
	URL         string    `json:"url"`
	Location    string    `json:"location"`
	RegionName  string    `json:"regionName"`
	MorningTime time.Time `json:"morningTime"`
	Probability int       `json:"probability"`
	Score       int       `json:"score"`
	Category    string    `json:"category"`
}

type BaseballGame struct {
	GameTime      time.Time `json:"gameTime"`
	Opponent      string    `json:"opponent"`
	OpponentAbbr  string    `json:"opponentAbbr"`
	HomeAway      string    `json:"homeAway"`
	Venue         string    `json:"venue,omitempty"`
	Status        string    `json:"status"`
	IsFinal       bool      `json:"isFinal"`
	IsLive        bool      `json:"isLive"`
	TeamScore     int       `json:"teamScore"`
	OpponentScore int       `json:"opponentScore"`
	GameType      string    `json:"gameType"`
	Inning        int       `json:"inning,omitempty"`
	InningHalf    string    `json:"inningHalf,omitempty"`
	Outs          int       `json:"outs,omitempty"`
}

type BaseballSnapshot struct {
	UpdatedAt  time.Time     `json:"updatedAt"`
	TeamID     int           `json:"teamId"`
	TeamName   string        `json:"teamName"`
	TeamAbbr   string        `json:"teamAbbr"`
	LiveGame   *BaseballGame `json:"liveGame"`
	LatestGame *BaseballGame `json:"latestGame"`
	NextGame   *BaseballGame `json:"nextGame"`
}

// HockeyGame is one NHL game from the team's point of view. Status is the
// raw NHL gameState code ("OFF", "LIVE", "FUT", ...), not display text; the
// IsFinal/IsLive flags are the interpreted form. Period and PeriodType
// describe the current period while live, or the final period once complete
// ("OT"/"SO" mark games decided past regulation). Clock and InIntermission
// are only populated for a live game.
type HockeyGame struct {
	GameTime       time.Time `json:"gameTime"`
	Opponent       string    `json:"opponent"`
	OpponentAbbr   string    `json:"opponentAbbr"`
	HomeAway       string    `json:"homeAway"`
	Venue          string    `json:"venue,omitempty"`
	Status         string    `json:"status"`
	IsFinal        bool      `json:"isFinal"`
	IsLive         bool      `json:"isLive"`
	TeamScore      int       `json:"teamScore"`
	OpponentScore  int       `json:"opponentScore"`
	GameType       int       `json:"gameType"`
	Period         int       `json:"period,omitempty"`
	PeriodType     string    `json:"periodType,omitempty"`
	Clock          string    `json:"clock,omitempty"`
	InIntermission bool      `json:"inIntermission,omitempty"`
}

type HockeySnapshot struct {
	UpdatedAt  time.Time   `json:"updatedAt"`
	TeamAbbr   string      `json:"teamAbbr"`
	TeamName   string      `json:"teamName"`
	LiveGame   *HockeyGame `json:"liveGame"`
	LatestGame *HockeyGame `json:"latestGame"`
	NextGame   *HockeyGame `json:"nextGame"`
}

// PoolSnapshot is one reading from the pool heater. MinTargetC and MaxTargetC
// are the setpoint limits the thermostat reports.
type PoolSnapshot struct {
	UpdatedAt    time.Time `json:"updatedAt"`
	TemperatureC float64   `json:"temperatureC"`
	TargetC      float64   `json:"targetC"`
	MinTargetC   float64   `json:"minTargetC"`
	MaxTargetC   float64   `json:"maxTargetC"`
	Heating      bool      `json:"heating"`
}

// HotTubSnapshot is one reading from the hot tub. TargetF is the user's
// setpoint; MinTargetF and MaxTargetF are the limits the spa pack allows it to
// be set to.
type HotTubSnapshot struct {
	UpdatedAt    time.Time `json:"updatedAt"`
	TemperatureF float64   `json:"temperatureF"`
	TargetF      float64   `json:"targetF"`
	MinTargetF   float64   `json:"minTargetF"`
	MaxTargetF   float64   `json:"maxTargetF"`
	Heating      bool      `json:"heating"`
}

// AgentState is what the on-screen character should be doing for the most
// recent conversation turn.
type AgentState string

const (
	AgentIdle     AgentState = "idle"
	AgentThinking AgentState = "thinking"
	AgentTalking  AgentState = "talking"
	AgentError    AgentState = "error"
)

// AgentSnapshot describes the latest conversation turn. Heard is what the user
// said (or typed); Reply is the agent's answer, empty while thinking. Tool names
// the tool being run while thinking, if any. Spoken is true when the turn came
// from a voice device that will also speak the answer. Ready is
// false when the agent has no OpenAI credentials; CalendarWritable is false
// when no Google service account is configured.
type AgentSnapshot struct {
	State            AgentState `json:"state"`
	Heard            string     `json:"heard"`
	Reply            string     `json:"reply"`
	Tool             string     `json:"tool,omitempty"`
	Spoken           bool       `json:"spoken,omitempty"`
	At               time.Time  `json:"at"`
	Ready            bool       `json:"ready"`
	CalendarWritable bool       `json:"calendarWritable"`
}

func DefaultConfig() Config {
	return Config{
		Calendars: []Calendar{},
		Weather: Weather{
			Enabled:   true,
			Latitude:  43.65,
			Longitude: -79.38,
			Units:     "metric",
			Timezone:  "auto",
			Location:  "Toronto, Ontario, Canada",
		},
		Tide: Tide{
			Enabled: true,
			Units:   "metric",
		},
		SnowDay: SnowDay{
			Enabled: true,
		},
		Baseball: Baseball{
			Enabled: true,
		},
		Hockey: Hockey{
			Enabled: true,
		},
		Pool: Pool{
			Enabled:   true,
			DeviceURL: "http://pool-thermostat.local",
		},
		Agent: Agent{
			Model:      "gpt-6.1-terra",
			Effort:     "low",
			HobbyModel: "gpt-6.2-astra",
			Persona:    "ziggy",
			// Vikram's voice: an Indian English voice from ElevenLabs.
			PersonaVoices: map[string]string{"ziggy": "", "callcentre": "uBy7Ka07RtFbWRbno0s3"},
			QuietStart:    "22:00",
			QuietEnd:      "07:00",
		},
		Display: Display{
			DefaultView:            "week",
			CalendarRefreshSeconds: 300,
			WeatherRefreshSeconds:  900,
			TideRefreshSeconds:     600,
			BaseballRefreshSeconds: 600,
			HockeyRefreshSeconds:   600,
			PoolRefreshSeconds:     30,
			HotTubRefreshSeconds:   30,
			Theme:                  "default",
			Mode:                   "light",
			CalendarEnabled:        true,
			ClockEnabled:           true,
		},
	}
}

// ScreenCard is what Ziggy has put on the wall display's screen: markdown
// under a title, with the web page it mainly came from, if any. It is held
// in memory only.
type ScreenCard struct {
	Title    string    `json:"title"`
	Markdown string    `json:"markdown"`
	Source   string    `json:"source,omitempty"`
	At       time.Time `json:"at"`
}

// Timer is a countdown Ziggy set. A reminder is a timer with a Message.
// Label names it ("pasta"). Due is when it ends; Ended is when it did, zero
// while it runs.
type Timer struct {
	ID      string    `json:"id"`
	Label   string    `json:"label,omitempty"`
	Message string    `json:"message,omitempty"`
	Due     time.Time `json:"due"`
	Created time.Time `json:"created"`
	Ended   time.Time `json:"ended,omitzero"`
}

// Timers is every timer, running and ended, with the server's time when the
// list was sent, so a display can correct for a clock that differs.
type Timers struct {
	Now    time.Time `json:"now"`
	Timers []Timer   `json:"timers"`
}
