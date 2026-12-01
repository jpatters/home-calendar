package tools_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jpatters/home-calendar/internal/agent"
	"github.com/jpatters/home-calendar/internal/agent/tools"
)

// lookup is a read-only tool that answers with a fixed result or error and
// remembers the arguments it was called with.
type lookup struct {
	name   string
	result any
	err    error
	mu     sync.Mutex
	args   []string
}

func (l *lookup) Name() string        { return l.name }
func (l *lookup) Description() string { return "Looks up " + l.name }
func (l *lookup) Schema() map[string]any {
	return map[string]any{"type": "object", "properties": map[string]any{}}
}
func (l *lookup) Call(ctx context.Context, args json.RawMessage) (any, error) {
	l.mu.Lock()
	l.args = append(l.args, string(args))
	l.mu.Unlock()
	return l.result, l.err
}

func runCode(t *testing.T, tool agent.Tool, code string) (string, error) {
	t.Helper()
	args, _ := json.Marshal(map[string]string{"code": code})
	res, err := tool.Call(context.Background(), args)
	if err != nil {
		return "", err
	}
	b, err := json.Marshal(res)
	if err != nil {
		t.Fatalf("result does not marshal: %v", err)
	}
	return string(b), nil
}

func TestRunCodeCombinesSeveralLookupsInOneCall(t *testing.T) {
	weather := &lookup{name: "get_weather", result: struct {
		High int `json:"high"`
	}{3}}
	events := &lookup{name: "list_events", result: map[string]any{"events": []map[string]any{{"title": "Hockey"}, {"title": "Dentist"}}}}
	run := tools.RunCode([]agent.Tool{weather, events}, time.Second)

	got, err := runCode(t, run, `
		const w = await get_weather();
		const e = await list_events({start: "2026-11-28", end: "2026-11-29"});
		return {high: w.high, titles: e.events.map(x => x.title)};`)

	if err != nil {
		t.Fatalf("run_code: %v", err)
	}
	if got != `{"high":3,"titles":["Hockey","Dentist"]}` {
		t.Errorf("result = %s, want the combined lookups", got)
	}
	if len(events.args) != 1 || !sameJSON(events.args[0], `{"start":"2026-11-28","end":"2026-11-29"}`) {
		t.Errorf("list_events called with %v, want the code's arguments", events.args)
	}
	if len(weather.args) != 1 || weather.args[0] != `{}` {
		t.Errorf("get_weather called with %v, want an empty arguments object", weather.args)
	}
}

func sameJSON(a, b string) bool {
	var x, y any
	return json.Unmarshal([]byte(a), &x) == nil && json.Unmarshal([]byte(b), &y) == nil && reflect.DeepEqual(x, y)
}

func TestRunCodeRunsCodeWrittenWithoutAwait(t *testing.T) {
	run := tools.RunCode([]agent.Tool{&lookup{name: "get_pool", result: map[string]any{"temp": 27.5}}}, time.Second)

	got, err := runCode(t, run, `return get_pool().temp > 25 ? "warm" : "cold";`)

	if err != nil || got != `"warm"` {
		t.Errorf("result = %s, %v; want \"warm\"", got, err)
	}
}

func TestRunCodeLetsCodeCatchALookupsFailure(t *testing.T) {
	run := tools.RunCode([]agent.Tool{&lookup{name: "get_weather", err: errors.New("the weather service is down")}}, time.Second)

	got, err := runCode(t, run, `try { return await get_weather(); } catch (e) { return "no weather: " + e.message; }`)

	if err != nil || got != `"no weather: the weather service is down"` {
		t.Errorf("result = %s, %v; want the caught failure", got, err)
	}
}

func TestRunCodeReportsWhatWentWrong(t *testing.T) {
	failing := &lookup{name: "get_weather", err: errors.New("the weather service is down")}
	for _, c := range []struct {
		name, code, want string
	}{
		{"an uncaught lookup failure", `return get_weather();`, "the weather service is down"},
		{"a syntax error", `return {;`, "SyntaxError"},
		{"a thrown error", `throw new Error("no such day");`, "no such day"},
		{"an oversized result", `return "x".repeat(1000000);`, "too large"},
		{"a promise that never settles", `await new Promise(() => {});`, "never finished"},
		{"a thrown value that can't be described", `throw Object.create(null);`, "can't be described"},
		{"a thrown value whose description fails", `throw {toString() { throw new Error("boom"); }};`, "can't be described"},
		{"a lookup called too many times", `for (;;) await get_pool();`, "too many lookups"},
		{"a lookup called too many times despite its failures", `for (;;) { try { await get_pool(); } catch (_) {} }`, "too many lookups"},
		{"a lookup given too much", `return get_pool({q: "a".repeat(100000)});`, "arguments are too large"},
	} {
		t.Run(c.name, func(t *testing.T) {
			run := tools.RunCode([]agent.Tool{failing, &lookup{name: "get_pool", result: 27}}, time.Second)
			if _, err := runCode(t, run, c.code); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("error = %v, want one mentioning %q", err, c.want)
			}
		})
	}
}

func TestRunCodeStopsCodeThatRunsTooLong(t *testing.T) {
	run := tools.RunCode(nil, 100*time.Millisecond)

	start := time.Now()
	_, err := runCode(t, run, `while (true) {}`)

	if err == nil || !strings.Contains(err.Error(), "too long") {
		t.Errorf("error = %v, want one saying the code ran too long", err)
	}
	if took := time.Since(start); took > 2*time.Second {
		t.Errorf("run_code took %v, want it stopped near its time limit", took)
	}
}

func TestRunCodeStopsWhenTheTurnIsCancelled(t *testing.T) {
	run := tools.RunCode(nil, time.Minute)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	start := time.Now()
	_, err := run.Call(ctx, json.RawMessage(`{"code":"while (true) {}"}`))

	if err == nil || !strings.Contains(err.Error(), "stopped") || time.Since(start) > 2*time.Second {
		t.Errorf("error = %v after %v, want the code stopped soon after the turn was cancelled", err, time.Since(start))
	}
}

func TestRunCodeDoesntStartOnceTheTurnIsCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := tools.RunCode(nil, time.Second).Call(ctx, json.RawMessage(`{"code":"return 1;"}`))

	if err == nil || !strings.Contains(err.Error(), "stopped") {
		t.Errorf("error = %v, want the code stopped", err)
	}
}

// Undoing deep recursion through built-ins outlasts the interpreter's own
// time limit.
func TestRunCodeStopsDeepRecursionThroughBuiltIns(t *testing.T) {
	run := tools.RunCode(nil, time.Second)

	start := time.Now()
	_, err := runCode(t, run, `function f() { [1].map(f); } f();`)

	if err == nil || time.Since(start) > 4*time.Second {
		t.Errorf("error = %v after %v, want the code stopped soon after its limit", err, time.Since(start))
	}
}

func TestRunCodeReturnsAResultJustUnderItsLimitWhateverItHolds(t *testing.T) {
	run := tools.RunCode(nil, time.Second)

	got, err := runCode(t, run, `return "<&>".repeat(5000);`)

	var text string
	if err != nil || json.Unmarshal([]byte(got), &text) != nil || text != strings.Repeat("<&>", 5000) {
		t.Errorf("error = %v (result %d bytes), want the result", err, len(got))
	}
}

func TestRunCodeIsOfferedWithOnlyTheLookups(t *testing.T) {
	d, _ := googleDeps(t)
	d.Memories = memoryStore(t)
	lists, _ := listDeps(t)
	d.Lists = lists.Lists
	d.Diary = diaryStore(t)
	var run agent.Tool
	for _, tool := range tools.All(d) {
		if tool.Name() == "run_code" {
			run = tool
		}
	}
	if run == nil {
		t.Fatal("run_code is not offered")
	}
	for _, name := range []string{"list_events", "get_weather", "get_scores", "get_tides", "get_hot_tub", "get_pool", "list_devices", "get_lists", "get_diary"} {
		if !strings.Contains(run.Description(), name) {
			t.Errorf("run_code's description doesn't offer %s:\n%s", name, run.Description())
		}
	}
	for _, name := range []string{"create_event", "update_event", "delete_event", "control_device", "set_hot_tub_target",
		"set_pool_target", "remember", "update_memory", "forget", "name_voice", "add_to_list", "check_off", "run_code"} {
		if got, err := runCode(t, run, "return typeof "+name+";"); err != nil || got != `"undefined"` {
			t.Errorf("typeof %s in code = %s, %v; want undefined", name, got, err)
		}
	}
}

func TestRunCodeReadsWhatARealLookupReturns(t *testing.T) {
	d, _ := listDeps(t)
	var run agent.Tool
	for _, tool := range tools.All(d) {
		if tool.Name() == "run_code" {
			run = tool
		}
	}

	got, err := runCode(t, run, `const {lists} = await get_lists(); return lists.flatMap(l => l.items.map(i => l.name + ": " + i.title));`)

	if err != nil || got != `["Groceries: Milk","Groceries: Eggs"]` {
		t.Errorf("result = %s, %v; want the shared list's items", got, err)
	}
}

func TestRunCodeGivesNullForAResultThatIsntData(t *testing.T) {
	run := tools.RunCode(nil, time.Second)

	got, err := runCode(t, run, `return () => 1;`)

	if err != nil || got != "null" {
		t.Errorf("result = %s, %v; want null", got, err)
	}
}

func TestRunCodeCanChangeWhatALookupReturned(t *testing.T) {
	events := &lookup{name: "list_events", result: map[string]any{"events": []string{"Hockey"}}}
	run := tools.RunCode([]agent.Tool{events}, time.Second)

	got, err := runCode(t, run, `const e = (await list_events()).events; e.push("Dentist"); e[0] = "Practice"; return e;`)

	if err != nil || got != `["Practice","Dentist"]` {
		t.Errorf("result = %s, %v; want the changed list", got, err)
	}
}

// The time limit is far beyond how long the code takes to use too much, so a
// memory error shows the memory limit stopped it.
func TestRunCodeStopsCodeThatUsesTooMuchMemoryWithoutHarmingTheServer(t *testing.T) {
	run := tools.RunCode(nil, 30*time.Second)

	for _, code := range []string{
		`const a = []; for (;;) a.push("x".repeat(1e6) + a.length);`,
		`return new Array(2**31).fill(0).length;`,
	} {
		if _, err := runCode(t, run, code); err == nil || !strings.Contains(err.Error(), "memory") {
			t.Errorf("%s: error = %v, want one saying the code used too much memory", code, err)
		}
	}
}
