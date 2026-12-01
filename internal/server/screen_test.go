package server

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/jpatters/home-calendar/internal/types"
)

var screenNow = time.Date(2026, 11, 29, 18, 4, 0, 0, time.UTC)

const whiteCake = `{"title":"White cake","markdown":"## Ingredients\n- 2 cups flour","source_url":"https://example.com/white-cake"}`

// screenApp is agentApp on a server whose clock reads screenNow.
func screenApp(t *testing.T, openaiURL string) *httptest.Server {
	t.Helper()
	t.Setenv("OPENAI_API_KEY", "sk-test")
	t.Setenv("OPENAI_BASE_URL", openaiURL)
	t.Setenv("GOOGLE_SERVICE_ACCOUNT_JSON", "")
	return startAppWith(t, t.TempDir(), true, "", func(o *Options) {
		o.Now = func() time.Time { return screenNow }
	})
}

// nextScreenFrame reads frames until a screen frame arrives.
func nextScreenFrame(t *testing.T, ctx context.Context, conn *websocket.Conn) Frame {
	t.Helper()
	for {
		if f := readFrame(t, ctx, conn); f.Type == "screen" {
			return f
		}
	}
}

func closeScreenRequest(t *testing.T, app *httptest.Server) int {
	t.Helper()
	req, _ := http.NewRequest(http.MethodDelete, app.URL+"/api/screen", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("DELETE /api/screen: %v", err)
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, resp.Body)
	return resp.StatusCode
}

func wantWhiteCake(t *testing.T, card *types.ScreenCard) {
	t.Helper()
	want := types.ScreenCard{Title: "White cake", Markdown: "## Ingredients\n- 2 cups flour", Source: "https://example.com/white-cake", At: screenNow}
	if card == nil || card.Title != want.Title || card.Markdown != want.Markdown || card.Source != want.Source || !card.At.Equal(want.At) {
		t.Errorf("card = %+v, want %+v", card, want)
	}
}

func TestZiggyShowingACardSendsItToConnectedDisplays(t *testing.T) {
	openai := newFakeResponsesCalling(t, "show_on_screen", whiteCake, "I've put a white cake recipe on the screen.")
	app := screenApp(t, openai.URL)
	conn, ctx := dialWS(t, app)
	if snap := readFrame(t, ctx, conn); snap.Screen != nil {
		t.Fatalf("snapshot screen = %+v before anything was shown, want none", snap.Screen)
	}

	if status, body := postConverse(t, app, `{"conversation_id":"c","query":"Find me a white cake recipe"}`); status != http.StatusOK {
		t.Fatalf("status = %d, body %v", status, body)
	}

	wantWhiteCake(t, nextScreenFrame(t, ctx, conn).Screen)
}

func TestADisplayConnectingAfterACardIsShownGetsItInItsSnapshot(t *testing.T) {
	openai := newFakeResponsesCalling(t, "show_on_screen", whiteCake, "It's on the screen.")
	app := screenApp(t, openai.URL)
	postConverse(t, app, `{"conversation_id":"c","query":"Find me a white cake recipe"}`)

	conn, ctx := dialWS(t, app)
	snap := readFrame(t, ctx, conn)

	if snap.Type != "snapshot" {
		t.Fatalf("first frame = %q, want snapshot", snap.Type)
	}
	wantWhiteCake(t, snap.Screen)
}

func TestClosingTheScreenTellsDisplaysAndLaterSnapshotsHaveNoCard(t *testing.T) {
	openai := newFakeResponsesCalling(t, "show_on_screen", whiteCake, "It's on the screen.")
	app := screenApp(t, openai.URL)
	postConverse(t, app, `{"conversation_id":"c","query":"Find me a white cake recipe"}`)
	conn, ctx := dialWS(t, app)
	readFrame(t, ctx, conn)

	if status := closeScreenRequest(t, app); status != http.StatusNoContent {
		t.Fatalf("DELETE /api/screen = %d, want 204", status)
	}

	if f := nextScreenFrame(t, ctx, conn); f.Screen != nil {
		t.Errorf("screen frame = %+v, want it closed", f.Screen)
	}
	later, laterCtx := dialWS(t, app)
	if snap := readFrame(t, laterCtx, later); snap.Screen != nil {
		t.Errorf("later snapshot screen = %+v, want none", snap.Screen)
	}
}

func TestClosingTheScreenWhenNothingIsShownIsFine(t *testing.T) {
	openai := newFakeResponses(t, "unused")
	app := screenApp(t, openai.URL)
	conn, ctx := dialWS(t, app)
	readFrame(t, ctx, conn)

	if status := closeScreenRequest(t, app); status != http.StatusNoContent {
		t.Errorf("DELETE /api/screen = %d, want 204", status)
	}

	if f := nextScreenFrame(t, ctx, conn); f.Screen != nil {
		t.Errorf("screen frame = %+v, want it closed", f.Screen)
	}
}

func TestZiggyClosingTheScreenTellsDisplays(t *testing.T) {
	openai := callingEachTurn(t, [2]string{"show_on_screen", whiteCake}, [2]string{"close_screen", `{}`})
	app := screenApp(t, openai.URL)
	postConverse(t, app, `{"conversation_id":"c","query":"Find me a white cake recipe"}`)
	conn, ctx := dialWS(t, app)
	if snap := readFrame(t, ctx, conn); snap.Screen == nil {
		t.Fatal("snapshot has no card to close")
	}

	if status, body := postConverse(t, app, `{"conversation_id":"c","query":"Take that down"}`); status != http.StatusOK {
		t.Fatalf("status = %d, body %v", status, body)
	}

	if f := nextScreenFrame(t, ctx, conn); f.Screen != nil {
		t.Errorf("screen frame = %+v, want it closed", f.Screen)
	}
	later, laterCtx := dialWS(t, app)
	if snap := readFrame(t, laterCtx, later); snap.Screen != nil {
		t.Errorf("later snapshot screen = %+v, want none", snap.Screen)
	}
}

// callingEachTurn answers each turn's first request by calling the next of
// calls (name, args), and its second by saying "Done.".
func callingEachTurn(t *testing.T, calls ...[2]string) *httptest.Server {
	t.Helper()
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		hit := int(hits.Add(1))
		output := `{"type":"message","id":"msg_1","role":"assistant","status":"completed","content":[{"type":"output_text","text":"Done.","annotations":[]}]}`
		if hit%2 == 1 && (hit-1)/2 < len(calls) {
			c := calls[(hit-1)/2]
			output = fmt.Sprintf(`{"type":"function_call","id":"fc_%d","call_id":"call_%d","name":%q,"arguments":%q,"status":"completed"}`, hit, hit, c[0], c[1])
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "data: {\"type\":\"response.completed\",\"sequence_number\":0,\"response\":{\"id\":\"resp_%d\",\"object\":\"response\",\"created_at\":1764200000,\"status\":\"completed\",\"model\":\"gpt-test\",\"output\":[%s]}}\n\n", hit, output)
	}))
	t.Cleanup(srv.Close)
	return srv
}

// searchingResponses answers every request by searching the web without
// saying anything first, then saying answer.
func searchingResponses(t *testing.T, answer string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "text/event-stream")
		final := fmt.Sprintf(`{"id":"resp_1","object":"response","created_at":1764200000,"status":"completed","model":"gpt-test","output":[{"type":"web_search_call","id":"ws_1","status":"completed","action":{"type":"search","query":"bakery hours"}},{"type":"message","id":"msg_1","role":"assistant","status":"completed","content":[{"type":"output_text","text":%q,"annotations":[]}]}]}`, answer)
		for _, ev := range []string{
			`{"type":"response.created","sequence_number":0,"response":{"id":"resp_1","object":"response","created_at":1764200000,"status":"in_progress","model":"gpt-test","output":[]}}`,
			`{"type":"response.web_search_call.in_progress","sequence_number":1,"output_index":0,"item_id":"ws_1"}`,
			`{"type":"response.web_search_call.completed","sequence_number":2,"output_index":0,"item_id":"ws_1"}`,
			fmt.Sprintf(`{"type":"response.output_text.delta","sequence_number":3,"item_id":"msg_1","output_index":1,"content_index":0,"delta":%q,"logprobs":[]}`, answer),
			fmt.Sprintf(`{"type":"response.completed","sequence_number":4,"response":%s}`, final),
		} {
			fmt.Fprintf(w, "data: %s\n\n", ev)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

// Home Assistant hears that Ziggy is looking something up as soon as the
// search starts, even when the model didn't say so itself.
func TestAVoiceDeviceHearsASearchAcknowledgedFirst(t *testing.T) {
	openai := searchingResponses(t, "The bakery is open until six.")
	app := agentApp(t, true, "sk-test", openai.URL)

	lines := postConverseLines(t, app, `{"conversation_id":"c","query":"When does the bakery close?","device_id":"echo","stream":true}`)

	first := fmt.Sprint(lines[0]["content"])
	ack := strings.TrimSpace(first)
	if lines[0]["type"] != "item" || ack == "" || strings.Contains(first, "bakery") || len(first) <= haSpeaksAfter {
		t.Fatalf("first line = %v, want an acknowledgement made long enough to be spoken at once", lines[0])
	}
	if got, want := spokenText(lines), ack+" The bakery is open until six."; got != want {
		t.Errorf("streamed reply = %q, want %q", got, want)
	}
}

// showingThenFailing answers a turn's first request by saying "Sure, let me
// find one." and calling show_on_screen with card, and its second by
// failing: with a 500 when hang is false, else by never answering.
func showingThenFailing(t *testing.T, card string, hang bool) *httptest.Server {
	t.Helper()
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		if hits.Add(1)%2 == 0 {
			if hang {
				<-r.Context().Done()
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusInternalServerError)
			io.WriteString(w, `{"error":{"message":"boom","type":"server_error"}}`)
			return
		}
		output := fmt.Sprintf(`{"type":"message","id":"msg_1","role":"assistant","status":"completed","content":[{"type":"output_text","text":"Sure, let me find one.","annotations":[]}]},{"type":"function_call","id":"fc_1","call_id":"call_1","name":"show_on_screen","arguments":%q,"status":"completed"}`, card)
		w.Header().Set("Content-Type", "text/event-stream")
		for _, ev := range []string{
			`{"type":"response.output_text.delta","sequence_number":0,"item_id":"msg_1","output_index":0,"content_index":0,"delta":"Sure, let me find one.","logprobs":[]}`,
			fmt.Sprintf(`{"type":"response.completed","sequence_number":1,"response":{"id":"resp_1","object":"response","created_at":1764200000,"status":"completed","model":"gpt-test","output":[%s]}}`, output),
		} {
			fmt.Fprintf(w, "data: %s\n\n", ev)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

// failingApp is screenApp whose turns time out after a second.
func failingApp(t *testing.T, openaiURL string) *httptest.Server {
	t.Helper()
	t.Setenv("OPENAI_API_KEY", "sk-test")
	t.Setenv("OPENAI_BASE_URL", openaiURL)
	t.Setenv("GOOGLE_SERVICE_ACCOUNT_JSON", "")
	return startAppWith(t, t.TempDir(), true, "", func(o *Options) {
		o.agentTimeout = time.Second
	})
}

// A card that made it onto the screen is what was asked for, so a turn that
// fails after showing it says so rather than apologising.
func TestATurnThatFailsAfterShowingACardSaysItsOnTheScreen(t *testing.T) {
	for name, hang := range map[string]bool{"timeout": true, "model error": false} {
		t.Run(name, func(t *testing.T) {
			app := failingApp(t, showingThenFailing(t, whiteCake, hang).URL)

			lines := postConverseLines(t, app, `{"conversation_id":"c","query":"Find me a white cake recipe","device_id":"echo","stream":true}`)
			if got, want := spokenText(lines), "Sure, let me find one. It's on the screen."; got != want {
				t.Errorf("streamed reply = %q, want %q", got, want)
			}
			if status, body := postConverse(t, app, `{"conversation_id":"c2","query":"Find me a white cake recipe"}`); status != http.StatusOK || body["output"] != "It's on the screen." {
				t.Errorf("reply = %d %v, want It's on the screen.", status, body)
			}
		})
	}
}

func TestATurnThatFailsAfterACardWasRefusedApologises(t *testing.T) {
	app := failingApp(t, showingThenFailing(t, `{"title":" ","markdown":"- flour","source_url":null}`, true).URL)

	_, body := postConverse(t, app, `{"conversation_id":"c","query":"Find me a white cake recipe"}`)

	if out := fmt.Sprint(body["output"]); !strings.HasPrefix(out, "Sorry") {
		t.Errorf("reply = %q, want an apology", out)
	}
}
