// Package timers keeps the timers and short reminders Ziggy sets, in a file
// beside the config, so they survive a restart.
package timers

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jpatters/home-calendar/internal/types"
)

const (
	// MaxRunning is how many timers can run at once.
	MaxRunning = 10
	// MinAhead and MaxAhead bound how far ahead a timer can end.
	MinAhead = 5 * time.Second
	MaxAhead = 24 * time.Hour
	// MaxLabelLen and MaxMessageLen are the longest a label and a reminder's
	// message may be, in characters.
	MaxLabelLen   = 24
	MaxMessageLen = 150
	// ShowEndedFor is how long an ended timer stays before it is removed.
	ShowEndedFor = 5 * time.Minute
	// MaxLate is how late a timer can still end: one whose end passed longer
	// ago (the server was down) is removed without ending.
	MaxLate = 15 * time.Minute
)

var (
	// ErrNotFound reports an id that no timer has.
	ErrNotFound = errors.New("There's no timer with that id.")
	// ErrRunning reports a timer that can't be dismissed because it hasn't
	// ended.
	ErrRunning = errors.New("That timer is still running.")
)

// InvalidError is a timer that can't be set, with the reason as a sentence.
type InvalidError struct{ msg string }

func (e *InvalidError) Error() string { return e.msg }

func invalid(format string, args ...any) error {
	return &InvalidError{msg: fmt.Sprintf(format, args...)}
}

// Announcement is the sentence said aloud when t ends: one sentence with one
// full stop at the end, whatever punctuation the message ended with.
func Announcement(t types.Timer) string {
	if message := trimEnd(t.Message); message != "" {
		return "Reminder: " + message + "."
	}
	if t.Label != "" {
		return "Your " + t.Label + " timer is done."
	}
	return "Your timer is done."
}

// sentenceEnds are the marks that can end a phrase; they are dropped from
// the end of a message or label before it goes into a sentence.
const sentenceEnds = ".,:;…!?"

// trimEnd drops trailing sentenceEnds and white space.
func trimEnd(s string) string {
	return strings.TrimRightFunc(s, func(r rune) bool {
		return unicode.IsSpace(r) || strings.ContainsRune(sentenceEnds, r)
	})
}

type fileData struct {
	NextID int           `json:"nextId"`
	Timers []types.Timer `json:"timers"`
}

// Store holds the timers, saved to its file after every change.
type Store struct {
	path string
	mu   sync.Mutex
	data fileData
}

// PathFor returns the timers file path for a config file path: timers.json in
// the same directory.
func PathFor(configPath string) string {
	return filepath.Join(filepath.Dir(configPath), "timers.json")
}

// Open reads the timers at path. A missing file means no timers; a file that
// can't be read or parsed is an error and is left untouched.
func Open(path string) (*Store, error) {
	s := &Store{path: path}
	raw, err := os.ReadFile(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return s, nil
	case err != nil:
		return nil, fmt.Errorf("read timers: %w", err)
	}
	if err := json.Unmarshal(raw, &s.data); err != nil {
		return nil, fmt.Errorf("parse timers %s: %w", path, err)
	}
	return s, nil
}

// List returns every timer, running and ended, in the order they end; never
// nil.
func (s *Store) List() []types.Timer {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]types.Timer{}, s.data.Timers...)
}

// Add sets a timer that ends at due, set at now. The label must be a short
// name (see cleanLabel); the message is kept on one line. A timer must end
// between MinAhead and MaxAhead after now, and at most MaxRunning can run.
func (s *Store) Add(label, message string, due, now time.Time) (types.Timer, error) {
	label, ok := cleanLabel(label)
	message = oneLine(message)
	switch {
	case !ok:
		return types.Timer{}, invalid("A timer's label has to be a short name like \"pasta\": at most %d letters, digits, spaces, apostrophes and hyphens. Put anything longer in the message.", MaxLabelLen)
	case utf8.RuneCountInString(message) > MaxMessageLen:
		return types.Timer{}, invalid("A reminder's message can be at most %d characters.", MaxMessageLen)
	case due.Sub(now) < MinAhead:
		return types.Timer{}, invalid("A timer has to end at least %d seconds from now.", int(MinAhead.Seconds()))
	case due.Sub(now) > MaxAhead:
		return types.Timer{}, invalid("Timers and reminders can only be up to 24 hours ahead. Anything later belongs in the calendar or on a Reminders list.")
	}
	t := types.Timer{Label: label, Message: message, Due: due.UTC(), Created: now.UTC()}
	err := s.update(func(d *fileData) error {
		running := 0
		for _, have := range d.Timers {
			if have.Ended.IsZero() {
				running++
			}
		}
		if running >= MaxRunning {
			return invalid("There are already %d timers running, which is the most there can be. Cancel one first.", MaxRunning)
		}
		d.NextID++
		t.ID = fmt.Sprintf("t%d", d.NextID)
		d.Timers = append(d.Timers, t)
		slices.SortStableFunc(d.Timers, func(a, b types.Timer) int { return a.Due.Compare(b.Due) })
		return nil
	})
	if err != nil {
		return types.Timer{}, err
	}
	return t, nil
}

// Cancel removes the timer with id, running or ended, and returns it.
func (s *Store) Cancel(id string) (types.Timer, error) {
	var gone types.Timer
	err := s.update(func(d *fileData) error {
		i := slices.IndexFunc(d.Timers, func(t types.Timer) bool { return t.ID == id })
		if i < 0 {
			return ErrNotFound
		}
		gone = d.Timers[i]
		d.Timers = slices.Delete(d.Timers, i, i+1)
		return nil
	})
	return gone, err
}

// Dismiss removes the ended timer with id; a running one is ErrRunning.
func (s *Store) Dismiss(id string) error {
	return s.update(func(d *fileData) error {
		i := slices.IndexFunc(d.Timers, func(t types.Timer) bool { return t.ID == id })
		if i < 0 {
			return ErrNotFound
		}
		if d.Timers[i].Ended.IsZero() {
			return ErrRunning
		}
		d.Timers = slices.Delete(d.Timers, i, i+1)
		return nil
	})
}

// Tick brings the timers up to now in one save: a running timer whose end
// has come ends (Ended is now) and is returned in ended, unless it is more
// than MaxLate late, when it is removed instead; an ended timer is removed
// ShowEndedFor after it ended. Removed timers are returned in removed. When
// the save fails nothing changes, so a timer is never reported ended twice.
func (s *Store) Tick(now time.Time) (ended, removed []types.Timer, err error) {
	err = s.update(func(d *fileData) error {
		kept := d.Timers[:0]
		for _, t := range d.Timers {
			switch {
			case t.Ended.IsZero() && t.Due.After(now):
				kept = append(kept, t)
			case t.Ended.IsZero() && now.Sub(t.Due) > MaxLate:
				removed = append(removed, t)
			case t.Ended.IsZero():
				t.Ended = now.UTC()
				ended = append(ended, t)
				kept = append(kept, t)
			case now.Sub(t.Ended) >= ShowEndedFor:
				removed = append(removed, t)
			default:
				kept = append(kept, t)
			}
		}
		if len(ended) == 0 && len(removed) == 0 {
			return errUnchanged
		}
		d.Timers = kept
		return nil
	})
	if errors.Is(err, errUnchanged) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	return ended, removed, nil
}

// errUnchanged tells update that there is nothing to save.
var errUnchanged = errors.New("unchanged")

// cleanLabel makes a label a short name for "Your <label> timer is done.":
// white space is collapsed to single spaces, trailing sentenceEnds are
// dropped, and so is a trailing word "timer" or "timers". It reports false
// when what is left has anything but letters (with their accents), digits,
// spaces, apostrophes and hyphens, or is longer than MaxLabelLen.
func cleanLabel(label string) (string, bool) {
	label = trimEnd(oneLine(label))
	words := strings.Split(label, " ")
	if last := words[len(words)-1]; strings.EqualFold(last, "timer") || strings.EqualFold(last, "timers") {
		label = strings.Join(words[:len(words)-1], " ")
	}
	for _, r := range label {
		if !unicode.IsLetter(r) && !unicode.IsMark(r) && !unicode.IsDigit(r) && !strings.ContainsRune(" '’-", r) {
			return "", false
		}
	}
	return label, utf8.RuneCountInString(label) <= MaxLabelLen
}

func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// update applies fn to a copy and saves it; the in-memory data changes only
// once the file has been written.
func (s *Store) update(fn func(*fileData) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.data
	next.Timers = slices.Clone(s.data.Timers)
	if err := fn(&next); err != nil {
		return err
	}
	if err := s.save(next); err != nil {
		return err
	}
	s.data = next
	return nil
}

func (s *Store) save(d fileData) error {
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create timers dir: %w", err)
	}
	raw, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return fmt.Errorf("encode timers: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".timers-*.tmp")
	if err != nil {
		return fmt.Errorf("save timers: %w", err)
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(raw); err != nil {
		tmp.Close()
		return fmt.Errorf("save timers: %w", err)
	}
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return fmt.Errorf("save timers: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("save timers: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("save timers: %w", err)
	}
	if err := os.Rename(tmp.Name(), s.path); err != nil {
		return fmt.Errorf("save timers: %w", err)
	}
	return nil
}
