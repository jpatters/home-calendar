package agent_test

import (
	"encoding/json"
	"os"
	"testing"
	"time"
	_ "time/tzdata"

	"github.com/jpatters/home-calendar/internal/agent"
	"github.com/jpatters/home-calendar/internal/types"
)

// The fixture lives with the display's tests (scene.test.ts) and is checked by
// both, so the outfit Ziggy describes always matches the one drawn on screen.
const outfitFixture = "../../web/src/display/agent/outfits.fixture.json"

type outfitCase struct {
	Name       string        `json:"name"`
	At         string        `json:"at"`
	QuietStart string        `json:"quietStart"`
	QuietEnd   string        `json:"quietEnd"`
	Games      []fixtureGame `json:"games"`
	Outfit     string        `json:"outfit"`
	// Team is "sport/ABBR" of the jersey's team, when the outfit is one.
	Team string `json:"team"`
}

// fixtureGame is a followed team's latest game; Enabled defaults to true.
type fixtureGame struct {
	Sport         string    `json:"sport"`
	Abbr          string    `json:"abbr"`
	Name          string    `json:"name"`
	Start         time.Time `json:"start"`
	Final         bool      `json:"final"`
	TeamScore     int       `json:"teamScore"`
	OpponentScore int       `json:"opponentScore"`
	Enabled       *bool     `json:"enabled"`
}

// followed builds the config and snapshots the server would have for the games.
func followed(games []fixtureGame) []agent.TeamGame {
	var cfg types.Config
	var hockey *types.HockeySnapshot
	var baseball *types.BaseballSnapshot
	for _, g := range games {
		enabled := g.Enabled == nil || *g.Enabled
		switch g.Sport {
		case "hockey":
			cfg.Hockey = types.Hockey{Enabled: enabled, TeamAbbr: g.Abbr, TeamName: g.Name}
			hockey = &types.HockeySnapshot{TeamAbbr: g.Abbr, TeamName: g.Name, LatestGame: &types.HockeyGame{
				GameTime: g.Start, IsFinal: g.Final, TeamScore: g.TeamScore, OpponentScore: g.OpponentScore}}
		case "baseball":
			cfg.Baseball = types.Baseball{Enabled: enabled, TeamID: 141, TeamAbbr: g.Abbr, TeamName: g.Name}
			baseball = &types.BaseballSnapshot{TeamID: 141, TeamAbbr: g.Abbr, TeamName: g.Name, LatestGame: &types.BaseballGame{
				GameTime: g.Start, IsFinal: g.Final, TeamScore: g.TeamScore, OpponentScore: g.OpponentScore}}
		}
	}
	return agent.FollowedGames(cfg, hockey, baseball)
}

// fixtureZone is where the fixture's wall-clock times are, so a game's UTC
// date can differ from its local one.
func fixtureZone(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("America/Halifax")
	if err != nil {
		t.Skipf("tzdata unavailable: %v", err)
	}
	return loc
}

func outfitCases(t *testing.T) []outfitCase {
	t.Helper()
	raw, err := os.ReadFile(outfitFixture)
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	var cases []outfitCase
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatalf("parse fixture: %v", err)
	}
	return cases
}

func TestOutfitMatchesTheDisplaysRules(t *testing.T) {
	zone := fixtureZone(t)
	for _, tc := range outfitCases(t) {
		t.Run(tc.Name, func(t *testing.T) {
			at, err := time.ParseInLocation("2006-01-02T15:04", tc.At, zone)
			if err != nil {
				t.Fatalf("parse %q: %v", tc.At, err)
			}
			start, end := tc.QuietStart, tc.QuietEnd
			if start == "" {
				start, end = "22:00", "07:00"
			}
			games := followed(tc.Games)
			if got := agent.OutfitAt(at, start, end, games); got != tc.Outfit {
				t.Errorf("OutfitAt(%s) = %q, want %q", tc.At, got, tc.Outfit)
			}
			if tc.Outfit != "jersey" {
				return
			}
			team, ok := agent.JerseyTeam(at, games)
			if !ok || team.Sport+"/"+team.Abbr != tc.Team {
				t.Errorf("JerseyTeam(%s) = %+v, %v, want %s", tc.At, team, ok, tc.Team)
			}
		})
	}
}

func TestNoJerseyWithoutAUsableFollowedTeamGame(t *testing.T) {
	zone := fixtureZone(t)
	now := time.Date(2026, 3, 20, 12, 0, 0, 0, zone)
	yesterday := now.AddDate(0, 0, -1)
	cfg := types.Config{
		Hockey:   types.Hockey{Enabled: true, TeamAbbr: "TOR", TeamName: "Toronto Maple Leafs"},
		Baseball: types.Baseball{Enabled: true, TeamID: 141, TeamAbbr: "TOR", TeamName: "Toronto Blue Jays"},
	}
	hockey := func(mod func(*types.HockeySnapshot)) *types.HockeySnapshot {
		s := &types.HockeySnapshot{TeamAbbr: "TOR", TeamName: "Toronto Maple Leafs",
			LatestGame: &types.HockeyGame{GameTime: yesterday, IsFinal: true, TeamScore: 4, OpponentScore: 2}}
		mod(s)
		return s
	}
	baseball := func(mod func(*types.BaseballSnapshot)) *types.BaseballSnapshot {
		s := &types.BaseballSnapshot{TeamID: 141, TeamAbbr: "TOR", TeamName: "Toronto Blue Jays",
			LatestGame: &types.BaseballGame{GameTime: yesterday, IsFinal: true, TeamScore: 4, OpponentScore: 2}}
		mod(s)
		return s
	}

	// Without a difference, yesterday's wins give a jersey, so each case
	// below loses it only because of its one difference.
	control := agent.FollowedGames(cfg, hockey(func(*types.HockeySnapshot) {}), baseball(func(*types.BaseballSnapshot) {}))
	if got := agent.OutfitAt(now, "22:00", "07:00", control); got != "jersey" {
		t.Fatalf("control: OutfitAt = %q, want jersey", got)
	}

	noTeam := cfg
	noTeam.Hockey.TeamAbbr = ""
	noTeam.Baseball.TeamID = 0

	tests := []struct {
		name     string
		cfg      types.Config
		hockey   *types.HockeySnapshot
		baseball *types.BaseballSnapshot
	}{
		{"a snapshot with no latest game", cfg,
			hockey(func(s *types.HockeySnapshot) { s.LatestGame = nil }),
			baseball(func(s *types.BaseballSnapshot) { s.LatestGame = nil })},
		{"a snapshot of another team", cfg,
			hockey(func(s *types.HockeySnapshot) { s.TeamAbbr = "MTL" }),
			baseball(func(s *types.BaseballSnapshot) { s.TeamID = 110 })},
		{"an enabled widget with no team", noTeam,
			hockey(func(s *types.HockeySnapshot) { s.TeamAbbr = "" }),
			baseball(func(s *types.BaseballSnapshot) { s.TeamID = 0 })},
		{"no snapshot", cfg, nil, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			games := agent.FollowedGames(tc.cfg, tc.hockey, tc.baseball)
			if len(games) != 0 {
				t.Errorf("FollowedGames = %+v, want none", games)
			}
			if got := agent.OutfitAt(now, "22:00", "07:00", games); got != "spring" {
				t.Errorf("OutfitAt = %q, want spring", got)
			}
		})
	}
}

func TestEveryOutfitHasADescription(t *testing.T) {
	seen := map[string]bool{}
	for _, tc := range outfitCases(t) {
		if seen[tc.Outfit] {
			continue
		}
		seen[tc.Outfit] = true
		if agent.DescribeOutfit(tc.Outfit) == "" {
			t.Errorf("outfit %q has no description", tc.Outfit)
		}
	}
}
