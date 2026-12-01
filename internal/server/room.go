package server

import (
	"net/http"
	"strings"
	"sync"

	"github.com/jpatters/home-calendar/internal/homeassistant"
	"github.com/jpatters/home-calendar/internal/types"
)

// room is the state of Ziggy's room, held in memory only. It follows the
// kitchen lights: dark when they are off, lit otherwise, and lit whenever the
// lights' state isn't known. Every change is broadcast as a room frame.
type room struct {
	hub *Hub

	// mu orders changes with their broadcasts.
	mu   sync.Mutex
	dark bool
}

// roomDark applies the rule for the room: dark when at least one chosen light
// reports a state and every one that does is not on; lit when any is on, when
// the connection is down, and when none is known (none has reported, or each
// is unavailable or unknown).
func roomDark(states map[string]string, connected bool) bool {
	if !connected {
		return false
	}
	reporting := false
	for _, state := range states {
		switch state {
		case "on":
			return false
		case "unavailable", "unknown":
		default:
			reporting = true
		}
	}
	return reporting
}

// Update sets the room from the chosen lights' states and whether they were
// read over a working connection, and broadcasts it if the room changed.
func (r *room) Update(states map[string]string, connected bool) {
	dark := roomDark(states, connected)
	r.mu.Lock()
	defer r.mu.Unlock()
	if dark == r.dark {
		return
	}
	r.dark = dark
	r.hub.Broadcast(Frame{Type: "room", Room: &types.Room{Dark: dark}})
}

// Dark reports whether the room is dark.
func (r *room) Dark() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.dark
}

// Current returns the room as the display is told it.
func (r *room) Current() *types.Room {
	return &types.Room{Dark: r.Dark()}
}

// applyRoomLights points the lights watcher at the chosen lights on the
// saved Home Assistant, restarting it only when either changed. With no Home
// Assistant or no lights it watches nothing and the room is lit.
func (s *Server) applyRoomLights() {
	s.lightsMu.Lock()
	defer s.lightsMu.Unlock()
	ha := s.secrets.HomeAssistant()
	ids := s.cfg.Get().Agent.RoomLights
	key := ""
	if ha.URL != "" && ha.Token != "" && len(ids) > 0 {
		key = strings.Join(append([]string{ha.URL, ha.Token}, ids...), "\x00")
	}
	if key == s.lightsWatching {
		return
	}
	s.lightsWatching = key
	s.watcher.Stop()
	s.room.Update(nil, false)
	if key != "" {
		s.watcher.Start(s.rootCtx, homeassistant.New(ha.URL, ha.Token), ids)
	}
}

// lightEntry is a light or switch Home Assistant offers for the room.
type lightEntry struct {
	EntityID string `json:"entityId"`
	Name     string `json:"name"`
	Area     string `json:"area"`
}

// handleGetRoomLights lists the lights and switches exposed to Assist, for
// choosing which ones light Ziggy's room.
func (s *Server) handleGetRoomLights(w http.ResponseWriter, r *http.Request) {
	ha := s.secrets.HomeAssistant()
	if ha.URL == "" || ha.Token == "" {
		writeError(w, http.StatusConflict, "Home Assistant isn't connected.")
		return
	}
	devices, err := homeassistant.New(ha.URL, ha.Token).Devices(r.Context())
	if err != nil {
		writeError(w, http.StatusBadGateway, sentence(err.Error()))
		return
	}
	lights := []lightEntry{}
	for _, d := range devices {
		if domain, _, _ := strings.Cut(d.EntityID, "."); domain == "light" || domain == "switch" {
			lights = append(lights, lightEntry{EntityID: d.EntityID, Name: d.Name, Area: d.Area})
		}
	}
	writeJSON(w, http.StatusOK, lights)
}
