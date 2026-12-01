package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jpatters/home-calendar/internal/baseball"
	"github.com/jpatters/home-calendar/internal/config"
	"github.com/jpatters/home-calendar/internal/diary"
	"github.com/jpatters/home-calendar/internal/hobbies"
	"github.com/jpatters/home-calendar/internal/hockey"
	"github.com/jpatters/home-calendar/internal/hottub"
	"github.com/jpatters/home-calendar/internal/ical"
	"github.com/jpatters/home-calendar/internal/memories"
	"github.com/jpatters/home-calendar/internal/pool"
	"github.com/jpatters/home-calendar/internal/secrets"
	"github.com/jpatters/home-calendar/internal/snowday"
	"github.com/jpatters/home-calendar/internal/tide"
	"github.com/jpatters/home-calendar/internal/timers"
	"github.com/jpatters/home-calendar/internal/types"
	"github.com/jpatters/home-calendar/internal/voices"
	"github.com/jpatters/home-calendar/internal/weather"
)

func newTestStore(t *testing.T, mutate func(*config.Store)) *config.Store {
	t.Helper()
	dir := t.TempDir()
	store, err := config.Open(filepath.Join(dir, "config.json"))
	if err != nil {
		t.Fatalf("config.Open: %v", err)
	}
	if mutate != nil {
		mutate(store)
	}
	return store
}

func TestWeatherRefreshReturns409WhenDisabled(t *testing.T) {
	store := newTestStore(t, func(s *config.Store) {
		cfg := s.Get()
		cfg.Weather.Enabled = false
		if _, err := s.Replace(cfg); err != nil {
			t.Fatalf("Replace: %v", err)
		}
	})
	srv := &Server{cfg: store, weather: weather.New(nil)}
	req := httptest.NewRequest(http.MethodPost, "/api/weather/refresh", nil)
	rec := httptest.NewRecorder()
	srv.handleWeatherRefresh(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409, got %d; body=%s", rec.Code, rec.Body.String())
	}
}

func TestTideRefreshReturns409WhenDisabled(t *testing.T) {
	store := newTestStore(t, func(s *config.Store) {
		cfg := s.Get()
		cfg.Tide.Enabled = false
		if _, err := s.Replace(cfg); err != nil {
			t.Fatalf("Replace: %v", err)
		}
	})
	srv := &Server{cfg: store, tide: tide.New("", nil)}
	req := httptest.NewRequest(http.MethodPost, "/api/tide/refresh", nil)
	rec := httptest.NewRecorder()
	srv.handleTideRefresh(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409, got %d; body=%s", rec.Code, rec.Body.String())
	}
}

func TestSnowDayRefreshReturns409WhenDisabled(t *testing.T) {
	store := newTestStore(t, func(s *config.Store) {
		cfg := s.Get()
		cfg.SnowDay.Enabled = false
		if _, err := s.Replace(cfg); err != nil {
			t.Fatalf("Replace: %v", err)
		}
	})
	srv := &Server{cfg: store, snowday: snowday.New(nil)}
	req := httptest.NewRequest(http.MethodPost, "/api/snowday/refresh", nil)
	rec := httptest.NewRecorder()
	srv.handleSnowDayRefresh(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409, got %d; body=%s", rec.Code, rec.Body.String())
	}
}

func TestCalendarRefreshReturns409WhenDisabled(t *testing.T) {
	store := newTestStore(t, func(s *config.Store) {
		cfg := s.Get()
		cfg.Display.CalendarEnabled = false
		if _, err := s.Replace(cfg); err != nil {
			t.Fatalf("Replace: %v", err)
		}
	})
	srv := &Server{cfg: store, ical: ical.New(nil)}
	req := httptest.NewRequest(http.MethodPost, "/api/calendar/refresh", nil)
	rec := httptest.NewRecorder()
	srv.handleCalendarRefresh(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409, got %d; body=%s", rec.Code, rec.Body.String())
	}
}

func TestPoolRefreshReturns409WhenDisabled(t *testing.T) {
	store := newTestStore(t, func(s *config.Store) {
		cfg := s.Get()
		cfg.Pool.Enabled = false
		if _, err := s.Replace(cfg); err != nil {
			t.Fatalf("Replace: %v", err)
		}
	})
	srv := &Server{cfg: store, pool: pool.New(nil)}
	req := httptest.NewRequest(http.MethodPost, "/api/pool/refresh", nil)
	rec := httptest.NewRecorder()
	srv.handlePoolRefresh(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409, got %d; body=%s", rec.Code, rec.Body.String())
	}
}

func TestHotTubRefreshReturns409WhenDisabled(t *testing.T) {
	store := newTestStore(t, func(s *config.Store) {
		cfg := s.Get()
		cfg.HotTub.Enabled = false
		if _, err := s.Replace(cfg); err != nil {
			t.Fatalf("Replace: %v", err)
		}
	})
	srv := &Server{cfg: store, hottub: hottub.New(nil)}
	req := httptest.NewRequest(http.MethodPost, "/api/hottub/refresh", nil)
	rec := httptest.NewRecorder()
	srv.handleHotTubRefresh(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409, got %d; body=%s", rec.Code, rec.Body.String())
	}
}

func TestHotTubTargetReturns409WhenDisabled(t *testing.T) {
	store := newTestStore(t, func(s *config.Store) {
		cfg := s.Get()
		cfg.HotTub.Enabled = false
		if _, err := s.Replace(cfg); err != nil {
			t.Fatalf("Replace: %v", err)
		}
	})
	srv := &Server{cfg: store, hottub: hottub.New(nil)}
	req := httptest.NewRequest(http.MethodPost, "/api/hottub/target", strings.NewReader(`{"targetF":103}`))
	rec := httptest.NewRecorder()
	srv.handleHotTubTarget(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409, got %d; body=%s", rec.Code, rec.Body.String())
	}
}

func enabledHotTubStore(t *testing.T, host string) *config.Store {
	t.Helper()
	return newTestStore(t, func(s *config.Store) {
		cfg := s.Get()
		cfg.HotTub.Enabled = true
		cfg.HotTub.Host = host
		if _, err := s.Replace(cfg); err != nil {
			t.Fatalf("Replace: %v", err)
		}
	})
}

func TestHotTubTargetRejectsMalformedBody(t *testing.T) {
	srv := &Server{cfg: enabledHotTubStore(t, "127.0.0.1:1"), hottub: hottub.New(nil)}
	for _, body := range []string{``, `not json`, `{"targetF":"hot"}`} {
		req := httptest.NewRequest(http.MethodPost, "/api/hottub/target", strings.NewReader(body))
		rec := httptest.NewRecorder()
		srv.handleHotTubTarget(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("body %q: expected 400, got %d; body=%s", body, rec.Code, rec.Body.String())
		}
	}
}

func TestHotTubTargetReturns400ForInvalidTarget(t *testing.T) {
	srv := &Server{cfg: enabledHotTubStore(t, "127.0.0.1:1"), hottub: hottub.New(nil)}
	req := httptest.NewRequest(http.MethodPost, "/api/hottub/target", strings.NewReader(`{"targetF":102.5}`))
	rec := httptest.NewRecorder()
	srv.handleHotTubTarget(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d; body=%s", rec.Code, rec.Body.String())
	}
}

func TestHotTubTargetReturns502WhenModuleUnreachable(t *testing.T) {
	srv := &Server{cfg: enabledHotTubStore(t, "not a host:port:extra"), hottub: hottub.New(nil)}
	req := httptest.NewRequest(http.MethodPost, "/api/hottub/target", strings.NewReader(`{"targetF":103}`))
	rec := httptest.NewRecorder()
	srv.handleHotTubTarget(rec, req)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("expected 502, got %d; body=%s", rec.Code, rec.Body.String())
	}
}

func TestWeatherGeocodeRejectsEmptyQuery(t *testing.T) {
	s := &Server{geocode: func(context.Context, string) ([]weather.GeoResult, error) {
		t.Fatal("geocode should not be called on empty query")
		return nil, nil
	}}
	req := httptest.NewRequest(http.MethodGet, "/api/weather/geocode?q=", nil)
	rec := httptest.NewRecorder()
	s.handleWeatherGeocode(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
}

func TestWeatherGeocodeReturnsResults(t *testing.T) {
	want := []weather.GeoResult{
		{Name: "Toronto", Admin1: "Ontario", Country: "Canada", Timezone: "America/Toronto", Latitude: 43.7, Longitude: -79.4},
	}
	s := &Server{geocode: func(_ context.Context, q string) ([]weather.GeoResult, error) {
		if q != "toronto" {
			t.Errorf("expected q=toronto, got %q", q)
		}
		return want, nil
	}}
	req := httptest.NewRequest(http.MethodGet, "/api/weather/geocode?q=toronto", nil)
	rec := httptest.NewRecorder()
	s.handleWeatherGeocode(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d; body=%s", rec.Code, rec.Body.String())
	}
	var got []weather.GeoResult
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v; body=%s", err, rec.Body.String())
	}
	if len(got) != 1 || got[0].Name != "Toronto" || got[0].Country != "Canada" {
		t.Fatalf("unexpected body: %+v", got)
	}
}

func TestWeatherGeocodeSurfacesUpstreamErrorAsBadGateway(t *testing.T) {
	s := &Server{geocode: func(context.Context, string) ([]weather.GeoResult, error) {
		return nil, errors.New("upstream:http://secret-internal-host/details")
	}}
	req := httptest.NewRequest(http.MethodGet, "/api/weather/geocode?q=toronto", nil)
	rec := httptest.NewRecorder()
	s.handleWeatherGeocode(rec, req)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("expected 502, got %d", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "secret-internal-host") {
		t.Errorf("response body leaked upstream error: %q", rec.Body.String())
	}
}

func TestWeatherGeocodeRejectsOverlongQuery(t *testing.T) {
	s := &Server{geocode: func(context.Context, string) ([]weather.GeoResult, error) {
		t.Fatal("geocode should not be called for overlong query")
		return nil, nil
	}}
	long := strings.Repeat("a", 101)
	req := httptest.NewRequest(http.MethodGet, "/api/weather/geocode?q="+long, nil)
	rec := httptest.NewRecorder()
	s.handleWeatherGeocode(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
}

func TestBaseballRefreshReturns409WhenDisabled(t *testing.T) {
	store := newTestStore(t, func(s *config.Store) {
		cfg := s.Get()
		cfg.Baseball.Enabled = false
		if _, err := s.Replace(cfg); err != nil {
			t.Fatalf("Replace: %v", err)
		}
	})
	srv := &Server{cfg: store, baseball: baseball.New("", nil)}
	req := httptest.NewRequest(http.MethodPost, "/api/baseball/refresh", nil)
	rec := httptest.NewRecorder()
	srv.handleBaseballRefresh(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409, got %d; body=%s", rec.Code, rec.Body.String())
	}
}

func TestBaseballRefreshReturns409WhenTeamUnset(t *testing.T) {
	store := newTestStore(t, func(s *config.Store) {
		cfg := s.Get()
		cfg.Baseball.Enabled = true
		cfg.Baseball.TeamID = 0
		if _, err := s.Replace(cfg); err != nil {
			t.Fatalf("Replace: %v", err)
		}
	})
	srv := &Server{cfg: store, baseball: baseball.New("", nil)}
	req := httptest.NewRequest(http.MethodPost, "/api/baseball/refresh", nil)
	rec := httptest.NewRecorder()
	srv.handleBaseballRefresh(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 when team not chosen, got %d; body=%s", rec.Code, rec.Body.String())
	}
}

func TestBaseballTeamSearchRejectsEmptyQuery(t *testing.T) {
	s := &Server{teamSearch: func(context.Context, string) ([]baseball.TeamResult, error) {
		t.Fatal("teamSearch should not be called on empty query")
		return nil, nil
	}}
	req := httptest.NewRequest(http.MethodGet, "/api/baseball/teams?q=", nil)
	rec := httptest.NewRecorder()
	s.handleBaseballTeamSearch(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
}

func TestBaseballTeamSearchReturnsResults(t *testing.T) {
	want := []baseball.TeamResult{
		{ID: 147, Name: "New York Yankees", TeamName: "Yankees", Abbreviation: "NYY", LocationName: "New York"},
	}
	s := &Server{teamSearch: func(_ context.Context, q string) ([]baseball.TeamResult, error) {
		if q != "yank" {
			t.Errorf("expected q=yank, got %q", q)
		}
		return want, nil
	}}
	req := httptest.NewRequest(http.MethodGet, "/api/baseball/teams?q=yank", nil)
	rec := httptest.NewRecorder()
	s.handleBaseballTeamSearch(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d; body=%s", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}
	var got []baseball.TeamResult
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v; body=%s", err, rec.Body.String())
	}
	if len(got) != 1 || got[0].ID != 147 || got[0].Abbreviation != "NYY" {
		t.Fatalf("unexpected body: %+v", got)
	}
}

func TestBaseballTeamSearchSurfacesUpstreamErrorAsBadGateway(t *testing.T) {
	s := &Server{teamSearch: func(context.Context, string) ([]baseball.TeamResult, error) {
		return nil, errors.New("upstream: http://secret-host/internal")
	}}
	req := httptest.NewRequest(http.MethodGet, "/api/baseball/teams?q=yank", nil)
	rec := httptest.NewRecorder()
	s.handleBaseballTeamSearch(rec, req)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("expected 502, got %d", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "secret-host") {
		t.Errorf("response body leaked upstream error: %q", rec.Body.String())
	}
}

func TestGetBaseballReturnsNoDataSentinelBeforeSnapshot(t *testing.T) {
	// Contract with the frontend: when no snapshot is available yet, the
	// endpoint responds with a body that decodes to a nil BaseballSnapshot
	// (matching TypeScript's `BaseballSnapshot | null`).
	b := baseball.New("", nil)
	srv := &Server{baseball: b}
	req := httptest.NewRequest(http.MethodGet, "/api/baseball", nil)
	rec := httptest.NewRecorder()
	srv.handleGetBaseball(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	var got *struct {
		TeamID int `json:"teamId"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("body is not valid JSON: %v; body=%s", err, rec.Body.String())
	}
	if got != nil {
		t.Errorf("expected nil snapshot body, got %+v", got)
	}
}

func TestTideStationSearchRejectsEmptyQuery(t *testing.T) {
	s := &Server{stationSearch: func(context.Context, string) ([]tide.StationResult, error) {
		t.Fatal("stationSearch should not be called on empty query")
		return nil, nil
	}}
	req := httptest.NewRequest(http.MethodGet, "/api/tide/stations?q=", nil)
	rec := httptest.NewRecorder()
	s.handleTideStationSearch(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
}

func TestTideStationSearchReturnsResults(t *testing.T) {
	s := &Server{stationSearch: func(_ context.Context, q string) ([]tide.StationResult, error) {
		if q != "canoe" {
			t.Errorf("expected q=canoe, got %q", q)
		}
		return []tide.StationResult{{Code: "01710", Name: "Canoe Cove"}}, nil
	}}
	req := httptest.NewRequest(http.MethodGet, "/api/tide/stations?q=canoe", nil)
	rec := httptest.NewRecorder()
	s.handleTideStationSearch(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d; body=%s", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}
	// Decoded loosely rather than back into StationResult: this is the one
	// place the Go and TypeScript sides meet, so the wire keys the admin
	// panel reads are what needs pinning, not the Go field names.
	var got []map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v; body=%s", err, rec.Body.String())
	}
	if len(got) != 1 {
		t.Fatalf("expected 1 station, got %d: %v", len(got), got)
	}
	if got[0]["code"] != "01710" || got[0]["name"] != "Canoe Cove" {
		t.Fatalf("body keys do not match what the admin panel reads: %v", got[0])
	}
}

func TestTideStationSearchRejectsOverlongQuery(t *testing.T) {
	s := &Server{stationSearch: func(context.Context, string) ([]tide.StationResult, error) {
		t.Fatal("stationSearch should not be called for overlong query")
		return nil, nil
	}}
	req := httptest.NewRequest(http.MethodGet, "/api/tide/stations?q="+strings.Repeat("a", 101), nil)
	rec := httptest.NewRecorder()
	s.handleTideStationSearch(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
}

func TestTideStationSearchSurfacesUpstreamErrorAsBadGateway(t *testing.T) {
	s := &Server{stationSearch: func(context.Context, string) ([]tide.StationResult, error) {
		return nil, errors.New("upstream: http://secret-host/internal")
	}}
	req := httptest.NewRequest(http.MethodGet, "/api/tide/stations?q=canoe", nil)
	rec := httptest.NewRecorder()
	s.handleTideStationSearch(rec, req)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("expected 502, got %d", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "secret-host") {
		t.Errorf("response body leaked upstream error: %q", rec.Body.String())
	}
}

func TestHockeyRefreshReturns409WhenDisabled(t *testing.T) {
	store := newTestStore(t, func(s *config.Store) {
		cfg := s.Get()
		cfg.Hockey.Enabled = false
		cfg.Hockey.TeamAbbr = "TOR"
		if _, err := s.Replace(cfg); err != nil {
			t.Fatalf("Replace: %v", err)
		}
	})
	srv := &Server{cfg: store, hockey: hockey.New("", nil)}
	req := httptest.NewRequest(http.MethodPost, "/api/hockey/refresh", nil)
	rec := httptest.NewRecorder()
	srv.handleHockeyRefresh(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409, got %d; body=%s", rec.Code, rec.Body.String())
	}
}

func TestHockeyRefreshReturns409WhenTeamUnset(t *testing.T) {
	store := newTestStore(t, func(s *config.Store) {
		cfg := s.Get()
		cfg.Hockey.Enabled = true
		cfg.Hockey.TeamAbbr = ""
		if _, err := s.Replace(cfg); err != nil {
			t.Fatalf("Replace: %v", err)
		}
	})
	srv := &Server{cfg: store, hockey: hockey.New("", nil)}
	req := httptest.NewRequest(http.MethodPost, "/api/hockey/refresh", nil)
	rec := httptest.NewRecorder()
	srv.handleHockeyRefresh(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 when team not chosen, got %d; body=%s", rec.Code, rec.Body.String())
	}
}

func TestHockeyTeamSearchRejectsEmptyQuery(t *testing.T) {
	s := &Server{hockeyTeamSearch: func(context.Context, string) ([]hockey.TeamResult, error) {
		t.Fatal("hockeyTeamSearch should not be called on empty query")
		return nil, nil
	}}
	req := httptest.NewRequest(http.MethodGet, "/api/hockey/teams?q=", nil)
	rec := httptest.NewRecorder()
	s.handleHockeyTeamSearch(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
}

func TestHockeyTeamSearchReturnsResults(t *testing.T) {
	want := []hockey.TeamResult{
		{Abbrev: "TOR", Name: "Toronto Maple Leafs", PlaceName: "Toronto", CommonName: "Maple Leafs"},
	}
	s := &Server{hockeyTeamSearch: func(_ context.Context, q string) ([]hockey.TeamResult, error) {
		if q != "leaf" {
			t.Errorf("expected q=leaf, got %q", q)
		}
		return want, nil
	}}
	req := httptest.NewRequest(http.MethodGet, "/api/hockey/teams?q=leaf", nil)
	rec := httptest.NewRecorder()
	s.handleHockeyTeamSearch(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d; body=%s", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}
	var got []hockey.TeamResult
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v; body=%s", err, rec.Body.String())
	}
	if len(got) != 1 || got[0].Abbrev != "TOR" || got[0].Name != "Toronto Maple Leafs" {
		t.Fatalf("unexpected body: %+v", got)
	}
}

func TestHockeyTeamSearchSurfacesUpstreamErrorAsBadGateway(t *testing.T) {
	s := &Server{hockeyTeamSearch: func(context.Context, string) ([]hockey.TeamResult, error) {
		return nil, errors.New("upstream: http://secret-host/internal")
	}}
	req := httptest.NewRequest(http.MethodGet, "/api/hockey/teams?q=leaf", nil)
	rec := httptest.NewRecorder()
	s.handleHockeyTeamSearch(rec, req)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("expected 502, got %d", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "secret-host") {
		t.Errorf("response body leaked upstream error: %q", rec.Body.String())
	}
}

func TestGetHockeyReturnsNoDataSentinelBeforeSnapshot(t *testing.T) {
	srv := &Server{hockey: hockey.New("", nil)}
	req := httptest.NewRequest(http.MethodGet, "/api/hockey", nil)
	rec := httptest.NewRecorder()
	srv.handleGetHockey(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	var got *struct {
		TeamAbbr string `json:"teamAbbr"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("body is not valid JSON: %v; body=%s", err, rec.Body.String())
	}
	if got != nil {
		t.Errorf("expected nil snapshot body, got %+v", got)
	}
}

func enabledPoolStore(t *testing.T, deviceURL string) *config.Store {
	t.Helper()
	return newTestStore(t, func(s *config.Store) {
		cfg := s.Get()
		cfg.Pool.Enabled = true
		cfg.Pool.DeviceURL = deviceURL
		if _, err := s.Replace(cfg); err != nil {
			t.Fatalf("Replace: %v", err)
		}
	})
}

// fakePoolHeater emulates the ESPHome web_server climate entity "Pool Heater"
// with 15–35 °C limits: GET reports the current setpoint, POST .../set
// changes it, or fails with setStatus when that is non-zero.
type fakePoolHeater struct {
	mu        sync.Mutex
	target    string
	setStatus int
	sets      int
}

func startFakePoolHeater(t *testing.T, setStatus int) (*httptest.Server, *fakePoolHeater) {
	t.Helper()
	d := &fakePoolHeater{target: "27.0", setStatus: setStatus}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		d.mu.Lock()
		defer d.mu.Unlock()
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/climate/Pool Heater":
			limits := ""
			if r.URL.Query().Get("detail") == "all" {
				limits = `,"min_temp":"15.0","max_temp":"35.0","step":0.5`
			}
			fmt.Fprintf(w, `{"id":"climate/Pool Heater","mode":"HEAT","action":"IDLE","current_temperature":"25.2","target_temperature":%q%s}`, d.target, limits)
		case r.Method == http.MethodPost && r.URL.Path == "/climate/Pool Heater/set":
			d.sets++
			if d.setStatus != 0 {
				http.Error(w, "nope", d.setStatus)
				return
			}
			d.target = r.URL.Query().Get("target_temperature")
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, d
}

func (d *fakePoolHeater) setCount() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.sets
}

func postPoolTarget(srv *Server, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/api/pool/target", strings.NewReader(body))
	rec := httptest.NewRecorder()
	srv.handlePoolTarget(rec, req)
	return rec
}

func TestPoolTargetReturns409WhenDisabled(t *testing.T) {
	store := newTestStore(t, func(s *config.Store) {
		cfg := s.Get()
		cfg.Pool.Enabled = false
		if _, err := s.Replace(cfg); err != nil {
			t.Fatalf("Replace: %v", err)
		}
	})
	srv := &Server{cfg: store, pool: pool.New(nil)}
	if rec := postPoolTarget(srv, `{"targetC":28}`); rec.Code != http.StatusConflict {
		t.Fatalf("expected 409, got %d; body=%s", rec.Code, rec.Body.String())
	}
}

func TestPoolTargetRejectsMalformedBody(t *testing.T) {
	device, dev := startFakePoolHeater(t, 0)
	srv := &Server{cfg: enabledPoolStore(t, device.URL), pool: pool.New(nil)}
	for _, body := range []string{``, `not json`, `{"targetC":"warm"}`, `{}`} {
		if rec := postPoolTarget(srv, body); rec.Code != http.StatusBadRequest {
			t.Errorf("body %q: expected 400, got %d; body=%s", body, rec.Code, rec.Body.String())
		}
	}
	if n := dev.setCount(); n != 0 {
		t.Errorf("expected no writes to the device, got %d", n)
	}
}

func TestPoolTargetReturns400ForTargetOutsideLimits(t *testing.T) {
	device, dev := startFakePoolHeater(t, 0)
	srv := &Server{cfg: enabledPoolStore(t, device.URL), pool: pool.New(nil)}
	if rec := postPoolTarget(srv, `{"targetC":36}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d; body=%s", rec.Code, rec.Body.String())
	}
	if n := dev.setCount(); n != 0 {
		t.Errorf("expected no writes to the device, got %d", n)
	}
}

func TestPoolTargetReturns502WhenDeviceUnreachable(t *testing.T) {
	srv := &Server{cfg: enabledPoolStore(t, "http://127.0.0.1:1"), pool: pool.New(nil)}
	if rec := postPoolTarget(srv, `{"targetC":28}`); rec.Code != http.StatusBadGateway {
		t.Fatalf("expected 502, got %d; body=%s", rec.Code, rec.Body.String())
	}
}

func TestPoolTargetReturns502WhenDeviceRejectsWrite(t *testing.T) {
	device, _ := startFakePoolHeater(t, http.StatusInternalServerError)
	srv := &Server{cfg: enabledPoolStore(t, device.URL), pool: pool.New(nil)}
	if rec := postPoolTarget(srv, `{"targetC":28}`); rec.Code != http.StatusBadGateway {
		t.Fatalf("expected 502, got %d; body=%s", rec.Code, rec.Body.String())
	}
}

func TestPoolTargetReturnsAndBroadcastsNewSnapshot(t *testing.T) {
	device, _ := startFakePoolHeater(t, 0)
	store := newTestStore(t, func(s *config.Store) {
		cfg := s.Get()
		cfg.Weather.Enabled = false
		cfg.Tide.Enabled = false
		cfg.SnowDay.Enabled = false
		cfg.Baseball.Enabled = false
		cfg.Hockey.Enabled = false
		cfg.HotTub.Enabled = false
		cfg.Display.CalendarEnabled = false
		cfg.Pool.Enabled = true
		cfg.Pool.DeviceURL = device.URL
		if _, err := s.Replace(cfg); err != nil {
			t.Fatalf("Replace: %v", err)
		}
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sec, err := secrets.Open(filepath.Join(t.TempDir(), "secrets.json"))
	if err != nil {
		t.Fatalf("secrets.Open: %v", err)
	}
	mem, err := memories.Open(filepath.Join(t.TempDir(), "memories.json"))
	if err != nil {
		t.Fatalf("memories.Open: %v", err)
	}
	vs, err := voices.Open(filepath.Join(t.TempDir(), "voices.json"))
	if err != nil {
		t.Fatalf("voices.Open: %v", err)
	}
	hs, err := hobbies.Open(filepath.Join(t.TempDir(), "hobbies.json"))
	if err != nil {
		t.Fatalf("hobbies.Open: %v", err)
	}
	ds, err := diary.Open(filepath.Join(t.TempDir(), "diary.json"))
	if err != nil {
		t.Fatalf("diary.Open: %v", err)
	}
	ts, err := timers.Open(filepath.Join(t.TempDir(), "timers.json"))
	if err != nil {
		t.Fatalf("timers.Open: %v", err)
	}
	srv, handler, err := New(ctx, Options{Config: store, Secrets: sec, Memories: mem, Voices: vs, Hobbies: hs, Diary: ds, Timers: ts})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer srv.Shutdown()
	display := srv.hub.register()
	defer srv.hub.unregister(display)

	req := httptest.NewRequest(http.MethodPost, "/api/pool/target", strings.NewReader(`{"targetC":28.5}`))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d; body=%s", rec.Code, rec.Body.String())
	}
	var got types.PoolSnapshot
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode response: %v; body=%s", err, rec.Body.String())
	}
	if got.TargetC != 28.5 {
		t.Errorf("response TargetC = %v, want 28.5", got.TargetC)
	}

	// The poller may also broadcast its own readings; wait for the one
	// carrying the new setpoint.
	deadline := time.After(2 * time.Second)
	for {
		select {
		case data := <-display.send:
			var frame Frame
			if err := json.Unmarshal(data, &frame); err != nil {
				t.Fatalf("decode frame: %v", err)
			}
			if frame.Type == "pool" && frame.Pool != nil && frame.Pool.TargetC == 28.5 {
				return
			}
		case <-deadline:
			t.Fatal("no pool frame with targetC 28.5 was broadcast")
		}
	}
}
