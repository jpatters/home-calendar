package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/responses"
	"github.com/openai/openai-go/v3/shared"

	"github.com/jpatters/home-calendar/internal/hobbies"
	"github.com/jpatters/home-calendar/internal/types"
)

// inventTimeout bounds inventing a hobby, which thinks hard and isn't
// waited on by a voice device, unlike a turn.
const inventTimeout = 5 * time.Minute

// inventPrompt is what the hobby model is told; the hobbies Ziggy already
// has are added after it.
const inventPrompt = `You invent a new hobby for Ziggy and draw the prop he holds while doing it.
Ziggy is a cheerful little 8-bit person who lives in a cozy pixel room on a family's wall display, with a window, a calendar on the wall, a bed, a rug, and his hamster Biscuit in a cage on a shelf. Kids live in this home, so the hobby must be family friendly: something wholesome a little person could do indoors in his room, using a small prop he can hold. You'll be told whether he does it standing or sitting and where in the room; invent something that suits that.

Answer with:
- name: a short title for the hobby, 1 to 30 characters, like "Juggling".
- doing: a phrase in lower case (but with names like Biscuit capitalised), 1 to 60 characters, that completes "Ziggy is ...", like "juggling three beanbags".
- palette: 1 to 6 colours for the prop, each with a key from "1" to "6" and a colour as "#rrggbb". Pick cheerful colours that stand out against his warm-coloured room.
- frames: exactly 2 drawings of the prop, each exactly 10 rows of exactly 12 characters, one character per pixel: "." is transparent, "k" is the dark outline ink (#2b2233), and "1" to "6" are your palette colours. Use only keys that are in your palette. Draw at least 12 pixels in each frame. The two frames should differ slightly, so the prop animates when they alternate, like something moving or bobbing.

Ziggy is drawn on a grid 16 pixels wide and 28 tall, one character per pixel ("k" outline, "h" hair, "s" skin, "c" cheeks, "t" shirt, "p" pants, "b" shoes). Standing, he looks like this (row 0 at the top):
%s
Sitting, rows 22 to 24 are his folded legs instead and the grid ends there.
Your 12 by 10 prop is laid over him at columns 2 to 13 and rows 14 to 23: in front of his chest and hands when he stands, and on his lap when he sits. Draw the prop where it would be held and leave the rest transparent so he shows through. A hand holding it can be drawn in a palette colour of his skin, #f4c9a3.

Two props already drawn in this format show the scale and style. His guitar, standing, with palette 1 #e8772e, 2 #8e5c3a, 3 #f4c9a3:
%s
His book, sitting, with palette 1 #ffffff, 2 #9aa0ab, 3 #4f86c6:
%s`

// standingBody is Ziggy's standing grid, as sprites/character.ts draws it.
var standingBody = []string{
	"................",
	"................",
	"................",
	"................",
	"....kkkkkkkk....",
	"...khhhhhhhhk...",
	"..khhhhhhhhhhk..",
	"..khsssssssshk..",
	"..kssssssssssk..",
	"..kssksssskssk..",
	"..kssksssskssk..",
	"..kcssssssssck..",
	"..ksssskkssssk..",
	"...kssssssssk...",
	"....kkkkkkkk....",
	"......kssk......",
	"...kkttttttkk...",
	"..kttttttttttk..",
	".kttkttttttkttk.",
	".kttkttttttkttk.",
	".ksskttttttkssk.",
	"..kkkttttttkkk..",
	"....kppppppk....",
	"....kppkkppk....",
	"....kppkkppk....",
	"....kppkkppk....",
	"...kbbbkkbbbk...",
	"...kkkkkkkkkk...",
}

// The display's guitar and book, cropped to the prop's 12 by 10 box.
var (
	guitarExample = [][]string{
		{
			"...........2",
			"..........2.",
			".........2..",
			"........2...",
			"..k11k..2...",
			".k11111k2...",
			"k111k1111k3.",
			"k11111111k..",
			".k11111k....",
			"..kkkkk.....",
		},
		{
			"...........2",
			"..........2.",
			".........2..",
			"........2...",
			"..k11k..2...",
			".k11111k2.3.",
			"k111k1111k..",
			"k11111111k..",
			".k11111k....",
			"..kkkkk.....",
		},
	}
	bookExample = [][]string{
		{
			"............",
			"............",
			"............",
			"............",
			"............",
			"k1111kk1111k",
			"k1221kk1221k",
			"31111kk11113",
			"333333333333",
			"............",
		},
		{
			"............",
			"............",
			"............",
			"............",
			"............",
			"k1111kk1111k",
			"k1221kk1111k",
			"31111kk12213",
			"333333333333",
			"............",
		},
	}
)

// inventInstructions is the prompt with the grids drawn in.
func inventInstructions() string {
	return fmt.Sprintf(inventPrompt, grid(standingBody), frames(guitarExample), frames(bookExample))
}

func grid(rows []string) string { return strings.Join(rows, "\n") }

func frames(fs [][]string) string {
	var b strings.Builder
	for i, f := range fs {
		if i > 0 {
			b.WriteString("\n")
		}
		fmt.Fprintf(&b, "Frame %d:\n%s", i+1, grid(f))
	}
	return b.String()
}

// takenHobbies tells the model which hobbies Ziggy already has and how he
// does the new one.
func takenHobbies(existing []types.InventedHobby, w way) string {
	names := append([]string{}, hobbies.Drawn...)
	for _, h := range existing {
		names = append(names, h.Name)
	}
	return fmt.Sprintf("Ziggy already has these hobbies, so invent something different from all of them: %s. He does this new one %s, %s.",
		strings.Join(names, ", "), postureWords[w.posture], spotWords[w.spot])
}

// way is how Ziggy does a hobby: his posture and where in the room.
type way struct{ posture, spot string }

// ways in the order they're chosen when equally used.
var ways = []way{
	{"stand", "middle"}, {"sit", "rug"}, {"stand", "window"},
	{"sit", "window"}, {"stand", "rug"}, {"sit", "middle"},
}

var (
	postureWords = map[string]string{"stand": "standing up", "sit": "sitting cross-legged on the floor"}
	spotWords    = map[string]string{"rug": "on the rug", "window": "by the window", "middle": "in the middle of the room"}
)

// leastUsedWay picks how the next hobby is done, so his hobbies spread
// around the room instead of all landing where the model likes best.
func leastUsedWay(existing []types.InventedHobby) way {
	used := map[way]int{}
	for _, h := range existing {
		used[way{h.Posture, h.Spot}]++
	}
	best := ways[0]
	for _, w := range ways[1:] {
		if used[w] < used[best] {
			best = w
		}
	}
	return best
}

var inventRow = map[string]any{"type": "string", "pattern": "^[.k1-6]{12}$"}

// inventSchema is the strict structured output the hobby model answers in.
var inventSchema = map[string]any{
	"type":                 "object",
	"additionalProperties": false,
	"required":             []string{"name", "doing", "palette", "frames"},
	"properties": map[string]any{
		"name":  map[string]any{"type": "string"},
		"doing": map[string]any{"type": "string"},
		"palette": map[string]any{
			"type":     "array",
			"minItems": 1,
			"maxItems": 6,
			"items": map[string]any{
				"type":                 "object",
				"additionalProperties": false,
				"required":             []string{"key", "color"},
				"properties": map[string]any{
					"key":   map[string]any{"type": "string", "enum": []string{"1", "2", "3", "4", "5", "6"}},
					"color": map[string]any{"type": "string", "pattern": "^#[0-9a-fA-F]{6}$"},
				},
			},
		},
		"frames": map[string]any{
			"type":     "array",
			"minItems": 2,
			"maxItems": 2,
			"items": map[string]any{
				"type":     "array",
				"minItems": 10,
				"maxItems": 10,
				"items":    inventRow,
			},
		},
	},
}

// InventHobby asks the hobby model to invent a hobby unlike the drawn ones
// and existing, and draw its prop. A drawing that can't be kept is a
// *hobbies.InvalidError. The result has no ID or Created; the store gives
// it those.
func (a *Agent) InventHobby(ctx context.Context, existing []types.InventedHobby) (types.InventedHobby, error) {
	if !a.capabilities().Ready {
		return types.InventedHobby{}, errNotReady
	}
	ctx, cancel := context.WithTimeout(ctx, inventTimeout)
	defer cancel()
	cfg := a.opts.Config()
	how := leastUsedWay(existing)
	params := responses.ResponseNewParams{
		Model:     cfg.Agent.HobbyModel,
		Reasoning: shared.ReasoningParam{Effort: shared.ReasoningEffortHigh},
		Store:     openai.Bool(false),
		Text: responses.ResponseTextConfigParam{Format: responses.ResponseFormatTextConfigUnionParam{
			OfJSONSchema: &responses.ResponseFormatTextJSONSchemaConfigParam{
				Name:   "hobby",
				Schema: inventSchema,
				Strict: openai.Bool(true),
			},
		}},
		Input: responses.ResponseNewParamsInputUnion{OfInputItemList: responses.ResponseInputParam{
			message(responses.EasyInputMessageRoleDeveloper, inventInstructions()),
			message(responses.EasyInputMessageRoleUser, takenHobbies(existing, how)),
		}},
	}
	resp, err := a.respond(ctx, params, func(string, string) {}, func() {})
	if err != nil {
		return types.InventedHobby{}, err
	}
	var out strings.Builder
	for _, item := range resp.Output {
		if item.Type != "message" {
			continue
		}
		for _, c := range item.AsMessage().Content {
			if c.Type == "output_text" {
				out.WriteString(c.Text)
			}
		}
	}
	var drawn struct {
		Name    string `json:"name"`
		Doing   string `json:"doing"`
		Palette []struct {
			Key   string `json:"key"`
			Color string `json:"color"`
		} `json:"palette"`
		Frames [][]string `json:"frames"`
	}
	if err := json.Unmarshal([]byte(out.String()), &drawn); err != nil {
		return types.InventedHobby{}, fmt.Errorf("agent: hobby model's answer isn't a drawing: %w", err)
	}
	h := types.InventedHobby{
		Name:    drawn.Name,
		Doing:   drawn.Doing,
		Posture: how.posture,
		Spot:    how.spot,
		Palette: map[string]string{},
		Frames:  drawn.Frames,
	}
	for _, sw := range drawn.Palette {
		h.Palette[sw.Key] = sw.Color
	}
	if err := hobbies.Validate(h); err != nil {
		return types.InventedHobby{}, err
	}
	return h, nil
}
