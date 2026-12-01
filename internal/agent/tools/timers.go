package tools

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jpatters/home-calendar/internal/agent"
	"github.com/jpatters/home-calendar/internal/homeassistant"
	"github.com/jpatters/home-calendar/internal/timers"
	"github.com/jpatters/home-calendar/internal/types"
)

// TimerControl is the server's timers: Set and Cancel change them and tell
// the displays.
type TimerControl interface {
	Set(label, message string, due time.Time) (types.Timer, error)
	List() []types.Timer
	Cancel(id string) (types.Timer, error)
}

// timerView is how a timer is shown to the model: due in the local zone, the
// whole seconds left (0 once it has ended), and whether it has ended.
type timerView struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Message     string `json:"message"`
	Due         string `json:"due"`
	SecondsLeft int    `json:"seconds_left"`
	Done        bool   `json:"done"`
}

func (d Deps) viewTimer(t types.Timer) timerView {
	v := timerView{ID: t.ID, Label: t.Label, Message: t.Message, Due: t.Due.In(d.Location).Format(time.RFC3339), Done: !t.Ended.IsZero()}
	if left := t.Due.Sub(d.now()); !v.Done && left > 0 {
		v.SecondsLeft = int((left + time.Second - 1) / time.Second)
	}
	return v
}

func (d Deps) now() time.Time {
	if d.Now != nil {
		return d.Now()
	}
	return time.Now()
}

// announced reports whether a timer's end will be said aloud: Home Assistant
// is connected and the chosen voice device is exactly one voice device.
func (d Deps) announced() bool {
	return d.Home != nil && homeassistant.IsSatelliteID(d.Config().Agent.AnnounceDevice)
}

type setTimerArgs struct {
	Seconds *int    `json:"seconds"`
	At      *string `json:"at"`
	Label   *string `json:"label"`
	Message *string `json:"message"`
}

func setTimer(d Deps) agent.Tool {
	return tool[setTimerArgs]{
		name:        "set_timer",
		description: "Set a timer, or a short reminder (a timer with a message), that ends within the next 24 hours. When it ends the wall display shows it and, when announced_aloud in the result is true, the voice device says so out loud; when it is false, tell them it will only show on the screen. Give exactly one of seconds or at.",
		schema: object(map[string]any{
			"seconds": nullable("integer", "How long the timer runs, in seconds, or null when at is given."),
			"at":      nullable("string", `The local time it ends, as "YYYY-MM-DDTHH:MM", or null when seconds is given.`),
			"label":   nullable("string", `A short name for the timer, like "pasta", without the word timer: at most 24 letters, digits, spaces, apostrophes and hyphens; or null. Anything longer goes in message.`),
			"message": nullable("string", `For a reminder, what to remind them of, like "take out the chicken"; or null for a plain timer.`),
		}),
		fn: func(ctx context.Context, a setTimerArgs) (any, error) {
			now := d.now()
			var due time.Time
			switch {
			case a.Seconds == nil && a.At == nil:
				return nil, errors.New("Say how long the timer runs in seconds, or the local time it ends at.")
			case a.Seconds != nil && a.At != nil:
				return nil, errors.New("Give either seconds or at, not both.")
			case a.Seconds != nil && *a.Seconds <= 0:
				return nil, errors.New("The seconds have to be more than zero; a timer runs for at least 5 seconds.")
			case a.Seconds != nil:
				// Past a day it is refused anyway; the bound keeps the
				// duration from overflowing.
				due = now.Add(time.Duration(min(*a.Seconds, 2*24*3600)) * time.Second)
			default:
				at, dateOnly, err := parseTime(*a.At, d.Location)
				if err != nil {
					return nil, err
				}
				if dateOnly {
					return nil, fmt.Errorf("Give the time it ends, like %sT17:00, not just a date.", *a.At)
				}
				if !at.After(now) {
					return nil, errors.New("That time has already passed; give a later one.")
				}
				due = at
			}
			t, err := d.Timers.Set(deref(a.Label), deref(a.Message), due)
			if err != nil {
				return nil, err
			}
			return struct {
				timerView
				AnnouncedAloud bool `json:"announced_aloud"`
			}{d.viewTimer(t), d.announced()}, nil
		},
	}
}

func listTimers(d Deps) agent.Tool {
	return tool[noArgs]{
		name:        "list_timers",
		description: "List the timers and reminders: each one's id, label, message, when it ends, the seconds left, and done when it has already ended (it stays on the wall display for a few minutes).",
		schema:      object(map[string]any{}),
		fn: func(ctx context.Context, _ noArgs) (any, error) {
			views := []timerView{}
			for _, t := range d.Timers.List() {
				views = append(views, d.viewTimer(t))
			}
			return map[string]any{"timers": views}, nil
		},
	}
}

type cancelTimerArgs struct {
	ID string `json:"id"`
}

func cancelTimer(d Deps) agent.Tool {
	return tool[cancelTimerArgs]{
		name:        "cancel_timer",
		description: "Cancel a timer or reminder by its id, so it won't go off; one that has already ended is taken off the wall display.",
		schema: object(map[string]any{
			"id": prop("string", "The timer's id."),
		}),
		fn: func(ctx context.Context, a cancelTimerArgs) (any, error) {
			t, err := d.Timers.Cancel(strings.TrimSpace(a.ID))
			if errors.Is(err, timers.ErrNotFound) {
				return nil, fmt.Errorf("There's no timer with the id %q; list_timers gives the current ones.", a.ID)
			}
			if err != nil {
				return nil, err
			}
			return map[string]any{"cancelled": d.viewTimer(t)}, nil
		},
	}
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
