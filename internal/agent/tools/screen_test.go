package tools_test

import (
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"testing"
	"unicode"

	"github.com/jpatters/home-calendar/internal/agent"
	"github.com/jpatters/home-calendar/internal/agent/tools"
	"github.com/jpatters/home-calendar/internal/types"
)

// wallScreen stands in for the server's screen, which lives in a package
// that imports this one: it keeps the card on show.
type wallScreen struct {
	mu   sync.Mutex
	card *types.ScreenCard
}

func (s *wallScreen) Show(c types.ScreenCard) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.card = &c
}

func (s *wallScreen) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.card = nil
}

func (s *wallScreen) shown() *types.ScreenCard {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.card
}

func screenDeps(t *testing.T) (tools.Deps, *wallScreen) {
	t.Helper()
	d := baseDeps(t)
	screen := &wallScreen{}
	d.Screen = screen
	return d, screen
}

func cardArgs(title, markdown string) string {
	b, _ := json.Marshal(map[string]any{"title": title, "markdown": markdown})
	return string(b)
}

func isSentence(s string) bool {
	r := []rune(s)
	return len(r) > 1 && unicode.IsUpper(r[0]) && strings.HasSuffix(s, ".")
}

func TestShowOnScreenPutsTheCardOnTheDisplay(t *testing.T) {
	d, screen := screenDeps(t)

	out := mustCall(t, d, "show_on_screen", cardArgs("White cake", "## Ingredients\n- 2 cups flour"))

	if out != `{"shown":true}` {
		t.Errorf("result = %s, want shown", out)
	}
	got := screen.shown()
	if got == nil || got.Title != "White cake" || got.Markdown != "## Ingredients\n- 2 cups flour" {
		t.Errorf("card = %+v, want the title and markdown", got)
	}
}

func TestShowOnScreenLeavesOutSourcesButKeepsLinksAndPictures(t *testing.T) {
	d, screen := screenDeps(t)

	mustCall(t, d, "show_on_screen", cardArgs("White cake", "Bake at 350°F ([sallysbakingaddiction.com](https://sallysbakingaddiction.com/white-cake/?utm_source=openai)) until golden ([a.com](https://a.com/x), [Cake (baking)](https://en.wikipedia.org/wiki/Cake_(baking))).\uE200cite\uE202turn0search0\uE201\n\n![White cake](https://example.com/cake.jpg)\n\nSee [the full recipe](https://example.com/recipe)."))

	want := "Bake at 350°F until golden.\n\n![White cake](https://example.com/cake.jpg)\n\nSee [the full recipe](https://example.com/recipe)."
	if got := screen.shown(); got == nil || got.Markdown != want {
		t.Errorf("card = %+v, want markdown %q", got, want)
	}
}

func TestShowOnScreenReplacesTheCardAlreadyThere(t *testing.T) {
	d, screen := screenDeps(t)

	mustCall(t, d, "show_on_screen", cardArgs("First", "one"))
	mustCall(t, d, "show_on_screen", cardArgs("Second", "two"))

	if got := screen.shown(); got == nil || got.Title != "Second" {
		t.Errorf("card = %+v, want the second", got)
	}
}

func TestShowOnScreenRefusesACardWithNothingToShow(t *testing.T) {
	for name, args := range map[string]string{
		"blank title":    cardArgs("  ", "- dishes"),
		"blank markdown": cardArgs("Chores", " \n "),
		"only a source":  cardArgs("Chores", " ([chores.example](https://chores.example/list))"),
	} {
		t.Run(name, func(t *testing.T) {
			d, screen := screenDeps(t)

			err := mustFail(t, d, "show_on_screen", args)

			if !isSentence(err.Error()) {
				t.Errorf("err = %q, want a sentence", err)
			}
			if got := screen.shown(); got != nil {
				t.Errorf("card = %+v, want nothing shown", got)
			}
		})
	}
}

func TestShowOnScreenRefusesMarkdownOver12KB(t *testing.T) {
	d, screen := screenDeps(t)

	err := mustFail(t, d, "show_on_screen", cardArgs("Too long", strings.Repeat("a", 12<<10+1)))

	if !isSentence(err.Error()) || !strings.Contains(err.Error(), "12 KB") {
		t.Errorf("err = %q, want a sentence naming the 12 KB limit", err)
	}
	if got := screen.shown(); got != nil {
		t.Errorf("card shown with %d bytes of markdown, want none", len(got.Markdown))
	}
	mustCall(t, d, "show_on_screen", cardArgs("Just fits", strings.Repeat("a", 12<<10)))
	if got := screen.shown(); got == nil {
		t.Error("a card of exactly 12 KB wasn't shown")
	}
	mustCall(t, d, "show_on_screen", cardArgs("Fits without its source", strings.Repeat("a", 12<<10)+" ([a.com](https://a.com/x))"))
	if got := screen.shown(); got == nil || got.Title != "Fits without its source" {
		t.Error("a card of 12 KB plus its source wasn't shown")
	}
}

func TestShowOnScreenTrimsTheTitle(t *testing.T) {
	d, screen := screenDeps(t)

	mustCall(t, d, "show_on_screen", cardArgs("  White cake \n", "- flour"))

	if got := screen.shown(); got == nil || got.Title != "White cake" {
		t.Errorf("card = %+v, want the title trimmed", got)
	}
}

func TestShowOnScreenAsksForConciseCards(t *testing.T) {
	d, _ := screenDeps(t)
	for _, tool := range tools.All(d) {
		if tool.Name() != "show_on_screen" {
			continue
		}
		schema, _ := json.Marshal(tool.Schema())
		if !strings.Contains(string(schema), "concise") || !strings.Contains(string(schema), "12 KB") {
			t.Errorf("show_on_screen's markdown parameter = %s, want it to ask for a concise card within 12 KB", schema)
		}
		return
	}
	t.Fatal("show_on_screen is not offered")
}

func TestCloseScreenTakesTheCardDown(t *testing.T) {
	d, screen := screenDeps(t)
	mustCall(t, d, "show_on_screen", cardArgs("Chores", "- dishes"))

	out := mustCall(t, d, "close_screen", `{}`)

	if out != `{"closed":true}` {
		t.Errorf("result = %s, want closed", out)
	}
	if got := screen.shown(); got != nil {
		t.Errorf("card = %+v, want none", got)
	}
	if again := mustCall(t, d, "close_screen", `{}`); again != `{"closed":true}` {
		t.Errorf("closing with nothing shown = %s, want closed", again)
	}
}

func TestScreenToolsAreOnlyOfferedWithAScreen(t *testing.T) {
	names := func(d tools.Deps) []string {
		var out []string
		for _, tool := range tools.All(d) {
			out = append(out, tool.Name())
		}
		return out
	}
	withScreen, _ := screenDeps(t)
	for _, name := range []string{"show_on_screen", "close_screen"} {
		if !slices.Contains(names(withScreen), name) {
			t.Errorf("%s not offered with a screen", name)
		}
		if slices.Contains(names(baseDeps(t)), name) {
			t.Errorf("%s offered without a screen", name)
		}
	}
}

func TestRunCodeCannotReachTheScreen(t *testing.T) {
	d, _ := screenDeps(t)
	var run agent.Tool
	for _, tool := range tools.All(d) {
		if tool.Name() == "run_code" {
			run = tool
		}
	}
	if run == nil {
		t.Fatal("run_code is not offered")
	}
	for _, name := range []string{"show_on_screen", "close_screen"} {
		if got, err := runCode(t, run, "return typeof "+name+";"); err != nil || got != `"undefined"` {
			t.Errorf("typeof %s in code = %s, %v; want undefined", name, got, err)
		}
		if strings.Contains(run.Description(), name) {
			t.Errorf("run_code's description offers %s", name)
		}
	}
}
