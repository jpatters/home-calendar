package homeassistant

import (
	"context"
)

// Pipeline is a Home Assistant Assist pipeline and the text-to-speech voice
// it speaks in now.
type Pipeline struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Voice string `json:"voice"`
}

// Pipelines lists the Assist pipelines, in Home Assistant's order.
func (c *Client) Pipelines(ctx context.Context) ([]Pipeline, error) {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	conn, err := c.connect(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.close()
	var list struct {
		Pipelines []struct {
			ID       string `json:"id"`
			Name     string `json:"name"`
			TTSVoice string `json:"tts_voice"`
		} `json:"pipelines"`
	}
	if err := conn.command(ctx, map[string]any{"type": "assist_pipeline/pipeline/list"}, &list); err != nil {
		return nil, err
	}
	out := make([]Pipeline, 0, len(list.Pipelines))
	for _, p := range list.Pipelines {
		out = append(out, Pipeline{ID: p.ID, Name: p.Name, Voice: p.TTSVoice})
	}
	return out, nil
}

// SetPipelineVoice makes the Assist pipeline pipelineID speak in voice. Home
// Assistant's update replaces the whole pipeline, so it sends back every
// field the pipeline has, as Home Assistant gave them, with only the voice
// changed. Home Assistant lets only an admin's token do this.
func (c *Client) SetPipelineVoice(ctx context.Context, pipelineID, voice string) error {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	conn, err := c.connect(ctx)
	if err != nil {
		return err
	}
	defer conn.close()
	var pipeline map[string]any
	if err := conn.command(ctx, map[string]any{"type": "assist_pipeline/pipeline/get", "pipeline_id": pipelineID}, &pipeline); err != nil {
		return err
	}
	delete(pipeline, "id")
	pipeline["type"] = "assist_pipeline/pipeline/update"
	pipeline["pipeline_id"] = pipelineID
	pipeline["tts_voice"] = voice
	return conn.command(ctx, pipeline, nil)
}
