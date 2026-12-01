# Noridoc: voiceprint

Path: @/cmd/voiceprint

### Overview

- A separate service that lets Ziggy know who is speaking. It sits in the voice path as a Wyoming proxy in front of the speech-to-text server, relays every byte untouched, and for each utterance computes a speaker embedding and POSTs it, with the clip, to Ziggy's server (`POST /api/voices/heard`), which matches and learns voices.
- Shipped as its own image, `ghcr.io/jpatters/home-calendar-voiceprint`, built from `Dockerfile.voiceprint`, for linux/amd64 only (the publish workflow builds no other platform). It is the only cgo code in the repo.

### How it fits into the larger codebase

```
 Echo -> Home Assistant --Wyoming--> voiceprint :10301 --Wyoming--> Parakeet STT 127.0.0.1:10300
                                         |  (off the transcript path)
                                         v  wyoming.Proxy OnUtterance
                                 sherpa.Extractor.Embed  (CAM++, 512 dims)
                                         |
                                         v  voiceprint.Report, 2 s timeout, no retry
                          Ziggy server POST /api/voices/heard {"embedding","seconds","wav"}
                                         |
                                         v
                                @/internal/voices Identify -> speaker line in the next converse turn
```

### Core Implementation

- `main.go` only parses flags (`--listen :10301 --upstream 127.0.0.1:10300 --report http://127.0.0.1:8080/api/voices/heard --model /models/campplus.onnx --threads 2`), loads the model, and runs `wyoming.Proxy` (@/internal/wyoming) until SIGINT/SIGTERM. Per utterance it embeds, logs `voiceprint: heard 2.3s, embedded in 28 ms`, and reports once; embed and report failures are logged and dropped.
- The pieces it wires together have their own docs: the relay and utterance hand-off in @/internal/wyoming, the report POST and WAV wrapping in @/internal/voiceprint, and the embedding model wrapper in @/internal/voiceprint/sherpa.

### Things to Know

- The model is `3dspeaker_speech_campplus_sv_en_voxceleb_16k.onnx` (CAM++, 512 dims), downloaded at image build time to `/models/campplus.onnx` and checked against its SHA-256.
- cgo: sherpa-onnx-go links prebuilt shared libraries from its platform modules (`sherpa-onnx-go-linux`, `-macos`) with an rpath into the Go module cache, so `go test ./...` works on macOS and on glibc Linux with gcc (CI's ubuntu runner). The image copies `libsherpa-onnx-c-api.so`, `libsherpa-onnx-cxx-api.so` and `libonnxruntime.so` for the build machine's arch (`$(uname -m)-unknown-linux-gnu`) to `/usr/local/lib` and sets `LD_LIBRARY_PATH`. musl (alpine) is not supported, which is why this image is Debian-based while the main one is alpine/distroless.
- `Dockerfile.voiceprint` downloads only `sherpa-onnx-go` and `sherpa-onnx-go-linux`, the modules `cmd/voiceprint` imports, rather than every module in `go.mod` (the macOS and Windows library modules are another ~130 MB). The main `Dockerfile` likewise skips `go mod download` and lets `go build ./cmd/server` fetch only the server's modules into a BuildKit cache mount, so the server image never pulls sherpa-onnx. A module newly imported under `cmd/voiceprint` belongs on that `go mod download` line too; otherwise `go build` still fetches it, just on every build instead of from the cached layer.
- `Dockerfile.voiceprint` copies only `cmd/voiceprint`, `internal/wyoming` and `internal/voiceprint`; importing another package from here means adding it there too.
- The real-model tests in @/internal/voiceprint/sherpa skip unless `VOICEPRINT_MODEL` points at the model file. CI (`.github/workflows/ci.yml`) downloads the same model, by the same URL and SHA-256 as `Dockerfile.voiceprint`, into an `actions/cache` entry keyed by that hash and sets `VOICEPRINT_MODEL` for `go test ./...`, so they run there. Below about 100 samples at 16 kHz the extractor is not ready and `Embed` returns an error. Their clips in `testdata` come from https://github.com/csukuangfj/sr-data (Apache-2.0, licence alongside). On an M-series Mac a 2-3 s clip embeds in about 25-30 ms.
- On the sr-data clips (mostly Mandarin), same-speaker cosine similarity ranged 0.53-0.80 and different-speaker -0.10-0.43 for single clips.

Created and maintained by Nori.
