package tools_test

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jpatters/home-calendar/internal/agent"
	"github.com/jpatters/home-calendar/internal/agent/tools"
	"github.com/jpatters/home-calendar/internal/diary"
	"github.com/jpatters/home-calendar/internal/types"
)

func diaryStore(t *testing.T) *diary.Store {
	t.Helper()
	s, err := diary.Open(filepath.Join(t.TempDir(), "diary.json"))
	if err != nil {
		t.Fatalf("diary.Open: %v", err)
	}
	return s
}

// tuesdayMorning is 10:00 on 2026-12-01 in Halifax, in the default quiet hours' day.
func tuesdayMorning(t *testing.T) time.Time {
	return time.Date(2026, 12, 1, 10, 0, 0, 0, halifax(t))
}

func diaryDeps(t *testing.T) (tools.Deps, *diary.Store) {
	t.Helper()
	d := baseDeps(t)
	store := diaryStore(t)
	d.Diary = store
	d.Now = func() time.Time { return tuesdayMorning(t) }
	return d, store
}

func addEntries(t *testing.T, s *diary.Store, n int) {
	t.Helper()
	start := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	for i := range n {
		e := diary.Entry{Date: start.AddDate(0, 0, i).Format(time.DateOnly), Text: fmt.Sprintf("Day %d.", i), Biscuit: fmt.Sprintf("Biscuit %d.", i), Written: start}
		if err := s.Add(e, nil); err != nil {
			t.Fatal(err)
		}
	}
}

type diaryResult struct {
	Entries []struct {
		Date    string `json:"date"`
		Text    string `json:"text"`
		Biscuit string `json:"biscuit"`
	} `json:"entries"`
	Today struct {
		Date          string   `json:"date"`
		SpentSoFar    []string `json:"spentSoFar"`
		Conversations int      `json:"conversations"`
		TalkedWith    []string `json:"talkedWith"`
	} `json:"today"`
}

func TestGetDiaryGivesTheLatestWeekOfEntriesNewestFirstByDefault(t *testing.T) {
	d, store := diaryDeps(t)
	addEntries(t, store, 40)

	for _, args := range []string{`{"days":null}`, `{}`} {
		got := decode[diaryResult](t, mustCall(t, d, "get_diary", args))

		if len(got.Entries) != 7 {
			t.Fatalf("get_diary %s gave %d entries, want 7", args, len(got.Entries))
		}
		if got.Entries[0].Date != "2026-11-09" || got.Entries[0].Text != "Day 39." || got.Entries[0].Biscuit != "Biscuit 39." || got.Entries[6].Date != "2026-11-03" {
			t.Errorf("entries run %+v .. %+v, want the newest first", got.Entries[0], got.Entries[6])
		}
	}
}

func TestGetDiaryTakesHowManyDaysUpToThirty(t *testing.T) {
	d, store := diaryDeps(t)
	addEntries(t, store, 40)

	for days, want := range map[string]int{"1": 1, "3": 3, "30": 30, "31": 30, "500": 30, "0": 1} {
		got := decode[diaryResult](t, mustCall(t, d, "get_diary", `{"days":`+days+`}`))

		if len(got.Entries) != want {
			t.Errorf("days %s gave %d entries, want %d", days, len(got.Entries), want)
		}
	}
}

func TestGetDiaryWithNoEntriesYetGivesAnEmptyListNotNull(t *testing.T) {
	d, _ := diaryDeps(t)

	out := mustCall(t, d, "get_diary", `{"days":null}`)

	if !strings.Contains(out, `"entries":[]`) {
		t.Errorf("get_diary = %s, want an empty list of entries", out)
	}
}

func TestGetDiaryTellsWhatHeHasDoneSoFarTodayAndWhoHeHasTalkedWith(t *testing.T) {
	d, store := diaryDeps(t)
	now := tuesdayMorning(t)
	for _, item := range []diary.LogItem{
		{At: now.Add(-20 * time.Hour), Speaker: "Sam", Heard: "yesterday's secret", Reply: "ok"},
		{At: now.Add(-3 * time.Hour), Speaker: "Ellie", Heard: "what's for dinner", Reply: "Pasta."},
		{At: now.Add(-2 * time.Hour), Heard: "a typed question", Reply: "an answer"},
		{At: now.Add(-1 * time.Hour), Speaker: "Ellie", Heard: "the weather", Reply: "Snow."},
	} {
		store.AddLog(item)
	}

	out := mustCall(t, d, "get_diary", `{"days":2}`)
	got := decode[diaryResult](t, out)

	if got.Today.Date != "2026-12-01" {
		t.Errorf("today = %q, want 2026-12-01", got.Today.Date)
	}
	if len(got.Today.SpentSoFar) == 0 || got.Today.SpentSoFar[0] != "asleep in bed (about 7 hours)" {
		t.Errorf("spentSoFar = %q, want it to start with 7 hours asleep", got.Today.SpentSoFar)
	}
	if got.Today.Conversations != 3 || !slices.Equal(got.Today.TalkedWith, []string{"Ellie"}) {
		t.Errorf("talked with %q in %d conversations, want only Ellie in 3 (yesterday's isn't today's)", got.Today.TalkedWith, got.Today.Conversations)
	}
	for _, private := range []string{"dinner", "Pasta", "secret", "typed question", "Snow", "Sam"} {
		if strings.Contains(out, private) {
			t.Errorf("get_diary = %s, shows %q from the conversations", out, private)
		}
	}
}

func TestGetDiaryTodayIsEmptyListsBeforeAnythingHasHappened(t *testing.T) {
	d, _ := diaryDeps(t)
	d.Now = func() time.Time { return time.Date(2026, 12, 1, 0, 5, 0, 0, halifax(t)) }

	out := mustCall(t, d, "get_diary", `{"days":null}`)

	if !strings.Contains(out, `"spentSoFar":[]`) || !strings.Contains(out, `"talkedWith":[]`) || !strings.Contains(out, `"conversations":0`) {
		t.Errorf("get_diary = %s, want empty lists and no conversations", out)
	}
}

func TestGetDiaryNamesInventedHobbiesInTodaysActivities(t *testing.T) {
	d, _ := diaryDeps(t)
	invented := []types.InventedHobby{{ID: "i1", Name: "Juggling", Doing: "juggling three beanbags"}}
	d.Hobbies = func() []types.InventedHobby { return invented }
	var named bool
	for day := range 10 {
		day := time.Date(2026, 12, 1+day, 23, 0, 0, 0, halifax(t))
		d.Now = func() time.Time { return day }
		named = named || strings.Contains(mustCall(t, d, "get_diary", `{"days":1}`), "Juggling")
	}

	if !named {
		t.Error("an invented hobby never appeared by name in ten days")
	}
}

func TestGetDiaryIsOnlyOfferedWhenThereIsADiary(t *testing.T) {
	has := func(d tools.Deps) bool {
		for _, tool := range tools.All(d) {
			if tool.Name() == "get_diary" {
				return true
			}
		}
		return false
	}
	with, _ := diaryDeps(t)

	if !has(with) {
		t.Error("get_diary isn't offered with a diary")
	}
	if has(baseDeps(t)) {
		t.Error("get_diary is offered without a diary")
	}
}

func TestCodeCanReadTheDiaryButNotChangeIt(t *testing.T) {
	d, store := diaryDeps(t)
	addEntries(t, store, 5)
	var run agent.Tool
	for _, tool := range tools.All(d) {
		if tool.Name() == "run_code" {
			run = tool
		}
	}

	got, err := runCode(t, run, `const diary = await get_diary({days: 2}); return diary.entries.map(e => e.text);`)

	if err != nil || got != `["Day 4.","Day 3."]` {
		t.Errorf("result = %s, %v; want the newest two entries", got, err)
	}
	if !strings.Contains(run.Description(), "get_diary") {
		t.Errorf("run_code's description doesn't offer get_diary:\n%s", run.Description())
	}
}

func TestGetDiaryDoesNotChangeTheDiary(t *testing.T) {
	d, store := diaryDeps(t)
	addEntries(t, store, 3)
	store.AddLog(diary.LogItem{At: tuesdayMorning(t), Heard: "hi", Reply: "hello"})
	before, _ := json.Marshal([]any{store.List(), store.Log(tuesdayMorning(t))})

	mustCall(t, d, "get_diary", `{"days":30}`)

	after, _ := json.Marshal([]any{store.List(), store.Log(tuesdayMorning(t))})
	if string(before) != string(after) {
		t.Error("reading the diary changed it")
	}
}
