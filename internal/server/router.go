package server

import (
	"context"
	"errors"
	"log"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"code.dny.dev/ssrf"
	"github.com/jpatters/home-calendar/internal/agent"
	"github.com/jpatters/home-calendar/internal/baseball"
	"github.com/jpatters/home-calendar/internal/chatgpt"
	"github.com/jpatters/home-calendar/internal/config"
	"github.com/jpatters/home-calendar/internal/diary"
	"github.com/jpatters/home-calendar/internal/hobbies"
	"github.com/jpatters/home-calendar/internal/hockey"
	"github.com/jpatters/home-calendar/internal/homeassistant"
	"github.com/jpatters/home-calendar/internal/hottub"
	"github.com/jpatters/home-calendar/internal/ical"
	"github.com/jpatters/home-calendar/internal/memories"
	"github.com/jpatters/home-calendar/internal/pool"
	"github.com/jpatters/home-calendar/internal/secrets"
	"github.com/jpatters/home-calendar/internal/snowday"
	"github.com/jpatters/home-calendar/internal/tide"
	"github.com/jpatters/home-calendar/internal/timers"
	"github.com/jpatters/home-calendar/internal/types"
	"github.com/jpatters/home-calendar/internal/voices"
	"github.com/jpatters/home-calendar/internal/weather"
)

type Server struct {
	// voicePending is set while a persona voice switch has failed, so the
	// next save tries it again.
	voicePending atomic.Bool

	cfg      *config.Store
	secrets  *secrets.Store
	memories *memories.Store
	voices   *voices.Store
	hobbies  *hobbies.Store
	diary    *diary.Store
	// saveLog keeps one logged turn in the diary. logMu guards logQueue (the
	// turns waiting to be saved, in order) and logDraining (whether a
	// goroutine is saving them); logSaves counts that goroutine so Shutdown can
	// wait for it.
	saveLog     func(diary.LogItem) error
	logMu       sync.Mutex
	logQueue    []diary.LogItem
	logDraining bool
	logSaves    sync.WaitGroup
	// modelMu guards modelBusy and diaryDeleted. modelBusy names the
	// background model request that is running, if one is (modelHobby or
	// modelDiary): they run one at a time. diaryDeleted is the date whose entry
	// an admin deleted, which the schedule doesn't write again.
	modelMu      sync.Mutex
	modelBusy    string
	diaryDeleted string
	now          func() time.Time
	// heardMu guards heard, the latest hearing not yet taken by a spoken
	// request.
	heardMu sync.Mutex
	heard   *hearing
	chatgpt *chatgpt.Client
	// credMu serializes rebuilding the agent's capabilities.
	credMu   sync.Mutex
	ical     *ical.Fetcher
	weather  *weather.Fetcher
	snowday  *snowday.Fetcher
	tide     *tide.Fetcher
	baseball *baseball.Fetcher
	hockey   *hockey.Fetcher
	pool     *pool.Fetcher
	hottub   *hottub.Fetcher
	agent    *agent.Agent
	screen   *screen
	room     *room
	// lightsMu serializes pointing watcher at the chosen lights; lightsWatching
	// is what it is pointed at ("" for nothing).
	lightsMu       sync.Mutex
	lightsWatching string
	watcher        *homeassistant.Watcher
	imageClient    *http.Client
	hub            *Hub
	rootCtx        context.Context
	// stopHobbies ends the hobby schedule; hobbiesStopped closes once it has.
	stopHobbies    context.CancelFunc
	hobbiesStopped chan struct{}
	stopDiary      context.CancelFunc
	diaryStopped   chan struct{}
	timers         *timerHolder
	// announceMu guards announceQueue, the ended timers waiting to be
	// announced in order; announceReady wakes the announcer. stopTimers ends
	// the timers loop and the announcer, and timersStopped counts them.
	announceMu       sync.Mutex
	announceQueue    []types.Timer
	announceReady    chan struct{}
	stopTimers       context.CancelFunc
	timersStopped    sync.WaitGroup
	geocode          func(ctx context.Context, query string) ([]weather.GeoResult, error)
	teamSearch       func(ctx context.Context, query string) ([]baseball.TeamResult, error)
	hockeyTeamSearch func(ctx context.Context, query string) ([]hockey.TeamResult, error)
	stationSearch    func(ctx context.Context, query string) ([]tide.StationResult, error)
}

// Options are the server's dependencies.
type Options struct {
	Config   *config.Store
	Secrets  *secrets.Store
	Memories *memories.Store
	Voices   *voices.Store
	Hobbies  *hobbies.Store
	Diary    *diary.Store
	Timers   *timers.Store
	// Now is the server's clock; nil means time.Now.
	Now func() time.Time
	// ChatGPTIssuer is the Sign in with ChatGPT authorization server; empty
	// uses chatgpt.DefaultIssuer.
	ChatGPTIssuer string
	// DadJokes is where Ziggy's occasional dad jokes come from (see
	// dadjoke.DefaultURL); empty tells none.
	DadJokes string
	// imageGuard, when set, replaces defaultImageGuard as the image proxy's
	// check of what it may dial, so tests can reach loopback servers.
	imageGuard *ssrf.Guardian
	// agentTimeout, when set, replaces the agent's time limit for a turn.
	agentTimeout time.Duration
	// hobbyEvery, when set, replaces how often the schedule checks whether
	// a hobby is due.
	hobbyEvery time.Duration
	// diaryEvery, when set, replaces how often the schedule checks whether
	// a diary entry is due.
	diaryEvery time.Duration
	// lightsRetry, when set, replaces how long the lights watcher waits
	// before trying Home Assistant again.
	lightsRetry time.Duration
	// timerEvery, when set, replaces how often the timers are brought up to
	// date.
	timerEvery time.Duration
	// announceRetry, when set, replaces the first wait before an
	// announcement is tried again.
	announceRetry time.Duration
}

func New(ctx context.Context, o Options) (*Server, http.Handler, error) {
	if o.Memories == nil {
		return nil, nil, errors.New("server: a memory store is required")
	}
	if o.Voices == nil {
		return nil, nil, errors.New("server: a voice store is required")
	}
	if o.Hobbies == nil {
		return nil, nil, errors.New("server: a hobby store is required")
	}
	if o.Diary == nil {
		return nil, nil, errors.New("server: a diary store is required")
	}
	if o.Timers == nil {
		return nil, nil, errors.New("server: a timers store is required")
	}
	if o.timerEvery <= 0 {
		o.timerEvery = timerCheckEvery
	}
	if o.announceRetry <= 0 {
		o.announceRetry = defaultAnnounceRetry
	}
	if o.hobbyEvery <= 0 {
		o.hobbyEvery = inventCheckEvery
	}
	if o.diaryEvery <= 0 {
		o.diaryEvery = diaryCheckEvery
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	cfg := o.Config
	hub := NewHub()
	s := &Server{
		cfg:      cfg,
		secrets:  o.Secrets,
		memories: o.Memories,
		voices:   o.Voices,
		hobbies:  o.Hobbies,
		diary:    o.Diary,
		saveLog:  o.Diary.AddLog,
		now:      o.Now,
		hub:      hub,
		rootCtx:  ctx,
		screen:   &screen{hub: hub, now: o.Now},
		room:     &room{hub: hub},
		timers:   &timerHolder{store: o.Timers, hub: hub, now: o.Now},
		// One wake-up is enough: the announcer empties the queue each time.
		announceReady: make(chan struct{}, 1),
	}
	s.watcher = homeassistant.NewWatcher(homeassistant.WatcherOptions{
		OnChange: s.room.Update,
		RetryMin: o.lightsRetry,
		RetryMax: o.lightsRetry,
	})
	guard := o.imageGuard
	if guard == nil {
		guard = defaultImageGuard
	}
	s.imageClient = newImageClient(guard)
	s.ical = ical.New(func(events []types.Event) {
		hub.Broadcast(Frame{Type: "calendar", Events: events})
	})
	s.weather = weather.New(func(snap *types.WeatherSnapshot) {
		hub.Broadcast(Frame{Type: "weather", Weather: snap})
	})
	s.snowday = snowday.New(func(snap *types.SnowDaySnapshot) {
		hub.Broadcast(Frame{Type: "snowday", SnowDay: snap})
	})
	s.tide = tide.New(tide.DefaultBaseURL, func(snap *types.TideSnapshot) {
		hub.Broadcast(Frame{Type: "tide", Tide: snap})
	})
	s.baseball = baseball.New(baseball.DefaultScheduleURL, func(snap *types.BaseballSnapshot) {
		hub.Broadcast(Frame{Type: "baseball", Baseball: snap})
	})
	s.hockey = hockey.New(hockey.DefaultBaseURL, func(snap *types.HockeySnapshot) {
		hub.Broadcast(Frame{Type: "hockey", Hockey: snap})
	})
	s.pool = pool.New(func(snap *types.PoolSnapshot) {
		hub.Broadcast(Frame{Type: "pool", Pool: snap})
	})
	s.hottub = hottub.New(func(snap *types.HotTubSnapshot) {
		hub.Broadcast(Frame{Type: "hottub", HotTub: snap})
	})
	s.geocode = func(ctx context.Context, q string) ([]weather.GeoResult, error) {
		return weather.Search(ctx, s.weather.HTTPClient(), weather.DefaultGeocodingURL, q)
	}
	s.teamSearch = func(ctx context.Context, q string) ([]baseball.TeamResult, error) {
		return baseball.SearchTeams(ctx, s.baseball.HTTPClient(), baseball.DefaultTeamsURL, q)
	}
	s.hockeyTeamSearch = func(ctx context.Context, q string) ([]hockey.TeamResult, error) {
		return hockey.SearchTeams(ctx, s.hockey.HTTPClient(), hockey.DefaultBaseURL, q)
	}
	stations := tide.NewDirectory(s.tide.HTTPClient(), tide.DefaultBaseURL)
	s.stationSearch = stations.Search

	s.newAgent(o.ChatGPTIssuer, o.DadJokes, o.agentTimeout)

	current := cfg.Get()
	s.applyFetcherConfig(ctx, current, false)
	hobbyCtx, stopHobbies := context.WithCancel(ctx)
	s.stopHobbies = stopHobbies
	s.hobbiesStopped = make(chan struct{})
	go func() {
		defer close(s.hobbiesStopped)
		s.scheduleHobbies(hobbyCtx, o.hobbyEvery)
	}()
	diaryCtx, stopDiary := context.WithCancel(ctx)
	s.stopDiary = stopDiary
	s.diaryStopped = make(chan struct{})
	go func() {
		defer close(s.diaryStopped)
		s.scheduleDiary(diaryCtx, o.diaryEvery)
	}()
	timersCtx, stopTimers := context.WithCancel(ctx)
	s.stopTimers = stopTimers
	s.timersStopped.Add(2)
	go func() {
		defer s.timersStopped.Done()
		s.runTimers(timersCtx, o.timerEvery)
	}()
	go func() {
		defer s.timersStopped.Done()
		s.runAnnouncer(timersCtx, o.announceRetry)
	}()

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/config", s.handleGetConfig)
	mux.HandleFunc("PUT /api/config", s.handlePutConfig)
	mux.HandleFunc("PUT /api/layout", s.handlePutLayout)
	mux.HandleFunc("GET /api/calendar/events", s.handleGetEvents)
	mux.HandleFunc("POST /api/calendar/refresh", s.handleCalendarRefresh)
	mux.HandleFunc("GET /api/weather", s.handleGetWeather)
	mux.HandleFunc("POST /api/weather/refresh", s.handleWeatherRefresh)
	mux.HandleFunc("GET /api/weather/geocode", s.handleWeatherGeocode)
	mux.HandleFunc("GET /api/snowday", s.handleGetSnowDay)
	mux.HandleFunc("POST /api/snowday/refresh", s.handleSnowDayRefresh)
	mux.HandleFunc("GET /api/tide", s.handleGetTide)
	mux.HandleFunc("POST /api/tide/refresh", s.handleTideRefresh)
	mux.HandleFunc("GET /api/tide/stations", s.handleTideStationSearch)
	mux.HandleFunc("GET /api/baseball", s.handleGetBaseball)
	mux.HandleFunc("POST /api/baseball/refresh", s.handleBaseballRefresh)
	mux.HandleFunc("GET /api/baseball/teams", s.handleBaseballTeamSearch)
	mux.HandleFunc("GET /api/hockey", s.handleGetHockey)
	mux.HandleFunc("POST /api/hockey/refresh", s.handleHockeyRefresh)
	mux.HandleFunc("GET /api/hockey/teams", s.handleHockeyTeamSearch)
	mux.HandleFunc("GET /api/pool", s.handleGetPool)
	mux.HandleFunc("POST /api/pool/refresh", s.handlePoolRefresh)
	mux.HandleFunc("POST /api/pool/target", s.handlePoolTarget)
	mux.HandleFunc("GET /api/hottub", s.handleGetHotTub)
	mux.HandleFunc("POST /api/hottub/refresh", s.handleHotTubRefresh)
	mux.HandleFunc("POST /api/hottub/target", s.handleHotTubTarget)
	mux.HandleFunc("GET /api/agent", s.handleGetAgent)
	mux.HandleFunc("POST /api/agent/converse", s.handleAgentConverse)
	mux.HandleFunc("GET /api/agent/auth", s.handleGetAgentAuth)
	mux.HandleFunc("POST /api/agent/auth/chatgpt/start", s.handleChatGPTStart)
	mux.HandleFunc("POST /api/agent/auth/chatgpt/complete", s.handleChatGPTComplete)
	mux.HandleFunc("DELETE /api/agent/auth/chatgpt", s.handleChatGPTSignOut)
	mux.HandleFunc("PUT /api/agent/auth/api-key", s.handlePutAPIKey)
	mux.HandleFunc("DELETE /api/agent/auth/api-key", s.handleDeleteAPIKey)
	mux.HandleFunc("PUT /api/agent/auth/google", s.handlePutGoogle)
	mux.HandleFunc("DELETE /api/agent/auth/google", s.handleDeleteGoogle)
	mux.HandleFunc("PUT /api/agent/auth/home-assistant", s.handlePutHomeAssistant)
	mux.HandleFunc("DELETE /api/agent/auth/home-assistant", s.handleDeleteHomeAssistant)
	mux.HandleFunc("PUT /api/agent/auth/reminders", s.handlePutReminders)
	mux.HandleFunc("DELETE /api/agent/auth/reminders", s.handleDeleteReminders)
	mux.HandleFunc("GET /api/agent/reminders/lists", s.handleGetReminderLists)
	mux.HandleFunc("GET /api/agent/home-assistant/lights", s.handleGetRoomLights)
	mux.HandleFunc("GET /api/agent/home-assistant/satellites", s.handleGetSatellites)
	mux.HandleFunc("GET /api/agent/home-assistant/pipelines", s.handleGetPipelines)
	mux.HandleFunc("GET /api/timers", s.handleGetTimers)
	mux.HandleFunc("DELETE /api/timers/{id}", s.handleDismissTimer)
	mux.HandleFunc("GET /api/agent/memories", s.handleListMemories)
	mux.HandleFunc("POST /api/agent/memories", s.handleAddMemory)
	mux.HandleFunc("PUT /api/agent/memories/{id}", s.handleUpdateMemory)
	mux.HandleFunc("DELETE /api/agent/memories/{id}", s.handleDeleteMemory)
	mux.HandleFunc("POST /api/voices/heard", s.handleVoiceHeard)
	mux.HandleFunc("GET /api/voices", s.handleListVoices)
	mux.HandleFunc("PUT /api/voices/{id}", s.handleRenameVoice)
	mux.HandleFunc("POST /api/voices/{id}/merge", s.handleMergeVoice)
	mux.HandleFunc("DELETE /api/voices/{id}", s.handleDeleteVoice)
	mux.HandleFunc("GET /api/voices/{id}/clips/{clip}", s.handleVoiceClip)
	mux.HandleFunc("GET /api/hobbies", s.handleListHobbies)
	mux.HandleFunc("POST /api/hobbies/invent", s.handleInventHobby)
	mux.HandleFunc("DELETE /api/hobbies/{id}", s.handleDeleteHobby)
	mux.HandleFunc("GET /api/diary", s.handleListDiary)
	mux.HandleFunc("POST /api/diary/write", s.handleWriteDiary)
	mux.HandleFunc("DELETE /api/diary/{date}", s.handleDeleteDiaryEntry)
	mux.HandleFunc("DELETE /api/screen", s.handleCloseScreen)
	mux.HandleFunc("GET /api/screen/image", s.handleScreenImage)
	mux.HandleFunc("GET /api/ws", s.handleWS)

	spa, err := newSPAHandler()
	if err != nil {
		return nil, nil, err
	}
	mux.Handle("/", spa)

	return s, logging(mux), nil
}

// Shutdown stops background fetchers and schedules.
func (s *Server) Shutdown() {
	s.stopHobbies()
	s.stopDiary()
	s.stopTimers()
	<-s.hobbiesStopped
	<-s.diaryStopped
	s.timersStopped.Wait()
	s.logSaves.Wait()
	s.watcher.Stop()
	s.ical.Stop()
	s.weather.Stop()
	s.snowday.Stop()
	s.tide.Stop()
	s.baseball.Stop()
	s.hockey.Stop()
	s.pool.Stop()
	s.hottub.Stop()
}

func (s *Server) restartFetchers(c types.Config) {
	s.applyFetcherConfig(s.rootCtx, c, true)
}

// applyFetcherConfig starts fetchers whose widgets are enabled and stops ones
// whose widgets are disabled. When broadcastClears is true, disabled widgets
// also emit a clearing frame so any connected clients drop stale snapshots.
func (s *Server) applyFetcherConfig(ctx context.Context, c types.Config, broadcastClears bool) {
	if c.Display.CalendarEnabled {
		s.ical.Start(ctx, c.Calendars, time.Duration(c.Display.CalendarRefreshSeconds)*time.Second)
	} else {
		s.ical.Stop()
		if broadcastClears {
			s.hub.Broadcast(Frame{Type: "calendar", Events: []types.Event{}})
		}
	}
	if c.Weather.Enabled {
		s.weather.Start(ctx, c.Weather, time.Duration(c.Display.WeatherRefreshSeconds)*time.Second)
	} else {
		s.weather.Stop()
		if broadcastClears {
			s.hub.Broadcast(Frame{Type: "weather", Weather: nil})
		}
	}
	if c.SnowDay.Enabled {
		s.snowday.Start(ctx, c.SnowDay, 0)
	} else {
		s.snowday.Stop()
		if broadcastClears {
			s.hub.Broadcast(Frame{Type: "snowday", SnowDay: nil})
		}
	}
	if c.Tide.Enabled {
		// The config frame reaches the display immediately, so a stale
		// snapshot would be relabelled with the newly chosen station's name
		// until the first fetch lands — or indefinitely, if it fails.
		if broadcastClears {
			s.hub.Broadcast(Frame{Type: "tide", Tide: nil})
		}
		s.tide.Start(ctx, c.Tide, time.Duration(c.Display.TideRefreshSeconds)*time.Second)
	} else {
		s.tide.Stop()
		if broadcastClears {
			s.hub.Broadcast(Frame{Type: "tide", Tide: nil})
		}
	}
	if c.Baseball.Enabled && c.Baseball.TeamID != 0 {
		// Clear any stale snapshot (e.g. a different team) before the new
		// fetch lands so connected clients don't keep showing old data.
		if broadcastClears {
			s.hub.Broadcast(Frame{Type: "baseball", Baseball: nil})
		}
		s.baseball.Start(ctx, c.Baseball, time.Duration(c.Display.BaseballRefreshSeconds)*time.Second, 30*time.Second)
	} else {
		s.baseball.Stop()
		if broadcastClears {
			s.hub.Broadcast(Frame{Type: "baseball", Baseball: nil})
		}
	}
	if c.Hockey.Enabled && c.Hockey.TeamAbbr != "" {
		if broadcastClears {
			s.hub.Broadcast(Frame{Type: "hockey", Hockey: nil})
		}
		s.hockey.Start(ctx, c.Hockey, time.Duration(c.Display.HockeyRefreshSeconds)*time.Second, 30*time.Second)
	} else {
		s.hockey.Stop()
		if broadcastClears {
			s.hub.Broadcast(Frame{Type: "hockey", Hockey: nil})
		}
	}
	if c.Pool.Enabled {
		s.pool.Start(ctx, c.Pool, time.Duration(c.Display.PoolRefreshSeconds)*time.Second)
	} else {
		s.pool.Stop()
		if broadcastClears {
			s.hub.Broadcast(Frame{Type: "pool", Pool: nil})
		}
	}
	if c.HotTub.Enabled {
		s.hottub.Start(ctx, c.HotTub, time.Duration(c.Display.HotTubRefreshSeconds)*time.Second)
	} else {
		s.hottub.Stop()
		if broadcastClears {
			s.hub.Broadcast(Frame{Type: "hottub", HotTub: nil})
		}
	}
}

func logging(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		h.ServeHTTP(w, r)
		log.Printf("%s %s %s", r.Method, r.URL.Path, time.Since(start))
	})
}
