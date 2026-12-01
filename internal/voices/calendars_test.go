package voices_test

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jpatters/home-calendar/internal/voices"
)

func namedVoice(t *testing.T, s *voices.Store, g *sounds, name string) string {
	t.Helper()
	r := hear(t, s, g, g.voice())
	if _, err := s.Rename(r.VoiceID, name); err != nil {
		t.Fatalf("Rename: %v", err)
	}
	return r.VoiceID
}

func TestANamedVoiceCanHaveCalendarsAndEveryVoiceStartsWithNone(t *testing.T) {
	g := newSounds(40)
	s := open(t, t.TempDir())
	unnamed := hear(t, s, g, g.voice()).VoiceID
	ellie := namedVoice(t, s, g, "Ellie")

	if got := find(t, s, ellie).Calendars; got == nil || len(got) != 0 {
		t.Errorf("new voice's calendars = %#v, want an empty list", got)
	}
	v, err := s.SetCalendars(ellie, []string{"c1", "c2"})
	if err != nil {
		t.Fatalf("SetCalendars: %v", err)
	}
	if strings.Join(v.Calendars, ",") != "c1,c2" || strings.Join(find(t, s, ellie).Calendars, ",") != "c1,c2" {
		t.Errorf("calendars = %v / %v, want c1,c2", v.Calendars, find(t, s, ellie).Calendars)
	}
	if _, err := s.SetCalendars(unnamed, []string{"c1"}); !errors.Is(err, voices.ErrNotNamed) {
		t.Errorf("unnamed voice: err = %v, want ErrNotNamed", err)
	}
	if _, err := s.SetCalendars("v99", nil); !errors.Is(err, voices.ErrNotFound) {
		t.Errorf("unknown voice: err = %v, want ErrNotFound", err)
	}
}

func TestSettingCalendarsTrimsAndDropsDuplicatesAndBlanksAndReplacesTheList(t *testing.T) {
	g := newSounds(41)
	s := open(t, t.TempDir())
	ellie := namedVoice(t, s, g, "Ellie")

	v, _ := s.SetCalendars(ellie, []string{" c1 ", "c2", "c1", "", "  "})
	if strings.Join(v.Calendars, ",") != "c1,c2" {
		t.Errorf("calendars = %v, want c1,c2", v.Calendars)
	}
	v, _ = s.SetCalendars(ellie, nil)
	if v.Calendars == nil || len(v.Calendars) != 0 {
		t.Errorf("calendars = %#v, want an empty list", v.Calendars)
	}
}

func TestMergingKeepsTheUnionOfCalendars(t *testing.T) {
	g := newSounds(42)
	s := open(t, t.TempDir())
	a := namedVoice(t, s, g, "Ellie")
	b := namedVoice(t, s, g, "Eleanor")
	s.SetCalendars(a, []string{"c1", "c2"})
	s.SetCalendars(b, []string{"c2", "c3"})

	if err := s.Merge(a, b); err != nil {
		t.Fatalf("Merge: %v", err)
	}
	if got := strings.Join(find(t, s, b).Calendars, ","); got != "c2,c3,c1" {
		t.Errorf("calendars = %s, want c2,c3,c1", got)
	}
}

func TestRenamingIntoAnotherVoicesNameKeepsTheUnionOfCalendars(t *testing.T) {
	g := newSounds(43)
	s := open(t, t.TempDir())
	a := namedVoice(t, s, g, "Ellie")
	b := namedVoice(t, s, g, "Eleanor")
	s.SetCalendars(a, []string{"c1"})
	s.SetCalendars(b, []string{"c2"})

	v, err := s.Rename(b, "ellie")
	if err != nil {
		t.Fatalf("Rename: %v", err)
	}
	if got := strings.Join(v.Calendars, ","); got != "c1,c2" {
		t.Errorf("calendars = %s, want c1,c2", got)
	}
}

func TestMergingANamedVoiceIntoAnUnnamedOneKeepsItsCalendars(t *testing.T) {
	g := newSounds(44)
	s := open(t, t.TempDir())
	ellie := namedVoice(t, s, g, "Ellie")
	s.SetCalendars(ellie, []string{"c1"})
	unnamed := hear(t, s, g, g.voice()).VoiceID

	if err := s.Merge(ellie, unnamed); err != nil {
		t.Fatalf("Merge: %v", err)
	}
	if v := find(t, s, unnamed); v.Name != "Ellie" || strings.Join(v.Calendars, ",") != "c1" {
		t.Errorf("merged voice = %+v, want Ellie with c1", v)
	}
}

func TestDeletingAVoiceDropsItsCalendars(t *testing.T) {
	g := newSounds(45)
	dir := t.TempDir()
	s := open(t, dir)
	ellie := namedVoice(t, s, g, "Ellie")
	s.SetCalendars(ellie, []string{"c1"})
	if err := s.Delete(ellie); err != nil {
		t.Fatalf("Delete: %v", err)
	}

	if raw, _ := os.ReadFile(filepath.Join(dir, "voices.json")); bytes.Contains(raw, []byte(`"c1"`)) {
		t.Errorf("voices file still mentions the calendar: %s", raw)
	}
}

func TestCalendarsSurviveReopening(t *testing.T) {
	g := newSounds(46)
	dir := t.TempDir()
	s := open(t, dir)
	ellie := namedVoice(t, s, g, "Ellie")
	s.SetCalendars(ellie, []string{"c1", "c2"})

	if got := strings.Join(find(t, open(t, dir), ellie).Calendars, ","); got != "c1,c2" {
		t.Errorf("calendars after reopen = %s, want c1,c2", got)
	}
}

func TestAFileWrittenBeforeCalendarsExistedStillOpens(t *testing.T) {
	dir := t.TempDir()
	old := `{"lastId":1,"voices":[{"id":"v1","name":"Ellie","heard":2,"firstHeard":"2026-11-01T18:00:00Z","lastHeard":"2026-11-01T18:00:00Z","clips":[],"asked":false,"samples":[[1,0]]}]}`
	if err := os.WriteFile(filepath.Join(dir, "voices.json"), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	s := open(t, dir)

	v := find(t, s, "v1")
	if v.Name != "Ellie" || v.Calendars == nil || len(v.Calendars) != 0 {
		t.Errorf("voice = %+v, want Ellie with an empty list of calendars", v)
	}
	if _, err := s.SetCalendars("v1", []string{"c1"}); err != nil {
		t.Errorf("SetCalendars: %v", err)
	}
}
