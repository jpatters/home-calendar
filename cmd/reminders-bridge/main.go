// Command reminders-bridge runs on the household Mac and lets the calendar
// server read and change Apple Reminders lists over the local network. See
// README.md beside this file for setup.
package main

import (
	"errors"
	"flag"
	"log"
	"net/http"
	"os"
	"time"

	ek "github.com/BRO3886/go-eventkit/reminders"
	"github.com/jpatters/home-calendar/internal/reminders/bridge"
)

func main() {
	addr := flag.String("addr", ":8787", "address to listen on")
	flag.Parse()
	token := os.Getenv("REMINDERS_TOKEN")
	if len(token) < 16 {
		log.Fatal("set REMINDERS_TOKEN to a random string of at least 16 characters (openssl rand -hex 32)")
	}
	store, err := bridge.NewEventKit()
	switch {
	case errors.Is(err, ek.ErrAccessDenied):
		log.Fatal("Reminders access isn't granted: allow it in System Settings → Privacy & Security → Reminders, then restart")
	case errors.Is(err, ek.ErrUnsupported):
		log.Fatal("this only runs on macOS")
	case err != nil:
		log.Fatal(err)
	}
	srv := &http.Server{
		Addr:              *addr,
		Handler:           bridge.Handler(store, token),
		ReadHeaderTimeout: 5 * time.Second,
	}
	log.Printf("reminders-bridge listening on %s", *addr)
	log.Fatal(srv.ListenAndServe())
}
