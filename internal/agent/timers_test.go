package agent_test

import (
	"strings"
	"testing"
	"time"

	"github.com/jpatters/home-calendar/internal/agent"
	"github.com/jpatters/home-calendar/internal/types"
)

const timersGuidance = "You can set, check and cancel timers and short reminders"

// timerTurn asks one question with timers as list returns them (newAgent's
// clock: 22:30 on 2026-11-26 in Halifax) and the timer tools offered when
// offered is true, and returns the opening instructions and the turn's
// message.
func timerTurn(t *testing.T, list func() []types.Timer, offered bool) (opening, turn string) {
	t.Helper()
	fake := newFakeOpenAI(t, text("resp_1", "ok"))
	var tools []agent.Tool
	if offered {
		tools = append(tools,
			&recordingTool{name: "set_timer", result: map[string]any{}},
			&recordingTool{name: "list_timers", result: map[string]any{}},
			&recordingTool{name: "cancel_timer", result: map[string]any{}},
		)
	}
	a, _ := newAgent(t, fake, func(o *agent.Options) { o.Timers = list }, tools...)
	converse(t, a, "c", "how long is left on my timer?")
	items := inputItems(request(t, fake, 0))
	return contentText(items[0]["content"]), contentText(items[1]["content"])
}

// timerNow is newAgent's clock.
var timerNow = time.Date(2026, 11, 27, 2, 30, 0, 0, time.UTC)

func runningTimers() []types.Timer {
	return []types.Timer{
		{ID: "t1", Label: "eggs", Due: timerNow.Add(-time.Minute), Ended: timerNow.Add(-time.Minute)},
		{ID: "t2", Label: "pasta", Due: timerNow.Add(7*time.Minute + 12*time.Second)},
		{ID: "t3", Message: "take out the chicken", Due: timerNow.Add(20 * time.Minute)},
		{ID: "t4", Due: timerNow.Add(45 * time.Second)},
		{ID: "t5", Label: "bread", Message: "call Grandma", Due: timerNow.Add(2*time.Hour + 5*time.Minute)},
	}
}

func TestTheTurnListsTheRunningTimersWithTheTimeLeft(t *testing.T) {
	_, turn := timerTurn(t, runningTimers, true)

	want := `Timers running: the pasta timer, 7 minutes and 12 seconds left, ending at 22:37 (id t2); the reminder "take out the chicken", 20 minutes left, ending at 22:50 (id t3); a timer, 45 seconds left, ending at 22:30 (id t4); the reminder "call Grandma", 2 hours and 5 minutes left, ending tomorrow at 00:35 (id t5).`
	if !strings.Contains(turn, want) {
		t.Errorf("the turn doesn't list the timers as\n%s\n%s", want, turn)
	}
	if strings.Contains(turn, "eggs") {
		t.Errorf("the turn lists the timer that has ended:\n%s", turn)
	}
}

func TestTheTurnSaysNothingAboutTimersWhenNoneAreRunning(t *testing.T) {
	for name, list := range map[string]func() []types.Timer{
		"none at all":    func() []types.Timer { return nil },
		"only ended":     func() []types.Timer { return runningTimers()[:1] },
		"no timer store": nil,
	} {
		t.Run(name, func(t *testing.T) {
			_, turn := timerTurn(t, list, true)

			if strings.Contains(strings.ToLower(turn), "timer") {
				t.Errorf("the turn mentions timers:\n%s", turn)
			}
		})
	}
}

func TestTheInstructionsSayHeHasTimersOnlyWhenHeCanSetThem(t *testing.T) {
	with, _ := timerTurn(t, nil, true)
	without, _ := timerTurn(t, nil, false)

	if !strings.Contains(with, timersGuidance) {
		t.Errorf("the instructions don't tell him about timers:\n%s", with)
	}
	if strings.Contains(without, timersGuidance) || strings.Contains(without, "set_timer") {
		t.Errorf("the instructions mention timers he can't set:\n%s", without)
	}
}

func TestRunningTimersDoNotChangeTheOpeningInstructions(t *testing.T) {
	none, _ := timerTurn(t, func() []types.Timer { return nil }, true)
	some, _ := timerTurn(t, runningTimers, true)

	if none != some {
		t.Error("the opening instructions differ with timers running, which would break the prompt cache")
	}
	if strings.Contains(some, "pasta") || strings.Contains(some, "t2") {
		t.Errorf("the opening instructions name a running timer:\n%s", some)
	}
}
