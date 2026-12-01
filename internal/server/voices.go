package server

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"slices"
	"time"

	"github.com/jpatters/home-calendar/internal/agent"
	"github.com/jpatters/home-calendar/internal/voices"
)

// The household's voices are private: they are served only by these
// endpoints and never broadcast or included in the config.

// maxHeardBody bounds a hearing from voiceprint: an embedding and a few
// seconds of 16 kHz mono WAV, base64-encoded.
const maxHeardBody = 2 << 20

// heardFor is how long a hearing can wait for the spoken request it belongs
// to.
const heardFor = 5 * time.Second

// askNameAfter is how many hearings an unnamed voice needs before Ziggy asks
// who it is.
const askNameAfter = 3

type hearing struct {
	result voices.Result
	at     time.Time
}

func (s *Server) handleVoiceHeard(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Embedding []float32 `json:"embedding"`
		Seconds   float64   `json:"seconds"`
		WAV       []byte    `json:"wav"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxHeardBody)).Decode(&body); err != nil {
		s.setHeard(voices.Result{}, s.now())
		writeError(w, http.StatusBadRequest, "The request body isn't a hearing.")
		return
	}
	at := s.now()
	res, err := s.voices.Identify(voices.Heard{Embedding: body.Embedding, Seconds: body.Seconds, WAV: body.WAV, At: at})
	if err != nil {
		// The hearing belonged to this utterance, so an earlier one mustn't
		// be taken for it.
		s.setHeard(voices.Result{}, at)
	}
	if errors.Is(err, voices.ErrBadEmbedding) {
		writeError(w, http.StatusBadRequest, sentence(err.Error()))
		return
	}
	if err != nil {
		log.Printf("voices: %v", err)
		writeError(w, http.StatusInternalServerError, "That hearing couldn't be saved.")
		return
	}
	s.setHeard(res, at)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) setHeard(r voices.Result, at time.Time) {
	s.heardMu.Lock()
	s.heard = &hearing{result: r, at: at}
	s.heardMu.Unlock()
}

// speaker takes the latest hearing for a spoken request, if it's recent, so
// each hearing serves one request. An unnamed voice heard often enough is
// asked its name, once.
func (s *Server) speaker() agent.Speaker {
	s.heardMu.Lock()
	h := s.heard
	s.heard = nil
	s.heardMu.Unlock()
	if h == nil || s.now().Sub(h.at) > heardFor {
		return agent.Speaker{}
	}
	r := h.result
	sp := agent.Speaker{VoiceID: r.VoiceID, Name: r.Name, Heard: r.Heard}
	if r.VoiceID != "" && r.Name != "" {
		sp.OwnCalendars, sp.OtherCalendars, sp.SharedCalendars = s.calendarsFor(r.VoiceID)
	}
	if r.VoiceID != "" && r.Name == "" && r.Heard >= askNameAfter && !r.Asked {
		sp.AskName = true
		if err := s.voices.MarkAsked(r.VoiceID); err != nil {
			log.Printf("voices: %v", err)
		}
	}
	return sp
}

// calendarsFor sorts the configured calendars, by name, into those that are
// the voice's, those only other voices have, and those no voice has. Ids of
// calendars that are no longer configured are ignored. Nothing is returned
// for a voice with no configured calendar, since Ziggy then has nothing to
// tell.
func (s *Server) calendarsFor(voiceID string) (own, others, nobodys []string) {
	owners := map[string][]string{}
	for _, v := range s.voices.List() {
		for _, id := range v.Calendars {
			owners[id] = append(owners[id], v.ID)
		}
	}
	for _, c := range s.cfg.Get().Calendars {
		switch {
		case slices.Contains(owners[c.ID], voiceID):
			own = append(own, c.Name)
		case len(owners[c.ID]) > 0:
			others = append(others, c.Name)
		default:
			nobodys = append(nobodys, c.Name)
		}
	}
	if len(own) == 0 {
		return nil, nil, nil
	}
	return own, others, nobodys
}

func (s *Server) handleListVoices(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string][]voices.Voice{"voices": s.voices.List()})
}

// handleRenameVoice changes a voice's name, its calendars, or both; what the
// body leaves out stays as it is. A body with neither is a bad name.
func (s *Server) handleRenameVoice(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name      *string   `json:"name"`
		Calendars *[]string `json:"calendars"`
	}
	if !decodeAuthBody(w, r, &body) {
		return
	}
	id := r.PathValue("id")
	var v voices.Voice
	var err error
	if body.Name != nil || body.Calendars == nil {
		name := ""
		if body.Name != nil {
			name = *body.Name
		}
		if v, err = s.voices.Rename(id, name); err != nil {
			writeVoiceError(w, err)
			return
		}
		id = v.ID
	}
	if body.Calendars != nil {
		if v, err = s.voices.SetCalendars(id, *body.Calendars); err != nil {
			writeVoiceError(w, err)
			return
		}
	}
	writeJSON(w, http.StatusOK, v)
}

func (s *Server) handleMergeVoice(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Into string `json:"into"`
	}
	if !decodeAuthBody(w, r, &body) {
		return
	}
	if err := s.voices.Merge(r.PathValue("id"), body.Into); err != nil {
		writeVoiceError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleDeleteVoice(w http.ResponseWriter, r *http.Request) {
	if err := s.voices.Delete(r.PathValue("id")); err != nil {
		writeVoiceError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleVoiceClip(w http.ResponseWriter, r *http.Request) {
	wav, err := s.voices.Clip(r.PathValue("id"), r.PathValue("clip"))
	if err != nil {
		writeVoiceError(w, err)
		return
	}
	w.Header().Set("Content-Type", "audio/wav")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(wav)
}

func writeVoiceError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, voices.ErrNotFound):
		writeError(w, http.StatusNotFound, "That voice doesn't exist.")
	case errors.Is(err, voices.ErrInvalid), errors.Is(err, voices.ErrAlreadyNamed), errors.Is(err, voices.ErrSameVoice),
		errors.Is(err, voices.ErrNameTaken), errors.Is(err, voices.ErrNotNamed):
		writeError(w, http.StatusBadRequest, sentence(err.Error()))
	default:
		log.Printf("voices: %v", err)
		writeError(w, http.StatusInternalServerError, "The voices couldn't be saved.")
	}
}
