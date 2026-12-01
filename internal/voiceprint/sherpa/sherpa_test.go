package sherpa_test

import (
	"bytes"
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/jpatters/home-calendar/internal/voiceprint/sherpa"
)

// The clips in testdata are from https://github.com/csukuangfj/sr-data
// (Apache-2.0, see testdata/LICENSE): two recordings of one speaker and one
// of another.

func extractor(t *testing.T) *sherpa.Extractor {
	t.Helper()
	model := os.Getenv("VOICEPRINT_MODEL")
	if model == "" {
		t.Skip("set VOICEPRINT_MODEL to the CAM++ speaker model to run this test")
	}
	ex, err := sherpa.New(model, 2)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(ex.Close)
	return ex
}

// readWAV returns the 16-bit PCM samples and rate of a WAV file.
func readWAV(t *testing.T, name string) ([]byte, int) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	rate := int(binary.LittleEndian.Uint32(b[24:28]))
	i := bytes.Index(b, []byte("data"))
	n := int(binary.LittleEndian.Uint32(b[i+4 : i+8]))
	return b[i+8 : i+8+n], rate
}

func cosine(a, b []float32) float64 {
	var dot, na, nb float64
	for i := range a {
		dot += float64(a[i]) * float64(b[i])
		na += float64(a[i]) * float64(a[i])
		nb += float64(b[i]) * float64(b[i])
	}
	return dot / math.Sqrt(na*nb)
}

func embed(t *testing.T, ex *sherpa.Extractor, name string) []float32 {
	t.Helper()
	pcm, rate := readWAV(t, name)
	start := time.Now()
	e, err := ex.Embed(pcm, rate)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	t.Logf("%s: %.1f s embedded in %v", name, float64(len(pcm))/float64(2*rate), time.Since(start))
	return e
}

func TestTheSameSpeakerScoresHigherThanADifferentOne(t *testing.T) {
	ex := extractor(t)
	a := embed(t, ex, "fangjun-sr-1.wav")
	b := embed(t, ex, "fangjun-test-sr-2.wav")
	other := embed(t, ex, "liudehua-sr-1.wav")

	if len(a) != 512 {
		t.Errorf("embedding has %d dimensions, want 512", len(a))
	}
	same, diff1, diff2 := cosine(a, b), cosine(a, other), cosine(b, other)
	t.Logf("same speaker %.3f, different speakers %.3f and %.3f", same, diff1, diff2)
	if !(same > diff1 && same > diff2) {
		t.Errorf("same speaker scored %.3f, not above different speakers %.3f and %.3f", same, diff1, diff2)
	}
}

func TestEmbeddingAtOnceGivesTheSameAnswers(t *testing.T) {
	ex := extractor(t)
	names := []string{"fangjun-sr-1.wav", "fangjun-test-sr-2.wav", "liudehua-sr-1.wav"}
	want := make([][]float32, len(names))
	for i, n := range names {
		want[i] = embed(t, ex, n)
	}

	var wg sync.WaitGroup
	for range 4 {
		for i, n := range names {
			pcm, rate := readWAV(t, n)
			wg.Go(func() {
				got, err := ex.Embed(pcm, rate)
				if err != nil {
					t.Error(err)
					return
				}
				if c := cosine(got, want[i]); !(c >= 0.9999) {
					t.Errorf("%s embedded concurrently scores %.5f against itself", n, c)
				}
			})
		}
	}
	wg.Wait()
}

func TestNoAudioIsAnError(t *testing.T) {
	ex := extractor(t)
	if _, err := ex.Embed(nil, 16000); err == nil {
		t.Error("Embed of no audio = nil error")
	}
}

func TestAMissingModelIsAnError(t *testing.T) {
	if _, err := sherpa.New(filepath.Join(t.TempDir(), "missing.onnx"), 1); err == nil {
		t.Error("New = nil error for a missing model")
	}
}

func TestAudioTooShortToEmbedIsAnError(t *testing.T) {
	ex := extractor(t)
	pcm, rate := readWAV(t, "fangjun-sr-1.wav")
	if _, err := ex.Embed(pcm[:2*10], rate); err == nil {
		t.Error("Embed of 10 samples of speech = nil error")
	}
}
