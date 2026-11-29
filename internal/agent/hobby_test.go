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
// both, so what Ziggy says he was doing is what the display showed him doing.
const hobbyFixture = "../../web/src/display/agent/hobbies.fixture.json"

type hobbyCase struct {
	At         string   `json:"at"`
	QuietStart string   `json:"quietStart"`
	QuietEnd   string   `json:"quietEnd"`
	Invented   []string `json:"invented"`
	Activity   *string  `json:"activity"`
}

func hobbyCases(t *testing.T) []hobbyCase {
	t.Helper()
	raw, err := os.ReadFile(hobbyFixture)
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	var cases []hobbyCase
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatalf("parse fixture: %v", err)
	}
	return cases
}

func TestActivityMatchesTheDisplaysSchedule(t *testing.T) {
	for _, tc := range hobbyCases(t) {
		t.Run(tc.At+" "+tc.QuietStart, func(t *testing.T) {
			at, err := time.ParseInLocation("2006-01-02T15:04", tc.At, time.Local)
			if err != nil {
				t.Fatalf("parse %q: %v", tc.At, err)
			}
			start, end := tc.QuietStart, tc.QuietEnd
			if start == "" {
				start, end = "22:00", "07:00"
			}
			want := ""
			if tc.Activity != nil {
				want = *tc.Activity
			}
			if got := agent.ActivityAt(at, start, end, tc.Invented); got != want {
				t.Errorf("ActivityAt(%s) = %q, want %q", tc.At, got, want)
			}
		})
	}
}

func TestEveryDrawnActivityHasADescription(t *testing.T) {
	for _, tc := range hobbyCases(t) {
		if tc.Activity != nil && tc.Invented == nil && agent.DescribeActivity(*tc.Activity) == "" {
			t.Errorf("activity %q has no description", *tc.Activity)
		}
	}
}

func TestZiggyIsToldWhatHeWasDoingWhenSpokenTo(t *testing.T) {
	fake := newFakeOpenAI(t, text("resp_1", "ok"))
	a, clk := newAgent(t, fake, nil)
	clk.Advance(16 * time.Hour) // 14:30, reading on the rug

	converse(t, a, "conv-1", "what are you up to")

	items := inputItems(request(t, fake, 0))
	if turn := contentText(items[1]["content"]); !strings.Contains(turn, "you were reading a book on your rug") {
		t.Errorf("turn begins %q, want what Ziggy was doing", turn)
	}
	if strings.Contains(contentText(items[0]["content"]), "you were reading") {
		t.Error("the opening instructions say what Ziggy was doing, which changes every quarter hour")
	}
}

func TestZiggyHasNoHobbyToMentionInQuietHours(t *testing.T) {
	fake := newFakeOpenAI(t, text("resp_1", "ok"))
	a, _ := newAgent(t, fake, nil) // 22:30, in quiet hours

	converse(t, a, "conv-1", "is the door locked")

	turn := contentText(inputItems(request(t, fake, 0))[1]["content"])
	for _, tc := range hobbyCases(t) {
		if tc.Activity != nil && tc.Invented == nil && strings.Contains(turn, agent.DescribeActivity(*tc.Activity)) {
			t.Errorf("turn begins %q, want no hobby while Ziggy was asleep", turn)
		}
	}
}
