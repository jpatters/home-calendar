package server

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/jpatters/home-calendar/internal/diary"
)

func TestWritingTodaysEntryNowAnswersWithTheEntryAsKept(t *testing.T) {
	model := newFakeNightModel(t, `{"entry":"I read\n  on my rug.   Ellie asked.","biscuit":" Biscuit\tdug a tunnel. "}`)
	d := newDiaryApp(t, "sk-test", model, at(29, 15, 0), 0)

	status, raw := hobbyRequest(t, http.MethodPost, d.app.URL+"/api/diary/write")

	if status != http.StatusOK {
		t.Fatalf("POST write = %d %s", status, raw)
	}
	var made diary.Entry
	if err := json.Unmarshal(raw, &made); err != nil {
		t.Fatal(err)
	}
	kept := d.entries(t)
	if len(kept) != 1 {
		t.Fatalf("entries = %+v, want one", kept)
	}
	want, _ := json.Marshal(kept[0])
	if string(raw) != string(want)+"\n" && string(raw) != string(want) {
		t.Errorf("answered %s, want the entry as kept: %s", raw, want)
	}
	if made.Text != "I read on my rug. Ellie asked." || made.Biscuit != "Biscuit dug a tunnel." {
		t.Errorf("answered %+v, want the text on one line", made)
	}
}

func TestDeletingAnUnknownEntryForTonightDoesNotStopTheSchedule(t *testing.T) {
	model := newFakeNightModel(t, nightlyEntry)
	d := newDiaryApp(t, "sk-test", model, at(29, 22, 5), 0)

	status, raw := hobbyRequest(t, http.MethodDelete, d.app.URL+"/api/diary/2026-11-29")
	if status != http.StatusNotFound {
		t.Fatalf("DELETE = %d %s, want 404", status, raw)
	}
	d.clk.Advance(30 * time.Minute)
	d.srv.writeDiaryIfDue(context.Background())

	if got := d.entries(t); len(got) != 1 || got[0].Date != "2026-11-29" {
		t.Errorf("entries = %+v, want tonight's entry written, as nothing was deleted", got)
	}
}
