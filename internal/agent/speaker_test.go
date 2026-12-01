package agent_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jpatters/home-calendar/internal/agent"
)

func converseSpoken(t *testing.T, a *agent.Agent, conv, text string, sp agent.Speaker) {
	t.Helper()
	if _, err := a.ConverseSpoken(context.Background(), conv, text, sp, nil, nil); err != nil {
		t.Fatalf("ConverseSpoken: %v", err)
	}
}

// turnMessage is what Ziggy is told in the developer message just before the
// person's words in a request.
func turnMessage(t *testing.T, req map[string]any) string {
	t.Helper()
	items := inputItems(req)
	if len(items) < 2 || items[len(items)-2]["role"] != "developer" {
		t.Fatalf("request doesn't end with a developer message then the person's words: %s", asJSON(items))
	}
	return contentText(items[len(items)-2]["content"])
}

func TestASpokenTurnSaysWhoTheVoiceSoundsLike(t *testing.T) {
	cases := []struct {
		name    string
		speaker agent.Speaker
		want    string
	}{
		{"named", agent.Speaker{VoiceID: "v2", Name: "Ellie", Heard: 9}, "The person speaking sounds like Ellie (voice v2)."},
		{"unnamed", agent.Speaker{VoiceID: "v3", Heard: 4}, "The person speaking is a voice you've heard 4 times but don't have a name for (voice v3)."},
		{"heard once", agent.Speaker{VoiceID: "v5", Heard: 1}, "The person speaking is a voice you've heard once but don't have a name for (voice v5)."},
		{"unknown", agent.Speaker{}, "You can't tell who is speaking."},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fake := newFakeOpenAI(t, text("resp_1", "ok"))
			a, _ := newAgent(t, fake, nil)

			converseSpoken(t, a, "conv-1", "hi", tc.speaker)

			if got := turnMessage(t, request(t, fake, 0)); !strings.Contains(got, tc.want) {
				t.Errorf("turn message = %q, want it to say %q", got, tc.want)
			}
		})
	}
}

func TestZiggyIsAskedToLearnTheNameOfAVoiceOnlyWhenTheTurnSaysSo(t *testing.T) {
	fake := newFakeOpenAI(t, text("resp_1", "ok"), text("resp_2", "ok"))
	a, _ := newAgent(t, fake, nil)

	converseSpoken(t, a, "conv-1", "hi", agent.Speaker{VoiceID: "v3", Heard: 3, AskName: true})
	converseSpoken(t, a, "conv-2", "hi", agent.Speaker{VoiceID: "v3", Heard: 4})

	asked := turnMessage(t, request(t, fake, 0))
	for _, want := range []string{"name_voice", "v3", "who they are"} {
		if !strings.Contains(asked, want) {
			t.Errorf("turn message = %q, want it to ask Ziggy to learn the name (missing %q)", asked, want)
		}
	}
	if later := turnMessage(t, request(t, fake, 1)); strings.Contains(later, "name_voice") {
		t.Errorf("turn message = %q, want no request to ask the name", later)
	}
}

func TestATypedTurnSaysNothingAboutWhoIsSpeaking(t *testing.T) {
	fake := newFakeOpenAI(t, text("resp_1", "ok"))
	a, _ := newAgent(t, fake, nil)

	converse(t, a, "conv-1", "hi")

	got := turnMessage(t, request(t, fake, 0))
	for _, never := range []string{"speaking", "voice v"} {
		if strings.Contains(got, never) {
			t.Errorf("typed turn message = %q, want nothing about the speaker (found %q)", got, never)
		}
	}
}

// Who is speaking changes from turn to turn, so it is told with the turn and
// the opening instructions stay the same for the prompt cache.
func TestWhoIsSpeakingIsToldWithTheTurnNotTheOpeningInstructions(t *testing.T) {
	fake := newFakeOpenAI(t, text("resp_1", "ok"), text("resp_2", "ok"), text("resp_3", "ok"))
	a, clk := newAgent(t, fake, nil)

	converseSpoken(t, a, "conv-1", "hi", agent.Speaker{VoiceID: "v2", Name: "Ellie", Heard: 9})
	clk.Advance(time.Minute)
	converseSpoken(t, a, "conv-1", "and me?", agent.Speaker{VoiceID: "v3", Heard: 3, AskName: true})
	converse(t, a, "conv-2", "typed")

	reqs := fake.requests()
	opening := asJSON(inputItems(reqs[0])[0])
	for i, req := range reqs {
		if got := asJSON(inputItems(req)[0]); got != opening {
			t.Errorf("request %d opens differently:\n%s\n%s", i, opening, got)
		}
	}
	if strings.Contains(opening, "Ellie") || strings.Contains(opening, "v3") {
		t.Errorf("the opening instructions name a speaker:\n%s", opening)
	}
	if got := turnMessage(t, reqs[1]); !strings.Contains(got, "voice v3") {
		t.Errorf("follow-up turn message = %q, want this turn's speaker", got)
	}
	earlier, later := inputItems(reqs[0]), inputItems(reqs[1])
	if !strings.Contains(asJSON(later[:len(earlier)]), "sounds like Ellie") {
		t.Errorf("follow-up doesn't remember who spoke the earlier turn:\n%s", asJSON(later))
	}
}
