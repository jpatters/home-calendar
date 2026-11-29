// Package hobbies keeps the hobbies Ziggy invented and drew himself, in a
// file beside the config.
package hobbies

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/jpatters/home-calendar/internal/types"
)

const (
	// Max is how many invented hobbies are kept; adding one past it drops
	// the oldest.
	Max = 6
	// maxNameLen and maxDoingLen are the longest a name and its "Ziggy is
	// ..." phrase may be, in characters.
	maxNameLen  = 30
	maxDoingLen = 60
	// frameWidth and frameHeight are the size of a prop drawing, in pixels.
	frameWidth  = 12
	frameHeight = 10
	// frameCount is how many drawings a prop has.
	frameCount = 2
	// minPixels is how few pixels a drawing may have that aren't
	// transparent.
	minPixels = 12
)

// ErrNotFound reports an id that isn't one of the invented hobbies.
var ErrNotFound = errors.New("That hobby doesn't exist.")

// InvalidError is a hobby that can't be kept, with the reason as a sentence.
type InvalidError struct{ msg string }

func (e *InvalidError) Error() string { return e.msg }

func invalid(format string, args ...any) error {
	return &InvalidError{msg: fmt.Sprintf(format, args...)}
}

// Drawn are the names of the hobbies drawn into the display, which an
// invented one can't share.
var Drawn = []string{"reading", "video games", "painting", "guitar"}

var (
	postures  = []string{"stand", "sit"}
	spots     = []string{"rug", "window", "middle"}
	keys      = []string{"1", "2", "3", "4", "5", "6"}
	colourHex = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
)

// Validate reports why h can't be drawn and kept, ignoring its ID and
// Created. Whitespace in Name and Doing is measured collapsed, as Add keeps
// it.
func Validate(h types.InventedHobby) error {
	name, doing := oneLine(h.Name), oneLine(h.Doing)
	if n := utf8.RuneCountInString(name); n == 0 || n > maxNameLen {
		return invalid("A hobby's name must be 1 to %d characters.", maxNameLen)
	}
	if slices.Contains(Drawn, strings.ToLower(name)) {
		return invalid("%s is already one of Ziggy's hobbies.", name)
	}
	if n := utf8.RuneCountInString(doing); n == 0 || n > maxDoingLen {
		return invalid("What Ziggy is doing must be 1 to %d characters.", maxDoingLen)
	}
	if !slices.Contains(postures, h.Posture) {
		return invalid("The posture must be stand or sit.")
	}
	if !slices.Contains(spots, h.Spot) {
		return invalid("The spot must be rug, window or middle.")
	}
	if len(h.Palette) == 0 || len(h.Palette) > len(keys) {
		return invalid("The palette must have 1 to %d colours.", len(keys))
	}
	for key, colour := range h.Palette {
		if !slices.Contains(keys, key) {
			return invalid("Palette key %q must be one of 1 to 6.", key)
		}
		if !colourHex.MatchString(colour) {
			return invalid("Palette colour %q must be #rrggbb.", colour)
		}
	}
	if len(h.Frames) != frameCount {
		return invalid("The prop must have exactly %d frames.", frameCount)
	}
	for f, frame := range h.Frames {
		if len(frame) != frameHeight {
			return invalid("Frame %d must have exactly %d rows.", f+1, frameHeight)
		}
		pixels := 0
		for r, row := range frame {
			if utf8.RuneCountInString(row) != frameWidth {
				return invalid("Frame %d row %d must be exactly %d pixels wide.", f+1, r+1, frameWidth)
			}
			for _, c := range row {
				switch {
				case c == '.':
					continue
				case c == 'k':
				case slices.Contains(keys, string(c)):
					if _, ok := h.Palette[string(c)]; !ok {
						return invalid("Frame %d uses colour %c, which isn't in the palette.", f+1, c)
					}
				default:
					return invalid("Frame %d has %q, which isn't a pixel: use ., k or a palette key.", f+1, c)
				}
				pixels++
			}
		}
		if pixels < minPixels {
			return invalid("Frame %d must have at least %d pixels drawn.", f+1, minPixels)
		}
	}
	return nil
}

// oneLine collapses all whitespace, line breaks included, to single spaces:
// Doing is told to Ziggy within a line of his instructions.
func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

type fileData struct {
	Hobbies     []types.InventedHobby `json:"hobbies"`
	NextID      int                   `json:"nextId"`
	LastFailure time.Time             `json:"lastFailure"`
}

// Store holds the invented hobbies, saved to its file after every change.
type Store struct {
	path string
	mu   sync.Mutex
	data fileData
}

// PathFor returns the hobbies file path for a config file path:
// hobbies.json in the same directory.
func PathFor(configPath string) string {
	return filepath.Join(filepath.Dir(configPath), "hobbies.json")
}

// Open reads the hobbies at path. A missing file means none yet; a file that
// can't be read or parsed is an error and is left untouched.
func Open(path string) (*Store, error) {
	s := &Store{path: path}
	raw, err := os.ReadFile(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return s, nil
	case err != nil:
		return nil, fmt.Errorf("read hobbies: %w", err)
	}
	if err := json.Unmarshal(raw, &s.data); err != nil {
		return nil, fmt.Errorf("parse hobbies %s: %w", path, err)
	}
	return s, nil
}

// List returns the invented hobbies, oldest first; never nil.
func (s *Store) List() []types.InventedHobby {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]types.InventedHobby{}, s.data.Hobbies...)
}

// Add keeps h, with its name and phrase on one line, under the next id and
// dated now. A hobby named like one Ziggy already has is refused; past Max,
// the oldest is dropped.
func (s *Store) Add(h types.InventedHobby) (types.InventedHobby, error) {
	if err := Validate(h); err != nil {
		return types.InventedHobby{}, err
	}
	h.Name, h.Doing = oneLine(h.Name), oneLine(h.Doing)
	h.Palette = maps.Clone(h.Palette)
	h.Frames = slices.Clone(h.Frames)
	err := s.update(func(d *fileData) error {
		for _, have := range d.Hobbies {
			if strings.EqualFold(have.Name, h.Name) {
				return invalid("%s is already one of Ziggy's hobbies.", h.Name)
			}
		}
		d.NextID++
		h.ID = fmt.Sprintf("i%d", d.NextID)
		h.Created = time.Now().UTC()
		d.Hobbies = append(d.Hobbies, h)
		if over := len(d.Hobbies) - Max; over > 0 {
			d.Hobbies = slices.Delete(d.Hobbies, 0, over)
		}
		return nil
	})
	if err != nil {
		return types.InventedHobby{}, err
	}
	return h, nil
}

// Delete drops the hobby with id.
func (s *Store) Delete(id string) error {
	return s.update(func(d *fileData) error {
		i := slices.IndexFunc(d.Hobbies, func(h types.InventedHobby) bool { return h.ID == id })
		if i < 0 {
			return ErrNotFound
		}
		d.Hobbies = slices.Delete(d.Hobbies, i, i+1)
		return nil
	})
}

// LastFailure is when inventing a hobby on schedule last failed; zero when
// never.
func (s *Store) LastFailure() time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.data.LastFailure
}

// MarkFailure records that inventing a hobby on schedule failed at t.
func (s *Store) MarkFailure(t time.Time) error {
	return s.update(func(d *fileData) error {
		d.LastFailure = t.UTC()
		return nil
	})
}

// update applies fn to a copy and saves it; the in-memory data changes only
// once the file has been written.
func (s *Store) update(fn func(*fileData) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.data
	next.Hobbies = slices.Clone(s.data.Hobbies)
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
		return fmt.Errorf("create hobbies dir: %w", err)
	}
	raw, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return fmt.Errorf("encode hobbies: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".hobbies-*.tmp")
	if err != nil {
		return fmt.Errorf("save hobbies: %w", err)
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(raw); err != nil {
		tmp.Close()
		return fmt.Errorf("save hobbies: %w", err)
	}
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return fmt.Errorf("save hobbies: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("save hobbies: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("save hobbies: %w", err)
	}
	if err := os.Rename(tmp.Name(), s.path); err != nil {
		return fmt.Errorf("save hobbies: %w", err)
	}
	return nil
}
