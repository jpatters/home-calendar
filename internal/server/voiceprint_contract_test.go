package server

import (
	"bytes"
	"context"
	"io"
	"math"
	"net/http"
	"testing"

	"github.com/jpatters/home-calendar/internal/voiceprint"
	"github.com/jpatters/home-calendar/internal/wyoming"
)

func TestWhatVoiceprintReportsIsLearnedAsAVoiceWithItsClip(t *testing.T) {
	app, _, _ := voiceApp(t, newFakeResponses(t, "Hi."))

	embedding := make([]float32, 512)
	for i := range embedding {
		embedding[i] = float32(math.Sin(float64(i)))
	}
	pcm := make([]byte, 2*16000*2)
	for i := range pcm {
		pcm[i] = byte(i * 7)
	}
	u := wyoming.Utterance{Rate: 16000, Width: 2, Channels: 1, PCM: pcm}

	if err := voiceprint.Report(context.Background(), app.URL+"/api/voices/heard", embedding, u); err != nil {
		t.Fatalf("Report = %v", err)
	}

	voices := listVoices(t, app)
	if len(voices) != 1 || voices[0].Heard != 1 || len(voices[0].Clips) != 1 {
		t.Fatalf("voices = %+v, want one voice heard once with one clip", voices)
	}
	resp, err := http.Get(app.URL + "/api/voices/" + voices[0].ID + "/clips/" + voices[0].Clips[0])
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	clip, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK || !bytes.HasPrefix(clip, []byte("RIFF")) || !bytes.HasSuffix(clip, pcm) {
		t.Errorf("GET clip = %d with %d bytes, want 200 with a WAV of the %d bytes of audio", resp.StatusCode, len(clip), len(pcm))
	}
}
