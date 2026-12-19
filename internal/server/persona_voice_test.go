package server

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/jpatters/home-calendar/internal/homeassistant/hatest"
	"github.com/jpatters/home-calendar/internal/types"
)

const (
	ziggyVoice  = "ziggyVoice123"
	vikramVoice = "uBy7Ka07RtFbWRbno0s3"
)

// voicePipelineHome is a Home Assistant whose one Assist pipeline speaks in
// Ziggy's voice.
func voicePipelineHome(t *testing.T) *hatest.Server {
	t.Helper()
	ha := hatest.New(t, nil, nil, nil)
	ha.SetPipelines("01kitchen", map[string]any{
		"id": "01kitchen", "name": "Kitchen", "language": "en",
		"conversation_engine": "conversation.webhook_ziggy", "conversation_language": "en",
		"stt_engine": "stt.faster_whisper", "stt_language": "en",
		"tts_engine": "tts.elevenlabs", "tts_language": "en", "tts_voice": ziggyVoice,
		"wake_word_entity": "wake_word.openwakeword", "wake_word_id": "hey_ziggy",
		"prefer_local_intents": false,
	})
	return ha
}

func startVoiceApp(t *testing.T, ha *hatest.Server) *httptest.Server {
	t.Helper()
	haURL, haToken := "", ""
	if ha != nil {
		haURL, haToken = ha.URL, hatest.Token
	}
	t.Setenv("HOME_ASSISTANT_URL", haURL)
	t.Setenv("HOME_ASSISTANT_TOKEN", haToken)
	t.Setenv("OPENAI_API_KEY", "")
	t.Setenv("GOOGLE_SERVICE_ACCOUNT_JSON", "")
	_, app := startServerWith(t, t.TempDir(), true, "", nil)
	return app
}

// saveAgent changes the saved agent settings with edit through the admin
// API and returns the response's status and body.
func saveAgent(t *testing.T, app *httptest.Server, edit func(*types.Agent)) (int, string) {
	t.Helper()
	resp, err := http.Get(app.URL + "/api/config")
	if err != nil {
		t.Fatalf("GET config: %v", err)
	}
	var cfg types.Config
	json.NewDecoder(resp.Body).Decode(&cfg)
	resp.Body.Close()
	edit(&cfg.Agent)
	raw, _ := json.Marshal(cfg)
	req, _ := http.NewRequest(http.MethodPut, app.URL+"/api/config", bytes.NewReader(raw))
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("PUT config: %v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(body)
}

func savedAgent(t *testing.T, app *httptest.Server) types.Agent {
	t.Helper()
	resp, err := http.Get(app.URL + "/api/config")
	if err != nil {
		t.Fatalf("GET config: %v", err)
	}
	defer resp.Body.Close()
	var cfg types.Config
	json.NewDecoder(resp.Body).Decode(&cfg)
	return cfg.Agent
}

func setUpVoices(a *types.Agent) {
	a.PersonaVoices = map[string]string{"ziggy": ziggyVoice, "callcentre": vikramVoice}
	a.VoicePipeline = "01kitchen"
}

func pipelineUpdates(ha *hatest.Server) int {
	n := 0
	for _, c := range ha.Commands() {
		if c == "assist_pipeline/pipeline/update" {
			n++
		}
	}
	return n
}

func TestSwitchingPersonaSwitchesThePipelineVoice(t *testing.T) {
	ha := voicePipelineHome(t)
	app := startVoiceApp(t, ha)
	saveAgent(t, app, setUpVoices)

	if status, body := saveAgent(t, app, func(a *types.Agent) { a.Persona = "callcentre" }); status != http.StatusOK {
		t.Fatalf("switch to Vikram = %d %s", status, body)
	}
	if got := ha.Pipeline("01kitchen")["tts_voice"]; got != vikramVoice {
		t.Errorf("voice after switching to Vikram = %v, want %v", got, vikramVoice)
	}

	if status, body := saveAgent(t, app, func(a *types.Agent) { a.Persona = "ziggy" }); status != http.StatusOK {
		t.Fatalf("switch back to Ziggy = %d %s", status, body)
	}
	if got := ha.Pipeline("01kitchen")["tts_voice"]; got != ziggyVoice {
		t.Errorf("voice after switching back = %v, want %v", got, ziggyVoice)
	}
}

func TestChangingTheVoiceOfTheCurrentPersonaSwitchesThePipelineVoice(t *testing.T) {
	ha := voicePipelineHome(t)
	app := startVoiceApp(t, ha)
	saveAgent(t, app, func(a *types.Agent) { setUpVoices(a); a.Persona = "callcentre" })

	saveAgent(t, app, func(a *types.Agent) { a.PersonaVoices["callcentre"] = "anotherVoice" })

	if got := ha.Pipeline("01kitchen")["tts_voice"]; got != "anotherVoice" {
		t.Errorf("voice = %v, want anotherVoice", got)
	}
}

func TestAnEmptyVoiceLeavesThePipelineVoiceAlone(t *testing.T) {
	ha := voicePipelineHome(t)
	app := startVoiceApp(t, ha)
	saveAgent(t, app, func(a *types.Agent) { setUpVoices(a); a.PersonaVoices["callcentre"] = "" })

	saveAgent(t, app, func(a *types.Agent) { a.Persona = "callcentre" })

	if got := ha.Pipeline("01kitchen")["tts_voice"]; got != ziggyVoice {
		t.Errorf("voice = %v, want it unchanged", got)
	}
}

func TestWithoutAPipelineNoVoiceIsChanged(t *testing.T) {
	ha := voicePipelineHome(t)
	app := startVoiceApp(t, ha)
	saveAgent(t, app, func(a *types.Agent) { setUpVoices(a); a.VoicePipeline = "" })

	saveAgent(t, app, func(a *types.Agent) { a.Persona = "callcentre" })

	if n := pipelineUpdates(ha); n != 0 {
		t.Errorf("pipeline updates = %d, want none", n)
	}
}

func TestASaveThatDoesNotTouchTheVoiceSendsNoUpdate(t *testing.T) {
	ha := voicePipelineHome(t)
	app := startVoiceApp(t, ha)
	saveAgent(t, app, setUpVoices)
	before := pipelineUpdates(ha)

	saveAgent(t, app, func(a *types.Agent) { a.QuietStart = "21:00" })

	if n := pipelineUpdates(ha); n != before {
		t.Errorf("pipeline updates = %d, want still %d", n, before)
	}
}

func TestARefusedVoiceSwitchKeepsTheSaveAndSaysTheVoiceDidNotChange(t *testing.T) {
	ha := voicePipelineHome(t)
	ha.RefusePipelineUpdates(hatest.Error{Code: "unauthorized", Message: "Unauthorized"})
	app := startVoiceApp(t, ha)
	saveAgent(t, app, setUpVoices)

	status, body := saveAgent(t, app, func(a *types.Agent) { a.Persona = "callcentre" })

	if status != http.StatusBadGateway || !strings.Contains(body, "Saved, but Home Assistant didn't change the voice") || !strings.Contains(body, "Unauthorized") || !strings.Contains(body, "next save") {
		t.Errorf("save = %d %s, want 502 saying the voice didn't change and why", status, body)
	}
	if got := savedAgent(t, app).Persona; got != "callcentre" {
		t.Errorf("saved persona = %q, want callcentre", got)
	}
}

func TestThePipelinesAreListedForChoosing(t *testing.T) {
	ha := voicePipelineHome(t)
	app := startVoiceApp(t, ha)

	resp, err := http.Get(app.URL + "/api/agent/home-assistant/pipelines")
	if err != nil {
		t.Fatalf("GET pipelines: %v", err)
	}
	defer resp.Body.Close()
	var list []map[string]string
	json.NewDecoder(resp.Body).Decode(&list)

	want := []map[string]string{{"id": "01kitchen", "name": "Kitchen", "voice": ziggyVoice}}
	if resp.StatusCode != http.StatusOK || !slices.EqualFunc(list, want, func(a, b map[string]string) bool {
		return a["id"] == b["id"] && a["name"] == b["name"] && a["voice"] == b["voice"]
	}) {
		t.Errorf("pipelines = %d %v, want %v", resp.StatusCode, list, want)
	}
}

func TestPipelinesNeedHomeAssistant(t *testing.T) {
	app := startVoiceApp(t, nil)

	resp, err := http.Get(app.URL + "/api/agent/home-assistant/pipelines")
	if err != nil {
		t.Fatalf("GET pipelines: %v", err)
	}
	resp.Body.Close()

	if resp.StatusCode != http.StatusConflict {
		t.Errorf("status = %d, want 409", resp.StatusCode)
	}
}

func TestAVoiceSwitchThatFailedIsTriedAgainAtTheNextSave(t *testing.T) {
	ha := voicePipelineHome(t)
	app := startVoiceApp(t, ha)
	saveAgent(t, app, setUpVoices)
	ha.RefusePipelineUpdates(hatest.Error{Code: "unauthorized", Message: "Unauthorized"})
	saveAgent(t, app, func(a *types.Agent) { a.Persona = "callcentre" })
	ha.AllowPipelineUpdates()

	status, body := saveAgent(t, app, func(a *types.Agent) { a.QuietStart = "21:00" })

	if status != http.StatusOK {
		t.Fatalf("save = %d %s", status, body)
	}
	if got := ha.Pipeline("01kitchen")["tts_voice"]; got != vikramVoice {
		t.Errorf("voice = %v, want the switch that failed to be made now", got)
	}
}

func TestSwitchingBetweenPersonasWithTheSameVoiceSendsNoUpdate(t *testing.T) {
	ha := voicePipelineHome(t)
	app := startVoiceApp(t, ha)
	saveAgent(t, app, func(a *types.Agent) {
		a.PersonaVoices = map[string]string{"ziggy": ziggyVoice, "callcentre": ziggyVoice}
		a.VoicePipeline = "01kitchen"
	})
	before := pipelineUpdates(ha)

	saveAgent(t, app, func(a *types.Agent) { a.Persona = "callcentre" })

	if n := pipelineUpdates(ha); n != before {
		t.Errorf("pipeline updates = %d, want still %d", n, before)
	}
}
