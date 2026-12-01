// Package tools holds the functions Ziggy can call.
package tools

import (
	"context"
	"time"

	"github.com/jpatters/home-calendar/internal/agent"
	"github.com/jpatters/home-calendar/internal/gcal"
	"github.com/jpatters/home-calendar/internal/types"
)

type EventSource interface {
	Events() []types.Event
}

// CalendarWriter is satisfied by *gcal.Client.
type CalendarWriter interface {
	CreateEvent(ctx context.Context, calID string, e gcal.NewEvent) (gcal.Event, error)
	FindEvent(ctx context.Context, calID, title string, from, to time.Time) (gcal.Event, error)
	UpdateEvent(ctx context.Context, calID, eventID string, patch gcal.EventPatch) (gcal.Event, error)
	DeleteEvent(ctx context.Context, calID, eventID string) error
}

type HockeySource interface {
	Snapshot() *types.HockeySnapshot
}

type BaseballSource interface {
	Snapshot() *types.BaseballSnapshot
}

type WeatherSource interface {
	Snapshot() *types.WeatherSnapshot
}

type TideSource interface {
	Snapshot() *types.TideSnapshot
}

// HotTubControl is satisfied by *hottub.Fetcher.
type HotTubControl interface {
	Snapshot() *types.HotTubSnapshot
	SetTarget(ctx context.Context, h types.HotTub, targetF float64) (*types.HotTubSnapshot, error)
}

// PoolControl is satisfied by *pool.Fetcher.
type PoolControl interface {
	Snapshot() *types.PoolSnapshot
	SetTarget(ctx context.Context, p types.Pool, targetC float64) (*types.PoolSnapshot, error)
}

// Deps are the data sources and devices the tools act on. Calendar is nil
// when no Google service account is configured, and Home when Home Assistant
// isn't connected. Location is the zone that
// times without an offset are interpreted in; nil means time.Local.
type Deps struct {
	Config   func() types.Config
	Location *time.Location
	Events   EventSource
	Calendar CalendarWriter
	Hockey   HockeySource
	Baseball BaseballSource
	Weather  WeatherSource
	Tide     TideSource
	HotTub   HotTubControl
	Pool     PoolControl
	Memories MemoryStore
	Voices   VoiceNamer
	Home     HomeControl
	// Lists, when set, reaches the household's Apple Reminders lists.
	Lists ListsControl
	// Screen, when set, is the card shown on the wall display.
	Screen Screen
	// Diary, when set, is Ziggy's diary, which get_diary reads.
	Diary DiaryStore
	// Hobbies, when set, returns the hobbies Ziggy invented, which name what
	// he did today.
	Hobbies func() []types.InventedHobby
	// Timers, when set, are the timers and reminders Ziggy sets.
	Timers TimerControl
	// Now is the clock for what he did today and the time left on timers;
	// nil means time.Now.
	Now func() time.Time
}

// All returns every tool, in the order they are offered to the model. The
// calendar write tools are left out when there is no Google client, and the
// list tools when Reminders isn't connected, and the screen tools when there
// is no screen, so the model never offers changes it cannot make; get_diary is
// left out when there is no diary, and the timer tools when there are no
// timers.
func All(d Deps) []agent.Tool {
	if d.Location == nil {
		d.Location = time.Local
	}
	all := []agent.Tool{
		listEvents(d),
	}
	if d.Calendar != nil {
		all = append(all,
			createEvent(d),
			updateEvent(d),
			deleteEvent(d),
		)
	}
	all = append(all,
		getScores(d),
		getWeather(d),
		getTides(d),
		getHotTub(d),
		setHotTubTarget(d),
		getPool(d),
		setPoolTarget(d),
		remember(d),
		updateMemory(d),
		forget(d),
		nameVoice(d),
		listDevices(d),
		controlDevice(d),
	)
	if d.Lists != nil {
		all = append(all, getLists(d), addToList(d), checkOff(d))
	}
	if d.Screen != nil {
		all = append(all, showOnScreen(d), closeScreen(d))
	}
	if d.Diary != nil {
		all = append(all, getDiary(d))
	}
	if d.Timers != nil {
		all = append(all, setTimer(d), listTimers(d), cancelTimer(d))
	}
	return append(all, RunCode(lookups(all), runCodeTimeout))
}

// readOnly names the tools that only look things up, the ones code run by
// run_code may call.
var readOnly = map[string]bool{
	"list_events": true, "get_scores": true, "get_weather": true, "get_tides": true, "get_hot_tub": true,
	"get_pool": true, "list_devices": true, "get_lists": true, "get_diary": true, "list_timers": true,
}

func lookups(all []agent.Tool) []agent.Tool {
	var out []agent.Tool
	for _, t := range all {
		if readOnly[t.Name()] {
			out = append(out, t)
		}
	}
	return out
}
