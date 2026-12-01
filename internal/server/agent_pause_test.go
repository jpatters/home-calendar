package server

import (
	"bufio"
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jpatters/home-calendar/internal/reminders/remindertest"
)

// sayingThenCalling emulates a model whose first response says say and then
// calls get_lists, and whose second response says reply.
func sayingThenCalling(t *testing.T, say, reply string) *httptest.Server {
	t.Helper()
	return sayingThenCallingHeld(t, say, reply, nil, nil)
}

// sayingThenCallingHeld is sayingThenCalling that streams the start of the
// tool call, as the real model does, and then holds the first response open
// until hold is closed. timedOut is set if nothing closed it in time.
func sayingThenCallingHeld(t *testing.T, say, reply string, hold chan struct{}, timedOut *atomic.Bool) *httptest.Server {
	t.Helper()
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		event := func(kind, data string) {
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", kind, data)
			w.(http.Flusher).Flush()
		}
		message := func(id, text string) string {
			return fmt.Sprintf(`{"type":"message","id":%q,"role":"assistant","status":"completed","content":[{"type":"output_text","text":%q,"annotations":[]}]}`, id, text)
		}
		delta := func(id, text string) {
			event("response.output_text.delta", fmt.Sprintf(`{"type":"response.output_text.delta","sequence_number":1,"item_id":%q,"output_index":0,"content_index":0,"delta":%q,"logprobs":[]}`, id, text))
		}
		completed := func(output string) {
			event("response.completed", fmt.Sprintf(`{"type":"response.completed","sequence_number":2,"response":{"id":"resp","object":"response","created_at":1764200000,"status":"completed","model":"gpt-test","output":[%s]}}`, output))
		}
		event("response.created", `{"type":"response.created","sequence_number":0,"response":{"id":"resp","object":"response","created_at":1764200000,"status":"in_progress","model":"gpt-test","output":[]}}`)
		if hits.Add(1) > 1 {
			delta("msg_2", reply)
			completed(message("msg_2", reply))
			return
		}
		call := `{"type":"function_call","id":"fc_1","call_id":"call_1","name":"get_lists","arguments":"{}","status":"completed"}`
		if say != "" {
			delta("msg_1", say)
		}
		event("response.output_item.added", `{"type":"response.output_item.added","sequence_number":1,"output_index":1,"item":{"type":"function_call","id":"fc_1","call_id":"call_1","name":"get_lists","arguments":"","status":"in_progress"}}`)
		if hold != nil {
			select {
			case <-hold:
			case <-time.After(3 * time.Second):
				timedOut.Store(true)
			}
		}
		if say == "" {
			completed(call)
			return
		}
		completed(message("msg_1", say) + "," + call)
	}))
	t.Cleanup(srv.Close)
	return srv
}

// gatedMac is a Reminders service that, once armed, holds each request until
// the test lets it go, and says when one arrives.
type gatedMac struct {
	*httptest.Server
	armed   atomic.Bool
	arrived chan struct{}
	proceed chan struct{}
}

func newGatedMac(t *testing.T) *gatedMac {
	t.Helper()
	mac := fakeMac(t)
	target, _ := url.Parse(mac.URL)
	proxy := httputil.NewSingleHostReverseProxy(target)
	g := &gatedMac{arrived: make(chan struct{}, 10), proceed: make(chan struct{})}
	g.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if g.armed.Load() {
			g.arrived <- struct{}{}
			select {
			case <-g.proceed:
			case <-time.After(3 * time.Second):
			}
		}
		proxy.ServeHTTP(w, r)
	}))
	t.Cleanup(g.Close)
	return g
}

// connectGatedLists puts a Reminders service behind the app that holds
// the tool's requests, and shares its list with Ziggy.
func connectGatedLists(t *testing.T, app *httptest.Server) *gatedMac {
	t.Helper()
	noRemindersEnv(t)
	mac := newGatedMac(t)
	if status, _, raw := putReminders(t, app.URL, mac.URL, remindertest.Token); status != http.StatusOK {
		t.Fatalf("PUT = %d %s", status, raw)
	}
	shareLists(t, app.URL, "groc")
	mac.armed.Store(true)
	return mac
}

// readLines posts a streaming converse request and returns its NDJSON lines,
// calling onLine with each line's number as it arrives.
func readLines(t *testing.T, app *httptest.Server, body string, onLine func(n int, line string)) []string {
	t.Helper()
	resp, err := http.Post(app.URL+"/api/agent/converse", "application/json", bytes.NewBufferString(body))
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	defer resp.Body.Close()
	sc := bufio.NewScanner(resp.Body)
	var lines []string
	for sc.Scan() {
		lines = append(lines, sc.Text())
		if onLine != nil {
			onLine(len(lines), sc.Text())
		}
	}
	return lines
}

const spokenBody = `{"conversation_id":"c","query":"what's on the grocery list?","device_id":"echo","stream":true}`

// The text-to-speech engine behind Home Assistant holds a sentence until the
// next one starts, so what Ziggy says before a tool is followed by a blank
// line, sent before the tool starts.
func TestAStreamedAcknowledgementIsFollowedByABlankLineBeforeTheToolRuns(t *testing.T) {
	openai := sayingThenCalling(t, "Let me check the list.", "Milk is on it.")
	app := agentApp(t, true, "sk-test", openai.URL)
	mac := connectGatedLists(t, app)

	var toolStartedBeforeBlankLine bool
	lines := readLines(t, app, spokenBody, func(n int, line string) {
		if n == 2 {
			select {
			case <-mac.arrived:
				toolStartedBeforeBlankLine = true
			default:
			}
			close(mac.proceed)
		}
	})

	want := []string{
		`{"content":"` + strings.Repeat(" ", 39) + `Let me check the list.","type":"item"}`,
		`{"content":"\n\n","type":"item"}`,
		`{"content":" Milk is on it.","type":"item"}`,
		`{"type":"end"}`,
	}
	if strings.Join(lines, "\n") != strings.Join(want, "\n") {
		t.Errorf("lines =\n%s\nwant\n%s", strings.Join(lines, "\n"), strings.Join(want, "\n"))
	}
	if toolStartedBeforeBlankLine {
		t.Error("the tool had started when the blank line arrived, want the line first")
	}
}

func TestAStreamedToolCallWithNothingSaidBeforeItGetsNoBlankLine(t *testing.T) {
	openai := sayingThenCalling(t, "", "Milk is on it.")
	app := agentApp(t, true, "sk-test", openai.URL)
	mac := connectGatedLists(t, app)
	close(mac.proceed)

	lines := readLines(t, app, spokenBody, nil)

	if got := strings.Join(lines, "\n"); strings.Contains(got, `\n`) {
		t.Errorf("lines =\n%s\nwant no blank line", got)
	}
}

func TestAStreamedReplyWithoutToolsGetsNoBlankLine(t *testing.T) {
	openai, _ := fakeResponsesAPI(t, "It's sunny.")
	app := agentApp(t, true, "sk-test", openai.URL)

	lines := readLines(t, app, spokenBody, nil)

	if got := strings.Join(lines, "\n"); strings.Contains(got, `\n`) {
		t.Errorf("lines =\n%s\nwant no blank line", got)
	}
}

// Whoever types to Ziggy and asks for a stream gets the pause too.
func TestATypedStreamedAcknowledgementIsFollowedByABlankLineToo(t *testing.T) {
	openai := sayingThenCalling(t, "Let me check the list.", "Milk is on it.")
	app := agentApp(t, true, "sk-test", openai.URL)
	mac := connectGatedLists(t, app)
	close(mac.proceed)

	lines := readLines(t, app, `{"conversation_id":"c","query":"what's on the grocery list?","stream":true}`, nil)

	if len(lines) != 4 || lines[1] != `{"content":"\n\n","type":"item"}` {
		t.Errorf("lines =\n%s\nwant the acknowledgement, a blank line, the answer, the end", strings.Join(lines, "\n"))
	}
}

// Without streaming the reply is one string for Home Assistant to speak, so
// it has nothing to hold back and no blank line.
func TestAReplyThatIsNotStreamedHasNoBlankLine(t *testing.T) {
	openai := sayingThenCalling(t, "Let me check the list.", "Milk is on it.")
	app := agentApp(t, true, "sk-test", openai.URL)
	mac := connectGatedLists(t, app)
	close(mac.proceed)

	status, body := postConverse(t, app, `{"conversation_id":"c","query":"what's on the grocery list?","device_id":"echo"}`)

	if want := "Let me check the list. Milk is on it."; status != http.StatusOK || body["output"] != want {
		t.Errorf("status %d, output %q; want %q", status, body["output"], want)
	}
}

// The model streams that it is calling a tool well before its response is
// complete, and the blank line goes out then, not when the tool runs.
func TestTheBlankLineIsStreamedWhileTheModelsResponseIsStillOpen(t *testing.T) {
	hold := make(chan struct{})
	var timedOut atomic.Bool
	openai := sayingThenCallingHeld(t, "Let me check the list.", "Milk is on it.", hold, &timedOut)
	app := agentApp(t, true, "sk-test", openai.URL)
	mac := connectGatedLists(t, app)
	close(mac.proceed)

	var once sync.Once
	lines := readLines(t, app, spokenBody, func(n int, line string) {
		if n == 2 {
			once.Do(func() { close(hold) })
		}
	})

	if timedOut.Load() {
		t.Error("the blank line wasn't streamed until the model's response was complete")
	}
	if len(lines) != 4 || lines[1] != `{"content":"\n\n","type":"item"}` {
		t.Errorf("lines =\n%s\nwant the acknowledgement, a blank line, the answer, the end", strings.Join(lines, "\n"))
	}
}
