# Noridoc: sherpa

Path: @/internal/voiceprint/sherpa

### Overview

- Turns 16-bit mono speech into a speaker embedding with sherpa-onnx (`github.com/k2-fsa/sherpa-onnx-go/v2`), using the CAM++ model (512 dims) that `Dockerfile.voiceprint` bakes into the voiceprint image at `/models/campplus.onnx`.
- The only cgo package in the repo, imported only by @/cmd/voiceprint; the server image never builds or links it.

### How it fits into the larger codebase

- @/cmd/voiceprint loads one `Extractor` at startup (`--model`, `--threads`) and calls `Embed` for each utterance @/internal/wyoming hands over; the result goes to Ziggy's server through @/internal/voiceprint, and @/internal/voices compares embeddings by cosine similarity. The thresholds in @/internal/voices are calibrated for this model, so a different model means recalibrating them.

### Core Implementation

- `New(modelPath, threads)` stats the model file first (a clear error when it's missing) and fails if sherpa-onnx returns no extractor.
- `Embed(pcm16, rate)` converts little-endian int16 samples to float32 in [-1, 1) by dividing by 32768, creates a fresh stream per call, accepts the whole waveform, marks input finished, and computes the embedding. A mutex serialises calls, so `Extractor` is safe for concurrent use but computes one embedding at a time. Fewer than one sample, or too little audio for `IsReady`, is an error naming the length.
- `Close` frees the native extractor under the same mutex.

### Things to Know

- sherpa-onnx-go links prebuilt shared libraries from its per-platform modules with an rpath into the Go module cache, so `go test ./...` needs cgo but no manual install on macOS or glibc Linux; musl is not supported. In the image the libraries are copied to `/usr/local/lib` (see @/cmd/voiceprint).
- The tests that load the real model skip unless `VOICEPRINT_MODEL` names the model file; CI downloads and caches it and sets the variable. Their `testdata` clips come from https://github.com/csukuangfj/sr-data (Apache-2.0, licence alongside) and are where the same-speaker / different-speaker similarity ranges in @/internal/voices come from.

Created and maintained by Nori.
