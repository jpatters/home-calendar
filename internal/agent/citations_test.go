package agent_test

import (
	"context"
	"strings"
	"sync"
	"testing"
)

// said plays a turn whose reply the model writes in pieces, and returns what
// was streamed to be spoken, the reply, and what the wall display shows.
func said(t *testing.T, pieces ...string) (spoken, reply, shown string) {
	t.Helper()
	fake := newFakeOpenAI(t, written("resp_1", pieces...))
	a, _ := newAgent(t, fake, nil)
	var mu sync.Mutex
	var out strings.Builder
	reply, err := a.Converse(context.Background(), "conv-1", "What's the weather in Paris?", func(s string) {
		mu.Lock()
		out.WriteString(s)
		mu.Unlock()
	}, nil)
	if err != nil {
		t.Fatalf("Converse: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	return strings.TrimSpace(out.String()), reply, a.Snapshot().Reply
}

func TestSourcesAreNotSpokenOrShown(t *testing.T) {
	for _, tc := range []struct {
		name   string
		pieces []string
		want   string
	}{
		{
			"a citation at the end",
			[]string{"It's 5°C in Paris today. ([weather.com](https://weather.com/paris?utm_source=openai))"},
			"It's 5°C in Paris today.",
		},
		{
			"a citation written in pieces",
			[]string{"It's 5°C in Paris today. ", "(", "[weath", "er.com](https://", "weather.com/paris?utm_source=openai", ")", ")"},
			"It's 5°C in Paris today.",
		},
		{
			"a citation mid-sentence",
			[]string{"It's 5°C in Paris ([weather.com](https://weather.com/paris)) and sunny ([bbc.com](https://bbc.com/w))."},
			"It's 5°C in Paris and sunny.",
		},
		{
			"several citations in one bracket",
			[]string{"Rain today ([a.com](https://a.com/x?utm_source=openai), [b.com](https://b.com/y)). Bye."},
			"Rain today. Bye.",
		},
		{
			"a citation whose URL has brackets",
			[]string{"It's a city ([Wikipedia](https://en.wikipedia.org/wiki/Paris_(France)?utm_source=openai)). Bye."},
			"It's a city. Bye.",
		},
		{
			"a citation marker that never closes",
			[]string{"It's 5°C in Paris today.\ue200 " + strings.Repeat("Really. ", 40)},
			"It's 5°C in Paris today. " + strings.TrimSpace(strings.Repeat("Really. ", 40)),
		},
		{
			"a markdown link",
			[]string{"The bakery opens at nine, says [their site](https://bakery.example/hours)."},
			"The bakery opens at nine, says.",
		},
		{
			"a bare URL",
			[]string{"Their hours are on https://bakery.example/hours", "."},
			"Their hours are on.",
		},
		{
			"a reply that ends partway through a citation",
			[]string{"It's 5°C in Paris today. ([weather.com](https://weather"},
			"It's 5°C in Paris today.",
		},
		{
			"a reply that ends partway through a URL",
			[]string{"Their hours are on https://"},
			"Their hours are on",
		},
		{
			"a reply that ends partway through citation markers",
			[]string{"It's 5°C in Paris today.\ue200cite\ue202turn0"},
			"It's 5°C in Paris today.",
		},
		{
			"citation markers",
			[]string{"It's 5°C in Paris today.\ue200cite\ue202turn0", "search0\ue201"},
			"It's 5°C in Paris today.",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			spoken, reply, shown := said(t, tc.pieces...)

			if spoken != tc.want {
				t.Errorf("spoken = %q, want %q", spoken, tc.want)
			}
			if reply != tc.want {
				t.Errorf("reply = %q, want %q", reply, tc.want)
			}
			if shown != tc.want {
				t.Errorf("display shows %q, want %q", shown, tc.want)
			}
		})
	}
}

func TestBracketsAndWordsThatAreNotSourcesAreSpoken(t *testing.T) {
	pieces := []string{"The game is at 7 (", "Eastern) [s", "ic], h", "appy holidays, see ya (and h", "ttps too).", " [", "("}
	want := strings.Join(pieces, "")

	spoken, reply, shown := said(t, pieces...)

	if spoken != want || reply != want || shown != want {
		t.Errorf("spoken = %q, reply = %q, shown = %q, want %q", spoken, reply, shown, want)
	}
}
