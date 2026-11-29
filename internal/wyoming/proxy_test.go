package wyoming_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"testing"
	"time"

	"github.com/jpatters/home-calendar/internal/wyoming"
)

// frame encodes an event the way current Wyoming clients do: the data
// follows the header line, announced by data_length.
func frame(typ string, data map[string]any, payload []byte) []byte {
	header := map[string]any{"type": typ, "version": "1.5.2"}
	var body []byte
	if data != nil {
		body, _ = json.Marshal(data)
		header["data_length"] = len(body)
	}
	if len(payload) > 0 {
		header["payload_length"] = len(payload)
	}
	line, _ := json.Marshal(header)
	out := append(line, '\n')
	out = append(out, body...)
	return append(out, payload...)
}

// inlineFrame encodes an event the older way, with the data inside the
// header line.
func inlineFrame(typ string, data map[string]any, payload []byte) []byte {
	header := map[string]any{"type": typ, "data": data}
	if len(payload) > 0 {
		header["payload_length"] = len(payload)
	}
	line, _ := json.Marshal(header)
	return append(append(line, '\n'), payload...)
}

var (
	info       = frame("info", map[string]any{"asr": []any{map[string]any{"name": "parakeet"}}}, nil)
	transcript = bytes.Join([][]byte{
		frame("transcript-start", map[string]any{"language": "en"}, nil),
		frame("transcript-chunk", map[string]any{"text": "what's the "}, nil),
		frame("transcript-chunk", map[string]any{"text": "weather"}, nil),
		frame("transcript", map[string]any{"text": "what's the weather"}, nil),
		frame("transcript-stop", nil, nil),
	}, nil)
)

// pcm returns seconds of 16 kHz 16-bit mono audio with a recognisable
// pattern, starting at sample offset start.
func pcm(seconds float64, start int) []byte {
	n := int(seconds * 16000)
	out := make([]byte, 2*n)
	for i := range n {
		v := uint16(start + i)
		out[2*i] = byte(v)
		out[2*i+1] = byte(v >> 8)
	}
	return out
}

func format(rate, width, channels int) map[string]any {
	return map[string]any{"rate": rate, "width": width, "channels": channels}
}

// utterance encodes audio-start, the audio in 0.1 s chunks, and audio-stop.
func utterance(f map[string]any, audio []byte) []byte {
	var b bytes.Buffer
	b.Write(frame("transcribe", map[string]any{"language": "en"}, nil))
	b.Write(frame("audio-start", f, nil))
	for len(audio) > 0 {
		n := min(len(audio), 3200)
		b.Write(frame("audio-chunk", f, audio[:n]))
		audio = audio[n:]
	}
	b.Write(frame("audio-stop", nil, nil))
	return b.Bytes()
}

// readFrame reads one event's type from r, consuming its data and payload.
func readFrame(r *bufio.Reader) (string, error) {
	line, err := r.ReadBytes('\n')
	if err != nil {
		return "", err
	}
	var h struct {
		Type          string `json:"type"`
		DataLength    int    `json:"data_length"`
		PayloadLength int    `json:"payload_length"`
	}
	if err := json.Unmarshal(line, &h); err != nil {
		return "", err
	}
	if _, err := io.CopyN(io.Discard, r, int64(h.DataLength+h.PayloadLength)); err != nil {
		return "", err
	}
	return h.Type, nil
}

// upstream is a fake Wyoming speech-to-text server: it answers describe with
// info and audio-stop with a streamed transcript, and records every byte it
// receives on each connection.
type upstream struct {
	addr     string
	received chan []byte
}

func newUpstream(t *testing.T) *upstream {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	u := &upstream{addr: ln.Addr().String(), received: make(chan []byte, 100)}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				var got bytes.Buffer
				r := bufio.NewReader(io.TeeReader(c, &got))
				for {
					typ, err := readFrame(r)
					if err != nil {
						u.received <- got.Bytes()
						return
					}
					switch typ {
					case "describe":
						c.Write(info)
					case "audio-stop":
						c.Write(transcript)
					}
				}
			}()
		}
	}()
	return u
}

// next returns the bytes upstream received on its next finished connection.
func (u *upstream) next(t *testing.T) []byte {
	t.Helper()
	select {
	case b := <-u.received:
		return b
	case <-time.After(2 * time.Second):
		t.Fatal("upstream saw no connection finish")
		return nil
	}
}

func listen(t *testing.T) net.Listener {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	return ln
}

// serve runs a proxy on ln until the test ends, failing it if Serve returns
// early or with an error.
func serve(t *testing.T, ln net.Listener, upstreamAddr string, on func(wyoming.Utterance)) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	p := &wyoming.Proxy{Upstream: upstreamAddr, OnUtterance: on}
	go func() { done <- p.Serve(ctx, ln) }()
	t.Cleanup(func() {
		select {
		case err := <-done:
			t.Errorf("Serve returned %v before the test ended", err)
			return
		default:
		}
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("Serve = %v, want nil", err)
			}
		case <-time.After(2 * time.Second):
			t.Error("Serve kept running after its context ended")
		}
	})
}

func startProxy(t *testing.T, upstreamAddr string, on func(wyoming.Utterance)) string {
	t.Helper()
	ln := listen(t)
	serve(t, ln, upstreamAddr, on)
	return ln.Addr().String()
}

// collector gathers utterances handed to OnUtterance.
type collector chan wyoming.Utterance

func (c collector) on(u wyoming.Utterance) { c <- u }

func (c collector) next(t *testing.T) wyoming.Utterance {
	t.Helper()
	select {
	case u := <-c:
		return u
	case <-time.After(2 * time.Second):
		t.Fatal("no utterance arrived")
		return wyoming.Utterance{}
	}
}

func dial(t *testing.T, addr string) *net.TCPConn {
	t.Helper()
	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	c.SetDeadline(time.Now().Add(5 * time.Second))
	return c.(*net.TCPConn)
}

// exchange sends request, closes the sending side, and returns everything
// that comes back until the proxy closes the connection.
func exchange(t *testing.T, addr string, request []byte) []byte {
	t.Helper()
	c := dial(t, addr)
	if _, err := c.Write(request); err != nil {
		t.Fatal(err)
	}
	c.CloseWrite()
	got, err := io.ReadAll(c)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// readExactly reads len(want) bytes from c within a second and fails unless
// they equal want.
func readExactly(t *testing.T, c net.Conn, want []byte) {
	t.Helper()
	c.SetReadDeadline(time.Now().Add(time.Second))
	got := make([]byte, len(want))
	if _, err := io.ReadFull(c, got); err != nil {
		t.Fatalf("reading reply: %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("reply = %q, want %q", got, want)
	}
}

func TestEveryByteIsRelayedUnchangedInBothDirections(t *testing.T) {
	up := newUpstream(t)
	addr := startProxy(t, up.addr, func(wyoming.Utterance) {})

	request := append(utterance(format(16000, 2, 1), pcm(1.3, 0)), frame("ping", map[string]any{"text": "ünïcode"}, nil)...)
	got := exchange(t, addr, request)

	if !bytes.Equal(got, transcript) {
		t.Errorf("Home Assistant got %q, want %q", got, transcript)
	}
	if sent := up.next(t); !bytes.Equal(sent, request) {
		t.Errorf("upstream got %d bytes that differ from the %d sent", len(sent), len(request))
	}
}

func TestAnUtteranceIsHandedOverWithItsFormatAndAudio(t *testing.T) {
	up := newUpstream(t)
	heard := make(collector, 10)
	addr := startProxy(t, up.addr, heard.on)

	audio := pcm(2.05, 7)
	exchange(t, addr, utterance(format(16000, 2, 1), audio))

	u := heard.next(t)
	if u.Rate != 16000 || u.Width != 2 || u.Channels != 1 {
		t.Errorf("format = %d Hz, %d bytes, %d channels; want 16000 Hz, 2 bytes, 1 channel", u.Rate, u.Width, u.Channels)
	}
	if !bytes.Equal(u.PCM, audio) {
		t.Errorf("got %d bytes of audio that differ from the %d sent", len(u.PCM), len(audio))
	}
}

func TestEachUtteranceOnAConnectionIsHandedOver(t *testing.T) {
	up := newUpstream(t)
	heard := make(collector, 10)
	addr := startProxy(t, up.addr, heard.on)

	first, second := pcm(1, 0), pcm(1.5, 100)
	exchange(t, addr, append(utterance(format(16000, 2, 1), first), utterance(format(16000, 2, 1), second)...))

	if u := heard.next(t); !bytes.Equal(u.PCM, first) {
		t.Errorf("first utterance has %d bytes, want %d", len(u.PCM), len(first))
	}
	if u := heard.next(t); !bytes.Equal(u.PCM, second) {
		t.Errorf("second utterance has %d bytes, want %d", len(u.PCM), len(second))
	}
}

func TestDataInsideTheHeaderLineIsUnderstood(t *testing.T) {
	up := newUpstream(t)
	heard := make(collector, 10)
	addr := startProxy(t, up.addr, heard.on)

	audio := pcm(1, 3)
	f := format(22050, 2, 1)
	request := bytes.Join([][]byte{
		inlineFrame("audio-start", f, nil),
		inlineFrame("audio-chunk", f, audio[:16000]),
		inlineFrame("audio-chunk", f, audio[16000:]),
		inlineFrame("audio-stop", map[string]any{}, nil),
	}, nil)
	if got := exchange(t, addr, request); !bytes.Equal(got, transcript) {
		t.Errorf("Home Assistant got %q, want the transcript", got)
	}

	u := heard.next(t)
	if u.Rate != 22050 {
		t.Errorf("rate = %d, want 22050", u.Rate)
	}
	if !bytes.Equal(u.PCM, audio) {
		t.Errorf("got %d bytes of audio that differ from the %d sent", len(u.PCM), len(audio))
	}
}

func TestDataAfterTheHeaderLineOverridesDataInsideIt(t *testing.T) {
	up := newUpstream(t)
	heard := make(collector, 10)
	addr := startProxy(t, up.addr, heard.on)

	body := []byte(`{"rate":16000}`)
	start := fmt.Appendf(nil, `{"type":"audio-start","data":{"rate":8000,"width":2,"channels":1},"data_length":%d}`+"\n%s", len(body), body)
	audio := pcm(1, 0)
	request := append(start, frame("audio-chunk", format(16000, 2, 1), audio)...)
	request = append(request, frame("audio-stop", nil, nil)...)
	exchange(t, addr, request)

	if u := heard.next(t); u.Rate != 16000 || u.Width != 2 || u.Channels != 1 {
		t.Errorf("format = %d Hz, %d bytes, %d channels; want 16000 Hz, 2 bytes, 1 channel", u.Rate, u.Width, u.Channels)
	}
}

func TestABlockedUtteranceHandlerNeverDelaysTheTranscript(t *testing.T) {
	up := newUpstream(t)
	release := make(chan struct{})
	addr := startProxy(t, up.addr, func(wyoming.Utterance) { <-release })
	t.Cleanup(func() { close(release) })

	c := dial(t, addr)
	for i := range 20 {
		if _, err := c.Write(utterance(format(16000, 2, 1), pcm(1, i))); err != nil {
			t.Fatal(err)
		}
		readExactly(t, c, transcript)
	}
}

func TestRelayingCarriesOnAfterAnEventTooBigToWatch(t *testing.T) {
	up := newUpstream(t)
	heard := make(collector, 10)
	addr := startProxy(t, up.addr, heard.on)

	f := format(16000, 2, 1)
	request := bytes.Join([][]byte{
		frame("audio-start", f, nil),
		frame("audio-chunk", f, pcm(48, 0)),
		frame("audio-stop", nil, nil),
	}, nil)
	if got := exchange(t, addr, request); !bytes.Equal(got, transcript) {
		t.Errorf("Home Assistant got %d bytes, want the transcript", len(got))
	}
	if sent := up.next(t); !bytes.Equal(sent, request) {
		t.Errorf("upstream got %d bytes, want all %d", len(sent), len(request))
	}
}

func TestATranscriptSentAfterHomeAssistantStopsSendingStillArrives(t *testing.T) {
	ln := listen(t)
	t.Cleanup(func() { ln.Close() })
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		io.Copy(io.Discard, c)
		c.Write(transcript)
	}()
	addr := startProxy(t, ln.Addr().String(), func(wyoming.Utterance) {})

	if got := exchange(t, addr, utterance(format(16000, 2, 1), pcm(1, 0))); !bytes.Equal(got, transcript) {
		t.Errorf("Home Assistant got %q, want the transcript", got)
	}
}

// flakyListener fails its first fails Accepts with a temporary error.
type flakyListener struct {
	net.Listener
	fails int
}

type temporaryError struct{}

func (temporaryError) Error() string   { return "too many open files" }
func (temporaryError) Timeout() bool   { return false }
func (temporaryError) Temporary() bool { return true }

func (l *flakyListener) Accept() (net.Conn, error) {
	if l.fails > 0 {
		l.fails--
		return nil, temporaryError{}
	}
	return l.Listener.Accept()
}

func TestATemporaryAcceptErrorDoesNotStopTheProxy(t *testing.T) {
	up := newUpstream(t)
	ln := &flakyListener{Listener: listen(t), fails: 4}
	serve(t, ln, up.addr, func(wyoming.Utterance) {})

	if got := exchange(t, ln.Addr().String(), utterance(format(16000, 2, 1), pcm(1, 0))); !bytes.Equal(got, transcript) {
		t.Errorf("Home Assistant got %q, want the transcript", got)
	}
}

func TestDescribeIsAnsweredAndHandsOverNothing(t *testing.T) {
	up := newUpstream(t)
	heard := make(collector, 10)
	addr := startProxy(t, up.addr, heard.on)

	c := dial(t, addr)
	if _, err := c.Write(frame("describe", nil, nil)); err != nil {
		t.Fatal(err)
	}
	readExactly(t, c, info)
	c.Close()

	audio := pcm(1, 42)
	exchange(t, addr, utterance(format(16000, 2, 1), audio))
	if u := heard.next(t); !bytes.Equal(u.PCM, audio) {
		t.Errorf("the first utterance handed over has %d bytes, want the %d from the second connection", len(u.PCM), len(audio))
	}
}

func TestAudioThatIsNotSixteenBitMonoIsRelayedButNotHandedOver(t *testing.T) {
	up := newUpstream(t)
	heard := make(collector, 10)
	addr := startProxy(t, up.addr, heard.on)

	for _, f := range []map[string]any{format(16000, 2, 2), format(16000, 4, 1)} {
		if got := exchange(t, addr, utterance(f, pcm(1, 0))); !bytes.Equal(got, transcript) {
			t.Errorf("%v: Home Assistant got %q, want the transcript", f, got)
		}
	}

	audio := pcm(1, 9)
	exchange(t, addr, utterance(format(16000, 2, 1), audio))
	if u := heard.next(t); !bytes.Equal(u.PCM, audio) {
		t.Errorf("the first utterance handed over has %d bytes, want the %d of 16-bit mono", len(u.PCM), len(audio))
	}
}

func TestAudioBeyondFifteenSecondsIsLeftOut(t *testing.T) {
	up := newUpstream(t)
	heard := make(collector, 10)
	addr := startProxy(t, up.addr, heard.on)

	audio := pcm(20, 0)
	request := utterance(format(16000, 2, 1), audio)
	if got := exchange(t, addr, request); !bytes.Equal(got, transcript) {
		t.Errorf("Home Assistant got %q, want the transcript", got)
	}
	if sent := up.next(t); !bytes.Equal(sent, request) {
		t.Errorf("upstream got %d bytes, want all %d", len(sent), len(request))
	}

	want := audio[:15*16000*2]
	if u := heard.next(t); !bytes.Equal(u.PCM, want) {
		t.Errorf("handed over %d bytes, want the first %d", len(u.PCM), len(want))
	}
}

func TestHomeAssistantIsDisconnectedWhenUpstreamIsDown(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	down := ln.Addr().String()
	ln.Close()
	addr := startProxy(t, down, func(wyoming.Utterance) {})

	c := dial(t, addr)
	c.SetReadDeadline(time.Now().Add(2 * time.Second))
	_, err = c.Read(make([]byte, 1))
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		t.Fatal("connection was left open")
	}
	if err == nil {
		t.Fatal("read data from a proxy with no upstream")
	}
}

func TestServeStopsWhenTheContextEnds(t *testing.T) {
	ln := listen(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	p := &wyoming.Proxy{Upstream: newUpstream(t).addr, OnUtterance: func(wyoming.Utterance) {}}
	go func() { done <- p.Serve(ctx, ln) }()

	c := dial(t, ln.Addr().String())
	if _, err := c.Write(frame("describe", nil, nil)); err != nil {
		t.Fatal(err)
	}
	readExactly(t, c, info)

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("Serve = %v, want nil", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Serve kept running")
	}

	c.SetReadDeadline(time.Now().Add(2 * time.Second))
	_, err := c.Read(make([]byte, 1))
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		t.Fatal("an open connection was left open")
	}
	if err == nil {
		t.Fatal("read data from a stopped proxy")
	}
	if _, err := net.Dial("tcp", ln.Addr().String()); err == nil {
		t.Error("the listener still accepts connections")
	}
}
