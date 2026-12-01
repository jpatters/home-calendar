package agent_test

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jpatters/home-calendar/internal/agent"
	"github.com/jpatters/home-calendar/internal/types"
)

// searchStart is the event a stream carries as the model starts a web search.
const searchStart = `{"type":"response.web_search_call.in_progress","sequence_number":0,"output_index":0,"item_id":"ws_1"}`

// searchItem is the web_search_call output item for a search for query.
func searchItem(query string) string {
	return fmt.Sprintf(`{"type":"web_search_call","id":"ws_1","status":"completed","action":{"type":"search","query":%q,"queries":[%q]}}`, query, query)
}

// searched is a response that optionally says something, searches the web
// for query, then calls c in the request's tool namespace.
func searched(id, say, query string, c fnCall) scripted {
	var output []string
	events := []string{fmt.Sprintf(`{"type":"response.created","sequence_number":0,"response":{"id":%q,"object":"response","created_at":1764200000,"status":"in_progress","model":"gpt-test","output":[]}}`, id)}
	if say != "" {
		events = append(events, fmt.Sprintf(`{"type":"response.output_text.delta","sequence_number":0,"item_id":"msg_%s","output_index":0,"content_index":0,"delta":%q,"logprobs":[]}`, id, say))
		output = append(output, fmt.Sprintf(`{"type":"message","id":"msg_%s","role":"assistant","status":"completed","content":[{"type":"output_text","text":%q,"annotations":[]}]}`, id, say))
	}
	events = append(events,
		searchStart,
		`{"type":"response.web_search_call.searching","sequence_number":0,"output_index":0,"item_id":"ws_1"}`,
		`{"type":"response.web_search_call.completed","sequence_number":0,"output_index":0,"item_id":"ws_1"}`,
	)
	output = append(output,
		searchItem(query),
		fmt.Sprintf(`{"type":"function_call","id":"fc_%s","call_id":%q,"namespace":"__NS__","name":%q,"arguments":%q,"status":"completed"}`, c.callID, c.callID, c.name, c.args),
	)
	final := fmt.Sprintf(`{"id":%q,"object":"response","created_at":1764200000,"status":"completed","model":"gpt-test","output":[%s]}`, id, strings.Join(output, ","))
	return scripted{events: append(events, fmt.Sprintf(`{"type":"response.completed","sequence_number":0,"response":%s}`, final))}
}

// searchedAndAnswered is a response that searches the web for query and
// then says answer, calling no tool.
func searchedAndAnswered(id, query, answer string) scripted {
	message := fmt.Sprintf(`{"type":"message","id":"msg_%s","role":"assistant","status":"completed","content":[{"type":"output_text","text":%q,"annotations":[]}]}`, id, answer)
	final := fmt.Sprintf(`{"id":%q,"object":"response","created_at":1764200000,"status":"completed","model":"gpt-test","output":[%s,%s]}`, id, searchItem(query), message)
	return scripted{events: []string{
		fmt.Sprintf(`{"type":"response.created","sequence_number":0,"response":{"id":%q,"object":"response","created_at":1764200000,"status":"in_progress","model":"gpt-test","output":[]}}`, id),
		searchStart,
		`{"type":"response.web_search_call.completed","sequence_number":0,"output_index":0,"item_id":"ws_1"}`,
		fmt.Sprintf(`{"type":"response.output_text.delta","sequence_number":0,"item_id":"msg_%s","output_index":1,"content_index":0,"delta":%q,"logprobs":[]}`, id, answer),
		fmt.Sprintf(`{"type":"response.completed","sequence_number":0,"response":%s}`, final),
	}}
}

const cardArgs = `{"title":"White cake","markdown":"## Ingredients\n- flour","source_url":null}`

func TestWebSearchIsOfferedBesideTheToolNamespaceWithTheHouseholdsTimeZone(t *testing.T) {
	fake := newFakeOpenAI(t, text("resp_1", "ok"), text("resp_2", "ok"))
	a, clk := newAgent(t, fake, nil, &recordingTool{name: "alpha"})

	converse(t, a, "conv-1", "hello")
	clk.Advance(time.Minute)
	converse(t, a, "conv-1", "again")

	req := request(t, fake, 0)
	want := []map[string]any{{
		"type":                "web_search",
		"search_context_size": "low",
		"user_location":       map[string]any{"type": "approximate", "timezone": "America/Halifax"},
	}}
	if got := hostedTools(req); !reflect.DeepEqual(got, want) {
		t.Errorf("hosted tools = %s, want %s", asJSON(got), asJSON(want))
	}
	if toolNamespace(req) == "" {
		t.Errorf("tools = %s, want the namespace offered too", asJSON(req["tools"]))
	}
	if first, second := asJSON(req["tools"]), asJSON(request(t, fake, 1)["tools"]); first != second {
		t.Errorf("tools changed between turns, which spoils the prompt cache:\n%s\n%s", first, second)
	}
}

func TestWebSearchIsOfferedWithoutAnyOtherTools(t *testing.T) {
	fake := newFakeOpenAI(t, text("resp_1", "ok"))
	a, _ := newAgent(t, fake, nil)

	converse(t, a, "conv-1", "hello")

	if got := hostedTools(request(t, fake, 0)); len(got) != 1 || got[0]["type"] != "web_search" {
		t.Errorf("hosted tools = %s, want web_search", asJSON(got))
	}
}

// The zone sent is the name of Options.Location when that is an IANA zone.
// Go names time.Local after TZ when TZ holds a zone name, "Local" when TZ is
// unset, and the path itself when TZ is a path to a zone file; only the first
// is a zone OpenAI knows.
func TestWebSearchNamesTheZoneOfTheLocation(t *testing.T) {
	for _, tc := range []struct {
		name string
		loc  *time.Location
		want string
	}{
		{"zone name", halifax(t), "America/Halifax"},
		{"UTC", time.UTC, "UTC"},
		{"Local, TZ unset", time.FixedZone("Local", 0), ""},
		{"path to a zone file", time.FixedZone("/usr/share/zoneinfo/Asia/Tokyo", 0), ""},
		{"unknown name", time.FixedZone("Nowhere/Nothing", 0), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := newFakeOpenAI(t, text("resp_1", "ok"))
			a, _ := newAgent(t, fake, func(o *agent.Options) { o.Location = tc.loc })

			converse(t, a, "conv-1", "hello")

			want := map[string]any{"type": "approximate"}
			if tc.want != "" {
				want["timezone"] = tc.want
			}
			hosted := hostedTools(request(t, fake, 0))
			if len(hosted) != 1 || !reflect.DeepEqual(hosted[0]["user_location"], want) {
				t.Errorf("hosted tools = %s, want user_location %s", asJSON(hosted), asJSON(want))
			}
		})
	}
}

func TestASearchIsCarriedIntoTheNextRoundAndTheReplyIsSpoken(t *testing.T) {
	show := &recordingTool{name: "show_on_screen", result: map[string]bool{"shown": true}}
	fake := newFakeOpenAI(t,
		searched("resp_1", "Sure, let me find one.", "white cake recipe", fnCall{"call_1", "show_on_screen", cardArgs}),
		text("resp_2", "I've put a white cake recipe on the screen."),
	)
	a, _ := newAgent(t, fake, nil, show)

	reply := converse(t, a, "conv-1", "Find me a white cake recipe")

	if reply != "Sure, let me find one. I've put a white cake recipe on the screen." {
		t.Errorf("reply = %q, want the acknowledgement and the spoken line", reply)
	}
	if got := show.calls(); len(got) != 1 || got[0] != cardArgs {
		t.Errorf("show_on_screen calls = %v, want the card", got)
	}
	second := request(t, fake, 1)
	wantTranscript(t, second,
		"user: Find me a white cake recipe",
		"assistant: Sure, let me find one.",
		"web_search_call",
		fmt.Sprintf("call call_1 %s.show_on_screen %s", toolNamespace(second), cardArgs),
		`output call_1 {"shown":true}`,
	)
	for _, item := range inputItems(second) {
		if item["type"] != "web_search_call" {
			continue
		}
		action, _ := item["action"].(map[string]any)
		if action["query"] != "white cake recipe" || item["status"] != "completed" || item["id"] != "ws_1" {
			t.Errorf("search item = %s, want what was searched for, under its id", asJSON(item))
		}
	}
}

func TestASearchShowsZiggyThinkingAboutTheWeb(t *testing.T) {
	var mu sync.Mutex
	var states []types.AgentSnapshot
	fake := newFakeOpenAI(t,
		searched("resp_1", "Okay, looking that up.", "white cake recipe", fnCall{"call_1", "show_on_screen", cardArgs}),
		text("resp_2", "It's on the screen."),
	)
	a, _ := newAgent(t, fake, recordStates(&mu, &states), &recordingTool{name: "show_on_screen", result: "ok"})

	converse(t, a, "conv-1", "Find me a white cake recipe")

	mu.Lock()
	defer mu.Unlock()
	at := func(want string) int {
		for i, s := range states {
			if fmt.Sprintf("%s:%s", s.State, s.Tool) == want {
				return i
			}
		}
		return -1
	}
	talking, web, show := at("talking:"), at("thinking:web_search"), at("thinking:show_on_screen")
	if web < 0 || talking < 0 || web < talking || show < web {
		t.Errorf("states = %v, want thinking about web_search after first talking and before show_on_screen", states)
	}
}

// Searching takes a few seconds, so someone who asked aloud hears that Ziggy
// is on it even when the model searched without saying anything first.
func TestASearchStartedWithoutAWordIsAcknowledgedAtOnce(t *testing.T) {
	var mu sync.Mutex
	var pieces []string
	var saidByThen []string
	show := &recordingTool{name: "show_on_screen", result: map[string]bool{"shown": true}}
	fake := newFakeOpenAI(t,
		searched("resp_1", "", "white cake recipe", fnCall{"call_1", "show_on_screen", cardArgs}),
		text("resp_2", "I've put a white cake recipe on the screen."),
		text("resp_3", "You're welcome."),
	)
	a, _ := newAgent(t, fake, nil, whileCalled{show, func() {
		mu.Lock()
		saidByThen = append([]string(nil), pieces...)
		mu.Unlock()
	}})

	reply, err := a.ConverseSpoken(context.Background(), "conv-1", "Find me a white cake recipe", agent.Speaker{}, func(s string) {
		mu.Lock()
		pieces = append(pieces, s)
		mu.Unlock()
	}, nil)

	if err != nil {
		t.Fatalf("ConverseSpoken: %v", err)
	}
	if len(saidByThen) != 1 || strings.TrimSpace(saidByThen[0]) == "" {
		t.Fatalf("text passed on before the card was shown = %q, want one acknowledgement", saidByThen)
	}
	ack := saidByThen[0]
	if want := ack + " I've put a white cake recipe on the screen."; reply != want || strings.Join(pieces, "") != want {
		t.Errorf("reply %q, text passed on %q; want both %q", reply, strings.Join(pieces, ""), want)
	}

	converse(t, a, "conv-1", "Thanks")
	followUp := request(t, fake, 2)
	wantTranscript(t, followUp,
		"user: Find me a white cake recipe",
		"assistant: "+ack,
		"web_search_call",
		fmt.Sprintf("call call_1 %s.show_on_screen %s", toolNamespace(followUp), cardArgs),
		`output call_1 {"shown":true}`,
		"assistant: I've put a white cake recipe on the screen.",
		"user: Thanks",
	)
}

func TestASearchAfterZiggyHasSpokenAddsNoAcknowledgement(t *testing.T) {
	var said strings.Builder
	fake := newFakeOpenAI(t,
		searched("resp_1", "Sure, let me find one.", "white cake recipe", fnCall{"call_1", "show_on_screen", cardArgs}),
		text("resp_2", "It's on the screen."),
	)
	a, _ := newAgent(t, fake, nil, &recordingTool{name: "show_on_screen", result: "ok"})

	reply, err := a.ConverseSpoken(context.Background(), "conv-1", "Find me a white cake recipe", agent.Speaker{}, func(s string) { said.WriteString(s) }, nil)

	if err != nil {
		t.Fatalf("ConverseSpoken: %v", err)
	}
	if want := "Sure, let me find one. It's on the screen."; reply != want || said.String() != want {
		t.Errorf("reply %q, text passed on %q; want both %q", reply, said.String(), want)
	}
}

func TestInstructionsMentionWebSearch(t *testing.T) {
	fake := newFakeOpenAI(t, text("resp_1", "ok"))
	a, _ := newAgent(t, fake, nil)

	converse(t, a, "conv-1", "hello")

	if instructions := told(request(t, fake, 0)); !strings.Contains(instructions, "web_search") {
		t.Errorf("instructions don't mention web_search:\n%s", instructions)
	}
}

func TestInstructionsPutLongAnswersOnTheScreenOnlyWhenItIsThere(t *testing.T) {
	for _, tc := range []struct {
		tools []agent.Tool
		want  bool
	}{
		{nil, false},
		{[]agent.Tool{&recordingTool{name: "show_on_screen"}, &recordingTool{name: "close_screen"}}, true},
	} {
		fake := newFakeOpenAI(t, text("resp_1", "ok"))
		a, _ := newAgent(t, fake, nil, tc.tools...)

		converse(t, a, "conv-1", "hello")

		instructions := told(request(t, fake, 0))
		for _, name := range []string{"show_on_screen", "close_screen"} {
			if got := strings.Contains(instructions, name); got != tc.want {
				t.Errorf("with %d tools, mentions %s = %v, want %v", len(tc.tools), name, got, tc.want)
			}
		}
	}
}

// A search in a later round is still acknowledged when nothing has been said
// yet, before the search's results arrive.
func TestASearchAfterASilentToolCallIsAcknowledgedFirst(t *testing.T) {
	var said []string
	fake := newFakeOpenAI(t,
		calls("resp_1", fnCall{"call_0", "lookup", `{}`}),
		searched("resp_2", "", "white cake recipe", fnCall{"call_1", "show_on_screen", cardArgs}),
		text("resp_3", "I've put a white cake recipe on the screen."),
	)
	a, _ := newAgent(t, fake, nil, &recordingTool{name: "lookup", result: "x"}, &recordingTool{name: "show_on_screen", result: map[string]bool{"shown": true}})

	reply, err := a.ConverseSpoken(context.Background(), "conv-1", "Find me a white cake recipe", agent.Speaker{}, func(s string) { said = append(said, s) }, nil)

	if err != nil {
		t.Fatalf("ConverseSpoken: %v", err)
	}
	if len(said) != 2 || strings.TrimSpace(said[0]) == "" {
		t.Fatalf("text passed on = %q, want an acknowledgement then the reply", said)
	}
	ack := said[0]
	if want := ack + " I've put a white cake recipe on the screen."; reply != want {
		t.Errorf("reply = %q, want %q", reply, want)
	}
	third := request(t, fake, 2)
	ns := toolNamespace(third)
	wantTranscript(t, third,
		"user: Find me a white cake recipe",
		fmt.Sprintf("call call_0 %s.lookup {}", ns),
		`output call_0 "x"`,
		"assistant: "+ack,
		"web_search_call",
		fmt.Sprintf("call call_1 %s.show_on_screen %s", ns, cardArgs),
		`output call_1 {"shown":true}`,
	)
}

func TestASearchAfterZiggySpokeInAnEarlierRoundAddsNoAcknowledgement(t *testing.T) {
	var said strings.Builder
	fake := newFakeOpenAI(t,
		sayThenCall("resp_1", "Let me check.", fnCall{"call_0", "lookup", `{}`}),
		searched("resp_2", "", "white cake recipe", fnCall{"call_1", "show_on_screen", cardArgs}),
		text("resp_3", "It's on the screen."),
	)
	a, _ := newAgent(t, fake, nil, &recordingTool{name: "lookup", result: "x"}, &recordingTool{name: "show_on_screen", result: map[string]bool{"shown": true}})

	reply, err := a.ConverseSpoken(context.Background(), "conv-1", "Find me a white cake recipe", agent.Speaker{}, func(s string) { said.WriteString(s) }, nil)

	if err != nil {
		t.Fatalf("ConverseSpoken: %v", err)
	}
	if want := "Let me check. It's on the screen."; reply != want || said.String() != want {
		t.Errorf("reply %q, text passed on %q; want both %q", reply, said.String(), want)
	}
	third := request(t, fake, 2)
	ns := toolNamespace(third)
	wantTranscript(t, third,
		"user: Find me a white cake recipe",
		"assistant: Let me check.",
		fmt.Sprintf("call call_0 %s.lookup {}", ns),
		`output call_0 "x"`,
		"web_search_call",
		fmt.Sprintf("call call_1 %s.show_on_screen %s", ns, cardArgs),
		`output call_1 {"shown":true}`,
	)
}

func TestAFollowUpToASearchedAnswerResendsTheSearchTurn(t *testing.T) {
	fake := newFakeOpenAI(t,
		searchedAndAnswered("resp_1", "bakery hours", "The bakery is open until six."),
		text("resp_2", "You're welcome."),
	)
	a, _ := newAgent(t, fake, nil)

	reply := converse(t, a, "conv-1", "When does the bakery close?")
	converse(t, a, "conv-1", "Thanks")

	ack := strings.TrimSuffix(reply, " The bakery is open until six.")
	if ack == reply || ack == "" {
		t.Fatalf("reply = %q, want an acknowledgement then the answer", reply)
	}
	wantTranscript(t, request(t, fake, 1),
		"user: When does the bakery close?",
		"assistant: "+ack,
		"web_search_call",
		"assistant: The bakery is open until six.",
		"user: Thanks",
	)
}

// streamedOnly answers like Sign in with ChatGPT does once web_search is
// offered: each output item arrives in its own output_item.done event, and
// response.completed lists none of them.
func streamedOnly(id, say string, items ...string) scripted {
	events := []string{fmt.Sprintf(`{"type":"response.created","sequence_number":0,"response":{"id":%q,"object":"response","created_at":1764200000,"status":"in_progress","model":"gpt-test","output":[]}}`, id)}
	if say != "" {
		msg := fmt.Sprintf(`{"type":"message","id":"msg_%s","role":"assistant","status":"completed","content":[{"type":"output_text","text":%q,"annotations":[]}]}`, id, say)
		events = append(events,
			fmt.Sprintf(`{"type":"response.output_text.delta","sequence_number":0,"item_id":"msg_%s","output_index":0,"content_index":0,"delta":%q,"logprobs":[]}`, id, say),
			fmt.Sprintf(`{"type":"response.output_item.done","sequence_number":0,"output_index":0,"item":%s}`, msg),
		)
	}
	for i, item := range items {
		if strings.Contains(item, `"web_search_call"`) {
			events = append(events, searchStart)
		}
		events = append(events, fmt.Sprintf(`{"type":"response.output_item.done","sequence_number":0,"output_index":%d,"item":%s}`, i+1, item))
	}
	return scripted{events: append(events, fmt.Sprintf(`{"type":"response.completed","sequence_number":0,"response":{"id":%q,"object":"response","created_at":1764200000,"status":"completed","model":"gpt-test","output":[]}}`, id))}
}

func fnCallItem(c fnCall) string {
	return fmt.Sprintf(`{"type":"function_call","id":"fc_%s","call_id":%q,"namespace":"__NS__","name":%q,"arguments":%q,"status":"completed"}`, c.callID, c.callID, c.name, c.args)
}

// With web_search offered, the final response.completed event from Sign in
// with ChatGPT lists no output (seen live 2026-11-29), so the turn has to be
// built from the items as they stream.
func TestASearchedCardIsShownWhenTheFinalResponseListsNothing(t *testing.T) {
	show := &recordingTool{name: "show_on_screen", result: map[string]bool{"shown": true}}
	call := fnCall{"call_1", "show_on_screen", cardArgs}
	fake := newFakeOpenAI(t,
		streamedOnly("resp_1", "Sure, let me find one.", searchItem("white cake recipe"), fnCallItem(call)),
		streamedOnly("resp_2", "I've put a white cake recipe on the screen."),
	)
	a, _ := newAgent(t, fake, nil, show)

	reply := converse(t, a, "conv-1", "Find me a white cake recipe")

	if reply != "Sure, let me find one. I've put a white cake recipe on the screen." {
		t.Errorf("reply = %q, want the acknowledgement and the spoken line", reply)
	}
	if got := show.calls(); len(got) != 1 || got[0] != cardArgs {
		t.Errorf("show_on_screen calls = %v, want the card", got)
	}
	second := request(t, fake, 1)
	wantTranscript(t, second,
		"user: Find me a white cake recipe",
		"assistant: Sure, let me find one.",
		"web_search_call",
		fmt.Sprintf("call call_1 %s.show_on_screen %s", toolNamespace(second), cardArgs),
		`output call_1 {"shown":true}`,
	)
}

func TestAToolCalledWithoutASearchRunsWhenTheFinalResponseListsNothing(t *testing.T) {
	pool := &recordingTool{name: "get_pool", result: map[string]int{"temperature": 84}}
	fake := newFakeOpenAI(t,
		streamedOnly("resp_1", "", fnCallItem(fnCall{"call_1", "get_pool", "{}"})),
		streamedOnly("resp_2", "The pool is 84 degrees."),
	)
	a, _ := newAgent(t, fake, nil, pool)

	reply := converse(t, a, "conv-1", "How warm is the pool?")

	if reply != "The pool is 84 degrees." || len(pool.calls()) != 1 {
		t.Errorf("reply = %q, get_pool calls = %v; want the pool looked up and answered", reply, pool.calls())
	}
}
