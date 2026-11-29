// Package voiceprint sends what the voiceprint service hears to Ziggy's
// server.
package voiceprint

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net/http"

	"github.com/jpatters/home-calendar/internal/wyoming"
)

// Report POSTs one heard utterance to url as
// {"embedding": [...], "seconds": 2.1, "wav": "<base64 WAV>"}. Any reply
// other than 2xx is an error.
func Report(ctx context.Context, url string, embedding []float32, u wyoming.Utterance) error {
	body, err := json.Marshal(struct {
		Embedding []float32 `json:"embedding"`
		Seconds   float64   `json:"seconds"`
		WAV       []byte    `json:"wav"`
	}{embedding, u.Seconds(), wav(u)})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("%s replied %s: %s", url, resp.Status, bytes.TrimSpace(msg))
	}
	return nil
}

// wav wraps the utterance's PCM in a 44-byte RIFF/WAVE header.
func wav(u wyoming.Utterance) []byte {
	le := binary.LittleEndian
	b := make([]byte, 44, 44+len(u.PCM))
	copy(b[0:], "RIFF")
	le.PutUint32(b[4:], uint32(36+len(u.PCM)))
	copy(b[8:], "WAVEfmt ")
	le.PutUint32(b[16:], 16)
	le.PutUint16(b[20:], 1)
	le.PutUint16(b[22:], uint16(u.Channels))
	le.PutUint32(b[24:], uint32(u.Rate))
	le.PutUint32(b[28:], uint32(u.Rate*u.Width*u.Channels))
	le.PutUint16(b[32:], uint16(u.Width*u.Channels))
	le.PutUint16(b[34:], uint16(8*u.Width))
	copy(b[36:], "data")
	le.PutUint32(b[40:], uint32(len(u.PCM)))
	return append(b, u.PCM...)
}
