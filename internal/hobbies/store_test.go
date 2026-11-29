package hobbies_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jpatters/home-calendar/internal/hobbies"
	"github.com/jpatters/home-calendar/internal/types"
)

func open(t *testing.T, dir string) *hobbies.Store {
	t.Helper()
	s, err := hobbies.Open(filepath.Join(dir, "hobbies.json"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	return s
}

// juggling is a valid invented hobby: two frames of three beanbags.
func juggling(name string) types.InventedHobby {
	return types.InventedHobby{
		Name:    name,
		Doing:   "juggling three beanbags",
		Posture: "stand",
		Spot:    "middle",
		Palette: map[string]string{"1": "#d83b3b", "2": "#4f86c6", "3": "#f2c14e"},
		Frames: [][]string{
			{
				"....11......",
				"...1111.....",
				"....11......",
				"..........2.",
				".........222",
				"..........2.",
				"............",
				".3..........",
				"333.........",
				".3..kk..kk..",
			},
			{
				"......22....",
				".....2222...",
				"......22....",
				"..1.........",
				".111........",
				"..1.........",
				"............",
				".........3..",
				"........333.",
				"..kk..kk.3..",
			},
		},
	}
}

func names(s *hobbies.Store) string {
	var out []string
	for _, h := range s.List() {
		out = append(out, h.Name)
	}
	return strings.Join(out, "|")
}

func TestPathForSitsBesideTheConfigFile(t *testing.T) {
	if got := hobbies.PathFor("/data/config.json"); got != "/data/hobbies.json" {
		t.Errorf("PathFor = %q, want /data/hobbies.json", got)
	}
}

func TestAMissingFileMeansNoHobbiesAndNoAttempt(t *testing.T) {
	s := open(t, t.TempDir())
	if got := s.List(); got == nil || len(got) != 0 {
		t.Errorf("List = %#v, want an empty list", got)
	}
	if !s.LastAttempt().IsZero() {
		t.Errorf("LastAttempt = %v, want never", s.LastAttempt())
	}
}

func TestAnAddedHobbyGetsAnIDAndDateAndSurvivesReopening(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	before := time.Now()

	added, err := s.Add(juggling("Juggling"))
	if err != nil {
		t.Fatalf("Add: %v", err)
	}

	if added.ID != "i1" {
		t.Errorf("ID = %q, want i1", added.ID)
	}
	if added.Created.Before(before.Add(-time.Second)) || added.Created.After(time.Now().Add(time.Second)) {
		t.Errorf("Created = %v, want now", added.Created)
	}
	got := open(t, dir).List()
	if len(got) != 1 || got[0].ID != "i1" || got[0].Doing != "juggling three beanbags" || len(got[0].Frames) != 2 {
		t.Errorf("after reopen = %+v", got)
	}
	info, err := os.Stat(filepath.Join(dir, "hobbies.json"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v, want 0600", info.Mode().Perm())
	}
}

func TestIDsAreNeverReusedEvenAfterADeleteAndReopen(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	s.Add(juggling("Juggling"))
	second, _ := s.Add(juggling("Knitting"))
	if err := s.Delete(second.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}

	third, err := open(t, dir).Add(juggling("Origami"))
	if err != nil {
		t.Fatalf("Add: %v", err)
	}

	if third.ID != "i3" {
		t.Errorf("ID = %q, want i3 (i2 was used)", third.ID)
	}
}

func TestOnlyTheNewestSixAreKept(t *testing.T) {
	s := open(t, t.TempDir())
	for _, n := range []string{"One", "Two", "Three", "Four", "Five", "Six", "Seven"} {
		if _, err := s.Add(juggling(n)); err != nil {
			t.Fatalf("Add(%s): %v", n, err)
		}
	}

	if got := names(s); got != "Two|Three|Four|Five|Six|Seven" {
		t.Errorf("kept %q, want the newest %d oldest first", got, hobbies.Max)
	}
}

func TestDeletingAnUnknownHobbyIsNotFound(t *testing.T) {
	s := open(t, t.TempDir())
	if err := s.Delete("i9"); !errors.Is(err, hobbies.ErrNotFound) {
		t.Errorf("Delete = %v, want ErrNotFound", err)
	}
}

func TestANameAlreadyTakenIsRefused(t *testing.T) {
	s := open(t, t.TempDir())
	s.Add(juggling("Juggling"))

	for _, name := range []string{"juggling", "Reading", "VIDEO GAMES", "painting", "Guitar"} {
		if _, err := s.Add(juggling(name)); err == nil {
			t.Errorf("Add(%q) = nil, want it refused", name)
		}
	}
	if got := names(s); got != "Juggling" {
		t.Errorf("hobbies = %q, want only the first", got)
	}
}

func TestNameAndDoingAreKeptOnOneLine(t *testing.T) {
	s := open(t, t.TempDir())
	h := juggling("  Juggling\n")
	h.Doing = "juggling\nthree   beanbags "

	added, err := s.Add(h)
	if err != nil {
		t.Fatalf("Add: %v", err)
	}

	if added.Name != "Juggling" || added.Doing != "juggling three beanbags" {
		t.Errorf("added %q / %q, want whitespace collapsed", added.Name, added.Doing)
	}
}

func TestTheLastAttemptIsRememberedAcrossReopening(t *testing.T) {
	dir := t.TempDir()
	at := time.Date(2026, 11, 29, 3, 0, 0, 0, time.UTC)
	if err := open(t, dir).MarkAttempt(at); err != nil {
		t.Fatalf("MarkAttempt: %v", err)
	}

	if got := open(t, dir).LastAttempt(); !got.Equal(at) {
		t.Errorf("LastAttempt = %v, want %v", got, at)
	}
}

func TestACorruptFileFailsToOpenAndIsLeftAlone(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "hobbies.json")
	os.WriteFile(path, []byte("{nope"), 0o600)

	if _, err := hobbies.Open(path); err == nil {
		t.Error("Open = nil error, want the corrupt file refused")
	}
	if raw, _ := os.ReadFile(path); string(raw) != "{nope" {
		t.Errorf("file = %q, want it untouched", raw)
	}
}

func TestAValidHobbyPassesValidation(t *testing.T) {
	if err := hobbies.Validate(juggling("Juggling")); err != nil {
		t.Errorf("Validate = %v, want nil", err)
	}
}

func TestInvalidHobbiesAreRefusedWithASentence(t *testing.T) {
	cases := map[string]func(*types.InventedHobby){
		"blank name":     func(h *types.InventedHobby) { h.Name = "  " },
		"long name":      func(h *types.InventedHobby) { h.Name = strings.Repeat("a", 31) },
		"drawn name":     func(h *types.InventedHobby) { h.Name = "Reading" },
		"blank doing":    func(h *types.InventedHobby) { h.Doing = "" },
		"long doing":     func(h *types.InventedHobby) { h.Doing = strings.Repeat("a", 61) },
		"posture":        func(h *types.InventedHobby) { h.Posture = "lie" },
		"spot":           func(h *types.InventedHobby) { h.Spot = "bed" },
		"no palette":     func(h *types.InventedHobby) { h.Palette = nil },
		"palette key":    func(h *types.InventedHobby) { h.Palette["7"] = "#000000" },
		"palette colour": func(h *types.InventedHobby) { h.Palette["1"] = "red" },
		"one frame":      func(h *types.InventedHobby) { h.Frames = h.Frames[:1] },
		"short frame":    func(h *types.InventedHobby) { h.Frames[0] = h.Frames[0][:9] },
		"narrow row":     func(h *types.InventedHobby) { h.Frames[1][3] = "..1........" },
		"unknown char":   func(h *types.InventedHobby) { h.Frames[0][0] = "....11....x." },
		"missing colour": func(h *types.InventedHobby) { h.Frames[0][0] = "....11....4." },
		"almost empty": func(h *types.InventedHobby) {
			h.Frames[1] = strings.Split(strings.Repeat("............,", 9)+"kkkkkkkkkkk.", ",")
		},
	}
	for name, edit := range cases {
		t.Run(name, func(t *testing.T) {
			h := juggling("Juggling")
			edit(&h)
			err := hobbies.Validate(h)
			if err == nil {
				t.Fatal("Validate = nil, want an error")
			}
			msg := err.Error()
			if msg[0] < 'A' || msg[0] > 'Z' || !strings.HasSuffix(msg, ".") {
				t.Errorf("error %q is not a sentence", msg)
			}
			var invalid *hobbies.InvalidError
			if !errors.As(err, &invalid) {
				t.Errorf("error %T is not an InvalidError", err)
			}
		})
	}
}
