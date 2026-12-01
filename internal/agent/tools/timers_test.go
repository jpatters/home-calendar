package tools_test

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jpatters/home-calendar/internal/agent"
	"github.com/jpatters/home-calendar/internal/agent/tools"
	"github.com/jpatters/home-calendar/internal/homeassistant"
	"github.com/jpatters/home-calendar/internal/timers"
	"github.com/jpatters/home-calendar/internal/types"
)

// clockTimers is the timers store as the server offers it: it sets timers at
// the time its clock says.
type clockTimers struct {
	store *timers.Store
	now   func() time.Time
}

func (c clockTimers) Set(label, message string, due time.Time) (types.Timer, error) {
	return c.store.Add(label, message, due, c.now())
}

func (c clockTimers) List() []types.Timer { return c.store.List() }

func (c clockTimers) Cancel(id string) (types.Timer, error) { return c.store.Cancel(id) }

// timerStore is an empty timers store whose clock is tuesdayMorning.
func timerStore(t *testing.T) (clockTimers, *timers.Store) {
	t.Helper()
	store, err := timers.Open(filepath.Join(t.TempDir(), "timers.json"))
	if err != nil {
		t.Fatal(err)
	}
	return clockTimers{store: store, now: func() time.Time { return tuesdayMorning(t) }}, store
}

// timerDeps are deps with a timers store at tuesdayMorning (10:00 in Halifax),
// with Home Assistant connected and a voice device chosen.
func timerDeps(t *testing.T) (tools.Deps, *timers.Store) {
	t.Helper()
	control, store := timerStore(t)
	d := withConfig(baseDeps(t), func(c *types.Config) { c.Agent.AnnounceDevice = "assist_satellite.kitchen" })
	d.Now = func() time.Time { return tuesdayMorning(t) }
	d.Timers = control
	d.Home = homeassistant.New("http://ha.invalid:8123", "unused")
	return d, store
}

type timerJSON struct {
	ID             string `json:"id"`
	Label          string `json:"label"`
	Message        string `json:"message"`
	Due            string `json:"due"`
	SecondsLeft    int    `json:"seconds_left"`
	Done           bool   `json:"done"`
	AnnouncedAloud *bool  `json:"announced_aloud"`
}

func TestSetTimerForAFewMinutes(t *testing.T) {
	d, store := timerDeps(t)

	got := decode[timerJSON](t, mustCall(t, d, "set_timer", `{"seconds":480,"at":null,"label":"pasta","message":null}`))

	if got.ID == "" || got.Label != "pasta" || got.Message != "" || got.SecondsLeft != 480 || got.Done {
		t.Errorf("result = %+v, want a running pasta timer with 480 seconds left", got)
	}
	if got.Due != "2026-12-01T10:08:00-04:00" {
		t.Errorf("due = %q, want 10:08 local time", got.Due)
	}
	if got.AnnouncedAloud == nil || !*got.AnnouncedAloud {
		t.Errorf("announced_aloud = %v, want true", got.AnnouncedAloud)
	}
	if list := store.List(); len(list) != 1 || list[0].ID != got.ID || !list[0].Due.Equal(tuesdayMorning(t).Add(8*time.Minute)) {
		t.Errorf("store = %+v, want the pasta timer due at 10:08", list)
	}
}

func TestSetTimerAtALocalTimeIsAReminder(t *testing.T) {
	d, store := timerDeps(t)

	got := decode[timerJSON](t, mustCall(t, d, "set_timer", `{"seconds":null,"at":"2026-12-01T17:00","label":null,"message":"call Grandma"}`))

	if got.Message != "call Grandma" || got.Label != "" || got.SecondsLeft != 7*3600 {
		t.Errorf("result = %+v, want a reminder to call Grandma in 7 hours", got)
	}
	if list := store.List(); len(list) != 1 || !list[0].Due.Equal(time.Date(2026, 12, 1, 17, 0, 0, 0, halifax(t))) {
		t.Errorf("store = %+v, want it due at 17:00 Halifax time", list)
	}
}

func TestSetTimerSaysWhenItWillOnlyShowOnTheScreen(t *testing.T) {
	for name, edit := range map[string]func(*tools.Deps){
		"no voice device chosen":         func(d *tools.Deps) { *d = withConfig(*d, func(c *types.Config) { c.Agent.AnnounceDevice = "" }) },
		"Home Assistant isn't connected": func(d *tools.Deps) { d.Home = nil },
		"a device id that names two devices": func(d *tools.Deps) {
			*d = withConfig(*d, func(c *types.Config) { c.Agent.AnnounceDevice = "assist_satellite.kitchen,light.kitchen" })
		},
	} {
		t.Run(name, func(t *testing.T) {
			d, store := timerDeps(t)
			edit(&d)

			got := decode[timerJSON](t, mustCall(t, d, "set_timer", `{"seconds":60,"at":null,"label":null,"message":null}`))

			if got.AnnouncedAloud == nil || *got.AnnouncedAloud {
				t.Errorf("announced_aloud = %v, want false", got.AnnouncedAloud)
			}
			if len(store.List()) != 1 {
				t.Error("the timer wasn't set")
			}
		})
	}
}

func TestSetTimerRefusesWithASentence(t *testing.T) {
	cases := []struct {
		name, args, says string
	}{
		{"neither a duration nor a time", `{"seconds":null,"at":null,"label":null,"message":null}`, "seconds"},
		{"both a duration and a time", `{"seconds":60,"at":"2026-12-01T17:00","label":null,"message":null}`, "not both"},
		{"a time that has passed", `{"seconds":null,"at":"2026-12-01T09:30","label":null,"message":null}`, "already passed"},
		{"a time more than a day ahead", `{"seconds":null,"at":"2026-12-02T10:01","label":null,"message":"call Grandma"}`, "calendar"},
		{"a duration more than a day long", `{"seconds":90000,"at":null,"label":null,"message":null}`, "24 hours"},
		{"an enormous duration", `{"seconds":9223372036854775807,"at":null,"label":null,"message":null}`, "24 hours"},
		{"a duration of nothing", `{"seconds":0,"at":null,"label":null,"message":null}`, "more than zero"},
		{"a negative duration", `{"seconds":-60,"at":null,"label":null,"message":null}`, "more than zero"},
		{"a negative duration that would overflow into ten minutes", `{"seconds":-9223372036854775208,"at":null,"label":null,"message":null}`, "more than zero"},
		{"the most negative duration", `{"seconds":-9223372036854775808,"at":null,"label":null,"message":null}`, "more than zero"},
		{"just a date", `{"seconds":null,"at":"2026-12-01","label":null,"message":null}`, "time"},
		{"a time that can't be read", `{"seconds":null,"at":"five o'clock","label":null,"message":null}`, "can't read"},
		{"an over-long label", `{"seconds":60,"at":null,"label":"` + strings.Repeat("a", 41) + `","message":null}`, "label"},
		{"a sentence for a label", `{"seconds":60,"at":null,"label":"pasta, then drain it","message":null}`, "message"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d, store := timerDeps(t)

			err := mustFail(t, d, "set_timer", tc.args)

			if !strings.Contains(err.Error(), tc.says) {
				t.Errorf("err = %q, want it to say %q", err, tc.says)
			}
			if len(store.List()) != 0 {
				t.Errorf("a timer was set: %+v", store.List())
			}
		})
	}
}

func TestSetTimerRefusesAnEleventhTimer(t *testing.T) {
	d, _ := timerDeps(t)
	for range timers.MaxRunning {
		mustCall(t, d, "set_timer", `{"seconds":60,"at":null,"label":null,"message":null}`)
	}

	err := mustFail(t, d, "set_timer", `{"seconds":60,"at":null,"label":null,"message":null}`)

	if !strings.Contains(err.Error(), "Cancel one") {
		t.Errorf("err = %q, want it to say to cancel one first", err)
	}
}

func TestListTimersGivesEachTimerWithTheTimeLeft(t *testing.T) {
	d, store := timerDeps(t)
	now := tuesdayMorning(t)
	eggs, _ := store.Add("eggs", "", now.Add(-time.Minute), now.Add(-5*time.Minute))
	store.Tick(now.Add(-30 * time.Second))
	pasta, _ := store.Add("pasta", "", now.Add(7*time.Minute+12*time.Second), now)
	chicken, _ := store.Add("", "take out the chicken", now.Add(20*time.Minute), now)

	got := decode[struct {
		Timers []timerJSON `json:"timers"`
	}](t, mustCall(t, d, "list_timers", `{}`))

	want := []timerJSON{
		{ID: eggs.ID, Label: "eggs", Due: "2026-12-01T09:59:00-04:00", SecondsLeft: 0, Done: true},
		{ID: pasta.ID, Label: "pasta", Due: "2026-12-01T10:07:12-04:00", SecondsLeft: 432},
		{ID: chicken.ID, Message: "take out the chicken", Due: "2026-12-01T10:20:00-04:00", SecondsLeft: 1200},
	}
	if len(got.Timers) != len(want) {
		t.Fatalf("timers = %+v, want %+v", got.Timers, want)
	}
	for i := range want {
		if got.Timers[i] != want[i] {
			t.Errorf("timer %d = %+v, want %+v", i, got.Timers[i], want[i])
		}
	}
}

func TestListTimersWithNoneIsAnEmptyList(t *testing.T) {
	d, _ := timerDeps(t)

	if out := mustCall(t, d, "list_timers", `{}`); out != `{"timers":[]}` {
		t.Errorf("list_timers = %s, want an empty list", out)
	}
}

func TestCancelTimerRemovesItByID(t *testing.T) {
	d, store := timerDeps(t)
	now := tuesdayMorning(t)
	pasta, _ := store.Add("pasta", "", now.Add(8*time.Minute), now)
	eggs, _ := store.Add("eggs", "", now.Add(3*time.Minute), now)

	got := decode[struct {
		Cancelled timerJSON `json:"cancelled"`
	}](t, mustCall(t, d, "cancel_timer", `{"id":"`+pasta.ID+`"}`))

	if got.Cancelled.ID != pasta.ID || got.Cancelled.Label != "pasta" {
		t.Errorf("cancelled = %+v, want the pasta timer", got.Cancelled)
	}
	if list := store.List(); len(list) != 1 || list[0].ID != eggs.ID {
		t.Errorf("store = %+v, want only the egg timer", list)
	}
}

func TestCancelTimerWithAnUnknownIDSaysSo(t *testing.T) {
	d, _ := timerDeps(t)

	err := mustFail(t, d, "cancel_timer", `{"id":"t42"}`)

	if !strings.Contains(err.Error(), "t42") || !strings.Contains(err.Error(), "list_timers") {
		t.Errorf("err = %q, want it to name the id and point to list_timers", err)
	}
}

func TestTimerToolsAreOnlyOfferedWithTimers(t *testing.T) {
	names := func(d tools.Deps) string {
		var out []string
		for _, tool := range tools.All(d) {
			if strings.Contains(tool.Name(), "timer") {
				out = append(out, tool.Name())
			}
		}
		return strings.Join(out, ",")
	}
	with, _ := timerDeps(t)

	if got := names(with); got != "set_timer,list_timers,cancel_timer" {
		t.Errorf("with timers: %s", got)
	}
	if got := names(baseDeps(t)); got != "" {
		t.Errorf("without timers: %s", got)
	}
}

func TestCodeCanListTimersButNotSetOrCancelThem(t *testing.T) {
	d, store := timerDeps(t)
	now := tuesdayMorning(t)
	store.Add("pasta", "", now.Add(8*time.Minute), now)
	var run agent.Tool
	for _, tool := range tools.All(d) {
		if tool.Name() == "run_code" {
			run = tool
		}
	}

	got, err := runCode(t, run, `const r = await list_timers(); return r.timers.map(t => t.label);`)

	if err != nil || got != `["pasta"]` {
		t.Errorf("result = %s, %v; want the pasta timer", got, err)
	}
	for _, name := range []string{"set_timer", "cancel_timer"} {
		if _, err := runCode(t, run, `return typeof `+name+`;`); err != nil {
			t.Fatal(err)
		}
		if got, _ := runCode(t, run, `return typeof `+name+`;`); got != `"undefined"` {
			t.Errorf("%s is %s in code, want undefined", name, got)
		}
	}
}
