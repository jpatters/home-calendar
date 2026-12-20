package tools

import (
	"context"
	"errors"
	"regexp"
	"strings"

	"github.com/jpatters/home-calendar/internal/agent"
	"github.com/jpatters/home-calendar/internal/types"
)

// Screen is the card on the wall display. Show replaces whatever card is
// there; Close takes it down, and is fine when nothing is shown.
type Screen interface {
	Show(card types.ScreenCard)
	Close()
}

// maxCardMarkdown bounds a card's markdown.
const maxCardMarkdown = 12 << 10

// citation matches the sources web search writes into its answers: inline,
// like " ([site](https://...))" or " ([a](u), [b](v))", where a URL may
// hold one level of brackets, or as private-use markers.
var citation = regexp.MustCompile(`\s*\((?:\[[^\]\n]*\]\([^()\s]*(?:\([^()\s]*\)[^()\s]*)*\)[,; ]*)+\)|\x{E200}[^\x{E201}]*\x{E201}`)

type showOnScreenArgs struct {
	Title    string `json:"title"`
	Markdown string `json:"markdown"`
}

func showOnScreen(d Deps) agent.Tool {
	return tool[showOnScreenArgs]{
		name:        "show_on_screen",
		description: "Show something on the wall display as a large card people can read and scroll, replacing any card already there: recipes, instructions, lists, comparisons, schedules, explanations or pictures. It stays up until someone closes it.",
		schema: object(map[string]any{
			"title":    prop("string", "A short title for the card."),
			"markdown": prop("string", "What the card shows, in markdown, kept concise: the essentials first, with headings, bullet or numbered lists and tables where they help. Images only as ![alt](https://...) with direct image URLs from what you found; no HTML. At most 12 KB."),
		}),
		fn: func(ctx context.Context, a showOnScreenArgs) (any, error) {
			title := strings.TrimSpace(a.Title)
			markdown := citation.ReplaceAllString(a.Markdown, "")
			switch {
			case title == "":
				return nil, errors.New("The card needs a title.")
			case strings.TrimSpace(markdown) == "":
				return nil, errors.New("The card needs something to show.")
			case len(markdown) > maxCardMarkdown:
				return nil, errors.New("That's too much for one card; keep it concise and under 12 KB.")
			}
			d.Screen.Show(types.ScreenCard{Title: title, Markdown: markdown})
			return map[string]bool{"shown": true}, nil
		},
	}
}

func closeScreen(d Deps) agent.Tool {
	return tool[noArgs]{
		name:        "close_screen",
		description: "Take down the card on the wall display.",
		schema:      object(map[string]any{}),
		fn: func(ctx context.Context, _ noArgs) (any, error) {
			d.Screen.Close()
			return map[string]bool{"closed": true}, nil
		},
	}
}
