package server

import (
	"context"
	"errors"
	"log"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/jpatters/home-calendar/internal/homeassistant"
	"github.com/jpatters/home-calendar/internal/timers"
	"github.com/jpatters/home-calendar/internal/types"
)

// Ziggy's timers and reminders live in the timers store. A loop brings them
// up to date every second: a timer whose end has come is saved as ended first
// and only then queued to be announced, so a crash or restart can lose an
// announcement but never make one twice. One announcer says the queued ones
// on the chosen voice device, one after another (Home Assistant answers an
// announcement once it has been said, so they never overlap), trying a busy
// or failing device again a few times over about a minute.

const (
	// timerCheckEvery is how often the timers are brought up to date.
	timerCheckEvery = time.Second
	// announceTries is how many times an announcement is tried.
	announceTries = 4
	// defaultAnnounceRetry is the first wait before an announcement is tried
	// again; each later wait is one more of it (10 s, 20 s, 30 s).
	defaultAnnounceRetry = 10 * time.Second
)

// announceWait is how long to wait before try number i+1, i counting from 1.
func announceWait(base time.Duration, i int) time.Duration {
	return base * time.Duration(i)
}

// timerHolder is the timers as Ziggy's tools and the displays see them. Every
// change is broadcast as a timers frame with the whole list.
type timerHolder struct {
	store *timers.Store
	hub   *Hub
	now   func() time.Time
	// mu orders changes with their broadcasts.
	mu sync.Mutex
}

// Set sets a timer that ends at due.
func (h *timerHolder) Set(label, message string, due time.Time) (types.Timer, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	t, err := h.store.Add(label, message, due, h.now())
	if err != nil {
		return types.Timer{}, err
	}
	h.broadcast()
	return t, nil
}

// List returns every timer, running and ended.
func (h *timerHolder) List() []types.Timer { return h.store.List() }

// Cancel removes a timer, running or ended.
func (h *timerHolder) Cancel(id string) (types.Timer, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	t, err := h.store.Cancel(id)
	if err != nil {
		return types.Timer{}, err
	}
	h.broadcast()
	return t, nil
}

// Dismiss removes an ended timer.
func (h *timerHolder) Dismiss(id string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if err := h.store.Dismiss(id); err != nil {
		return err
	}
	h.broadcast()
	return nil
}

// tick ends the timers whose end has come and removes old ones, broadcasting
// any change, and returns the timers that ended.
func (h *timerHolder) tick() []types.Timer {
	h.mu.Lock()
	defer h.mu.Unlock()
	ended, removed, err := h.store.Tick(h.now())
	if err != nil {
		log.Printf("timers: %v", err)
		return nil
	}
	for _, t := range removed {
		if t.Ended.IsZero() {
			log.Printf("timers: %s (due %s) ended more than %s ago while the server was down; removed without announcing it", t.ID, t.Due.Format(time.RFC3339), timers.MaxLate)
		}
	}
	if len(ended) > 0 || len(removed) > 0 {
		h.broadcast()
	}
	return ended
}

// stillEnded reports whether the timer with id is still there as an ended
// timer, so not dismissed, cancelled or removed.
func (h *timerHolder) stillEnded(id string) bool {
	list := h.store.List()
	i := slices.IndexFunc(list, func(t types.Timer) bool { return t.ID == id })
	return i >= 0 && !list[i].Ended.IsZero()
}

// Current is the list as the displays are told it.
func (h *timerHolder) Current() *types.Timers {
	return &types.Timers{Now: h.now(), Timers: h.store.List()}
}

func (h *timerHolder) broadcast() {
	h.hub.Broadcast(Frame{Type: "timers", Timers: h.Current()})
}

// runTimers brings the timers up to date at once and then every every until
// ctx ends, queueing the ones that end to be announced.
func (s *Server) runTimers(ctx context.Context, every time.Duration) {
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		for _, t := range s.timers.tick() {
			s.queueAnnouncement(t)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func (s *Server) queueAnnouncement(t types.Timer) {
	s.announceMu.Lock()
	s.announceQueue = append(s.announceQueue, t)
	s.announceMu.Unlock()
	select {
	case s.announceReady <- struct{}{}:
	default:
	}
}

func (s *Server) nextAnnouncement() (types.Timer, bool) {
	s.announceMu.Lock()
	defer s.announceMu.Unlock()
	if len(s.announceQueue) == 0 {
		return types.Timer{}, false
	}
	t := s.announceQueue[0]
	s.announceQueue = s.announceQueue[1:]
	return t, true
}

// runAnnouncer says the queued announcements one after another until ctx
// ends; any still queued then are dropped.
func (s *Server) runAnnouncer(ctx context.Context, retry time.Duration) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-s.announceReady:
		}
		for t, ok := s.nextAnnouncement(); ok && ctx.Err() == nil; t, ok = s.nextAnnouncement() {
			s.announce(ctx, t, retry)
		}
	}
}

// announce says that t ended on the chosen voice device, trying again after
// a refusal (such as a device that is busy announcing something else) or a
// failure to reach Home Assistant, up to announceTries times. It doesn't try
// again when the announcement may have been made (ErrUnconfirmed), or when
// Home Assistant rejected the token (repeated failed sign-ins can get this
// server banned). Before every try it checks that the timer is still shown
// as ended, and skips one that was dismissed, cancelled or removed since.
func (s *Server) announce(ctx context.Context, t types.Timer, retry time.Duration) {
	message := timers.Announcement(t)
	for try := 1; ; try++ {
		if !s.timers.stillEnded(t.ID) {
			log.Printf("timers: %s ended; not announced, as it was dismissed, cancelled or removed", t.ID)
			return
		}
		ha := s.secrets.HomeAssistant()
		device := s.cfg.Get().Agent.AnnounceDevice
		switch {
		case ha.URL == "" || ha.Token == "":
			log.Printf("timers: %s ended; not announced, as Home Assistant isn't connected", t.ID)
			return
		case device == "":
			log.Printf("timers: %s ended; not announced, as no voice device is chosen", t.ID)
			return
		case !homeassistant.IsSatelliteID(device):
			log.Printf("timers: %s ended; not announced, as %q isn't exactly one voice device", t.ID, device)
			return
		}
		err := homeassistant.New(ha.URL, ha.Token).Announce(ctx, device, message)
		switch {
		case err == nil:
			log.Printf("timers: %s ended; announced on %s", t.ID, device)
			return
		case ctx.Err() != nil:
			return
		case errors.Is(err, homeassistant.ErrUnconfirmed), errors.Is(err, homeassistant.ErrBadToken):
			log.Printf("timers: %s ended; announcing on %s: %v", t.ID, device, err)
			return
		case try == announceTries:
			log.Printf("timers: %s ended; gave up announcing on %s after %d tries: %v", t.ID, device, try, err)
			return
		}
		wait := announceWait(retry, try)
		log.Printf("timers: %s ended; announcing on %s: %v; trying again in %s", t.ID, device, err, wait)
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

func (s *Server) handleGetTimers(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.timers.Current())
}

// handleDismissTimer removes an ended timer, as a tap on it on the display
// does.
func (s *Server) handleDismissTimer(w http.ResponseWriter, r *http.Request) {
	err := s.timers.Dismiss(r.PathValue("id"))
	switch {
	case errors.Is(err, timers.ErrNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, timers.ErrRunning):
		writeError(w, http.StatusConflict, err.Error())
	case err != nil:
		log.Printf("timers: dismiss: %v", err)
		writeError(w, http.StatusInternalServerError, "The timer couldn't be dismissed.")
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

// handleGetSatellites lists Home Assistant's voice devices, for choosing the
// one that announces timers.
func (s *Server) handleGetSatellites(w http.ResponseWriter, r *http.Request) {
	ha := s.secrets.HomeAssistant()
	if ha.URL == "" || ha.Token == "" {
		writeError(w, http.StatusConflict, "Home Assistant isn't connected.")
		return
	}
	list, err := homeassistant.New(ha.URL, ha.Token).Satellites(r.Context())
	if err != nil {
		writeError(w, http.StatusBadGateway, sentence(err.Error()))
		return
	}
	writeJSON(w, http.StatusOK, list)
}
