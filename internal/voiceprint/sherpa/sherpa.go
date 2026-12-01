// Package sherpa computes speaker embeddings with sherpa-onnx.
package sherpa

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"sync"

	"github.com/k2-fsa/sherpa-onnx-go/v2/sherpa_onnx"
)

// Extractor turns speech into a speaker embedding. It is safe for concurrent
// use; embeddings are computed one at a time.
type Extractor struct {
	mu sync.Mutex
	ex *sherpa_onnx.SpeakerEmbeddingExtractor
}

// New loads the speaker embedding model at modelPath, run on threads CPU
// threads.
func New(modelPath string, threads int) (*Extractor, error) {
	if _, err := os.Stat(modelPath); err != nil {
		return nil, fmt.Errorf("speaker model: %w", err)
	}
	ex := sherpa_onnx.NewSpeakerEmbeddingExtractor(&sherpa_onnx.SpeakerEmbeddingExtractorConfig{
		Model:      modelPath,
		NumThreads: threads,
		Provider:   "cpu",
	})
	if ex == nil {
		return nil, fmt.Errorf("speaker model %s could not be loaded", modelPath)
	}
	return &Extractor{ex: ex}, nil
}

// Embed returns the speaker embedding of pcm16, 16-bit little-endian mono
// audio at rate Hz.
func (e *Extractor) Embed(pcm16 []byte, rate int) ([]float32, error) {
	if len(pcm16) < 2 {
		return nil, errors.New("no audio to embed")
	}
	samples := make([]float32, len(pcm16)/2)
	for i := range samples {
		samples[i] = float32(int16(binary.LittleEndian.Uint16(pcm16[2*i:]))) / 32768
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	stream := e.ex.CreateStream()
	defer sherpa_onnx.DeleteOnlineStream(stream)
	stream.AcceptWaveform(rate, samples)
	stream.InputFinished()
	if !e.ex.IsReady(stream) {
		return nil, fmt.Errorf("%.2fs of audio is too short to embed", float64(len(samples))/float64(rate))
	}
	return e.ex.Compute(stream), nil
}

// Close frees the model.
func (e *Extractor) Close() {
	e.mu.Lock()
	defer e.mu.Unlock()
	sherpa_onnx.DeleteSpeakerEmbeddingExtractor(e.ex)
}
