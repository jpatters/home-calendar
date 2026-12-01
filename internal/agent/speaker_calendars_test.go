package agent_test

import (
	"strings"
	"testing"

	"github.com/jpatters/home-calendar/internal/agent"
)

func TestASpokenTurnTellsZiggyWhichCalendarsAreTheSpeakersAndHowToAnswerForMy(t *testing.T) {
	fake := newFakeOpenAI(t, text("resp_1", "ok"))
	a, _ := newAgent(t, fake, nil)

	converseSpoken(t, a, "conv-1", "what is on my day?", agent.Speaker{
		VoiceID: "v2", Name: "Ellie", Heard: 9,
		OwnCalendars: []string{"Ellie", "School"}, OtherCalendars: []string{"Work"}, SharedCalendars: []string{"Family"},
	})

	got := turnMessage(t, request(t, fake, 0))
	for _, want := range []string{
		"The person speaking sounds like Ellie (voice v2).",
		"Ellie's calendars are: Ellie, School.",
		"Calendars that belong to other people: Work.",
		"Calendars that belong to nobody in particular: Family.",
		`When Ellie says "my" day, schedule, week or calendar, answer from Ellie's calendars and from the calendars that belong to nobody, and leave out events that are only on other people's calendars unless they ask for them.`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("turn message = %q, want it to say %q", got, want)
		}
	}
}

func TestTheTurnLeavesOutTheCalendarGroupsThatAreEmpty(t *testing.T) {
	fake := newFakeOpenAI(t, text("resp_1", "ok"))
	a, _ := newAgent(t, fake, nil)

	converseSpoken(t, a, "conv-1", "hi", agent.Speaker{VoiceID: "v2", Name: "Ellie", Heard: 9, OwnCalendars: []string{"Ellie"}})

	got := turnMessage(t, request(t, fake, 0))
	if !strings.Contains(got, "Ellie's calendars are: Ellie.") {
		t.Errorf("turn message = %q, want Ellie's calendars", got)
	}
	for _, never := range []string{"other people:", "nobody in particular"} {
		if strings.Contains(got, never) {
			t.Errorf("turn message = %q, want no %q", got, never)
		}
	}
}

func TestNothingIsSaidAboutCalendarsWhenTheSpeakerHasNone(t *testing.T) {
	cases := map[string]agent.Speaker{
		"unknown speaker":     {},
		"unnamed voice":       {VoiceID: "v3", Heard: 4},
		"named, no calendars": {VoiceID: "v2", Name: "Ellie", Heard: 9, SharedCalendars: []string{"Family"}, OtherCalendars: []string{"Work"}},
	}
	for name, sp := range cases {
		t.Run(name, func(t *testing.T) {
			fake := newFakeOpenAI(t, text("resp_1", "ok"))
			a, _ := newAgent(t, fake, nil)

			converseSpoken(t, a, "conv-1", "hi", sp)

			got := turnMessage(t, request(t, fake, 0))
			for _, never := range []string{"calendars are:", "belong to", `"my"`} {
				if strings.Contains(got, never) {
					t.Errorf("turn message = %q, want nothing about calendars (found %q)", got, never)
				}
			}
		})
	}
}

func TestCalendarLinksNeverChangeTheOpeningInstructions(t *testing.T) {
	fake := newFakeOpenAI(t, text("resp_1", "ok"), text("resp_2", "ok"))
	a, _ := newAgent(t, fake, nil)

	converseSpoken(t, a, "conv-1", "hi", agent.Speaker{VoiceID: "v2", Name: "Ellie", Heard: 9})
	converseSpoken(t, a, "conv-2", "hi", agent.Speaker{
		VoiceID: "v2", Name: "Ellie", Heard: 9,
		OwnCalendars: []string{"Ellie"}, OtherCalendars: []string{"Work"}, SharedCalendars: []string{"Family"},
	})

	reqs := fake.requests()
	without, with := asJSON(inputItems(reqs[0])[0]), asJSON(inputItems(reqs[1])[0])
	if without != with {
		t.Errorf("opening instructions differ with calendar links:\n%s\n%s", without, with)
	}
}
