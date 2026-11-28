// Package dadjoke fetches dad jokes from icanhazdadjoke.com for Ziggy to tell
// once in a while.
package dadjoke

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"math/rand/v2"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	// DefaultURL returns a random joke.
	DefaultURL = "https://icanhazdadjoke.com/"
	// The site asks for a User-Agent naming the app with a contact URL.
	userAgent = "home-calendar/1.0 (+https://github.com/jpatters/home-calendar)"
	// OneIn is how many turns there are for each joke on average.
	OneIn = 10
)

// Teller keeps a dad joke ready, so telling one never waits on the site.
type Teller struct {
	url    string
	roll   func() bool
	client *http.Client

	mu       sync.Mutex
	ready    string
	fetching bool
}

// New returns a Teller fetching jokes from url that tells one when roll says
// so; a nil roll tells one on about one turn in OneIn. It starts fetching the
// first joke straight away.
func New(url string, roll func() bool) *Teller {
	if roll == nil {
		roll = func() bool { return rand.N(OneIn) == 0 }
	}
	t := &Teller{url: url, roll: roll, client: &http.Client{Timeout: 5 * time.Second}}
	t.mu.Lock()
	t.refill()
	t.mu.Unlock()
	return t
}

// Maybe returns a joke to tell this turn, or "" when the roll says no or no
// joke is ready. A joke is told once. Every turn without a joke ready, lucky
// or not, fetches one in the background.
func (t *Teller) Maybe() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	defer t.refill()
	if !t.roll() {
		return ""
	}
	j := t.ready
	t.ready = ""
	return j
}

// refill fetches a joke in the background unless one is ready or on its way.
// The caller holds mu.
func (t *Teller) refill() {
	if t.ready != "" || t.fetching {
		return
	}
	t.fetching = true
	go func() {
		j, err := t.fetch(context.Background())
		if err != nil {
			log.Printf("dadjoke: %v", err)
		}
		t.mu.Lock()
		t.ready, t.fetching = j, false
		t.mu.Unlock()
	}()
}

func (t *Teller) fetch(ctx context.Context) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, t.url, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", userAgent)
	resp, err := t.client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("status %s", resp.Status)
	}
	var body struct {
		Joke string `json:"joke"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return "", fmt.Errorf("decoding joke: %w", err)
	}
	return strings.TrimSpace(body.Joke), nil
}
