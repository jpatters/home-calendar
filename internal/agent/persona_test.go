package agent_test

import (
	"strings"
	"testing"
	"time"

	"github.com/jpatters/home-calendar/internal/agent"
	"github.com/jpatters/home-calendar/internal/types"
)

func withPersona(persona string) func(*agent.Options) {
	return func(o *agent.Options) {
		o.Config = func() types.Config {
			c := testConfig()
			c.Agent.Persona = persona
			return c
		}
	}
}

// personaTurn asks one question as the given persona, by day or in quiet
// hours, with the kitchen lights off, a dad joke ready and a timer running,
// and returns the instructions that open the request and the turn's message.
func personaTurn(t *testing.T, persona string, quiet bool) (opening, turn string) {
	t.Helper()
	fake := newFakeOpenAI(t, text("resp_1", "ok"))
	a, clk := newAgent(t, fake, func(o *agent.Options) {
		withPersona(persona)(o)
		o.RoomDark = func() bool { return true }
		o.Joke = func() string { return "Why did the scarecrow win an award? He was outstanding in his field." }
		o.Timers = func() []types.Timer {
			return []types.Timer{{ID: "t1", Label: "pasta", Due: time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)}}
		}
	})
	if !quiet {
		clk.Advance(16 * time.Hour) // 14:30, outside quiet hours
	}
	converse(t, a, "conv-1", "hi")
	items := inputItems(request(t, fake, 0))
	return contentText(items[0]["content"]), contentText(items[1]["content"])
}

func TestZiggyIsThePersonalityUnlessVikramIsChosen(t *testing.T) {
	for _, persona := range []string{"", "ziggy", "pirate"} {
		t.Run(persona, func(t *testing.T) {
			opening, _ := personaTurn(t, persona, false)

			if !strings.Contains(opening, "You are Ziggy, a little 8-bit person") {
				t.Errorf("the opening instructions don't make the assistant Ziggy:\n%s", opening)
			}
			if strings.Contains(opening, "Vikram") {
				t.Errorf("the opening instructions mention Vikram:\n%s", opening)
			}
		})
	}
}

func TestSwitchingToVikramTakesEffectOnTheNextTurn(t *testing.T) {
	persona := "ziggy"
	fake := newFakeOpenAI(t, text("resp_1", "ok"), text("resp_2", "ok"))
	a, _ := newAgent(t, fake, func(o *agent.Options) {
		o.Config = func() types.Config {
			c := testConfig()
			c.Agent.Persona = persona
			return c
		}
	})

	converse(t, a, "conv-1", "hi")
	persona = "callcentre"
	converse(t, a, "conv-1", "hi again")

	if opening := contentText(inputItems(request(t, fake, 1))[0]["content"]); !strings.Contains(opening, "You are Vikram") {
		t.Errorf("the turn after the switch doesn't open as Vikram:\n%s", opening)
	}
}

func TestVikramIsACheeryCallCentreAgentWhoAnswersToHeyZiggy(t *testing.T) {
	opening, _ := personaTurn(t, "callcentre", false)

	for _, want := range []string{"You are Vikram", "call centre", "Hey Ziggy"} {
		if !strings.Contains(opening, want) {
			t.Errorf("the opening instructions are missing %q:\n%s", want, opening)
		}
	}
	for _, unwanted := range []string{"You are Ziggy", "8-bit", "Biscuit"} {
		if strings.Contains(opening, unwanted) {
			t.Errorf("the opening instructions give Vikram Ziggy's world (%q):\n%s", unwanted, opening)
		}
	}
}

func TestVikramIsToldTheSameHouseRulesAsZiggy(t *testing.T) {
	opening, _ := personaTurn(t, "callcentre", false)

	for _, want := range []string{"Your replies are spoken aloud", "You have a memory that lasts between conversations", "America/Halifax"} {
		if !strings.Contains(opening, want) {
			t.Errorf("the opening instructions are missing %q:\n%s", want, opening)
		}
	}
}

func TestVikramsTurnLeavesOutZiggysWorld(t *testing.T) {
	_, turn := personaTurn(t, "callcentre", false)

	for _, want := range []string{"Right now it is", "Timers running", "dad joke"} {
		if !strings.Contains(turn, want) {
			t.Errorf("the turn is missing %q:\n%s", want, turn)
		}
	}
	for _, unwanted := range []string{"wearing", "Until a moment ago", "Biscuit", "lamp", "kitchen lights are off"} {
		if strings.Contains(turn, unwanted) {
			t.Errorf("the turn gives Vikram Ziggy's world (%q):\n%s", unwanted, turn)
		}
	}
}

func TestVikramInQuietHoursKeepsItShortWithoutGettingOutOfZiggysBed(t *testing.T) {
	_, turn := personaTurn(t, "callcentre", true)

	if !strings.Contains(turn, "middle of the night") || !strings.Contains(turn, "extra short") {
		t.Errorf("the turn doesn't say it's the middle of the night and to keep it extra short:\n%s", turn)
	}
	for _, unwanted := range []string{"out of bed", "asleep", "lamp", "Biscuit", "pajamas"} {
		if strings.Contains(turn, unwanted) {
			t.Errorf("the turn gives Vikram Ziggy's world (%q):\n%s", unwanted, turn)
		}
	}
}

func TestVikramAcknowledgesASearchStartedInSilenceInHisOwnWords(t *testing.T) {
	var e events
	fake := newFakeOpenAI(t, searchedAndAnswered("resp_1", "who won last night", "The home team won."))
	a, _ := newAgent(t, fake, withPersona("callcentre"))

	if _, err := spokenTurn(t, a, &e); err != nil {
		t.Fatalf("ConverseSpoken: %v", err)
	}

	e.want(t, "text:Most certainly, one moment please while I check that for you.", "pause", "text: The home team won.")
}
