package tools

import (
	"context"

	"github.com/jpatters/home-calendar/internal/agent"
	"github.com/jpatters/home-calendar/internal/voices"
)

// VoiceNamer is satisfied by *voices.Store.
type VoiceNamer interface {
	NameUnnamed(id, name string) (voices.Voice, error)
}

type nameVoiceArgs struct {
	VoiceID string `json:"voice_id"`
	Name    string `json:"name"`
}

type voiceResult struct {
	VoiceID string `json:"voice_id"`
	Name    string `json:"name"`
}

func nameVoice(d Deps) agent.Tool {
	return tool[nameVoiceArgs]{
		name:        "name_voice",
		description: "Save the name of a voice you don't have a name for yet, once that person has told you who they are. A voice that already has a name can't be renamed, and a voice can't be given a name another voice already has.",
		schema: object(map[string]any{
			"voice_id": prop("string", "The voice's id, like v3, as this turn gave it."),
			"name":     prop("string", "The person's name, at most 40 characters."),
		}),
		fn: func(ctx context.Context, a nameVoiceArgs) (any, error) {
			v, err := d.Voices.NameUnnamed(a.VoiceID, a.Name)
			if err != nil {
				return nil, err
			}
			return voiceResult{VoiceID: v.ID, Name: v.Name}, nil
		},
	}
}
