# Noridoc: wyoming

Path: @/internal/wyoming

### Overview

- A transparent TCP proxy for the Wyoming protocol, sitting between Home Assistant and the speech-to-text server (Parakeet via wyoming-whisper). It relays every byte unchanged and, on the side, picks out each utterance's audio for speaker identification.
- Pure Go, no cgo. Used only by @/cmd/voiceprint.

### How it fits into the larger codebase

```
 Home Assistant --TCP--> Proxy (:10301) --TCP--> speech-to-text (127.0.0.1:10300)
                           |  HA->upstream bytes are also fed to a side parser
                           v
                 audio-start / audio-chunk / audio-stop
                           |  Utterance{Rate, Width, Channels, PCM}
                           v  buffered channel (8), dropped when full
                 OnUtterance (one worker goroutine)  ->  @/cmd/voiceprint embeds and reports
```

- Nothing on the transcript path waits on `OnUtterance`: the hand-off is a non-blocking send, so a slow or stuck handler costs dropped utterances, never latency.

### Core Implementation

- `Proxy{Upstream, OnUtterance}.Serve(ctx, ln)` accepts until `ctx` ends, then closes the listener and every open connection and returns nil. A temporary `Accept` error (anything whose `Temporary()` is true, e.g. EMFILE) is logged and retried after a delay that starts at 5 ms and doubles up to 1 s, reset by the next successful accept, as `net/http.Server` does; any other `Accept` error is returned.
- Per connection, `relay` dials `Upstream` straight away (5 s timeout). If the dial fails the Home Assistant connection is closed, so HA sees the STT service as down rather than hanging.
- Upstream to HA is a plain `io.Copy`. HA to upstream is a read loop that writes each read to upstream first and then to an `io.Pipe` read by `watch`; when HA closes its side, upstream gets a half-close (`CloseWrite`) so the server can still send its final events, and upstream gets 30 s (`drainTimeout`) of read deadline to finish so one that never closes cannot leak the relay. When upstream closes, both connections close.
- Wyoming framing (`readEvent`): a JSON header line ending in `\n` with `type`, optional inline `data`, `data_length`, `payload_length` (and `version`, ignored); then `data_length` bytes of JSON data, merged over the inline data; then `payload_length` payload bytes. See https://github.com/OHF-Voice/wyoming/blob/master/wyoming/event.py.
- `watch` only decodes what it needs: the format from `audio-start` data, and `audio-chunk` payloads. `audio-start` begins an utterance only for 16-bit (`width` 2) mono audio, which is what Home Assistant sends; anything else is relayed but never handed over. Chunks are appended up to `MaxSeconds` (15 s) of audio; the rest is ignored. `audio-stop` hands the utterance over if it has any audio. A connection can carry several utterances; one with none (e.g. `describe` -> `info`) hands over nothing.

### Things to Know

- Because `watch` reads through an `io.Pipe`, it runs in lock-step with the HA-to-upstream relay: every read from HA waits for `watch` to consume it before the next read. `watch` must stay cheap (no I/O, no blocking sends), or it delays the audio reaching the speech-to-text server.
- The side parser bounds what it buffers (64 KiB header line, 1 MiB data or payload). On a malformed or oversized event it logs once, stops parsing that connection, and drains the pipe so the relay continues unaffected.
- `Utterance.Seconds()` is `len(PCM) / (Rate*Width*Channels)`.
- Tests run a fake Wyoming STT server over real TCP on 127.0.0.1 and compare bytes on both sides, including a handler that blocks forever across more utterances than the queue holds on one connection, an event too big for the side parser, an upstream that only replies after HA's half-close, and a listener that returns temporary errors.

Created and maintained by Nori.
