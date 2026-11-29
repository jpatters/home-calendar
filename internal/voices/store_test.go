package voices_test

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jpatters/home-calendar/internal/voices"
)

const dim = 512

var t0 = time.Date(2026, 11, 1, 18, 0, 0, 0, time.UTC)

// sounds makes synthetic speaker embeddings. Random directions in 512
// dimensions are nearly orthogonal, so each new voice is clearly different
// from the others; toward gives an exact similarity to a chosen embedding.
type sounds struct {
	rng  *rand.Rand
	clip int
}

func newSounds(seed uint64) *sounds {
	return &sounds{rng: rand.New(rand.NewPCG(seed, 1))}
}

func (g *sounds) voice() []float32 {
	v := make([]float64, dim)
	for i := range v {
		v[i] = g.rng.NormFloat64()
	}
	return toFloat32(unit(v))
}

// toward returns a unit embedding whose cosine similarity to e is exactly c
// and which is orthogonal to everything in away beyond what e shares with it.
func (g *sounds) toward(e []float32, c float64, away ...[]float32) []float32 {
	var basis [][]float64
	for _, b := range append([][]float32{e}, away...) {
		v := toFloat64(b)
		for _, q := range basis {
			v = sub(v, q, dot(v, q))
		}
		// A vector already in the span (such as e repeated in away) adds
		// nothing, and normalising what's left would divide by about zero.
		if math.Sqrt(dot(v, v)) < 1e-6 {
			continue
		}
		basis = append(basis, unit(v))
	}
	w := make([]float64, dim)
	for i := range w {
		w[i] = g.rng.NormFloat64()
	}
	for _, q := range basis {
		w = sub(w, q, dot(w, q))
	}
	w = unit(w)
	out := make([]float64, dim)
	s := math.Sqrt(1 - c*c)
	for i := range out {
		out[i] = c*basis[0][i] + s*w[i]
	}
	return toFloat32(out)
}

// again is another hearing of the voice that sounded like e.
func (g *sounds) again(e []float32) []float32 { return g.toward(e, 0.92) }

func (g *sounds) wav() []byte {
	g.clip++
	return []byte(fmt.Sprintf("RIFF clip %d", g.clip))
}

func mix(a, b []float32) []float32 {
	out := make([]float64, len(a))
	for i := range out {
		out[i] = float64(a[i]) + float64(b[i])
	}
	return toFloat32(unit(out))
}

func dot(a, b []float64) float64 {
	var s float64
	for i := range a {
		s += a[i] * b[i]
	}
	return s
}

func sub(v, q []float64, k float64) []float64 {
	out := make([]float64, len(v))
	for i := range v {
		out[i] = v[i] - k*q[i]
	}
	return out
}

func unit(v []float64) []float64 {
	n := math.Sqrt(dot(v, v))
	out := make([]float64, len(v))
	for i := range v {
		out[i] = v[i] / n
	}
	return out
}

func toFloat32(v []float64) []float32 {
	out := make([]float32, len(v))
	for i := range v {
		out[i] = float32(v[i])
	}
	return out
}

func toFloat64(v []float32) []float64 {
	out := make([]float64, len(v))
	for i := range v {
		out[i] = float64(v[i])
	}
	return out
}

func open(t *testing.T, dir string) *voices.Store {
	t.Helper()
	s, err := voices.Open(filepath.Join(dir, "voices.json"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	return s
}

func identify(t *testing.T, s *voices.Store, h voices.Heard) voices.Result {
	t.Helper()
	if h.Seconds == 0 {
		h.Seconds = 2
	}
	if h.At.IsZero() {
		h.At = t0
	}
	r, err := s.Identify(h)
	if err != nil {
		t.Fatalf("Identify: %v", err)
	}
	return r
}

// hear is a confident two-second hearing at t0.
func hear(t *testing.T, s *voices.Store, g *sounds, e []float32) voices.Result {
	t.Helper()
	return identify(t, s, voices.Heard{Embedding: e, WAV: g.wav()})
}

func find(t *testing.T, s *voices.Store, id string) voices.Voice {
	t.Helper()
	for _, v := range s.List() {
		if v.ID == id {
			return v
		}
	}
	t.Fatalf("voice %s not listed in %+v", id, s.List())
	return voices.Voice{}
}

// filesHolding counts the files under dir whose contents include b.
func filesHolding(t *testing.T, dir string, b []byte) int {
	t.Helper()
	n := 0
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if bytes.Contains(raw, b) {
			n++
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk: %v", err)
	}
	return n
}

func countFiles(t *testing.T, dir string) int {
	t.Helper()
	n := 0
	filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			n++
		}
		return err
	})
	return n
}

func summary(vs []voices.Voice) string {
	var parts []string
	for _, v := range vs {
		parts = append(parts, fmt.Sprintf("%s %q heard %d clips %v first %s last %s", v.ID, v.Name, v.Heard, v.Clips, v.FirstHeard.Format(time.RFC3339), v.LastHeard.Format(time.RFC3339)))
	}
	return strings.Join(parts, "; ")
}

func TestPathForSitsBesideTheConfigFile(t *testing.T) {
	if got := voices.PathFor("/data/config.json"); got != "/data/voices.json" {
		t.Errorf("PathFor = %q, want /data/voices.json", got)
	}
}

func TestAMissingFileMeansNoVoices(t *testing.T) {
	got := open(t, t.TempDir()).List()
	if got == nil || len(got) != 0 {
		t.Errorf("List = %#v, want an empty list", got)
	}
}

func TestTheFirstHearingOfAVoiceStartsANewUnnamedVoice(t *testing.T) {
	g := newSounds(1)
	s := open(t, t.TempDir())

	r := identify(t, s, voices.Heard{Embedding: g.voice(), Seconds: 2.1, WAV: g.wav(), At: t0})

	if r.VoiceID == "" || r.Name != "" || r.Heard != 1 || r.Asked {
		t.Errorf("Result = %+v, want a new unnamed voice heard once", r)
	}
	v := find(t, s, r.VoiceID)
	if v.Name != "" || v.Heard != 1 || !v.FirstHeard.Equal(t0) || !v.LastHeard.Equal(t0) {
		t.Errorf("voice = %+v", v)
	}
}

func TestAVoiceHeardAgainIsRecognised(t *testing.T) {
	g := newSounds(2)
	s := open(t, t.TempDir())
	ellie := g.voice()
	first := hear(t, s, g, ellie)

	later := t0.Add(time.Hour)
	again := identify(t, s, voices.Heard{Embedding: g.again(ellie), WAV: g.wav(), At: later})

	if again.VoiceID != first.VoiceID || again.Heard != 2 {
		t.Errorf("second hearing = %+v, want %s heard twice", again, first.VoiceID)
	}
	v := find(t, s, first.VoiceID)
	if len(s.List()) != 1 || !v.FirstHeard.Equal(t0) || !v.LastHeard.Equal(later) {
		t.Errorf("voices = %s", summary(s.List()))
	}
}

func TestAClearlyDifferentVoiceBecomesASecondVoice(t *testing.T) {
	g := newSounds(3)
	s := open(t, t.TempDir())
	a := hear(t, s, g, g.voice())

	b := hear(t, s, g, g.voice())

	if b.VoiceID == "" || b.VoiceID == a.VoiceID || b.Heard != 1 {
		t.Errorf("second voice = %+v, first = %+v, want a new voice", b, a)
	}
	if len(s.List()) != 2 {
		t.Errorf("voices = %s, want two", summary(s.List()))
	}
}

func TestAHearingBetweenTheThresholdsIsUnknownAndChangesNothing(t *testing.T) {
	g := newSounds(4)
	dir := t.TempDir()
	s := open(t, dir)
	ellie := g.voice()
	first := hear(t, s, g, ellie)
	before := summary(s.List())
	files := countFiles(t, dir)

	between := g.toward(ellie, (voices.NewBelow+voices.MatchAt)/2)
	r := hear(t, s, g, between)

	if r.VoiceID != "" {
		t.Errorf("Result = %+v, want unknown", r)
	}
	if after := summary(s.List()); after != before {
		t.Errorf("voices changed from %s to %s", before, after)
	}
	if n := countFiles(t, dir); n != files {
		t.Errorf("files = %d, want %d", n, files)
	}
	// Had the in-between hearing been learned, this hearing, close to it but
	// not to the original, would match.
	nearBetween := g.toward(between, 0.9, ellie)
	if r := hear(t, s, g, nearBetween); r.VoiceID == first.VoiceID {
		t.Errorf("a hearing like the unknown one matched %s; the unknown hearing was learned", first.VoiceID)
	}
	if r := hear(t, s, g, g.again(ellie)); r.VoiceID != first.VoiceID {
		t.Errorf("a clear hearing = %+v, want %s", r, first.VoiceID)
	}
}

func TestAHearingTooCloseToTwoVoicesIsUnknown(t *testing.T) {
	g := newSounds(5)
	s := open(t, t.TempDir())
	ellie := g.voice()
	sister := g.toward(ellie, voices.NewBelow-0.05)
	a := hear(t, s, g, ellie)
	b := hear(t, s, g, sister)
	if a.VoiceID == "" || b.VoiceID == "" || a.VoiceID == b.VoiceID {
		t.Fatalf("setup: sisters = %+v, %+v, want two voices", a, b)
	}
	before := summary(s.List())

	r := hear(t, s, g, mix(ellie, sister))

	if r.VoiceID != "" {
		t.Errorf("Result = %+v, want unknown", r)
	}
	if after := summary(s.List()); after != before {
		t.Errorf("voices changed from %s to %s", before, after)
	}
}

func TestAClipShorterThanMinSecondsIsUnknownAndTeachesNothing(t *testing.T) {
	g := newSounds(6)
	dir := t.TempDir()
	s := open(t, dir)
	short := voices.MinSeconds - 0.1

	if r := identify(t, s, voices.Heard{Embedding: g.voice(), Seconds: short, WAV: g.wav()}); r.VoiceID != "" {
		t.Errorf("short new voice = %+v, want unknown", r)
	}
	if got := s.List(); len(got) != 0 {
		t.Errorf("voices = %s, want none", summary(got))
	}
	if n := countFiles(t, dir); n != 0 {
		t.Errorf("files = %d, want none", n)
	}

	ellie := g.voice()
	first := hear(t, s, g, ellie)
	before := summary(s.List())
	if r := identify(t, s, voices.Heard{Embedding: ellie, Seconds: short, WAV: g.wav()}); r.VoiceID != "" {
		t.Errorf("short known voice = %+v, want unknown", r)
	}
	if after := summary(s.List()); after != before {
		t.Errorf("voices changed from %s to %s", before, after)
	}
	if r := identify(t, s, voices.Heard{Embedding: ellie, Seconds: voices.MinSeconds, WAV: g.wav()}); r.VoiceID != first.VoiceID {
		t.Errorf("hearing of exactly MinSeconds = %+v, want %s", r, first.VoiceID)
	}
}

func TestAHearingShorterThanLearnSecondsUnlikeEveryVoiceStartsNoVoice(t *testing.T) {
	g := newSounds(32)
	dir := t.TempDir()
	s := open(t, dir)
	hear(t, s, g, g.voice())
	before := summary(s.List())
	files := countFiles(t, dir)

	r := identify(t, s, voices.Heard{Embedding: g.voice(), Seconds: voices.LearnSeconds - 0.1, WAV: g.wav()})

	if r.VoiceID != "" {
		t.Errorf("Result = %+v, want unknown", r)
	}
	if after := summary(s.List()); after != before {
		t.Errorf("voices changed from %s to %s", before, after)
	}
	if n := countFiles(t, dir); n != files {
		t.Errorf("files = %d, want %d", n, files)
	}
}

func TestAVoiceThatDriftsGraduallyIsStillRecognised(t *testing.T) {
	g := newSounds(7)
	s := open(t, t.TempDir())
	start := g.voice()
	first := hear(t, s, g, start)

	e, seen := start, [][]float32{start}
	for i := range 30 {
		e = g.toward(e, 0.85, seen...)
		seen = append(seen, e)
		r := identify(t, s, voices.Heard{Embedding: e, Seconds: voices.LearnSeconds, WAV: g.wav()})
		if r.VoiceID != first.VoiceID {
			t.Fatalf("hearing %d = %+v, want %s", i+1, r, first.VoiceID)
		}
	}

	if r := find(t, s, first.VoiceID); r.Heard != 31 || len(s.List()) != 1 {
		t.Errorf("voices = %s, want one voice heard 31 times", summary(s.List()))
	}
}

func TestMatchesShorterThanLearnSecondsDoNotTeachTheVoice(t *testing.T) {
	g := newSounds(8)
	s := open(t, t.TempDir())
	start := g.voice()
	first := hear(t, s, g, start)
	// Each step is a clear match for the one before, but two steps land
	// between the thresholds.
	step := math.Sqrt((voices.NewBelow + voices.MatchAt) / 2)
	step1 := g.toward(start, step)
	step2 := g.toward(step1, step, start)

	r := identify(t, s, voices.Heard{Embedding: step1, Seconds: voices.LearnSeconds - 0.1, WAV: g.wav()})
	if r.VoiceID != first.VoiceID || r.Heard != 2 {
		t.Fatalf("short match = %+v, want %s heard twice", r, first.VoiceID)
	}

	if r := hear(t, s, g, step2); r.VoiceID != "" {
		t.Errorf("hearing beyond the short match = %+v, want unknown because the short match taught nothing", r)
	}
}

func TestAVoiceForgetsHowItSoundedLongAgo(t *testing.T) {
	g := newSounds(9)
	s := open(t, t.TempDir())
	start := g.voice()
	first := hear(t, s, g, start)

	e, seen := start, [][]float32{start}
	for range voices.MaxSamples + 20 {
		e = g.toward(e, 0.85, seen...)
		seen = append(seen, e)
		if r := hear(t, s, g, e); r.VoiceID != first.VoiceID {
			t.Fatalf("drifting hearing = %+v, want %s", r, first.VoiceID)
		}
	}

	if r := hear(t, s, g, start); r.VoiceID == first.VoiceID {
		t.Errorf("the original sound still matched %s after %d newer hearings", first.VoiceID, voices.MaxSamples+20)
	}
}

func TestEachVoiceKeepsTheClipsOfItsLatestHearings(t *testing.T) {
	g := newSounds(10)
	dir := t.TempDir()
	s := open(t, dir)
	ellie := g.voice()
	var wavs [][]byte
	var id string
	var clipIDs []string
	for i := range voices.MaxClips + 2 {
		wav := g.wav()
		wavs = append(wavs, wav)
		r := identify(t, s, voices.Heard{Embedding: g.again(ellie), WAV: wav, At: t0.Add(time.Duration(i) * time.Minute)})
		id = r.VoiceID
		clips := find(t, s, id).Clips
		clipIDs = append(clipIDs, clips[len(clips)-1])
	}

	v := find(t, s, id)
	if len(v.Clips) != voices.MaxClips {
		t.Fatalf("clips = %v, want %d", v.Clips, voices.MaxClips)
	}
	for i, clipID := range clipIDs {
		got, err := s.Clip(id, clipID)
		if i < 2 {
			if !errors.Is(err, voices.ErrNotFound) {
				t.Errorf("Clip of dropped hearing %d err = %v, want ErrNotFound", i, err)
			}
			if n := filesHolding(t, dir, wavs[i]); n != 0 {
				t.Errorf("dropped hearing %d's audio is still in %d files", i, n)
			}
			continue
		}
		if err != nil || !bytes.Equal(got, wavs[i]) {
			t.Errorf("Clip of hearing %d = %q, %v, want %q", i, got, err, wavs[i])
		}
	}
	if strings.Join(v.Clips, ",") != strings.Join(clipIDs[2:], ",") {
		t.Errorf("clips = %v, want oldest first %v", v.Clips, clipIDs[2:])
	}
}

func TestUnknownHearingsKeepNoClip(t *testing.T) {
	g := newSounds(11)
	dir := t.TempDir()
	s := open(t, dir)
	ellie := g.voice()
	hear(t, s, g, ellie)
	wav := g.wav()

	r := identify(t, s, voices.Heard{Embedding: g.toward(ellie, (voices.NewBelow+voices.MatchAt)/2), WAV: wav})

	if r.VoiceID != "" {
		t.Fatalf("Result = %+v, want unknown", r)
	}
	if n := filesHolding(t, dir, wav); n != 0 {
		t.Errorf("the unknown hearing's audio is in %d files", n)
	}
}

func TestRenameNamesAVoice(t *testing.T) {
	g := newSounds(12)
	s := open(t, t.TempDir())
	ellie := g.voice()
	r := hear(t, s, g, ellie)

	v, err := s.Rename(r.VoiceID, "Ellie")
	if err != nil {
		t.Fatalf("Rename: %v", err)
	}

	if v.ID != r.VoiceID || v.Name != "Ellie" || v.Heard != 1 {
		t.Errorf("Rename returned %+v", v)
	}
	if got := hear(t, s, g, g.again(ellie)); got.Name != "Ellie" || got.VoiceID != r.VoiceID {
		t.Errorf("next hearing = %+v, want Ellie", got)
	}
	if v, err := s.Rename(r.VoiceID, "Eleanor"); err != nil || v.Name != "Eleanor" {
		t.Errorf("renaming again = %+v, %v, want Eleanor", v, err)
	}
}

func TestRenamingToAnotherVoicesNameMergesIntoIt(t *testing.T) {
	g := newSounds(13)
	dir := t.TempDir()
	s := open(t, dir)
	morning, evening := g.voice(), g.voice()
	a := hear(t, s, g, morning)
	hear(t, s, g, g.again(morning))
	b := hear(t, s, g, evening)
	if _, err := s.Rename(a.VoiceID, "Ellie"); err != nil {
		t.Fatalf("Rename: %v", err)
	}
	clips := append(append([]string{}, find(t, s, a.VoiceID).Clips...), find(t, s, b.VoiceID).Clips...)

	v, err := s.Rename(b.VoiceID, "  ellie ")
	if err != nil {
		t.Fatalf("Rename to an existing name: %v", err)
	}

	if v.ID != a.VoiceID || v.Name != "Ellie" || v.Heard != 3 {
		t.Errorf("Rename returned %+v, want %s Ellie heard 3 times", v, a.VoiceID)
	}
	list := s.List()
	if len(list) != 1 || list[0].ID != a.VoiceID || len(list[0].Clips) != 3 {
		t.Fatalf("voices = %s, want only %s with all 3 clips", summary(list), a.VoiceID)
	}
	for _, c := range clips {
		if _, err := s.Clip(a.VoiceID, c); err != nil {
			t.Errorf("Clip(%s, %s): %v", a.VoiceID, c, err)
		}
	}
	for _, e := range [][]float32{morning, evening} {
		if r := hear(t, s, g, g.again(e)); r.VoiceID != a.VoiceID || r.Name != "Ellie" {
			t.Errorf("later hearing = %+v, want Ellie (%s)", r, a.VoiceID)
		}
	}
	if _, err := s.Rename(b.VoiceID, "Other"); !errors.Is(err, voices.ErrNotFound) {
		t.Errorf("Rename of merged-away voice err = %v, want ErrNotFound", err)
	}
}

func TestNameUnnamedNamesOnlyAnUnnamedVoice(t *testing.T) {
	g := newSounds(14)
	s := open(t, t.TempDir())
	r := hear(t, s, g, g.voice())

	v, err := s.NameUnnamed(r.VoiceID, "Ellie")
	if err != nil || v.Name != "Ellie" || v.ID != r.VoiceID {
		t.Fatalf("NameUnnamed = %+v, %v, want Ellie", v, err)
	}

	if _, err := s.NameUnnamed(r.VoiceID, "Emma"); !errors.Is(err, voices.ErrAlreadyNamed) {
		t.Errorf("naming a named voice err = %v, want ErrAlreadyNamed", err)
	}
	if got := find(t, s, r.VoiceID).Name; got != "Ellie" {
		t.Errorf("name = %q, want it left as Ellie", got)
	}
}

func TestNameUnnamedWontGiveAVoiceAnotherVoicesName(t *testing.T) {
	g := newSounds(15)
	s := open(t, t.TempDir())
	ellie := g.voice()
	a := hear(t, s, g, ellie)
	s.Rename(a.VoiceID, "Ellie")
	b := hear(t, s, g, g.voice())
	before := summary(s.List())

	_, err := s.NameUnnamed(b.VoiceID, " ELLIE  ")

	if !errors.Is(err, voices.ErrNameTaken) {
		t.Errorf("NameUnnamed err = %v, want ErrNameTaken", err)
	}
	if after := summary(s.List()); after != before {
		t.Errorf("voices changed from %s to %s", before, after)
	}
}

func TestInvalidNamesAreRejected(t *testing.T) {
	g := newSounds(16)
	s := open(t, t.TempDir())
	r := hear(t, s, g, g.voice())
	named := hear(t, s, g, g.voice())
	s.Rename(named.VoiceID, "Kept")

	for _, name := range []string{"", "   ", strings.Repeat("é", 41)} {
		if _, err := s.Rename(named.VoiceID, name); !errors.Is(err, voices.ErrInvalid) {
			t.Errorf("Rename(%q) err = %v, want ErrInvalid", name, err)
		}
		if _, err := s.NameUnnamed(r.VoiceID, name); !errors.Is(err, voices.ErrInvalid) {
			t.Errorf("NameUnnamed(%q) err = %v, want ErrInvalid", name, err)
		}
	}
	if find(t, s, named.VoiceID).Name != "Kept" || find(t, s, r.VoiceID).Name != "" {
		t.Errorf("voices = %s, want names unchanged", summary(s.List()))
	}
	if _, err := s.Rename(r.VoiceID, strings.Repeat("é", 40)); err != nil {
		t.Errorf("Rename to 40 characters: %v", err)
	}
}

// Names go into the line Ziggy is given about who is speaking, so they must
// not be able to break it.
func TestNamesAreTrimmedAndTheirWhitespaceCollapsed(t *testing.T) {
	g := newSounds(17)
	s := open(t, t.TempDir())
	r := hear(t, s, g, g.voice())

	v, err := s.Rename(r.VoiceID, "  Mary\n  Ellen\t")

	if err != nil || v.Name != "Mary Ellen" {
		t.Errorf("Rename = %+v, %v, want \"Mary Ellen\"", v, err)
	}
}

func TestUnknownIDsAreNotFound(t *testing.T) {
	g := newSounds(18)
	s := open(t, t.TempDir())
	r := hear(t, s, g, g.voice())
	clip := find(t, s, r.VoiceID).Clips[0]

	if _, err := s.Rename("v99", "Ellie"); !errors.Is(err, voices.ErrNotFound) {
		t.Errorf("Rename err = %v", err)
	}
	if _, err := s.NameUnnamed("v99", "Ellie"); !errors.Is(err, voices.ErrNotFound) {
		t.Errorf("NameUnnamed err = %v", err)
	}
	if err := s.Merge("v99", r.VoiceID); !errors.Is(err, voices.ErrNotFound) {
		t.Errorf("Merge from unknown err = %v", err)
	}
	if err := s.Merge(r.VoiceID, "v99"); !errors.Is(err, voices.ErrNotFound) {
		t.Errorf("Merge into unknown err = %v", err)
	}
	if err := s.Delete("v99"); !errors.Is(err, voices.ErrNotFound) {
		t.Errorf("Delete err = %v", err)
	}
	if err := s.MarkAsked("v99"); !errors.Is(err, voices.ErrNotFound) {
		t.Errorf("MarkAsked err = %v", err)
	}
	if _, err := s.Clip("v99", clip); !errors.Is(err, voices.ErrNotFound) {
		t.Errorf("Clip of unknown voice err = %v", err)
	}
	for _, c := range []string{"nope", "../voices.json", ""} {
		if _, err := s.Clip(r.VoiceID, c); !errors.Is(err, voices.ErrNotFound) {
			t.Errorf("Clip(%q) err = %v", c, err)
		}
	}
	if len(s.List()) != 1 {
		t.Errorf("voices = %s, want the one voice untouched", summary(s.List()))
	}
}

func TestAVoiceCannotBeMergedIntoItself(t *testing.T) {
	g := newSounds(19)
	s := open(t, t.TempDir())
	r := hear(t, s, g, g.voice())
	before := summary(s.List())

	if err := s.Merge(r.VoiceID, r.VoiceID); !errors.Is(err, voices.ErrSameVoice) {
		t.Errorf("Merge into itself err = %v, want ErrSameVoice", err)
	}
	if after := summary(s.List()); after != before {
		t.Errorf("voices changed from %s to %s", before, after)
	}
}

func TestMergeCombinesTwoVoicesAndTheUnnamedOneTakesTheName(t *testing.T) {
	g := newSounds(20)
	s := open(t, t.TempDir())
	near, far := g.voice(), g.voice()
	into := identify(t, s, voices.Heard{Embedding: near, WAV: g.wav(), At: t0.Add(time.Hour)})
	from := identify(t, s, voices.Heard{Embedding: far, WAV: g.wav(), At: t0})
	identify(t, s, voices.Heard{Embedding: g.again(far), WAV: g.wav(), At: t0.Add(2 * time.Hour)})
	s.Rename(from.VoiceID, "Emma")

	if err := s.Merge(from.VoiceID, into.VoiceID); err != nil {
		t.Fatalf("Merge: %v", err)
	}

	list := s.List()
	if len(list) != 1 {
		t.Fatalf("voices = %s, want one", summary(list))
	}
	v := list[0]
	if v.ID != into.VoiceID || v.Name != "Emma" || v.Heard != 3 || len(v.Clips) != 3 ||
		!v.FirstHeard.Equal(t0) || !v.LastHeard.Equal(t0.Add(2*time.Hour)) {
		t.Errorf("merged voice = %s", summary(list))
	}
	if r := hear(t, s, g, g.again(far)); r.VoiceID != into.VoiceID {
		t.Errorf("hearing the merged-away voice = %+v, want %s", r, into.VoiceID)
	}
}

func TestMergeKeepsTheTargetsName(t *testing.T) {
	g := newSounds(21)
	s := open(t, t.TempDir())
	into := hear(t, s, g, g.voice())
	from := hear(t, s, g, g.voice())
	s.Rename(into.VoiceID, "Ellie")
	s.Rename(from.VoiceID, "Ellie's cold")

	if err := s.Merge(from.VoiceID, into.VoiceID); err != nil {
		t.Fatalf("Merge: %v", err)
	}

	if got := find(t, s, into.VoiceID).Name; got != "Ellie" {
		t.Errorf("name = %q, want Ellie", got)
	}
}

func TestMergingKeepsTheClipsAndSoundOfTheMoreRecentlyHeardVoice(t *testing.T) {
	g := newSounds(31)
	s := open(t, t.TempDir())
	old, current := g.voice(), g.voice()
	var from, into string
	for i := range voices.MaxSamples {
		from = identify(t, s, voices.Heard{Embedding: g.again(old), WAV: g.wav(), At: t0.Add(time.Duration(i) * time.Minute)}).VoiceID
	}
	for i := range voices.MaxSamples {
		into = identify(t, s, voices.Heard{Embedding: g.again(current), WAV: g.wav(), At: t0.Add(time.Hour + time.Duration(i)*time.Minute)}).VoiceID
	}
	want := find(t, s, into).Clips

	if err := s.Merge(from, into); err != nil {
		t.Fatalf("Merge: %v", err)
	}

	if got := find(t, s, into).Clips; strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("clips = %v, want the more recent voice's %v", got, want)
	}
	if r := hear(t, s, g, g.again(current)); r.VoiceID != into {
		t.Errorf("hearing the more recent voice = %+v, want %s", r, into)
	}
}

func TestDeleteRemovesTheVoiceAndItsClips(t *testing.T) {
	g := newSounds(22)
	dir := t.TempDir()
	s := open(t, dir)
	keep := hear(t, s, g, g.voice())
	gone := g.voice()
	wav := g.wav()
	r := identify(t, s, voices.Heard{Embedding: gone, WAV: wav})
	clip := find(t, s, r.VoiceID).Clips[0]

	if err := s.Delete(r.VoiceID); err != nil {
		t.Fatalf("Delete: %v", err)
	}

	if list := open(t, dir).List(); len(list) != 1 || list[0].ID != keep.VoiceID {
		t.Errorf("voices after reopen = %s, want only %s", summary(list), keep.VoiceID)
	}
	if _, err := s.Clip(r.VoiceID, clip); !errors.Is(err, voices.ErrNotFound) {
		t.Errorf("Clip of deleted voice err = %v, want ErrNotFound", err)
	}
	if n := filesHolding(t, dir, wav); n != 0 {
		t.Errorf("the deleted voice's audio is still in %d files", n)
	}
}

func TestMarkAskedShowsInLaterResults(t *testing.T) {
	g := newSounds(23)
	dir := t.TempDir()
	s := open(t, dir)
	ellie := g.voice()
	r := hear(t, s, g, ellie)
	if r.Asked {
		t.Fatalf("a new voice is already Asked: %+v", r)
	}

	if err := s.MarkAsked(r.VoiceID); err != nil {
		t.Fatalf("MarkAsked: %v", err)
	}

	if got := hear(t, s, g, g.again(ellie)); !got.Asked {
		t.Errorf("Result after MarkAsked = %+v, want Asked", got)
	}
	if got := hear(t, open(t, dir), g, g.again(ellie)); !got.Asked {
		t.Errorf("Result after reopening = %+v, want Asked", got)
	}
}

func TestAnUnnamedVoiceHeardOnlyOnceIsForgottenAfterPruneAfter(t *testing.T) {
	g := newSounds(24)
	dir := t.TempDir()
	s := open(t, dir)
	passing, twice, named := g.voice(), g.voice(), g.voice()
	passingWAV := g.wav()
	once := identify(t, s, voices.Heard{Embedding: passing, WAV: passingWAV, At: t0})
	two := identify(t, s, voices.Heard{Embedding: twice, WAV: g.wav(), At: t0})
	identify(t, s, voices.Heard{Embedding: g.again(twice), WAV: g.wav(), At: t0})
	n := identify(t, s, voices.Heard{Embedding: named, WAV: g.wav(), At: t0})
	s.Rename(n.VoiceID, "Ellie")

	identify(t, s, voices.Heard{Embedding: g.voice(), WAV: g.wav(), At: t0.Add(voices.PruneAfter - time.Minute)})
	find(t, s, once.VoiceID)

	identify(t, s, voices.Heard{Embedding: g.voice(), WAV: g.wav(), At: t0.Add(voices.PruneAfter + time.Minute)})

	for _, v := range s.List() {
		if v.ID == once.VoiceID {
			t.Errorf("voice heard once %s is still listed: %s", once.VoiceID, summary(s.List()))
		}
	}
	find(t, s, two.VoiceID)
	find(t, s, n.VoiceID)
	if n := filesHolding(t, dir, passingWAV); n != 0 {
		t.Errorf("the forgotten voice's audio is still in %d files", n)
	}
	for _, v := range open(t, dir).List() {
		if v.ID == once.VoiceID {
			t.Errorf("forgotten voice %s came back after reopening", once.VoiceID)
		}
	}
}

func TestVoiceIDsCountUpAndAreNeverReused(t *testing.T) {
	g := newSounds(25)
	dir := t.TempDir()
	s := open(t, dir)
	var ids []string
	ids = append(ids, hear(t, s, g, g.voice()).VoiceID)
	second := hear(t, s, g, g.voice()).VoiceID
	ids = append(ids, second)
	if err := s.Delete(second); err != nil {
		t.Fatal(err)
	}
	third := hear(t, s, g, g.voice()).VoiceID
	ids = append(ids, third)
	if err := s.Delete(third); err != nil {
		t.Fatal(err)
	}
	ids = append(ids, hear(t, open(t, dir), g, g.voice()).VoiceID)

	if got := strings.Join(ids, ","); got != "v1,v2,v3,v4" {
		t.Errorf("ids = %s, want v1,v2,v3,v4", got)
	}
}

func TestVoicesSurviveReopening(t *testing.T) {
	g := newSounds(26)
	dir := t.TempDir()
	s := open(t, dir)
	ellie, emma := g.voice(), g.voice()
	wav := g.wav()
	a := identify(t, s, voices.Heard{Embedding: ellie, WAV: wav, At: t0})
	identify(t, s, voices.Heard{Embedding: emma, WAV: g.wav(), At: t0.Add(time.Hour)})
	s.Rename(a.VoiceID, "Ellie")
	before := summary(s.List())

	re := open(t, dir)

	if after := summary(re.List()); after != before {
		t.Errorf("after reopen = %s, want %s", after, before)
	}
	got, err := re.Clip(a.VoiceID, find(t, re, a.VoiceID).Clips[0])
	if err != nil || !bytes.Equal(got, wav) {
		t.Errorf("Clip after reopen = %q, %v, want %q", got, err, wav)
	}
	if r := hear(t, re, g, g.again(ellie)); r.VoiceID != a.VoiceID || r.Name != "Ellie" || r.Heard != 2 {
		t.Errorf("hearing after reopen = %+v, want Ellie heard twice", r)
	}
}

func TestReopeningDeletesClipsNoVoiceRefersTo(t *testing.T) {
	g := newSounds(33)
	dir := t.TempDir()
	s := open(t, dir)
	wav := g.wav()
	r := identify(t, s, voices.Heard{Embedding: g.voice(), WAV: wav})
	stray := []byte("RIFF stray clip from a crash")
	if err := os.WriteFile(filepath.Join(dir, "voices", "0f5d3c1e-stray.wav"), stray, 0o600); err != nil {
		t.Fatal(err)
	}

	re := open(t, dir)

	if n := filesHolding(t, dir, stray); n != 0 {
		t.Errorf("the stray clip is still in %d files", n)
	}
	got, err := re.Clip(r.VoiceID, find(t, re, r.VoiceID).Clips[0])
	if err != nil || !bytes.Equal(got, wav) {
		t.Errorf("Clip after reopen = %q, %v, want %q", got, err, wav)
	}
}

func TestSavingKeepsVoiceDataOwnerOnlyAndLeavesNoTempFiles(t *testing.T) {
	g := newSounds(27)
	dir := t.TempDir()
	s := open(t, dir)
	ellie := g.voice()
	r := hear(t, s, g, ellie)
	hear(t, s, g, g.again(ellie))
	s.Rename(r.VoiceID, "Ellie")

	info, err := os.Stat(filepath.Join(dir, "voices.json"))
	if err != nil {
		t.Fatalf("stat voices.json: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf("voices.json mode = %o, want 600", perm)
	}
	clips := 0
	filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || path == dir {
			return err
		}
		info, _ := d.Info()
		switch {
		case d.IsDir():
			if info.Mode().Perm()&0o077 != 0 {
				t.Errorf("%s mode = %o, want owner-only", path, info.Mode().Perm())
			}
		case path == filepath.Join(dir, "voices.json"):
		case strings.HasSuffix(path, ".wav"):
			clips++
			if perm := info.Mode().Perm(); perm != 0o600 {
				t.Errorf("%s mode = %o, want 600", path, perm)
			}
		default:
			t.Errorf("leftover file %s", path)
		}
		return nil
	})
	if clips != 2 {
		t.Errorf("clip files = %d, want 2", clips)
	}
}

func TestACorruptFileFailsToOpenAndIsLeftAlone(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "voices.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := voices.Open(path); err == nil {
		t.Fatal("Open err = nil, want the corrupt file reported")
	}
	if raw, _ := os.ReadFile(path); string(raw) != "{not json" {
		t.Errorf("corrupt file was rewritten to %q", raw)
	}
}

func TestAFailedSaveLeavesTheVoicesUnchanged(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can write to a read-only directory")
	}
	g := newSounds(28)
	dir := t.TempDir()
	s := open(t, dir)
	ellie := g.voice()
	r := hear(t, s, g, ellie)
	before := summary(s.List())
	files := countFiles(t, dir)
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(dir, 0o700) })

	_, newErr := s.Identify(voices.Heard{Embedding: g.voice(), Seconds: 2, WAV: g.wav(), At: t0})
	_, matchErr := s.Identify(voices.Heard{Embedding: g.again(ellie), Seconds: 2, WAV: g.wav(), At: t0})
	_, renameErr := s.Rename(r.VoiceID, "Ellie")
	askErr := s.MarkAsked(r.VoiceID)
	delErr := s.Delete(r.VoiceID)

	for name, err := range map[string]error{"new voice": newErr, "match": matchErr, "Rename": renameErr, "MarkAsked": askErr, "Delete": delErr} {
		if err == nil {
			t.Errorf("%s err = nil, want a failure when the file can't be written", name)
		}
	}
	if after := summary(s.List()); after != before {
		t.Errorf("voices after failed saves = %s, want %s", after, before)
	}
	if n := countFiles(t, dir); n != files {
		t.Errorf("files = %d, want %d", n, files)
	}
	os.Chmod(dir, 0o700)
	if got := hear(t, s, g, g.again(ellie)); got.Asked {
		t.Errorf("a failed MarkAsked took effect: %+v", got)
	}
}

func TestListIsMostRecentlyHeardFirst(t *testing.T) {
	g := newSounds(29)
	s := open(t, t.TempDir())
	a, b, c := g.voice(), g.voice(), g.voice()
	va := identify(t, s, voices.Heard{Embedding: a, WAV: g.wav(), At: t0})
	vb := identify(t, s, voices.Heard{Embedding: b, WAV: g.wav(), At: t0.Add(time.Hour)})
	vc := identify(t, s, voices.Heard{Embedding: c, WAV: g.wav(), At: t0.Add(2 * time.Hour)})
	identify(t, s, voices.Heard{Embedding: g.again(a), WAV: g.wav(), At: t0.Add(3 * time.Hour)})

	var ids []string
	for _, v := range s.List() {
		ids = append(ids, v.ID)
	}

	if want := va.VoiceID + "," + vc.VoiceID + "," + vb.VoiceID; strings.Join(ids, ",") != want {
		t.Errorf("order = %v, want %s", ids, want)
	}
}

func TestAnEmptyOrDifferentlySizedEmbeddingIsRejected(t *testing.T) {
	g := newSounds(30)
	s := open(t, t.TempDir())
	hear(t, s, g, g.voice())
	before := summary(s.List())

	for name, e := range map[string][]float32{
		"empty":      nil,
		"all zeros":  make([]float32, dim),
		"wrong size": make([]float32, dim/2),
		"not finite": append(make([]float32, dim-1), float32(math.NaN())),
	} {
		if name == "wrong size" {
			e[0] = 1
		}
		if _, err := s.Identify(voices.Heard{Embedding: e, Seconds: 2, WAV: g.wav(), At: t0}); !errors.Is(err, voices.ErrBadEmbedding) {
			t.Errorf("Identify(%s) err = %v, want ErrBadEmbedding", name, err)
		}
	}
	if after := summary(s.List()); after != before {
		t.Errorf("voices changed from %s to %s", before, after)
	}
}
