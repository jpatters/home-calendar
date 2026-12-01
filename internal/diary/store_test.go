package diary_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jpatters/home-calendar/internal/diary"
)

var noon = time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)

func open(t *testing.T, dir string) *diary.Store {
	t.Helper()
	s, err := diary.Open(filepath.Join(dir, "diary.json"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	return s
}

func entry(date string) diary.Entry {
	return diary.Entry{Date: date, Text: "I read a book. Biscuit ran all night.", Biscuit: "Biscuit found a seed.", Written: noon}
}

func dates(s *diary.Store) string {
	var out []string
	for _, e := range s.List() {
		out = append(out, e.Date)
	}
	return strings.Join(out, " ")
}

func heardOf(items []diary.LogItem) string {
	var out []string
	for _, it := range items {
		out = append(out, it.Heard)
	}
	return strings.Join(out, " ")
}

func TestPathForSitsBesideTheConfigFile(t *testing.T) {
	if got := diary.PathFor("/data/config.json"); got != "/data/diary.json" {
		t.Errorf("PathFor = %q, want /data/diary.json", got)
	}
}

func TestAMissingFileMeansAnEmptyDiary(t *testing.T) {
	s := open(t, t.TempDir())

	if got := s.List(); got == nil || len(got) != 0 {
		t.Errorf("List = %#v, want an empty list", got)
	}
	if got := s.Log(noon); got == nil || len(got) != 0 {
		t.Errorf("Log = %#v, want an empty list", got)
	}
	if !s.LastFailure().IsZero() {
		t.Errorf("LastFailure = %v, want none", s.LastFailure())
	}
}

func TestACorruptFileFailsToOpenAndIsLeftAlone(t *testing.T) {
	path := filepath.Join(t.TempDir(), "diary.json")
	os.WriteFile(path, []byte("{nope"), 0o600)

	if _, err := diary.Open(path); err == nil {
		t.Fatal("Open = nil error, want the corrupt file refused")
	}
	if raw, _ := os.ReadFile(path); string(raw) != "{nope" {
		t.Errorf("file = %q, want it untouched", raw)
	}
}

func TestEntriesAndTheLogSurviveReopeningAndTheFileIsPrivate(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	item := diary.LogItem{At: noon, Speaker: "Ellie", Heard: "what's for dinner", Reply: "Pasta."}
	if err := s.AddLog(item); err != nil {
		t.Fatal(err)
	}
	if err := s.Add(entry("2026-11-28"), nil); err != nil {
		t.Fatal(err)
	}
	if err := s.MarkFailure(noon); err != nil {
		t.Fatal(err)
	}

	again := open(t, dir)

	if got := again.List(); len(got) != 1 || got[0].Date != "2026-11-28" || got[0].Biscuit != "Biscuit found a seed." {
		t.Errorf("entries = %+v", got)
	}
	if got := again.Log(noon); len(got) != 1 || !got[0].At.Equal(item.At) || got[0].Heard != item.Heard || got[0].Speaker != "Ellie" {
		t.Errorf("log = %+v, want %+v", got, item)
	}
	if !again.LastFailure().Equal(noon) {
		t.Errorf("LastFailure = %v, want %v", again.LastFailure(), noon)
	}
	info, err := os.Stat(filepath.Join(dir, "diary.json"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v, want 0600", info.Mode().Perm())
	}
}

func TestEntriesAreKeptByDateWithAtMostNinetyAndTheOldestDropped(t *testing.T) {
	s := open(t, t.TempDir())
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := range 92 {
		if err := s.Add(entry(start.AddDate(0, 0, i).Format(time.DateOnly)), nil); err != nil {
			t.Fatalf("Add %d: %v", i, err)
		}
	}

	list := s.List()

	if len(list) != diary.MaxEntries || diary.MaxEntries != 90 {
		t.Fatalf("kept %d entries, want 90", len(list))
	}
	if list[0].Date != "2026-01-03" || list[89].Date != "2026-04-02" {
		t.Errorf("kept %s .. %s, want the oldest two dropped", list[0].Date, list[89].Date)
	}
}

func TestRecentGivesTheLatestEntriesNewestFirst(t *testing.T) {
	s := open(t, t.TempDir())
	for _, d := range []string{"2026-11-26", "2026-11-27", "2026-11-28"} {
		s.Add(entry(d), nil)
	}

	var got []string
	for _, e := range s.Recent(2) {
		got = append(got, e.Date)
	}

	if strings.Join(got, " ") != "2026-11-28 2026-11-27" {
		t.Errorf("Recent(2) = %v", got)
	}
	if n := len(s.Recent(10)); n != 3 {
		t.Errorf("Recent(10) has %d entries, want all 3", n)
	}
}

func TestThereIsNoSecondEntryForADate(t *testing.T) {
	s := open(t, t.TempDir())
	s.Add(entry("2026-11-28"), nil)

	err := s.Add(diary.Entry{Date: "2026-11-28", Text: "Again.", Biscuit: "More.", Written: noon}, nil)

	if !errors.Is(err, diary.ErrExists) {
		t.Errorf("err = %v, want ErrExists", err)
	}
	if got := s.List(); len(got) != 1 || got[0].Text == "Again." {
		t.Errorf("entries = %+v, want only the first", got)
	}
	if !s.Has("2026-11-28") || s.Has("2026-11-27") {
		t.Error("Has reports the wrong dates")
	}
}

func TestAnEntryThatCannotBeKeptIsRefusedWithASentence(t *testing.T) {
	cases := map[string]func(*diary.Entry){
		"blank text":    func(e *diary.Entry) { e.Text = " \n " },
		"long text":     func(e *diary.Entry) { e.Text = strings.Repeat("a", diary.MaxTextLen+1) },
		"blank biscuit": func(e *diary.Entry) { e.Biscuit = "" },
		"long biscuit":  func(e *diary.Entry) { e.Biscuit = strings.Repeat("a", diary.MaxBiscuitLen+1) },
		"bad date":      func(e *diary.Entry) { e.Date = "yesterday" },
	}
	for name, edit := range cases {
		t.Run(name, func(t *testing.T) {
			s := open(t, t.TempDir())
			e := entry("2026-11-28")
			edit(&e)

			err := s.Add(e, nil)

			var invalid *diary.InvalidError
			if !errors.As(err, &invalid) {
				t.Fatalf("err = %v, want an InvalidError", err)
			}
			if msg := invalid.Error(); msg[0] < 'A' || msg[0] > 'Z' || !strings.HasSuffix(msg, ".") {
				t.Errorf("error %q is not a sentence", msg)
			}
			if len(s.List()) != 0 {
				t.Error("an entry was kept")
			}
		})
	}
}

func TestAnEntryIsKeptOnOneLine(t *testing.T) {
	s := open(t, t.TempDir())
	e := entry("2026-11-28")
	e.Text = "I read.\n\nThen   I painted."
	e.Biscuit = "Biscuit\nslept."

	s.Add(e, nil)

	got := s.List()[0]
	if got.Text != "I read. Then I painted." || got.Biscuit != "Biscuit slept." {
		t.Errorf("entry = %+v, want whitespace collapsed", got)
	}
}

func TestDeletingAnEntryLeavesTheLog(t *testing.T) {
	s := open(t, t.TempDir())
	s.Add(entry("2026-11-28"), nil)
	s.AddLog(diary.LogItem{At: noon, Heard: "hi", Reply: "hello"})

	if err := s.Delete("2026-11-28"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if err := s.Delete("2026-11-28"); !errors.Is(err, diary.ErrNotFound) {
		t.Errorf("Delete again = %v, want ErrNotFound", err)
	}

	if len(s.List()) != 0 || len(s.Log(noon)) != 1 {
		t.Errorf("entries %d, log %d, want none and one", len(s.List()), len(s.Log(noon)))
	}
}

func TestLogItemsAreTrimmedToAboutThreeHundredCharacters(t *testing.T) {
	s := open(t, t.TempDir())
	long := strings.Repeat("é", 500)

	s.AddLog(diary.LogItem{At: noon, Speaker: " Ellie ", Heard: long, Reply: "line one\nline   two"})

	got := s.Log(noon)[0]
	if n := len([]rune(got.Heard)); n != diary.MaxLogText {
		t.Errorf("heard has %d characters, want %d", n, diary.MaxLogText)
	}
	if got.Reply != "line one line two" || got.Speaker != "Ellie" {
		t.Errorf("item = %+v, want one line and a trimmed name", got)
	}
}

func TestTheLogHoldsTwoHundredItemsAndDropsFurtherOnes(t *testing.T) {
	s := open(t, t.TempDir())
	for i := range 205 {
		if err := s.AddLog(diary.LogItem{At: noon.Add(time.Duration(i) * time.Second), Heard: fmt.Sprint("q", i), Reply: "a"}); err != nil {
			t.Fatal(err)
		}
	}

	log := s.Log(noon.Add(time.Hour))

	if len(log) != diary.MaxLog || diary.MaxLog != 200 {
		t.Fatalf("log has %d items, want 200", len(log))
	}
	if log[0].Heard != "q0" || log[199].Heard != "q199" {
		t.Errorf("log runs %s .. %s, want the first 200 kept", log[0].Heard, log[199].Heard)
	}
}

func TestLogItemsOlderThanThreeDaysAreDropped(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	s.AddLog(diary.LogItem{At: noon.Add(-73 * time.Hour), Heard: "old", Reply: "a"})
	s.AddLog(diary.LogItem{At: noon.Add(-71 * time.Hour), Heard: "recent", Reply: "a"})

	s.AddLog(diary.LogItem{At: noon, Heard: "now", Reply: "a"})

	if got := heardOf(s.Log(noon)); got != "recent now" {
		t.Errorf("log = %q, want the item over 3 days old gone", got)
	}
	if got := heardOf(s.Log(noon.Add(2 * 24 * time.Hour))); got != "now" {
		t.Errorf("log read two days later = %q, want items over 3 days old left out", got)
	}
	if raw, _ := os.ReadFile(filepath.Join(dir, "diary.json")); strings.Contains(string(raw), `"old"`) {
		t.Error("the file still holds the old item")
	}
}

func TestAnEntryAndTheLogItemsItCoveredAreSavedTogether(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	for _, q := range []string{"one", "two", "three"} {
		s.AddLog(diary.LogItem{At: noon, Heard: q, Reply: "a"})
	}
	covered := s.Log(noon)[:2]
	// A turn that finished while the entry was being written is not covered.
	s.AddLog(diary.LogItem{At: noon.Add(time.Minute), Heard: "late", Reply: "a"})

	if err := s.Add(entry("2026-11-28"), covered); err != nil {
		t.Fatal(err)
	}

	again := open(t, dir)
	if len(again.List()) != 1 || heardOf(again.Log(noon)) != "three late" {
		t.Errorf("entries %d, log %q, want one entry and the uncovered items left", len(again.List()), heardOf(again.Log(noon)))
	}
}

func TestAnEntryThatIsRefusedLeavesTheLogAlone(t *testing.T) {
	s := open(t, t.TempDir())
	s.Add(entry("2026-11-28"), nil)
	s.AddLog(diary.LogItem{At: noon, Heard: "one", Reply: "a"})

	err := s.Add(entry("2026-11-28"), s.Log(noon))

	if err == nil || len(s.Log(noon)) != 1 {
		t.Errorf("err = %v, log = %d items, want a refusal that keeps the log", err, len(s.Log(noon)))
	}
}

func TestAFailedSaveChangesNothing(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	s.Add(entry("2026-11-27"), nil)
	// A non-empty directory where the file goes makes every save fail.
	os.Remove(filepath.Join(dir, "diary.json"))
	os.Mkdir(filepath.Join(dir, "diary.json"), 0o755)
	os.WriteFile(filepath.Join(dir, "diary.json", "x"), nil, 0o600)

	if err := s.Add(entry("2026-11-28"), nil); err == nil {
		t.Fatal("Add = nil error, want the failed save reported")
	}
	if err := s.AddLog(diary.LogItem{At: noon, Heard: "q", Reply: "a"}); err == nil {
		t.Fatal("AddLog = nil error, want the failed save reported")
	}

	if dates(s) != "2026-11-27" || len(s.Log(noon)) != 0 {
		t.Errorf("entries %q, log %d, want nothing changed", dates(s), len(s.Log(noon)))
	}
}

func TestTheFileHoldsTheEntriesTheLogAndTheLastFailure(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	s.Add(entry("2026-11-28"), nil)
	s.AddLog(diary.LogItem{At: noon, Speaker: "Ellie", Heard: "hi", Reply: "hello"})
	s.MarkFailure(noon)

	raw, _ := os.ReadFile(filepath.Join(dir, "diary.json"))

	var file map[string]json.RawMessage
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"entries", "log", "lastFailure"} {
		if _, ok := file[key]; !ok {
			t.Errorf("file has no %q: %s", key, raw)
		}
	}
}

func TestTheDiaryDateIsTheLocalDateTwelveHoursBeforeWriting(t *testing.T) {
	zone, err := time.LoadLocation("America/Halifax")
	if err != nil {
		t.Skipf("tzdata unavailable: %v", err)
	}
	cases := []struct {
		name string
		at   time.Time
		want string
	}{
		{"evening", time.Date(2026, 11, 29, 22, 5, 0, 0, zone), "2026-11-29"},
		{"small hours the next morning", time.Date(2026, 11, 30, 2, 0, 0, 0, zone), "2026-11-29"},
		{"just before noon", time.Date(2026, 11, 30, 11, 59, 0, 0, zone), "2026-11-29"},
		{"noon", time.Date(2026, 11, 30, 12, 0, 0, 0, zone), "2026-11-30"},
		{"afternoon", time.Date(2026, 11, 30, 15, 0, 0, 0, zone), "2026-11-30"},
		{"just after midnight, in a night that starts after it", time.Date(2026, 12, 1, 0, 30, 0, 0, zone), "2026-11-30"},
		{"into the next month", time.Date(2026, 12, 1, 3, 0, 0, 0, zone), "2026-11-30"},
		{"a zone ahead of UTC keeps its own date", time.Date(2026, 11, 29, 22, 5, 0, 0, time.FixedZone("AEDT", 11*3600)), "2026-11-29"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := diary.DateFor(tc.at); got != tc.want {
				t.Errorf("DateFor(%v) = %s, want %s", tc.at, got, tc.want)
			}
		})
	}
}
