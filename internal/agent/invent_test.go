package agent_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jpatters/home-calendar/internal/agent"
	"github.com/jpatters/home-calendar/internal/hobbies"
	"github.com/jpatters/home-calendar/internal/types"
)

var beanbagFrames = [][]string{
	{
		"....11......",
		"...1111.....",
		"....11......",
		"..........2.",
		".........222",
		"..........2.",
		"............",
		".3..........",
		"333.........",
		".3..kk..kk..",
	},
	{
		"......22....",
		".....2222...",
		"......22....",
		"..1.........",
		".111........",
		"..1.........",
		"............",
		".........3..",
		"........333.",
		"..kk..kk.3..",
	},
}

// drawing is the JSON the hobby model answers with.
type drawing struct {
	Name    string     `json:"name"`
	Doing   string     `json:"doing"`
	Palette []swatch   `json:"palette"`
	Frames  [][]string `json:"frames"`
}

type swatch struct {
	Key   string `json:"key"`
	Color string `json:"color"`
}

func beanbags() drawing {
	return drawing{
		Name:    "Juggling",
		Doing:   "juggling three beanbags",
		Palette: []swatch{{"1", "#d83b3b"}, {"2", "#4f86c6"}, {"3", "#f2c14e"}},
		Frames:  beanbagFrames,
	}
}

func (d drawing) reply() scripted {
	raw, _ := json.Marshal(d)
	return text("resp_hobby", string(raw))
}

func hobbyConfig() types.Config {
	c := testConfig()
	c.Agent.HobbyModel = "gpt-hobby"
	return c
}

func TestAnInventedHobbyComesFromTheModelsDrawing(t *testing.T) {
	fake := newFakeOpenAI(t, beanbags().reply())
	a, _ := newAgent(t, fake, func(o *agent.Options) { o.Config = hobbyConfig })

	h, err := a.InventHobby(context.Background(), nil)
	if err != nil {
		t.Fatalf("InventHobby: %v", err)
	}

	if h.Name != "Juggling" || h.Doing != "juggling three beanbags" || h.Posture != "stand" || h.Spot != "middle" {
		t.Errorf("hobby = %+v", h)
	}
	want := map[string]string{"1": "#d83b3b", "2": "#4f86c6", "3": "#f2c14e"}
	if fmt.Sprint(h.Palette) != fmt.Sprint(want) {
		t.Errorf("palette = %v, want %v", h.Palette, want)
	}
	if fmt.Sprint(h.Frames) != fmt.Sprint(beanbagFrames) {
		t.Errorf("frames = %v", h.Frames)
	}
}

func TestInventingAsksTheHobbyModelHardForADrawingWithNoTools(t *testing.T) {
	fake := newFakeOpenAI(t, beanbags().reply())
	a, _ := newAgent(t, fake, func(o *agent.Options) { o.Config = hobbyConfig })
	existing := []types.InventedHobby{{ID: "i1", Name: "Knitting"}, {ID: "i2", Name: "Origami"}}

	if _, err := a.InventHobby(context.Background(), existing); err != nil {
		t.Fatalf("InventHobby: %v", err)
	}

	req := request(t, fake, 0)
	if req["model"] != "gpt-hobby" {
		t.Errorf("model = %v, want the hobby model", req["model"])
	}
	if effort := asJSON(req["reasoning"]); !strings.Contains(effort, `"effort":"high"`) {
		t.Errorf("reasoning = %s, want high effort", effort)
	}
	if req["store"] != false {
		t.Errorf("store = %v, want false", req["store"])
	}
	if tools, _ := req["tools"].([]any); len(tools) != 0 {
		t.Errorf("tools = %v, want none", tools)
	}
	format, _ := req["text"].(map[string]any)["format"].(map[string]any)
	if format["type"] != "json_schema" || format["strict"] != true {
		t.Errorf("text.format = %s, want a strict json_schema", asJSON(format))
	}
	prompt := told(req) + "\n" + strings.Join(transcript(req), "\n")
	for _, name := range []string{"Knitting", "Origami", "reading", "video games", "painting", "guitar"} {
		if !strings.Contains(prompt, name) {
			t.Errorf("prompt doesn't name %q as taken", name)
		}
	}
}

// Left to choose, the model put every hobby on the rug sitting down, so Ziggy
// picks the way he does the new one: whichever posture and spot his
// hobbies use least.
func TestANewHobbyIsDoneWherePosturesAndSpotsAreLeastUsed(t *testing.T) {
	fake := newFakeOpenAI(t, beanbags().reply())
	a, _ := newAgent(t, fake, func(o *agent.Options) { o.Config = hobbyConfig })
	existing := []types.InventedHobby{
		{ID: "i1", Name: "Knitting", Posture: "sit", Spot: "rug"},
		{ID: "i2", Name: "Yo-yo", Posture: "stand", Spot: "middle"},
	}

	h, err := a.InventHobby(context.Background(), existing)
	if err != nil {
		t.Fatalf("InventHobby: %v", err)
	}

	if h.Posture != "stand" || h.Spot != "window" {
		t.Errorf("hobby is done %s at %s, want standing by the window", h.Posture, h.Spot)
	}
	if asked := strings.Join(transcript(request(t, fake, 0)), "\n"); !strings.Contains(asked, "standing up, by the window") {
		t.Errorf("request says %q, want the model told he does it standing by the window", asked)
	}
}

func TestAnInvalidDrawingIsRefusedWithASentence(t *testing.T) {
	cases := map[string]func(*drawing){
		"wrong size":     func(d *drawing) { d.Frames = [][]string{d.Frames[0][:9], d.Frames[1]} },
		"unknown char":   func(d *drawing) { d.Frames[0] = append([]string{"....11....x."}, d.Frames[0][1:]...) },
		"missing colour": func(d *drawing) { d.Palette = d.Palette[:2] },
	}
	for name, edit := range cases {
		t.Run(name, func(t *testing.T) {
			d := beanbags()
			d.Frames = [][]string{append([]string{}, beanbagFrames[0]...), append([]string{}, beanbagFrames[1]...)}
			edit(&d)
			fake := newFakeOpenAI(t, d.reply())
			a, _ := newAgent(t, fake, func(o *agent.Options) { o.Config = hobbyConfig })

			_, err := a.InventHobby(context.Background(), nil)

			var invalid *hobbies.InvalidError
			if !errors.As(err, &invalid) {
				t.Fatalf("err = %v, want an InvalidError", err)
			}
			if msg := invalid.Error(); !strings.HasSuffix(msg, ".") || msg[0] < 'A' || msg[0] > 'Z' {
				t.Errorf("error %q is not a sentence", msg)
			}
		})
	}
}

func TestAReplyThatIsNotADrawingIsAnError(t *testing.T) {
	fake := newFakeOpenAI(t, text("resp_1", "I'd like to take up juggling!"))
	a, _ := newAgent(t, fake, nil)

	if _, err := a.InventHobby(context.Background(), nil); err == nil {
		t.Error("InventHobby = nil error, want the reply refused")
	}
}

func TestInventingReadsTheDrawingAsItStreamsWhenTheCompletedResponseListsNoOutput(t *testing.T) {
	raw, _ := json.Marshal(beanbags())
	item := fmt.Sprintf(`{"type":"message","id":"msg_1","role":"assistant","status":"completed","content":[{"type":"output_text","text":%q,"annotations":[]}]}`, raw)
	fake := newFakeOpenAI(t, scripted{events: []string{
		`{"type":"response.created","sequence_number":0,"response":{"id":"resp_1","object":"response","created_at":1764200000,"status":"in_progress","model":"gpt-test","output":[]}}`,
		fmt.Sprintf(`{"type":"response.output_item.done","sequence_number":0,"output_index":0,"item":%s}`, item),
		`{"type":"response.completed","sequence_number":0,"response":{"id":"resp_1","object":"response","created_at":1764200000,"status":"completed","model":"gpt-test","output":[]}}`,
	}})
	a, _ := newAgent(t, fake, nil)

	h, err := a.InventHobby(context.Background(), nil)
	if err != nil {
		t.Fatalf("InventHobby: %v", err)
	}
	if h.Name != "Juggling" {
		t.Errorf("hobby = %+v", h)
	}
}

func TestInventingIsNotHeldToATurnsTimeLimit(t *testing.T) {
	release := make(chan struct{})
	time.AfterFunc(300*time.Millisecond, func() { close(release) })
	s := beanbags().reply()
	s.holdAfter, s.release = 1, release
	fake := newFakeOpenAI(t, s)
	a, _ := newAgent(t, fake, func(o *agent.Options) { o.Timeout = 50 * time.Millisecond })

	if _, err := a.InventHobby(context.Background(), nil); err != nil {
		t.Errorf("InventHobby: %v, want it to outlast a turn's time limit", err)
	}
}

func TestInventingNeedsZiggyToBeSetUp(t *testing.T) {
	fake := newFakeOpenAI(t, beanbags().reply())
	a, _ := newAgent(t, fake, func(o *agent.Options) { o.Ready = false })

	if _, err := a.InventHobby(context.Background(), nil); err == nil {
		t.Error("InventHobby = nil error, want it refused without a credential")
	}
	if n := len(fake.requests()); n != 0 {
		t.Errorf("model received %d requests, want none", n)
	}
}

// inventedHobbyTime advances clk to the next quarter hour Ziggy spends on
// invented hobby id, in Halifax with the default quiet hours.
func inventedHobbyTime(t *testing.T, clk *clock, id string) {
	t.Helper()
	loc := halifax(t)
	for range 96 * 7 {
		if agent.ActivityAt(clk.Now().In(loc), "22:00", "07:00", []string{id}) == id {
			return
		}
		clk.Advance(15 * time.Minute)
	}
	t.Fatalf("no quarter hour in a week was spent on %s", id)
}

func TestZiggyIsToldHeWasDoingHisInventedHobby(t *testing.T) {
	fake := newFakeOpenAI(t, text("resp_1", "ok"))
	invented := []types.InventedHobby{{ID: "i1", Name: "Juggling", Doing: "juggling three beanbags"}}
	a, clk := newAgent(t, fake, func(o *agent.Options) {
		o.Hobbies = func() []types.InventedHobby { return invented }
	})
	inventedHobbyTime(t, clk, "i1")

	converse(t, a, "conv-1", "what are you up to")

	items := inputItems(request(t, fake, 0))
	if turn := contentText(items[1]["content"]); !strings.Contains(turn, "Until a moment ago you were juggling three beanbags.") {
		t.Errorf("turn begins %q, want the invented hobby", turn)
	}
	opening := contentText(items[0]["content"])
	if strings.Contains(opening, "Juggling") || strings.Contains(opening, "beanbags") {
		t.Error("the opening instructions name an invented hobby, which would break the prompt cache when one is added")
	}
	if !strings.Contains(opening, "Now and then you take up a new hobby of your own and draw it yourself.") {
		t.Error("the persona doesn't say Ziggy invents hobbies")
	}
}
