package server

import (
	"net/http"
	"sync"
	"time"

	"github.com/jpatters/home-calendar/internal/types"
)

// screen is the card shown on the wall displays, held in memory only. Every
// change is broadcast as a screen frame: with the card when one is shown,
// without one when it's closed.
type screen struct {
	hub *Hub
	now func() time.Time

	// mu orders changes, and the times they're dated, with their broadcasts.
	mu   sync.Mutex
	card *types.ScreenCard
}

// Show puts card on the screen, replacing any card there, dated now.
func (s *screen) Show(card types.ScreenCard) {
	s.mu.Lock()
	defer s.mu.Unlock()
	card.At = s.now()
	s.card = &card
	shown := card
	s.hub.Broadcast(Frame{Type: "screen", Screen: &shown})
}

// Close takes the card down. It is broadcast even when nothing was shown,
// so every display agrees.
func (s *screen) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.card = nil
	s.hub.Broadcast(Frame{Type: "screen"})
}

// Current returns the card on the screen, or nil.
func (s *screen) Current() *types.ScreenCard {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.card == nil {
		return nil
	}
	c := *s.card
	return &c
}

// handleCloseScreen closes the card, as a display's X does.
func (s *Server) handleCloseScreen(w http.ResponseWriter, r *http.Request) {
	s.screen.Close()
	w.WriteHeader(http.StatusNoContent)
}
