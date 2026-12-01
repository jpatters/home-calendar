package agent_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/jpatters/home-calendar/internal/agent"
)

// The events below are those of a response that streams the way the real one
// does: text, then a function-call item that starts and whose arguments follow,
// then the completed response.

func createdEvent(id string) string {
	return fmt.Sprintf(`{"type":"response.created","sequence_number":0,"response":{"id":%q,"object":"response","created_at":1764200000,"status":"in_progress","model":"gpt-test","output":[]}}`, id)
}

func deltaEvent(item, text string) string {
	return fmt.Sprintf(`{"type":"response.output_text.delta","sequence_number":0,"item_id":%q,"output_index":0,"content_index":0,"delta":%q,"logprobs":[]}`, item, text)
}

func callStartedEvent(c fnCall) string {
	return fmt.Sprintf(`{"type":"response.output_item.added","sequence_number":0,"output_index":1,"item":{"type":"function_call","id":"fc_%s","call_id":%q,"namespace":"__NS__","name":%q,"arguments":"","status":"in_progress"}}`, c.callID, c.callID, c.name)
}

func argumentsEvent(c fnCall) string {
	return fmt.Sprintf(`{"type":"response.function_call_arguments.delta","sequence_number":0,"item_id":"fc_%s","output_index":1,"delta":%q}`, c.callID, c.args)
}

func completedEvent(id string, output ...string) string {
	return fmt.Sprintf(`{"type":"response.completed","sequence_number":0,"response":{"id":%q,"object":"response","created_at":1764200000,"status":"completed","model":"gpt-test","output":[%s]}}`, id, strings.Join(output, ","))
}

func messageItem(id, text string) string {
	return fmt.Sprintf(`{"type":"message","id":"msg_%s","role":"assistant","status":"completed","content":[{"type":"output_text","text":%q,"annotations":[]}]}`, id, text)
}

func callItem(c fnCall) string {
	return fmt.Sprintf(`{"type":"function_call","id":"fc_%s","call_id":%q,"namespace":"__NS__","name":%q,"arguments":%q,"status":"completed"}`, c.callID, c.callID, c.name, c.args)
}

// The model streams a tool call well before its response completes, so what
// was said is let go then, not when the tool runs.
func TestAPauseIsSentAsSoonAsAToolCallStartsStreaming(t *testing.T) {
	var e events
	c := fnCall{"call_1", "get_lights", `{}`}
	turn, release := holdUntilPause(scripted{events: []string{
		createdEvent("resp_1"),
		deltaEvent("msg_1", "Let me check the lights."),
		callStartedEvent(c),
		argumentsEvent(c),
		completedEvent("resp_1", messageItem("1", "Let me check the lights."), callItem(c)),
	}}, 3)
	fake := newFakeOpenAI(t, turn, text("resp_2", "They are on."))
	a, _ := newAgent(t, fake, nil, e.tool("get_lights"))

	_, err := a.ConverseSpoken(context.Background(), "conv-1", "Are the lights on?", agent.Speaker{}, e.text, func() {
		e.pause()
		release()
	})

	if err != nil {
		t.Fatalf("ConverseSpoken: %v", err)
	}
	e.want(t, "text:Let me check the lights.", "pause", "tool:get_lights", "text: They are on.")
}

func TestSeveralToolCallsStartingInOneResponseGetOnePause(t *testing.T) {
	var e events
	c1, c2 := fnCall{"call_1", "get_lights", `{}`}, fnCall{"call_2", "get_tides", `{}`}
	fake := newFakeOpenAI(t,
		scripted{events: []string{
			createdEvent("resp_1"),
			deltaEvent("msg_1", "Let me check."),
			callStartedEvent(c1), argumentsEvent(c1),
			callStartedEvent(c2), argumentsEvent(c2),
			completedEvent("resp_1", messageItem("1", "Let me check."), callItem(c1), callItem(c2)),
		}},
		text("resp_2", "All done."),
	)
	a, _ := newAgent(t, fake, nil, e.tool("get_lights"), e.tool("get_tides"))

	if _, err := spokenTurn(t, a, &e); err != nil {
		t.Fatalf("ConverseSpoken: %v", err)
	}

	e.want(t, "text:Let me check.", "pause", "tool:get_lights", "tool:get_tides", "text: All done.")
}

func TestNoPauseWhenAToolCallStartsStreamingBeforeAnythingWasSaid(t *testing.T) {
	var e events
	c := fnCall{"call_1", "get_lights", `{}`}
	fake := newFakeOpenAI(t,
		scripted{events: []string{
			createdEvent("resp_1"),
			callStartedEvent(c), argumentsEvent(c),
			completedEvent("resp_1", callItem(c)),
		}},
		text("resp_2", "They are on."),
	)
	a, _ := newAgent(t, fake, nil, e.tool("get_lights"))

	if _, err := spokenTurn(t, a, &e); err != nil {
		t.Fatalf("ConverseSpoken: %v", err)
	}

	e.want(t, "tool:get_lights", "text:They are on.")
}

// Text that comes after a tool call started, in the same response, is new text
// that the next tool call pauses after again.
func TestTextAfterAToolCallStartedGetsItsOwnPause(t *testing.T) {
	var e events
	c1, c2 := fnCall{"call_1", "get_lights", `{}`}, fnCall{"call_2", "get_tides", `{}`}
	fake := newFakeOpenAI(t,
		scripted{events: []string{
			createdEvent("resp_1"),
			deltaEvent("msg_1", "Let me check."),
			callStartedEvent(c1), argumentsEvent(c1),
			deltaEvent("msg_2", "And the tides."),
			callStartedEvent(c2), argumentsEvent(c2),
			completedEvent("resp_1", messageItem("1", "Let me check."), callItem(c1), messageItem("2", "And the tides."), callItem(c2)),
		}},
		text("resp_2", "All done."),
	)
	a, _ := newAgent(t, fake, nil, e.tool("get_lights"), e.tool("get_tides"))

	if _, err := spokenTurn(t, a, &e); err != nil {
		t.Fatalf("ConverseSpoken: %v", err)
	}

	e.want(t, "text:Let me check.", "pause", "text: And the tides.", "pause", "tool:get_lights", "tool:get_tides", "text: All done.")
}
