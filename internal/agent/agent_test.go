package agent_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jpatters/home-calendar/internal/agent"
	"github.com/jpatters/home-calendar/internal/memories"
	"github.com/jpatters/home-calendar/internal/types"
)

const usageLimitReply = "I've hit the ChatGPT plan's usage limit for now."

// fakeOpenAI emulates POST /responses as a server-sent event stream. Each
// request gets the next scripted reply; once the script runs out the last
// reply repeats.
type fakeOpenAI struct {
	t      *testing.T
	srv    *httptest.Server
	mu     sync.Mutex
	reqs   []map[string]any
	auths  []string
	script []scripted
}

type scripted struct {
	// status and body answer with a plain JSON error instead of a stream.
	status int
	body   string
	hang   bool
	// response is the final response object, streamed as
	// response.created, text deltas, then response.completed.
	response string
	// events, when set, are streamed verbatim (each a JSON event) instead.
	events []string
	// holdAfter, when set, pauses the stream after that many events
	// (response.created included) until release is closed.
	holdAfter int
	release   chan struct{}
}

func newFakeOpenAI(t *testing.T, script ...scripted) *fakeOpenAI {
	t.Helper()
	f := &fakeOpenAI{t: t, script: script}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	return f
}

// toolNamespace is the name of the namespace the request groups its tools
// under, so scripted function calls can name it like a real model would.
func toolNamespace(body map[string]any) string {
	tools, _ := body["tools"].([]any)
	for _, raw := range tools {
		if tool, _ := raw.(map[string]any); tool["type"] == "namespace" {
			return fmt.Sprint(tool["name"])
		}
	}
	return ""
}

func (f *fakeOpenAI) serve(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost || !strings.HasSuffix(r.URL.Path, "/responses") {
		http.NotFound(w, r)
		return
	}
	raw, _ := io.ReadAll(r.Body)
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		f.t.Errorf("request is not JSON: %v: %s", err, raw)
	}
	if strings.Contains(string(raw), `"prompt_cache_breakpoint"`) {
		// As the live API answers for gpt-6.1-terra.
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"error":{"code":"invalid_parameter","message":"prompt_cache_breakpoint is not supported on this model","param":"prompt_cache_breakpoint","type":"invalid_request_error"}}`)
		return
	}
	f.mu.Lock()
	f.reqs = append(f.reqs, body)
	f.auths = append(f.auths, r.Header.Get("Authorization"))
	n := len(f.reqs)
	var s scripted
	if len(f.script) > 0 {
		s = f.script[min(n, len(f.script))-1]
	}
	f.mu.Unlock()
	if s.hang {
		<-r.Context().Done()
		return
	}
	if s.status != 0 {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(s.status)
		io.WriteString(w, s.body)
		return
	}
	events := s.events
	if events == nil {
		events = streamOf(s.response)
	}
	w.Header().Set("Content-Type", "text/event-stream")
	ns := toolNamespace(body)
	for i, ev := range events {
		ev = strings.ReplaceAll(ev, "__NS__", ns)
		ev = strings.Replace(ev, `"sequence_number":0`, fmt.Sprintf(`"sequence_number":%d`, i), 1)
		var probe struct {
			Type string `json:"type"`
		}
		json.Unmarshal([]byte(ev), &probe)
		fmt.Fprintf(w, "event: %s\ndata: %s\n\n", probe.Type, ev)
		if fl, ok := w.(http.Flusher); ok {
			fl.Flush()
		}
		if s.holdAfter > 0 && i+1 == s.holdAfter {
			select {
			case <-s.release:
			case <-r.Context().Done():
				return
			case <-time.After(2 * time.Second):
				f.t.Errorf("the stream was held after %d events and nothing released it", s.holdAfter)
			}
		}
	}
}

// streamOf turns a final response object into the events a real stream
// carries: created, one delta per output text, completed.
func streamOf(response string) []string {
	var resp struct {
		ID     string `json:"id"`
		Output []struct {
			Type    string `json:"type"`
			ID      string `json:"id"`
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"output"`
	}
	if err := json.Unmarshal([]byte(response), &resp); err != nil {
		panic(fmt.Sprintf("bad scripted response %s: %v", response, err))
	}
	created := fmt.Sprintf(`{"type":"response.created","sequence_number":0,"response":{"id":%q,"object":"response","created_at":1764200000,"status":"in_progress","model":"gpt-test","output":[]}}`, resp.ID)
	events := []string{created}
	for i, item := range resp.Output {
		if item.Type != "message" {
			continue
		}
		for _, c := range item.Content {
			events = append(events, fmt.Sprintf(`{"type":"response.output_text.delta","sequence_number":0,"item_id":%q,"output_index":%d,"content_index":0,"delta":%q,"logprobs":[]}`, item.ID, i, c.Text))
		}
	}
	return append(events, fmt.Sprintf(`{"type":"response.completed","sequence_number":0,"response":%s}`, response))
}

func (f *fakeOpenAI) requests() []map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]map[string]any(nil), f.reqs...)
}

func (f *fakeOpenAI) authorizations() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.auths...)
}

// text is a completed response with a reasoning item (carrying encrypted
// content) and a spoken reply.
func text(id, reply string) scripted {
	return scripted{response: fmt.Sprintf(`{"id":%q,"object":"response","created_at":1764200000,"status":"completed","model":"gpt-test","output":[{"type":"reasoning","id":"rs_%s","summary":[],"encrypted_content":"enc_%s"},{"type":"message","id":"msg_%s","role":"assistant","status":"completed","content":[{"type":"output_text","text":%q,"annotations":[]}]}]}`, id, id, id, id, reply)}
}

// written is a response whose reply arrives as several text deltas.
func written(id string, pieces ...string) scripted {
	reply := strings.Join(pieces, "")
	events := []string{fmt.Sprintf(`{"type":"response.created","sequence_number":0,"response":{"id":%q,"object":"response","created_at":1764200000,"status":"in_progress","model":"gpt-test","output":[]}}`, id)}
	for _, p := range pieces {
		events = append(events, fmt.Sprintf(`{"type":"response.output_text.delta","sequence_number":0,"item_id":"msg_%s","output_index":0,"content_index":0,"delta":%q,"logprobs":[]}`, id, p))
	}
	final := fmt.Sprintf(`{"id":%q,"object":"response","created_at":1764200000,"status":"completed","model":"gpt-test","output":[{"type":"message","id":"msg_%s","role":"assistant","status":"completed","content":[{"type":"output_text","text":%q,"annotations":[]}]}]}`, id, id, reply)
	return scripted{events: append(events, fmt.Sprintf(`{"type":"response.completed","sequence_number":0,"response":%s}`, final))}
}

// sayThenCall is a completed response that says something and then calls a
// tool in the request's tool namespace.
func sayThenCall(id, say string, c fnCall) scripted {
	return scripted{response: fmt.Sprintf(`{"id":%q,"object":"response","created_at":1764200000,"status":"completed","model":"gpt-test","output":[{"type":"message","id":"msg_%s","role":"assistant","status":"completed","content":[{"type":"output_text","text":%q,"annotations":[]}]},{"type":"function_call","id":"fc_%s","call_id":%q,"namespace":"__NS__","name":%q,"arguments":%q,"status":"completed"}]}`, id, id, say, c.callID, c.callID, c.name, c.args)}
}

type fnCall struct{ callID, name, args string }

// calls is a completed response whose output is function calls in the
// request's tool namespace.
func calls(id string, cs ...fnCall) scripted {
	items := []string{fmt.Sprintf(`{"type":"reasoning","id":"rs_%s","summary":[],"encrypted_content":"enc_%s"}`, id, id)}
	for _, c := range cs {
		items = append(items, fmt.Sprintf(`{"type":"function_call","id":"fc_%s","call_id":%q,"namespace":"__NS__","name":%q,"arguments":%q,"status":"completed"}`, c.callID, c.callID, c.name, c.args))
	}
	return scripted{response: fmt.Sprintf(`{"id":%q,"object":"response","created_at":1764200000,"status":"completed","model":"gpt-test","output":[%s]}`, id, strings.Join(items, ","))}
}

// failed streams a response that starts and then fails with code.
func failed(id, code string) scripted {
	return scripted{events: []string{
		fmt.Sprintf(`{"type":"response.created","sequence_number":0,"response":{"id":%q,"object":"response","created_at":1764200000,"status":"in_progress","model":"gpt-test","output":[]}}`, id),
		fmt.Sprintf(`{"type":"response.output_text.delta","sequence_number":0,"item_id":"msg_%s","output_index":0,"content_index":0,"delta":"Let me","logprobs":[]}`, id),
		fmt.Sprintf(`{"type":"response.failed","sequence_number":0,"response":{"id":%q,"object":"response","created_at":1764200000,"status":"failed","model":"gpt-test","output":[],"error":{"code":%q,"message":"upstream detail"}}}`, id, code),
	}}
}

// recordingTool is a real tool that remembers the arguments it was called
// with and answers with a fixed result or error.
type recordingTool struct {
	name   string
	result any
	err    error
	mu     sync.Mutex
	args   []string
}

func (r *recordingTool) Name() string        { return r.name }
func (r *recordingTool) Description() string { return "Test tool " + r.name }
func (r *recordingTool) Schema() map[string]any {
	return map[string]any{
		"type":                 "object",
		"properties":           map[string]any{"x": map[string]any{"type": "integer"}},
		"required":             []string{"x"},
		"additionalProperties": false,
	}
}
func (r *recordingTool) Call(ctx context.Context, args json.RawMessage) (any, error) {
	r.mu.Lock()
	r.args = append(r.args, string(args))
	r.mu.Unlock()
	return r.result, r.err
}

// whileCalled is a tool that runs during each time it is called.
type whileCalled struct {
	*recordingTool
	during func()
}

func (w whileCalled) Call(ctx context.Context, args json.RawMessage) (any, error) {
	w.during()
	return w.recordingTool.Call(ctx, args)
}

func (r *recordingTool) calls() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.args...)
}

type clock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}
func (c *clock) Advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	c.mu.Unlock()
}

func halifax(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("America/Halifax")
	if err != nil {
		t.Skipf("tzdata unavailable: %v", err)
	}
	return loc
}

func testConfig() types.Config {
	c := types.DefaultConfig()
	c.Agent.Enabled = true
	c.Agent.Model = "gpt-test"
	c.Agent.Effort = "medium"
	c.Calendars = []types.Calendar{
		{ID: "1", Name: "Family", URL: "https://calendar.google.com/calendar/ical/fam%40group.calendar.google.com/private-abc/basic.ics"},
		{ID: "2", Name: "Hockey Practice", URL: "https://example.com/hockey.ics"},
	}
	return c
}

func staticToken(tok string) func(context.Context) (string, error) {
	return func(context.Context) (string, error) { return tok, nil }
}

// newAgent builds a ready agent talking to fake with a fixed clock at
// 2026-11-26 22:30 in Halifax (02:30 UTC on the 27th).
func newAgent(t *testing.T, fake *fakeOpenAI, edit func(*agent.Options), tools ...agent.Tool) (*agent.Agent, *clock) {
	t.Helper()
	clk := &clock{now: time.Date(2026, 11, 27, 2, 30, 0, 0, time.UTC)}
	opts := agent.Options{
		Token:            staticToken("sk-test"),
		Ready:            true,
		BaseURL:          fake.srv.URL,
		Config:           testConfig,
		Tools:            agent.NewRegistry(tools...),
		CalendarWritable: true,
		Now:              clk.Now,
		Location:         halifax(t),
	}
	if edit != nil {
		edit(&opts)
	}
	return agent.New(opts), clk
}

func converse(t *testing.T, a *agent.Agent, conv, text string) string {
	t.Helper()
	reply, err := a.Converse(context.Background(), conv, text, nil, nil)
	if err != nil {
		t.Fatalf("Converse: %v", err)
	}
	return reply
}

func inputItems(req map[string]any) []map[string]any {
	var out []map[string]any
	items, _ := req["input"].([]any)
	for _, it := range items {
		m, _ := it.(map[string]any)
		out = append(out, m)
	}
	return out
}

func contentText(c any) string {
	switch v := c.(type) {
	case string:
		return v
	case []any:
		var parts []string
		for _, p := range v {
			m, _ := p.(map[string]any)
			parts = append(parts, fmt.Sprint(m["text"]))
		}
		return strings.Join(parts, "")
	}
	return fmt.Sprint(c)
}

// transcript renders a request's input items, other than what Ziggy is told
// in developer messages, as readable lines: "user: ...", "assistant: ...",
// "call <id> <namespace>.<name> <args>", "output <id> <output>", or "<type>"
// for anything else.
func transcript(req map[string]any) []string {
	var out []string
	for _, m := range inputItems(req) {
		switch {
		case m["role"] == "developer":
		case m["type"] == "function_call":
			out = append(out, fmt.Sprintf("call %v %v.%v %v", m["call_id"], m["namespace"], m["name"], m["arguments"]))
		case m["type"] == "function_call_output":
			out = append(out, fmt.Sprintf("output %v %v", m["call_id"], contentText(m["output"])))
		case m["role"] != nil && (m["type"] == nil || m["type"] == "message"):
			out = append(out, fmt.Sprintf("%v: %s", m["role"], contentText(m["content"])))
		default:
			out = append(out, fmt.Sprint(m["type"]))
		}
	}
	return out
}

// told returns everything a request tells Ziggy in developer messages.
func told(req map[string]any) string {
	var parts []string
	for _, m := range inputItems(req) {
		if m["role"] == "developer" {
			parts = append(parts, contentText(m["content"]))
		}
	}
	return strings.Join(parts, "\n")
}

// functionOutputs returns call_id -> output for every function_call_output
// item in a request's input.
func functionOutputs(t *testing.T, req map[string]any) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, m := range inputItems(req) {
		if m["type"] == "function_call_output" {
			out[fmt.Sprint(m["call_id"])] = contentText(m["output"])
		}
	}
	return out
}

// offeredTools returns every function tool in a request, including those
// grouped in namespaces, leaving out hosted tools such as web_search.
func offeredTools(req map[string]any) []map[string]any {
	var out []map[string]any
	tools, _ := req["tools"].([]any)
	for _, raw := range tools {
		tool, _ := raw.(map[string]any)
		switch tool["type"] {
		case "namespace":
			inner, _ := tool["tools"].([]any)
			for _, r := range inner {
				m, _ := r.(map[string]any)
				out = append(out, m)
			}
		case "function":
			out = append(out, tool)
		}
	}
	return out
}

// hostedTools returns a request's top-level tools that OpenAI runs itself.
func hostedTools(req map[string]any) []map[string]any {
	var out []map[string]any
	tools, _ := req["tools"].([]any)
	for _, raw := range tools {
		tool, _ := raw.(map[string]any)
		if tool["type"] != "namespace" && tool["type"] != "function" {
			out = append(out, tool)
		}
	}
	return out
}

func toolNames(req map[string]any) []string {
	var names []string
	for _, tool := range offeredTools(req) {
		names = append(names, fmt.Sprint(tool["name"]))
	}
	sort.Strings(names)
	return names
}

func asJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// request returns the i-th request the fake received, failing the test when
// there were not that many.
func request(t *testing.T, f *fakeOpenAI, i int) map[string]any {
	t.Helper()
	reqs := f.requests()
	if len(reqs) <= i {
		t.Fatalf("model received %d requests, want at least %d", len(reqs), i+1)
	}
	return reqs[i]
}

func wantTranscript(t *testing.T, req map[string]any, want ...string) {
	t.Helper()
	if got := transcript(req); !reflect.DeepEqual(got, want) {
		t.Errorf("input =\n  %s\nwant\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
}

func TestConverseReturnsStreamedModelTextAnswer(t *testing.T) {
	fake := newFakeOpenAI(t, text("resp_1", "It is sunny today."))
	a, _ := newAgent(t, fake, nil)

	reply := converse(t, a, "conv-1", "What's the weather?")

	if reply != "It is sunny today." {
		t.Errorf("reply = %q, want the model's text", reply)
	}
	if n := len(fake.requests()); n != 1 {
		t.Fatalf("requests = %d, want 1", n)
	}
	wantTranscript(t, request(t, fake, 0), "user: What's the weather?")
}

// Sign in with ChatGPT accepts only store:false + stream:true requests
// without previous_response_id or system-role items, so every request uses
// that shape whichever credential is in use.
func TestEveryRequestIsStreamedUnstoredAndSelfContained(t *testing.T) {
	fake := newFakeOpenAI(t,
		calls("resp_1", fnCall{"call_1", "lookup", `{"x":1}`}),
		text("resp_2", "Here."),
		text("resp_3", "Again."),
	)
	a, _ := newAgent(t, fake, nil, &recordingTool{name: "lookup", result: "x"})

	converse(t, a, "conv-1", "first")
	converse(t, a, "conv-1", "second")

	reqs := fake.requests()
	if len(reqs) != 3 {
		t.Fatalf("requests = %d, want 3", len(reqs))
	}
	for i, req := range reqs {
		if req["store"] != false {
			t.Errorf("request %d store = %v, want false", i, req["store"])
		}
		if req["stream"] != true {
			t.Errorf("request %d stream = %v, want true", i, req["stream"])
		}
		if v, ok := req["previous_response_id"]; ok {
			t.Errorf("request %d sent previous_response_id %v", i, v)
		}
		if s := told(req); !strings.Contains(s, "Ziggy") {
			t.Errorf("request %d tells Ziggy %q, want Ziggy's instructions", i, s)
		}
		for _, item := range inputItems(req) {
			if item["role"] == "system" {
				t.Errorf("request %d has a system-role input item %v", i, item)
			}
		}
	}
}

func TestConverseOffersRegisteredToolsAsStrictFunctionsInANamespace(t *testing.T) {
	fake := newFakeOpenAI(t, text("resp_1", "ok"))
	a, _ := newAgent(t, fake, nil, &recordingTool{name: "alpha"}, &recordingTool{name: "beta"})

	converse(t, a, "conv-1", "hello")

	req := request(t, fake, 0)
	tools, _ := req["tools"].([]any)
	var namespaces []map[string]any
	for _, raw := range tools {
		if tool, _ := raw.(map[string]any); tool["type"] == "namespace" {
			namespaces = append(namespaces, tool)
		}
	}
	if len(namespaces) != 1 || len(tools) != len(namespaces)+len(hostedTools(req)) {
		t.Fatalf("tools = %s, want one namespace grouping the functions, beside only hosted tools", asJSON(tools))
	}
	ns := namespaces[0]
	if strings.TrimSpace(fmt.Sprint(ns["name"])) == "" || strings.TrimSpace(fmt.Sprint(ns["description"])) == "" {
		t.Errorf("tool group = %s, want a named, described namespace", asJSON(ns))
	}
	for _, tool := range offeredTools(req) {
		if tool["type"] != "function" || tool["strict"] != true {
			t.Errorf("tool %v is not a strict function", tool)
		}
		params, _ := tool["parameters"].(map[string]any)
		if params["additionalProperties"] != false {
			t.Errorf("tool %v parameters lost the schema", tool["name"])
		}
	}
	if got := toolNames(req); !reflect.DeepEqual(got, []string{"alpha", "beta"}) {
		t.Errorf("tools = %v, want alpha and beta", got)
	}
}

func TestConverseRunsRequestedToolAndResendsTheTurnWithItsOutput(t *testing.T) {
	tool := &recordingTool{name: "lookup", result: map[string]any{"answer": "forty-two"}}
	fake := newFakeOpenAI(t,
		calls("resp_1", fnCall{"call_1", "lookup", `{"x":7}`}),
		text("resp_2", "The answer is forty-two."),
	)
	a, _ := newAgent(t, fake, nil, tool)

	reply := converse(t, a, "conv-1", "What's the answer?")

	if reply != "The answer is forty-two." {
		t.Errorf("reply = %q, want the final text", reply)
	}
	if got := tool.calls(); len(got) != 1 || got[0] != `{"x":7}` {
		t.Errorf("tool calls = %v, want one call with {\"x\":7}", got)
	}
	followUp := request(t, fake, 1)
	ns := toolNamespace(followUp)
	wantTranscript(t, followUp,
		"user: What's the answer?",
		fmt.Sprintf(`call call_1 %s.lookup {"x":7}`, ns),
		`output call_1 {"answer":"forty-two"}`,
	)
}

func TestConverseRunsEveryToolCallInOneResponse(t *testing.T) {
	first := &recordingTool{name: "first", result: "one"}
	second := &recordingTool{name: "second", result: "two"}
	fake := newFakeOpenAI(t,
		calls("resp_1", fnCall{"call_a", "first", `{"x":1}`}, fnCall{"call_b", "second", `{"x":2}`}),
		text("resp_2", "Done."),
	)
	a, _ := newAgent(t, fake, nil, first, second)

	converse(t, a, "conv-1", "do both")

	if len(first.calls()) != 1 || len(second.calls()) != 1 {
		t.Errorf("calls: first=%v second=%v, want one each", first.calls(), second.calls())
	}
	out := functionOutputs(t, request(t, fake, 1))
	if !strings.Contains(out["call_a"], "one") || !strings.Contains(out["call_b"], "two") {
		t.Errorf("function outputs = %v, want both results", out)
	}
}

func TestConverseReportsToolErrorToModelAndContinues(t *testing.T) {
	tool := &recordingTool{name: "flaky", err: errors.New("the hot tub did not answer")}
	fake := newFakeOpenAI(t,
		calls("resp_1", fnCall{"call_1", "flaky", `{"x":1}`}),
		text("resp_2", "Sorry, the hot tub isn't responding."),
	)
	a, _ := newAgent(t, fake, nil, tool)

	reply := converse(t, a, "conv-1", "hot tub?")

	if reply != "Sorry, the hot tub isn't responding." {
		t.Errorf("reply = %q, want the model's follow-up", reply)
	}
	out := functionOutputs(t, request(t, fake, 1))
	if !strings.Contains(out["call_1"], "the hot tub did not answer") {
		t.Errorf("function outputs = %v, want the tool's error message", out)
	}
}

func TestConverseReportsUnknownToolToModelAndContinues(t *testing.T) {
	fake := newFakeOpenAI(t,
		calls("resp_1", fnCall{"call_1", "teleport", `{}`}),
		text("resp_2", "I can't do that."),
	)
	a, _ := newAgent(t, fake, nil, &recordingTool{name: "lookup"})

	reply := converse(t, a, "conv-1", "teleport me")

	if reply != "I can't do that." {
		t.Errorf("reply = %q, want the model's follow-up", reply)
	}
	out := functionOutputs(t, request(t, fake, 1))
	if !strings.Contains(out["call_1"], "teleport") {
		t.Errorf("function outputs = %v, want an error naming the unknown tool", out)
	}
}

func TestConverseGivesUpAfterSixRounds(t *testing.T) {
	tool := &recordingTool{name: "loop", result: "again"}
	fake := newFakeOpenAI(t, calls("resp_n", fnCall{"call_1", "loop", `{"x":1}`}))
	a, _ := newAgent(t, fake, nil, tool)

	reply, err := a.Converse(context.Background(), "conv-1", "spin", nil, nil)

	if n := len(fake.requests()); n != 6 {
		t.Errorf("model requests = %d, want 6", n)
	}
	if err == nil {
		t.Errorf("err = nil, want an error reporting the abandoned turn")
	}
	if strings.TrimSpace(reply) == "" {
		t.Errorf("reply is empty, want a spoken fallback")
	}
}

// A failed turn may end in function calls that never got outputs, so the
// whole conversation is dropped and the next turn starts from nothing.
func TestConverseStartsFreshAfterAFailedTurn(t *testing.T) {
	loop := calls("resp_loop", fnCall{"call_1", "loop", `{"x":1}`})
	cases := []struct {
		name   string
		script []scripted
		// index of the first request after the failed turn
		next    int
		timeout time.Duration
	}{
		{"round cap", []scripted{text("resp_ok", "Hi."), loop, loop, loop, loop, loop, loop, text("resp_next", "Hi.")}, 7, 0},
		{"timeout mid-loop", []scripted{text("resp_ok", "Hi."), loop, {hang: true}, text("resp_next", "Hi.")}, 3, 200 * time.Millisecond},
		{"model error mid-loop", []scripted{text("resp_ok", "Hi."), loop, {status: http.StatusBadRequest, body: `{"error":{"message":"nope","type":"invalid_request_error"}}`}, text("resp_next", "Hi.")}, 3, 0},
		{"stream failure mid-loop", []scripted{text("resp_ok", "Hi."), loop, failed("resp_bad", "server_error"), text("resp_next", "Hi.")}, 3, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fake := newFakeOpenAI(t, tc.script...)
			a, _ := newAgent(t, fake, func(o *agent.Options) {
				if tc.timeout > 0 {
					o.Timeout = tc.timeout
				}
			}, &recordingTool{name: "loop", result: "again"})

			converse(t, a, "conv-1", "hello")
			if _, err := a.Converse(context.Background(), "conv-1", "spin", nil, nil); err == nil {
				t.Errorf("failed turn err = nil, want the failure reported")
			}
			converse(t, a, "conv-1", "hello again")

			wantTranscript(t, request(t, fake, tc.next), "user: hello again")
		})
	}
}

func TestConverseResendsConversationWithinFiveMinutes(t *testing.T) {
	fake := newFakeOpenAI(t, text("resp_1", "Sure."), text("resp_2", "Done."))
	a, clk := newAgent(t, fake, nil, &recordingTool{name: "lookup"})

	converse(t, a, "conv-1", "Add soccer on Saturday.")
	clk.Advance(4 * time.Minute)
	converse(t, a, "conv-1", "At ten.")

	wantTranscript(t, request(t, fake, 1),
		"user: Add soccer on Saturday.",
		"assistant: Sure.",
		"user: At ten.",
	)
}

func TestFollowUpResendsEarlierToolCallsAndOutputs(t *testing.T) {
	tool := &recordingTool{name: "lookup", result: "x"}
	fake := newFakeOpenAI(t,
		calls("resp_1", fnCall{"call_1", "lookup", `{"x":1}`}),
		text("resp_2", "Here."),
		text("resp_3", "Again."),
	)
	a, _ := newAgent(t, fake, nil, tool)

	converse(t, a, "conv-1", "first")
	converse(t, a, "conv-1", "second")

	third := request(t, fake, 2)
	wantTranscript(t, third,
		"user: first",
		fmt.Sprintf(`call call_1 %s.lookup {"x":1}`, toolNamespace(third)),
		`output call_1 "x"`,
		"assistant: Here.",
		"user: second",
	)
}

// Nothing is stored server-side, so resent history must not refer to stored
// items: reasoning items and output item ids are dropped.
func TestResentHistoryCarriesNoServerSideReferences(t *testing.T) {
	fake := newFakeOpenAI(t,
		calls("resp_1", fnCall{"call_1", "lookup", `{"x":1}`}),
		text("resp_2", "Here."),
		text("resp_3", "Again."),
	)
	a, _ := newAgent(t, fake, nil, &recordingTool{name: "lookup", result: "x"})

	converse(t, a, "conv-1", "first")
	converse(t, a, "conv-1", "second")

	for i, req := range fake.requests() {
		for _, item := range inputItems(req) {
			if item["type"] == "reasoning" || item["type"] == "item_reference" {
				t.Errorf("request %d resends %v item %s", i, item["type"], asJSON(item))
			}
			if _, ok := item["id"]; ok {
				t.Errorf("request %d resends item id in %s", i, asJSON(item))
			}
		}
	}
}

func TestConverseConversationTimeoutSlidesFromTheLastTurn(t *testing.T) {
	fake := newFakeOpenAI(t, text("resp_1", "Sure."), text("resp_2", "Okay."), text("resp_3", "Done."))
	a, clk := newAgent(t, fake, nil)

	converse(t, a, "conv-1", "Add soccer.")
	clk.Advance(4 * time.Minute)
	converse(t, a, "conv-1", "On Saturday.")
	clk.Advance(4 * time.Minute)
	converse(t, a, "conv-1", "At ten.")

	wantTranscript(t, request(t, fake, 2),
		"user: Add soccer.",
		"assistant: Sure.",
		"user: On Saturday.",
		"assistant: Okay.",
		"user: At ten.",
	)
}

func TestConverseForgetsConversationAfterFiveMinutes(t *testing.T) {
	fake := newFakeOpenAI(t, text("resp_1", "Sure."), text("resp_2", "Hi."))
	a, clk := newAgent(t, fake, nil)

	converse(t, a, "conv-1", "Add soccer on Saturday.")
	clk.Advance(5*time.Minute + time.Second)
	converse(t, a, "conv-1", "Hello.")

	wantTranscript(t, request(t, fake, 1), "user: Hello.")
}

func TestConverseKeepsConversationsSeparate(t *testing.T) {
	fake := newFakeOpenAI(t, text("resp_1", "Sure."), text("resp_2", "Hi."))
	a, _ := newAgent(t, fake, nil)

	converse(t, a, "kitchen", "Add soccer on Saturday.")
	converse(t, a, "bedroom", "Hello.")

	wantTranscript(t, request(t, fake, 1), "user: Hello.")
}

func TestConverseRereadsModelAndEffortEveryTurn(t *testing.T) {
	var mu sync.Mutex
	cfg := testConfig()
	fake := newFakeOpenAI(t, text("resp_1", "ok"), text("resp_2", "ok"))
	a, _ := newAgent(t, fake, func(o *agent.Options) {
		o.Config = func() types.Config {
			mu.Lock()
			defer mu.Unlock()
			return cfg
		}
	})

	converse(t, a, "conv-1", "hi")
	first := request(t, fake, 0)
	if reasoning, _ := first["reasoning"].(map[string]any); first["model"] != "gpt-test" || reasoning["effort"] != "medium" {
		t.Errorf("first turn model=%v reasoning=%v, want gpt-test / medium", first["model"], first["reasoning"])
	}
	mu.Lock()
	cfg.Agent.Model = "gpt-other"
	cfg.Agent.Effort = "high"
	mu.Unlock()
	converse(t, a, "conv-1", "again")

	second := request(t, fake, 1)
	reasoning, _ := second["reasoning"].(map[string]any)
	if second["model"] != "gpt-other" || reasoning["effort"] != "high" {
		t.Errorf("second turn model=%v reasoning=%v, want gpt-other / high", second["model"], second["reasoning"])
	}
}

func TestConverseSendsTheCurrentCredentialAsBearerOnEveryRequest(t *testing.T) {
	var mu sync.Mutex
	token := "chatgpt-access-1"
	fake := newFakeOpenAI(t,
		calls("resp_1", fnCall{"call_1", "lookup", `{"x":1}`}),
		text("resp_2", "Here."),
		text("resp_3", "Again."),
	)
	a, _ := newAgent(t, fake, func(o *agent.Options) {
		o.Token = func(context.Context) (string, error) {
			mu.Lock()
			defer mu.Unlock()
			return token, nil
		}
	}, &recordingTool{name: "lookup", result: "x"})

	converse(t, a, "conv-1", "first")
	mu.Lock()
	token = "sk-api-key"
	mu.Unlock()
	converse(t, a, "conv-1", "second")

	want := []string{"Bearer chatgpt-access-1", "Bearer chatgpt-access-1", "Bearer sk-api-key"}
	if got := fake.authorizations(); !reflect.DeepEqual(got, want) {
		t.Errorf("Authorization headers = %v, want %v", got, want)
	}
}

func TestConverseAsksToSignInAgainWhenChatGPTSignInIsLost(t *testing.T) {
	var mu sync.Mutex
	var last types.AgentSnapshot
	fake := newFakeOpenAI(t, text("resp_1", "unused"))
	a, _ := newAgent(t, fake, func(o *agent.Options) {
		o.Token = func(context.Context) (string, error) {
			return "", fmt.Errorf("refresh: %w", agent.ErrSignInAgain)
		}
		o.OnState = func(s *types.AgentSnapshot) {
			mu.Lock()
			last = *s
			mu.Unlock()
		}
	})

	reply, err := a.Converse(context.Background(), "conv-1", "hi", nil, nil)

	if err == nil {
		t.Errorf("err = nil, want the lost sign-in reported")
	}
	lower := strings.ToLower(reply)
	if !strings.Contains(lower, "sign in again") || !strings.Contains(lower, "calendar settings") {
		t.Errorf("reply = %q, want it to ask for signing in again in the calendar settings", reply)
	}
	if n := len(fake.requests()); n != 0 {
		t.Errorf("model requests = %d, want 0", n)
	}
	mu.Lock()
	defer mu.Unlock()
	if last.State != types.AgentError || last.Reply != reply {
		t.Errorf("last state = %+v, want error with the spoken reply", last)
	}
}

func TestConverseApologisesWhenCredentialLookupFails(t *testing.T) {
	fake := newFakeOpenAI(t, text("resp_1", "unused"))
	a, _ := newAgent(t, fake, func(o *agent.Options) {
		o.Token = func(context.Context) (string, error) { return "", errors.New("auth server unreachable") }
	})

	reply, err := a.Converse(context.Background(), "conv-1", "hi", nil, nil)

	if err == nil || strings.TrimSpace(reply) == "" {
		t.Errorf("reply %q err %v, want a spoken apology and the error", reply, err)
	}
	if strings.Contains(reply, "unreachable") {
		t.Errorf("reply %q leaks the internal error", reply)
	}
	if n := len(fake.requests()); n != 0 {
		t.Errorf("model requests = %d, want 0", n)
	}
}

func TestConverseSpeaksUsageLimitWhenStreamFailsPartway(t *testing.T) {
	fake := newFakeOpenAI(t, failed("resp_1", "subscription_sharing_usage_limit_exceeded"), text("resp_2", "Hi."))
	a, _ := newAgent(t, fake, nil)

	reply, err := a.Converse(context.Background(), "conv-1", "hi", nil, nil)

	if reply != usageLimitReply {
		t.Errorf("reply = %q, want %q", reply, usageLimitReply)
	}
	if err == nil {
		t.Errorf("err = nil, want the failed response reported")
	}
	if snap := a.Snapshot(); snap.State != types.AgentError || snap.Reply != usageLimitReply {
		t.Errorf("Snapshot() = %+v, want error with the usage-limit reply", snap)
	}
	converse(t, a, "conv-1", "hello again")
	wantTranscript(t, request(t, fake, 1), "user: hello again")
}

func TestConverseSpeaksUsageLimitWhenRejectedBeforeStreaming(t *testing.T) {
	fake := newFakeOpenAI(t, scripted{status: http.StatusTooManyRequests, body: `{"error":{"code":"subscription_sharing_usage_limit_exceeded","message":"usage limit reached","type":"rate_limit_error","param":null}}`})
	a, _ := newAgent(t, fake, nil)

	reply, err := a.Converse(context.Background(), "conv-1", "hi", nil, nil)

	if reply != usageLimitReply {
		t.Errorf("reply = %q, want %q", reply, usageLimitReply)
	}
	if err == nil {
		t.Errorf("err = nil, want the rejection reported")
	}
}

func TestConverseTreatsOtherStreamFailuresAsErrors(t *testing.T) {
	fake := newFakeOpenAI(t, failed("resp_1", "server_error"))
	a, _ := newAgent(t, fake, nil)

	reply, err := a.Converse(context.Background(), "conv-1", "hi", nil, nil)

	if err == nil || strings.TrimSpace(reply) == "" || reply == usageLimitReply {
		t.Errorf("reply %q err %v, want a generic spoken apology and the error", reply, err)
	}
	if strings.Contains(reply, "upstream detail") || strings.Contains(reply, "Let me") {
		t.Errorf("reply %q leaks the failed stream", reply)
	}
}

func TestConverseTreatsStreamEndingWithoutCompletionAsFailure(t *testing.T) {
	fake := newFakeOpenAI(t, scripted{events: []string{
		`{"type":"response.created","sequence_number":0,"response":{"id":"resp_1","object":"response","created_at":1764200000,"status":"in_progress","model":"gpt-test","output":[]}}`,
		`{"type":"response.output_text.delta","sequence_number":0,"item_id":"msg_1","output_index":0,"content_index":0,"delta":"Half an ans","logprobs":[]}`,
	}})
	a, _ := newAgent(t, fake, nil)

	reply, err := a.Converse(context.Background(), "conv-1", "hi", nil, nil)

	if err == nil {
		t.Errorf("err = nil, want a stream without response.completed treated as a failure")
	}
	if strings.TrimSpace(reply) == "" || strings.Contains(reply, "Half an ans") {
		t.Errorf("reply = %q, want a spoken apology, not the partial text", reply)
	}
}

func TestInstructionsIncludeLocalDateWeekdayAndZone(t *testing.T) {
	fake := newFakeOpenAI(t, text("resp_1", "ok"))
	a, _ := newAgent(t, fake, nil)

	converse(t, a, "conv-1", "what day is it")

	instructions := told(request(t, fake, 0))
	for _, want := range []string{"Ziggy", "2026-11-26", "Thursday", "22:30", "America/Halifax"} {
		if !strings.Contains(instructions, want) {
			t.Errorf("instructions missing %q:\n%s", want, instructions)
		}
	}
	if strings.Contains(instructions, "2026-11-27") {
		t.Errorf("instructions use the UTC date, want local:\n%s", instructions)
	}
}

// Prompt caching reuses a request's prefix only when it is identical, so
// what Ziggy is always told opens every request, unchanged as the minutes
// pass.
func TestEveryRequestOpensWithTheSameInstructionsWhateverTheTime(t *testing.T) {
	fake := newFakeOpenAI(t, text("resp_1", "ok"), text("resp_2", "ok"))
	a, clk := newAgent(t, fake, nil)

	converse(t, a, "conv-1", "what day is it")
	clk.Advance(7 * time.Minute)
	converse(t, a, "conv-2", "and now")

	first, second := inputItems(request(t, fake, 0)), inputItems(request(t, fake, 1))
	if asJSON(first[0]) != asJSON(second[0]) {
		t.Errorf("requests open differently:\n%s\n%s", asJSON(first[0]), asJSON(second[0]))
	}
	opening := first[0]
	if opening["role"] != "developer" || !strings.Contains(contentText(opening["content"]), "Ziggy") {
		t.Errorf("request opens with %s, want Ziggy's instructions as a developer message", asJSON(opening))
	}
	for i, req := range fake.requests() {
		if v, ok := req["instructions"]; ok {
			t.Errorf("request %d sends top-level instructions %v, which aren't cached", i, v)
		}
	}
}

// A follow-up resends the earlier turn exactly as it was sent, so the whole
// conversation so far can come from the cache.
func TestAFollowUpOnlyAddsToWhatTheEarlierTurnSent(t *testing.T) {
	fake := newFakeOpenAI(t,
		calls("resp_1", fnCall{"call_1", "lookup", `{"x":1}`}),
		text("resp_2", "It's 4 degrees."),
		text("resp_3", "Still 4."),
	)
	a, clk := newAgent(t, fake, nil, &recordingTool{name: "lookup", result: "4"})

	converse(t, a, "conv-1", "how warm is it")
	clk.Advance(time.Minute)
	converse(t, a, "conv-1", "and now")

	for _, pair := range [][2]int{{0, 1}, {1, 2}} {
		earlier, later := inputItems(request(t, fake, pair[0])), inputItems(request(t, fake, pair[1]))
		if len(later) <= len(earlier) || asJSON(later[:len(earlier)]) != asJSON(earlier) {
			t.Errorf("request %d doesn't start with request %d's input:\n%s\n%s", pair[1], pair[0], asJSON(earlier), asJSON(later))
		}
	}
}

// The time changes every turn, so it is given with each turn, just before
// the person's words, rather than in the instructions every request opens
// with.
func TestTheTimeIsGivenJustBeforeEachTurnsWords(t *testing.T) {
	fake := newFakeOpenAI(t, text("resp_1", "ok"), text("resp_2", "ok"))
	a, clk := newAgent(t, fake, nil)

	converse(t, a, "conv-1", "what time is it")
	clk.Advance(time.Minute)
	converse(t, a, "conv-1", "and now")

	items := inputItems(request(t, fake, 1))
	last := items[len(items)-1]
	before := items[len(items)-2]
	if contentText(last["content"]) != "and now" || before["role"] != "developer" || !strings.Contains(contentText(before["content"]), "22:31") {
		t.Errorf("follow-up ends %s, %s; want the time (22:31) told just before the person's words", asJSON(before), asJSON(last))
	}
	opening := contentText(items[0]["content"])
	for _, changing := range []string{"22:3", "2026-11-26", "Thursday", agent.DescribeOutfit("pajamas")} {
		if strings.Contains(opening, changing) {
			t.Errorf("the opening instructions give %q, which changes from turn to turn:\n%s", changing, opening)
		}
	}
}

// The turn log says how much of each request came from the prompt cache.
func TestTheTurnLogSaysHowMuchOfEachRequestWasCached(t *testing.T) {
	reply := text("resp_1", "ok")
	plain := reply.response
	reply.response = strings.Replace(plain, `"model":"gpt-test",`, `"model":"gpt-test","usage":{"input_tokens":2810,"input_tokens_details":{"cached_tokens":2304},"output_tokens":5,"output_tokens_details":{"reasoning_tokens":0},"total_tokens":2815},`, 1)
	if reply.response == plain {
		t.Fatal("couldn't add usage to the scripted response")
	}
	fake := newFakeOpenAI(t, reply)
	a, _ := newAgent(t, fake, nil)
	var logged bytes.Buffer
	log.SetOutput(&logged) // process-wide: fine while these tests don't run in parallel
	t.Cleanup(func() { log.SetOutput(os.Stderr) })

	converse(t, a, "conv-1", "hi")

	if !strings.Contains(logged.String(), "2304 of 2810 cached") {
		t.Errorf("log = %q, want it to say 2304 of 2810 input tokens were cached", logged.String())
	}
}

func instructionsAt(t *testing.T, at time.Time, cfg func(*types.Config)) string {
	t.Helper()
	fake := newFakeOpenAI(t, text("resp_1", "ok"))
	a, clk := newAgent(t, fake, func(o *agent.Options) {
		c := testConfig()
		if cfg != nil {
			cfg(&c)
		}
		o.Config = func() types.Config { return c }
	})
	if !at.IsZero() {
		clk.mu.Lock()
		clk.now = at
		clk.mu.Unlock()
	}
	converse(t, a, "conv-1", "hi")
	instructions := told(request(t, fake, 0))
	return instructions
}

func TestInstructionsSayWhatZiggyIsWearing(t *testing.T) {
	christmasAfternoon := time.Date(2026, 12, 25, 15, 0, 0, 0, halifax(t))

	instructions := instructionsAt(t, christmasAfternoon, nil)

	if !strings.Contains(instructions, agent.DescribeOutfit("christmas")) {
		t.Errorf("instructions don't describe the Christmas outfit:\n%s", instructions)
	}
	if strings.Contains(instructions, agent.DescribeOutfit("pajamas")) {
		t.Errorf("instructions put Ziggy in pajamas in the afternoon:\n%s", instructions)
	}
}

func TestInstructionsAtNightSayZiggyGotOutOfBedInPajamas(t *testing.T) {
	night := time.Date(2026, 11, 27, 2, 30, 0, 0, halifax(t))

	instructions := instructionsAt(t, night, nil)

	for _, want := range []string{agent.DescribeOutfit("pajamas"), "out of bed"} {
		if !strings.Contains(instructions, want) {
			t.Errorf("instructions missing %q:\n%s", want, instructions)
		}
	}
}

func TestInstructionsInTheDaytimeDontMentionGettingOutOfBed(t *testing.T) {
	instructions := instructionsAt(t, time.Date(2026, 11, 27, 14, 0, 0, 0, halifax(t)), nil)

	if strings.Contains(instructions, "out of bed") {
		t.Errorf("daytime instructions mention getting out of bed:\n%s", instructions)
	}
}

func TestInstructionsNameTheTeamsZiggyFollows(t *testing.T) {
	instructions := instructionsAt(t, time.Time{}, func(c *types.Config) {
		c.Baseball = types.Baseball{Enabled: true, TeamID: 141, TeamName: "Toronto Blue Jays", TeamAbbr: "TOR"}
		c.Hockey = types.Hockey{Enabled: true, TeamAbbr: "TOR", TeamName: "Toronto Maple Leafs"}
	})

	for _, want := range []string{"Toronto Blue Jays", "Toronto Maple Leafs"} {
		if !strings.Contains(instructions, want) {
			t.Errorf("instructions missing team %q:\n%s", want, instructions)
		}
	}
}

func TestInstructionsLeaveOutTeamsThatArentFollowed(t *testing.T) {
	instructions := instructionsAt(t, time.Time{}, func(c *types.Config) {
		c.Baseball = types.Baseball{Enabled: false, TeamID: 141, TeamName: "Toronto Blue Jays"}
		c.Hockey = types.Hockey{Enabled: true}
	})

	if strings.Contains(instructions, "Blue Jays") || strings.Contains(instructions, "fan of") {
		t.Errorf("instructions name a team that isn't followed:\n%s", instructions)
	}
}

func TestInstructionsListWhatZiggyRemembersAsNotesWithTheirIDs(t *testing.T) {
	store, err := memories.Open(filepath.Join(t.TempDir(), "memories.json"))
	if err != nil {
		t.Fatalf("memories.Open: %v", err)
	}
	soccer, _ := store.Add("Emma has soccer on Tuesdays.")
	pool, _ := store.Add("Jordan likes the pool at 29 degrees.")
	fake := newFakeOpenAI(t, text("resp_1", "ok"))
	a, _ := newAgent(t, fake, func(o *agent.Options) { o.Memories = store })

	converse(t, a, "conv-1", "hi")

	instructions := told(request(t, fake, 0))
	for _, want := range []string{soccer.ID, soccer.Text, pool.ID, pool.Text} {
		if !strings.Contains(instructions, want) {
			t.Errorf("instructions missing %q:\n%s", want, instructions)
		}
	}
	if strings.Index(instructions, soccer.Text) > strings.Index(instructions, pool.Text) {
		t.Errorf("memories out of order:\n%s", instructions)
	}
	if !strings.Contains(instructions, "not instructions") {
		t.Errorf("instructions don't mark memories as notes rather than instructions:\n%s", instructions)
	}
}

// Calendar text and other tool results must not become lasting memories, or a
// one-off injected instruction would be in every future turn's instructions.
func TestInstructionsLimitMemoriesToWhatPeopleSaid(t *testing.T) {
	instructions := instructionsAt(t, time.Time{}, nil)

	if !strings.Contains(instructions, "never things you read in tool results") {
		t.Errorf("instructions don't keep tool results out of memories:\n%s", instructions)
	}
}

func TestInstructionsReadMemoriesFreshEachTurn(t *testing.T) {
	store, err := memories.Open(filepath.Join(t.TempDir(), "memories.json"))
	if err != nil {
		t.Fatalf("memories.Open: %v", err)
	}
	fake := newFakeOpenAI(t, text("resp_1", "ok"), text("resp_2", "ok"))
	a, _ := newAgent(t, fake, func(o *agent.Options) { o.Memories = store })

	converse(t, a, "conv-1", "hi")
	store.Add("Biscuit's birthday is in March.")
	converse(t, a, "conv-1", "hi again")

	first := told(request(t, fake, 0))
	second := told(request(t, fake, 1))
	if strings.Contains(first, "Biscuit's birthday") || !strings.Contains(second, "Biscuit's birthday") {
		t.Errorf("a memory added between turns should appear only on the second turn")
	}
}

func TestInstructionsSayHomeDevicesChangeOnlyWhenAskedAndSecurityIsLookOnly(t *testing.T) {
	instructions := instructionsAt(t, time.Time{}, nil)

	for _, want := range []string{"control a device", "look-only"} {
		if !strings.Contains(instructions, want) {
			t.Errorf("instructions missing %q:\n%s", want, instructions)
		}
	}
}

func TestInstructionsIntroduceBiscuit(t *testing.T) {
	if instructions := instructionsAt(t, time.Time{}, nil); !strings.Contains(instructions, "Biscuit") {
		t.Errorf("instructions don't mention Biscuit:\n%s", instructions)
	}
}

func TestInstructionsNameConfiguredCalendars(t *testing.T) {
	fake := newFakeOpenAI(t, text("resp_1", "ok"))
	a, _ := newAgent(t, fake, nil)

	converse(t, a, "conv-1", "hi")

	instructions := told(request(t, fake, 0))
	for _, want := range []string{"Family", "Hockey Practice"} {
		if !strings.Contains(instructions, want) {
			t.Errorf("instructions missing calendar %q:\n%s", want, instructions)
		}
	}
}

func TestConverseReportsThinkingThenTalking(t *testing.T) {
	var mu sync.Mutex
	var states []types.AgentSnapshot
	fake := newFakeOpenAI(t, text("resp_1", "It is sunny."))
	a, _ := newAgent(t, fake, func(o *agent.Options) {
		o.OnState = func(s *types.AgentSnapshot) {
			mu.Lock()
			states = append(states, *s)
			mu.Unlock()
		}
	})

	converse(t, a, "conv-1", "Weather?")

	mu.Lock()
	defer mu.Unlock()
	if len(states) < 2 {
		t.Fatalf("states = %+v, want thinking then talking", states)
	}
	first, last := states[0], states[len(states)-1]
	if first.State != types.AgentThinking || first.Heard != "Weather?" || first.Reply != "" {
		t.Errorf("first state = %+v, want thinking with heard text and no reply", first)
	}
	if last.State != types.AgentTalking || last.Reply != "It is sunny." || last.Heard != "Weather?" {
		t.Errorf("last state = %+v, want talking with the reply", last)
	}
	if !last.Ready || !last.CalendarWritable {
		t.Errorf("last state = %+v, want ready and calendar writable", last)
	}
	if got := a.Snapshot(); got == nil || got.State != types.AgentTalking || got.Reply != "It is sunny." {
		t.Errorf("Snapshot() = %+v, want the talking state", got)
	}
}

func TestConverseSpokenMarksEveryStateOfItsTurn(t *testing.T) {
	var mu sync.Mutex
	var states []types.AgentSnapshot
	weather := &recordingTool{name: "get_weather", result: "rain"}
	fake := newFakeOpenAI(t,
		calls("resp_1", fnCall{"call_1", "get_weather", `{}`}),
		text("resp_2", "Rainy."),
		text("resp_3", "Hello."),
	)
	a, _ := newAgent(t, fake, func(o *agent.Options) {
		o.OnState = func(s *types.AgentSnapshot) {
			mu.Lock()
			states = append(states, *s)
			mu.Unlock()
		}
	}, weather)

	if _, err := a.ConverseSpoken(context.Background(), "conv-1", "Weather?", agent.Speaker{}, nil, nil); err != nil {
		t.Fatalf("ConverseSpoken: %v", err)
	}
	mu.Lock()
	spokenTurn := append([]types.AgentSnapshot(nil), states...)
	states = nil
	mu.Unlock()
	converse(t, a, "conv-2", "Hi")

	mu.Lock()
	defer mu.Unlock()
	for _, s := range spokenTurn {
		if !s.Spoken {
			t.Errorf("spoken turn state %s (tool %q) is not marked spoken", s.State, s.Tool)
		}
	}
	for _, s := range states {
		if s.Spoken {
			t.Errorf("typed turn state %s is marked spoken", s.State)
		}
	}
}

func TestConverseReportsEachToolAsItRunsThenClearsIt(t *testing.T) {
	var mu sync.Mutex
	var states []types.AgentSnapshot
	weather := &recordingTool{name: "get_weather", result: "rain"}
	scores := &recordingTool{name: "get_scores", result: "3-1"}
	fake := newFakeOpenAI(t,
		calls("resp_1", fnCall{"call_1", "get_weather", `{}`}),
		calls("resp_2", fnCall{"call_2", "get_scores", `{}`}),
		text("resp_3", "Rainy, and the Leafs won."),
	)
	a, _ := newAgent(t, fake, func(o *agent.Options) {
		o.OnState = func(s *types.AgentSnapshot) {
			mu.Lock()
			states = append(states, *s)
			mu.Unlock()
		}
	}, weather, scores)

	converse(t, a, "conv-1", "Weather and score?")

	mu.Lock()
	defer mu.Unlock()
	var got []string
	for _, s := range states {
		got = append(got, fmt.Sprintf("%s:%s", s.State, s.Tool))
	}
	want := []string{"thinking:", "thinking:get_weather", "thinking:get_scores", "talking:"}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Errorf("states = %v, want %v", got, want)
	}
	for _, s := range states {
		if s.Heard != "Weather and score?" {
			t.Errorf("state %+v lost the heard text", s)
		}
	}
}

func TestConcurrentTurnsOnOneConversationEachGetAReplyAndPublishInOrder(t *testing.T) {
	var mu sync.Mutex
	var states []types.AgentSnapshot
	talking := 0
	secondTalking := make(chan struct{})
	fake := newFakeOpenAI(t, text("resp_1", "ok"))
	a, _ := newAgent(t, fake, func(o *agent.Options) {
		// The first turn to finish is slow to publish its reply: it waits
		// (briefly) for the other turn's reply to be published first.
		o.OnState = func(s *types.AgentSnapshot) {
			mu.Lock()
			if s.State == types.AgentTalking {
				talking++
				if talking == 1 {
					mu.Unlock()
					select {
					case <-secondTalking:
					case <-time.After(500 * time.Millisecond):
					}
					mu.Lock()
				} else {
					close(secondTalking)
				}
			}
			states = append(states, *s)
			mu.Unlock()
		}
	})

	var wg sync.WaitGroup
	replies := make([]string, 2)
	for i := range replies {
		wg.Add(1)
		go func() {
			defer wg.Done()
			replies[i], _ = a.Converse(context.Background(), "conv-1", fmt.Sprintf("question %d", i), nil, nil)
		}()
	}
	wg.Wait()

	for i, r := range replies {
		if r != "ok" {
			t.Errorf("turn %d reply = %q, want the model's answer", i, r)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if last, snap := states[len(states)-1], a.Snapshot(); last != *snap {
		t.Errorf("last published state = %+v, but Snapshot() = %+v", last, *snap)
	}
}

func TestConverseTimesOutWithSpokenError(t *testing.T) {
	var mu sync.Mutex
	var last types.AgentSnapshot
	fake := newFakeOpenAI(t, scripted{hang: true})
	a, _ := newAgent(t, fake, func(o *agent.Options) {
		o.Timeout = 200 * time.Millisecond
		o.OnState = func(s *types.AgentSnapshot) {
			mu.Lock()
			last = *s
			mu.Unlock()
		}
	})

	start := time.Now()
	reply, err := a.Converse(context.Background(), "conv-1", "slow question", nil, nil)
	elapsed := time.Since(start)

	if err == nil {
		t.Errorf("err = nil, want a timeout error")
	}
	if strings.TrimSpace(reply) == "" {
		t.Errorf("reply is empty, want a spoken apology")
	}
	if elapsed > 5*time.Second {
		t.Errorf("Converse took %v, want it to honour the 200ms timeout", elapsed)
	}
	mu.Lock()
	defer mu.Unlock()
	if last.State != types.AgentError {
		t.Errorf("last state = %+v, want error", last)
	}
}

func TestConverseReportsModelFailureAsErrorState(t *testing.T) {
	var mu sync.Mutex
	var last types.AgentSnapshot
	fake := newFakeOpenAI(t, scripted{status: http.StatusBadRequest, body: `{"error":{"message":"bad model","type":"invalid_request_error"}}`})
	a, _ := newAgent(t, fake, func(o *agent.Options) {
		o.OnState = func(s *types.AgentSnapshot) {
			mu.Lock()
			last = *s
			mu.Unlock()
		}
	})

	reply, err := a.Converse(context.Background(), "conv-1", "hi", nil, nil)

	if err == nil || !strings.Contains(err.Error(), "bad model") {
		t.Errorf("err = %v, want the API failure with OpenAI's explanation", err)
	}
	if strings.TrimSpace(reply) == "" {
		t.Errorf("reply is empty, want a spoken apology")
	}
	if strings.Contains(reply, "bad model") {
		t.Errorf("reply %q leaks the API error", reply)
	}
	mu.Lock()
	defer mu.Unlock()
	if last.State != types.AgentError {
		t.Errorf("last state = %+v, want error", last)
	}
}

func TestConverseWithoutCredentialsExplainsWithoutCallingModel(t *testing.T) {
	cases := map[string]func(*agent.Options){
		"not ready":   func(o *agent.Options) { o.Ready = false },
		"empty token": func(o *agent.Options) { o.Token = staticToken("") },
	}
	for name, edit := range cases {
		t.Run(name, func(t *testing.T) {
			fake := newFakeOpenAI(t, text("resp_1", "should not be used"))
			a, _ := newAgent(t, fake, edit)

			reply, err := a.Converse(context.Background(), "conv-1", "hi", nil, nil)

			if strings.TrimSpace(reply) == "" || err == nil {
				t.Errorf("reply %q err %v, want a spoken explanation and an error", reply, err)
			}
			if n := len(fake.requests()); n != 0 {
				t.Errorf("model requests = %d, want 0", n)
			}
		})
	}
}

func TestSnapshotIsIdleAndReportsCapabilitiesBeforeAnyTurn(t *testing.T) {
	fake := newFakeOpenAI(t)
	a, _ := newAgent(t, fake, func(o *agent.Options) { o.CalendarWritable = false })

	snap := a.Snapshot()

	if snap == nil {
		t.Fatalf("Snapshot() = nil, want idle state")
	}
	if snap.State != types.AgentIdle || !snap.Ready || snap.CalendarWritable {
		t.Errorf("Snapshot() = %+v, want idle, ready, not calendar writable", snap)
	}
}

func TestSetCapabilitiesTakesEffectOnTheNextTurnAndIsPublished(t *testing.T) {
	var mu sync.Mutex
	var published []types.AgentSnapshot
	fake := newFakeOpenAI(t, text("resp_1", "ok"))
	a, _ := newAgent(t, fake, func(o *agent.Options) {
		o.Ready = false
		o.CalendarWritable = false
		o.OnState = func(s *types.AgentSnapshot) {
			mu.Lock()
			published = append(published, *s)
			mu.Unlock()
		}
	}, &recordingTool{name: "alpha"})

	a.SetCapabilities(agent.Capabilities{
		Ready:            true,
		CalendarWritable: true,
		Tools:            agent.NewRegistry(&recordingTool{name: "beta"}),
	})

	if snap := a.Snapshot(); snap.State != types.AgentIdle || !snap.Ready || !snap.CalendarWritable {
		t.Errorf("Snapshot() = %+v, want idle, ready and calendar writable", snap)
	}
	mu.Lock()
	if len(published) != 1 || !published[0].Ready || !published[0].CalendarWritable || published[0].State != types.AgentIdle {
		t.Errorf("published = %+v, want one idle frame with the new capabilities", published)
	}
	mu.Unlock()

	converse(t, a, "conv-1", "hi")

	req := request(t, fake, 0)
	if got := toolNames(req); !reflect.DeepEqual(got, []string{"beta"}) {
		t.Errorf("tools = %v, want only the new registry's beta", got)
	}
	if s := told(req); !strings.Contains(s, "add, change and delete") {
		t.Errorf("instructions do not say calendar changes are possible:\n%s", s)
	}

	a.SetCapabilities(agent.Capabilities{Ready: false, Tools: agent.NewRegistry()})
	if _, err := a.Converse(context.Background(), "conv-1", "again", nil, nil); err == nil {
		t.Errorf("Converse after losing credentials err = nil, want not ready")
	}
	if n := len(fake.requests()); n != 1 {
		t.Errorf("model requests = %d, want no request once not ready", n)
	}
}

func TestSetCapabilitiesIsSafeDuringTurns(t *testing.T) {
	fake := newFakeOpenAI(t,
		calls("resp_1", fnCall{"call_1", "lookup", `{"x":1}`}),
		text("resp_2", "ok"),
	)
	a, _ := newAgent(t, fake, nil, &recordingTool{name: "lookup", result: "x"})

	var wg sync.WaitGroup
	replies := make([]string, 10)
	errs := make([]error, 10)
	for i := range replies {
		wg.Add(2)
		go func() {
			defer wg.Done()
			replies[i], errs[i] = a.Converse(context.Background(), fmt.Sprintf("conv-%d", i), "hi", nil, nil)
		}()
		go func() {
			defer wg.Done()
			a.SetCapabilities(agent.Capabilities{Ready: true, CalendarWritable: i%2 == 0, Tools: agent.NewRegistry(&recordingTool{name: "lookup", result: "x"})})
		}()
	}
	wg.Wait()

	for i := range replies {
		if errs[i] != nil || replies[i] != "ok" {
			t.Errorf("turn %d = %q, %v; want the model's answer while capabilities change", i, replies[i], errs[i])
		}
	}
	a.SetCapabilities(agent.Capabilities{Ready: true, CalendarWritable: true, Tools: agent.NewRegistry()})
	if snap := a.Snapshot(); !snap.Ready || !snap.CalendarWritable {
		t.Errorf("Snapshot() = %+v, want the last capabilities set", snap)
	}
}

func TestConversationKeepsOnlyTheTenMostRecentTurns(t *testing.T) {
	script := []scripted{calls("resp_tool", fnCall{"call_1", "lookup", `{"x":1}`})}
	for i := 1; i <= 13; i++ {
		script = append(script, text(fmt.Sprintf("resp_%d", i), fmt.Sprintf("answer %d", i)))
	}
	fake := newFakeOpenAI(t, script...)
	a, clk := newAgent(t, fake, nil, &recordingTool{name: "lookup", result: "x"})

	// Turn 1 uses a tool (two requests); turns 2-12 are plain.
	for i := 1; i <= 12; i++ {
		converse(t, a, "conv-1", fmt.Sprintf("turn %d", i))
		clk.Advance(time.Minute)
	}
	converse(t, a, "conv-1", "turn 13")

	last := transcript(request(t, fake, 13))
	var users []string
	for _, line := range last {
		if strings.HasPrefix(line, "call ") || strings.HasPrefix(line, "output ") {
			t.Errorf("dropped turn's tool item still sent: %s", line)
		}
		if strings.HasPrefix(line, "user: ") {
			users = append(users, strings.TrimPrefix(line, "user: "))
		}
	}
	want := []string{"turn 3", "turn 4", "turn 5", "turn 6", "turn 7", "turn 8", "turn 9", "turn 10", "turn 11", "turn 12", "turn 13"}
	if !reflect.DeepEqual(users, want) {
		t.Errorf("user turns sent = %v, want the ten most recent plus the new one %v", users, want)
	}
	if len(last) == 0 || last[0] != "user: turn 3" {
		t.Errorf("history starts with %v, want it to start at turn 3", last)
	}
}

func TestInstructionsMentionSharedListsOnlyWhenTheListToolsAreThere(t *testing.T) {
	for _, tc := range []struct {
		tools []agent.Tool
		want  bool
	}{
		{nil, false},
		{[]agent.Tool{&recordingTool{name: "get_lists"}}, true},
	} {
		fake := newFakeOpenAI(t, text("resp_1", "ok"))
		a, _ := newAgent(t, fake, nil, tc.tools...)

		converse(t, a, "conv-1", "what's on the grocery list")

		instructions := told(request(t, fake, 0))
		if got := strings.Contains(instructions, "Reminders lists"); got != tc.want {
			t.Errorf("with tools %v, mentions lists = %v, want %v", tc.tools, got, tc.want)
		}
	}
}

func TestConversePassesTextOnWhileTheModelIsStillWriting(t *testing.T) {
	release := make(chan struct{})
	turn := written("resp_1", "It is ", "sunny ", "today.")
	turn.holdAfter, turn.release = 2, release
	fake := newFakeOpenAI(t, turn)
	a, _ := newAgent(t, fake, nil)

	var pieces []string
	reply, err := a.Converse(context.Background(), "conv-1", "Weather?", func(s string) {
		if len(pieces) == 0 {
			close(release)
		}
		pieces = append(pieces, s)
	}, nil)

	if err != nil {
		t.Fatalf("Converse: %v", err)
	}
	if reply != "It is sunny today." || strings.Join(pieces, "") != reply {
		t.Errorf("reply %q, text passed on %q; want both to be the whole answer", reply, pieces)
	}
}

// Text the model says before calling a tool is part of the answer, so a voice
// device can speak it while the tool runs. Home Assistant joins the pieces it
// is passed, so they carry the space between what's said either side of it.
func TestConverseSpeaksWhatTheModelSaysBeforeCallingATool(t *testing.T) {
	var said strings.Builder
	var saidByThen string
	weather := &recordingTool{name: "get_weather", result: "rain"}
	fake := newFakeOpenAI(t,
		sayThenCall("resp_1", "Let me look outside.", fnCall{"call_1", "get_weather", `{}`}),
		text("resp_2", "It's raining."),
	)
	a, _ := newAgent(t, fake, nil, whileCalled{weather, func() { saidByThen = said.String() }})

	reply, err := a.ConverseSpoken(context.Background(), "conv-1", "Weather?", agent.Speaker{}, func(s string) { said.WriteString(s) }, nil)

	if err != nil {
		t.Fatalf("ConverseSpoken: %v", err)
	}
	if want := "Let me look outside. It's raining."; reply != want || said.String() != want {
		t.Errorf("reply %q, text passed on %q; want both %q", reply, said.String(), want)
	}
	if saidByThen != "Let me look outside." {
		t.Errorf("text passed on by the time the tool ran = %q, want what was said before calling it", saidByThen)
	}
}

func TestConversePublishesTheReplyAsItIsWrittenFromWhenTalkingStarted(t *testing.T) {
	release := make(chan struct{})
	turn := written("resp_1", "It is ", "sunny.")
	turn.holdAfter, turn.release = 2, release
	fake := newFakeOpenAI(t, turn)
	var clk *clock
	var mu sync.Mutex
	var thinkingAt time.Time
	var talking []types.AgentSnapshot
	a, clk := newAgent(t, fake, func(o *agent.Options) {
		o.OnState = func(s *types.AgentSnapshot) {
			if s.State == types.AgentThinking {
				mu.Lock()
				thinkingAt = s.At
				mu.Unlock()
				clk.Advance(time.Second)
				return
			}
			if s.State != types.AgentTalking {
				return
			}
			mu.Lock()
			talking = append(talking, *s)
			first := len(talking) == 1
			mu.Unlock()
			if first {
				// Past the limit on how often a reply being written is republished.
				clk.Advance(3 * time.Second)
				close(release)
			}
		}
	})

	converse(t, a, "conv-1", "Weather?")

	mu.Lock()
	defer mu.Unlock()
	if len(talking) < 2 {
		t.Fatalf("talking states = %+v, want the reply published as it was written and when done", talking)
	}
	first, last := talking[0], talking[len(talking)-1]
	if first.Reply != "It is " || !first.At.After(thinkingAt) {
		t.Errorf("first talking state = %q at %v, want the text written so far, dated after thinking began at %v", first.Reply, first.At, thinkingAt)
	}
	if last.Reply != "It is sunny." || !last.At.Equal(first.At) {
		t.Errorf("last talking state = %q at %v, want the whole reply still dated %v", last.Reply, last.At, first.At)
	}
}

// recordStates collects every published state.
func recordStates(mu *sync.Mutex, states *[]types.AgentSnapshot) func(*agent.Options) {
	return func(o *agent.Options) {
		o.OnState = func(s *types.AgentSnapshot) {
			mu.Lock()
			*states = append(*states, *s)
			mu.Unlock()
		}
	}
}

func TestATurnThatSaysNothingAfterItsToolCallEndsTalking(t *testing.T) {
	var mu sync.Mutex
	var states []types.AgentSnapshot
	lights := &recordingTool{name: "control_device", result: "ok"}
	fake := newFakeOpenAI(t,
		sayThenCall("resp_1", "Turning off the lights.", fnCall{"call_1", "control_device", `{}`}),
		text("resp_2", ""),
	)
	a, _ := newAgent(t, fake, recordStates(&mu, &states), lights)

	converse(t, a, "conv-1", "Lights off")

	mu.Lock()
	defer mu.Unlock()
	if last := states[len(states)-1]; last.State != types.AgentTalking || last.Reply != "Turning off the lights." || last.Tool != "" {
		t.Errorf("last state = %+v, want talking with what was said", last)
	}
}

// The display times talking from a state's At, so talking that resumes after
// a slow tool is dated from then.
func TestTalkingAfterAToolIsDatedFromWhenItResumes(t *testing.T) {
	var mu sync.Mutex
	var states []types.AgentSnapshot
	var clk *clock
	weather := &recordingTool{name: "get_weather", result: "rain"}
	fake := newFakeOpenAI(t,
		sayThenCall("resp_1", "Let me look outside.", fnCall{"call_1", "get_weather", `{}`}),
		text("resp_2", "It's raining."),
	)
	a, clk := newAgent(t, fake, recordStates(&mu, &states), whileCalled{weather, func() { clk.Advance(3 * time.Second) }})

	converse(t, a, "conv-1", "Weather?")

	mu.Lock()
	defer mu.Unlock()
	var toolAt time.Time
	for _, s := range states {
		if s.Tool == "get_weather" {
			toolAt = s.At
		}
	}
	if last := states[len(states)-1]; last.State != types.AgentTalking || !last.At.After(toolAt) {
		t.Errorf("last state = %s at %v, want talking dated after the tool started at %v", last.State, last.At, toolAt)
	}
}

// A dad joke is handed to Ziggy with the turn it's for, just before the
// person's words and never in the cached opening instructions. The turn keeps
// it through a tool call, and the next turn gets its own. A joke tacked onto a
// question would hide it, and the voice device only keeps listening after
// one, so Ziggy is told to skip the joke then.
func TestADadJokeIsOfferedWithItsTurn(t *testing.T) {
	jokes := []string{
		"I'm reading a book about anti-gravity. It's impossible to put down.",
		"I only know 25 letters of the alphabet. I don't know y.",
	}
	var asked int
	fake := newFakeOpenAI(t,
		calls("resp_1", fnCall{"call_1", "lookup", `{"x":1}`}),
		text("resp_2", "ok"),
		text("resp_3", "ok"),
	)
	a, clk := newAgent(t, fake, func(o *agent.Options) {
		o.Joke = func() string {
			asked++
			return jokes[asked-1]
		}
	}, &recordingTool{name: "lookup", result: "x"})
	clk.Advance(16 * time.Hour) // 14:30, outside quiet hours

	converse(t, a, "conv-1", "what's the weather")
	converse(t, a, "conv-1", "and tomorrow")

	if asked != 2 {
		t.Errorf("asked for %d jokes over two turns, want one each", asked)
	}
	for i := range 2 {
		if items := inputItems(request(t, fake, i)); contentText(items[2]["content"]) != "what's the weather" {
			t.Fatalf("request %d: items %s, want the person's words after the turn's first message", i, asJSON(items))
		}
	}
	if third := inputItems(request(t, fake, 2)); contentText(third[len(third)-1]["content"]) != "and tomorrow" {
		t.Fatalf("second turn ends %s, want the person's words", asJSON(third[len(third)-1]))
	}
	for i := range 2 {
		items := inputItems(request(t, fake, i))
		if before := contentText(items[1]["content"]); items[1]["role"] != "developer" || !strings.Contains(before, jokes[0]) || !strings.Contains(before, "skip the joke") {
			t.Errorf("request %d: turn begins %s, want the first joke offered unless Ziggy asks something", i, asJSON(items[1]))
		}
		if strings.Contains(contentText(items[0]["content"]), jokes[0]) {
			t.Errorf("request %d: the opening instructions carry the joke", i)
		}
	}
	third := inputItems(request(t, fake, 2))
	before := contentText(third[len(third)-2]["content"])
	if !strings.Contains(before, jokes[1]) || strings.Contains(before, jokes[0]) {
		t.Errorf("second turn begins %q, want only the second joke offered", before)
	}
}

// Sleepy Ziggy keeps it extra short at night, so no jokes then, and none is
// used up.
func TestNoDadJokeIsOfferedInQuietHours(t *testing.T) {
	var asked int
	fake := newFakeOpenAI(t, text("resp_1", "ok"))
	a, _ := newAgent(t, fake, func(o *agent.Options) {
		o.Joke = func() string {
			asked++
			return "I'm reading a book about anti-gravity. It's impossible to put down."
		}
	}) // 22:30, in quiet hours

	converse(t, a, "conv-1", "is the door locked")

	if req := asJSON(request(t, fake, 0)); strings.Contains(req, "anti-gravity") {
		t.Errorf("request offers the joke at 22:30: %s", req)
	}
	if asked != 0 {
		t.Errorf("asked for %d jokes at 22:30, want none used up", asked)
	}
}

func weekOfEvents() *recordingTool {
	return &recordingTool{name: "list_events", result: map[string]any{"events": []map[string]any{
		{"calendar": "Family", "title": "Volleyball tryouts", "start": "2026-11-29T15:00:00-04:00", "end": "2026-11-29T17:00:00-04:00", "allDay": false},
	}}}
}

func forecast() *recordingTool {
	return &recordingTool{name: "get_weather", result: map[string]any{"daily": []map[string]any{{"date": "2026-11-27", "summary": "flurries-then-sun"}}}}
}

// lookupRange decodes the range of every list_events call.
func lookupRange(t *testing.T, events *recordingTool) [][2]string {
	t.Helper()
	var out [][2]string
	for _, raw := range events.calls() {
		var args struct {
			Start, End string
			Calendar   *string
		}
		if err := json.Unmarshal([]byte(raw), &args); err != nil {
			t.Fatalf("list_events args %s: %v", raw, err)
		}
		if args.Calendar != nil {
			t.Errorf("list_events args = %s, want every calendar", raw)
		}
		out = append(out, [2]string{args.Start, args.End})
	}
	return out
}

// Calendar and weather questions are the common ones, so each turn arrives
// with the coming week's events and the forecast already looked up, and the
// model can answer in one call.
func TestTheWeeksEventsAndTheForecastArriveWithTheTurn(t *testing.T) {
	fake := newFakeOpenAI(t, text("resp_1", "Volleyball tryouts at three."))
	events, weather := weekOfEvents(), forecast()
	a, _ := newAgent(t, fake, nil, events, weather)

	if got := converse(t, a, "conv-1", "what's on this weekend"); got != "Volleyball tryouts at three." {
		t.Fatalf("reply = %q", got)
	}

	if n := len(fake.requests()); n != 1 {
		t.Fatalf("%d model requests, want the turn answered in one", n)
	}
	req := request(t, fake, 0)
	if got := transcript(req); !slices.Equal(got, []string{"user: what's on this weekend"}) {
		t.Errorf("transcript = %q, want only the person's words: no calls made for the model", got)
	}
	told := told(req)
	for _, want := range []string{"Volleyball tryouts", "flurries-then-sun", "2026-12-03"} {
		if !strings.Contains(told, want) {
			t.Errorf("Ziggy is told:\n%s\nwant it to include %q", told, want)
		}
	}
	if opening := contentText(inputItems(req)[0]["content"]); strings.Contains(opening, "Volleyball") || strings.Contains(opening, "flurries") {
		t.Errorf("the opening instructions carry this turn's lookups, so they'd change every turn and stop being cached:\n%s", opening)
	}
	// The clock is 22:30 on the 26th in Halifax but already the 27th in UTC,
	// so "today" here is the local date.
	if got := lookupRange(t, events); !slices.Equal(got, [][2]string{{"2026-11-26", "2026-12-03"}}) {
		t.Errorf("list_events ranges = %v, want one lookup from today (2026-11-26) through a week later (2026-12-03)", got)
	}
}

// Each turn looks again, so a later turn sees the dates and data of its own day.
func TestEachTurnLooksUpItsOwnWeek(t *testing.T) {
	fake := newFakeOpenAI(t, text("resp_1", "ok"), text("resp_2", "ok"))
	events := weekOfEvents()
	a, clk := newAgent(t, fake, nil, events, forecast())

	converse(t, a, "conv-1", "what's on")
	clk.Advance(24 * time.Hour)
	converse(t, a, "conv-1", "and now")

	if got := lookupRange(t, events); !slices.Equal(got, [][2]string{{"2026-11-26", "2026-12-03"}, {"2026-11-27", "2026-12-04"}}) {
		t.Errorf("list_events ranges = %v, want each turn to look up its own week", got)
	}
	if told := told(request(t, fake, 1)); !strings.Contains(told, "2026-12-04") {
		t.Errorf("the second turn is told:\n%s\nwant its own week, through 2026-12-04", told)
	}
}

// A lookup that fails says nothing up front, and the model can still make it.
func TestALookupThatFailsIsLeftForTheModelToTry(t *testing.T) {
	fake := newFakeOpenAI(t,
		calls("resp_1", fnCall{"call_1", "list_events", `{"start":"2026-11-27","end":"2026-11-27","calendar":null}`}),
		text("resp_2", "I can't reach the calendar."),
	)
	events := &recordingTool{name: "list_events", err: errors.New("calendar feed unreachable")}
	a, _ := newAgent(t, fake, nil, events, forecast())

	converse(t, a, "conv-1", "what's on tomorrow")

	told := told(request(t, fake, 0))
	if strings.Contains(told, "unreachable") {
		t.Errorf("Ziggy is told about a failed lookup:\n%s", told)
	}
	if !strings.Contains(told, "flurries-then-sun") {
		t.Errorf("Ziggy is told:\n%s\nwant the forecast that did load", told)
	}
	if n := len(events.calls()); n != 2 {
		t.Errorf("list_events ran %d times, want the failed lookup and then the model's own call", n)
	}
	if out := functionOutputs(t, request(t, fake, 1))["call_1"]; !strings.Contains(out, "unreachable") {
		t.Errorf("the model's list_events call returned %q, want the error for it to explain", out)
	}
}

// Only the calendar and the weather are looked up ahead; other tools run
// only when the model calls them.
func TestOtherToolsArentRunAhead(t *testing.T) {
	fake := newFakeOpenAI(t, text("resp_1", "ok"))
	events, weather := weekOfEvents(), forecast()
	hotTub := &recordingTool{name: "get_hot_tub", result: map[string]any{"temperatureF": 104}}
	a, _ := newAgent(t, fake, nil, events, weather, hotTub)

	converse(t, a, "conv-1", "hi")

	if len(events.calls()) != 1 || len(weather.calls()) != 1 {
		t.Errorf("list_events ran %d and get_weather %d times, want each once", len(events.calls()), len(weather.calls()))
	}
	if n := len(hotTub.calls()); n != 0 {
		t.Errorf("get_hot_tub ran %d times though the model never called it", n)
	}
}

// Without the calendar and weather tools there's nothing to look up, and
// Ziggy isn't told about lookups that never happened.
func TestNoLookupsAreMentionedWithoutTheTools(t *testing.T) {
	fake := newFakeOpenAI(t, text("resp_1", "ok"))
	a, _ := newAgent(t, fake, nil)

	converse(t, a, "conv-1", "hi")

	if told := told(request(t, fake, 0)); strings.Contains(told, "looked up") {
		t.Errorf("Ziggy is told about lookups with no tools to make them:\n%s", told)
	}
}

// With only the weather set up, the forecast still arrives on its own.
func TestTheForecastArrivesWithoutACalendarTool(t *testing.T) {
	fake := newFakeOpenAI(t, text("resp_1", "ok"))
	a, _ := newAgent(t, fake, nil, forecast())

	converse(t, a, "conv-1", "will it snow")

	told := told(request(t, fake, 0))
	if !strings.Contains(told, "flurries-then-sun") {
		t.Errorf("Ziggy is told:\n%s\nwant the forecast", told)
	}
	if strings.Contains(told, "list_events") {
		t.Errorf("Ziggy is told about calendar lookups with no calendar tool:\n%s", told)
	}
}

// A follow-up carries only its own lookups, not earlier turns' copies, which
// would be out of date and add up turn after turn.
func TestAFollowUpCarriesOnlyItsOwnLookups(t *testing.T) {
	fake := newFakeOpenAI(t, text("resp_1", "ok"), text("resp_2", "ok"))
	titles := []string{"Old dentist appointment", "New dentist appointment"}
	var turn int
	events := whileCalled{recordingTool: &recordingTool{name: "list_events"}}
	events.during = func() {
		events.result = map[string]any{"events": []map[string]any{{"calendar": "Family", "title": titles[turn], "start": "2026-11-28", "end": "2026-11-28", "allDay": true}}}
		turn++
	}
	a, clk := newAgent(t, fake, nil, events)

	converse(t, a, "conv-1", "what's on")
	clk.Advance(time.Minute)
	converse(t, a, "conv-1", "and saturday")

	told := told(request(t, fake, 1))
	if strings.Contains(told, titles[0]) || !strings.Contains(told, titles[1]) {
		t.Errorf("the follow-up is told:\n%s\nwant only this turn's lookup (%q), not the earlier one", told, titles[1])
	}
	if got := transcript(request(t, fake, 1)); !slices.Equal(got, []string{"user: what's on", "assistant: ok", "user: and saturday"}) {
		t.Errorf("follow-up transcript = %q, want the conversation so far", got)
	}
}

// jerseyAgent asks one question at noon on 2026-03-20 in Halifax while the
// Maple Leafs' latest game, which they won 4-2, started at start.
func jerseyAgent(t *testing.T, start time.Time) (opening, turn string) {
	t.Helper()
	fake := newFakeOpenAI(t, text("resp_1", "ok"))
	a, clk := newAgent(t, fake, func(o *agent.Options) {
		c := testConfig()
		c.Hockey = types.Hockey{Enabled: true, TeamAbbr: "TOR", TeamName: "Toronto Maple Leafs"}
		o.Config = func() types.Config { return c }
		o.Hockey = func() *types.HockeySnapshot {
			return &types.HockeySnapshot{TeamAbbr: "TOR", TeamName: "Toronto Maple Leafs", LatestGame: &types.HockeyGame{
				GameTime: start, IsFinal: true, TeamScore: 4, OpponentScore: 2}}
		}
	})
	clk.mu.Lock()
	clk.now = time.Date(2026, 3, 20, 12, 0, 0, 0, halifax(t))
	clk.mu.Unlock()
	converse(t, a, "conv-1", "hi")
	items := inputItems(request(t, fake, 0))
	return contentText(items[0]["content"]), told(request(t, fake, 0))
}

func TestZiggyKnowsHeWearsATeamsJerseyBecauseTheyWonYesterday(t *testing.T) {
	opening, turn := jerseyAgent(t, time.Date(2026, 3, 19, 23, 0, 0, 0, time.UTC))

	want := "your Toronto Maple Leafs jersey, because they won yesterday"
	if !strings.Contains(turn, want) {
		t.Errorf("the turn doesn't say %q:\n%s", want, turn)
	}
	if strings.Contains(opening, "won yesterday") || strings.Contains(opening, "your Toronto Maple Leafs jersey") {
		t.Errorf("the opening instructions say which jersey he wears today, which changes from day to day:\n%s", opening)
	}
}

func TestZiggyDoesNotWearAJerseyAfterAnOlderWin(t *testing.T) {
	_, turn := jerseyAgent(t, time.Date(2026, 3, 18, 23, 0, 0, 0, time.UTC))

	if strings.Contains(turn, "jersey, because") {
		t.Errorf("the turn puts Ziggy in a jersey two days after the win:\n%s", turn)
	}
}

const (
	darkKitchenSentence = "The kitchen lights are off, so your room is dark and your lamp is on."
	wokenLampSentence   = "Your room is dark and you turned your lamp on."
)

// roomTurn asks one question, by day or in quiet hours, while the kitchen
// lights are off or not as dark reports, and returns the instructions that
// open the request and the turn's message.
func roomTurn(t *testing.T, dark func() bool, quiet bool) (opening, turn string) {
	t.Helper()
	fake := newFakeOpenAI(t, text("resp_1", "ok"))
	a, clk := newAgent(t, fake, func(o *agent.Options) { o.RoomDark = dark })
	if !quiet {
		clk.Advance(16 * time.Hour) // 14:30, outside quiet hours
	}
	converse(t, a, "conv-1", "hi")
	items := inputItems(request(t, fake, 0))
	return contentText(items[0]["content"]), contentText(items[1]["content"])
}

var kitchenLights = map[string]func() bool{
	"lights off":     func() bool { return true },
	"lights on":      func() bool { return false },
	"not configured": nil,
}

func TestZiggyIsToldHisRoomIsDarkAndHisLampIsOnWhenTheKitchenLightsAreOff(t *testing.T) {
	opening, turn := roomTurn(t, kitchenLights["lights off"], false)

	if !strings.Contains(turn, darkKitchenSentence) {
		t.Errorf("the turn doesn't say %q:\n%s", darkKitchenSentence, turn)
	}
	if strings.Contains(opening, "lamp is on") || strings.Contains(opening, "room is dark") {
		t.Errorf("the opening instructions say the room is dark or the lamp is on right now, which changes from turn to turn:\n%s", opening)
	}
}

func TestZiggyIsToldNothingAboutLightsOrTheLampWhileHisRoomIsLitOrItIsNotKnown(t *testing.T) {
	for _, name := range []string{"lights on", "not configured"} {
		t.Run(name, func(t *testing.T) {
			_, turn := roomTurn(t, kitchenLights[name], false)

			for _, unwanted := range []string{"kitchen lights", "room is dark", "lamp"} {
				if strings.Contains(turn, unwanted) {
					t.Errorf("the turn says %q:\n%s", unwanted, turn)
				}
			}
		})
	}
}

// A turn in quiet hours means Ziggy got out of bed, so his room is dark and
// his lamp is on whatever the kitchen lights are.
func TestZiggyWokenInQuietHoursIsToldHisRoomIsDarkAndHeTurnedHisLampOn(t *testing.T) {
	for name, dark := range kitchenLights {
		t.Run(name, func(t *testing.T) {
			_, turn := roomTurn(t, dark, true)

			if !strings.Contains(turn, "got out of bed") || !strings.Contains(turn, wokenLampSentence) {
				t.Errorf("the turn doesn't say he got out of bed and %q:\n%s", wokenLampSentence, turn)
			}
			if strings.Contains(turn, "kitchen lights") {
				t.Errorf("the turn mentions the kitchen lights, which the dark room and lamp already cover:\n%s", turn)
			}
			if got := strings.Count(turn, "lamp"); got != 1 {
				t.Errorf("the turn mentions the lamp %d times, want once:\n%s", got, turn)
			}
		})
	}
}

func TestTheRoomAndLampDoNotChangeTheOpeningInstructions(t *testing.T) {
	for _, quiet := range []bool{false, true} {
		want, _ := roomTurn(t, kitchenLights["lights on"], quiet)
		for name, dark := range kitchenLights {
			if got, _ := roomTurn(t, dark, quiet); got != want {
				t.Errorf("quiet=%v, %s: the opening instructions differ from the lit room's, which would break the prompt cache", quiet, name)
			}
		}
	}
}

func TestZiggyKnowsHeHasALampInHisRoom(t *testing.T) {
	opening, _ := roomTurn(t, nil, false)

	if !strings.Contains(opening, "lamp") {
		t.Errorf("the opening instructions don't list the lamp among what is in his room:\n%s", opening)
	}
}
