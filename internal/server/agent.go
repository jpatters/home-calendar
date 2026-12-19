package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jpatters/home-calendar/internal/agent"
	"github.com/jpatters/home-calendar/internal/agent/tools"
	"github.com/jpatters/home-calendar/internal/chatgpt"
	"github.com/jpatters/home-calendar/internal/dadjoke"
	"github.com/jpatters/home-calendar/internal/gcal"
	"github.com/jpatters/home-calendar/internal/homeassistant"
	"github.com/jpatters/home-calendar/internal/reminders"
	"github.com/jpatters/home-calendar/internal/types"
)

// maxConverseBody bounds a converse request. Home Assistant's Webhook
// Conversation integration sends every exposed entity and the conversation so
// far with each query, which reaches hundreds of KB in a large home.
const maxConverseBody = 4 << 20

const agentDisabledReply = "I'm switched off right now. You can turn me on in the calendar's settings."

// newAgent builds Ziggy and the Sign in with ChatGPT client. Credentials
// come from the secrets store (where env vars override stored values) and are
// re-read by refreshAgent whenever they change, so admin edits take effect
// without a restart. Dad jokes come from jokesURL, when set; timeout, when
// set, limits each turn instead of the agent's default.
func (s *Server) newAgent(issuer, jokesURL string, timeout time.Duration) {
	s.chatgpt = chatgpt.New(chatgpt.Options{
		Issuer:   issuer,
		Secrets:  s.secrets,
		OnChange: s.refreshAgent,
	})
	var joke func() string
	if jokesURL != "" {
		joke = dadjoke.New(jokesURL, nil).Maybe
	}
	s.agent = agent.New(agent.Options{
		Token:    s.agentToken,
		Config:   s.cfg.Get,
		Memories: s.memories,
		Hobbies:  s.hobbies.List,
		Weather:  s.weather.Snapshot,
		Hockey:   s.hockey.Snapshot,
		Baseball: s.baseball.Snapshot,
		RoomDark: s.room.Dark,
		Timers:   s.timers.List,
		OnState: func(snap *types.AgentSnapshot) {
			s.hub.Broadcast(Frame{Type: "agent", Agent: snap})
		},
		Joke:    joke,
		Timeout: timeout,
	})
	s.refreshAgent()
}

// refreshAgent rebuilds the agent's capabilities from the current
// credentials and personality: whether it has a credential, the Google
// Calendar client and the tools that depend on it, and the diary, which only
// a personality in the pixel room reads. It publishes an agent frame, and moves the lights watcher
// to the current Home Assistant.
func (s *Server) refreshAgent() {
	s.credMu.Lock()
	defer s.credMu.Unlock()
	deps := tools.Deps{
		Config:   s.cfg.Get,
		Events:   s.ical,
		Hockey:   s.hockey,
		Baseball: s.baseball,
		Weather:  s.weather,
		Tide:     s.tide,
		HotTub:   s.hottub,
		Pool:     s.pool,
		Memories: s.memories,
		Voices:   s.voices,
		Screen:   s.screen,
		Hobbies:  s.hobbies.List,
		Timers:   s.timers,
		Now:      s.now,
	}
	if agent.InRoom(s.cfg.Get()) {
		deps.Diary = s.diary
	}
	if client := s.googleCalendarClient(); client != nil {
		deps.Calendar = client
	}
	if ha := s.secrets.HomeAssistant(); ha.URL != "" && ha.Token != "" {
		deps.Home = homeassistant.New(ha.URL, ha.Token)
	}
	if rem := s.secrets.Reminders(); rem.URL != "" && rem.Token != "" {
		deps.Lists = reminders.New(rem.URL, rem.Token)
	}
	s.agent.SetCapabilities(agent.Capabilities{
		Ready:            s.chatgpt.Status().SignedIn || s.secrets.OpenAIKey().Value != "",
		CalendarWritable: deps.Calendar != nil,
		Tools:            agent.NewRegistry(tools.All(deps)...),
	})
	s.applyRoomLights()
}

// agentToken is the bearer credential for a model request: the ChatGPT
// access token when signed in, else the OpenAI API key.
func (s *Server) agentToken(ctx context.Context) (string, error) {
	if s.chatgpt.Status().SignedIn {
		tok, err := s.chatgpt.AccessToken(ctx)
		if errors.Is(err, chatgpt.ErrSignedOut) {
			return "", fmt.Errorf("%w: %w", agent.ErrSignInAgain, err)
		}
		if err != nil {
			return "", err
		}
		if tok != "" {
			return tok, nil
		}
	}
	return s.secrets.OpenAIKey().Value, nil
}

func (s *Server) googleCalendarClient() *gcal.Client {
	value := s.secrets.GoogleServiceAccount().Value
	if strings.TrimSpace(value) == "" {
		return nil
	}
	creds, err := gcal.LoadCredentials(value)
	if err != nil {
		log.Printf("agent: calendar writes disabled: %v", err)
		return nil
	}
	client, err := gcal.New(s.rootCtx, creds)
	if err != nil {
		log.Printf("agent: calendar writes disabled: %v", err)
		return nil
	}
	return client
}

// handleGetAgent reports the agent's latest state, including whether it has
// a credential and calendar write access, without revealing any secret.
func (s *Server) handleGetAgent(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.agent.Snapshot())
}

// handleAgentConverse implements Home Assistant's Webhook Conversation
// contract: it reads {conversation_id, query} and answers {"output": text},
// which Home Assistant speaks. That integration treats any non-200 as a
// failure and speaks nothing, so every answerable request (including "the
// agent is off" and model failures) is a 200 whose output explains itself.
func (s *Server) handleAgentConverse(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ConversationID string `json:"conversation_id"`
		Query          string `json:"query"`
		Stream         bool   `json:"stream"`
		DeviceID       string `json:"device_id"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxConverseBody)).Decode(&body); err != nil || strings.TrimSpace(body.Query) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"output": "I didn't catch that."})
		return
	}
	if !s.cfg.Get().Agent.Enabled {
		writeSpoken(w, body.Stream, agentDisabledReply, false)
		return
	}
	converse := s.agent.Converse
	query := strings.TrimSpace(body.Query)
	// The diary names the speaker only when the voice is a named one.
	var speakerName string
	if body.DeviceID != "" {
		speaker := s.speaker()
		speakerName = speaker.Name
		converse = func(ctx context.Context, conversationID, text string, onText func(string), onPause func()) (string, error) {
			return s.agent.ConverseSpoken(ctx, conversationID, text, speaker, onText, onPause)
		}
	}
	var out *spokenStream
	var onText func(string)
	var onPause func()
	if body.Stream {
		out = newSpokenStream(w)
		onText = out.item
		onPause = out.pause
	}
	reply, err := converse(r.Context(), body.ConversationID, query, onText, onPause)
	if err != nil {
		log.Printf("agent: %v", err)
	} else {
		// Queued here and saved by another goroutine: net/http sends a
		// handler's buffered reply only once the handler returns, so a save
		// in this goroutine would delay it.
		s.logConversation(speakerName, query, reply)
	}
	// A voice device keeps listening after a spoken question, so the answer
	// needs no wake word. Nothing else does: with nobody speaking, Home
	// Assistant listens for a fixed 15 seconds. Apologies never do, since
	// trying again by voice won't help. Webhook Conversation passes this on
	// from version 1.13.0 of the jpatters fork.
	listen := body.DeviceID != "" && err == nil && strings.HasSuffix(strings.TrimSpace(reply), "?")
	if out == nil {
		writeSpoken(w, false, reply, listen)
		return
	}
	switch {
	case !out.started:
		out.item(reply)
	case err != nil:
		// Home Assistant may already be saying the text streamed so far.
		out.item(" " + reply)
	}
	out.end(listen)
}

// spokenStream answers Home Assistant's Webhook Conversation integration
// with newline-delimited JSON: text items, each sent as soon as it's
// written, then an end marker.
type spokenStream struct {
	w       http.ResponseWriter
	enc     *json.Encoder
	started bool
}

func newSpokenStream(w http.ResponseWriter) *spokenStream {
	w.Header().Set("Content-Type", "application/x-ndjson")
	return &spokenStream{w: w, enc: json.NewEncoder(w)}
}

// haSpeaksAfter is how many characters of a streamed reply Home Assistant
// waits for before it starts speaking it (STREAM_RESPONSE_CHARS in its
// assist pipeline).
const haSpeaksAfter = 60

// item streams text. The first is led by spaces, which aren't spoken, past
// haSpeaksAfter, so Home Assistant starts speaking it straight away rather
// than waiting for more, which may only come after a tool. The spaces go in
// front because a piece can end mid-word.
func (s *spokenStream) item(text string) {
	if n := utf8.RuneCountInString(text); !s.started && n <= haSpeaksAfter && strings.TrimSpace(text) != "" {
		text = strings.Repeat(" ", haSpeaksAfter+1-n) + text
	}
	s.started = true
	_ = s.enc.Encode(map[string]string{"type": "item", "content": text})
	if f, ok := s.w.(http.Flusher); ok {
		f.Flush()
	}
}

// pause streams a blank line. Home Assistant's text-to-speech engine splits
// the stream into sentences and releases one only when the next starts or the
// stream ends, so what Ziggy said before a slow tool would be heard only after
// the tool. A blank line ends the sentence at once and isn't spoken.
func (s *spokenStream) pause() {
	s.item("\n\n")
}

// end finishes the stream; listen asks the voice device to keep listening
// for a follow-up.
func (s *spokenStream) end(listen bool) {
	end := map[string]any{"type": "end"}
	if listen {
		end["continue_conversation"] = true
	}
	_ = s.enc.Encode(end)
}

// writeSpoken answers Home Assistant's Webhook Conversation integration with
// the whole reply: a single {"output"} object, or, when it asked to stream,
// the reply as one item followed by an end marker. listen asks the voice
// device to keep listening for a follow-up.
func writeSpoken(w http.ResponseWriter, stream bool, reply string, listen bool) {
	if !stream {
		out := map[string]any{"output": reply}
		if listen {
			out["continue_conversation"] = true
		}
		writeJSON(w, http.StatusOK, out)
		return
	}
	out := newSpokenStream(w)
	out.item(reply)
	out.end(listen)
}
