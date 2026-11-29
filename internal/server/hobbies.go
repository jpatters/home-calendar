package server

import (
	"context"
	"errors"
	"log"
	"net/http"
	"time"

	"github.com/jpatters/home-calendar/internal/agent"
	"github.com/jpatters/home-calendar/internal/hobbies"
	"github.com/jpatters/home-calendar/internal/types"
)

// Ziggy invents a hobby overnight about once a week, and a grown-up can ask
// for one from admin. Every change to the hobbies is broadcast as a hobbies
// frame. Only one invention runs at a time, whoever asked for it.

const (
	// inventCheckEvery is how often the schedule checks whether a hobby is
	// due.
	inventCheckEvery = 30 * time.Minute
	// inventAfter is how old the newest invented hobby must be before
	// another is invented on schedule.
	inventAfter = 7 * 24 * time.Hour
	// inventRetryAfter is how long after a scheduled attempt the next may be
	// made, so a failure is tried again the next night, not every check.
	inventRetryAfter = 20 * time.Hour
)

func (s *Server) handleListHobbies(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string][]types.InventedHobby{"hobbies": s.hobbies.List()})
}

func (s *Server) handleDeleteHobby(w http.ResponseWriter, r *http.Request) {
	err := s.hobbies.Delete(r.PathValue("id"))
	switch {
	case errors.Is(err, hobbies.ErrNotFound):
		writeError(w, http.StatusNotFound, err.Error())
		return
	case err != nil:
		log.Printf("hobbies: delete: %v", err)
		writeError(w, http.StatusInternalServerError, "The hobby couldn't be deleted.")
		return
	}
	s.broadcastHobbies()
	w.WriteHeader(http.StatusNoContent)
}

// handleInventHobby invents a hobby now and answers with it once it's kept,
// which can take minutes.
func (s *Server) handleInventHobby(w http.ResponseWriter, r *http.Request) {
	if !s.agent.Snapshot().Ready {
		writeError(w, http.StatusServiceUnavailable, "Ziggy isn't set up yet. Sign in with ChatGPT or add an OpenAI API key first.")
		return
	}
	if !s.inventing.CompareAndSwap(false, true) {
		writeError(w, http.StatusConflict, "Ziggy is already inventing a hobby.")
		return
	}
	defer s.inventing.Store(false)
	// The household's root context, not the request's: a hobby that's
	// already being drawn is kept even if the admin page is closed.
	h, err := s.inventHobby(s.rootCtx)
	if err != nil {
		log.Printf("hobbies: inventing on request failed: %v", err)
		var invalid *hobbies.InvalidError
		if errors.As(err, &invalid) {
			writeError(w, http.StatusBadGateway, "Ziggy's hobby didn't work out: "+invalid.Error())
			return
		}
		writeError(w, http.StatusBadGateway, "Ziggy couldn't invent a hobby. Please try again.")
		return
	}
	log.Printf("hobbies: Ziggy invented %q (%s) on request", h.Name, h.ID)
	writeJSON(w, http.StatusOK, h)
}

// scheduleHobbies checks every every whether a hobby is due, until ctx ends.
func (s *Server) scheduleHobbies(ctx context.Context, every time.Duration) {
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			s.inventIfDue(ctx)
		}
	}
}

// inventIfDue invents a hobby when Ziggy is on and set up, it's quiet hours,
// the newest invented hobby is at least inventAfter old (or there is none),
// and the last scheduled attempt was over inventRetryAfter ago. The attempt
// is recorded first, so a failure waits for the next night.
func (s *Server) inventIfDue(ctx context.Context) {
	if !s.inventing.CompareAndSwap(false, true) {
		return
	}
	defer s.inventing.Store(false)
	cfg := s.cfg.Get()
	now := s.now()
	if !cfg.Agent.Enabled || !s.agent.Snapshot().Ready || !agent.InQuietHours(now.In(time.Local), cfg.Agent.QuietStart, cfg.Agent.QuietEnd) {
		return
	}
	if list := s.hobbies.List(); len(list) > 0 && now.Sub(list[len(list)-1].Created) < inventAfter {
		return
	}
	if now.Sub(s.hobbies.LastAttempt()) <= inventRetryAfter {
		return
	}
	if err := s.hobbies.MarkAttempt(now); err != nil {
		log.Printf("hobbies: inventing on schedule skipped: %v", err)
		return
	}
	h, err := s.inventHobby(ctx)
	if err != nil {
		log.Printf("hobbies: inventing on schedule failed: %v", err)
		return
	}
	log.Printf("hobbies: Ziggy invented %q (%s) overnight", h.Name, h.ID)
}

// inventHobby has Ziggy invent a hobby, keeps it and broadcasts the change.
// The caller holds s.inventing.
func (s *Server) inventHobby(ctx context.Context) (types.InventedHobby, error) {
	drawn, err := s.agent.InventHobby(ctx, s.hobbies.List())
	if err != nil {
		return types.InventedHobby{}, err
	}
	h, err := s.hobbies.Add(drawn)
	if err != nil {
		return types.InventedHobby{}, err
	}
	s.broadcastHobbies()
	return h, nil
}

func (s *Server) broadcastHobbies() {
	list := s.hobbies.List()
	s.hub.Broadcast(Frame{Type: "hobbies", Hobbies: &list})
}
