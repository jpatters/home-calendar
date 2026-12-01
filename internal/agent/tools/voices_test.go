package tools_test

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/jpatters/home-calendar/internal/agent/tools"
	"github.com/jpatters/home-calendar/internal/voices"
)

// voiceDeps returns deps with a voice store that has heard one voice, v1.
func voiceDeps(t *testing.T) (tools.Deps, *voices.Store) {
	t.Helper()
	store, err := voices.Open(filepath.Join(t.TempDir(), "voices.json"))
	if err != nil {
		t.Fatalf("voices.Open: %v", err)
	}
	if _, err := store.Identify(voices.Heard{Embedding: []float32{1, 0, 0}, Seconds: 2}); err != nil {
		t.Fatalf("Identify: %v", err)
	}
	d := baseDeps(t)
	d.Voices = store
	return d, store
}

func TestNameVoiceNamesAVoiceZiggyDidntKnow(t *testing.T) {
	d, store := voiceDeps(t)

	out := mustCall(t, d, "name_voice", `{"voice_id":"v1","name":"Ellie"}`)

	var got struct {
		VoiceID string `json:"voice_id"`
		Name    string `json:"name"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil || got.VoiceID != "v1" || got.Name != "Ellie" {
		t.Errorf("result = %s, want voice v1 named Ellie", out)
	}
	if list := store.List(); len(list) != 1 || list[0].Name != "Ellie" {
		t.Errorf("voices = %+v, want v1 named Ellie", list)
	}
}

func TestNameVoiceWontRenameAVoiceThatHasAName(t *testing.T) {
	d, store := voiceDeps(t)
	if _, err := store.Rename("v1", "Ellie"); err != nil {
		t.Fatal(err)
	}

	err := mustFail(t, d, "name_voice", `{"voice_id":"v1","name":"Sam"}`)

	if err.Error() != voices.ErrAlreadyNamed.Error() {
		t.Errorf("error = %q, want the store's %q", err, voices.ErrAlreadyNamed)
	}
	if list := store.List(); list[0].Name != "Ellie" {
		t.Errorf("voice renamed to %q", list[0].Name)
	}
}

func TestNameVoiceWontGiveAVoiceAnotherVoicesName(t *testing.T) {
	d, store := voiceDeps(t)
	if _, err := store.Identify(voices.Heard{Embedding: []float32{0, 1, 0}, Seconds: 2}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Rename("v1", "Ellie"); err != nil {
		t.Fatal(err)
	}

	err := mustFail(t, d, "name_voice", `{"voice_id":"v2","name":"ellie"}`)

	if err.Error() != voices.ErrNameTaken.Error() {
		t.Errorf("error = %q, want the store's %q", err, voices.ErrNameTaken)
	}
	if list := store.List(); len(list) != 2 {
		t.Errorf("voices = %+v, want both kept apart", list)
	}
}
