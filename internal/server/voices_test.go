package server

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jpatters/home-calendar/internal/config"
	"github.com/jpatters/home-calendar/internal/memories"
	"github.com/jpatters/home-calendar/internal/secrets"
)

type testClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *testClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *testClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	c.mu.Unlock()
}

type voiceJSON struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Heard      int      `json:"heard"`
	FirstHeard string   `json:"firstHeard"`
	LastHeard  string   `json:"lastHeard"`
	Clips      []string `json:"clips"`
	Calendars  []string `json:"calendars"`
}

// Voices that sound nothing alike.
var (
	ellieVoice = []float32{1, 0, 0, 0}
	samVoice   = []float32{0, 1, 0, 0}
)

// voiceApp runs the full server with the agent on, talking to openai, and
// a clock the test moves. It returns the app and its data directory.
func voiceApp(t *testing.T, openai *fakeResponses) (*httptest.Server, *testClock, string) {
	t.Helper()
	t.Setenv("OPENAI_API_KEY", "sk-test")
	t.Setenv("OPENAI_BASE_URL", openai.URL)
	t.Setenv("GOOGLE_SERVICE_ACCOUNT_JSON", "")
	clk := &testClock{now: time.Date(2026, 11, 27, 15, 0, 0, 0, time.UTC)}
	dir := t.TempDir()
	app := startAppWith(t, dir, true, "", func(o *Options) { o.Now = clk.Now })
	return app, clk, dir
}

func heardBody(embedding []float32, wav []byte) string {
	body, _ := json.Marshal(map[string]any{
		"embedding": embedding,
		"seconds":   2.1,
		"wav":       base64.StdEncoding.EncodeToString(wav),
	})
	return string(body)
}

// hear reports a hearing as voiceprint does.
func hear(t *testing.T, app *httptest.Server, embedding []float32) {
	t.Helper()
	hearClip(t, app, embedding, []byte("RIFF....WAVEfmt "))
}

func hearClip(t *testing.T, app *httptest.Server, embedding []float32, wav []byte) {
	t.Helper()
	if status, raw := memoriesRequest(t, http.MethodPost, app.URL+"/api/voices/heard", heardBody(embedding, wav)); status != http.StatusNoContent {
		t.Fatalf("POST heard = %d %s, want 204", status, raw)
	}
}

func listVoices(t *testing.T, app *httptest.Server) []voiceJSON {
	t.Helper()
	status, raw := memoriesRequest(t, http.MethodGet, app.URL+"/api/voices", "")
	if status != http.StatusOK {
		t.Fatalf("GET voices = %d %s", status, raw)
	}
	var out struct {
		Voices []voiceJSON `json:"voices"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("decode %s: %v", raw, err)
	}
	return out.Voices
}

func renameVoice(t *testing.T, app *httptest.Server, id, name string) voiceJSON {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"name": name})
	status, raw := memoriesRequest(t, http.MethodPut, app.URL+"/api/voices/"+id, string(body))
	if status != http.StatusOK {
		t.Fatalf("PUT voice = %d %s", status, raw)
	}
	var v voiceJSON
	json.Unmarshal(raw, &v)
	return v
}

func askAloud(t *testing.T, app *httptest.Server, conv string) {
	t.Helper()
	if status, body := postConverse(t, app, `{"conversation_id":"`+conv+`","query":"hello","device_id":"echo"}`); status != http.StatusOK {
		t.Fatalf("converse = %d %v", status, body)
	}
}

func askTyped(t *testing.T, app *httptest.Server, conv string) {
	t.Helper()
	if status, body := postConverse(t, app, `{"conversation_id":"`+conv+`","query":"hello"}`); status != http.StatusOK {
		t.Fatalf("converse = %d %v", status, body)
	}
}

// toldIn returns what the i-th model request told Ziggy.
func toldIn(t *testing.T, f *fakeResponses, i int) string {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.told) <= i {
		t.Fatalf("model received %d requests, want at least %d", len(f.told), i+1)
	}
	return f.told[i]
}

const cantTell = "You can't tell who is speaking."

func TestAVoiceHeardJustBeforeASpokenRequestIsNamedToZiggy(t *testing.T) {
	openai := newFakeResponses(t, "Hi.")
	app, clk, _ := voiceApp(t, openai)
	hear(t, app, ellieVoice)
	renameVoice(t, app, "v1", "Ellie")

	clk.Advance(time.Minute)
	hear(t, app, ellieVoice)
	clk.Advance(2 * time.Second)
	askAloud(t, app, "c1")

	if told := toldIn(t, openai, 0); !strings.Contains(told, "The person speaking sounds like Ellie (voice v1).") {
		t.Errorf("Ziggy is told:\n%s\nwant that the speaker sounds like Ellie", told)
	}
}

func TestAnUnnamedVoiceIsDescribedByItsIDAndHowOftenItsBeenHeard(t *testing.T) {
	openai := newFakeResponses(t, "Hi.")
	app, _, _ := voiceApp(t, openai)
	hear(t, app, samVoice)
	hear(t, app, ellieVoice)
	hear(t, app, ellieVoice)

	askAloud(t, app, "c1")

	if told := toldIn(t, openai, 0); !strings.Contains(told, "The person speaking is a voice you've heard 2 times but don't have a name for (voice v2).") {
		t.Errorf("Ziggy is told:\n%s\nwant the unnamed voice v2, heard twice", told)
	}
}

func TestZiggyCantTellWhoIsSpeakingWithoutAHearing(t *testing.T) {
	openai := newFakeResponses(t, "Hi.")
	app, _, _ := voiceApp(t, openai)

	askAloud(t, app, "c1")

	if told := toldIn(t, openai, 0); !strings.Contains(told, cantTell) {
		t.Errorf("Ziggy is told:\n%s\nwant %q", told, cantTell)
	}
}

func TestAHearingJustUnderFiveSecondsOldIsUsed(t *testing.T) {
	openai := newFakeResponses(t, "Hi.")
	app, clk, _ := voiceApp(t, openai)
	hear(t, app, ellieVoice)
	renameVoice(t, app, "v1", "Ellie")
	hear(t, app, ellieVoice)

	clk.Advance(5*time.Second - time.Millisecond)
	askAloud(t, app, "c1")

	if told := toldIn(t, openai, 0); !strings.Contains(told, "sounds like Ellie") {
		t.Errorf("Ziggy is told:\n%s\nwant Ellie, since the hearing is recent", told)
	}
}

func TestAHearingJustOverFiveSecondsOldIsIgnored(t *testing.T) {
	openai := newFakeResponses(t, "Hi.")
	app, clk, _ := voiceApp(t, openai)
	hear(t, app, ellieVoice)
	renameVoice(t, app, "v1", "Ellie")
	hear(t, app, ellieVoice)

	clk.Advance(5*time.Second + time.Millisecond)
	askAloud(t, app, "c1")

	told := toldIn(t, openai, 0)
	if strings.Contains(told, "Ellie") || !strings.Contains(told, cantTell) {
		t.Errorf("Ziggy is told:\n%s\nwant %q, since the hearing is stale", told, cantTell)
	}
}

func TestOneHearingServesOneRequest(t *testing.T) {
	openai := newFakeResponses(t, "Hi.")
	app, _, _ := voiceApp(t, openai)
	hear(t, app, ellieVoice)
	renameVoice(t, app, "v1", "Ellie")
	hear(t, app, ellieVoice)

	askAloud(t, app, "c1")
	askAloud(t, app, "c2")

	if told := toldIn(t, openai, 0); !strings.Contains(told, "sounds like Ellie") {
		t.Errorf("first request told:\n%s\nwant Ellie", told)
	}
	if told := toldIn(t, openai, 1); strings.Contains(told, "Ellie") || !strings.Contains(told, cantTell) {
		t.Errorf("second request told:\n%s\nwant %q", told, cantTell)
	}
}

func TestATypedRequestSaysNothingAboutTheSpeakerAndLeavesTheHearing(t *testing.T) {
	openai := newFakeResponses(t, "Hi.")
	app, _, _ := voiceApp(t, openai)
	hear(t, app, ellieVoice)
	renameVoice(t, app, "v1", "Ellie")
	hear(t, app, ellieVoice)

	askTyped(t, app, "c1")
	askAloud(t, app, "c2")

	typed := toldIn(t, openai, 0)
	for _, never := range []string{"Ellie", "The person speaking", cantTell} {
		if strings.Contains(typed, never) {
			t.Errorf("typed request told %q:\n%s", never, typed)
		}
	}
	if told := toldIn(t, openai, 1); !strings.Contains(told, "sounds like Ellie") {
		t.Errorf("spoken request told:\n%s\nwant Ellie", told)
	}
}

func TestTheThirdHearingOfAnUnnamedVoicePromptsZiggyToAskTheirName(t *testing.T) {
	openai := newFakeResponses(t, "Hi.")
	app, _, _ := voiceApp(t, openai)
	const ask = "ask who they are"

	for i := range 4 {
		hear(t, app, ellieVoice)
		askAloud(t, app, "c"+string(rune('1'+i)))
	}

	for i, want := range []bool{false, false, true, false} {
		told := toldIn(t, openai, i)
		if strings.Contains(told, ask) != want {
			t.Errorf("hearing %d: asked for the name = %v, want %v:\n%s", i+1, !want, want, told)
		}
	}
}

func TestZiggyCanNameAVoiceHeDoesntKnow(t *testing.T) {
	openai := newFakeResponsesCalling(t, "name_voice", `{"voice_id":"v1","name":"Ellie"}`, "Nice to meet you, Ellie.")
	app, _, _ := voiceApp(t, openai)
	hear(t, app, ellieVoice)

	askAloud(t, app, "c1")

	if got := listVoices(t, app); len(got) != 1 || got[0].Name != "Ellie" {
		t.Errorf("voices = %+v, want v1 named Ellie", got)
	}
}

func TestZiggyCantRenameAVoiceThatAlreadyHasAName(t *testing.T) {
	openai := newFakeResponsesCalling(t, "name_voice", `{"voice_id":"v1","name":"Sam"}`, "Sorry.")
	app, _, _ := voiceApp(t, openai)
	hear(t, app, ellieVoice)
	renameVoice(t, app, "v1", "Ellie")

	askAloud(t, app, "c1")

	if got := listVoices(t, app); got[0].Name != "Ellie" {
		t.Errorf("voice renamed to %q by Ziggy", got[0].Name)
	}
	bodies := openai.requestBodies()
	if len(bodies) < 2 || !strings.Contains(bodies[1], "that voice already has a name") {
		t.Errorf("Ziggy wasn't told why naming failed: %v", bodies)
	}
}

func TestZiggyCantGiveAVoiceAnotherVoicesName(t *testing.T) {
	openai := newFakeResponsesCalling(t, "name_voice", `{"voice_id":"v2","name":"ellie"}`, "Sorry.")
	app, _, _ := voiceApp(t, openai)
	hear(t, app, ellieVoice)
	renameVoice(t, app, "v1", "Ellie")
	hear(t, app, samVoice)

	askAloud(t, app, "c1")

	if got := listVoices(t, app); len(got) != 2 {
		t.Errorf("voices = %+v, want both voices kept apart", got)
	}
	bodies := openai.requestBodies()
	if len(bodies) < 2 || !strings.Contains(bodies[1], "someone else already has that name") {
		t.Errorf("Ziggy wasn't told why naming failed: %v", bodies)
	}
}

func TestVoicesAreListedMostRecentlyHeardFirstWithTheirClips(t *testing.T) {
	openai := newFakeResponses(t, "ok")
	app, clk, _ := voiceApp(t, openai)
	hear(t, app, ellieVoice)
	clk.Advance(time.Minute)
	hear(t, app, samVoice)
	clk.Advance(time.Minute)
	hear(t, app, samVoice)

	got := listVoices(t, app)

	if len(got) != 2 || got[0].ID != "v2" || got[1].ID != "v1" {
		t.Fatalf("voices = %+v, want v2 then v1", got)
	}
	if got[0].Heard != 2 || len(got[0].Clips) != 2 || got[0].Name != "" || got[0].FirstHeard == "" || got[0].LastHeard == "" {
		t.Errorf("v2 = %+v, want an unnamed voice heard twice with two clips", got[0])
	}
	_, raw := memoriesRequest(t, http.MethodGet, app.URL+"/api/voices", "")
	for _, never := range []string{"embedding", "samples", "asked"} {
		if bytes.Contains(bytes.ToLower(raw), []byte(never)) {
			t.Errorf("GET /api/voices includes %q: %s", never, raw)
		}
	}
}

func TestAFreshInstallListsNoVoicesAsAnEmptyList(t *testing.T) {
	openai := newFakeResponses(t, "ok")
	app, _, _ := voiceApp(t, openai)

	_, raw := memoriesRequest(t, http.MethodGet, app.URL+"/api/voices", "")

	if strings.TrimSpace(string(raw)) != `{"voices":[]}` {
		t.Errorf("body = %s, want an empty list", raw)
	}
}

func TestAVoiceCanBeNamedFromAdmin(t *testing.T) {
	openai := newFakeResponses(t, "ok")
	app, _, _ := voiceApp(t, openai)
	hear(t, app, ellieVoice)

	v := renameVoice(t, app, "v1", "  Ellie ")

	if v.ID != "v1" || v.Name != "Ellie" {
		t.Errorf("PUT returned %+v, want v1 named Ellie", v)
	}
	if got := listVoices(t, app); got[0].Name != "Ellie" {
		t.Errorf("voices = %+v", got)
	}
}

func TestNamingAVoiceAfterAnotherVoiceMergesThem(t *testing.T) {
	openai := newFakeResponses(t, "ok")
	app, _, _ := voiceApp(t, openai)
	hear(t, app, ellieVoice)
	hear(t, app, samVoice)
	renameVoice(t, app, "v1", "Ellie")

	v := renameVoice(t, app, "v2", "ellie")

	if v.ID != "v1" || v.Name != "Ellie" || v.Heard != 2 {
		t.Errorf("PUT returned %+v, want v1 Ellie with both hearings", v)
	}
	if got := listVoices(t, app); len(got) != 1 || got[0].ID != "v1" {
		t.Errorf("voices = %+v, want only v1", got)
	}
}

func TestOneVoiceCanBeMergedIntoAnother(t *testing.T) {
	openai := newFakeResponses(t, "ok")
	app, _, _ := voiceApp(t, openai)
	hear(t, app, ellieVoice)
	hear(t, app, samVoice)

	status, raw := memoriesRequest(t, http.MethodPost, app.URL+"/api/voices/v2/merge", `{"into":"v1"}`)

	if status != http.StatusNoContent {
		t.Fatalf("merge = %d %s, want 204", status, raw)
	}
	if got := listVoices(t, app); len(got) != 1 || got[0].ID != "v1" || got[0].Heard != 2 || len(got[0].Clips) != 2 {
		t.Errorf("voices = %+v, want v1 with both hearings and clips", got)
	}
}

func TestAVoiceCanBeDeleted(t *testing.T) {
	openai := newFakeResponses(t, "ok")
	app, _, _ := voiceApp(t, openai)
	hear(t, app, ellieVoice)
	hear(t, app, samVoice)

	status, raw := memoriesRequest(t, http.MethodDelete, app.URL+"/api/voices/v1", "")

	if status != http.StatusNoContent {
		t.Fatalf("delete = %d %s, want 204", status, raw)
	}
	if got := listVoices(t, app); len(got) != 1 || got[0].ID != "v2" {
		t.Errorf("voices = %+v, want only v2", got)
	}
}

func TestAVoiceClipIsServedAsWAV(t *testing.T) {
	openai := newFakeResponses(t, "ok")
	app, _, _ := voiceApp(t, openai)
	clip := []byte("RIFF\x24\x00\x00\x00WAVEfmt the clip")
	hearClip(t, app, ellieVoice, clip)
	clipID := listVoices(t, app)[0].Clips[0]

	resp, err := http.Get(app.URL + "/api/voices/v1/clips/" + clipID)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)

	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "audio/wav" || !bytes.Equal(raw, clip) {
		t.Errorf("GET clip = %d %q %q, want 200 audio/wav with the clip", resp.StatusCode, resp.Header.Get("Content-Type"), raw)
	}
	if got := resp.Header.Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("X-Content-Type-Options = %q, want nosniff", got)
	}
}

func TestVoiceEndpointsRejectBadInputAndUnknownIDs(t *testing.T) {
	openai := newFakeResponses(t, "ok")
	app, _, _ := voiceApp(t, openai)
	hear(t, app, ellieVoice)
	clipID := listVoices(t, app)[0].Clips[0]
	huge := heardBody(ellieVoice, bytes.Repeat([]byte("a"), 2<<20))

	cases := []struct {
		name, method, path, body string
		status                   int
	}{
		{"heard not JSON", http.MethodPost, "/api/voices/heard", `{nope`, http.StatusBadRequest},
		{"heard bad audio", http.MethodPost, "/api/voices/heard", `{"embedding":[1,0,0,0],"seconds":2,"wav":"%%%"}`, http.StatusBadRequest},
		{"heard silent embedding", http.MethodPost, "/api/voices/heard", heardBody([]float32{0, 0, 0, 0}, nil), http.StatusBadRequest},
		{"heard no embedding", http.MethodPost, "/api/voices/heard", `{"seconds":2}`, http.StatusBadRequest},
		{"heard wrong length", http.MethodPost, "/api/voices/heard", heardBody([]float32{1, 0}, nil), http.StatusBadRequest},
		{"heard too large", http.MethodPost, "/api/voices/heard", huge, http.StatusBadRequest},
		{"rename blank", http.MethodPut, "/api/voices/v1", `{"name":"  "}`, http.StatusBadRequest},
		{"rename too long", http.MethodPut, "/api/voices/v1", `{"name":"` + strings.Repeat("a", 41) + `"}`, http.StatusBadRequest},
		{"rename not JSON", http.MethodPut, "/api/voices/v1", `{nope`, http.StatusBadRequest},
		{"rename unknown", http.MethodPut, "/api/voices/v9", `{"name":"Sam"}`, http.StatusNotFound},
		{"merge into itself", http.MethodPost, "/api/voices/v1/merge", `{"into":"v1"}`, http.StatusBadRequest},
		{"merge unknown", http.MethodPost, "/api/voices/v9/merge", `{"into":"v1"}`, http.StatusNotFound},
		{"merge into unknown", http.MethodPost, "/api/voices/v1/merge", `{"into":"v9"}`, http.StatusNotFound},
		{"merge not JSON", http.MethodPost, "/api/voices/v1/merge", `{nope`, http.StatusBadRequest},
		{"delete unknown", http.MethodDelete, "/api/voices/v9", "", http.StatusNotFound},
		{"clip of unknown voice", http.MethodGet, "/api/voices/v9/clips/" + clipID, "", http.StatusNotFound},
		{"unknown clip", http.MethodGet, "/api/voices/v1/clips/nope", "", http.StatusNotFound},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			status, raw := memoriesRequest(t, tc.method, app.URL+tc.path, tc.body)
			if status != tc.status {
				t.Errorf("status = %d %s, want %d", status, raw, tc.status)
			}
			var e struct {
				Error string `json:"error"`
			}
			if json.Unmarshal(raw, &e); strings.TrimSpace(e.Error) == "" {
				t.Errorf("body %s has no error message", raw)
			}
		})
	}
	if got := listVoices(t, app); len(got) != 1 || got[0].Name != "" || got[0].Heard != 1 {
		t.Errorf("rejected requests changed the voices: %+v", got)
	}
}

func TestARefusedNameIsExplainedAsASentence(t *testing.T) {
	openai := newFakeResponses(t, "ok")
	app, _, _ := voiceApp(t, openai)
	hear(t, app, ellieVoice)

	status, raw := memoriesRequest(t, http.MethodPut, app.URL+"/api/voices/v1", `{"name":""}`)

	var e struct {
		Error string `json:"error"`
	}
	json.Unmarshal(raw, &e)
	if status != http.StatusBadRequest || e.Error != "A voice's name must be between 1 and 40 characters." {
		t.Errorf("PUT = %d %q, want 400 with the store's sentence", status, e.Error)
	}
}

func TestVoicesNeverReachThePublicConfigAgentOrWebSocket(t *testing.T) {
	openai := newFakeResponses(t, "ok")
	app, _, dir := voiceApp(t, openai)
	clip := []byte("RIFF-a-private-household-clip")
	hearClip(t, app, ellieVoice, clip)
	renameVoice(t, app, "v1", "Ellienora")
	private := [][]byte{[]byte("Ellienora"), clip, []byte(base64.StdEncoding.EncodeToString(clip)), []byte("samples"), []byte("embedding")}
	exposes := func(where string, data []byte) {
		for _, p := range private {
			if bytes.Contains(data, p) {
				t.Errorf("%s exposes %q: %s", where, p, data)
			}
		}
	}

	for _, path := range []string{"/api/config", "/api/agent"} {
		status, raw := memoriesRequest(t, http.MethodGet, app.URL+path, "")
		if status != http.StatusOK {
			t.Fatalf("GET %s = %d", path, status)
		}
		exposes("GET "+path, raw)
	}
	conn, ctx := dialWS(t, app)
	hearClip(t, app, ellieVoice, clip)
	askAloud(t, app, "c1")
	if !strings.Contains(toldIn(t, openai, 0), "Ellienora") {
		t.Fatal("Ziggy wasn't told the speaker, so the frames prove nothing")
	}
	for {
		_, frame, err := conn.Read(ctx)
		if err != nil {
			t.Fatalf("read ws before the reply frame: %v", err)
		}
		exposes("a WebSocket frame", frame)
		if bytes.Contains(frame, []byte(`"talking"`)) {
			break
		}
	}
	info, err := os.Stat(filepath.Join(dir, "voices.json"))
	if err != nil {
		t.Fatalf("voices.json not saved beside config.json: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf("voices.json mode = %o, want 600", perm)
	}
}

func TestTheServerWontStartWithoutAVoiceStore(t *testing.T) {
	dir := t.TempDir()
	store, err := config.Open(filepath.Join(dir, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	sec, err := secrets.Open(filepath.Join(dir, "secrets.json"))
	if err != nil {
		t.Fatal(err)
	}
	mem, err := memories.Open(filepath.Join(dir, "memories.json"))
	if err != nil {
		t.Fatal(err)
	}

	if _, _, err := New(context.Background(), Options{Config: store, Secrets: sec, Memories: mem}); err == nil {
		t.Error("New err = nil, want it to refuse to start without voices")
	}
}

// A hearing the server fails to save is the server's fault, not voiceprint's,
// so it isn't answered as a bad request.
func TestAHearingThatCantBeSavedIsAServerError(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can write to a read-only directory")
	}
	app, _, dir := voiceApp(t, newFakeResponses(t, "Hi."))
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(dir, 0o700) })

	status, raw := memoriesRequest(t, http.MethodPost, app.URL+"/api/voices/heard", heardBody(ellieVoice, []byte("RIFF")))

	if status != http.StatusInternalServerError {
		t.Errorf("POST heard = %d %s, want 500", status, raw)
	}
}

// The failed hearing was this utterance's, so an earlier hearing mustn't be
// taken for it.
func TestAfterAHearingThatCantBeSavedZiggyCantTellWhoIsSpeaking(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can write to a read-only directory")
	}
	openai := newFakeResponses(t, "Hi.")
	app, _, dir := voiceApp(t, openai)
	hear(t, app, ellieVoice)
	renameVoice(t, app, "v1", "Ellie")
	hear(t, app, ellieVoice)
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(dir, 0o700) })
	if status, raw := memoriesRequest(t, http.MethodPost, app.URL+"/api/voices/heard", heardBody(ellieVoice, []byte("RIFF"))); status != http.StatusInternalServerError {
		t.Fatalf("POST heard = %d %s, want 500", status, raw)
	}
	os.Chmod(dir, 0o700)

	askAloud(t, app, "c1")

	told := toldIn(t, openai, 0)
	if strings.Contains(told, "Ellie") || !strings.Contains(told, cantTell) {
		t.Errorf("Ziggy is told:\n%s\nwant %q, since this utterance's hearing failed", told, cantTell)
	}
}

// A rejected hearing still marks an utterance, so an earlier hearing isn't
// mistaken for it.
func TestAfterARejectedHearingZiggyCantTellWhoIsSpeaking(t *testing.T) {
	openai := newFakeResponses(t, "Hi.")
	app, _, _ := voiceApp(t, openai)
	hear(t, app, ellieVoice)
	renameVoice(t, app, "v1", "Ellie")
	hear(t, app, ellieVoice)
	if status, raw := memoriesRequest(t, http.MethodPost, app.URL+"/api/voices/heard", heardBody(make([]float32, len(ellieVoice)), []byte("RIFF"))); status != http.StatusBadRequest {
		t.Fatalf("POST heard = %d %s, want 400", status, raw)
	}

	askAloud(t, app, "c1")

	told := toldIn(t, openai, 0)
	if strings.Contains(told, "Ellie") || !strings.Contains(told, cantTell) {
		t.Errorf("Ziggy is told:\n%s\nwant %q, since this utterance's hearing was rejected", told, cantTell)
	}
}

func TestAfterAGarbledHearingZiggyCantTellWhoIsSpeaking(t *testing.T) {
	openai := newFakeResponses(t, "Hi.")
	app, _, _ := voiceApp(t, openai)
	hear(t, app, ellieVoice)
	renameVoice(t, app, "v1", "Ellie")
	hear(t, app, ellieVoice)
	if status, raw := memoriesRequest(t, http.MethodPost, app.URL+"/api/voices/heard", "{not json"); status != http.StatusBadRequest {
		t.Fatalf("POST heard = %d %s, want 400", status, raw)
	}

	askAloud(t, app, "c1")

	told := toldIn(t, openai, 0)
	if strings.Contains(told, "Ellie") || !strings.Contains(told, cantTell) {
		t.Errorf("Ziggy is told:\n%s\nwant %q, since this utterance's hearing was garbled", told, cantTell)
	}
}
