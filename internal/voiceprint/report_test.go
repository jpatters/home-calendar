package voiceprint_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/jpatters/home-calendar/internal/voiceprint"
	"github.com/jpatters/home-calendar/internal/wyoming"
)

// decodeWAV checks a canonical PCM WAV and returns its format and samples.
func decodeWAV(t *testing.T, b []byte) (rate, width, channels int, pcm []byte) {
	t.Helper()
	if len(b) < 44 || string(b[0:4]) != "RIFF" || string(b[8:12]) != "WAVE" || string(b[12:16]) != "fmt " || string(b[36:40]) != "data" {
		t.Fatalf("not a WAV file: % x", b[:min(len(b), 44)])
	}
	le := binary.LittleEndian
	if got := int(le.Uint32(b[4:8])); got != len(b)-8 {
		t.Errorf("RIFF size = %d, want %d", got, len(b)-8)
	}
	if le.Uint16(b[20:22]) != 1 {
		t.Errorf("audio format = %d, want 1 (PCM)", le.Uint16(b[20:22]))
	}
	channels = int(le.Uint16(b[22:24]))
	rate = int(le.Uint32(b[24:28]))
	width = int(le.Uint16(b[34:36])) / 8
	if got := int(le.Uint32(b[28:32])); got != rate*width*channels {
		t.Errorf("byte rate = %d, want %d", got, rate*width*channels)
	}
	if got := int(le.Uint16(b[32:34])); got != width*channels {
		t.Errorf("block align = %d, want %d", got, width*channels)
	}
	if got := int(le.Uint32(b[40:44])); got != len(b)-44 {
		t.Errorf("data size = %d, want %d", got, len(b)-44)
	}
	return rate, width, channels, b[44:]
}

func TestAReportCarriesTheEmbeddingTheLengthAndTheClip(t *testing.T) {
	var got struct {
		method, contentType string
		body                []byte
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got.method, got.contentType = r.Method, r.Header.Get("Content-Type")
		got.body, _ = io.ReadAll(r.Body)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	audio := make([]byte, 16000*2*3/2)
	for i := range audio {
		audio[i] = byte(i * 7)
	}
	embedding := []float32{0.25, -1, 0.5}
	u := wyoming.Utterance{Rate: 16000, Width: 2, Channels: 1, PCM: audio}
	if err := voiceprint.Report(context.Background(), srv.URL+"/api/voices/heard", embedding, u); err != nil {
		t.Fatal(err)
	}

	if got.method != http.MethodPost || got.contentType != "application/json" {
		t.Errorf("sent %s with Content-Type %q, want POST application/json", got.method, got.contentType)
	}
	var body struct {
		Embedding []float32 `json:"embedding"`
		Seconds   float64   `json:"seconds"`
		WAV       string    `json:"wav"`
	}
	if err := json.Unmarshal(got.body, &body); err != nil {
		t.Fatalf("body %q: %v", got.body, err)
	}
	if len(body.Embedding) != 3 || body.Embedding[0] != 0.25 || body.Embedding[1] != -1 || body.Embedding[2] != 0.5 {
		t.Errorf("embedding = %v, want %v", body.Embedding, embedding)
	}
	if body.Seconds != 1.5 {
		t.Errorf("seconds = %v, want 1.5", body.Seconds)
	}
	wav, err := base64.StdEncoding.DecodeString(body.WAV)
	if err != nil {
		t.Fatal(err)
	}
	rate, width, channels, pcm := decodeWAV(t, wav)
	if rate != 16000 || width != 2 || channels != 1 {
		t.Errorf("WAV format = %d Hz, %d bytes, %d channels; want 16000 Hz, 2 bytes, 1 channel", rate, width, channels)
	}
	if !bytes.Equal(pcm, audio) {
		t.Errorf("WAV holds %d bytes of audio that differ from the %d heard", len(pcm), len(audio))
	}
}

func TestARejectedReportIsAnError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"error":"Bad body."}`, http.StatusBadRequest)
	}))
	defer srv.Close()

	u := wyoming.Utterance{Rate: 16000, Width: 2, Channels: 1, PCM: make([]byte, 3200)}
	if err := voiceprint.Report(context.Background(), srv.URL, []float32{1}, u); err == nil {
		t.Error("Report = nil for a 400 reply")
	}
}

func TestAReportToNowhereIsAnError(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close()

	u := wyoming.Utterance{Rate: 16000, Width: 2, Channels: 1, PCM: make([]byte, 3200)}
	if err := voiceprint.Report(context.Background(), url, []float32{1}, u); err == nil {
		t.Error("Report = nil with the server down")
	}
}
