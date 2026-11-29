# Noridoc: voiceprint

Path: @/internal/voiceprint

### Overview

- The client half of the hand-off from the voiceprint service (@/cmd/voiceprint) to Ziggy's server: `Report` POSTs one heard utterance, as a speaker embedding plus a WAV clip, to `POST /api/voices/heard` (@/internal/server).
- The `sherpa` subpackage (@/internal/voiceprint/sherpa) computes the embeddings; it is the only cgo code in the repo. This package itself is pure Go.

### How it fits into the larger codebase

```
 @/internal/wyoming Utterance{Rate, Width, Channels, PCM}
        |                       \
        v                        v
 sherpa.Extractor.Embed      wav(u): 44-byte RIFF/WAVE header + PCM
        \                        /
         v                      v
   voiceprint.Report  --JSON--> Ziggy server POST /api/voices/heard --> @/internal/voices Identify
```

- Used only by @/cmd/voiceprint, which calls `Report` once per utterance with a 2 s timeout and only logs a failure; there is no retry, so a lost report just means Ziggy can't tell who spoke that turn.
- The body is the wire contract with `handleVoiceHeard` in @/internal/server: `{"embedding": [float32...], "seconds": n, "wav": "<base64>"}`. The WAV is a `[]byte`, so `encoding/json` base64-encodes it here and the server decodes it straight back into `[]byte`. @/internal/server's `voiceprint_contract_test.go` checks that what `Report` sends is what the server accepts.

### Core Implementation

- `Report(ctx, url, embedding, utterance)` marshals the body with `json.Marshal`, posts it with `http.DefaultClient` and `Content-Type: application/json`, and treats any non-2xx reply as an error that includes the status and up to 512 bytes of the reply body.
- `seconds` is `Utterance.Seconds()` from @/internal/wyoming, the length of the audio actually captured (capped by `wyoming.MaxSeconds`), which @/internal/voices uses for its `MinSeconds` / `LearnSeconds` rules.
- `wav` writes a standard PCM WAVE header from the utterance's own rate, width and channels, so the clip the admin Voices panel plays back is exactly the audio that was embedded.

### Things to Know

- `sherpa.New(modelPath, threads)` checks the model file exists, then loads a sherpa-onnx speaker embedding extractor (`github.com/k2-fsa/sherpa-onnx-go/v2`, CPU provider). `Embed(pcm16, rate)` converts 16-bit little-endian samples to float32 (divided by 32768), feeds them to a fresh stream per call, and returns the embedding; calls are serialised by a mutex. Empty audio, or audio too short for the extractor to be ready (below about 100 samples at 16 kHz), is an error. `Close` frees the model. Build, model and test details are in @/cmd/voiceprint.
- `Dockerfile.voiceprint` copies only this package, @/internal/wyoming and @/cmd/voiceprint into the build, so a new import from here must be added there too.

Created and maintained by Nori.
