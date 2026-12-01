// Package diary keeps Ziggy's diary, in a file beside the config: one entry
// for each night he wrote, and the conversations that wait for the next one.
package diary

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
	"unicode/utf8"
)

const (
	// MaxEntries is how many entries are kept; adding one past it drops the
	// oldest.
	MaxEntries = 90
	// MaxTextLen and MaxBiscuitLen are the longest an entry's text and its
	// Biscuit line may be, in characters.
	MaxTextLen    = 700
	MaxBiscuitLen = 300
	// MaxLog is how many conversations wait for the next entry; once it is
	// full, further ones are dropped.
	MaxLog = 200
	// MaxLogText is how long what was heard and what Ziggy answered are kept,
	// in characters.
	MaxLogText = 300
	// maxSpeakerLen is the longest a speaker's name is kept, in characters.
	maxSpeakerLen = 40
	// LogMaxAge is how old a conversation may be before it is dropped, even
	// when no entry has covered it.
	LogMaxAge = 3 * 24 * time.Hour
)

var (
	// ErrNotFound reports a date that has no entry.
	ErrNotFound = errors.New("That day has no diary entry.")
	// ErrExists reports a date that already has an entry.
	ErrExists = errors.New("That day already has a diary entry.")
)

// InvalidError is an entry that can't be kept, with the reason as a sentence.
type InvalidError struct{ msg string }

func (e *InvalidError) Error() string { return e.msg }

func invalid(format string, args ...any) error {
	return &InvalidError{msg: fmt.Sprintf(format, args...)}
}

// Entry is what Ziggy wrote about one day: Date is the local date as
// YYYY-MM-DD, Text his lines about it, Biscuit the line that goes on with her
// story.
type Entry struct {
	Date    string    `json:"date"`
	Text    string    `json:"text"`
	Biscuit string    `json:"biscuit"`
	Written time.Time `json:"written"`
}

// LogItem is one conversation that waits for the next entry. Speaker is the
// name of the voice, when it was a named one, else empty.
type LogItem struct {
	At      time.Time `json:"at"`
	Speaker string    `json:"speaker,omitempty"`
	Heard   string    `json:"heard"`
	Reply   string    `json:"reply"`
}

// DateFor is the date of the entry written at t: the local date twelve hours
// before, so a night's entry, written in the evening or after midnight, is for
// the day that has just ended.
func DateFor(t time.Time) string {
	return t.Add(-12 * time.Hour).Format(time.DateOnly)
}

type fileData struct {
	Entries     []Entry   `json:"entries"`
	Log         []LogItem `json:"log"`
	LastFailure time.Time `json:"lastFailure"`
}

// Store holds the entries and the log, saved to its file after every change.
type Store struct {
	path string
	mu   sync.Mutex
	data fileData
}

// PathFor returns the diary file path for a config file path: diary.json in
// the same directory.
func PathFor(configPath string) string {
	return filepath.Join(filepath.Dir(configPath), "diary.json")
}

// Open reads the diary at path. A missing file means an empty diary; a file
// that can't be read or parsed is an error and is left untouched.
func Open(path string) (*Store, error) {
	s := &Store{path: path}
	raw, err := os.ReadFile(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return s, nil
	case err != nil:
		return nil, fmt.Errorf("read diary: %w", err)
	}
	if err := json.Unmarshal(raw, &s.data); err != nil {
		return nil, fmt.Errorf("parse diary %s: %w", path, err)
	}
	return s, nil
}

// List returns the entries, oldest first; never nil.
func (s *Store) List() []Entry {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Entry{}, s.data.Entries...)
}

// Recent returns up to n of the latest entries, newest first; never nil.
func (s *Store) Recent(n int) []Entry {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []Entry{}
	for i := len(s.data.Entries) - 1; i >= 0 && len(out) < n; i-- {
		out = append(out, s.data.Entries[i])
	}
	return out
}

// Has reports whether date has an entry.
func (s *Store) Has(date string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.ContainsFunc(s.data.Entries, func(e Entry) bool { return e.Date == date })
}

// Add keeps e, with its text on one line, and in the same save drops the log
// items it covered. A date that has an entry is ErrExists; past MaxEntries the
// oldest entry is dropped.
func (s *Store) Add(e Entry, covered []LogItem) error {
	e.Text, e.Biscuit = oneLine(e.Text), oneLine(e.Biscuit)
	if err := Validate(e); err != nil {
		return err
	}
	e.Written = e.Written.UTC()
	return s.update(func(d *fileData) error {
		if slices.ContainsFunc(d.Entries, func(have Entry) bool { return have.Date == e.Date }) {
			return ErrExists
		}
		d.Entries = append(d.Entries, e)
		slices.SortStableFunc(d.Entries, func(a, b Entry) int { return strings.Compare(a.Date, b.Date) })
		if over := len(d.Entries) - MaxEntries; over > 0 {
			d.Entries = slices.Delete(d.Entries, 0, over)
		}
		for _, c := range covered {
			if i := slices.IndexFunc(d.Log, func(it LogItem) bool { return same(it, c) }); i >= 0 {
				d.Log = slices.Delete(d.Log, i, i+1)
			}
		}
		return nil
	})
}

func same(a, b LogItem) bool {
	return a.At.Equal(b.At) && a.Speaker == b.Speaker && a.Heard == b.Heard && a.Reply == b.Reply
}

// Validate reports why e can't be kept, measuring its text and Biscuit line
// with whitespace collapsed, as Add keeps them. Written is not looked at.
func Validate(e Entry) error {
	e.Text, e.Biscuit = oneLine(e.Text), oneLine(e.Biscuit)
	if t, err := time.Parse(time.DateOnly, e.Date); err != nil || t.Format(time.DateOnly) != e.Date {
		return invalid("The diary date must look like 2026-11-29.")
	}
	if n := utf8.RuneCountInString(e.Text); n == 0 || n > MaxTextLen {
		return invalid("A diary entry must be 1 to %d characters.", MaxTextLen)
	}
	if n := utf8.RuneCountInString(e.Biscuit); n == 0 || n > MaxBiscuitLen {
		return invalid("The line about Biscuit must be 1 to %d characters.", MaxBiscuitLen)
	}
	return nil
}

// Delete drops the entry for date. The log is left as it is.
func (s *Store) Delete(date string) error {
	return s.update(func(d *fileData) error {
		i := slices.IndexFunc(d.Entries, func(e Entry) bool { return e.Date == date })
		if i < 0 {
			return ErrNotFound
		}
		d.Entries = slices.Delete(d.Entries, i, i+1)
		return nil
	})
}

// Log returns the conversations that wait for the next entry, oldest first,
// leaving out any more than LogMaxAge before now; never nil.
func (s *Store) Log(now time.Time) []LogItem {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []LogItem{}
	for _, it := range s.data.Log {
		if !it.At.Before(now.Add(-LogMaxAge)) {
			out = append(out, it)
		}
	}
	return out
}

// AddLog keeps a conversation for the next entry, with each text on one line
// and cut to MaxLogText characters. Conversations more than LogMaxAge before
// it are dropped in the same save, and a full log drops it instead.
func (s *Store) AddLog(item LogItem) error {
	item.At = item.At.UTC()
	item.Speaker = cut(oneLine(item.Speaker), maxSpeakerLen)
	item.Heard = cut(oneLine(item.Heard), MaxLogText)
	item.Reply = cut(oneLine(item.Reply), MaxLogText)
	return s.update(func(d *fileData) error {
		d.Log = slices.DeleteFunc(d.Log, func(it LogItem) bool { return it.At.Before(item.At.Add(-LogMaxAge)) })
		if len(d.Log) < MaxLog {
			d.Log = append(d.Log, item)
		}
		return nil
	})
}

// LastFailure is when writing an entry on schedule last failed; zero when
// never.
func (s *Store) LastFailure() time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.data.LastFailure
}

// MarkFailure records that writing an entry on schedule failed at t.
func (s *Store) MarkFailure(t time.Time) error {
	return s.update(func(d *fileData) error {
		d.LastFailure = t.UTC()
		return nil
	})
}

// oneLine collapses all whitespace, line breaks included, to single spaces:
// entries and log items are laid out a line each in what Ziggy is told.
func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func cut(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}

// update applies fn to a copy and saves it; the in-memory data changes only
// once the file has been written.
func (s *Store) update(fn func(*fileData) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.data
	next.Entries = slices.Clone(s.data.Entries)
	next.Log = slices.Clone(s.data.Log)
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
		return fmt.Errorf("create diary dir: %w", err)
	}
	raw, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return fmt.Errorf("encode diary: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".diary-*.tmp")
	if err != nil {
		return fmt.Errorf("save diary: %w", err)
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(raw); err != nil {
		tmp.Close()
		return fmt.Errorf("save diary: %w", err)
	}
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return fmt.Errorf("save diary: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("save diary: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("save diary: %w", err)
	}
	if err := os.Rename(tmp.Name(), s.path); err != nil {
		return fmt.Errorf("save diary: %w", err)
	}
	return nil
}
