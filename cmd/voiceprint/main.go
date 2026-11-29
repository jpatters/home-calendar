// Command voiceprint sits between Home Assistant and the Wyoming
// speech-to-text server, relaying every byte untouched, and reports a speaker
// embedding and clip of each utterance to Ziggy's server off to the side.
package main

import (
	"context"
	"flag"
	"log"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jpatters/home-calendar/internal/voiceprint"
	"github.com/jpatters/home-calendar/internal/voiceprint/sherpa"
	"github.com/jpatters/home-calendar/internal/wyoming"
)

const reportTimeout = 2 * time.Second

func main() {
	listen := flag.String("listen", ":10301", "address Home Assistant connects to")
	upstream := flag.String("upstream", "127.0.0.1:10300", "Wyoming speech-to-text server to relay to")
	report := flag.String("report", "http://127.0.0.1:8080/api/voices/heard", "URL each heard voice is POSTed to")
	model := flag.String("model", "/models/campplus.onnx", "sherpa-onnx speaker embedding model")
	threads := flag.Int("threads", 2, "CPU threads for the speaker model")
	flag.Parse()

	ex, err := sherpa.New(*model, *threads)
	if err != nil {
		log.Fatalf("voiceprint: %v", err)
	}
	defer ex.Close()

	ln, err := net.Listen("tcp", *listen)
	if err != nil {
		log.Fatalf("voiceprint: %v", err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	log.Printf("voiceprint: listening on %s, relaying to %s, reporting to %s", ln.Addr(), *upstream, *report)
	p := &wyoming.Proxy{Upstream: *upstream, OnUtterance: func(u wyoming.Utterance) { heard(ctx, ex, *report, u) }}
	if err := p.Serve(ctx, ln); err != nil {
		log.Fatalf("voiceprint: %v", err)
	}
}

// heard embeds one utterance and reports it, once; failures are logged.
func heard(ctx context.Context, ex *sherpa.Extractor, url string, u wyoming.Utterance) {
	start := time.Now()
	embedding, err := ex.Embed(u.PCM, u.Rate)
	if err != nil {
		log.Printf("voiceprint: %.1fs: %v", u.Seconds(), err)
		return
	}
	log.Printf("voiceprint: heard %.1fs, embedded in %d ms", u.Seconds(), time.Since(start).Milliseconds())

	ctx, cancel := context.WithTimeout(ctx, reportTimeout)
	defer cancel()
	if err := voiceprint.Report(ctx, url, embedding, u); err != nil {
		log.Printf("voiceprint: report: %v", err)
	}
}
