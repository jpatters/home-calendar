package server

import (
	"context"
	"net/http"

	"github.com/jpatters/home-calendar/internal/homeassistant"
	"github.com/jpatters/home-calendar/internal/types"
)

// voiceSwitch says which pipeline should speak in which voice after a save
// changed prev into saved: the saved persona's voice, when there is a
// pipeline, the voice isn't "" and either the voice to speak in or the
// pipeline changed, or the last switch failed (pending). ok is false when the
// voice is to be left as it is.
func voiceSwitch(prev, saved types.Agent, pending bool) (pipeline, voice string, ok bool) {
	pipeline, voice = saved.VoicePipeline, saved.PersonaVoices[saved.Persona]
	if pipeline == "" || voice == "" {
		return "", "", false
	}
	changed := prev.VoicePipeline != pipeline || prev.PersonaVoices[prev.Persona] != voice
	return pipeline, voice, changed || pending
}

// switchVoice makes Home Assistant's voice pipeline speak in the saved
// persona's voice when the save changed it, or when the last switch failed.
// It does nothing without Home Assistant. It runs to the end even if the
// admin page goes away, within SetPipelineVoice's own time limit, so a switch
// is never cut off halfway.
func (s *Server) switchVoice(ctx context.Context, prev, saved types.Agent) error {
	pipeline, voice, ok := voiceSwitch(prev, saved, s.voicePending.Load())
	ha := s.secrets.HomeAssistant()
	if !ok || ha.URL == "" || ha.Token == "" {
		return nil
	}
	err := homeassistant.New(ha.URL, ha.Token).SetPipelineVoice(context.WithoutCancel(ctx), pipeline, voice)
	s.voicePending.Store(err != nil)
	return err
}

// handleGetPipelines lists Home Assistant's Assist pipelines, for choosing
// the one whose voice follows the persona.
func (s *Server) handleGetPipelines(w http.ResponseWriter, r *http.Request) {
	ha := s.secrets.HomeAssistant()
	if ha.URL == "" || ha.Token == "" {
		writeError(w, http.StatusConflict, "Home Assistant isn't connected.")
		return
	}
	list, err := homeassistant.New(ha.URL, ha.Token).Pipelines(r.Context())
	if err != nil {
		writeError(w, http.StatusBadGateway, sentence(err.Error()))
		return
	}
	writeJSON(w, http.StatusOK, list)
}
