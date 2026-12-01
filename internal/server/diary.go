package server

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"slices"
	"time"

	"github.com/jpatters/home-calendar/internal/agent"
	"github.com/jpatters/home-calendar/internal/diary"
)

// Ziggy writes his diary once each night, in quiet hours, and a grown-up can
// ask for the entry now from admin. The diary is private household data: the
// entries are only returned by the admin endpoints and never sent to a
// display.

const (
	// diaryCheckEvery is how often the schedule checks whether an entry is
	// due.
	diaryCheckEvery = 30 * time.Minute
	// diaryRetryAfter is how long after a failed attempt the schedule tries
	// again, while it is still quiet hours.
	diaryRetryAfter = time.Hour
)

// The background model requests: inventing a hobby and writing the diary.
const (
	modelHobby = "hobby"
	modelDiary = "diary"
)

// claimModel takes the one place for a background model request, for kind. It
// reports what is running when someone else has it.
func (s *Server) claimModel(kind string) (busy string, ok bool) {
	s.modelMu.Lock()
	defer s.modelMu.Unlock()
	if s.modelBusy != "" {
		return s.modelBusy, false
	}
	s.modelBusy = kind
	return kind, true
}

func (s *Server) releaseModel() {
	s.modelMu.Lock()
	defer s.modelMu.Unlock()
	s.modelBusy = ""
}

// logConversation keeps a completed turn for the next diary entry. It queues
// the turn and returns: one goroutine saves the queue in order, so the save
// never delays a reply, and Shutdown waits for it. A failure to save a turn is
// only logged: the turn went well.
func (s *Server) logConversation(speaker, heard, reply string) {
	item := diary.LogItem{At: s.now(), Speaker: speaker, Heard: heard, Reply: reply}
	s.logMu.Lock()
	defer s.logMu.Unlock()
	s.logQueue = append(s.logQueue, item)
	if !s.logDraining {
		s.logDraining = true
		s.logSaves.Add(1)
		go s.saveLogQueue()
	}
}

// saveLogQueue saves the queued turns, oldest first, until none are left.
func (s *Server) saveLogQueue() {
	defer s.logSaves.Done()
	for {
		s.logMu.Lock()
		if len(s.logQueue) == 0 {
			s.logDraining = false
			s.logMu.Unlock()
			return
		}
		item := s.logQueue[0]
		s.logQueue = s.logQueue[1:]
		s.logMu.Unlock()
		if err := s.saveLog(item); err != nil {
			log.Printf("diary: keeping the conversation for the diary: %v", err)
		}
	}
}

func (s *Server) handleListDiary(w http.ResponseWriter, r *http.Request) {
	entries := s.diary.List()
	slices.Reverse(entries)
	writeJSON(w, http.StatusOK, map[string][]diary.Entry{"entries": entries})
}

func (s *Server) handleDeleteDiaryEntry(w http.ResponseWriter, r *http.Request) {
	date := r.PathValue("date")
	// Tonight's entry is marked deleted before it is, so a schedule check
	// between the two can't write it again; the mark goes back if the delete
	// fails.
	var marked bool
	var before string
	if date == diary.DateFor(s.now().In(time.Local)) {
		s.modelMu.Lock()
		marked, before, s.diaryDeleted = true, s.diaryDeleted, date
		s.modelMu.Unlock()
	}
	err := s.diary.Delete(date)
	if err != nil && marked {
		s.modelMu.Lock()
		s.diaryDeleted = before
		s.modelMu.Unlock()
	}
	switch {
	case errors.Is(err, diary.ErrNotFound):
		writeError(w, http.StatusNotFound, err.Error())
		return
	case err != nil:
		log.Printf("diary: delete: %v", err)
		writeError(w, http.StatusInternalServerError, "The diary entry couldn't be deleted.")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleWriteDiary has Ziggy write the entry for the current diary date now,
// whatever the time, and answers with it once it's kept, which can take
// minutes.
func (s *Server) handleWriteDiary(w http.ResponseWriter, r *http.Request) {
	if !s.agent.Snapshot().Ready {
		writeError(w, http.StatusServiceUnavailable, "Ziggy isn't set up yet. Sign in with ChatGPT or add an OpenAI API key first.")
		return
	}
	now := s.now()
	date := diary.DateFor(now.In(time.Local))
	if s.diary.Has(date) {
		writeError(w, http.StatusConflict, fmt.Sprintf("Ziggy has already written the diary entry for %s. Delete it first to have him write it again.", date))
		return
	}
	if busy, ok := s.claimModel(modelDiary); !ok {
		if busy == modelHobby {
			writeError(w, http.StatusConflict, "Ziggy is busy inventing a hobby. Please try again in a few minutes.")
			return
		}
		writeError(w, http.StatusConflict, "Ziggy is already writing his diary.")
		return
	}
	defer s.releaseModel()
	// The schedule may have written the entry since the check above.
	if s.diary.Has(date) {
		writeError(w, http.StatusConflict, fmt.Sprintf("Ziggy has already written the diary entry for %s. Delete it first to have him write it again.", date))
		return
	}
	// The household's root context, not the request's: an entry that is
	// already being written is kept even if the admin page is closed.
	e, err := s.writeDiary(s.rootCtx, now)
	if err != nil {
		log.Printf("diary: writing on request failed: %v", err)
		var invalid *diary.InvalidError
		switch {
		case errors.Is(err, diary.ErrExists):
			writeError(w, http.StatusConflict, fmt.Sprintf("Ziggy has already written the diary entry for %s.", date))
		case errors.As(err, &invalid):
			writeError(w, http.StatusBadGateway, "Ziggy's diary entry didn't work out: "+invalid.Error())
		default:
			writeError(w, http.StatusBadGateway, "Ziggy couldn't write his diary. Please try again.")
		}
		return
	}
	log.Printf("diary: Ziggy wrote the entry for %s on request", e.Date)
	writeJSON(w, http.StatusOK, e)
}

// scheduleDiary checks every every whether an entry is due, until ctx ends.
func (s *Server) scheduleDiary(ctx context.Context, every time.Duration) {
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			s.writeDiaryIfDue(ctx)
		}
	}
}

// writeDiaryIfDue writes the night's entry when it is due: in quiet hours,
// when the date has none, and not within diaryRetryAfter of a failure. What
// couldn't be covered tonight stays in the log for the next entry. It waits
// for a later check when a hobby is being invented.
func (s *Server) writeDiaryIfDue(ctx context.Context) {
	if !s.diaryDue() {
		return
	}
	if _, ok := s.claimModel(modelDiary); !ok {
		return
	}
	defer s.releaseModel()
	// Whatever held the model may have changed what is due.
	if !s.diaryDue() {
		return
	}
	now := s.now()
	e, err := s.writeDiary(ctx, now)
	if ctx.Err() != nil {
		return
	}
	if err != nil {
		log.Printf("diary: writing on schedule failed: %v", err)
		if err := s.diary.MarkFailure(now); err != nil {
			log.Printf("diary: recording the failure: %v", err)
		}
		return
	}
	log.Printf("diary: Ziggy wrote the entry for %s", e.Date)
}

// diaryDue reports whether the schedule should write an entry now. It needs
// Ziggy switched on and set up, quiet hours, and no entry for the date
// (including one an admin deleted tonight).
func (s *Server) diaryDue() bool {
	cfg := s.cfg.Get()
	now := s.now().In(time.Local)
	if !cfg.Agent.Enabled || !s.agent.Snapshot().Ready || !agent.InQuietHours(now, cfg.Agent.QuietStart, cfg.Agent.QuietEnd) {
		return false
	}
	date := diary.DateFor(now)
	s.modelMu.Lock()
	deleted := s.diaryDeleted == date
	s.modelMu.Unlock()
	return !deleted && !s.diary.Has(date) && now.Sub(s.diary.LastFailure()) >= diaryRetryAfter
}

// writeDiary has Ziggy write the entry for the diary date of now from the
// conversations that wait, and keeps it, covering them. The caller holds the
// model (claimModel).
func (s *Server) writeDiary(ctx context.Context, now time.Time) (diary.Entry, error) {
	now = now.In(time.Local)
	covered := s.diary.Log(now)
	e, err := s.agent.WriteDiary(ctx, agent.DiaryInput{
		Date:   diary.DateFor(now),
		At:     now,
		Log:    covered,
		Recent: s.diary.Recent(agent.DiaryRecentEntries),
	})
	if err != nil {
		return diary.Entry{}, err
	}
	e.Written = s.now()
	if err := s.diary.Add(e, covered); err != nil {
		return diary.Entry{}, err
	}
	// The store keeps the text on one line and the time in UTC.
	for _, kept := range s.diary.Recent(diary.MaxEntries) {
		if kept.Date == e.Date {
			return kept, nil
		}
	}
	return e, nil
}
