// Package voices learns the household's voices from ordinary use, with no
// enrollment, and tells Ziggy who is speaking. Voices, their names and their
// speaker embeddings live in a private file beside the config; the latest
// clips of each voice live in a private directory beside it.
package voices

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

const (
	// MatchAt is the similarity at or above which the best voice is a
	// match, provided it beats the second-best voice by at least Margin.
	// With CAM++, clips of the same speaker scored 0.53–0.80 against each
	// other and different speakers −0.10–0.43.
	MatchAt = 0.50
	Margin  = 0.08
	// NewBelow is the similarity below which a hearing starts a new voice.
	NewBelow = 0.30
	// MinSeconds is the shortest clip that can be identified; shorter
	// clips are always unknown and teach nothing.
	MinSeconds = 1.0
	// LearnSeconds is the shortest match that adds to what a voice sounds
	// like.
	LearnSeconds = 1.5
	// MaxSamples is how many embeddings each voice keeps (oldest dropped).
	MaxSamples = 20
	// MaxClips is how many clips each voice keeps (oldest deleted).
	MaxClips = 5
	// PruneAfter is how long an unnamed voice heard only once is kept.
	PruneAfter = 30 * 24 * time.Hour

	maxNameLen = 40
)

// The errors read as sentences because Ziggy relays them.
var (
	ErrNotFound     = errors.New("that voice doesn't exist")
	ErrInvalid      = fmt.Errorf("a voice's name must be between 1 and %d characters", maxNameLen)
	ErrAlreadyNamed = errors.New("that voice already has a name")
	ErrNotNamed     = errors.New("a voice needs a name before it can have calendars")
	ErrSameVoice    = errors.New("a voice can't be merged into itself")
	ErrNameTaken    = errors.New("someone else already has that name; a grown-up can merge the two voices in the calendar's settings")
	ErrBadEmbedding = errors.New("an embedding must be a non-zero vector of finite numbers, the same size as the voices'")
)

// Voice is one voice as the household sees it; what it sounds like stays
// inside the store.
type Voice struct {
	ID         string    `json:"id"`
	Name       string    `json:"name"`
	Heard      int       `json:"heard"`
	FirstHeard time.Time `json:"firstHeard"`
	LastHeard  time.Time `json:"lastHeard"`
	// Clips are the ids of the voice's kept clips, oldest first. After a
	// merge, the less recently heard voice's clips come first.
	Clips []string `json:"clips"`
	// Calendars are the ids of the configured calendars that are this
	// voice's person's, in the order they were chosen. Only a named voice
	// has any. An id may name a calendar that is no longer configured.
	Calendars []string `json:"calendars"`
}

// public copies v so that callers can't change the store's data; its lists
// are never nil.
func (v Voice) public() Voice {
	v.Clips = append([]string{}, v.Clips...)
	v.Calendars = append([]string{}, v.Calendars...)
	return v
}

// Heard is one utterance: its speaker embedding, length and audio.
type Heard struct {
	Embedding []float32
	Seconds   float64
	WAV       []byte
	// At is when it was heard; zero means now.
	At time.Time
}

// Result is who a hearing was. VoiceID is "" when the speaker is unknown.
type Result struct {
	VoiceID string
	Name    string
	Heard   int
	// Asked is set once Ziggy has been prompted to ask this voice's name.
	Asked bool
}

type voice struct {
	Voice
	Asked   bool        `json:"asked"`
	Samples [][]float32 `json:"samples"`
}

type fileData struct {
	// LastID is the number of the last voice id handed out, so ids are
	// never reused.
	LastID int     `json:"lastId"`
	Voices []voice `json:"voices"`
}

func (d fileData) clone() fileData {
	out := fileData{LastID: d.LastID, Voices: make([]voice, len(d.Voices))}
	for i, v := range d.Voices {
		v.Clips = slices.Clone(v.Clips)
		v.Calendars = slices.Clone(v.Calendars)
		v.Samples = slices.Clone(v.Samples)
		out.Voices[i] = v
	}
	return out
}

func (d fileData) index(id string) int {
	return slices.IndexFunc(d.Voices, func(v voice) bool { return v.ID == id })
}

func (d fileData) clips() map[string]bool {
	out := map[string]bool{}
	for _, v := range d.Voices {
		for _, c := range v.Clips {
			out[c] = true
		}
	}
	return out
}

// Store holds the voices, saved after every change.
type Store struct {
	path  string
	clips string
	mu    sync.Mutex
	data  fileData
}

// PathFor returns the voices file path for a config file path: voices.json
// in the same directory. Clips are kept in a "voices" directory beside it.
func PathFor(configPath string) string {
	return filepath.Join(filepath.Dir(configPath), "voices.json")
}

// Open reads the voices at path. A missing file means none yet; a file that
// can't be read or parsed is an error and is left untouched, so voices are
// never silently lost. Clips no voice refers to, left by a crash between
// writing a clip and saving, are deleted.
func Open(path string) (*Store, error) {
	s := &Store{path: path, clips: filepath.Join(filepath.Dir(path), "voices")}
	raw, err := os.ReadFile(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return nil, fmt.Errorf("read voices: %w", err)
	default:
		if err := json.Unmarshal(raw, &s.data); err != nil {
			return nil, fmt.Errorf("parse voices %s: %w", path, err)
		}
	}
	if err := s.deleteStrayClips(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Store) deleteStrayClips() error {
	entries, err := os.ReadDir(s.clips)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read voice clips dir: %w", err)
	}
	kept := s.data.clips()
	for _, e := range entries {
		id, ok := strings.CutSuffix(e.Name(), ".wav")
		if !ok || e.IsDir() || kept[id] {
			continue
		}
		if err := os.Remove(s.clipPath(id)); err != nil {
			log.Printf("voices: delete stray clip: %v", err)
		}
	}
	return nil
}

// Identify works out whose voice h is. A confident match is counted, keeps
// the clip, and, if long enough, teaches the voice how it sounds now; a
// hearing unlike every voice starts a new one if it is at least LearnSeconds
// long; anything in between, or too close to two voices, or too short, is
// unknown and changes nothing. Unnamed voices heard only once more than
// PruneAfter ago are forgotten.
func (s *Store) Identify(h Heard) (Result, error) {
	emb, err := normalise(h.Embedding)
	if err != nil {
		return Result{}, err
	}
	at := h.At
	if at.IsZero() {
		at = time.Now()
	}
	at = at.UTC()

	var r Result
	err = s.update(func(d *fileData, newClips map[string][]byte) error {
		pruned := prune(d, at)
		if h.Seconds < MinSeconds {
			log.Printf("voices: heard %.1fs: too short → unknown", h.Seconds)
			return unchangedUnless(pruned)
		}
		best, next, bestScore, nextScore, err := score(d.Voices, emb)
		if err != nil {
			return err
		}
		var i int
		var outcome string
		switch {
		case best >= 0 && bestScore >= MatchAt && bestScore-nextScore >= Margin:
			i = best
			v := &d.Voices[i]
			v.Heard++
			v.LastHeard = at
			if h.Seconds >= LearnSeconds {
				v.Samples = keepLast(append(v.Samples, emb), MaxSamples)
			}
			outcome = v.ID
		case (best < 0 || bestScore < NewBelow) && h.Seconds >= LearnSeconds:
			d.LastID++
			d.Voices = append(d.Voices, voice{
				Voice:   Voice{ID: fmt.Sprintf("v%d", d.LastID), Heard: 1, FirstHeard: at, LastHeard: at},
				Samples: [][]float32{emb},
			})
			i = len(d.Voices) - 1
			outcome = "new " + d.Voices[i].ID
		default:
			log.Printf("voices: heard %.1fs: %s → unknown", h.Seconds, scores(d.Voices, best, next, bestScore, nextScore))
			return unchangedUnless(pruned)
		}
		log.Printf("voices: heard %.1fs: %s → %s", h.Seconds, scores(d.Voices, best, next, bestScore, nextScore), outcome)
		v := &d.Voices[i]
		if len(h.WAV) > 0 {
			id := uuid.NewString()
			newClips[id] = h.WAV
			v.Clips = keepLast(append(v.Clips, id), MaxClips)
		}
		r = Result{VoiceID: v.ID, Name: v.Name, Heard: v.Heard, Asked: v.Asked}
		return nil
	})
	if errors.Is(err, errUnchanged) {
		return Result{}, nil
	}
	return r, err
}

// List returns the voices, most recently heard first; never nil.
func (s *Store) List() []Voice {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Voice, 0, len(s.data.Voices))
	for _, v := range s.data.Voices {
		out = append(out, v.Voice.public())
	}
	slices.SortStableFunc(out, func(a, b Voice) int { return b.LastHeard.Compare(a.LastHeard) })
	return out
}

// Rename names the voice with id. If another voice already has that name,
// ignoring case, the voice is merged into it and the merged voice returned.
func (s *Store) Rename(id, name string) (Voice, error) {
	return s.name(id, name, false)
}

// NameUnnamed names the voice with id, but only if it has no name yet and no
// other voice has that name, ignoring case; it never merges voices.
func (s *Store) NameUnnamed(id, name string) (Voice, error) {
	return s.name(id, name, true)
}

func (s *Store) name(id, name string, byZiggy bool) (Voice, error) {
	name, err := cleanName(name)
	if err != nil {
		return Voice{}, err
	}
	var out Voice
	err = s.update(func(d *fileData, _ map[string][]byte) error {
		i := d.index(id)
		if i < 0 {
			return ErrNotFound
		}
		if byZiggy && d.Voices[i].Name != "" {
			return ErrAlreadyNamed
		}
		same := slices.IndexFunc(d.Voices, func(v voice) bool { return v.ID != id && strings.EqualFold(v.Name, name) })
		if same >= 0 && byZiggy {
			return ErrNameTaken
		}
		if same < 0 {
			d.Voices[i].Name = name
			out = d.Voices[i].Voice
			return nil
		}
		into := d.Voices[same].ID
		merge(d, id, into)
		out = d.Voices[d.index(into)].Voice
		return nil
	})
	return out.public(), err
}

// SetCalendars replaces the calendars of the named voice with id by ids,
// trimmed and without duplicates or blanks, and returns the voice.
func (s *Store) SetCalendars(id string, ids []string) (Voice, error) {
	var out Voice
	err := s.update(func(d *fileData, _ map[string][]byte) error {
		i := d.index(id)
		if i < 0 {
			return ErrNotFound
		}
		if d.Voices[i].Name == "" {
			return ErrNotNamed
		}
		d.Voices[i].Calendars = unionIDs(nil, ids)
		out = d.Voices[i].Voice
		return nil
	})
	return out.public(), err
}

// unionIDs appends to base the ids that are not already in it, trimmed and
// not blank.
func unionIDs(base, more []string) []string {
	out := slices.Clone(base)
	for _, id := range more {
		if id = strings.TrimSpace(id); id != "" && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

// Merge moves everything the voice from has (how it sounds, clips, and
// hearings) into the voice into, which keeps its name or, if it has none,
// takes from's. Past MaxSamples and MaxClips, the less recently heard voice's
// are dropped first (from's, if both were last heard at the same time).
func (s *Store) Merge(from, into string) error {
	if from == into {
		return ErrSameVoice
	}
	return s.update(func(d *fileData, _ map[string][]byte) error {
		if d.index(from) < 0 || d.index(into) < 0 {
			return ErrNotFound
		}
		merge(d, from, into)
		return nil
	})
}

// Delete forgets the voice with id and its clips.
func (s *Store) Delete(id string) error {
	return s.update(func(d *fileData, _ map[string][]byte) error {
		i := d.index(id)
		if i < 0 {
			return ErrNotFound
		}
		d.Voices = slices.Delete(d.Voices, i, i+1)
		return nil
	})
}

// MarkAsked records that Ziggy has been prompted to ask this voice's name.
func (s *Store) MarkAsked(id string) error {
	return s.update(func(d *fileData, _ map[string][]byte) error {
		i := d.index(id)
		if i < 0 {
			return ErrNotFound
		}
		d.Voices[i].Asked = true
		return nil
	})
}

// Clip returns the WAV audio of one of a voice's kept clips.
func (s *Store) Clip(voiceID, clipID string) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.data.index(voiceID)
	if i < 0 || !slices.Contains(s.data.Voices[i].Clips, clipID) {
		return nil, ErrNotFound
	}
	raw, err := os.ReadFile(s.clipPath(clipID))
	if err != nil {
		return nil, fmt.Errorf("read voice clip: %w", err)
	}
	return raw, nil
}

func merge(d *fileData, from, into string) {
	f := d.Voices[d.index(from)]
	t := &d.Voices[d.index(into)]
	older, newer := *t, f
	if !f.LastHeard.After(t.LastHeard) {
		older, newer = f, *t
	}
	t.Samples = keepLast(append(slices.Clone(older.Samples), newer.Samples...), MaxSamples)
	t.Clips = keepLast(append(slices.Clone(older.Clips), newer.Clips...), MaxClips)
	if t.Name == "" {
		t.Name = f.Name
	}
	t.Calendars = unionIDs(t.Calendars, f.Calendars)
	t.Heard += f.Heard
	if f.FirstHeard.Before(t.FirstHeard) {
		t.FirstHeard = f.FirstHeard
	}
	if f.LastHeard.After(t.LastHeard) {
		t.LastHeard = f.LastHeard
	}
	t.Asked = t.Asked || f.Asked
	i := d.index(from)
	d.Voices = slices.Delete(d.Voices, i, i+1)
}

// prune forgets unnamed voices heard only once, more than PruneAfter before
// now, and reports whether it forgot any.
func prune(d *fileData, now time.Time) bool {
	n := len(d.Voices)
	d.Voices = slices.DeleteFunc(d.Voices, func(v voice) bool {
		return v.Name == "" && v.Heard == 1 && now.Sub(v.LastHeard) > PruneAfter
	})
	return len(d.Voices) != n
}

// score finds the two voices most like emb; a voice's score is its most
// similar sample. An index is -1 when there aren't that many voices.
func score(vs []voice, emb []float32) (best, next int, bestScore, nextScore float64, err error) {
	best, next = -1, -1
	for i, v := range vs {
		sc := math.Inf(-1)
		for _, sample := range v.Samples {
			if len(sample) != len(emb) {
				return 0, 0, 0, 0, fmt.Errorf("%w: it has %d values, but voice %s's have %d", ErrBadEmbedding, len(emb), v.ID, len(sample))
			}
			sc = max(sc, cosine(sample, emb))
		}
		switch {
		case best < 0 || sc > bestScore:
			next, nextScore = best, bestScore
			best, bestScore = i, sc
		case next < 0 || sc > nextScore:
			next, nextScore = i, sc
		}
	}
	return best, next, bestScore, nextScore, nil
}

// scores describes the scoring for the calibration log.
func scores(vs []voice, best, next int, bestScore, nextScore float64) string {
	describe := func(i int, sc float64) string {
		if i < 0 {
			return "none"
		}
		return fmt.Sprintf("%s %.2f", vs[i].ID, sc)
	}
	return "best " + describe(best, bestScore) + ", next " + describe(next, nextScore)
}

func cosine(a, b []float32) float64 {
	var s float64
	for i := range a {
		s += float64(a[i]) * float64(b[i])
	}
	return s
}

func normalise(e []float32) ([]float32, error) {
	var sum float64
	for _, x := range e {
		sum += float64(x) * float64(x)
	}
	n := math.Sqrt(sum)
	if n == 0 || math.IsNaN(n) || math.IsInf(n, 0) {
		return nil, ErrBadEmbedding
	}
	out := make([]float32, len(e))
	for i, x := range e {
		out[i] = float32(float64(x) / n)
	}
	return out, nil
}

func keepLast[T any](s []T, n int) []T {
	if len(s) <= n {
		return s
	}
	return slices.Clone(s[len(s)-n:])
}

// cleanName collapses all whitespace, line breaks included, to single
// spaces: names go into the line Ziggy is told about who is speaking.
func cleanName(name string) (string, error) {
	name = strings.Join(strings.Fields(name), " ")
	if name == "" || utf8.RuneCountInString(name) > maxNameLen {
		return "", ErrInvalid
	}
	return name, nil
}

var errUnchanged = errors.New("nothing to save")

func unchangedUnless(changed bool) error {
	if changed {
		return nil
	}
	return errUnchanged
}

// update applies fn to a copy and saves it; the in-memory data changes only
// once the file has been written. fn adds the audio of any new clip ids it
// gives a voice to newClips. Clips are written before the file and removed
// again if it can't be; clips no voice refers to any more are deleted after.
func (s *Store) update(fn func(d *fileData, newClips map[string][]byte) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.data.clone()
	newClips := map[string][]byte{}
	if err := fn(&next, newClips); err != nil {
		return err
	}
	written, err := s.writeClips(newClips)
	if err == nil {
		err = s.save(next)
	}
	if err != nil {
		for _, id := range written {
			os.Remove(s.clipPath(id))
		}
		return err
	}
	kept := next.clips()
	for id := range s.data.clips() {
		if !kept[id] {
			if err := os.Remove(s.clipPath(id)); err != nil && !errors.Is(err, os.ErrNotExist) {
				log.Printf("voices: delete clip: %v", err)
			}
		}
	}
	s.data = next
	return nil
}

func (s *Store) clipPath(id string) string {
	return filepath.Join(s.clips, id+".wav")
}

func (s *Store) writeClips(clips map[string][]byte) ([]string, error) {
	var written []string
	if len(clips) == 0 {
		return written, nil
	}
	if err := os.MkdirAll(s.clips, 0o700); err != nil {
		return written, fmt.Errorf("create voice clips dir: %w", err)
	}
	for id, wav := range clips {
		if err := writeFile(s.clips, s.clipPath(id), wav); err != nil {
			return written, fmt.Errorf("save voice clip: %w", err)
		}
		written = append(written, id)
	}
	return written, nil
}

func (s *Store) save(d fileData) error {
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create voices dir: %w", err)
	}
	raw, err := json.Marshal(d)
	if err != nil {
		return fmt.Errorf("encode voices: %w", err)
	}
	if err := writeFile(dir, s.path, raw); err != nil {
		return fmt.Errorf("save voices: %w", err)
	}
	return nil
}

// writeFile writes raw to path owner-only, through a temp file in dir and a
// rename, so path is never left half-written.
func writeFile(dir, path string, raw []byte) error {
	tmp, err := os.CreateTemp(dir, ".voices-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(raw); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
