package agent_test

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jpatters/home-calendar/internal/agent"
)

// The fixture lives with the display's tests (scene.test.ts) and is checked by
// both, so what Ziggy says Biscuit is doing is what the display shows.
const biscuitFixture = "../../web/src/display/agent/biscuit.fixture.json"

type biscuitCase struct {
	Name       string `json:"name"`
	At         string `json:"at"`
	QuietStart string `json:"quietStart"`
	QuietEnd   string `json:"quietEnd"`
	Biscuit    string `json:"biscuit"`
}

func (tc biscuitCase) quiet() (string, string) {
	if tc.QuietStart == "" {
		return "22:00", "07:00"
	}
	return tc.QuietStart, tc.QuietEnd
}

func (tc biscuitCase) time(t *testing.T) time.Time {
	t.Helper()
	at, err := time.ParseInLocation("2006-01-02T15:04", tc.At, time.Local)
	if err != nil {
		t.Fatalf("parse %q: %v", tc.At, err)
	}
	return at
}

func biscuitCases(t *testing.T) []biscuitCase {
	t.Helper()
	raw, err := os.ReadFile(biscuitFixture)
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	var cases []biscuitCase
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatalf("parse fixture: %v", err)
	}
	return cases
}

func TestBiscuitMatchesTheDisplaysSchedule(t *testing.T) {
	for _, tc := range biscuitCases(t) {
		t.Run(tc.Name, func(t *testing.T) {
			start, end := tc.quiet()
			if got := agent.BiscuitAt(tc.time(t), start, end); got != tc.Biscuit {
				t.Errorf("BiscuitAt(%s) = %q, want %q", tc.At, got, tc.Biscuit)
			}
		})
	}
}

var biscuitSentences = map[string]string{
	"nap":   "Biscuit is curled up asleep in her nest.",
	"wheel": "Biscuit is running on her wheel.",
	"eat":   "Biscuit is eating at her food bowl.",
	"drink": "Biscuit is drinking from her water bottle.",
	"groom": "Biscuit is washing her face.",
	"peek":  "Biscuit is standing at the bars of her cage, looking out at the room.",
	"dig":   "Biscuit is burrowing in her bedding.",
}

func TestEveryBiscuitStateHasASentenceAndTheFixtureCoversEachState(t *testing.T) {
	seen := map[string]bool{}
	for _, tc := range biscuitCases(t) {
		seen[tc.Biscuit] = true
	}
	for state, want := range biscuitSentences {
		if !seen[state] {
			t.Errorf("the fixture has no row for %q", state)
		}
		if got := agent.DescribeBiscuit(state); got != want {
			t.Errorf("DescribeBiscuit(%q) = %q, want %q", state, got, want)
		}
	}
}

func TestBiscuitSharesWhatTheDaytimeRuleSaysAboutCheering(t *testing.T) {
	day := time.Date(2026, 7, 15, 0, 0, 0, 0, time.Local)
	for minute := 0; minute < 24*60; minute += 15 {
		for run := 0; run < 2; run++ {
			at := day.Add(time.Duration(minute+run) * time.Minute)
			if agent.ActivityAt(at, "22:00", "07:00", nil) == "cheer" && agent.BiscuitAt(at, "22:00", "07:00") != "wheel" {
				t.Errorf("Ziggy cheers at %s but Biscuit isn't running", at.Format("15:04"))
			}
		}
	}
}

func TestBiscuitIsMostlyOnHerWheelAtNightAndNapsByDay(t *testing.T) {
	counts := func(from, to int) map[string]int {
		n := map[string]int{}
		for d := 1; d <= 28; d++ {
			for m := from; m < to; m++ {
				n[agent.BiscuitAt(time.Date(2026, 3, d, m/60, m%60, 0, 0, time.Local), "22:00", "07:00")]++
			}
		}
		return n
	}
	night := counts(0, 7*60)
	var nightTotal int
	for _, c := range night {
		nightTotal += c
	}
	if night["wheel"]*100/nightTotal < 50 {
		t.Errorf("at night she is on her wheel %d of %d minutes, want over half", night["wheel"], nightTotal)
	}
	if night["nap"] != 0 {
		t.Errorf("she naps %d minutes at night", night["nap"])
	}
	day := counts(8*60, 20*60)
	var dayTotal int
	for _, c := range day {
		dayTotal += c
	}
	if day["nap"]*100/dayTotal < 50 {
		t.Errorf("by day she naps %d of %d minutes, want over half", day["nap"], dayTotal)
	}
	for _, state := range []string{"eat", "drink", "groom", "peek", "dig"} {
		if day[state] == 0 || (state != "peek" && night[state] == 0) {
			t.Errorf("state %q never happens (day %d, night %d)", state, day[state], night[state])
		}
	}
}

func biscuitTurn(t *testing.T, at time.Time) (opening, turn string) {
	t.Helper()
	fake := newFakeOpenAI(t, text("resp_1", "ok"))
	a, clk := newAgent(t, fake, func(o *agent.Options) { o.Location = at.Location() })
	clk.mu.Lock()
	clk.now = at
	clk.mu.Unlock()
	converse(t, a, "conv-1", "hi")
	items := inputItems(request(t, fake, 0))
	return contentText(items[0]["content"]), contentText(items[1]["content"])
}

func TestEachTurnSaysWhatBiscuitIsDoingAndTheOpeningInstructionsNeverDo(t *testing.T) {
	for _, tc := range biscuitCases(t) {
		if tc.QuietStart != "" {
			continue // the agent reads quiet hours from its config
		}
		t.Run(tc.Name, func(t *testing.T) {
			opening, turn := biscuitTurn(t, tc.time(t))
			want := biscuitSentences[tc.Biscuit]
			if !strings.Contains(turn, want) {
				t.Errorf("the turn doesn't say %q:\n%s", want, turn)
			}
			for _, sentence := range biscuitSentences {
				if strings.Contains(opening, sentence) {
					t.Errorf("the opening instructions say %q, which changes from turn to turn", sentence)
				}
			}
		})
	}
}

func TestTheOpeningInstructionsTellZiggyEachTurnSaysWhatBiscuitIsDoing(t *testing.T) {
	opening, _ := biscuitTurn(t, time.Date(2026, 7, 15, 12, 5, 0, 0, time.Local))
	for _, want := range []string{"nocturnal", "naps", "eating", "digging", "Each turn", "only when it fits or someone asks"} {
		if !strings.Contains(opening, want) {
			t.Errorf("the opening instructions don't mention %q about Biscuit", want)
		}
	}
}
