package timers_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jpatters/home-calendar/internal/timers"
	"github.com/jpatters/home-calendar/internal/types"
)

var noon = time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

func open(t *testing.T, dir string) *timers.Store {
	t.Helper()
	s, err := timers.Open(filepath.Join(dir, "timers.json"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	return s
}

func add(t *testing.T, s *timers.Store, label, message string, in time.Duration) types.Timer {
	t.Helper()
	tm, err := s.Add(label, message, noon.Add(in), noon)
	if err != nil {
		t.Fatalf("Add(%q, %q, %v): %v", label, message, in, err)
	}
	return tm
}

func ids(list []types.Timer) string {
	var out []string
	for _, tm := range list {
		out = append(out, tm.ID)
	}
	return strings.Join(out, ",")
}

func TestPathForIsTimersJSONBesideTheConfig(t *testing.T) {
	if got := timers.PathFor("/data/config.json"); got != "/data/timers.json" {
		t.Errorf("PathFor = %q, want /data/timers.json", got)
	}
}

func TestAMissingFileIsNoTimers(t *testing.T) {
	s := open(t, t.TempDir())

	if got := s.List(); got == nil || len(got) != 0 {
		t.Errorf("List = %#v, want an empty list", got)
	}
}

func TestAddKeepsATimerWithAnIDAndWhenItWasSet(t *testing.T) {
	s := open(t, t.TempDir())

	tm := add(t, s, "  pasta ", "", 8*time.Minute)

	if tm.ID == "" || tm.Label != "pasta" || tm.Message != "" || !tm.Due.Equal(noon.Add(8*time.Minute)) || !tm.Created.Equal(noon) || !tm.Ended.IsZero() {
		t.Errorf("timer = %+v, want a running pasta timer due at 12:08, set at noon", tm)
	}
	if got := s.List(); len(got) != 1 || got[0] != tm {
		t.Errorf("List = %+v, want just %+v", got, tm)
	}
}

func TestEachTimerGetsItsOwnID(t *testing.T) {
	s := open(t, t.TempDir())
	a := add(t, s, "", "", time.Minute)
	if _, err := s.Cancel(a.ID); err != nil {
		t.Fatal(err)
	}
	b := add(t, s, "", "", time.Minute)
	c := add(t, s, "", "", time.Minute)

	if a.ID == b.ID || b.ID == c.ID || a.ID == c.ID {
		t.Errorf("ids %q, %q, %q are not all different", a.ID, b.ID, c.ID)
	}
}

func TestLabelsAndMessagesAreKeptOnOneLine(t *testing.T) {
	s := open(t, t.TempDir())

	tm := add(t, s, "", "take out\n the   chicken", time.Minute)

	if tm.Message != "take out the chicken" {
		t.Errorf("message = %q, want it on one line", tm.Message)
	}
}

func TestALabelDoesNotSayTimerTwice(t *testing.T) {
	s := open(t, t.TempDir())

	for label, want := range map[string]string{"pasta timer": "pasta", "pasta timer.": "pasta", "Pasta Timer": "Pasta", "pasta timers": "pasta", "timer": "", "Timers": "", "egg timers": "egg", "timekeeper": "timekeeper"} {
		if tm := add(t, s, label, "", time.Minute); tm.Label != want {
			t.Errorf("label %q kept as %q, want %q", label, tm.Label, want)
		}
	}
}

func TestALabelIsCleanedToAShortName(t *testing.T) {
	for label, want := range map[string]string{
		"pasta.":                         "pasta",
		"pasta!":                         "pasta",
		"pasta,":                         "pasta",
		"pasta …":                        "pasta",
		"pasta\nsauce":                   "pasta sauce",
		"  big   pot  ":                  "big pot",
		"crème brûlée":                   "crème brûlée",
		"cre\u0300me bru\u0302le\u0301e": "cre\u0300me bru\u0302le\u0301e",
		"Grandma's pie":                  "Grandma's pie",
		"Grandma’s pie":                  "Grandma’s pie",
		"half-time":                      "half-time",
		"oven 2":                         "oven 2",
		"お茶":                             "お茶",
		"Kartoffelsuppe":                 "Kartoffelsuppe",
	} {
		if tm := add(t, open(t, t.TempDir()), label, "", time.Minute); tm.Label != want {
			t.Errorf("label %q kept as %q, want %q", label, tm.Label, want)
		}
	}
}

func TestALabelThatIsntAShortNameIsRefused(t *testing.T) {
	s := open(t, t.TempDir())

	for _, label := range []string{
		"pasta, then the sauce",
		"pasta. drain it",
		"drain it! now",
		"pasta?sauce",
		"pasta: al dente",
		"pasta (al dente)",
		"pasta & sauce",
		"<b>pasta</b>",
		"pasta 🍝",
		"take out the chicken now please",
		strings.Repeat("a", timers.MaxLabelLen+1),
	} {
		_, err := s.Add(label, "", noon.Add(time.Minute), noon)

		var invalid *timers.InvalidError
		if !errors.As(err, &invalid) || !strings.Contains(err.Error(), "short name") || !strings.Contains(err.Error(), "message") {
			t.Errorf("Add(%q) err = %v, want a sentence asking for a short name and the rest in the message", label, err)
		}
	}
	if list := s.List(); len(list) != 0 {
		t.Errorf("timers were set: %+v", list)
	}
}

func TestListIsInTheOrderTheTimersEnd(t *testing.T) {
	s := open(t, t.TempDir())
	late := add(t, s, "late", "", 20*time.Minute)
	soon := add(t, s, "soon", "", 2*time.Minute)
	middle := add(t, s, "middle", "", 10*time.Minute)

	if got, want := ids(s.List()), ids([]types.Timer{soon, middle, late}); got != want {
		t.Errorf("List = %s, want %s", got, want)
	}
}

func TestATimerMustEndAtLeastAFewSecondsAhead(t *testing.T) {
	s := open(t, t.TempDir())

	for _, in := range []time.Duration{-time.Minute, 0, timers.MinAhead - time.Second} {
		_, err := s.Add("", "", noon.Add(in), noon)
		var invalid *timers.InvalidError
		if !errors.As(err, &invalid) {
			t.Errorf("a timer %v ahead: err = %v, want an InvalidError", in, err)
		}
	}
	add(t, s, "", "", timers.MinAhead)
}

func TestATimerCanBeAtMostADayAheadAndTheRefusalSaysWhereLongerOnesGo(t *testing.T) {
	s := open(t, t.TempDir())

	_, err := s.Add("", "call Grandma", noon.Add(24*time.Hour+time.Second), noon)

	var invalid *timers.InvalidError
	if !errors.As(err, &invalid) {
		t.Fatalf("err = %v, want an InvalidError", err)
	}
	if msg := err.Error(); !strings.Contains(msg, "24 hours") || !strings.Contains(msg, "calendar") || !strings.Contains(msg, "Reminders") {
		t.Errorf("refusal = %q, want it to give the limit and point to the calendar and the Reminders lists", msg)
	}
	add(t, s, "", "", 24*time.Hour)
}

func TestAtMostTenTimersRun(t *testing.T) {
	s := open(t, t.TempDir())
	for i := range timers.MaxRunning {
		add(t, s, "", "", time.Duration(i+1)*time.Minute)
	}

	_, err := s.Add("", "", noon.Add(time.Hour), noon)

	var invalid *timers.InvalidError
	if !errors.As(err, &invalid) || !strings.Contains(err.Error(), "10") {
		t.Errorf("an eleventh timer: err = %v, want a refusal that names the limit", err)
	}
}

func TestEndedTimersDoNotCountAgainstTheLimit(t *testing.T) {
	s := open(t, t.TempDir())
	for i := range timers.MaxRunning {
		add(t, s, "", "", time.Minute+time.Duration(i)*time.Second)
	}
	later := noon.Add(2 * time.Minute)
	if _, _, err := s.Tick(later); err != nil {
		t.Fatal(err)
	}

	if _, err := s.Add("", "", later.Add(time.Minute), later); err != nil {
		t.Errorf("a timer after ten ended: %v", err)
	}
}

func TestLabelsAndMessagesHaveALengthLimit(t *testing.T) {
	s := open(t, t.TempDir())

	if _, err := s.Add(strings.Repeat("é", timers.MaxLabelLen+1), "", noon.Add(time.Minute), noon); err == nil {
		t.Error("an over-long label was kept")
	}
	if _, err := s.Add("", strings.Repeat("é", timers.MaxMessageLen+1), noon.Add(time.Minute), noon); err == nil {
		t.Error("an over-long message was kept")
	}
	add(t, s, strings.Repeat("é", timers.MaxLabelLen), strings.Repeat("é", timers.MaxMessageLen), time.Minute)
}

func TestTimersSurviveAReopen(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	a := add(t, s, "pasta", "", 8*time.Minute)
	b := add(t, s, "", "take out the chicken", 20*time.Minute)

	again := open(t, dir)

	got := again.List()
	if len(got) != 2 || !sameTimer(got[0], a) || !sameTimer(got[1], b) {
		t.Errorf("after reopening: %+v, want %+v and %+v", got, a, b)
	}
	c := add(t, again, "", "", time.Minute)
	if c.ID == a.ID || c.ID == b.ID {
		t.Errorf("a timer after reopening reused id %q", c.ID)
	}
}

func sameTimer(a, b types.Timer) bool {
	return a.ID == b.ID && a.Label == b.Label && a.Message == b.Message && a.Due.Equal(b.Due) && a.Created.Equal(b.Created) && a.Ended.Equal(b.Ended)
}

func TestTheFileIsPrivate(t *testing.T) {
	dir := t.TempDir()
	add(t, open(t, dir), "", "take out the chicken", time.Minute)

	info, err := os.Stat(filepath.Join(dir, "timers.json"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("timers.json mode = %v, want 0600", info.Mode().Perm())
	}
}

func TestACorruptFileFailsToOpenAndIsLeftAlone(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "timers.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := timers.Open(path); err == nil {
		t.Fatal("Open of a corrupt file succeeded")
	}
	if raw, _ := os.ReadFile(path); string(raw) != "{not json" {
		t.Errorf("the corrupt file was changed to %q", raw)
	}
}

func TestCancelRemovesARunningOrEndedTimer(t *testing.T) {
	s := open(t, t.TempDir())
	running := add(t, s, "pasta", "", 10*time.Minute)
	ended := add(t, s, "eggs", "", time.Minute)
	if _, _, err := s.Tick(noon.Add(2 * time.Minute)); err != nil {
		t.Fatal(err)
	}

	for _, tm := range []types.Timer{running, ended} {
		got, err := s.Cancel(tm.ID)
		if err != nil || got.ID != tm.ID || got.Label != tm.Label {
			t.Errorf("Cancel(%s) = %+v, %v", tm.ID, got, err)
		}
	}
	if len(s.List()) != 0 {
		t.Errorf("List = %+v, want none", s.List())
	}
	if _, err := s.Cancel(running.ID); !errors.Is(err, timers.ErrNotFound) {
		t.Errorf("Cancel of a gone timer: err = %v, want ErrNotFound", err)
	}
}

func TestDismissRemovesOnlyAnEndedTimer(t *testing.T) {
	s := open(t, t.TempDir())
	running := add(t, s, "pasta", "", 10*time.Minute)
	ended := add(t, s, "eggs", "", time.Minute)
	if _, _, err := s.Tick(noon.Add(2 * time.Minute)); err != nil {
		t.Fatal(err)
	}

	if err := s.Dismiss(running.ID); !errors.Is(err, timers.ErrRunning) {
		t.Errorf("Dismiss of a running timer: err = %v, want ErrRunning", err)
	}
	if err := s.Dismiss(ended.ID); err != nil {
		t.Errorf("Dismiss of an ended timer: %v", err)
	}
	if err := s.Dismiss("t999"); !errors.Is(err, timers.ErrNotFound) {
		t.Errorf("Dismiss of an unknown timer: err = %v, want ErrNotFound", err)
	}
	if got := ids(s.List()); got != running.ID {
		t.Errorf("List = %s, want only the running timer", got)
	}
}

func TestTickEndsDueTimersOnceAndSavesThat(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	eggs := add(t, s, "eggs", "", time.Minute)
	pasta := add(t, s, "pasta", "", 8*time.Minute)

	before, removed, err := s.Tick(noon.Add(59 * time.Second))
	if err != nil || len(before) != 0 || len(removed) != 0 {
		t.Fatalf("Tick before anything is due = %+v, %+v, %v; want nothing", before, removed, err)
	}
	at := noon.Add(time.Minute)
	ended, _, err := s.Tick(at)
	if err != nil {
		t.Fatal(err)
	}
	if len(ended) != 1 || ended[0].ID != eggs.ID || !ended[0].Ended.Equal(at) {
		t.Fatalf("Tick at 12:01 ended %+v, want the egg timer, ended at 12:01", ended)
	}
	again, _, _ := s.Tick(at.Add(time.Second))
	if len(again) != 0 {
		t.Errorf("the next tick ended %+v again", again)
	}
	reopened := open(t, dir).List()
	if len(reopened) != 2 || reopened[0].ID != eggs.ID || !reopened[0].Ended.Equal(at) || !reopened[1].Ended.IsZero() || reopened[1].ID != pasta.ID {
		t.Errorf("after reopening: %+v, want the egg timer ended and the pasta timer running", reopened)
	}
	if again, _, _ := open(t, dir).Tick(at.Add(2 * time.Second)); len(again) != 0 {
		t.Errorf("a reopened store ended %+v again", again)
	}
}

func TestAnEndedTimerIsRemovedFiveMinutesAfterItEnded(t *testing.T) {
	s := open(t, t.TempDir())
	add(t, s, "eggs", "", time.Minute)
	ended := noon.Add(time.Minute)
	s.Tick(ended)

	if _, removed, _ := s.Tick(ended.Add(timers.ShowEndedFor - time.Second)); len(removed) != 0 || len(s.List()) != 1 {
		t.Errorf("removed %+v before five minutes had passed", removed)
	}
	_, removed, err := s.Tick(ended.Add(timers.ShowEndedFor))
	if err != nil || len(removed) != 1 || len(s.List()) != 0 {
		t.Errorf("Tick five minutes on removed %+v (%v), list %+v; want the ended timer gone", removed, err, s.List())
	}
}

func TestATimerUpToFifteenMinutesLateStillEndsButAnOlderOneIsRemoved(t *testing.T) {
	s := open(t, t.TempDir())
	stale := add(t, s, "stale", "", time.Minute)
	late := add(t, s, "late", "", 2*time.Minute)

	at := noon.Add(2*time.Minute + timers.MaxLate)
	ended, removed, err := s.Tick(at)

	if err != nil {
		t.Fatal(err)
	}
	if len(ended) != 1 || ended[0].ID != late.ID || !ended[0].Ended.Equal(at) {
		t.Errorf("ended %+v, want only the timer that is 15 minutes late, ended now", ended)
	}
	if len(removed) != 1 || removed[0].ID != stale.ID {
		t.Errorf("removed %+v, want the timer more than 15 minutes late", removed)
	}
	if got := ids(s.List()); got != late.ID {
		t.Errorf("List = %s, want only the ended late timer", got)
	}
}

func TestAFailedSaveChangesNothing(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	add(t, s, "eggs", "", time.Minute)
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(dir, 0o700) })

	if _, err := s.Add("", "", noon.Add(time.Minute), noon); err == nil {
		t.Skip("the directory is still writable (running as root?)")
	}
	ended, _, err := s.Tick(noon.Add(time.Minute))
	if err == nil || len(ended) != 0 {
		t.Errorf("Tick with an unwritable file = %+v, %v; want an error and nothing ended", ended, err)
	}
	if got := s.List(); len(got) != 1 || !got[0].Ended.IsZero() {
		t.Errorf("List = %+v, want the timer still running", got)
	}
}

func TestTheAnnouncementIsAFixedSentence(t *testing.T) {
	for _, tc := range []struct {
		timer types.Timer
		want  string
	}{
		{types.Timer{Message: "take out the chicken"}, "Reminder: take out the chicken."},
		{types.Timer{Label: "pasta", Message: "drain it!"}, "Reminder: drain it."},
		{types.Timer{Message: "call Mom,"}, "Reminder: call Mom."},
		{types.Timer{Message: "call Mom:"}, "Reminder: call Mom."},
		{types.Timer{Message: "call Mom;"}, "Reminder: call Mom."},
		{types.Timer{Message: "call Mom…"}, "Reminder: call Mom."},
		{types.Timer{Message: "call Mom!"}, "Reminder: call Mom."},
		{types.Timer{Message: "call Mom?"}, "Reminder: call Mom."},
		{types.Timer{Message: "call Mom."}, "Reminder: call Mom."},
		{types.Timer{Message: "call Mom ?!"}, "Reminder: call Mom."},
		{types.Timer{Message: "call Mom..."}, "Reminder: call Mom."},
		{types.Timer{Label: "pasta", Message: "!!!"}, "Your pasta timer is done."},
		{types.Timer{Label: "pasta"}, "Your pasta timer is done."},
		{types.Timer{}, "Your timer is done."},
	} {
		if got := timers.Announcement(tc.timer); got != tc.want {
			t.Errorf("Announcement(%+v) = %q, want %q", tc.timer, got, tc.want)
		}
	}
}
