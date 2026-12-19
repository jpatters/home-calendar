// Package hatest is an in-memory stand-in for Home Assistant's WebSocket API,
// for tests. It implements the token handshake, get_states, subscribe_entities
// (with SetState to push changes and Drop to cut connections), the entity, area
// and device registry commands and call_service, and records service calls.
// assist_satellite.announce answers as a voice device does: it lasts as long
// as DelayServices says, and another announcement to the same device in that
// time, or one made busy with BusySatellite, fails as SatelliteBusyError does;
// DropAfterAnnounce cuts the connection of an announcement it has taken, as a
// restart while the device speaks does. The assist_pipeline/pipeline list, get
// and update commands work on the pipelines given to SetPipelines, with
// update checking its fields as Home Assistant's schema does.
package hatest

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

// Token is the long-lived access token the fake accepts.
const Token = "test-ha-token"

// Entity is one entity in the fake instance.
type Entity struct {
	EntityID   string
	State      string
	Attributes map[string]any
	// Name is the entity registry's user-set name, if any.
	Name     string
	AreaID   string
	DeviceID string
	Aliases  []string
	// Exposed is whether the entity is exposed to Assist (conversation).
	Exposed bool
	// Hidden marks an entity hidden in the registry (hidden_by "user"), as
	// Home Assistant does to a switch wrapped by switch_as_x.
	Hidden bool
}

type Area struct{ ID, Name string }

// Device is a device registry entry; entities without their own area
// inherit its area.
type Device struct{ ID, AreaID string }

// Call is a recorded call_service.
type Call struct {
	Domain   string
	Service  string
	EntityID string
	Data     map[string]any
}

// Server is a running fake Home Assistant.
type Server struct {
	*httptest.Server
	mu       sync.Mutex
	entities []Entity
	areas    []Area
	devices  []Device
	calls    []Call
	// ServiceError, when set, makes every call_service fail with it.
	serviceError *Error
	serviceDelay time.Duration
	// attempts counts connections that reached the handshake; connections
	// counts those that signed in. open are the signed-in ones still up.
	attempts    int
	connections int
	open        map[*websocket.Conn]struct{}
	commands    []string
	subs        []*subscription
	// busy is how many more announcements fail as busy; announcing holds the
	// voice devices that are saying something.
	busy       int
	announcing map[string]bool
	// dropAnnounce is how many more announcements are taken and then answered
	// by cutting the connection.
	dropAnnounce int
	// pipelines are the Assist pipelines by id, preferred is the preferred
	// one's id, and refuseUpdates, when set, fails every pipeline update.
	pipelines     map[string]map[string]any
	pipelineOrder []string
	preferred     string
	refuseUpdates *Error
}

// pipelineFields are the fields assist_pipeline/pipeline/update takes, as in
// Home Assistant's PIPELINE_FIELDS: all required but prefer_local_intents.
var pipelineFields = map[string]bool{
	"conversation_engine": true, "conversation_language": true, "language": true, "name": true,
	"stt_engine": true, "stt_language": true, "tts_engine": true, "tts_language": true, "tts_voice": true,
	"wake_word_entity": true, "wake_word_id": true, "prefer_local_intents": false,
}

// SetPipelines replaces the Assist pipelines; each needs an "id". preferred
// is the preferred pipeline's id.
func (s *Server) SetPipelines(preferred string, pipelines ...map[string]any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pipelines = map[string]map[string]any{}
	s.pipelineOrder = nil
	for _, p := range pipelines {
		id, _ := p["id"].(string)
		s.pipelines[id] = copyMap(p)
		s.pipelineOrder = append(s.pipelineOrder, id)
	}
	s.preferred = preferred
}

// Pipeline returns a copy of the pipeline with id as it is now, or nil.
func (s *Server) Pipeline(id string) map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	if p, ok := s.pipelines[id]; ok {
		return copyMap(p)
	}
	return nil
}

// RefusePipelineUpdates makes every pipeline update fail with e, as Home
// Assistant does for a token whose user isn't an admin (code "unauthorized").
func (s *Server) RefusePipelineUpdates(e Error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refuseUpdates = &e
}

// AllowPipelineUpdates undoes RefusePipelineUpdates.
func (s *Server) AllowPipelineUpdates() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refuseUpdates = nil
}

func copyMap(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// pipelineCommand answers the assist_pipeline/pipeline commands it knows;
// ok is false for any other message.
func (s *Server) pipelineCommand(msg map[string]any) (result any, e *Error, ok bool) {
	switch msg["type"] {
	case "assist_pipeline/pipeline/list":
		list := []map[string]any{}
		for _, id := range s.pipelineOrder {
			list = append(list, copyMap(s.pipelines[id]))
		}
		return map[string]any{"pipelines": list, "preferred_pipeline": s.preferred}, nil, true
	case "assist_pipeline/pipeline/get":
		id, _ := msg["pipeline_id"].(string)
		if id == "" {
			id = s.preferred
		}
		p, found := s.pipelines[id]
		if !found {
			return nil, &Error{Code: "not_found", Message: "Unable to find pipeline_id " + id}, true
		}
		return copyMap(p), nil, true
	case "assist_pipeline/pipeline/update":
		if s.refuseUpdates != nil {
			return nil, s.refuseUpdates, true
		}
		id, _ := msg["pipeline_id"].(string)
		if _, found := s.pipelines[id]; !found {
			return nil, &Error{Code: "not_found", Message: "Unable to find pipeline_id " + id}, true
		}
		updated := map[string]any{"id": id}
		for k, v := range msg {
			if k == "type" || k == "id" || k == "pipeline_id" {
				continue
			}
			if _, known := pipelineFields[k]; !known {
				return nil, &Error{Code: "invalid_format", Message: "extra keys not allowed @ data['" + k + "']"}, true
			}
			updated[k] = v
		}
		for k, required := range pipelineFields {
			if _, present := msg[k]; required && !present {
				return nil, &Error{Code: "invalid_format", Message: "required key not provided @ data['" + k + "']"}, true
			}
		}
		s.pipelines[id] = updated
		return copyMap(updated), nil, true
	}
	return nil, nil, false
}

// subscription is one subscribe_entities on a connection: the entities it
// asked for (all when empty) and the id its events carry.
type subscription struct {
	conn *websocket.Conn
	id   int
	ids  map[string]bool
}

func (sub *subscription) wants(entityID string) bool {
	return len(sub.ids) == 0 || sub.ids[entityID]
}

// services are the services Home Assistant 2026.8 provides for each domain
// (from each integration's services.yaml), so a call to a service that
// doesn't exist fails here as it would on a real instance.
var services = map[string][]string{
	"light":            {"turn_on", "turn_off", "toggle"},
	"switch":           {"turn_on", "turn_off", "toggle"},
	"input_boolean":    {"turn_on", "turn_off", "toggle"},
	"fan":              {"turn_on", "turn_off", "toggle", "set_percentage", "increase_speed", "decrease_speed", "oscillate", "set_direction", "set_preset_mode"},
	"media_player":     {"turn_on", "turn_off", "toggle", "volume_up", "volume_down", "volume_set", "volume_mute", "media_play", "media_pause", "media_play_pause", "media_stop", "media_next_track", "media_previous_track", "select_source"},
	"cover":            {"open_cover", "close_cover", "stop_cover", "toggle", "set_cover_position", "open_cover_tilt", "close_cover_tilt", "stop_cover_tilt", "set_cover_tilt_position"},
	"climate":          {"turn_on", "turn_off", "toggle", "set_temperature", "set_hvac_mode", "set_fan_mode", "set_preset_mode", "set_humidity", "set_swing_mode"},
	"scene":            {"turn_on"},
	"script":           {"turn_on", "turn_off", "toggle"},
	"lock":             {"lock", "unlock", "open"},
	"assist_satellite": {"announce", "start_conversation"},
}

// busyError is how Home Assistant answers a call_service that raised
// SatelliteBusyError: a HomeAssistantError without a message.
var busyError = &Error{Code: "home_assistant_error", Message: ""}

// Error is a Home Assistant WebSocket error result.
type Error struct{ Code, Message string }

// New starts a fake instance with the given entities, areas and devices.
func New(t *testing.T, entities []Entity, areas []Area, devices []Device) *Server {
	t.Helper()
	s := &Server{entities: entities, areas: areas, devices: devices, open: map[*websocket.Conn]struct{}{}, announcing: map[string]bool{}}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/websocket", s.handle)
	s.Server = httptest.NewServer(mux)
	t.Cleanup(s.Close)
	return s
}

// Calls returns the service calls received so far.
func (s *Server) Calls() []Call {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Call(nil), s.calls...)
}

// DelayServices makes every later call_service take d before answering, as a
// slow cloud device would.
func (s *Server) DelayServices(d time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.serviceDelay = d
}

// FailServices makes every later call_service fail with code and message.
func (s *Server) FailServices(code, message string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.serviceError = &Error{Code: code, Message: message}
}

// BusySatellite makes the next n announcements fail as a busy voice device's
// do.
func (s *Server) BusySatellite(n int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.busy = n
}

// DropAfterAnnounce makes the next n announcements to a free voice device be
// taken (and recorded in Calls) and then cut the connection instead of
// answering, as a Home Assistant restart or a network failure while the device
// speaks does.
func (s *Server) DropAfterAnnounce(n int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.dropAnnounce = n
}

// SetState sets an entity's state and tells every subscription that watches
// it, as a change; an entity the fake hasn't got yet is added, as an addition.
// A state that doesn't change anything sends nothing.
func (s *Server) SetState(entityID, state string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.entities {
		if s.entities[i].EntityID != entityID {
			continue
		}
		if s.entities[i].State == state {
			return
		}
		s.entities[i].State = state
		s.push(entityID, map[string]any{"c": map[string]any{entityID: map[string]any{"+": map[string]any{"s": state}}}})
		return
	}
	e := Entity{EntityID: entityID, State: state}
	s.entities = append(s.entities, e)
	s.push(entityID, map[string]any{"a": map[string]any{entityID: compressed(e)}})
}

// RemoveEntity deletes an entity and tells every subscription that watches it.
func (s *Server) RemoveEntity(entityID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.entities = slices.DeleteFunc(s.entities, func(e Entity) bool { return e.EntityID == entityID })
	s.push(entityID, map[string]any{"r": []string{entityID}})
}

// Drop cuts every open connection, as a Home Assistant restart does.
func (s *Server) Drop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for conn := range s.open {
		conn.CloseNow()
	}
}

// Connections returns how many connections have signed in so far.
func (s *Server) Connections() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.connections
}

// Attempts returns how many connections have reached the handshake, signed in
// or not.
func (s *Server) Attempts() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.attempts
}

// Subscribers returns how many subscribe_entities subscriptions are live.
func (s *Server) Subscribers() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.subs)
}

// Commands returns the type of every command received so far, in order.
func (s *Server) Commands() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.commands)
}

// push sends msg as an event to each subscription that watches entityID. It
// must be called with s.mu held, so events reach a subscriber in order.
func (s *Server) push(entityID string, event map[string]any) {
	for _, sub := range s.subs {
		if sub.wants(entityID) {
			s.send(sub, event)
		}
	}
}

func (s *Server) send(sub *subscription, event map[string]any) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	wsjson.Write(ctx, sub.conn, map[string]any{"id": sub.id, "type": "event", "event": event})
}

// compressed is an entity in the compact form of subscribe_entities events.
func compressed(e Entity) map[string]any {
	return map[string]any{"s": e.State, "a": orEmpty(e.Attributes)}
}

// subscribeEntities answers subscribe_entities as Home Assistant does: the
// result, then one event adding every requested entity that exists, with the
// registration done first so no later change is missed.
func (s *Server) subscribeEntities(ctx context.Context, conn *websocket.Conn, id int, msg map[string]any) {
	sub := &subscription{conn: conn, id: id, ids: map[string]bool{}}
	if list, ok := msg["entity_ids"].([]any); ok {
		for _, v := range list {
			if entityID, ok := v.(string); ok {
				sub.ids[entityID] = true
			}
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.subs = append(s.subs, sub)
	s.reply(ctx, conn, id, nil, nil)
	added := map[string]any{}
	for _, e := range s.entities {
		if sub.wants(e.EntityID) {
			added[e.EntityID] = compressed(e)
		}
	}
	s.send(sub, map[string]any{"a": added})
}

// closed forgets a connection and its subscriptions.
func (s *Server) closed(conn *websocket.Conn) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.open, conn)
	s.subs = slices.DeleteFunc(s.subs, func(sub *subscription) bool { return sub.conn == conn })
}

func (s *Server) handle(w http.ResponseWriter, r *http.Request) {
	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer conn.CloseNow()
	s.mu.Lock()
	s.attempts++
	s.mu.Unlock()
	ctx := r.Context()
	if wsjson.Write(ctx, conn, map[string]any{"type": "auth_required", "ha_version": "2026.8.0"}) != nil {
		return
	}
	var auth struct {
		Type        string `json:"type"`
		AccessToken string `json:"access_token"`
	}
	if wsjson.Read(ctx, conn, &auth) != nil {
		return
	}
	if auth.Type != "auth" || auth.AccessToken != Token {
		wsjson.Write(ctx, conn, map[string]any{"type": "auth_invalid", "message": "Invalid access token or password"})
		conn.Close(websocket.StatusPolicyViolation, "")
		return
	}
	if wsjson.Write(ctx, conn, map[string]any{"type": "auth_ok", "ha_version": "2026.8.0"}) != nil {
		return
	}
	s.mu.Lock()
	s.connections++
	s.open[conn] = struct{}{}
	s.mu.Unlock()
	defer s.closed(conn)
	lastID := 0
	for {
		var msg map[string]any
		if wsjson.Read(ctx, conn, &msg) != nil {
			return
		}
		id, _ := msg["id"].(float64)
		if int(id) <= lastID {
			s.reply(ctx, conn, int(id), nil, &Error{Code: "id_reuse", Message: "Identifier values have to increase."})
			continue
		}
		lastID = int(id)
		kind, _ := msg["type"].(string)
		s.mu.Lock()
		s.commands = append(s.commands, kind)
		s.mu.Unlock()
		if kind == "subscribe_entities" {
			s.subscribeEntities(ctx, conn, lastID, msg)
			continue
		}
		satellite, announce := s.startAnnouncement(msg)
		if announce && satellite == "" {
			s.reply(ctx, conn, lastID, nil, busyError)
			continue
		}
		result, e := s.dispatch(msg)
		if satellite != "" && s.takeDrop() {
			s.endAnnouncement(satellite)
			return
		}
		if msg["type"] == "call_service" {
			s.mu.Lock()
			delay := s.serviceDelay
			s.mu.Unlock()
			select {
			case <-time.After(delay):
			case <-ctx.Done():
				s.endAnnouncement(satellite)
				return
			}
		}
		s.endAnnouncement(satellite)
		s.reply(ctx, conn, lastID, result, e)
	}
}

// startAnnouncement reports whether msg is an assist_satellite.announce and,
// when its voice device is free, marks the device as announcing and returns
// its id; for a busy device it returns "".
func (s *Server) startAnnouncement(msg map[string]any) (satellite string, announce bool) {
	if msg["type"] != "call_service" || msg["domain"] != "assist_satellite" || msg["service"] != "announce" {
		return "", false
	}
	target, _ := msg["target"].(map[string]any)
	id, _ := target["entity_id"].(string)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.busy > 0 || s.announcing[id] {
		s.busy = max(s.busy-1, 0)
		return "", true
	}
	s.announcing[id] = true
	return id, true
}

// takeDrop reports whether this announcement's connection is to be cut.
func (s *Server) takeDrop() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.dropAnnounce == 0 {
		return false
	}
	s.dropAnnounce--
	return true
}

func (s *Server) endAnnouncement(satellite string) {
	if satellite == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.announcing, satellite)
}

func (s *Server) reply(ctx context.Context, conn *websocket.Conn, id int, result any, e *Error) {
	out := map[string]any{"id": id, "type": "result", "success": e == nil}
	if e != nil {
		out["error"] = map[string]string{"code": e.Code, "message": e.Message}
	} else {
		out["result"] = result
	}
	wsjson.Write(ctx, conn, out)
}

func (s *Server) dispatch(msg map[string]any) (any, *Error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if result, e, ok := s.pipelineCommand(msg); ok {
		return result, e
	}
	switch msg["type"] {
	case "get_states":
		states := []map[string]any{}
		for _, e := range s.entities {
			states = append(states, map[string]any{"entity_id": e.EntityID, "state": e.State, "attributes": orEmpty(e.Attributes)})
		}
		return states, nil
	case "config/entity_registry/list":
		list := []map[string]any{}
		for _, e := range s.entities {
			list = append(list, s.registryEntry(e, false))
		}
		return list, nil
	case "config/entity_registry/get_entries":
		raw, _ := json.Marshal(msg["entity_ids"])
		var ids []string
		json.Unmarshal(raw, &ids)
		out := map[string]any{}
		for _, id := range ids {
			out[id] = nil
			for _, e := range s.entities {
				if e.EntityID == id {
					out[id] = s.registryEntry(e, true)
				}
			}
		}
		return out, nil
	case "get_config":
		return map[string]any{"unit_system": map[string]any{"temperature": "°C", "length": "km"}}, nil
	case "config/area_registry/list":
		list := []map[string]any{}
		for _, a := range s.areas {
			list = append(list, map[string]any{"area_id": a.ID, "name": a.Name, "aliases": []string{}})
		}
		return list, nil
	case "config/device_registry/list":
		list := []map[string]any{}
		for _, d := range s.devices {
			list = append(list, map[string]any{"id": d.ID, "area_id": nilIfEmpty(d.AreaID)})
		}
		return list, nil
	case "call_service":
		if s.serviceError != nil {
			return nil, s.serviceError
		}
		call := Call{}
		call.Domain, _ = msg["domain"].(string)
		call.Service, _ = msg["service"].(string)
		known := false
		for _, svc := range services[call.Domain] {
			known = known || svc == call.Service
		}
		if !known {
			return nil, &Error{Code: "not_found", Message: "Service " + call.Domain + "." + call.Service + " not found."}
		}
		if target, ok := msg["target"].(map[string]any); ok {
			call.EntityID, _ = target["entity_id"].(string)
		}
		call.Data, _ = msg["service_data"].(map[string]any)
		s.calls = append(s.calls, call)
		return map[string]any{"context": map[string]any{"id": "ctx"}}, nil
	}
	return nil, &Error{Code: "unknown_command", Message: "Unknown command."}
}

func (s *Server) registryEntry(e Entity, extended bool) map[string]any {
	entry := map[string]any{
		"entity_id": e.EntityID,
		"name":      nilIfEmpty(e.Name),
		"area_id":   nilIfEmpty(e.AreaID),
		"device_id": nilIfEmpty(e.DeviceID),
		"options":   map[string]any{"conversation": map[string]any{"should_expose": e.Exposed}},
		"hidden_by": nil,
	}
	if e.Hidden {
		entry["hidden_by"] = "user"
	}
	if extended {
		entry["aliases"] = append([]string{}, e.Aliases...)
	}
	return entry
}

func orEmpty(m map[string]any) map[string]any {
	if m == nil {
		return map[string]any{}
	}
	return m
}

func nilIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}
