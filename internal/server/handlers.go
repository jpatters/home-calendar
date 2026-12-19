package server

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"time"

	"github.com/jpatters/home-calendar/internal/hottub"
	"github.com/jpatters/home-calendar/internal/pool"
	"github.com/jpatters/home-calendar/internal/types"
)

func (s *Server) handleGetConfig(w http.ResponseWriter, r *http.Request) {
	cfg := s.cfg.Get()
	writeJSON(w, http.StatusOK, cfg)
}

func (s *Server) handlePutConfig(w http.ResponseWriter, r *http.Request) {
	var incoming types.Config
	if err := json.NewDecoder(r.Body).Decode(&incoming); err != nil {
		http.Error(w, "invalid JSON: "+err.Error(), http.StatusBadRequest)
		return
	}
	previous := s.cfg.Get()
	saved, err := s.cfg.Replace(incoming)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	s.restartFetchers(saved)
	if saved.Agent.Persona != previous.Agent.Persona {
		s.refreshAgent()
	}
	s.applyRoomLights()
	s.hub.Broadcast(Frame{Type: "config", Config: &saved})
	// The save stands whatever Home Assistant says, so a voice that didn't
	// change is reported after it.
	if err := s.switchVoice(r.Context(), previous.Agent, saved.Agent); err != nil {
		writeError(w, http.StatusBadGateway, "Saved, but Home Assistant didn't change the voice: "+sentence(err.Error())+" It will try again at the next save.")
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleGetEvents(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.ical.Events())
}

func (s *Server) handleCalendarRefresh(w http.ResponseWriter, r *http.Request) {
	cfg := s.cfg.Get()
	if !cfg.Display.CalendarEnabled {
		http.Error(w, "calendar widget is disabled", http.StatusConflict)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	s.ical.RefreshNow(ctx, cfg.Calendars)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleGetWeather(w http.ResponseWriter, r *http.Request) {
	snap := s.weather.Snapshot()
	if snap == nil {
		writeJSON(w, http.StatusOK, nil)
		return
	}
	writeJSON(w, http.StatusOK, snap)
}

func (s *Server) handleWeatherRefresh(w http.ResponseWriter, r *http.Request) {
	cfg := s.cfg.Get()
	if !cfg.Weather.Enabled {
		http.Error(w, "weather widget is disabled", http.StatusConflict)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	s.weather.RefreshNow(ctx, cfg.Weather)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleWeatherGeocode(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query().Get("q")
	if q == "" {
		http.Error(w, "query parameter q is required", http.StatusBadRequest)
		return
	}
	if len(q) > 100 {
		http.Error(w, "query too long", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	results, err := s.geocode(ctx, q)
	if err != nil {
		log.Printf("weather geocode: %v", err)
		http.Error(w, "geocoding failed", http.StatusBadGateway)
		return
	}
	writeJSON(w, http.StatusOK, results)
}

func (s *Server) handleGetSnowDay(w http.ResponseWriter, r *http.Request) {
	snap := s.snowday.Snapshot()
	if snap == nil {
		writeJSON(w, http.StatusOK, nil)
		return
	}
	writeJSON(w, http.StatusOK, snap)
}

func (s *Server) handleSnowDayRefresh(w http.ResponseWriter, r *http.Request) {
	cfg := s.cfg.Get()
	if !cfg.SnowDay.Enabled {
		http.Error(w, "snow day widget is disabled", http.StatusConflict)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	s.snowday.RefreshNow(ctx, cfg.SnowDay)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleGetTide(w http.ResponseWriter, r *http.Request) {
	snap := s.tide.Snapshot()
	if snap == nil {
		writeJSON(w, http.StatusOK, nil)
		return
	}
	writeJSON(w, http.StatusOK, snap)
}

func (s *Server) handleTideRefresh(w http.ResponseWriter, r *http.Request) {
	cfg := s.cfg.Get()
	if !cfg.Tide.Enabled {
		http.Error(w, "tide widget is disabled", http.StatusConflict)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	s.tide.RefreshNow(ctx, cfg.Tide)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleTideStationSearch(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query().Get("q")
	if q == "" {
		http.Error(w, "query parameter q is required", http.StatusBadRequest)
		return
	}
	if len(q) > 100 {
		http.Error(w, "query too long", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	results, err := s.stationSearch(ctx, q)
	if err != nil {
		log.Printf("tide station search: %v", err)
		http.Error(w, "station search failed", http.StatusBadGateway)
		return
	}
	writeJSON(w, http.StatusOK, results)
}

func (s *Server) handleGetBaseball(w http.ResponseWriter, r *http.Request) {
	snap := s.baseball.Snapshot()
	if snap == nil {
		writeJSON(w, http.StatusOK, nil)
		return
	}
	writeJSON(w, http.StatusOK, snap)
}

func (s *Server) handleBaseballRefresh(w http.ResponseWriter, r *http.Request) {
	cfg := s.cfg.Get()
	if !cfg.Baseball.Enabled || cfg.Baseball.TeamID == 0 {
		http.Error(w, "baseball widget is disabled or no team selected", http.StatusConflict)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	s.baseball.RefreshNow(ctx, cfg.Baseball)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleBaseballTeamSearch(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query().Get("q")
	if q == "" {
		http.Error(w, "query parameter q is required", http.StatusBadRequest)
		return
	}
	if len(q) > 100 {
		http.Error(w, "query too long", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	results, err := s.teamSearch(ctx, q)
	if err != nil {
		log.Printf("baseball team search: %v", err)
		http.Error(w, "team search failed", http.StatusBadGateway)
		return
	}
	writeJSON(w, http.StatusOK, results)
}

func (s *Server) handleGetHockey(w http.ResponseWriter, r *http.Request) {
	snap := s.hockey.Snapshot()
	if snap == nil {
		writeJSON(w, http.StatusOK, nil)
		return
	}
	writeJSON(w, http.StatusOK, snap)
}

func (s *Server) handleHockeyRefresh(w http.ResponseWriter, r *http.Request) {
	cfg := s.cfg.Get()
	if !cfg.Hockey.Enabled || cfg.Hockey.TeamAbbr == "" {
		http.Error(w, "hockey widget is disabled or no team selected", http.StatusConflict)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	s.hockey.RefreshNow(ctx, cfg.Hockey)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleHockeyTeamSearch(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query().Get("q")
	if q == "" {
		http.Error(w, "query parameter q is required", http.StatusBadRequest)
		return
	}
	if len(q) > 100 {
		http.Error(w, "query too long", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	results, err := s.hockeyTeamSearch(ctx, q)
	if err != nil {
		log.Printf("hockey team search: %v", err)
		http.Error(w, "team search failed", http.StatusBadGateway)
		return
	}
	writeJSON(w, http.StatusOK, results)
}

func (s *Server) handleGetPool(w http.ResponseWriter, r *http.Request) {
	snap := s.pool.Snapshot()
	if snap == nil {
		writeJSON(w, http.StatusOK, nil)
		return
	}
	writeJSON(w, http.StatusOK, snap)
}

func (s *Server) handlePoolRefresh(w http.ResponseWriter, r *http.Request) {
	cfg := s.cfg.Get()
	if !cfg.Pool.Enabled {
		http.Error(w, "pool widget is disabled", http.StatusConflict)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	s.pool.RefreshNow(ctx, cfg.Pool)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handlePoolTarget(w http.ResponseWriter, r *http.Request) {
	cfg := s.cfg.Get()
	if !cfg.Pool.Enabled {
		http.Error(w, "pool widget is disabled", http.StatusConflict)
		return
	}
	var body struct {
		TargetC *float64 `json:"targetC"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.TargetC == nil {
		http.Error(w, "body must be JSON with a numeric targetC", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	snap, err := s.pool.SetTarget(ctx, cfg.Pool, *body.TargetC)
	if errors.Is(err, pool.ErrInvalidTarget) {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if err != nil {
		log.Printf("pool: set target: %v", err)
		http.Error(w, "pool heater did not respond", http.StatusBadGateway)
		return
	}
	writeJSON(w, http.StatusOK, snap)
}

func (s *Server) handleGetHotTub(w http.ResponseWriter, r *http.Request) {
	snap := s.hottub.Snapshot()
	if snap == nil {
		writeJSON(w, http.StatusOK, nil)
		return
	}
	writeJSON(w, http.StatusOK, snap)
}

func (s *Server) handleHotTubRefresh(w http.ResponseWriter, r *http.Request) {
	cfg := s.cfg.Get()
	if !cfg.HotTub.Enabled {
		http.Error(w, "hot tub widget is disabled", http.StatusConflict)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	s.hottub.RefreshNow(ctx, cfg.HotTub)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleHotTubTarget(w http.ResponseWriter, r *http.Request) {
	cfg := s.cfg.Get()
	if !cfg.HotTub.Enabled {
		http.Error(w, "hot tub widget is disabled", http.StatusConflict)
		return
	}
	var body struct {
		TargetF *float64 `json:"targetF"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.TargetF == nil {
		http.Error(w, "body must be JSON with a numeric targetF", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	snap, err := s.hottub.SetTarget(ctx, cfg.HotTub, *body.TargetF)
	if errors.Is(err, hottub.ErrInvalidTarget) {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if err != nil {
		log.Printf("hottub: set target: %v", err)
		http.Error(w, "hot tub did not respond", http.StatusBadGateway)
		return
	}
	writeJSON(w, http.StatusOK, snap)
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if body == nil {
		w.Write([]byte("null"))
		return
	}
	_ = json.NewEncoder(w).Encode(body)
}

// handlePutLayout saves the display's dockview layout. The body must be a JSON
// object, or null to reset to the default layout. Unlike PUT /api/config it
// does not restart fetchers: only the arrangement changed.
func (s *Server) handlePutLayout(w http.ResponseWriter, r *http.Request) {
	var layout json.RawMessage
	if err := json.NewDecoder(r.Body).Decode(&layout); err != nil {
		http.Error(w, "invalid JSON: "+err.Error(), http.StatusBadRequest)
		return
	}
	if string(layout) == "null" {
		layout = nil
	} else if layout[0] != '{' {
		http.Error(w, "layout must be a JSON object or null", http.StatusBadRequest)
		return
	}
	saved, err := s.cfg.SetLayout(layout)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	s.hub.Broadcast(Frame{Type: "config", Config: &saved})
	writeJSON(w, http.StatusOK, saved)
}
