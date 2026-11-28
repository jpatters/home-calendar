package dadjoke_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jpatters/home-calendar/internal/dadjoke"
)

// site serves the given responses in turn, repeating the last one, and
// records each request.
type site struct {
	srv  *httptest.Server
	mu   sync.Mutex
	reqs []*http.Request
}

func newSite(t *testing.T, responses ...func(w http.ResponseWriter)) *site {
	t.Helper()
	s := &site{}
	s.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		n := len(s.reqs)
		s.reqs = append(s.reqs, r)
		s.mu.Unlock()
		responses[min(n, len(responses)-1)](w)
	}))
	t.Cleanup(s.srv.Close)
	return s
}

func (s *site) requests() []*http.Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]*http.Request(nil), s.reqs...)
}

func joke(text string) func(w http.ResponseWriter) {
	return func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"id":"x","joke":%q,"status":200}`, text)
	}
}

func numbered() func(w http.ResponseWriter) {
	var n atomic.Int32
	return func(w http.ResponseWriter) { joke(fmt.Sprintf("joke %d", n.Add(1)))(w) }
}

func always() bool { return true }

// eventually calls tell until it returns a joke, or fails after a second.
func eventually(t *testing.T, tell func() string) string {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if j := tell(); j != "" {
			return j
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("no joke told within a second")
	return ""
}

func TestATellerTellsAJokeFromTheSite(t *testing.T) {
	s := newSite(t, joke("Why don't eggs tell jokes? They'd crack each other up."))
	teller := dadjoke.New(s.srv.URL, always)

	if got := eventually(t, teller.Maybe); got != "Why don't eggs tell jokes? They'd crack each other up." {
		t.Errorf("joke = %q, want the site's joke", got)
	}
	r := s.requests()[0]
	if r.Header.Get("Accept") != "application/json" {
		t.Errorf("Accept = %q, want application/json", r.Header.Get("Accept"))
	}
	if ua := r.Header.Get("User-Agent"); ua != "home-calendar/1.0 (+https://github.com/jpatters/home-calendar)" {
		t.Errorf("User-Agent = %q, want the app's name and contact URL", ua)
	}
}

// A roll that says no keeps the ready joke for a later turn.
func TestATellerOnlyJokesWhenTheRollSaysSo(t *testing.T) {
	s := newSite(t, numbered())
	var roll atomic.Bool
	teller := dadjoke.New(s.srv.URL, roll.Load)

	// Ask for long enough that the first joke is ready partway through.
	for deadline := time.Now().Add(200 * time.Millisecond); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		if got := teller.Maybe(); got != "" {
			t.Fatalf("told %q when the roll said no", got)
		}
	}
	roll.Store(true)
	if got := eventually(t, teller.Maybe); got != "joke 1" {
		t.Errorf("joke = %q, want the joke kept for when the roll said yes", got)
	}
}

// Turns can overlap, and a joke is still only told once.
func TestATellerTellsAJokeToOnlyOneOfManyTurnsAtOnce(t *testing.T) {
	s := newSite(t, joke("What do you call a fake noodle? An impasta."))
	teller := dadjoke.New(s.srv.URL, always)

	for deadline := time.Now().Add(time.Second); ; time.Sleep(5 * time.Millisecond) {
		var told atomic.Int32
		var wg sync.WaitGroup
		for range 10 {
			wg.Go(func() {
				if teller.Maybe() != "" {
					told.Add(1)
				}
			})
		}
		wg.Wait()
		if n := told.Load(); n > 1 {
			t.Fatalf("%d turns at once told the one ready joke, want at most one", n)
		} else if n == 1 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("no joke told within a second")
		}
	}
}

// Fetching happens in the background, so a turn never waits on the site.
func TestATellerDoesntMakeATurnWaitForTheSite(t *testing.T) {
	release := make(chan struct{})
	s := newSite(t, func(w http.ResponseWriter) {
		<-release
		joke("Why did the scarecrow win an award? He was outstanding in his field.")(w)
	})
	t.Cleanup(func() { close(release) })
	teller := dadjoke.New(s.srv.URL, always)

	start := time.Now()
	got := teller.Maybe()
	if waited := time.Since(start); got != "" || waited > 100*time.Millisecond {
		t.Errorf("Maybe() = %q after %v while the site was slow, want no joke straight away", got, waited)
	}
}

// A failed fetch is retried on the next turn, whatever its roll, so a later
// lucky turn has a joke. A joke in an error response isn't told.
func TestATellerTriesAgainAfterTheSiteFails(t *testing.T) {
	s := newSite(t,
		func(w http.ResponseWriter) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusServiceUnavailable)
			fmt.Fprint(w, `{"joke":"stale joke","status":503}`)
		},
		func(w http.ResponseWriter) { fmt.Fprint(w, "<html>not json</html>") },
		joke("I used to hate facial hair, but then it grew on me."),
	)
	var roll atomic.Bool
	teller := dadjoke.New(s.srv.URL, roll.Load)

	for deadline := time.Now().Add(time.Second); len(s.requests()) < 3; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("fetched %d times over unlucky turns after failures, want retries", len(s.requests()))
		}
		teller.Maybe()
	}
	roll.Store(true)
	if got := eventually(t, teller.Maybe); got != "I used to hate facial hair, but then it grew on me." {
		t.Errorf("joke = %q, want the retried joke", got)
	}
}
