package agent

import (
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/openai/openai-go/v3/responses"
)

// turnTiming logs where a turn's time went: each model call (with when its
// first text arrived and how much was cached) and each tool.
type turnTiming struct {
	start time.Time
	steps []string
}

func newTurnTiming() *turnTiming { return &turnTiming{start: time.Now()} }

// modelTiming times one model call.
type modelTiming struct {
	t       *turnTiming
	start   time.Time
	firstAt time.Duration
}

func (t *turnTiming) model() *modelTiming { return &modelTiming{t: t, start: time.Now()} }

func (m *modelTiming) wrote() {
	if m.firstAt == 0 {
		m.firstAt = time.Since(m.start)
	}
}

// done records the call, with how much of its input came from the prompt
// cache when resp reports it.
func (m *modelTiming) done(resp *responses.Response) {
	var notes []string
	if m.firstAt > 0 {
		notes = append(notes, "text at "+seconds(m.firstAt))
	}
	if resp != nil && resp.Usage.InputTokens > 0 {
		notes = append(notes, fmt.Sprintf("%d of %d cached", resp.Usage.InputTokensDetails.CachedTokens, resp.Usage.InputTokens))
	}
	step := "model " + seconds(time.Since(m.start))
	if len(notes) > 0 {
		step += " (" + strings.Join(notes, ", ") + ")"
	}
	m.t.steps = append(m.t.steps, step)
}

func (t *turnTiming) tool(name string, took time.Duration) {
	t.steps = append(t.steps, fmt.Sprintf("%s %s", name, seconds(took)))
}

func (t *turnTiming) log() {
	log.Printf("agent: turn %s: %s", seconds(time.Since(t.start)), strings.Join(t.steps, ", "))
}

func seconds(d time.Duration) string {
	if d < time.Second {
		return fmt.Sprintf("%dms", d.Milliseconds())
	}
	return fmt.Sprintf("%.1fs", d.Seconds())
}
