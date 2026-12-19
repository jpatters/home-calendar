package homeassistant_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/jpatters/home-calendar/internal/homeassistant"
	"github.com/jpatters/home-calendar/internal/homeassistant/hatest"
)

func kitchenPipeline() map[string]any {
	return map[string]any{
		"id":                    "01kitchen",
		"name":                  "Kitchen",
		"language":              "en",
		"conversation_engine":   "conversation.webhook_ziggy",
		"conversation_language": "en",
		"stt_engine":            "stt.faster_whisper",
		"stt_language":          "en",
		"tts_engine":            "tts.elevenlabs",
		"tts_language":          "en",
		"tts_voice":             "ziggyVoice123",
		"wake_word_entity":      "wake_word.openwakeword",
		"wake_word_id":          "hey_ziggy",
		"prefer_local_intents":  false,
	}
}

// pipelineHome has two Assist pipelines; Kitchen is preferred.
func pipelineHome(t *testing.T) *hatest.Server {
	t.Helper()
	ha := hatest.New(t, nil, nil, nil)
	office := kitchenPipeline()
	office["id"], office["name"], office["tts_voice"] = "02office", "Office", "officeVoice"
	ha.SetPipelines("01kitchen", kitchenPipeline(), office)
	return ha
}

func TestPipelinesListsEachPipelineWithItsVoice(t *testing.T) {
	ha := pipelineHome(t)

	got, err := homeassistant.New(ha.URL, hatest.Token).Pipelines(context.Background())

	if err != nil {
		t.Fatalf("Pipelines: %v", err)
	}
	want := []homeassistant.Pipeline{
		{ID: "01kitchen", Name: "Kitchen", Voice: "ziggyVoice123"},
		{ID: "02office", Name: "Office", Voice: "officeVoice"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Pipelines = %+v, want %+v", got, want)
	}
}

func TestSetPipelineVoiceChangesOnlyTheVoice(t *testing.T) {
	ha := pipelineHome(t)

	err := homeassistant.New(ha.URL, hatest.Token).SetPipelineVoice(context.Background(), "01kitchen", "uBy7Ka07RtFbWRbno0s3")

	if err != nil {
		t.Fatalf("SetPipelineVoice: %v", err)
	}
	want := kitchenPipeline()
	want["tts_voice"] = "uBy7Ka07RtFbWRbno0s3"
	if got := ha.Pipeline("01kitchen"); !reflect.DeepEqual(got, want) {
		t.Errorf("pipeline after = %v, want %v", got, want)
	}
	if got := ha.Pipeline("02office")["tts_voice"]; got != "officeVoice" {
		t.Errorf("the other pipeline's voice = %v, want it unchanged", got)
	}
}

func TestSetPipelineVoiceReportsWhatHomeAssistantRefused(t *testing.T) {
	ha := pipelineHome(t)
	ha.RefusePipelineUpdates(hatest.Error{Code: "unauthorized", Message: "Unauthorized"})

	err := homeassistant.New(ha.URL, hatest.Token).SetPipelineVoice(context.Background(), "01kitchen", "uBy7Ka07RtFbWRbno0s3")

	if err == nil || !strings.Contains(err.Error(), "Unauthorized") {
		t.Errorf("SetPipelineVoice = %v, want Home Assistant's refusal", err)
	}
	if got := ha.Pipeline("01kitchen")["tts_voice"]; got != "ziggyVoice123" {
		t.Errorf("voice = %v, want it unchanged", got)
	}
}

func TestSetPipelineVoiceForAPipelineThatIsGoneSaysSo(t *testing.T) {
	ha := pipelineHome(t)

	err := homeassistant.New(ha.URL, hatest.Token).SetPipelineVoice(context.Background(), "03gone", "uBy7Ka07RtFbWRbno0s3")

	if err == nil || !strings.Contains(err.Error(), "03gone") {
		t.Errorf("SetPipelineVoice = %v, want an error naming the missing pipeline", err)
	}
}

func TestPipelinesWithAWrongTokenIsErrBadToken(t *testing.T) {
	ha := pipelineHome(t)

	_, err := homeassistant.New(ha.URL, "wrong").Pipelines(context.Background())

	if !errors.Is(err, homeassistant.ErrBadToken) {
		t.Errorf("Pipelines = %v, want ErrBadToken", err)
	}
}
