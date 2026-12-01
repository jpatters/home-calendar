package homeassistant

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
)

// announceTimeout bounds the wait for an announcement's answer. Home
// Assistant answers assist_satellite.announce only once the voice device has
// finished saying it, so this is longer than callTimeout, which still bounds
// connecting and signing in.
const announceTimeout = 30 * time.Second

// satelliteDomain is the Home Assistant domain of voice devices.
const satelliteDomain = "assist_satellite"

// ErrUnconfirmed means the announcement was sent but Home Assistant didn't
// answer whether it was made (no answer in time, or the connection was lost);
// it may well have been heard, so it must not be sent again.
var ErrUnconfirmed = errors.New("Home Assistant didn't confirm the announcement; it may have been made")

// satelliteID is exactly one voice device's entity id, in Home Assistant's
// canonical form: lower-case letters, digits and underscores after the domain.
var satelliteID = regexp.MustCompile(`^` + satelliteDomain + `\.[a-z0-9_]+$`)

// IsSatelliteID reports whether entityID is exactly one voice device's entity
// id ("assist_satellite.kitchen_voice"), with nothing before or after it. Home
// Assistant splits a comma-separated list of ids, so anything looser could
// make several devices speak.
func IsSatelliteID(entityID string) bool {
	return satelliteID.MatchString(entityID)
}

// Satellite is a voice device (an assist_satellite entity).
type Satellite struct {
	EntityID string `json:"entityId"`
	Name     string `json:"name"`
}

// Announce has the voice device entityID say message, with Home Assistant's
// assist_satellite.announce. It calls nothing else, and refuses any id that
// isn't exactly one voice device's (IsSatelliteID) without contacting Home
// Assistant.
//
// It returns ErrUnconfirmed for any failure once the command may have been
// sent, since the device may be speaking it. Every other error proves that
// nothing was said: a failure to connect or sign in (ErrBadToken for a
// rejected token), or an error result from Home Assistant, such as a busy
// device (one that is already announcing).
func (c *Client) Announce(ctx context.Context, entityID, message string) error {
	if !IsSatelliteID(entityID) {
		return fmt.Errorf("%q isn't exactly one voice device (an %s.<name> entity id), so I can't announce on it", entityID, satelliteDomain)
	}
	connectCtx, cancelConnect := context.WithTimeout(ctx, callTimeout)
	conn, err := c.connect(connectCtx)
	cancelConnect()
	if err != nil {
		return err
	}
	defer conn.close()
	ctx, cancel := context.WithTimeout(ctx, announceTimeout)
	defer cancel()
	err = conn.command(ctx, map[string]any{
		"type":         "call_service",
		"domain":       satelliteDomain,
		"service":      "announce",
		"target":       map[string]any{"entity_id": entityID},
		"service_data": map[string]any{"message": message},
	}, nil)
	var refused *refusedError
	if err == nil || errors.As(err, &refused) {
		return err
	}
	return fmt.Errorf("%w (%v)", ErrUnconfirmed, err)
}

// Satellites lists every voice device, by name, whether or not it is exposed
// to Assist (Home Assistant doesn't expose satellites by default).
func (c *Client) Satellites(ctx context.Context) ([]Satellite, error) {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	conn, err := c.connect(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.close()
	var states []state
	if err := conn.command(ctx, map[string]any{"type": "get_states"}, &states); err != nil {
		return nil, err
	}
	out := []Satellite{}
	for _, s := range states {
		if s.domain() != satelliteDomain {
			continue
		}
		name := s.attr("friendly_name")
		if name == "" {
			name = s.EntityID
		}
		out = append(out, Satellite{EntityID: s.EntityID, Name: name})
	}
	slices.SortFunc(out, func(a, b Satellite) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return out, nil
}
