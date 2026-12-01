package server

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jpatters/home-calendar/internal/diary"
)

// waitForLog returns once every turn handed to the log has been saved.
func (s *Server) waitForLog() { s.logSaves.Wait() }

// heldSaves replaces the server's save of a logged turn with one that reports
// the turn it was given, then waits until release is closed.
type heldSaves struct {
	started chan diary.LogItem
	release chan struct{}
	once    sync.Once
}

func holdLogSaves(t *testing.T, srv *Server) *heldSaves {
	t.Helper()
	h := &heldSaves{started: make(chan diary.LogItem, 10), release: make(chan struct{})}
	save := srv.saveLog
	srv.saveLog = func(item diary.LogItem) error {
		h.started <- item
		<-h.release
		return save(item)
	}
	t.Cleanup(h.free)
	return h
}

func (h *heldSaves) free() { h.once.Do(func() { close(h.release) }) }

// converseWhileSaveHeld posts body and returns what the client read, failing
// when the reply is still incomplete while the save is held.
func converseWhileSaveHeld(t *testing.T, app *httptest.Server, h *heldSaves, body string) string {
	t.Helper()
	got := make(chan string, 1)
	go func() {
		resp, err := http.Post(app.URL+"/api/agent/converse", "application/json", strings.NewReader(body))
		if err != nil {
			got <- "error: " + err.Error()
			return
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		got <- string(raw)
	}()
	select {
	case raw := <-got:
		return raw
	case <-time.After(5 * time.Second):
		h.free()
		t.Fatal("the reply was not complete while the diary save was held")
		return ""
	}
}

func TestTheReplyIsCompleteBeforeTheTurnIsSavedToTheLog(t *testing.T) {
	for _, tc := range []struct {
		name, body, want string
	}{
		{"whole", `{"conversation_id":"c1","query":"what's for dinner","device_id":"echo"}`, `"output":"Is it pasta?"`},
		{"streamed", `{"conversation_id":"c1","query":"what's for dinner","device_id":"echo","stream":true}`, `"continue_conversation":true`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv, app, clk := converseApp(t, "Is it pasta?")
			h := holdLogSaves(t, srv)

			raw := converseWhileSaveHeld(t, app, h, tc.body)

			if !strings.Contains(raw, tc.want) {
				t.Errorf("reply = %q, want it to contain %s", raw, tc.want)
			}
			if tc.name == "streamed" && !strings.Contains(raw, `"type":"end"`) {
				t.Errorf("reply = %q, want the end line", raw)
			}
			if item := <-h.started; item.Reply != "Is it pasta?" {
				t.Errorf("saving %+v, want the turn", item)
			}
			h.free()
			srv.waitForLog()
			if log := srv.diary.Log(clk.Now()); len(log) != 1 {
				t.Errorf("log = %+v, want the turn kept once the save is released", log)
			}
		})
	}
}

func TestShutdownWaitsForATurnBeingSaved(t *testing.T) {
	srv, app, clk := converseApp(t, "Pasta.")
	h := holdLogSaves(t, srv)
	converseWhileSaveHeld(t, app, h, `{"conversation_id":"c1","query":"what's for dinner"}`)
	<-h.started

	down := make(chan struct{})
	go func() { srv.Shutdown(); close(down) }()
	select {
	case <-down:
		t.Fatal("Shutdown returned while a save was in progress")
	case <-time.After(50 * time.Millisecond):
	}
	h.free()
	<-down

	if log := srv.diary.Log(clk.Now()); len(log) != 1 {
		t.Errorf("log = %+v, want the turn kept across Shutdown", log)
	}
}

func TestTurnsAreSavedToTheLogInTheOrderTheyEnded(t *testing.T) {
	srv, app, clk := converseApp(t, "Okay.")
	h := holdLogSaves(t, srv)
	for _, q := range []string{"one", "two", "three"} {
		converseWhileSaveHeld(t, app, h, fmt.Sprintf(`{"conversation_id":"c1","query":%q}`, q))
		clk.Advance(time.Minute)
	}
	h.free()
	srv.waitForLog()

	var heard []string
	for _, it := range srv.diary.Log(clk.Now()) {
		heard = append(heard, it.Heard)
	}
	if strings.Join(heard, ",") != "one,two,three" {
		t.Errorf("log order = %v, want one,two,three", heard)
	}
}

func TestAFailedSaveOfTheLogDoesNotAffectTheReply(t *testing.T) {
	srv, app, _ := converseApp(t, "Pasta.")
	srv.saveLog = func(diary.LogItem) error { return fmt.Errorf("disk full") }

	status, body := postConverse(t, app, `{"conversation_id":"c1","query":"what's for dinner"}`)

	if status != http.StatusOK || body["output"] != "Pasta." {
		t.Errorf("converse = %d %v, want the reply", status, body)
	}
	srv.waitForLog()
}
