package agent

import (
	"fmt"
	"log"
	"strings"
	"time"
)

// turnTiming logs where a turn's time went: each model call (with when its
// first text arrived) and each tool.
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

func (m *modelTiming) done() {
	step := "model " + seconds(time.Since(m.start))
	if m.firstAt > 0 {
		step += " (text at " + seconds(m.firstAt) + ")"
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
