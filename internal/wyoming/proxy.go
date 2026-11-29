// Package wyoming relays the Wyoming protocol between Home Assistant and a
// speech-to-text server, handing each utterance's audio to a callback on the
// side without ever holding up the relay.
package wyoming

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"time"
)

const (
	// MaxSeconds is the most audio handed over per utterance; the rest is
	// still relayed.
	MaxSeconds = 15
	// queued is how many utterances wait for OnUtterance before more are dropped.
	queued = 8
	// maxLine and maxBody bound what the side parser will buffer per event.
	maxLine     = 64 << 10
	maxBody     = 1 << 20
	dialTimeout = 5 * time.Second
	// drainTimeout bounds how long upstream may keep replying after Home
	// Assistant has stopped sending.
	drainTimeout = 30 * time.Second
	// maxAcceptDelay caps the back-off after temporary Accept errors.
	maxAcceptDelay = time.Second
)

// Utterance is the audio of one audio-start … audio-stop run.
type Utterance struct {
	Rate, Width, Channels int
	PCM                   []byte
}

// Seconds is how long the utterance lasts.
func (u Utterance) Seconds() float64 {
	return float64(len(u.PCM)) / float64(u.Rate*u.Width*u.Channels)
}

// Proxy relays every connection to Upstream byte for byte and calls
// OnUtterance, one at a time on its own goroutine, with the 16-bit mono audio
// of each utterance it sees. Utterances arriving while OnUtterance is busy
// and the queue is full are dropped.
type Proxy struct {
	Upstream    string
	OnUtterance func(Utterance)
}

// Serve accepts connections on ln until ctx ends, then closes ln and every
// open connection and returns nil. Temporary Accept errors, such as running
// out of file descriptors, are logged and retried with a growing delay.
func (p *Proxy) Serve(ctx context.Context, ln net.Listener) error {
	heard := make(chan Utterance, queued)
	go func() {
		for {
			select {
			case u := <-heard:
				p.OnUtterance(u)
			case <-ctx.Done():
				return
			}
		}
	}()
	defer context.AfterFunc(ctx, func() { ln.Close() })()
	var delay time.Duration
	for {
		ha, err := ln.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			var te interface{ Temporary() bool }
			if !errors.As(err, &te) || !te.Temporary() {
				return err
			}
			delay = min(max(2*delay, 5*time.Millisecond), maxAcceptDelay)
			log.Printf("wyoming: accept: %v; retrying in %v", err, delay)
			select {
			case <-time.After(delay):
			case <-ctx.Done():
				return nil
			}
			continue
		}
		delay = 0
		go p.relay(ctx, ha, heard)
	}
}

func (p *Proxy) relay(ctx context.Context, ha net.Conn, heard chan<- Utterance) {
	defer ha.Close()
	dialCtx, cancel := context.WithTimeout(ctx, dialTimeout)
	up, err := (&net.Dialer{}).DialContext(dialCtx, "tcp", p.Upstream)
	cancel()
	if err != nil {
		log.Printf("wyoming: %v", err)
		return
	}
	defer up.Close()
	defer context.AfterFunc(ctx, func() {
		ha.Close()
		up.Close()
	})()

	go forward(ha, up, heard)
	io.Copy(ha, up)
}

// forward copies Home Assistant's bytes to upstream unchanged, then lets the
// side parser see them, and half-closes upstream when Home Assistant does,
// giving upstream drainTimeout to finish replying. The side parser reads
// through an io.Pipe, so it runs in lock-step with the relay: watch must stay
// cheap and never block, and once it gives up the rest is drained unread.
func forward(ha, up net.Conn, heard chan<- Utterance) {
	pr, pw := io.Pipe()
	go func() {
		if err := watch(pr, heard); err != nil {
			log.Printf("wyoming: no longer watching this connection: %v", err)
		}
		io.Copy(io.Discard, pr)
	}()
	defer pw.Close()

	buf := make([]byte, 32<<10)
	for {
		n, err := ha.Read(buf)
		if n > 0 {
			if _, err := up.Write(buf[:n]); err != nil {
				return
			}
			pw.Write(buf[:n])
		}
		if err != nil {
			if tc, ok := up.(*net.TCPConn); ok {
				tc.CloseWrite()
			}
			up.SetReadDeadline(time.Now().Add(drainTimeout))
			return
		}
	}
}

type audioFormat struct {
	Rate     int `json:"rate"`
	Width    int `json:"width"`
	Channels int `json:"channels"`
}

// watch reads events from r and hands each 16-bit mono utterance to heard,
// dropping it if heard is full. It returns nil at the end of r.
func watch(r io.Reader, heard chan<- Utterance) error {
	br := bufio.NewReaderSize(r, maxLine)
	var cur *Utterance
	var limit int
	var payload []byte
	for {
		typ, f, err := readEvent(br, &payload)
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		switch typ {
		case "audio-start":
			cur = nil
			if f.Rate > 0 && f.Width == 2 && f.Channels == 1 {
				cur = &Utterance{Rate: f.Rate, Width: f.Width, Channels: f.Channels}
				limit = f.Rate * f.Width * f.Channels * MaxSeconds
			}
		case "audio-chunk":
			if cur != nil {
				cur.PCM = append(cur.PCM, payload[:min(len(payload), limit-len(cur.PCM))]...)
			}
		case "audio-stop":
			if cur != nil && len(cur.PCM) > 0 {
				select {
				case heard <- *cur:
				default:
					log.Printf("wyoming: dropped a %.1fs utterance, the handler is busy", cur.Seconds())
				}
			}
			cur = nil
		}
	}
}

// readEvent reads one event, returning its type and, for audio-start, the
// audio format from its data. An audio-chunk's payload is left in *payload;
// other payloads are skipped.
func readEvent(br *bufio.Reader, payload *[]byte) (string, audioFormat, error) {
	var f audioFormat
	line, err := br.ReadSlice('\n')
	if err != nil {
		if errors.Is(err, io.EOF) && len(line) > 0 {
			err = io.ErrUnexpectedEOF
		}
		return "", f, err
	}
	var h struct {
		Type          string          `json:"type"`
		Data          json.RawMessage `json:"data"`
		DataLength    int             `json:"data_length"`
		PayloadLength int             `json:"payload_length"`
	}
	if err := json.Unmarshal(line, &h); err != nil {
		return "", f, fmt.Errorf("event header: %w", err)
	}
	if h.DataLength < 0 || h.DataLength > maxBody || h.PayloadLength < 0 || h.PayloadLength > maxBody {
		return "", f, fmt.Errorf("%s event of %d+%d bytes is too big", h.Type, h.DataLength, h.PayloadLength)
	}

	data := make([]byte, h.DataLength)
	if _, err := io.ReadFull(br, data); err != nil {
		return "", f, unexpected(err)
	}
	if h.Type == "audio-start" {
		for _, d := range [][]byte{h.Data, data} {
			if len(d) > 0 {
				if err := json.Unmarshal(d, &f); err != nil {
					return "", f, fmt.Errorf("audio-start data: %w", err)
				}
			}
		}
	}

	if h.Type != "audio-chunk" {
		_, err := br.Discard(h.PayloadLength)
		return h.Type, f, unexpected(err)
	}
	if cap(*payload) < h.PayloadLength {
		*payload = make([]byte, h.PayloadLength)
	}
	*payload = (*payload)[:h.PayloadLength]
	_, err = io.ReadFull(br, *payload)
	return h.Type, f, unexpected(err)
}

func unexpected(err error) error {
	if errors.Is(err, io.EOF) {
		return io.ErrUnexpectedEOF
	}
	return err
}
