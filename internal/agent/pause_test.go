package agent_test

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/jpatters/home-calendar/internal/agent"
	"github.com/jpatters/home-calendar/internal/types"
)

// events records, in order, what a turn passed to its caller and when its
// tools ran.
type events struct {
	mu   sync.Mutex
	list []string
}

func (e *events) add(s string) {
	e.mu.Lock()
	e.list = append(e.list, s)
	e.mu.Unlock()
}

func (e *events) text(s string) { e.add("text:" + s) }
func (e *events) pause()        { e.add("pause") }

// tool is a tool that records that it ran.
func (e *events) tool(name string) agent.Tool {
	return whileCalled{&recordingTool{name: name, result: "ok"}, func() { e.add("tool:" + name) }}
}

func (e *events) got() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]string(nil), e.list...)
}

func (e *events) want(t *testing.T, want ...string) {
	t.Helper()
	if got := e.got(); !reflect.DeepEqual(got, want) {
		t.Errorf("events = %q, want %q", got, want)
	}
}

func spokenTurn(t *testing.T, a *agent.Agent, e *events) (string, error) {
	t.Helper()
	return a.ConverseSpoken(context.Background(), "conv-1", "Are the lights on?", agent.Speaker{}, e.text, e.pause)
}

// A speech engine that holds a sentence until the next one starts needs to
// hear that Ziggy has paused, before the slow work that makes him pause.
func TestAPauseComesAfterWhatWasSaidAndBeforeTheToolRuns(t *testing.T) {
	var e events
	fake := newFakeOpenAI(t,
		sayThenCall("resp_1", "Let me check the lights.", fnCall{"call_1", "get_lights", `{}`}),
		text("resp_2", "They are on."),
	)
	a, _ := newAgent(t, fake, nil, e.tool("get_lights"))

	if _, err := spokenTurn(t, a, &e); err != nil {
		t.Fatalf("ConverseSpoken: %v", err)
	}

	e.want(t, "text:Let me check the lights.", "pause", "tool:get_lights", "text: They are on.")
}

func TestNoPauseWhenAToolIsCalledBeforeAnythingWasSaid(t *testing.T) {
	var e events
	fake := newFakeOpenAI(t,
		calls("resp_1", fnCall{"call_1", "get_lights", `{}`}),
		text("resp_2", "They are on."),
	)
	a, _ := newAgent(t, fake, nil, e.tool("get_lights"))

	if _, err := spokenTurn(t, a, &e); err != nil {
		t.Fatalf("ConverseSpoken: %v", err)
	}

	e.want(t, "tool:get_lights", "text:They are on.")
}

func TestOnePausePerStretchOfTextEvenWithSeveralToolsAndRounds(t *testing.T) {
	var e events
	fake := newFakeOpenAI(t,
		sayThenCall("resp_1", "Let me check.", fnCall{"call_1", "get_lights", `{}`}),
		calls("resp_2", fnCall{"call_2", "get_lights", `{}`}, fnCall{"call_3", "get_tides", `{}`}),
		text("resp_3", "All done."),
	)
	a, _ := newAgent(t, fake, nil, e.tool("get_lights"), e.tool("get_tides"))

	if _, err := spokenTurn(t, a, &e); err != nil {
		t.Fatalf("ConverseSpoken: %v", err)
	}

	e.want(t, "text:Let me check.", "pause", "tool:get_lights", "tool:get_lights", "tool:get_tides", "text: All done.")
}

func TestEachStretchOfTextBeforeAToolGetsItsOwnPause(t *testing.T) {
	var e events
	fake := newFakeOpenAI(t,
		sayThenCall("resp_1", "Let me check.", fnCall{"call_1", "get_lights", `{}`}),
		sayThenCall("resp_2", "Now the weather.", fnCall{"call_2", "get_tides", `{}`}),
		text("resp_3", "All done."),
	)
	a, _ := newAgent(t, fake, nil, e.tool("get_lights"), e.tool("get_tides"))

	if _, err := spokenTurn(t, a, &e); err != nil {
		t.Fatalf("ConverseSpoken: %v", err)
	}

	e.want(t, "text:Let me check.", "pause", "tool:get_lights", "text: Now the weather.", "pause", "tool:get_tides", "text: All done.")
}

func TestNoPauseInAReplyWithoutTools(t *testing.T) {
	var e events
	fake := newFakeOpenAI(t, written("resp_1", "It is ", "sunny."))
	a, _ := newAgent(t, fake, nil)

	if _, err := spokenTurn(t, a, &e); err != nil {
		t.Fatalf("ConverseSpoken: %v", err)
	}

	e.want(t, "text:It is ", "text:sunny.")
}

// holdUntilPause makes the model's stream wait, after the event that starts a
// web search, until the caller has been told about the pause. A pause that
// came only after the stream had ended would fail the fake's wait.
func holdUntilPause(s scripted, after int) (scripted, func()) {
	s.holdAfter, s.release = after, make(chan struct{})
	var once sync.Once
	return s, func() { once.Do(func() { close(s.release) }) }
}

func TestASearchAfterZiggySpokeIsFollowedByAPauseAtOnce(t *testing.T) {
	var e events
	turn, release := holdUntilPause(searched("resp_1", "Sure, let me find one.", "white cake recipe", fnCall{"call_1", "show_on_screen", cardArgs}), 3)
	fake := newFakeOpenAI(t, turn, text("resp_2", "It's on the screen."))
	a, _ := newAgent(t, fake, nil, e.tool("show_on_screen"))

	_, err := a.ConverseSpoken(context.Background(), "conv-1", "Find me a white cake recipe", agent.Speaker{}, e.text, func() {
		e.pause()
		release()
	})

	if err != nil {
		t.Fatalf("ConverseSpoken: %v", err)
	}
	e.want(t, "text:Sure, let me find one.", "pause", "tool:show_on_screen", "text: It's on the screen.")
}

func TestASearchStartedInSilenceIsAcknowledgedThenFollowedByAPause(t *testing.T) {
	var e events
	turn, release := holdUntilPause(searched("resp_1", "", "white cake recipe", fnCall{"call_1", "show_on_screen", cardArgs}), 2)
	fake := newFakeOpenAI(t, turn, text("resp_2", "It's on the screen."))
	a, _ := newAgent(t, fake, nil, e.tool("show_on_screen"))

	_, err := a.ConverseSpoken(context.Background(), "conv-1", "Find me a white cake recipe", agent.Speaker{}, e.text, func() {
		e.pause()
		release()
	})

	if err != nil {
		t.Fatalf("ConverseSpoken: %v", err)
	}
	e.want(t, "text:One moment, I'll look that up.", "pause", "tool:show_on_screen", "text: It's on the screen.")
}

// A search is slow work even when no tool follows it.
func TestASearchWithNoToolAfterItStillGetsAPause(t *testing.T) {
	var e events
	fake := newFakeOpenAI(t, searchedAndAnswered("resp_1", "who won last night", "The home team won."))
	a, _ := newAgent(t, fake, nil)

	if _, err := spokenTurn(t, a, &e); err != nil {
		t.Fatalf("ConverseSpoken: %v", err)
	}

	e.want(t, "text:One moment, I'll look that up.", "pause", "text: The home team won.")
}

func TestASecondSearchWithNothingSaidSinceTheLastPauseAddsNoSecondPause(t *testing.T) {
	var e events
	fake := newFakeOpenAI(t,
		searched("resp_1", "Sure.", "first", fnCall{"call_1", "lookup", `{}`}),
		searched("resp_2", "", "second", fnCall{"call_2", "lookup", `{}`}),
		text("resp_3", "Done."),
	)
	a, _ := newAgent(t, fake, nil, e.tool("lookup"))

	if _, err := spokenTurn(t, a, &e); err != nil {
		t.Fatalf("ConverseSpoken: %v", err)
	}

	e.want(t, "text:Sure.", "pause", "tool:lookup", "tool:lookup", "text: Done.")
}

// The pause is only a signal to the caller: the reply, the display's text and
// the history sent back to the model never contain a blank line.
func TestAPauseIsNotPartOfTheReplyTheDisplayOrTheHistory(t *testing.T) {
	var e events
	var mu sync.Mutex
	var states []types.AgentSnapshot
	fake := newFakeOpenAI(t,
		sayThenCall("resp_1", "Let me check the lights.", fnCall{"call_1", "get_lights", `{}`}),
		text("resp_2", "They are on."),
		text("resp_3", "ok"),
	)
	a, _ := newAgent(t, fake, recordStates(&mu, &states), e.tool("get_lights"))

	reply, err := spokenTurn(t, a, &e)
	if err != nil {
		t.Fatalf("ConverseSpoken: %v", err)
	}
	converse(t, a, "conv-1", "Thanks")

	if want := "Let me check the lights. They are on."; reply != want {
		t.Errorf("reply = %q, want %q", reply, want)
	}
	mu.Lock()
	for _, s := range states {
		if strings.Contains(s.Reply, "\n") {
			t.Errorf("state %s shows %q, want no blank line", s.State, s.Reply)
		}
	}
	mu.Unlock()
	third := request(t, fake, 2)
	wantTranscript(t, third,
		"user: Are the lights on?",
		"assistant: Let me check the lights.",
		fmt.Sprintf("call call_1 %s.get_lights {}", toolNamespace(third)),
		`output call_1 "ok"`,
		"assistant: They are on.",
		"user: Thanks",
	)
}

func TestTurnsWithoutAPauseCallbackRunAsBefore(t *testing.T) {
	fake := newFakeOpenAI(t,
		sayThenCall("resp_1", "Let me check.", fnCall{"call_1", "get_lights", `{}`}),
		text("resp_2", "They are on."),
	)
	a, _ := newAgent(t, fake, nil, &recordingTool{name: "get_lights", result: "ok"})

	reply, err := a.Converse(context.Background(), "conv-1", "Lights?", func(string) {}, nil)

	if err != nil || reply != "Let me check. They are on." {
		t.Errorf("reply %q, err %v; want the whole answer", reply, err)
	}
}
