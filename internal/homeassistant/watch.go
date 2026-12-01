package homeassistant

import (
	"context"
	"errors"
	"log"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/coder/websocket/wsjson"
)

const (
	defaultRetryMin  = time.Second
	defaultRetryMax  = time.Minute
	defaultPingEvery = 30 * time.Second
)

// WatcherOptions configures a Watcher. Zero values for RetryMin, RetryMax and
// PingEvery fall back to 1 second, 1 minute and 30 seconds.
type WatcherOptions struct {
	// OnChange receives the state of each watched entity that exists, by
	// entity id, and true whenever the connection is up and something about
	// those states changed, including the first time. It receives nil and
	// false when a working connection is lost. It is called from one
	// goroutine at a time and never after Stop returns.
	OnChange func(states map[string]string, connected bool)
	// RetryMin and RetryMax bound the wait between attempts to connect: it
	// starts at RetryMin, doubles after each failure and starts again after
	// a connection that worked.
	RetryMin, RetryMax time.Duration
	// PingEvery is how often a quiet connection is checked; one that doesn't
	// answer within that time is dropped and reconnected.
	PingEvery time.Duration
}

// Watcher keeps the states of some entities current over one long-lived
// connection that only reads: it subscribes to their changes and never sends
// a command that could change anything.
type Watcher struct {
	opts WatcherOptions

	// mu guards cancel and done, the running watch if there is one.
	mu     sync.Mutex
	cancel context.CancelFunc
	done   chan struct{}
}

func NewWatcher(o WatcherOptions) *Watcher {
	if o.RetryMin <= 0 {
		o.RetryMin = defaultRetryMin
	}
	if o.RetryMax < o.RetryMin {
		o.RetryMax = max(defaultRetryMax, o.RetryMin)
	}
	if o.PingEvery <= 0 {
		o.PingEvery = defaultPingEvery
	}
	if o.OnChange == nil {
		o.OnChange = func(map[string]string, bool) {}
	}
	return &Watcher{opts: o}
}

// Start watches entityIDs through c until ctx ends or Stop is called,
// replacing any watch already running. With no entities it only stops.
func (w *Watcher) Start(ctx context.Context, c *Client, entityIDs []string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.stop()
	if len(entityIDs) == 0 {
		return
	}
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	w.cancel, w.done = cancel, done
	ids := slices.Clone(entityIDs)
	go func() {
		defer close(done)
		w.run(ctx, c, ids)
	}()
}

// Stop ends the watch and waits for it to finish. It does nothing when no
// watch is running.
func (w *Watcher) Stop() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.stop()
}

func (w *Watcher) stop() {
	if w.cancel == nil {
		return
	}
	w.cancel()
	<-w.done
	w.cancel, w.done = nil, nil
}

// run connects and watches, again and again with a growing wait, until ctx
// ends. A lost connection is expected, not exceptional, so each one is logged
// and retried. A rejected token is not retried: repeated failed logins can get
// the server's address banned, so run reports the state as unknown and returns,
// and the watch stays idle until Start is called again.
func (w *Watcher) run(ctx context.Context, c *Client, ids []string) {
	delay := w.opts.RetryMin
	up := false
	for ctx.Err() == nil {
		err := c.watch(ctx, ids, w.opts.PingEvery, func(states map[string]string) {
			up = true
			delay = w.opts.RetryMin
			w.opts.OnChange(states, true)
		})
		if ctx.Err() != nil {
			return
		}
		if errors.Is(err, ErrBadToken) {
			log.Printf("homeassistant: watching %v: %v; not trying again until restarted", ids, err)
			w.opts.OnChange(nil, false)
			return
		}
		log.Printf("homeassistant: watching %v: %v", ids, err)
		if up {
			up = false
			w.opts.OnChange(nil, false)
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		delay = min(delay*2, w.opts.RetryMax)
	}
}

// watch signs in, subscribes to changes of ids and calls onStates with the
// states of the ids that exist each time they change, until the connection
// fails or ctx ends. It sends nothing but the subscription and pings.
func (c *Client) watch(ctx context.Context, ids []string, pingEvery time.Duration, onStates func(map[string]string)) error {
	setup, cancelSetup := context.WithTimeout(ctx, callTimeout)
	defer cancelSetup()
	conn, err := c.connect(setup)
	if err != nil {
		return err
	}
	defer conn.close()
	id := conn.nextID
	if err := conn.command(setup, map[string]any{"type": "subscribe_entities", "entity_ids": ids}, nil); err != nil {
		return err
	}

	ctx, cancel := context.WithCancel(ctx)
	pinged := make(chan struct{})
	go func() {
		defer close(pinged)
		conn.keepAlive(ctx, pingEvery)
	}()
	defer func() {
		cancel()
		<-pinged
	}()

	states := map[string]string{}
	first := true
	for {
		var msg struct {
			ID    int    `json:"id"`
			Type  string `json:"type"`
			Event struct {
				Added   map[string]entityState `json:"a"`
				Changed map[string]struct {
					Plus entityState `json:"+"`
				} `json:"c"`
				Removed []string `json:"r"`
			} `json:"event"`
		}
		if err := wsjson.Read(ctx, conn.ws, &msg); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return errors.New("lost the connection to Home Assistant")
		}
		if msg.ID != id || msg.Type != "event" {
			continue
		}
		changed := first
		first = false
		set := func(entityID string, st entityState) {
			if st.State != nil && states[entityID] != *st.State {
				states[entityID] = *st.State
				changed = true
			}
		}
		for entityID, st := range msg.Event.Added {
			set(entityID, st)
		}
		for entityID, diff := range msg.Event.Changed {
			set(entityID, diff.Plus)
		}
		for _, entityID := range msg.Event.Removed {
			if _, ok := states[entityID]; ok {
				delete(states, entityID)
				changed = true
			}
		}
		if changed {
			onStates(maps.Clone(states))
		}
	}
}

// entityState is an entity in subscribe_entities' compact form; a change
// carries the state only when it differs.
type entityState struct {
	State *string `json:"s"`
}

// keepAlive pings the connection every interval until ctx ends and drops it
// when a ping isn't answered in that time, which ends the read watching it.
func (c *conn) keepAlive(ctx context.Context, every time.Duration) {
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		pingCtx, cancel := context.WithTimeout(ctx, every)
		err := c.ws.Ping(pingCtx)
		cancel()
		if err != nil {
			c.close()
			return
		}
	}
}
